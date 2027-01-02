package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

// MCPTokenEntry binds a per-session bearer token (vv_mcp_*) to its owning SQLite session, runtime, and optional bot ID.
type MCPTokenEntry struct {
	SessionID string
	Runtime   string
	BotID     string
}

// MCPTokenRegistry manages in-memory bearer tokens issued exclusively to live bot/coding sessions
// connecting to /mcp. Tokens are cryptographically random (32 bytes) and revoked on session close.
type MCPTokenRegistry struct {
	mu        sync.RWMutex
	byToken   map[string]MCPTokenEntry
	bySession map[string]string
}

// NewMCPTokenRegistry creates an empty MCPTokenRegistry.
func NewMCPTokenRegistry() *MCPTokenRegistry {
	return &MCPTokenRegistry{
		byToken:   make(map[string]MCPTokenEntry),
		bySession: make(map[string]string),
	}
}

// MintSession mints a fresh vv_mcp_* token for sessionID/runtime, revoking any prior token for sessionID.
func (r *MCPTokenRegistry) MintSession(sessionID, runtime string) string {
	return r.MintBotSession(sessionID, runtime, "")
}

// MintBotSession mints a fresh vv_mcp_* token bound to sessionID, runtime, and optional explicit botID.
func (r *MCPTokenRegistry) MintBotSession(sessionID, runtime, botID string) string {
	sid := strings.TrimSpace(sessionID)
	rt := strings.TrimSpace(runtime)
	bid := strings.TrimSpace(botID)
	if r == nil || sid == "" {
		return ""
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return ""
	}
	tok := gateway.MCPTokenPrefix + hex.EncodeToString(buf[:])

	r.mu.Lock()
	if prev, ok := r.bySession[sid]; ok && prev != "" {
		delete(r.byToken, prev)
	}
	r.bySession[sid] = tok
	r.byToken[tok] = MCPTokenEntry{SessionID: sid, Runtime: rt, BotID: bid}
	r.mu.Unlock()
	return tok
}

// RevokeSession invalidates the active vv_mcp_* token for sessionID, if any.
func (r *MCPTokenRegistry) RevokeSession(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if r == nil || sid == "" {
		return
	}
	r.mu.Lock()
	if prev, ok := r.bySession[sid]; ok {
		delete(r.byToken, prev)
		delete(r.bySession, sid)
	}
	r.mu.Unlock()
}

// RevokeSessionPrefix invalidates all active vv_mcp_* tokens whose session key starts with prefix.
func (r *MCPTokenRegistry) RevokeSessionPrefix(prefix string) {
	if r == nil || prefix == "" {
		return
	}
	r.mu.Lock()
	for sid, tok := range r.bySession {
		if strings.HasPrefix(sid, prefix) {
			delete(r.byToken, tok)
			delete(r.bySession, sid)
		}
	}
	r.mu.Unlock()
}

// Lookup resolves token to its bound session entry.
func (r *MCPTokenRegistry) Lookup(token string) (MCPTokenEntry, bool) {
	tok := strings.TrimSpace(token)
	if r == nil || tok == "" {
		return MCPTokenEntry{}, false
	}
	r.mu.RLock()
	entry, ok := r.byToken[tok]
	r.mu.RUnlock()
	return entry, ok
}

type mcpToolPrepareFunc func(ctx context.Context, m *McpService, arguments json.RawMessage) (
	payload json.RawMessage,
	okResult *oarmcp.ToolCallResult,
	earlyErr *oarmcp.ToolCallResult,
	rpcErr *oarmcp.RpcError,
)

type mcpToolSpec struct {
	namespace   string
	name        string
	description string
	inputSchema json.RawMessage
	epID        protocol.EndpointId
	hasEp       bool
	op          string
	can         []protocol.Caller
	readOnly    bool
	destructive bool
	prepare     mcpToolPrepareFunc
}

var (
	mcpToolSpecs      = buildMcpToolSpecs()
	mcpToolSpecByName = indexMcpToolSpecs(mcpToolSpecs)
)

func indexMcpToolSpecs(specs []mcpToolSpec) map[string]mcpToolSpec {
	out := make(map[string]mcpToolSpec, len(specs))
	for _, s := range specs {
		out[s.name] = s
	}
	return out
}

