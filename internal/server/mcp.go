package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	svcchannel "vibevalley.dev/vibevalley/internal/server/svc/channel"
	svccron "vibevalley.dev/vibevalley/internal/server/svc/cron"
	svcissue "vibevalley.dev/vibevalley/internal/server/svc/issue"
	svcnote "vibevalley.dev/vibevalley/internal/server/svc/note"
	svcsetting "vibevalley.dev/vibevalley/internal/server/svc/setting"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

var (
	_ gateway.McpDoor   = (*McpService)(nil)
	_ oarmcp.McpHandler = (*McpService)(nil)
)

// McpDeps declares the explicit, immutable L4 adapter dependencies for McpService.
type McpDeps struct {
	Version     string
	Issues      *svcissue.Service
	Channels    *svcchannel.Service
	Crons       *svccron.Service
	Notes       *svcnote.Service
	Agents      *svcagent.Service
	Setting     *svcsetting.Service
	Plugins     *vivianplugin.Manager
	Browser     *browser.Engine
	Computer    *computer.Engine
	ArtifactDir string
}

// McpService implements the stateless Streamable HTTP JSON-RPC 2.0 MCP server (POST /mcp)
// on top of kit/oar/mcp (SEP-2575, SEP-2640 skills, SEP-2243 protocol header validation,
// 2-tool progressive gateway, live vv:// + vibevalley:// resources, and secret scrubbing).
type McpService struct {
	oarmcp.BaseMcpHandler
	issues      *svcissue.Service
	channels    *svcchannel.Service
	crons       *svccron.Service
	notes       *svcnote.Service
	agents      *svcagent.Service
	setting     *svcsetting.Service
	browser     *browser.Engine
	computer    *computer.Engine
	artifactDir string
	pluginsMu   sync.RWMutex
	plugins     *vivianplugin.Manager
	gateway     *vivianplugin.Gateway
}

// NewMcpService creates an McpService wired to live services and embedded skill catalog.
func NewMcpService(deps McpDeps) *McpService {
	ver := strings.TrimSpace(deps.Version)
	if ver == "" {
		ver = "1.0.0"
	}
	svc := &McpService{
		issues:      deps.Issues,
		channels:    deps.Channels,
		crons:       deps.Crons,
		notes:       deps.Notes,
		agents:      deps.Agents,
		setting:     deps.Setting,
		browser:     deps.Browser,
		computer:    deps.Computer,
		artifactDir: deps.ArtifactDir,
		plugins:     deps.Plugins,
	}
	svc.Info = oarmcp.NewServerInfo("vibevalley", ver)
	svc.SkillCatalog = buildEmbeddedMcpSkillCatalog()
	svc.initGateway()
	return svc
}

// Capabilities declares tools, resources, and SEP-2640 skills support.
func (m *McpService) Capabilities() oarmcp.ServerCapabilities {
	caps := oarmcp.ServerCapabilities{}.WithTools().WithResources()
	if m.SkillCatalog != nil && !m.SkillCatalog.IsEmpty() {
		caps = caps.WithSkillsExtension(true)
	}
	return caps
}

const maxMCPBatchSize = 32

// HandleHTTP implements gateway.McpDoor via oarmcp.DispatchHTTP.
func (m *McpService) HandleHTTP(ctx context.Context, headers map[string]string, bearerToken string, body string) gateway.McpReply {
	if trimmed := strings.TrimSpace(body); strings.HasPrefix(trimmed, "[") {
		var batch []json.RawMessage
		if err := json.Unmarshal([]byte(trimmed), &batch); err == nil && len(batch) > maxMCPBatchSize {
			resp := oarmcp.ErrResponse(oarmcp.RpcId{}, oarmcp.InvalidRequest(
				fmt.Sprintf("JSON-RPC batch size %d exceeds maximum of %d", len(batch), maxMCPBatchSize),
			))
			raw, _ := json.Marshal(resp)
			return gateway.McpReply{
				Status:       http.StatusBadRequest,
				CacheControl: "no-store",
				Body:         string(raw),
			}
		}
	}
	pairs := make([][2]string, 0, len(headers))
	for k, v := range headers {
		pairs = append(pairs, [2]string{k, v})
	}
	ctx = withMcpRequestMeta(ctx, headers)
	if meta := mcpMetaFromContext(ctx); meta.actor.SessionID != "" && meta.actor.AgentID == "" {
		if label := m.resolveSessionActorName(ctx, meta.actor.SessionID); label != "" {
			meta.actor.AgentID = label
			ctx = actor.With(ctx, meta.actor)
		}
	}
	reply := oarmcp.DispatchHTTP(ctx, m, oarmcp.ParseHttpHeaderPairs(pairs), bearerToken, body)
	return gateway.McpReply{
		Status:          reply.Status,
		ProtocolVersion: reply.Headers.ProtocolVersion,
		CacheControl:    reply.Headers.CacheControl,
		Body:            reply.Body,
	}
}

