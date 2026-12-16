package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

const (
	// HeaderMCPCaller selects the effective protocol caller role ("user", "orchestrator", "session", "remote").
	HeaderMCPCaller = "x-vibevalley-caller"
	// HeaderMCPSessionID isolates per-session schema disclosure tracking across concurrent MCP clients.
	HeaderMCPSessionID = "x-vibevalley-session-id"
	// HeaderMCPAgentID optionally identifies the acting agent for activity attribution.
	HeaderMCPAgentID = "x-vibevalley-agent"
)

type mcpRequestMeta struct {
	sessionKey string
	caller     gateway.CallerContext
	actor      actor.Context
}

type mcpMetaKey struct{}
type mcpReqCtxKey struct{}

func withMcpReqCtx(ctx context.Context, reqCtx *oarmcp.RequestContext) context.Context {
	if reqCtx == nil {
		return ctx
	}
	return context.WithValue(ctx, mcpReqCtxKey{}, reqCtx)
}

func mcpReqCtxFromContext(ctx context.Context) *oarmcp.RequestContext {
	if ctx != nil {
		if rc, ok := ctx.Value(mcpReqCtxKey{}).(*oarmcp.RequestContext); ok {
			return rc
		}
	}
	return nil
}

func withMcpRequestMeta(ctx context.Context, headers map[string]string) context.Context {
	meta := parseMcpRequestMeta(headers)
	ctx = actor.With(ctx, meta.actor)
	return context.WithValue(ctx, mcpMetaKey{}, meta)
}

func mcpMetaFromContext(ctx context.Context) mcpRequestMeta {
	if ctx != nil {
		if m, ok := ctx.Value(mcpMetaKey{}).(mcpRequestMeta); ok {
			return m
		}
	}
	return mcpRequestMeta{
		sessionKey: "default",
		caller:     gateway.LocalOwnerContext(),
		actor:      actor.SoloOwner(),
	}
}

// stampMcpChannelSender attributes MCP channel_send calls coming from an OAR session
// or orchestrator to their true agent:<id> identity so bots never spoof human users or echo-loop.
func (m *McpService) stampMcpChannelSender(ctx context.Context, in protocol.SayRequest) protocol.SayRequest {
	meta := mcpMetaFromContext(ctx)
	isAgentCaller := meta.caller.Caller == protocol.CallerSession ||
		meta.caller.Caller == protocol.CallerOrchestrator ||
		meta.actor.SessionID != "" ||
		meta.actor.AgentID != ""
	if !isAgentCaller {
		return in
	}
	agentID := strings.TrimSpace(meta.actor.AgentID)
	if agentID == "" && meta.actor.SessionID != "" && m.agents != nil {
		if sess, apiErr := m.agents.SessionGet(ctx, meta.actor.SessionID); apiErr == nil && sess.Profile != nil {
			agentID = strings.TrimSpace(*sess.Profile)
		}
	}
	if agentID == "" && meta.caller.Caller == protocol.CallerOrchestrator {
		agentID = protocol.DefaultOrchestrator
	}
	if agentID == "" {
		return in
	}
	from := protocol.ParticipantAgent(agentID)
	in.From = &from
	idCopy := agentID
	in.Agent = &idCopy
	if in.FromName == nil || strings.TrimSpace(*in.FromName) == "" {
		name := agentID
		if m.agents != nil {
			if ag, ok := m.agents.ResolveChannelAgent(ctx, agentID); ok && strings.TrimSpace(ag.Name) != "" {
				name = strings.TrimSpace(ag.Name)
			}
		}
		in.FromName = &name
	}
	return in
}

