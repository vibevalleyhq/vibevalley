package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/agent"
	noteengine "vibevalley.dev/vibevalley/internal/note/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/setting"
	"vibevalley.dev/vibevalley/pkg/agent/plugin"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

var (
	_ gateway.McpDoor   = (*McpService)(nil)
	_ oarmcp.McpHandler = (*McpService)(nil)
)

// McpDeps declares the explicit, immutable L4 adapter dependencies for McpService.
type McpDeps struct {
	Version     string
	Router      *Router
	Issues      *issueService
	Channels    *channelService
	Crons       *cronService
	Notes       *noteengine.Service
	Agents      *agent.Service
	Setting     *setting.Service
	Plugins     *plugin.Manager
	Browser     *browser.Engine
	Computer    *computer.Engine
	Tokens      *MCPTokenRegistry
	ArtifactDir string
}

// McpService implements the stateless Streamable HTTP JSON-RPC 2.0 MCP server (POST /mcp)
// on top of kit/oar/mcp (SEP-2575, SEP-2640 skills, SEP-2243 protocol header validation,
// 2-tool progressive gateway, live vv:// + vibevalley:// resources, and secret scrubbing).
type McpService struct {
	oarmcp.BaseMcpHandler
	router      *Router
	issues      *issueService
	channels    *channelService
	crons       *cronService
	notes       *noteengine.Service
	agents      *agent.Service
	setting     *setting.Service
	browser     *browser.Engine
	computer    *computer.Engine
	tokens      *MCPTokenRegistry
	artifactDir string
	pluginsMu   sync.RWMutex
	plugins     *plugin.Manager
	gateway     *plugin.Gateway
}