func (m *McpService) secretValues(reqCtx *oarmcp.RequestContext) []string {
	var out []string
	if reqCtx != nil && strings.TrimSpace(reqCtx.BearerToken) != "" {
		out = append(out, strings.TrimSpace(reqCtx.BearerToken))
	}
	st := m.setting
	if st != nil {
		out = append(out, st.ActiveSecrets()...)
	}
	return out
}

// ListTools returns the 2 stable progressive gateway tools (vv_list_tools + vv_call_tool).
func (m *McpService) ListTools(_ context.Context, _ *oarmcp.RequestContext) ([]oarmcp.ToolDef, *oarmcp.RpcError) {
	return m.listToolsForRequest(), nil
}

// CallTool executes one VibeValley MCP tool (direct or via 2-tool gateway) and scrubs secrets from output.
func (m *McpService) CallTool(ctx context.Context, reqCtx *oarmcp.RequestContext, name string, arguments json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	res, rpcErr := m.callToolWithGateway(ctx, reqCtx, name, arguments)
	if rpcErr != nil {
		return oarmcp.ToolCallResult{}, rpcErr
	}
	oarmcp.ScrubToolResult(&res, m.secretValues(reqCtx))
	return res, nil
}

func (m *McpService) dispatchTool(ctx context.Context, reqCtx *oarmcp.RequestContext, name string, arguments json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	switch name {
	case "issue_list":
		return callTypedTool[protocol.IssueFilter](arguments, func(in protocol.IssueFilter) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if m.issues == nil {
				return oarmcp.ErrorToolResult("issue service unavailable"), nil
			}
			return oarmcp.JSONToolResult(m.issues.List(ctx, in)), nil
		})
	case "issue_get":
		return callTypedTool[protocol.IssueGetInput](arguments, func(in protocol.IssueGetInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.Get(ctx, in.Id))
		})
	case "issue_create":
		return callTypedTool[protocol.IssueRequest](arguments, func(in protocol.IssueRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.Create(ctx, in))
		})
	case "issue_update":
		return callTypedTool[protocol.IssueUpdateInput](arguments, func(in protocol.IssueUpdateInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.Update(ctx, in))
		})
	case "issue_status":
		return callTypedTool[protocol.IssueStatusUpdateInput](arguments, func(in protocol.IssueStatusUpdateInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.UpdateStatus(ctx, in))
		})
	case "issue_delete":
		return callTypedTool[protocol.IssueDeleteInput](arguments, func(in protocol.IssueDeleteInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if apiErr := m.issues.Delete(ctx, in.Id); apiErr != nil {
				return oarmcp.ErrorToolResult(apiErr.Message), nil
			}
			return oarmcp.TextToolResult("deleted " + in.Id), nil
		})
	case "issue_comment":
		return callTypedTool[protocol.IssueCommentCreateInput](arguments, func(in protocol.IssueCommentCreateInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.CommentCreate(ctx, in))
		})
	case "issue_comments_list":
		return callTypedTool[protocol.IssueCommentListInput](arguments, func(in protocol.IssueCommentListInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.CommentList(ctx, in.Id))
		})
	case "issue_review":
		return callTypedTool[protocol.IssueReviewInput](arguments, func(in protocol.IssueReviewInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.Review(ctx, in))
		})
	case "issue_timeline":
		return callTypedTool[protocol.IssueTimelineGetInput](arguments, func(in protocol.IssueTimelineGetInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.Timeline(ctx, in.Id))
		})
	case "issue_diff":
		return callTypedTool[protocol.IssueDiffGetInput](arguments, func(in protocol.IssueDiffGetInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.Diff(ctx, in.Id))
		})
	case "issue_digest":
		return oarmcp.JSONToolResult(m.issues.Digest(ctx)), nil
	case "issue_triage_list":
		return oarmcp.JSONToolResult(m.issues.TriageList(ctx)), nil
	case "issue_triage_suggest":
		return callTypedTool[protocol.BacklogTriageSuggestInput](arguments, func(in protocol.BacklogTriageSuggestInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.TriageSuggest(ctx, in))
		})
	case "issue_triage_confirm":
		return callTypedTool[protocol.BacklogTriageConfirmInput](arguments, func(in protocol.BacklogTriageConfirmInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.issues.TriageConfirm(ctx, in.Id))
		})
	case "issue_triage_dismiss":
		return callTypedTool[protocol.BacklogTriageDismissInput](arguments, func(in protocol.BacklogTriageDismissInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if apiErr := m.issues.TriageDismiss(ctx, in.Id); apiErr != nil {
				return oarmcp.ErrorToolResult(apiErr.Message), nil
			}
			return oarmcp.TextToolResult("dismissed " + in.Id), nil
		})
	case "note_list":
		return callTypedTool[protocol.NoteListRequest](arguments, func(in protocol.NoteListRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.notes.List(ctx, in))
		})
	case "note_get":
		return callTypedTool[protocol.NoteGetInput](arguments, func(in protocol.NoteGetInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.notes.Get(ctx, in.ID))
		})
	case "note_create":
		return callTypedTool[protocol.NoteRequest](arguments, func(in protocol.NoteRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if in.NoteType == "" {
				in.NoteType = protocol.NoteTypeDoc
			}
			return issueResult(m.notes.Create(ctx, in))
		})
	case "note_update":
		return callTypedTool[protocol.NoteUpdateRequest](arguments, func(in protocol.NoteUpdateRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.notes.Update(ctx, in))
		})
	case "note_delete":
		return callTypedTool[protocol.NoteDeleteInput](arguments, func(in protocol.NoteDeleteInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if apiErr := m.notes.Delete(ctx, in.ID); apiErr != nil {
				return oarmcp.ErrorToolResult(apiErr.Message), nil
			}
			return oarmcp.TextToolResult("deleted " + string(in.ID)), nil
		})
	case "note_read":
		return callTypedTool[protocol.NoteReadRequest](arguments, func(in protocol.NoteReadRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.notes.ContentGet(ctx, in))
		})
	case "note_doc_view":
		return callTypedTool[protocol.NoteDocViewRequest](arguments, func(in protocol.NoteDocViewRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.notes.DocView(ctx, in))
		})
	case "note_doc_append_block":
		return callTypedTool[mcpNoteAppendBlockArgs](arguments, func(in mcpNoteAppendBlockArgs) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			blk, err := buildMcpDocBlock(in)
			if err != nil {
				return oarmcp.ErrorToolResult(err.Error()), nil
			}
			return issueResult(m.notes.DocAppendBlock(ctx, protocol.NoteDocAppendBlockRequest{
				ID:           in.ID,
				Block:        blk,
				AfterBlockId: in.AfterBlockId,
			}))
		})
	case "note_file_list":
		return callTypedTool[protocol.NoteFileListRequest](arguments, func(in protocol.NoteFileListRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.notes.FileList(ctx, in))
		})
	case "note_file_read":
		return callTypedTool[protocol.NoteFileGetRequest](arguments, func(in protocol.NoteFileGetRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.notes.FileGet(ctx, in))
		})
	case "note_file_write":
		return callTypedTool[mcpNoteFileWriteArgs](arguments, func(in mcpNoteFileWriteArgs) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if strings.TrimSpace(string(in.ID)) == "" || strings.TrimSpace(in.Path) == "" {
				return oarmcp.ErrorToolResult("id and path are required"), nil
			}
			return issueResult(m.notes.FileWrite(ctx, protocol.NoteFileWriteRequest{
				ID: in.ID,
				Files: []protocol.NoteFileWriteItem{{
					Path:    in.Path,
					Content: in.Content,
				}},
			}))
		})
	case "channel_list":
		return oarmcp.JSONToolResult(m.channels.List(ctx)), nil
	case "channel_messages":
		return callTypedTool[protocol.ChannelMessageListInput](arguments, func(in protocol.ChannelMessageListInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return issueResult(m.channels.MessageList(ctx, in))
		})
	case "channel_send":
		return callTypedTool[protocol.SayRequest](arguments, func(in protocol.SayRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			in = m.stampMcpChannelSender(ctx, in)
			return issueResult(m.channels.Send(ctx, in))
		})
	case "agent_list":
		return oarmcp.JSONToolResult(m.agents.List(ctx)), nil
	case "session_list":
		return callTypedTool[protocol.SessionListInput](arguments, func(in protocol.SessionListInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			return oarmcp.JSONToolResult(m.agents.SessionList(ctx, in)), nil
		})
	case "resource_read":
		return callTypedTool[mcpResourceReadArgs](arguments, func(in mcpResourceReadArgs) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			uri := strings.TrimSpace(in.URI)
			if uri == "" {
				return oarmcp.ToolCallResult{}, oarmcp.InvalidParams("uri is required")
			}
			content, rpcErr := m.ReadResource(ctx, reqCtx, uri)
			if rpcErr != nil {
				return oarmcp.ToolCallResult{}, rpcErr
			}
			return oarmcp.JSONToolResult(content), nil
		})
	default:
		if res, rpcErr, handled := m.dispatchBotTool(ctx, name, arguments); handled {
			return res, rpcErr
		}
		return oarmcp.ToolCallResult{}, oarmcp.MethodNotFound("unknown tool: " + name)
	}
}