func parseMcpRequestMeta(headers map[string]string) mcpRequestMeta {
	get := func(want string) string {
		for k, v := range headers {
			if strings.EqualFold(k, want) {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}

	caller := resolveMcpCaller(get(HeaderMCPCaller))
	rawSessionID := get(HeaderMCPSessionID)
	sessionKey := rawSessionID
	if sessionKey == "" {
		sessionKey = get("mcp-session-id")
	}
	if sessionKey == "" {
		sessionKey = "caller:" + string(caller.Caller)
	}
	act := actor.SoloOwner()
	act.SessionID = rawSessionID
	act.AgentID = get(HeaderMCPAgentID)
	return mcpRequestMeta{
		sessionKey: sessionKey,
		caller:     caller,
		actor:      act,
	}
}

func resolveMcpCaller(raw string) gateway.CallerContext {
	base := gateway.LocalOwnerContext()
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "user":
		return base
	case "orchestrator":
		base.Caller = protocol.CallerOrchestrator
		base.Client = "mcp-orchestrator"
		return base
	case "session":
		base.Caller = protocol.CallerSession
		base.Client = "mcp-session"
		return base
	case "remote":
		return gateway.RemoteDeviceContext("mcp-remote", protocol.ScopeRemoteClient)
	default:
		// Fail closed on unrecognized caller role: treat as lowest-privilege session caller.
		base.Caller = protocol.CallerSession
		base.Client = "mcp-unknown"
		return base
	}
}

type mcpToolPolicy struct {
	namespace string
	op        string
	can       []protocol.Caller
}

var mcpToolPolicies = buildMcpToolPolicies()

func buildMcpToolPolicies() map[string]mcpToolPolicy {
	fromEndpoint := func(ns string, id protocol.EndpointId) mcpToolPolicy {
		spec := id.Spec()
		return mcpToolPolicy{
			namespace: ns,
			op:        spec.Op,
			can:       spec.Can,
		}
	}
	return map[string]mcpToolPolicy{
		"issue_list":            fromEndpoint("issue", protocol.EndpointIssueList),
		"issue_get":             fromEndpoint("issue", protocol.EndpointIssueGet),
		"issue_create":          fromEndpoint("issue", protocol.EndpointIssueCreate),
		"issue_update":          fromEndpoint("issue", protocol.EndpointIssueUpdate),
		"issue_status":          fromEndpoint("issue", protocol.EndpointIssueStatusUpdate),
		"issue_delete":          fromEndpoint("issue", protocol.EndpointIssueDelete),
		"issue_comment":         fromEndpoint("issue", protocol.EndpointIssueCommentCreate),
		"issue_comments_list":   fromEndpoint("issue", protocol.EndpointIssueCommentList),
		"issue_review":          fromEndpoint("issue", protocol.EndpointIssueReview),
		"issue_timeline":        fromEndpoint("issue", protocol.EndpointIssueTimelineGet),
		"issue_diff":            fromEndpoint("issue", protocol.EndpointIssueDiffGet),
		"issue_digest":          fromEndpoint("issue", protocol.EndpointIssueDigestGet),
		"issue_triage_list":     fromEndpoint("issue", protocol.EndpointIssueTriageList),
		"issue_triage_suggest":  fromEndpoint("issue", protocol.EndpointIssueTriageSuggest),
		"issue_triage_confirm":  fromEndpoint("issue", protocol.EndpointIssueTriageConfirm),
		"issue_triage_dismiss":  fromEndpoint("issue", protocol.EndpointIssueTriageDismiss),
		"note_list":             fromEndpoint("note", protocol.EndpointNoteList),
		"note_get":              fromEndpoint("note", protocol.EndpointNoteGet),
		"note_create":           fromEndpoint("note", protocol.EndpointNoteCreate),
		"note_update":           fromEndpoint("note", protocol.EndpointNoteUpdate),
		"note_delete":           fromEndpoint("note", protocol.EndpointNoteDelete),
		"note_read":             fromEndpoint("note", protocol.EndpointNoteContentGet),
		"note_doc_view":         fromEndpoint("note", protocol.EndpointNoteDocView),
		"note_doc_append_block": fromEndpoint("note", protocol.EndpointNoteDocAppendBlock),
		"note_file_list":        fromEndpoint("note", protocol.EndpointNoteFileList),
		"note_file_read":        fromEndpoint("note", protocol.EndpointNoteFileGet),
		"note_file_write":       fromEndpoint("note", protocol.EndpointNoteFileWrite),
		"channel_list":          fromEndpoint("channel", protocol.EndpointChannelList),
		"channel_messages":      fromEndpoint("channel", protocol.EndpointChannelMessageList),
		"channel_send":          fromEndpoint("channel", protocol.EndpointChannelMessageSend),
		"agent_list":            fromEndpoint("agent", protocol.EndpointAgentList),
		"session_list":          fromEndpoint("agent", protocol.EndpointSessionList),
		"cron_list": {
			namespace: "cron",
			op:        protocol.EndpointCronList.Op(),
			can:       []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerOrchestrator, protocol.CallerSession},
		},
		"cron_create": {
			namespace: "cron",
			op:        protocol.EndpointCronCreate.Op(),
			can:       []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerOrchestrator, protocol.CallerSession},
		},
		"cron_update": {
			namespace: "cron",
			op:        protocol.EndpointCronUpdate.Op(),
			can:       []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerOrchestrator, protocol.CallerSession},
		},
		"cron_delete": {
			namespace: "cron",
			op:        protocol.EndpointCronDelete.Op(),
			can:       []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerOrchestrator, protocol.CallerSession},
		},
		"memory_list": {
			namespace: "memory",
			op:        protocol.EndpointMemoryList.Op(),
			can:       []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerOrchestrator, protocol.CallerSession},
		},
		"memory_save": {
			namespace: "memory",
			op:        protocol.EndpointMemoryCreate.Op(),
			can:       []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerOrchestrator, protocol.CallerSession},
		},
		"memory_delete": {
			namespace: "memory",
			op:        protocol.EndpointMemoryDelete.Op(),
			can:       []protocol.Caller{protocol.CallerUser, protocol.CallerRemote, protocol.CallerOrchestrator, protocol.CallerSession},
		},
		"resource_read": {
			namespace: "resource",
			op:        "mcp.resource.read",
			can: []protocol.Caller{
				protocol.CallerUser,
				protocol.CallerRemote,
				protocol.CallerOrchestrator,
				protocol.CallerSession,
			},
		},
	}
}

