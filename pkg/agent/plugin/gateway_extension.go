package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
)

// GatewayExtension exposes a fixed 2-tool progressive gateway (vv_list_tools +
// vv_call_tool), a compact capability roster, and the built-in `/plugins`
// management slash command to Vivian's agent.Engine while forwarding slash
// commands, custom prompt sections, and lifecycle hooks from all active plugins.
type GatewayExtension struct {
	agent.BaseExtension

	manager *Manager
	gateway *Gateway
}

// NewGatewayExtension builds a GatewayExtension backed by manager (optional)
// and any additional GatewaySource providers (e.g. built-in platform tools or MCP bridges).
func NewGatewayExtension(manager *Manager, extraSources ...GatewaySource) *GatewayExtension {
	sources := make([]GatewaySource, 0, len(extraSources)+1)
	if manager != nil {
		sources = append(sources, PluginGatewaySource{Manager: manager})
	}
	sources = append(sources, extraSources...)
	return &GatewayExtension{
		manager: manager,
		gateway: NewGateway(sources...),
	}
}

// Gateway returns the underlying progressive Gateway.
func (e *GatewayExtension) Gateway() *Gateway { return e.gateway }

// Manager returns the underlying plugin Manager, if any.
func (e *GatewayExtension) Manager() *Manager { return e.manager }

// Name implements agent.Extension.
func (e *GatewayExtension) Name() string { return "vivian.gateway" }

// Tools implements agent.Extension, returning strictly the 2 stable gateway tools.
func (e *GatewayExtension) Tools() []tools.Tool {
	return []tools.Tool{
		&gatewayListTool{gw: e.gateway},
		&gatewayCallTool{gw: e.gateway},
	}
}

// Sections implements agent.Extension, injecting the compact plugin roster and
// any custom prompt sections declared by active plugins.
func (e *GatewayExtension) Sections() []agent.PromptSection {
	var out []agent.PromptSection
	if e.manager != nil {
		if roster := e.manager.FormatRoster(0, 0); roster != "" {
			out = append(out, agent.NewPromptSection("vivian.roster", roster))
		}
		for _, p := range e.manager.Plugins() {
			out = append(out, p.Sections()...)
		}
	}
	return out
}

// Commands implements agent.Extension, exposing the built-in `/plugins` command
// plus all slash commands registered by active plugins.
func (e *GatewayExtension) Commands() []agent.SlashCommand {
	var out []agent.SlashCommand
	if e.manager != nil {
		out = append(out, agent.SlashCommand{
			Name:        "plugins",
			Description: "List, scaffold, or hot-reload Vivian plugins (`/plugins [list|reload|init <name>]`).",
			Usage:       "/plugins [list|reload|init <name>]",
			Run:         e.runPluginsCommand,
		})
		for _, p := range e.manager.Plugins() {
			out = append(out, p.Commands()...)
		}
	}
	return out
}

func (e *GatewayExtension) runPluginsCommand(ctx context.Context, args string, _ *agent.CommandContext) (agent.CommandResult, error) {
	if e.manager == nil {
		return agent.CommandResult{Text: "Vivian plugin manager is not configured."}, nil
	}
	fields := strings.Fields(strings.TrimSpace(args))
	sub := ""
	if len(fields) > 0 {
		sub = strings.ToLower(fields[0])
	}
	switch sub {
	case "", "list", "status":
		return agent.CommandResult{Text: e.manager.FormatSummary()}, nil
	case "init", "new":
		if len(fields) < 2 {
			return agent.CommandResult{Text: "Usage: /plugins init <plugin-name>"}, nil
		}
		targetDir, err := ScaffoldPlugin(e.manager.PrimaryDir(), fields[1])
		if err != nil {
			return agent.CommandResult{Text: "Failed to scaffold plugin: " + err.Error()}, nil
		}
		rep := e.manager.Reload(ctx)
		e.gateway.ResetAll()
		return agent.CommandResult{
			Text: fmt.Sprintf("Scaffolded and loaded plugin at %s (active=%d errors=%d)", targetDir, len(rep.Loaded), len(rep.Errors)),
		}, nil
	case "reload":
		rep := e.manager.Reload(ctx)
		e.gateway.ResetAll()
		var b strings.Builder
		fmt.Fprintf(&b, "Reloaded Vivian plugins: loaded=%d removed=%d errors=%d", len(rep.Loaded), len(rep.Removed), len(rep.Errors))
		if len(rep.Loaded) > 0 {
			fmt.Fprintf(&b, "\nLoaded: %s", strings.Join(rep.Loaded, ", "))
		}
		if len(rep.Removed) > 0 {
			fmt.Fprintf(&b, "\nRemoved: %s", strings.Join(rep.Removed, ", "))
		}
		for _, le := range rep.Errors {
			fmt.Fprintf(&b, "\nError (%s): %v", le.Dir, le.Err)
		}
		return agent.CommandResult{Text: b.String()}, nil
	default:
		return agent.CommandResult{Text: "Usage: /plugins [list|reload|init <name>]"}, nil
	}
}