type mcpNoteAppendBlockArgs struct {
	ID           protocol.NoteId `json:"id"`
	Kind         string          `json:"kind"`
	Text         string          `json:"text"`
	Level        uint8           `json:"level,omitempty"`
	Checked      bool            `json:"checked,omitempty"`
	Language     string          `json:"language,omitempty"`
	AfterBlockId *string         `json:"afterBlockId,omitempty"`
}

type mcpNoteFileWriteArgs struct {
	ID      protocol.NoteId `json:"id"`
	Path    string          `json:"path"`
	Content string          `json:"content"`
}

type mcpResourceReadArgs struct {
	URI string `json:"uri"`
}

func buildMcpDocBlock(in mcpNoteAppendBlockArgs) (protocol.DocBlock, error) {
	if strings.TrimSpace(string(in.ID)) == "" {
		return protocol.DocBlock{}, errors.New("note id is required")
	}
	blk := protocol.DocBlock{ID: newServerID("blk")}
	switch strings.TrimSpace(in.Kind) {
	case "", "prose", "paragraph":
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeProse,
			Prose: &protocol.BlockText{Text: in.Text},
		}
	case "heading":
		lvl := in.Level
		if lvl == 0 {
			lvl = 2
		}
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeHeading,
			Heading: &protocol.BlockHeading{Level: lvl, Text: in.Text},
		}
	case "bulleted":
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeBulleted,
			Bulleted: &protocol.BlockText{Text: in.Text},
		}
	case "numbered":
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeNumbered,
			Numbered: &protocol.BlockText{Text: in.Text},
		}
	case "todo":
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeTodo,
			Todo: &protocol.BlockTodo{Checked: in.Checked, Text: in.Text},
		}
	case "quote":
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeQuote,
			Quote: &protocol.BlockQuote{Text: in.Text},
		}
	case "code":
		var langPtr *string
		if l := strings.TrimSpace(in.Language); l != "" {
			langPtr = &l
		}
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeCode,
			Code: &protocol.BlockCode{Language: langPtr, Code: in.Text},
		}
	default:
		return protocol.DocBlock{}, fmt.Errorf("unsupported block kind: %s", in.Kind)
	}
	return blk, nil
}