func authorizeMcpTool(caller gateway.CallerContext, toolName string) *protocol.ApiError {
	pol, ok := mcpToolPolicies[toolName]
	if !ok {
		return nil
	}
	return gateway.AuthorizeAPI(caller, gateway.GatewayAction{
		Kind: gateway.ActionInvokeEndpoint,
		Op:   pol.op,
		Can:  pol.can,
	})
}

var mcpGatewayToolDefs = []oarmcp.ToolDef{
	{
		Name:        vivianplugin.GatewayToolListName,
		Description: "Discover available VibeValley and Vivian plugin tools. Call with {} or {namespace} to browse names without schemas; call with {namespace, tool} to inspect one tool's full inputSchema before invoking vv_call_tool.",
		InputSchema: vivianplugin.GatewayListToolsSchema,
	},
	{
		Name:        vivianplugin.GatewayToolCallName,
		Description: "Invoke a VibeValley or Vivian plugin tool discovered via vv_list_tools. Schema inspection via vv_list_tools({namespace, tool}) is required before calling.",
		InputSchema: vivianplugin.GatewayCallToolSchema,
	},
}

// initGateway wires the unified 2-tool progressive gateway spanning built-in
// VibeValley tools (filtered by caller RBAC), pure-Go Browser/Computer engines,
// and live Vivian JS/TS plugins.
func (m *McpService) initGateway() {
	m.gateway = vivianplugin.NewGateway(
		vivianplugin.GatewaySourceFunc(m.builtinGatewayTools),
		vivianplugin.GatewaySourceFunc(m.crewGatewayTools),
		vivianplugin.GatewaySourceFunc(m.browserGatewayTools),
		vivianplugin.GatewaySourceFunc(m.computerGatewayTools),
		vivianplugin.GatewaySourceFunc(m.pluginGatewayTools),
	)
}