// OnBeforeTurn forwards to active plugins.
func (e *GatewayExtension) OnBeforeTurn(ctx context.Context, hctx *agent.DurableHookCtx) (agent.HookOutcome, error) {
	if e.manager == nil {
		return agent.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnBeforeTurn(ctx, hctx)
		if err != nil || out.Kind != agent.HookContinue {
			return out, err
		}
	}
	return agent.OutcomeContinue(), nil
}

// OnContext forwards to active plugins.
func (e *GatewayExtension) OnContext(ctx context.Context, hctx *agent.DurableHookCtx, messages *[]agent.AgentMessage) error {
	if e.manager == nil {
		return nil
	}
	for _, p := range e.manager.Plugins() {
		if err := p.OnContext(ctx, hctx, messages); err != nil {
			return err
		}
	}
	return nil
}

// OnBeforeTool forwards to active plugins.
func (e *GatewayExtension) OnBeforeTool(ctx context.Context, tctx *agent.ToolCallHookCtx) (agent.HookOutcome, error) {
	if e.manager == nil {
		return agent.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnBeforeTool(ctx, tctx)
		if err != nil || out.Kind != agent.HookContinue {
			return out, err
		}
	}
	return agent.OutcomeContinue(), nil
}

// OnAfterTool forwards to active plugins.
func (e *GatewayExtension) OnAfterTool(ctx context.Context, tctx *agent.ToolCallHookCtx) (agent.HookOutcome, error) {
	if e.manager == nil {
		return agent.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnAfterTool(ctx, tctx)
		if err != nil || out.Kind != agent.HookContinue {
			return out, err
		}
	}
	return agent.OutcomeContinue(), nil
}

// OnBeforeCompact clears disclosed schemas for the compacted conversation and
// forwards the hook to active plugins.
func (e *GatewayExtension) OnBeforeCompact(ctx context.Context, cctx *agent.CompactCtx) (agent.HookOutcome, error) {
	if cctx != nil && strings.TrimSpace(cctx.ConversationID) != "" {
		e.gateway.ResetSession(cctx.ConversationID)
	} else {
		e.gateway.ResetAll()
	}
	if e.manager == nil {
		return agent.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnBeforeCompact(ctx, cctx)
		if err != nil || out.Kind != agent.HookContinue {
			return out, err
		}
	}
	return agent.OutcomeContinue(), nil
}

// OnAfterRun forwards to active plugins.
func (e *GatewayExtension) OnAfterRun(ctx context.Context, rctx *agent.RunEndCtx) (agent.HookOutcome, error) {
	if e.manager == nil {
		return agent.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnAfterRun(ctx, rctx)
		if err != nil || out.Kind != agent.HookContinue {
			return out, err
		}
	}
	return agent.OutcomeContinue(), nil
}

type gatewayListTool struct {
	gw *Gateway
}

func (t *gatewayListTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        GatewayToolListName,
		Description: "Discover available VibeValley and Vivian plugin tools. Call with {} or {namespace} to browse names without schemas; call with {namespace, tool} or {namespace, tools:[...]} to inspect inputSchema(s) before invoking vv_call_tool.",
		Parameters:  GatewayListToolsSchema,
	}
}
func (t *gatewayListTool) IsMCP() bool      { return false }
func (t *gatewayListTool) ReplaySafe() bool { return true }
func (t *gatewayListTool) Execute(ctx context.Context, rawArgs json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput {
	var in ListToolsInput
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &in); err != nil {
			return tools.ToolOutputError("invalid vv_list_tools args: " + err.Error())
		}
	}
	sessionKey := ""
	if tctx != nil {
		sessionKey = tctx.ConversationID
	}
	return t.gw.ListTools(ctx, sessionKey, in)
}

type gatewayCallTool struct {
	gw *Gateway
}

func (t *gatewayCallTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        GatewayToolCallName,
		Description: "Invoke a tool discovered via vv_list_tools. You must inspect the target tool's schema with vv_list_tools({namespace, tool}) before calling vv_call_tool.",
		Parameters:  GatewayCallToolSchema,
	}
}
func (t *gatewayCallTool) IsMCP() bool      { return false }
func (t *gatewayCallTool) ReplaySafe() bool { return false }
func (t *gatewayCallTool) Execute(ctx context.Context, rawArgs json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput {
	var in CallToolInput
	if err := json.Unmarshal(rawArgs, &in); err != nil {
		return tools.ToolOutputError("invalid vv_call_tool args: " + err.Error())
	}
	sessionKey := ""
	if tctx != nil {
		sessionKey = tctx.ConversationID
	}
	return t.gw.CallTool(ctx, sessionKey, in, tctx)
}