func callTypedTool[T any](arguments json.RawMessage, fn func(T) (oarmcp.ToolCallResult, *oarmcp.RpcError)) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	var in T
	if err := json.Unmarshal(arguments, &in); err != nil {
		return oarmcp.ToolCallResult{}, oarmcp.InvalidParams("invalid arguments: " + err.Error())
	}
	return fn(in)
}

func issueResult[T any](val T, apiErr *protocol.ApiError) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	if apiErr != nil {
		return oarmcp.ErrorToolResult(apiErr.Message), nil
	}
	return oarmcp.JSONToolResult(val), nil
}

// ListResources returns static collections, live issues/notes, and SEP-2640 skill resources.
func (m *McpService) ListResources(ctx context.Context, _ *oarmcp.RequestContext) ([]oarmcp.ResourceDef, *oarmcp.RpcError) {
	resources := []oarmcp.ResourceDef{
		{URI: "vv://issues", Name: "Board Issues", Description: "All tracked VibeValley board issues", MimeType: "application/json"},
		{URI: "vv://notes", Name: "Notes", Description: "All VibeValley notes", MimeType: "application/json"},
		{URI: "vv://channels", Name: "Channels", Description: "Collaboration channels", MimeType: "application/json"},
		{URI: "vv://agents", Name: "Agents", Description: "Configured AI agents", MimeType: "application/json"},
		{URI: "vv://digest", Name: "Morning Digest", Description: "Issue progress, repo health, and triage suggestions", MimeType: "application/json"},
	}
	if m.issues != nil {
		for _, iss := range m.issues.List(ctx, protocol.IssueFilter{Closed: new(true)}) {
			resources = append(resources, oarmcp.ResourceDef{
				URI:         "vv://issue/" + iss.Id,
				Name:        fmt.Sprintf("#%d %s", iss.Number, iss.Title),
				Description: string(iss.Status),
				MimeType:    "application/json",
			})
		}
	}
	if m.notes != nil {
		if notes, apiErr := m.notes.List(ctx, protocol.NoteListRequest{}); apiErr == nil {
			for _, n := range notes {
				resources = append(resources, oarmcp.ResourceDef{
					URI:         "vv://note/" + string(n.ID),
					Name:        n.Title,
					Description: string(n.NoteType),
					MimeType:    "application/json",
				})
			}
		}
	}
	if m.SkillCatalog != nil {
		resources = append(resources, m.SkillCatalog.AsResources()...)
	}
	return resources, nil
}

// ListResourceTemplates returns parameterized URI templates for issues, notes, channels, and skills.
func (m *McpService) ListResourceTemplates(_ context.Context, _ *oarmcp.RequestContext) ([]oarmcp.ResourceTemplateDef, *oarmcp.RpcError) {
	templates := []oarmcp.ResourceTemplateDef{
		{URITemplate: "vv://issue/{id}", Name: "Issue", Description: "Single issue JSON snapshot", MimeType: "application/json"},
		{URITemplate: "vv://issue/{id}/timeline", Name: "Issue Timeline", Description: "Issue milestones and token spend", MimeType: "application/json"},
		{URITemplate: "vv://issue/{id}/diff", Name: "Issue Git Diff", Description: "Issue repository commits and file diffs", MimeType: "application/json"},
		{URITemplate: "vv://note/{id}", Name: "Note", Description: "Note document blocks or primary content", MimeType: "application/json"},
		{URITemplate: "vibevalley://note/{id}", Name: "Note (VibeValley URI)", Description: "Note document blocks or primary content", MimeType: "application/json"},
		{URITemplate: "vv://channel/{id}/messages", Name: "Channel Messages", Description: "Messages in a channel", MimeType: "application/json"},
	}
	if m.SkillCatalog != nil {
		templates = append(templates, m.SkillCatalog.AsResourceTemplates()...)
	}
	return templates, nil
}