func (m *McpService) browserGatewayTools(ctx context.Context) []vivianplugin.GatewayToolEntry {
	if m.browser == nil {
		return nil
	}
	meta := mcpMetaFromContext(ctx)
	if meta.caller.Caller == protocol.CallerRemote {
		return nil
	}
	return vivianplugin.NewBrowserGatewaySource(m.browser, m.artifactDir).GatewayTools(ctx)
}

func (m *McpService) computerGatewayTools(ctx context.Context) []vivianplugin.GatewayToolEntry {
	if m.computer == nil {
		return nil
	}
	meta := mcpMetaFromContext(ctx)
	if meta.caller.Caller == protocol.CallerRemote {
		return nil
	}
	return vivianplugin.NewComputerGatewaySource(m.computer, m.artifactDir).GatewayTools(ctx)
}

func buildEmbeddedMcpSkillCatalog() *oarmcp.SkillCatalog {
	catalog := oarmcp.NewSkillCatalog()
	type catalogSource struct {
		prefix    string
		namespace string
	}
	for _, src := range []catalogSource{
		{prefix: "note/types", namespace: "note"},
		{prefix: "agent/skills", namespace: "agent"},
		{prefix: "orchestrator/skills", namespace: "orchestrator"},
	} {
		raw, err := assets.ListSkills(src.prefix)
		if err != nil || len(raw) == 0 {
			continue
		}
		entries := make([]oarmcp.EmbeddedSkillEntry, 0, len(raw))
		trimHead := src.prefix + "/"
		for _, item := range raw {
			rel := strings.TrimPrefix(item.Path, trimHead)
			if rel == "" || rel == item.Path {
				continue
			}
			entries = append(entries, oarmcp.EmbeddedSkillEntry{
				Path:    rel,
				Content: item.Content,
			})
		}
		if len(entries) > 0 {
			catalog.Merge(oarmcp.FromEmbeddedEntries(src.namespace, entries))
		}
	}
	return catalog
}

// SetPluginManager attaches or replaces the live Vivian plugin Manager exposed
// through the MCP progressive 2-tool gateway.
func (m *McpService) SetPluginManager(mgr *vivianplugin.Manager) {
	m.pluginsMu.Lock()
	m.plugins = mgr
	m.pluginsMu.Unlock()
}

// PluginManager returns the currently attached Vivian plugin Manager, if any.
func (m *McpService) PluginManager() *vivianplugin.Manager {
	m.pluginsMu.RLock()
	defer m.pluginsMu.RUnlock()
	return m.plugins
}

// ResolveInstructions implements oarmcp.McpHandler, returning a compact,
// RBAC-filtered capability summary and Vivian plugin roster during MCP `initialize`
// so external agents immediately know when to call vv_list_tools / vv_call_tool.
func (m *McpService) ResolveInstructions(ctx context.Context, _ *oarmcp.RequestContext) string {
	meta := mcpMetaFromContext(ctx)
	byNS := make(map[string][]string)
	nsOrder := []string{"issue", "note", "channel", "cron", "memory", "agent", "resource"}
	for _, def := range allMcpToolDefs() {
		if authorizeMcpTool(meta.caller, def.Name) != nil {
			continue
		}
		ns := mcpToolPolicies[def.Name].namespace
		if ns == "" {
			ns = "core"
		}
		byNS[ns] = append(byNS[ns], def.Name)
	}

	var b strings.Builder
	b.WriteString("VibeValley exposes all platform and plugin tools via a 2-tool progressive gateway (`vv_list_tools` + `vv_call_tool`).\n")
	b.WriteString("Workflow: 1) Call `vv_list_tools({namespace, tool})` or `vv_list_tools({namespace, tools:[...]})` to inspect inputSchema(s); 2) Call `vv_call_tool({namespace, tool, args})`.\n")
	b.WriteString("Available VibeValley namespaces:\n")
	for _, ns := range nsOrder {
		names := byNS[ns]
		if len(names) == 0 {
			continue
		}
		fmt.Fprintf(&b, "- `%s`: %s\n", ns, strings.Join(names, ", "))
	}
	if meta.caller.Caller != protocol.CallerRemote {
		if m.agents != nil && len(m.agents.CrewMcpToolDefs()) > 0 {
			b.WriteString("- `crew`: runtimes, run, spawn, send, wait, list, interrupt, close (delegate tasks across heterogeneous local coding agents)\n")
		}
		if m.browser != nil {
			b.WriteString("- `browser`: browser_navigate, browser_snapshot, browser_click, browser_type, browser_select, browser_scroll, browser_press, browser_wait, browser_screenshot, browser_tabs, browser_tab_open, browser_tab_switch, browser_tab_close, browser_console, browser_network\n")
		}
		if m.computer != nil {
			b.WriteString("- `computer`: computer_permissions, computer_displays, computer_windows, computer_ax_snapshot, computer_screenshot, computer_click, computer_move, computer_scroll, computer_type, computer_key, computer_focus_app, computer_kill_switch\n")
		}
	}
	if mgr := m.PluginManager(); mgr != nil {
		if roster := mgr.FormatRoster(16, 2000); roster != "" {
			b.WriteByte('\n')
			b.WriteString(roster)
		}
	}
	return strings.TrimSpace(b.String())
}