func allMcpToolDefs() []oarmcp.ToolDef {
	out := make([]oarmcp.ToolDef, 0, len(mcpToolSpecs))
	for _, s := range mcpToolSpecs {
		out = append(out, oarmcp.ToolDef{
			Name:        s.name,
			Description: s.description,
			InputSchema: s.inputSchema,
		})
	}
	return out
}

func authorizeMcpTool(caller gateway.CallerContext, toolName string) *protocol.ApiError {
	spec, ok := mcpToolSpecByName[toolName]
	if !ok {
		return protocol.NewApiError(protocol.BizCodeForbidden, "unknown MCP tool: "+toolName)
	}
	return gateway.AuthorizeAPI(caller, gateway.GatewayAction{
		Kind: gateway.ActionInvokeEndpoint,
		Op:   spec.op,
		Can:  spec.can,
	})
}

func epTool(ns, name, desc, schema string, ep protocol.EndpointId, readOnly, destructive bool, prepare mcpToolPrepareFunc) mcpToolSpec {
	spec := ep.Spec()
	return mcpToolSpec{
		namespace:   ns,
		name:        name,
		description: desc,
		inputSchema: json.RawMessage(schema),
		epID:        ep,
		hasEp:       true,
		op:          spec.Op,
		can:         spec.Can,
		readOnly:    readOnly,
		destructive: destructive,
		prepare:     prepare,
	}
}

func (m *McpService) defaultBotAgentID(ctx context.Context) string {
	return strings.TrimSpace(ActorFrom(ctx).AgentID)
}

func buildMcpToolSpecs() []mcpToolSpec {
	out := make([]mcpToolSpec, 0, 40)
	out = append(out, issueMCPToolSpecs()...)
	out = append(out, noteMCPToolSpecs()...)
	out = append(out, collabOpsMCPToolSpecs()...)
	return out
}