// ReadResource resolves vv://, vibevalley://, and skill:// URIs and scrubs secrets before returning.
func (m *McpService) ReadResource(ctx context.Context, reqCtx *oarmcp.RequestContext, uri string) (oarmcp.ResourceContent, *oarmcp.RpcError) {
	content, rpcErr := m.readResourceRaw(ctx, reqCtx, uri)
	if rpcErr != nil {
		return oarmcp.ResourceContent{}, rpcErr
	}
	oarmcp.ScrubResourceContent(&content, m.secretValues(reqCtx))
	return content, nil
}

func (m *McpService) readResourceRaw(ctx context.Context, reqCtx *oarmcp.RequestContext, uri string) (oarmcp.ResourceContent, *oarmcp.RpcError) {
	if strings.HasPrefix(uri, "skill://") {
		if rpcErr := m.AuthorizeRead(ctx, reqCtx); rpcErr != nil {
			return oarmcp.ResourceContent{}, rpcErr
		}
		if m.SkillCatalog != nil {
			if content, ok := m.SkillCatalog.ReadResource(uri); ok {
				return content, nil
			}
		}
		return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound("skill not found: " + uri)
	}

	switch uri {
	case "vv://issues":
		return jsonResource(uri, m.issues.List(ctx, protocol.IssueFilter{}))
	case "vv://notes":
		items, apiErr := m.notes.List(ctx, protocol.NoteListRequest{})
		if apiErr != nil {
			return oarmcp.ResourceContent{}, oarmcp.InternalError(apiErr.Message)
		}
		return jsonResource(uri, items)
	case "vv://channels":
		return jsonResource(uri, m.channels.List(ctx))
	case "vv://agents":
		return jsonResource(uri, m.agents.List(ctx))
	case "vv://digest":
		return jsonResource(uri, m.issues.Digest(ctx))
	}

	if rest, ok := strings.CutPrefix(uri, "vv://issue/"); ok {
		if id, ok := strings.CutSuffix(rest, "/timeline"); ok {
			tl, apiErr := m.issues.Timeline(ctx, id)
			if apiErr != nil {
				return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
			}
			return jsonResource(uri, tl)
		}
		if id, ok := strings.CutSuffix(rest, "/diff"); ok {
			ch, apiErr := m.issues.Diff(ctx, id)
			if apiErr != nil {
				return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
			}
			return jsonResource(uri, ch)
		}
		iss, apiErr := m.issues.Get(ctx, rest)
		if apiErr != nil {
			return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
		}
		return jsonResource(uri, iss)
	}

	var noteIDRaw string
	if id, ok := strings.CutPrefix(uri, "vv://note/"); ok {
		noteIDRaw = id
	} else if id, ok := strings.CutPrefix(uri, "vibevalley://note/"); ok {
		noteIDRaw = id
	}
	if noteIDRaw != "" {
		nid := protocol.NoteId(noteIDRaw)
		meta, apiErr := m.notes.Get(ctx, nid)
		if apiErr != nil {
			return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
		}
		if meta.NoteType == protocol.NoteTypeDoc {
			if dv, dErr := m.notes.DocView(ctx, protocol.NoteDocViewRequest{ID: nid}); dErr == nil {
				return jsonResource(uri, dv)
			}
		}
		cnt, cErr := m.notes.ContentGet(ctx, protocol.NoteReadRequest{ID: nid})
		if cErr != nil {
			return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(cErr.Message)
		}
		return jsonResource(uri, cnt)
	}

	if rest, ok := strings.CutPrefix(uri, "vv://channel/"); ok {
		if chID, ok := strings.CutSuffix(rest, "/messages"); ok {
			msgs, apiErr := m.channels.MessageList(ctx, protocol.ChannelMessageListInput{Id: chID})
			if apiErr != nil {
				return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
			}
			return jsonResource(uri, msgs)
		}
	}

	return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound("unknown resource URI: " + uri)
}

func jsonResource(uri string, val any) (oarmcp.ResourceContent, *oarmcp.RpcError) {
	b, err := json.MarshalIndent(val, "", "  ")
	if err != nil {
		return oarmcp.ResourceContent{}, oarmcp.InternalError(err.Error())
	}
	return oarmcp.TextResourceContent(uri, "application/json", string(b)), nil
}

type mcpNoteDocSnapshot struct {
	Note protocol.Note    `json:"note"`
	View protocol.DocView `json:"view"`
}

var _ = mcpNoteDocSnapshot{}