// Gateway returns the underlying progressive 2-tool Gateway (useful for inspection and compaction resets).
func (m *McpService) Gateway() *vivianplugin.Gateway {
	return m.gateway
}

// NativeGatewaySource returns a GatewaySource exposing all RBAC-filtered native
// VibeValley MCP tools in-process (zero HTTP overhead for Vivian's GatewayExtension).
func (m *McpService) NativeGatewaySource() vivianplugin.GatewaySource {
	return vivianplugin.GatewaySourceFunc(m.builtinGatewayTools)
}

func (m *McpService) resolveSessionActorName(ctx context.Context, sessionID string) string {
	if m == nil || m.agents == nil || strings.TrimSpace(sessionID) == "" {
		return ""
	}
	sess, apiErr := m.agents.SessionGet(ctx, strings.TrimSpace(sessionID))
	if apiErr != nil {
		return ""
	}
	if sess.Profile != nil && strings.TrimSpace(*sess.Profile) != "" {
		return strings.TrimSpace(*sess.Profile)
	}
	if strings.TrimSpace(sess.Name) != "" {
		return strings.TrimSpace(sess.Name)
	}
	return strings.TrimSpace(sess.Runtime)
}

func (m *McpService) pluginGatewayTools(ctx context.Context) []vivianplugin.GatewayToolEntry {
	mgr := m.PluginManager()
	if mgr == nil {
		return nil
	}
	return vivianplugin.PluginGatewaySource{Manager: mgr}.GatewayTools(ctx)
}

func (m *McpService) builtinGatewayTools(ctx context.Context) []vivianplugin.GatewayToolEntry {
	meta := mcpMetaFromContext(ctx)
	defs := allMcpToolDefs()
	out := make([]vivianplugin.GatewayToolEntry, 0, len(defs))
	for _, def := range defs {
		if authorizeMcpTool(meta.caller, def.Name) != nil {
			continue
		}
		pol := mcpToolPolicies[def.Name]
		ns := pol.namespace
		if ns == "" {
			ns = "core"
		}
		toolName := def.Name
		readOnly := isReadOnlyMcpTool(toolName)
		destructive := isDestructiveMcpTool(toolName)
		out = append(out, vivianplugin.GatewayToolEntry{
			Namespace:   ns,
			Name:        toolName,
			Description: def.Description,
			InputSchema: def.InputSchema,
			ReplaySafe:  readOnly,
			ReadOnly:    readOnly,
			Destructive: destructive,
			Execute: func(execCtx context.Context, args json.RawMessage, toolCtx *core.ToolContext) core.ToolOutput {
				cur := actor.From(execCtx)
				changed := false
				if cur.SessionID == "" && toolCtx != nil && strings.TrimSpace(toolCtx.ConversationID) != "" {
					cur.SessionID = strings.TrimSpace(toolCtx.ConversationID)
					changed = true
				}
				if cur.AgentID == "" && cur.SessionID != "" {
					if resolved := m.resolveSessionActorName(execCtx, cur.SessionID); resolved != "" {
						cur.AgentID = resolved
						changed = true
					}
				}
				if changed {
					execCtx = actor.With(execCtx, cur)
				}
				res, rpcErr := m.dispatchTool(execCtx, mcpReqCtxFromContext(execCtx), toolName, args)
				if rpcErr != nil {
					return core.ToolOutputError(rpcErr.Message)
				}
				return toolCallResultToOutput(res)
			},
		})
	}
	return out
}