func issueMCPToolSpecs() []mcpToolSpec {
	return []mcpToolSpec{
		epTool("issue", "issue_list",
			"List board issues matching optional filters (status, text, repo, tag, limit, closed, wantsUser).",
			`{"type":"object","properties":{"status":{"type":"string"},"text":{"type":"string"},"repo":{"type":"string"},"tag":{"type":"string"},"limit":{"type":"integer"},"closed":{"type":"boolean"},"wantsUser":{"type":"boolean"}}}`,
			protocol.OpIssueList.ID(), true, false, nil),
		epTool("issue", "issue_get",
			"Fetch a single board issue by ID. Note: description is a short preview excerpt (~140 chars); read the full Markdown or blocks from bodyNoteId via note_read or note_doc_view.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpIssueGet.ID(), true, false, nil),
		epTool("issue", "issue_create",
			"Create a new VibeValley board issue. description Markdown is persisted verbatim into the backing bodyNoteId Doc note.",
			`{"type":"object","required":["title"],"properties":{"title":{"type":"string"},"description":{"type":"string"},"repo":{"type":"string"},"priority":{"type":"string"},"agent":{"type":"string"},"owner":{"type":"object","properties":{"kind":{"type":"string","enum":["user","bot"]},"id":{"type":"string"}}}}}`,
			protocol.OpIssueCreate.ID(), false, false, nil),
		epTool("issue", "issue_update",
			"Update title, description, priority, repo, owner, agent, or tags on an existing issue. description Markdown is persisted verbatim into the backing bodyNoteId Doc note.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"title":{"type":"string"},"description":{"type":"string"},"priority":{"type":"string"},"repo":{"type":"string"},"agent":{"type":"string"},"owner":{"type":"object","properties":{"kind":{"type":"string","enum":["user","bot"]},"id":{"type":"string"}}},"tags":{"type":"array","items":{"type":"string"}}}}`,
			protocol.OpIssueUpdate.ID(), false, false, nil),
		epTool("issue", "issue_status",
			"Transition an issue between board lanes (backlog, todo, in_progress, in_review, done, canceled).",
			`{"type":"object","required":["id","status"],"properties":{"id":{"type":"string"},"status":{"type":"string"},"agent":{"type":"string"}}}`,
			protocol.OpIssueStatusUpdate.ID(), false, false, nil),
		epTool("issue", "issue_delete",
			"Delete an issue by ID.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpIssueDelete.ID(), false, true,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.IssueDeleteInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				res := oarmcp.TextToolResult("deleted " + in.Id)
				return args, &res, nil, nil
			}),
		epTool("issue", "issue_comment",
			"Add a comment to an open board issue.",
			`{"type":"object","required":["id","text"],"properties":{"id":{"type":"string"},"text":{"type":"string"}}}`,
			protocol.OpIssueCommentCreate.ID(), false, false, nil),
		epTool("issue", "issue_comments_list",
			"List comments attached to an issue.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpIssueCommentList.ID(), true, false, nil),
		epTool("issue", "issue_review",
			"Record a review decision (pass=true moves to done, pass=false returns to in_progress with findings).",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"pass":{"type":"boolean"},"findings":{"type":"array","items":{"type":"string"}}}}`,
			protocol.OpIssueReview.ID(), false, false, nil),
		epTool("issue", "issue_acceptance_record",
			"Record a structured finding, pass/fail check verdict, or before/after screenshot pair on an issue's Acceptance Base table (creating one automatically when absent).",
			`{"type":"object","required":["id","action"],"properties":{"id":{"type":"string"},"action":{"type":"string","enum":["add_finding","check_row","attach_compare"]},"rowId":{"type":"string"},"standard":{"type":"string"},"result":{"type":"string","enum":["pending","pass","fail","skipped"]},"proof":{"type":"string"},"side":{"type":"string","enum":["before","after"]},"compareLabel":{"type":"string"},"asset":{"type":"string"}}}`,
			protocol.OpIssueAcceptanceRecord.ID(), false, false, nil),
		epTool("issue", "issue_timeline",
			"Get chronological timeline milestones and token spend for an issue.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpIssueTimelineGet.ID(), true, false, nil),
		epTool("issue", "issue_diff",
			"Inspect local git commits, changed files, and uncommitted edits for an issue's repo.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpIssueDiffGet.ID(), true, false, nil),
		epTool("issue", "issue_digest",
			"Get the morning digest covering active progress, repo health, and pending backlog triage.",
			`{"type":"object","properties":{}}`,
			protocol.OpIssueDigestGet.ID(), true, false, nil),
		epTool("issue", "issue_triage_list",
			"List pending backlog triage suggestions.",
			`{"type":"object","properties":{}}`,
			protocol.OpIssueTriageList.ID(), true, false, nil),
		epTool("issue", "issue_triage_suggest",
			"Create a non-destructive triage suggestion patch for a backlog issue.",
			`{"type":"object","required":["issueId","reason","patch"],"properties":{"issueId":{"type":"string"},"reason":{"type":"string"},"summary":{"type":"string"},"patch":{"type":"object"}}}`,
			protocol.OpIssueTriageSuggest.ID(), false, false, nil),
		epTool("issue", "issue_triage_confirm",
			"Apply a pending backlog triage suggestion by ID.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpIssueTriageConfirm.ID(), false, false, nil),
		epTool("issue", "issue_triage_dismiss",
			"Dismiss a pending backlog triage suggestion by ID.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpIssueTriageDismiss.ID(), false, false,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.BacklogTriageDismissInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				res := oarmcp.TextToolResult("dismissed " + in.Id)
				return args, &res, nil, nil
			}),

	}
}

func noteMCPToolSpecs() []mcpToolSpec {
	return []mcpToolSpec{
		epTool("note", "note_list",
			"List notes by optional channel, issue, or noteType.",
			`{"type":"object","properties":{"channel":{"type":"string"},"issue":{"type":"string"},"noteType":{"type":"string"}}}`,
			protocol.OpNoteList.ID(), true, false, nil),
		epTool("note", "note_get",
			"Fetch metadata for a single note.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpNoteGet.ID(), true, false, nil),
		epTool("note", "note_create",
			"Create a new VibeValley note (default type: doc).",
			`{"type":"object","required":["title"],"properties":{"title":{"type":"string"},"noteType":{"type":"string"},"markdown":{"type":"string"},"content":{"type":"string"},"issue":{"type":"string"},"channel":{"type":"string"}}}`,
			protocol.OpNoteCreate.ID(), false, false,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.NoteRequest](args)
				if err != nil {
					return nil, nil, nil, err
				}
				if in.NoteType == "" {
					in.NoteType = protocol.NoteTypeDoc
				}
				return marshalMcpPayload(in), nil, nil, nil
			}),
		epTool("note", "note_update",
			"Update note metadata (title, parentId, sortOrder, inTree, linked issue).",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"title":{"type":"string"},"parentId":{"type":"string"},"sortOrder":{"type":"integer"},"inTree":{"type":"boolean"},"issue":{"type":"string"}}}`,
			protocol.OpNoteUpdate.ID(), false, false, nil),
		epTool("note", "note_delete",
			"Delete a note by ID.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpNoteDelete.ID(), false, true,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.NoteDeleteInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				res := oarmcp.TextToolResult("deleted " + string(in.ID))
				return args, &res, nil, nil
			}),
		epTool("note", "note_read",
			"Read primary entry content of a note by ID.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"version":{"type":"integer"}}}`,
			protocol.OpNoteContentGet.ID(), true, false, nil),
		epTool("note", "note_doc_view",
			"Read structured block tree of a doc note.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpNoteDocView.ID(), true, false, nil),
		epTool("note", "note_doc_append_block",
			"Append a block (prose, heading, bulleted, numbered, todo, quote, code) to a doc note.",
			`{"type":"object","required":["id","kind","text"],"properties":{"id":{"type":"string"},"kind":{"type":"string"},"text":{"type":"string"},"level":{"type":"integer"},"checked":{"type":"boolean"},"language":{"type":"string"},"afterBlockId":{"type":"string"}}}`,
			protocol.OpNoteDocAppendBlock.ID(), false, false,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[mcpNoteAppendBlockArgs](args)
				if err != nil {
					return nil, nil, nil, err
				}
				blk, bErr := buildMcpDocBlock(in)
				if bErr != nil {
					res := oarmcp.ErrorToolResult(bErr.Error())
					return nil, nil, &res, nil
				}
				return marshalMcpPayload(protocol.NoteDocAppendBlockRequest{
					ID:           in.ID,
					Block:        blk,
					AfterBlockId: in.AfterBlockId,
				}), nil, nil, nil
			}),
		epTool("note", "note_file_list",
			"List files inside a note directory.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpNoteFileList.ID(), true, false, nil),
		epTool("note", "note_file_read",
			"Read a file inside a note directory.",
			`{"type":"object","required":["id","path"],"properties":{"id":{"type":"string"},"path":{"type":"string"}}}`,
			protocol.OpNoteFileGet.ID(), true, false, nil),
		epTool("note", "note_file_write",
			"Write or update a file inside a note directory.",
			`{"type":"object","required":["id","path","content"],"properties":{"id":{"type":"string"},"path":{"type":"string"},"content":{"type":"string"}}}`,
			protocol.OpNoteFileWrite.ID(), false, false,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[mcpNoteFileWriteArgs](args)
				if err != nil {
					return nil, nil, nil, err
				}
				if strings.TrimSpace(string(in.ID)) == "" || strings.TrimSpace(in.Path) == "" {
					res := oarmcp.ErrorToolResult("id and path are required")
					return nil, nil, &res, nil
				}
				return marshalMcpPayload(protocol.NoteFileWriteRequest{
					ID: in.ID,
					Files: []protocol.NoteFileWriteItem{{
						Path:    in.Path,
						Content: in.Content,
					}},
				}), nil, nil, nil
			}),

	}
}