var mcpToolDefs = []oarmcp.ToolDef{
	{
		Name:        "issue_list",
		Description: "List board issues matching optional filters (status, assignee, repo, closed).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"status":{"type":"string"},"assignee":{"type":"string"},"repo":{"type":"string"},"closed":{"type":"boolean"}}}`),
	},
	{
		Name:        "issue_get",
		Description: "Fetch a single board issue by ID.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "issue_create",
		Description: "Create a new VibeValley board issue.",
		InputSchema: json.RawMessage(`{"type":"object","required":["title"],"properties":{"title":{"type":"string"},"description":{"type":"string"},"repo":{"type":"string"},"priority":{"type":"string"}}}`),
	},
	{
		Name:        "issue_update",
		Description: "Update title, description, priority, repo, agent, or tags on an existing issue.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"title":{"type":"string"},"description":{"type":"string"},"priority":{"type":"string"},"repo":{"type":"string"},"agent":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}}}`),
	},
	{
		Name:        "issue_status",
		Description: "Transition an issue between board lanes (backlog, todo, in_progress, in_review, done, canceled).",
		InputSchema: json.RawMessage(`{"type":"object","required":["id","status"],"properties":{"id":{"type":"string"},"status":{"type":"string"},"agent":{"type":"string"}}}`),
	},
	{
		Name:        "issue_delete",
		Description: "Delete an issue by ID.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "issue_comment",
		Description: "Add a comment to an open board issue.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id","text"],"properties":{"id":{"type":"string"},"text":{"type":"string"}}}`),
	},
	{
		Name:        "issue_comments_list",
		Description: "List comments attached to an issue.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "issue_review",
		Description: "Record a review decision (pass=true moves to done, pass=false returns to in_progress with findings).",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"pass":{"type":"boolean"},"findings":{"type":"array","items":{"type":"string"}}}}`),
	},
	{
		Name:        "issue_timeline",
		Description: "Get chronological timeline milestones and token spend for an issue.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "issue_diff",
		Description: "Inspect local git commits, changed files, and uncommitted edits for an issue's repo.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "issue_digest",
		Description: "Get the morning digest covering active progress, repo health, and pending backlog triage.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	},
	{
		Name:        "issue_triage_list",
		Description: "List pending backlog triage suggestions.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	},
	{
		Name:        "issue_triage_suggest",
		Description: "Create a non-destructive triage suggestion patch for a backlog issue.",
		InputSchema: json.RawMessage(`{"type":"object","required":["issueId","reason","patch"],"properties":{"issueId":{"type":"string"},"reason":{"type":"string"},"summary":{"type":"string"},"patch":{"type":"object"}}}`),
	},
	{
		Name:        "issue_triage_confirm",
		Description: "Apply a pending backlog triage suggestion by ID.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "issue_triage_dismiss",
		Description: "Dismiss a pending backlog triage suggestion by ID.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "note_list",
		Description: "List notes by optional channel, issue, or noteType.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"channel":{"type":"string"},"issue":{"type":"string"},"noteType":{"type":"string"}}}`),
	},
	{
		Name:        "note_get",
		Description: "Fetch metadata for a single note.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "note_create",
		Description: "Create a new VibeValley note (default type: doc).",
		InputSchema: json.RawMessage(`{"type":"object","required":["title"],"properties":{"title":{"type":"string"},"noteType":{"type":"string"},"markdown":{"type":"string"},"content":{"type":"string"},"issue":{"type":"string"},"channel":{"type":"string"}}}`),
	},
	{
		Name:        "note_update",
		Description: "Update note metadata (title, parentId, sortOrder, inTree, linked issue).",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"title":{"type":"string"},"parentId":{"type":"string"},"sortOrder":{"type":"integer"},"inTree":{"type":"boolean"},"issue":{"type":"string"}}}`),
	},
	{
		Name:        "note_delete",
		Description: "Delete a note by ID.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "note_read",
		Description: "Read primary entry content of a note by ID.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"version":{"type":"integer"}}}`),
	},
	{
		Name:        "note_doc_view",
		Description: "Read structured block tree of a doc note.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "note_doc_append_block",
		Description: "Append a block (prose, heading, bulleted, numbered, todo, quote, code) to a doc note.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id","kind","text"],"properties":{"id":{"type":"string"},"kind":{"type":"string"},"text":{"type":"string"},"level":{"type":"integer"},"checked":{"type":"boolean"},"language":{"type":"string"},"afterBlockId":{"type":"string"}}}`),
	},
	{
		Name:        "note_file_list",
		Description: "List files inside a note directory.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "note_file_read",
		Description: "Read a file inside a note directory.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id","path"],"properties":{"id":{"type":"string"},"path":{"type":"string"}}}`),
	},
	{
		Name:        "note_file_write",
		Description: "Write or update a file inside a note directory.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id","path","content"],"properties":{"id":{"type":"string"},"path":{"type":"string"},"content":{"type":"string"}}}`),
	},
	{
		Name:        "channel_list",
		Description: "List VibeValley channels.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	},
	{
		Name:        "channel_messages",
		Description: "List messages in a collaboration channel.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"before":{"type":"integer"},"limit":{"type":"integer"}}}`),
	},
	{
		Name:        "channel_send",
		Description: "Post a message to a collaboration channel.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id","text"],"properties":{"id":{"type":"string"},"text":{"type":"string"},"replyTo":{"type":"integer"}}}`),
	},
	{
		Name:        "agent_list",
		Description: "List configured VibeValley AI agents.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	},
	{
		Name:        "session_list",
		Description: "List active and recent agent execution sessions.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"profile":{"type":"string"},"controller":{"type":"string"},"limit":{"type":"integer"}}}`),
	},
	{
		Name:        "resource_read",
		Description: "Read any vv://, vibevalley://, or skill:// MCP resource URI.",
		InputSchema: json.RawMessage(`{"type":"object","required":["uri"],"properties":{"uri":{"type":"string"}}}`),
	},
}