// NewMcpService creates an McpService wired to live services and embedded skill catalog.
func NewMcpService(deps McpDeps) *McpService {
	ver := strings.TrimSpace(deps.Version)
	if ver == "" {
		ver = "1.0.0"
	}
	tokens := deps.Tokens
	if tokens == nil {
		tokens = NewMCPTokenRegistry()
	}
	svc := &McpService{
		router:      deps.Router,
		issues:      deps.Issues,
		channels:    deps.Channels,
		crons:       deps.Crons,
		notes:       deps.Notes,
		agents:      deps.Agents,
		setting:     deps.Setting,
		browser:     deps.Browser,
		computer:    deps.Computer,
		tokens:      tokens,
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
	meta, ok := m.resolveMetaFromRequest(ctx, headers, bearerToken)
	if !ok {
		return gateway.McpReply{
			Status:       http.StatusUnauthorized,
			CacheControl: "no-store",
			Body:         `{"error":"unauthorized"}`,
		}
	}
	ctx = withMcpMeta(ctx, meta)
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

func (m *McpService) executeEndpoint(ctx context.Context, epID protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	if m.router == nil {
		return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "router unavailable")
	}
	meta := mcpMetaFromContext(ctx)
	return m.router.ExecuteForCaller(ctx, meta.caller, epID, payload)
}

type mcpChannelSendResult struct {
	Ok      bool   `json:"ok"`
	Channel string `json:"channel"`
	Text    string `json:"text"`
}

func decodeMcpArgs[T any](arguments json.RawMessage) (T, *oarmcp.RpcError) {
	var in T
	if err := json.Unmarshal(arguments, &in); err != nil {
		return in, oarmcp.InvalidParams("invalid arguments: " + err.Error())
	}
	return in, nil
}

func marshalMcpPayload(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(raw)
}

func rawJSONToolResult(raw json.RawMessage) oarmcp.ToolCallResult {
	if len(raw) == 0 {
		return oarmcp.TextToolResult("{}")
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return oarmcp.TextToolResult(string(raw))
	}
	return oarmcp.TextToolResult(buf.String())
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
		return protocol.DocBlock{}, fmt.Errorf("note id is required")
	}
	blk := protocol.DocBlock{ID: xid.Prefixed("blk")}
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

// ListResources returns static collections, live issues/notes, and SEP-2640 skill resources.
func (m *McpService) ListResources(ctx context.Context, _ *oarmcp.RequestContext) ([]oarmcp.ResourceDef, *oarmcp.RpcError) {
	resources := []oarmcp.ResourceDef{
		{URI: "vv://issues", Name: "Board Issues", Description: "All tracked VibeValley board issues", MimeType: "application/json"},
		{URI: "vv://notes", Name: "Notes", Description: "All VibeValley notes", MimeType: "application/json"},
		{URI: "vv://channels", Name: "Channels", Description: "Collaboration channels", MimeType: "application/json"},
		{URI: "vv://agents", Name: "Agents", Description: "Configured AI agents", MimeType: "application/json"},
		{URI: "vv://digest", Name: "Morning Digest", Description: "Issue progress, repo health, and triage suggestions", MimeType: "application/json"},
	}
	if m.issues != nil && m.authorizeResourceEndpoint(ctx, protocol.OpIssueList.ID()) == nil {
		for _, iss := range m.issues.List(ctx, protocol.IssueFilter{}) {
			resources = append(resources, oarmcp.ResourceDef{
				URI:         "vv://issue/" + iss.Id,
				Name:        fmt.Sprintf("#%d %s", iss.Number, iss.Title),
				Description: string(iss.Status),
				MimeType:    "application/json",
			})
		}
	}
	if m.notes != nil && m.authorizeResourceEndpoint(ctx, protocol.OpNoteList.ID()) == nil {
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
	if content, rpcErr, handled := m.readCollectionResource(ctx, uri); handled {
		return content, rpcErr
	}
	if rest, ok := strings.CutPrefix(uri, "vv://issue/"); ok {
		return m.readIssueResource(ctx, uri, rest)
	}
	if content, rpcErr, handled := m.readNoteResource(ctx, uri); handled {
		return content, rpcErr
	}
	if rest, ok := strings.CutPrefix(uri, "vv://channel/"); ok {
		if chID, ok := strings.CutSuffix(rest, "/messages"); ok {
			if rpcErr := m.authorizeResourceEndpoint(ctx, protocol.OpChannelMessageList.ID()); rpcErr != nil {
				return oarmcp.ResourceContent{}, rpcErr
			}
			msgs, apiErr := m.channels.MessageList(ctx, protocol.ChannelMessageListInput{Id: chID})
			if apiErr != nil {
				return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
			}
			return jsonResource(uri, msgs)
		}
	}
	return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound("unknown resource URI: " + uri)
}

func (m *McpService) readCollectionResource(ctx context.Context, uri string) (oarmcp.ResourceContent, *oarmcp.RpcError, bool) {
	var epID protocol.EndpointId
	switch uri {
	case "vv://issues":
		epID = protocol.OpIssueList.ID()
	case "vv://notes":
		epID = protocol.OpNoteList.ID()
	case "vv://channels":
		epID = protocol.OpChannelList.ID()
	case "vv://agents":
		epID = protocol.OpAgentList.ID()
	case "vv://digest":
		epID = protocol.OpIssueDigestGet.ID()
	default:
		return oarmcp.ResourceContent{}, nil, false
	}
	if rpcErr := m.authorizeResourceEndpoint(ctx, epID); rpcErr != nil {
		return oarmcp.ResourceContent{}, rpcErr, true
	}
	var val any
	switch uri {
	case "vv://issues":
		val = m.issues.List(ctx, protocol.IssueFilter{})
	case "vv://notes":
		items, apiErr := m.notes.List(ctx, protocol.NoteListRequest{})
		if apiErr != nil {
			return oarmcp.ResourceContent{}, oarmcp.InternalError(apiErr.Message), true
		}
		val = items
	case "vv://channels":
		val = m.channels.List(ctx)
	case "vv://agents":
		val = m.agents.List(ctx)
	case "vv://digest":
		val = m.issues.Digest(ctx)
	}
	c, rpcErr := jsonResource(uri, val)
	return c, rpcErr, true
}

func (m *McpService) readIssueResource(ctx context.Context, uri, rest string) (oarmcp.ResourceContent, *oarmcp.RpcError) {
	if id, ok := strings.CutSuffix(rest, "/timeline"); ok {
		if rpcErr := m.authorizeResourceEndpoint(ctx, protocol.OpIssueTimelineGet.ID()); rpcErr != nil {
			return oarmcp.ResourceContent{}, rpcErr
		}
		tl, apiErr := m.issues.Timeline(ctx, id)
		if apiErr != nil {
			return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
		}
		return jsonResource(uri, tl)
	}
	if id, ok := strings.CutSuffix(rest, "/diff"); ok {
		if rpcErr := m.authorizeResourceEndpoint(ctx, protocol.OpIssueDiffGet.ID()); rpcErr != nil {
			return oarmcp.ResourceContent{}, rpcErr
		}
		ch, apiErr := m.issues.Diff(ctx, id)
		if apiErr != nil {
			return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
		}
		return jsonResource(uri, ch)
	}
	if rpcErr := m.authorizeResourceEndpoint(ctx, protocol.OpIssueGet.ID()); rpcErr != nil {
		return oarmcp.ResourceContent{}, rpcErr
	}
	iss, apiErr := m.issues.Get(ctx, rest)
	if apiErr != nil {
		return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message)
	}
	return jsonResource(uri, iss)
}

func (m *McpService) readNoteResource(ctx context.Context, uri string) (oarmcp.ResourceContent, *oarmcp.RpcError, bool) {
	var noteIDRaw string
	if id, ok := strings.CutPrefix(uri, "vv://note/"); ok {
		noteIDRaw = id
	} else if id, ok := strings.CutPrefix(uri, "vibevalley://note/"); ok {
		noteIDRaw = id
	}
	if noteIDRaw == "" {
		return oarmcp.ResourceContent{}, nil, false
	}
	if rpcErr := m.authorizeResourceEndpoint(ctx, protocol.OpNoteGet.ID()); rpcErr != nil {
		return oarmcp.ResourceContent{}, rpcErr, true
	}
	nid := protocol.NoteId(noteIDRaw)
	meta, apiErr := m.notes.Get(ctx, nid)
	if apiErr != nil {
		return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(apiErr.Message), true
	}
	if meta.NoteType == protocol.NoteTypeDoc {
		if dv, dErr := m.notes.DocView(ctx, protocol.NoteDocViewRequest{ID: nid}); dErr == nil {
			c, rpcErr := jsonResource(uri, dv)
			return c, rpcErr, true
		}
	}
	cnt, cErr := m.notes.ContentGet(ctx, protocol.NoteReadRequest{ID: nid})
	if cErr != nil {
		return oarmcp.ResourceContent{}, oarmcp.ResourceNotFound(cErr.Message), true
	}
	c, rpcErr := jsonResource(uri, cnt)
	return c, rpcErr, true
}

func jsonResource(uri string, val any) (oarmcp.ResourceContent, *oarmcp.RpcError) {
	b, err := json.MarshalIndent(val, "", "  ")
	if err != nil {
		return oarmcp.ResourceContent{}, oarmcp.InternalError(err.Error())
	}
	return oarmcp.TextResourceContent(uri, "application/json", string(b)), nil
}