func isReadOnlyMcpTool(name string) bool {
	switch name {
	case "issue_list", "issue_get", "issue_comments_list", "issue_timeline", "issue_diff", "issue_digest", "issue_triage_list",
		"note_list", "note_get", "note_read", "note_doc_view", "note_file_list", "note_file_read",
		"channel_list", "channel_messages", "cron_list", "memory_list", "agent_list", "session_list", "resource_read":
		return true
	default:
		return false
	}
}

func isDestructiveMcpTool(name string) bool {
	switch name {
	case "issue_delete", "note_delete", "cron_delete", "memory_delete":
		return true
	default:
		return false
	}
}

func (m *McpService) listToolsForRequest() []oarmcp.ToolDef {
	out := make([]oarmcp.ToolDef, len(mcpGatewayToolDefs))
	copy(out, mcpGatewayToolDefs)
	return out
}

func (m *McpService) callToolWithGateway(ctx context.Context, reqCtx *oarmcp.RequestContext, name string, arguments json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	ctx = withMcpReqCtx(ctx, reqCtx)
	meta := mcpMetaFromContext(ctx)

	switch name {
	case vivianplugin.GatewayToolListName:
		var in vivianplugin.ListToolsInput
		if len(arguments) > 0 {
			if err := json.Unmarshal(arguments, &in); err != nil {
				return oarmcp.ErrorToolResult("invalid vv_list_tools arguments: " + err.Error()), nil
			}
		}
		return outputToToolCallResult(m.gateway.ListTools(ctx, meta.sessionKey, in)), nil

	case vivianplugin.GatewayToolCallName:
		if ns, targetTool, _, ok := vivianplugin.ResolveCallIdentity(arguments); ok {
			if (ns == "browser" || ns == "computer" || ns == "crew") && meta.caller.Caller == protocol.CallerRemote {
				return oarmcp.ErrorToolResult("forbidden: local browser, computer, and crew execution is not available to remote callers"), nil
			}
			if !strings.HasPrefix(ns, "plugin:") && ns != "browser" && ns != "computer" && ns != "crew" {
				if apiErr := authorizeMcpTool(meta.caller, targetTool); apiErr != nil {
					return oarmcp.ErrorToolResult(fmt.Sprintf("forbidden: %s", apiErr.Message)), nil
				}
			}
		}
		var in vivianplugin.CallToolInput
		if err := json.Unmarshal(arguments, &in); err != nil {
			return oarmcp.ErrorToolResult("invalid vv_call_tool arguments: " + err.Error()), nil
		}
		tctx := &core.ToolContext{ConversationID: meta.sessionKey}
		return outputToToolCallResult(m.gateway.CallTool(ctx, meta.sessionKey, in, tctx)), nil
	default:
		return oarmcp.ToolCallResult{}, oarmcp.MethodNotFound("unknown tool: " + name + "; use vv_list_tools and vv_call_tool")
	}
}

func outputToToolCallResult(out core.ToolOutput) oarmcp.ToolCallResult {
	if out.IsError {
		return oarmcp.ErrorToolResult(out.Text)
	}
	return oarmcp.TextToolResult(out.Text)
}

func toolCallResultToOutput(res oarmcp.ToolCallResult) core.ToolOutput {
	parts := make([]string, 0, len(res.Content))
	for _, block := range res.Content {
		if block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return core.ToolOutput{
		Text:    strings.Join(parts, "\n"),
		IsError: res.IsError,
	}
}