func allMcpToolDefs() []oarmcp.ToolDef {
	out := make([]oarmcp.ToolDef, 0, len(mcpToolDefs)+len(mcpBotToolDefs))
	out = append(out, mcpToolDefs...)
	out = append(out, mcpBotToolDefs...)
	return out
}

func (m *McpService) defaultBotAgentID(ctx context.Context) string {
	if aid := strings.TrimSpace(actor.From(ctx).AgentID); aid != "" {
		return aid
	}
	return "orchestrator"
}

func (m *McpService) dispatchBotTool(ctx context.Context, name string, arguments json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError, bool) {
	switch name {
	case "cron_list":
		if m.crons == nil {
			return oarmcp.ErrorToolResult("cron service unavailable"), nil, true
		}
		return oarmcp.JSONToolResult(m.crons.List(ctx)), nil, true
	case "cron_create":
		res, err := callTypedTool[protocol.CronRequest](arguments, func(in protocol.CronRequest) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if m.crons == nil {
				return oarmcp.ErrorToolResult("cron service unavailable"), nil
			}
			if in.Agent == nil || strings.TrimSpace(*in.Agent) == "" {
				aid := m.defaultBotAgentID(ctx)
				in.Agent = &aid
			}
			return issueResult(m.crons.Create(ctx, in))
		})
		return res, err, true
	case "cron_update":
		res, err := callTypedTool[protocol.CronUpdateInput](arguments, func(in protocol.CronUpdateInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if m.crons == nil {
				return oarmcp.ErrorToolResult("cron service unavailable"), nil
			}
			if apiErr := m.crons.Update(ctx, in); apiErr != nil {
				return oarmcp.ErrorToolResult(apiErr.Message), nil
			}
			return oarmcp.TextToolResult("updated cron " + in.Id), nil
		})
		return res, err, true
	case "cron_delete":
		res, err := callTypedTool[protocol.CronDeleteInput](arguments, func(in protocol.CronDeleteInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if m.crons == nil {
				return oarmcp.ErrorToolResult("cron service unavailable"), nil
			}
			if apiErr := m.crons.Delete(ctx, in.Id); apiErr != nil {
				return oarmcp.ErrorToolResult(apiErr.Message), nil
			}
			return oarmcp.TextToolResult("deleted cron " + in.Id), nil
		})
		return res, err, true
	case "memory_list":
		res, err := callTypedTool[protocol.MemoryListInput](arguments, func(in protocol.MemoryListInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if m.agents == nil {
				return oarmcp.ErrorToolResult("agent service unavailable"), nil
			}
			if strings.TrimSpace(in.Agent) == "" {
				in.Agent = m.defaultBotAgentID(ctx)
			}
			return issueResult(m.agents.MemoryList(ctx, in))
		})
		return res, err, true
	case "memory_save":
		res, err := callTypedTool[protocol.MemoryCreateInput](arguments, func(in protocol.MemoryCreateInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if m.agents == nil {
				return oarmcp.ErrorToolResult("agent service unavailable"), nil
			}
			if strings.TrimSpace(in.Agent) == "" {
				in.Agent = m.defaultBotAgentID(ctx)
			}
			return issueResult(m.agents.MemoryCreate(ctx, in))
		})
		return res, err, true
	case "memory_delete":
		res, err := callTypedTool[protocol.MemoryDeleteInput](arguments, func(in protocol.MemoryDeleteInput) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
			if m.agents == nil {
				return oarmcp.ErrorToolResult("agent service unavailable"), nil
			}
			if strings.TrimSpace(in.Agent) == "" {
				in.Agent = m.defaultBotAgentID(ctx)
			}
			if apiErr := m.agents.MemoryDelete(ctx, in); apiErr != nil {
				return oarmcp.ErrorToolResult(apiErr.Message), nil
			}
			return oarmcp.TextToolResult("deleted memory " + in.Memory), nil
		})
		return res, err, true
	default:
		return oarmcp.ToolCallResult{}, nil, false
	}
}

