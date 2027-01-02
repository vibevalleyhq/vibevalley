package server

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/agent/plugin"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

type mcpRequestMeta struct {
	sessionKey       string
	caller           gateway.CallerContext
	actor            ActorContext
	unprofiled       bool
	sessionChannelID string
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

func withMcpMeta(ctx context.Context, meta mcpRequestMeta) context.Context {
	ctx = WithActor(ctx, meta.actor)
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
		actor:      SoloOwnerActor(),
	}
}

// Tokens returns the per-session MCP token registry used to mint and revoke vv_mcp_* bearer tokens.
func (m *McpService) Tokens() *MCPTokenRegistry {
	return m.tokens
}

// AuthenticateMCPToken validates a vv_mcp_* bearer token against the live session token registry.
func (m *McpService) AuthenticateMCPToken(token string) (gateway.MCPTokenIdentity, bool) {
	entry, ok := m.tokens.Lookup(token)
	if !ok {
		return gateway.MCPTokenIdentity{}, false
	}
	return gateway.MCPTokenIdentity{
		SessionID: entry.SessionID,
		Runtime:   entry.Runtime,
		BotID:     entry.BotID,
	}, true
}

func (m *McpService) resolveBotSessionMeta(ctx context.Context, sessionID, runtime, explicitBotID string) mcpRequestMeta {
	sid := strings.TrimSpace(sessionID)
	rt := strings.TrimSpace(runtime)
	bid := strings.TrimSpace(explicitBotID)
	act := SoloOwnerActor()
	act.SessionID = sid

	meta := mcpRequestMeta{
		sessionKey: cmp.Or(sid, "bot:"+cmp.Or(rt, "runtime")),
		caller:     gateway.BotSessionContextWithBot(sid, rt, bid),
		actor:      act,
		unprofiled: true,
	}

	if bid != "" {
		meta.actor.AgentID = bid
		meta.unprofiled = false
	}

	if sid != "" && m != nil && m.agents != nil {
		if sess, apiErr := m.agents.SessionGet(ctx, sid); apiErr == nil {
			if bid == "" {
				if sess.Profile != nil && strings.TrimSpace(*sess.Profile) != "" {
					meta.actor.AgentID = strings.TrimSpace(*sess.Profile)
					meta.unprofiled = false
				} else {
					meta.actor.AgentID = cmp.Or(rt, strings.TrimSpace(sess.Runtime), "bot")
					meta.unprofiled = true
				}
			}
			if sess.Subject != nil && sess.Subject.Kind == protocol.SessionSubjectKindChannel {
				meta.sessionChannelID = strings.TrimSpace(sess.Subject.Id)
			} else if len(sess.Bindings) > 0 && sess.Bindings[0].Kind == protocol.ContextRefKindChannel {
				meta.sessionChannelID = strings.TrimSpace(sess.Bindings[0].Id)
			}
		}
	}
	if meta.actor.AgentID == "" {
		meta.actor.AgentID = cmp.Or(rt, "bot")
	}
	return meta
}

// BindBotSessionContext attaches CallerBot + bot ActorContext for an in-process
// runtime session (e.g. Vivian's GatewayExtension) so in-process tool calls match
// external /mcp token-bound sessions identically.
func (m *McpService) BindBotSessionContext(ctx context.Context, sessionID, runtime string) context.Context {
	meta := m.resolveBotSessionMeta(ctx, sessionID, runtime, "")
	return withMcpMeta(ctx, meta)
}

func (m *McpService) resolveMetaFromRequest(ctx context.Context, headers map[string]string, bearerToken string) (mcpRequestMeta, bool) {
	mcpSessHeader := ""
	for k, v := range headers {
		if strings.EqualFold(k, "mcp-session-id") {
			mcpSessHeader = strings.TrimSpace(v)
			break
		}
	}

	if caller, ok := gateway.CallerContextFrom(ctx); ok {
		switch caller.Principal.Kind {
		case gateway.PrincipalBotSession:
			return m.resolveBotSessionMeta(ctx, caller.Principal.SessionID, caller.Principal.Scope, caller.Principal.BotID), true
		case gateway.PrincipalTeamUser:
			var act ActorContext
			if m.router != nil {
				act = m.router.actorFromCaller(caller)
			} else {
				act = ActorContext{
					UserID:      caller.UserID(),
					Handle:      cmp.Or(caller.Principal.UserHandle, caller.UserID()),
					DisplayName: cmp.Or(caller.Principal.DisplayName, caller.Principal.UserHandle, "User"),
					Role:        caller.EffectiveRole(),
					TokenID:     caller.Principal.TokenID,
					IsTeam:      true,
				}
			}
			return mcpRequestMeta{
				sessionKey: cmp.Or(mcpSessHeader, "user:"+act.UserID),
				caller:     caller,
				actor:      act,
			}, true
		default:
			return mcpRequestMeta{
				sessionKey: cmp.Or(mcpSessHeader, "caller:"+string(caller.Caller)),
				caller:     caller,
				actor:      SoloOwnerActor(),
			}, true
		}
	}

	if strings.HasPrefix(bearerToken, gateway.MCPTokenPrefix) {
		entry, ok := m.tokens.Lookup(bearerToken)
		if !ok {
			return mcpRequestMeta{}, false
		}
		return m.resolveBotSessionMeta(ctx, entry.SessionID, entry.Runtime, entry.BotID), true
	}

	// Direct in-process unit test calls without HTTP gateway: preserve any pre-bound
	// mcpRequestMeta, otherwise default to LocalOwnerContext (never reading spoofable
	// X-VibeValley-Caller / X-VibeValley-Session-Id / X-VibeValley-Agent headers).
	if ctx != nil {
		if existing, ok := ctx.Value(mcpMetaKey{}).(mcpRequestMeta); ok {
			return existing, true
		}
	}
	return mcpRequestMeta{
		sessionKey: cmp.Or(mcpSessHeader, "default"),
		caller:     gateway.LocalOwnerContext(),
		actor:      SoloOwnerActor(),
	}, true
}