func collabOpsMCPToolSpecs() []mcpToolSpec {
	return []mcpToolSpec{
		epTool("channel", "channel_list",
			"List VibeValley channels.",
			`{"type":"object","properties":{}}`,
			protocol.OpChannelList.ID(), true, false, nil),
		epTool("channel", "channel_messages",
			"List messages in a collaboration channel.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"before":{"type":"integer"},"limit":{"type":"integer"}}}`,
			protocol.OpChannelMessageList.ID(), true, false, nil),
		epTool("channel", "channel_send",
			"Post a message to a collaboration channel.",
			`{"type":"object","required":["id","text"],"properties":{"id":{"type":"string"},"text":{"type":"string"},"replyTo":{"type":"integer"}}}`,
			protocol.OpChannelMessageSend.ID(), false, false,
			func(ctx context.Context, m *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.SayRequest](args)
				if err != nil {
					return nil, nil, nil, err
				}
				in, denyErr := m.prepareMcpChannelSend(ctx, in)
				if denyErr != nil {
					res := oarmcp.ErrorToolResult(denyErr.Message)
					return nil, nil, &res, nil
				}
				res := oarmcp.JSONToolResult(mcpChannelSendResult{
					Ok:      true,
					Channel: in.Id,
					Text:    in.Text,
				})
				return marshalMcpPayload(in), &res, nil, nil
			}),

		// ── Agent / Session ──────────────────────────────────────────────────
		epTool("agent", "agent_list",
			"List configured VibeValley AI bots.",
			`{"type":"object","properties":{}}`,
			protocol.OpAgentList.ID(), true, false, nil),
		epTool("session", "session_list",
			"List active and recent execution sessions.",
			`{"type":"object","properties":{"profile":{"type":"string"},"controller":{"type":"string"},"limit":{"type":"integer"}}}`,
			protocol.OpSessionList.ID(), true, false, nil),

		// ── Cron ─────────────────────────────────────────────────────────────
		epTool("cron", "cron_list",
			"List all scheduled cron tasks configured in VibeValley.",
			`{"type":"object","properties":{}}`,
			protocol.OpCronList.ID(), true, false, nil),
		epTool("cron", "cron_create",
			"Create a scheduled task (reminder, daily briefing, periodic check) that proactively wakes the bot and posts results to a channel. `when` supports {kind:'once', at:<unix_ms>}, {kind:'every', minutes:<n>}, {kind:'daily', time:'HH:MM'}, {kind:'weekly', days:[1..7], time:'HH:MM'}, or {kind:'cron', expr:'0 9 * * *'}.",
			`{
				"type":"object",
				"required":["name","text","when"],
				"properties":{
					"name":{"type":"string","description":"Short human-readable task name"},
					"text":{"type":"string","description":"Prompt or instruction the bot will execute when the schedule fires"},
					"channel":{"type":"string","description":"Target channel ID to post results to (defaults to general)"},
					"agent":{"type":"string","description":"Bot ID to execute the task (defaults to current bot)"},
					"repo":{"type":"string","description":"Optional repository name for workspace context"},
					"tz":{"type":"string","description":"IANA timezone name such as Asia/Shanghai or UTC"},
					"when":{"type":"object","description":"Schedule specification: {kind:'once'|'every'|'daily'|'weekly'|'cron', ...}"}
				}
			}`,
			protocol.OpCronCreate.ID(), false, false,
			func(ctx context.Context, m *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.CronRequest](args)
				if err != nil {
					return nil, nil, nil, err
				}
				if in.Agent == nil || strings.TrimSpace(*in.Agent) == "" {
					if aid := m.defaultBotAgentID(ctx); aid != "" {
						in.Agent = &aid
					}
				}
				return marshalMcpPayload(in), nil, nil, nil
			}),
		epTool("cron", "cron_update",
			"Enable or disable an existing scheduled cron task by id.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"},"enabled":{"type":"boolean"}}}`,
			protocol.OpCronUpdate.ID(), false, false,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.CronUpdateInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				res := oarmcp.TextToolResult("updated cron " + in.Id)
				return args, &res, nil, nil
			}),
		epTool("cron", "cron_delete",
			"Permanently delete a scheduled cron task by id.",
			`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`,
			protocol.OpCronDelete.ID(), false, true,
			func(_ context.Context, _ *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.CronDeleteInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				res := oarmcp.TextToolResult("deleted cron " + in.Id)
				return args, &res, nil, nil
			}),

		// ── Memory ───────────────────────────────────────────────────────────
		epTool("memory", "memory_list",
			"List or search saved long-term memories (defaults to current bot when invoked by a bot).",
			`{"type":"object","properties":{"agent":{"type":"string"},"repo":{"type":"string"},"text":{"type":"string"}}}`,
			protocol.OpMemorySearch.ID(), true, false,
			func(ctx context.Context, m *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.MemorySearchInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				if in.Agent == nil || strings.TrimSpace(*in.Agent) == "" {
					if aid := m.defaultBotAgentID(ctx); aid != "" {
						in.Agent = &aid
					} else {
						in.Agent = nil
					}
				}
				return marshalMcpPayload(in), nil, nil, nil
			}),
		epTool("memory", "memory_save",
			"Save a durable long-term memory (user preference, decision, recurring habit, or project fact) so the bot remembers it across future conversations.",
			`{
				"type":"object",
				"required":["text"],
				"properties":{
					"agent":{"type":"string","description":"Bot ID (defaults to current bot)"},
					"text":{"type":"string","description":"Concise memory statement to remember"},
					"scope":{"type":"string","enum":["agent","repo","farm"],"description":"Visibility scope"},
					"repo":{"type":"string","description":"Optional repo name when scope is repo"}
				}
			}`,
			protocol.OpMemoryCreate.ID(), false, false,
			func(ctx context.Context, m *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.MemoryCreateInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				if strings.TrimSpace(in.Agent) == "" {
					in.Agent = m.defaultBotAgentID(ctx)
				}
				return marshalMcpPayload(in), nil, nil, nil
			}),
		epTool("memory", "memory_delete",
			"Delete an outdated or incorrect long-term memory by memory id.",
			`{"type":"object","required":["memory"],"properties":{"agent":{"type":"string","description":"Bot ID (defaults to current bot)"},"memory":{"type":"string","description":"Memory ID to delete"}}}`,
			protocol.OpMemoryDelete.ID(), false, true,
			func(ctx context.Context, m *McpService, args json.RawMessage) (json.RawMessage, *oarmcp.ToolCallResult, *oarmcp.ToolCallResult, *oarmcp.RpcError) {
				in, err := decodeMcpArgs[protocol.MemoryDeleteInput](args)
				if err != nil {
					return nil, nil, nil, err
				}
				if strings.TrimSpace(in.Agent) == "" {
					in.Agent = m.defaultBotAgentID(ctx)
				}
				res := oarmcp.TextToolResult("deleted memory " + in.Memory)
				return marshalMcpPayload(in), &res, nil, nil
			}),

		// ── Resource ─────────────────────────────────────────────────────────
		{
			namespace:   "resource",
			name:        "resource_read",
			description: "Read any vv://, vibevalley://, or skill:// MCP resource URI.",
			inputSchema: json.RawMessage(`{"type":"object","required":["uri"],"properties":{"uri":{"type":"string"}}}`),
			op:          "mcp.resource.read",
			can:         []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerBot},
			readOnly:    true,
		},
	}
}

func (m *McpService) dispatchTool(ctx context.Context, reqCtx *oarmcp.RequestContext, name string, arguments json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	if name == "resource_read" {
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
	}

	spec, ok := mcpToolSpecByName[name]
	if !ok || !spec.hasEp {
		return oarmcp.ToolCallResult{}, oarmcp.MethodNotFound("unknown tool: " + name)
	}

	payload := arguments
	var okResult *oarmcp.ToolCallResult
	if spec.prepare != nil {
		var earlyErr *oarmcp.ToolCallResult
		var rpcErr *oarmcp.RpcError
		payload, okResult, earlyErr, rpcErr = spec.prepare(ctx, m, arguments)
		if rpcErr != nil {
			return oarmcp.ToolCallResult{}, rpcErr
		}
		if earlyErr != nil {
			return *earlyErr, nil
		}
	}

	raw, apiErr := m.executeEndpoint(ctx, spec.epID, payload)
	if apiErr != nil {
		return oarmcp.ErrorToolResult(apiErr.Message), nil
	}
	if okResult != nil {
		return *okResult, nil
	}
	return rawJSONToolResult(raw), nil
}

func (m *McpService) authorizeResourceEndpoint(ctx context.Context, epID protocol.EndpointId) *oarmcp.RpcError {
	meta := mcpMetaFromContext(ctx)
	spec := epID.Spec()
	if apiErr := gateway.AuthorizeAPI(meta.caller, gateway.GatewayAction{
		Kind: gateway.ActionInvokeEndpoint,
		Op:   spec.Op,
		Can:  spec.Can,
	}); apiErr != nil {
		return oarmcp.InvalidRequest(fmt.Sprintf("forbidden: %s", apiErr.Message))
	}
	return nil
}