var mcpBotToolDefs = []oarmcp.ToolDef{
	{
		Name:        "cron_list",
		Description: "List all scheduled cron tasks configured in VibeValley.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	},
	{
		Name:        "cron_create",
		Description: "Create a scheduled task (reminder, daily briefing, periodic check) that proactively wakes the bot and posts results to a channel. `when` supports {kind:'once', at:<unix_ms>}, {kind:'every', minutes:<n>}, {kind:'daily', time:'HH:MM'}, {kind:'weekly', days:[1..7], time:'HH:MM'}, or {kind:'cron', expr:'0 9 * * *'}.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"required":["name","text","when"],
			"properties":{
				"name":{"type":"string","description":"Short human-readable task name"},
				"text":{"type":"string","description":"Prompt or instruction the bot will execute when the schedule fires"},
				"channel":{"type":"string","description":"Target channel ID to post results to (defaults to general)"},
				"agent":{"type":"string","description":"Agent ID to execute the task (defaults to current bot)"},
				"repo":{"type":"string","description":"Optional repository name for workspace context"},
				"tz":{"type":"string","description":"IANA timezone name such as Asia/Shanghai or UTC"},
				"when":{"type":"object","description":"Schedule specification: {kind:'once'|'every'|'daily'|'weekly'|'cron', ...}"}
			}
		}`),
	},
	{
		Name:        "cron_update",
		Description: "Enable or disable an existing scheduled cron task by id.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"enabled":{"type":"boolean"}}}`),
	},
	{
		Name:        "cron_delete",
		Description: "Permanently delete a scheduled cron task by id.",
		InputSchema: json.RawMessage(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
	},
	{
		Name:        "memory_list",
		Description: "List saved long-term memories for an agent (defaults to current bot).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"agent":{"type":"string"}}}`),
	},
	{
		Name:        "memory_save",
		Description: "Save a durable long-term memory (user preference, decision, recurring habit, or project fact) so the bot remembers it across future conversations.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"required":["text"],
			"properties":{
				"agent":{"type":"string","description":"Agent ID (defaults to current bot)"},
				"text":{"type":"string","description":"Concise memory statement to remember"},
				"scope":{"type":"string","enum":["agent","repo","farm"],"description":"Visibility scope"},
				"repo":{"type":"string","description":"Optional repo name when scope is repo"}
			}
		}`),
	},
	{
		Name:        "memory_delete",
		Description: "Delete an outdated or incorrect long-term memory by memory id.",
		InputSchema: json.RawMessage(`{"type":"object","required":["memory"],"properties":{"agent":{"type":"string","description":"Agent ID (defaults to current bot)"},"memory":{"type":"string","description":"Memory ID to delete"}}}`),
	},
}

// CrewGatewaySource returns a GatewaySource exposing the official 8-tool OAR Crew
// namespace (`runtimes`, `run`, `spawn`, `send`, `wait`, `list`, `interrupt`, `close`)
// bound to the calling parent session.
func (m *McpService) CrewGatewaySource() vivianplugin.GatewaySource {
	return vivianplugin.GatewaySourceFunc(m.crewGatewayTools)
}

func resolveCrewParentSessionID(ctx context.Context, toolCtx *core.ToolContext) string {
	if sid := strings.TrimSpace(actor.From(ctx).SessionID); sid != "" {
		return sid
	}
	if toolCtx != nil {
		cand := strings.TrimSpace(toolCtx.ConversationID)
		if cand != "" && cand != "default" && !strings.HasPrefix(cand, "caller:") {
			return cand
		}
	}
	meta := mcpMetaFromContext(ctx)
	if meta.sessionKey != "" && meta.sessionKey != "default" && !strings.HasPrefix(meta.sessionKey, "caller:") {
		return meta.sessionKey
	}
	return ""
}

func (m *McpService) crewGatewayTools(ctx context.Context) []vivianplugin.GatewayToolEntry {
	if m == nil || m.agents == nil {
		return nil
	}
	meta := mcpMetaFromContext(ctx)
	if meta.caller.Caller == protocol.CallerRemote {
		return nil
	}
	defs := m.agents.CrewMcpToolDefs()
	if len(defs) == 0 {
		return nil
	}
	out := make([]vivianplugin.GatewayToolEntry, 0, len(defs))
	for _, def := range defs {
		toolName := def.Name
		readOnly := toolName == "runtimes" || toolName == "list"
		destructive := toolName == "close"
		out = append(out, vivianplugin.GatewayToolEntry{
			Namespace:   "crew",
			Name:        toolName,
			Description: def.Description,
			InputSchema: def.InputSchema,
			ReplaySafe:  readOnly,
			ReadOnly:    readOnly,
			Destructive: destructive,
			Execute: func(execCtx context.Context, args json.RawMessage, toolCtx *core.ToolContext) core.ToolOutput {
				parentSID := resolveCrewParentSessionID(execCtx, toolCtx)
				res, rpcErr := m.agents.CallCrewMcpTool(execCtx, parentSID, toolName, args)
				if rpcErr != nil {
					return core.ToolOutputError(rpcErr.Message)
				}
				return toolCallResultToOutput(res)
			},
		})
	}
	return out
}