// prepareMcpChannelSend enforces unprofiled coding session channel boundaries
// and stamps display name for profiled bot callers (channelService.Send derives
// the authoritative sender identity strictly from ActorFrom(ctx).AgentID).
func (m *McpService) prepareMcpChannelSend(ctx context.Context, in protocol.SayRequest) (protocol.SayRequest, *protocol.ApiError) {
	meta := mcpMetaFromContext(ctx)
	if meta.unprofiled {
		if meta.sessionChannelID == "" || in.Id != meta.sessionChannelID {
			return in, protocol.NewApiError(protocol.BizCodeForbidden, "forbidden: unprofiled coding session cannot post to channels")
		}
	}
	if meta.caller.Caller == protocol.CallerBot && !meta.unprofiled && strings.TrimSpace(meta.actor.AgentID) != "" {
		agentID := strings.TrimSpace(meta.actor.AgentID)
		name := agentID
		if m.agents != nil {
			if ag, ok := m.agents.ResolveChannelAgent(ctx, agentID); ok && strings.TrimSpace(ag.Name) != "" {
				name = strings.TrimSpace(ag.Name)
			}
		}
		in.FromName = &name
	}
	return in, nil
}

var mcpGatewayToolDefs = []oarmcp.ToolDef{
	{
		Name:        plugin.GatewayToolListName,
		Description: "Discover available VibeValley and Vivian plugin tools. Call with {} or {namespace} to browse names without schemas; call with {namespace, tool} to inspect one tool's full inputSchema before invoking vv_call_tool.",
		InputSchema: plugin.GatewayListToolsSchema,
		Annotations: &oarmcp.ToolAnnotations{
			ReadOnlyHint:   new(true),
			IdempotentHint: new(true),
		},
	},
	{
		Name:        plugin.GatewayToolCallName,
		Description: "Invoke a VibeValley or Vivian plugin tool discovered via vv_list_tools. Schema inspection via vv_list_tools({namespace, tool}) is required before calling.",
		InputSchema: plugin.GatewayCallToolSchema,
	},
}

// initGateway wires the unified 2-tool progressive gateway spanning built-in
// VibeValley tools (filtered by caller RBAC), pure-Go Browser/Computer engines,
// and live Vivian JS/TS plugins.
func (m *McpService) initGateway() {
	m.gateway = plugin.NewGateway(
		plugin.GatewaySourceFunc(m.builtinGatewayTools),
		plugin.GatewaySourceFunc(m.crewGatewayTools),
		plugin.GatewaySourceFunc(m.browserGatewayTools),
		plugin.GatewaySourceFunc(m.computerGatewayTools),
		plugin.GatewaySourceFunc(m.pluginGatewayTools),
	)
}

func (m *McpService) browserGatewayTools(ctx context.Context) []plugin.GatewayToolEntry {
	if m.browser == nil {
		return nil
	}
	meta := mcpMetaFromContext(ctx)
	if meta.caller.Caller == protocol.CallerRemote {
		return nil
	}
	return plugin.NewBrowserGatewaySource(m.browser, m.artifactDir).GatewayTools(ctx)
}

func (m *McpService) computerGatewayTools(ctx context.Context) []plugin.GatewayToolEntry {
	if m.computer == nil {
		return nil
	}
	meta := mcpMetaFromContext(ctx)
	if meta.caller.Caller == protocol.CallerRemote {
		return nil
	}
	return plugin.NewComputerGatewaySource(m.computer, m.artifactDir).GatewayTools(ctx)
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
func (m *McpService) SetPluginManager(mgr *plugin.Manager) {
	m.pluginsMu.Lock()
	m.plugins = mgr
	m.pluginsMu.Unlock()
}

// PluginManager returns the currently attached Vivian plugin Manager, if any.
func (m *McpService) PluginManager() *plugin.Manager {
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
	nsOrder := []string{"issue", "note", "channel", "cron", "memory", "agent", "session", "resource"}
	for _, spec := range mcpToolSpecs {
		if authorizeMcpTool(meta.caller, spec.name) != nil {
			continue
		}
		ns := spec.namespace
		if ns == "" {
			ns = "core"
		}
		byNS[ns] = append(byNS[ns], spec.name)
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
		if m.agents != nil && len(m.agents.CrewMcpToolDefs()) > 0 && !strings.HasPrefix(meta.actor.SessionID, "crew:") {
			b.WriteString("- `crew`: bots, runtimes, run, spawn, send, wait, list, interrupt, close (delegate tasks across specialist VibeValley bots or local coding runtimes)\n")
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

// NativeGatewaySource returns a GatewaySource exposing all RBAC-filtered native
// VibeValley MCP tools in-process (zero HTTP overhead for Vivian's GatewayExtension).
func (m *McpService) NativeGatewaySource() plugin.GatewaySource {
	return plugin.GatewaySourceFunc(m.builtinGatewayTools)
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
	return strings.TrimSpace(sess.Runtime)
}

func (m *McpService) pluginGatewayTools(ctx context.Context) []plugin.GatewayToolEntry {
	mgr := m.PluginManager()
	if mgr == nil {
		return nil
	}
	return plugin.PluginGatewaySource{Manager: mgr}.GatewayTools(ctx)
}

func (m *McpService) builtinGatewayTools(ctx context.Context) []plugin.GatewayToolEntry {
	meta := mcpMetaFromContext(ctx)
	out := make([]plugin.GatewayToolEntry, 0, len(mcpToolSpecs))
	for _, spec := range mcpToolSpecs {
		if authorizeMcpTool(meta.caller, spec.name) != nil {
			continue
		}
		ns := spec.namespace
		if ns == "" {
			ns = "core"
		}
		toolName := spec.name
		readOnly := spec.readOnly
		destructive := spec.destructive
		out = append(out, plugin.GatewayToolEntry{
			Namespace:   ns,
			Name:        toolName,
			Description: spec.description,
			InputSchema: spec.inputSchema,
			ReplaySafe:  readOnly,
			ReadOnly:    readOnly,
			Destructive: destructive,
			Execute: func(execCtx context.Context, args json.RawMessage, toolCtx *tools.ToolContext) tools.ToolOutput {
				cur := ActorFrom(execCtx)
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
					execCtx = WithActor(execCtx, cur)
				}
				res, rpcErr := m.dispatchTool(execCtx, mcpReqCtxFromContext(execCtx), toolName, args)
				if rpcErr != nil {
					return tools.ToolOutputError(rpcErr.Message)
				}
				return toolCallResultToOutput(res)
			},
		})
	}
	return out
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
	case plugin.GatewayToolListName:
		var in plugin.ListToolsInput
		if len(arguments) > 0 {
			if err := json.Unmarshal(arguments, &in); err != nil {
				return oarmcp.ErrorToolResult("invalid vv_list_tools arguments: " + err.Error()), nil
			}
		}
		return outputToToolCallResult(m.gateway.ListTools(ctx, meta.sessionKey, in)), nil

	case plugin.GatewayToolCallName:
		if ns, targetTool, _, ok := plugin.ResolveCallIdentity(arguments); ok {
			if ns == "crew" && strings.HasPrefix(meta.actor.SessionID, "crew:") {
				return oarmcp.ErrorToolResult("forbidden: nested crew delegation is disabled (maxDepth=1)"), nil
			}
			if (ns == "browser" || ns == "computer" || ns == "crew") && meta.caller.Caller == protocol.CallerRemote {
				return oarmcp.ErrorToolResult("forbidden: local browser, computer, and crew execution is not available to remote callers"), nil
			}
			if !strings.HasPrefix(ns, "plugin:") && ns != "browser" && ns != "computer" && ns != "crew" {
				if apiErr := authorizeMcpTool(meta.caller, targetTool); apiErr != nil {
					return oarmcp.ErrorToolResult(fmt.Sprintf("forbidden: %s", apiErr.Message)), nil
				}
			}
		}
		var in plugin.CallToolInput
		if err := json.Unmarshal(arguments, &in); err != nil {
			return oarmcp.ErrorToolResult("invalid vv_call_tool arguments: " + err.Error()), nil
		}
		tctx := &tools.ToolContext{ConversationID: meta.sessionKey}
		out := m.gateway.CallTool(ctx, meta.sessionKey, in, tctx)
		if !out.IsError && m.router != nil && m.router.Feed() != nil {
			m.router.Feed().FlushPendingSync(ctx)
		}
		return outputToToolCallResult(out), nil
	default:
		return oarmcp.ToolCallResult{}, oarmcp.MethodNotFound("unknown tool: " + name + "; use vv_list_tools and vv_call_tool")
	}
}

func outputToToolCallResult(out tools.ToolOutput) oarmcp.ToolCallResult {
	if out.IsError {
		return oarmcp.ErrorToolResult(out.Text)
	}
	return oarmcp.TextToolResult(out.Text)
}

func toolCallResultToOutput(res oarmcp.ToolCallResult) tools.ToolOutput {
	parts := make([]string, 0, len(res.Content))
	for _, block := range res.Content {
		if block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return tools.ToolOutput{
		Text:    strings.Join(parts, "\n"),
		IsError: res.IsError,
	}
}
