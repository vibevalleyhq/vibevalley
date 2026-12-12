package vivianplugin

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
)

const (
	// GatewayToolListName is the stable discovery tool exposed by the 2-tool progressive gateway.
	GatewayToolListName = "vv_list_tools"
	// GatewayToolCallName is the stable invocation tool exposed by the 2-tool progressive gateway.
	GatewayToolCallName = "vv_call_tool"

	defaultGatewaySessionKey = "default"
	maxTrackedSessions       = 256
)

// GatewayListToolsSchema is the canonical JSON Schema for vv_list_tools.
var GatewayListToolsSchema = json.RawMessage(`{"type":"object","properties":{"namespace":{"type":"string","description":"Optional namespace filter (e.g. 'issue', 'note', 'plugin:my-plugin')."},"tool":{"type":"string","description":"Specific tool name within namespace to inspect its full inputSchema before calling vv_call_tool."}}}`)

// GatewayCallToolSchema is the canonical JSON Schema for vv_call_tool.
var GatewayCallToolSchema = json.RawMessage(`{"type":"object","required":["namespace","tool"],"properties":{"namespace":{"type":"string","description":"Tool namespace returned by vv_list_tools."},"tool":{"type":"string","description":"Tool name returned by vv_list_tools (must inspect schema with vv_list_tools first)."},"args":{"type":"object","description":"JSON arguments matching the tool's inputSchema."}}}`)

// GatewayToolEntry describes one discoverable & callable tool behind the 2-tool progressive gateway.
type GatewayToolEntry struct {
	Namespace   string
	Name        string
	Description string
	InputSchema json.RawMessage
	ReplaySafe  bool
	Execute     func(ctx context.Context, args json.RawMessage, tctx *core.ToolContext) core.ToolOutput
}

// GatewaySource dynamically supplies GatewayToolEntry items (plugins, platform tools, MCP servers).
type GatewaySource interface {
	GatewayTools(ctx context.Context) []GatewayToolEntry
}

// GatewaySourceFunc adapts a function into a GatewaySource.
type GatewaySourceFunc func(ctx context.Context) []GatewayToolEntry

// GatewayTools implements GatewaySource.
func (f GatewaySourceFunc) GatewayTools(ctx context.Context) []GatewayToolEntry {
	if f == nil {
		return nil
	}
	return f(ctx)
}

// PluginGatewaySource exposes every tool registered by active plugins in Manager
// under the namespace "plugin:<pluginName>".
type PluginGatewaySource struct {
	Manager *Manager
}

// GatewayTools implements GatewaySource.
func (s PluginGatewaySource) GatewayTools(_ context.Context) []GatewayToolEntry {
	if s.Manager == nil {
		return nil
	}
	plugins := s.Manager.Plugins()
	var out []GatewayToolEntry
	for _, p := range plugins {
		ns := "plugin:" + p.manifest.Name
		for _, t := range p.Tools() {
			tool := t
			spec := tool.Spec()
			out = append(out, GatewayToolEntry{
				Namespace:   ns,
				Name:        spec.Name,
				Description: spec.Description,
				InputSchema: normalizeSchema(spec.Parameters),
				ReplaySafe:  tool.ReplaySafe(),
				Execute: func(ctx context.Context, args json.RawMessage, tctx *core.ToolContext) core.ToolOutput {
					return tool.Execute(ctx, args, tctx)
				},
			})
		}
	}
	return out
}

// ListToolsInput is the decoded input for vv_list_tools.
type ListToolsInput struct {
	Namespace string `json:"namespace,omitempty"`
	Tool      string `json:"tool,omitempty"`
}

// CallToolInput is the decoded input for vv_call_tool.
type CallToolInput struct {
	Namespace string          `json:"namespace"`
	Tool      string          `json:"tool"`
	Args      json.RawMessage `json:"args,omitempty"`
}

// Gateway implements Cindy-style 2-step progressive tool discovery and fail-closed
// schema disclosure over one or more dynamic GatewaySource providers.
type Gateway struct {
	mu           sync.Mutex
	sources      []GatewaySource
	disclosed    map[string]map[string]struct{} // sessionKey -> set("namespace/tool")
	sessionOrder []string
}

// NewGateway creates a progressive 2-tool Gateway backed by sources.
func NewGateway(sources ...GatewaySource) *Gateway {
	clean := make([]GatewaySource, 0, len(sources))
	for _, src := range sources {
		if src != nil {
			clean = append(clean, src)
		}
	}
	return &Gateway{
		sources:   clean,
		disclosed: make(map[string]map[string]struct{}),
	}
}

// AddSource appends an additional dynamic tool source to the gateway.
func (g *Gateway) AddSource(src GatewaySource) {
	if src == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sources = append(g.sources, src)
}

// ResolveCallIdentity unwraps the real target namespace, tool name, and arguments
// from a raw vv_call_tool payload so RBAC / approval / audit layers inspect the
// real underlying tool rather than the wrapper.
func ResolveCallIdentity(rawArgs json.RawMessage) (namespace, tool string, args json.RawMessage, ok bool) {
	var in CallToolInput
	if err := json.Unmarshal(rawArgs, &in); err != nil {
		return "", "", nil, false
	}
	ns := strings.TrimSpace(in.Namespace)
	name := strings.TrimSpace(in.Tool)
	if ns == "" || name == "" {
		return "", "", nil, false
	}
	if len(in.Args) == 0 {
		in.Args = json.RawMessage(`{}`)
	}
	return ns, name, in.Args, true
}

// ResetSession clears disclosed schema records for sessionKey (e.g. before compaction).
func (g *Gateway) ResetSession(sessionKey string) {
	key := normalizeSessionKey(sessionKey)
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.disclosed, key)
}

// ResetAll clears disclosed schema records for all sessions.
func (g *Gateway) ResetAll() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.disclosed = make(map[string]map[string]struct{})
	g.sessionOrder = nil
}

// IsDisclosed reports whether sessionKey has inspected the schema for namespace/tool.
func (g *Gateway) IsDisclosed(sessionKey, namespace, tool string) bool {
	key := normalizeSessionKey(sessionKey)
	toolKey := gatewayToolKey(namespace, tool)
	g.mu.Lock()
	defer g.mu.Unlock()
	set := g.disclosed[key]
	if set == nil {
		return false
	}
	_, ok := set[toolKey]
	return ok
}

func (g *Gateway) markDisclosed(sessionKey, namespace, tool string) {
	key := normalizeSessionKey(sessionKey)
	toolKey := gatewayToolKey(namespace, tool)
	g.mu.Lock()
	defer g.mu.Unlock()
	set := g.disclosed[key]
	if set == nil {
		if len(g.disclosed) >= maxTrackedSessions && len(g.sessionOrder) > 0 {
			evict := g.sessionOrder[0]
			g.sessionOrder = g.sessionOrder[1:]
			delete(g.disclosed, evict)
		}
		set = make(map[string]struct{})
		g.disclosed[key] = set
		g.sessionOrder = append(g.sessionOrder, key)
	}
	set[toolKey] = struct{}{}
}

func (g *Gateway) collectEntries(ctx context.Context) []GatewayToolEntry {
	g.mu.Lock()
	srcs := make([]GatewaySource, len(g.sources))
	copy(srcs, g.sources)
	g.mu.Unlock()

	var all []GatewayToolEntry
	seen := make(map[string]int)
	for _, src := range srcs {
		for _, ent := range src.GatewayTools(ctx) {
			ns := strings.TrimSpace(ent.Namespace)
			name := strings.TrimSpace(ent.Name)
			if ns == "" || name == "" {
				continue
			}
			ent.Namespace = ns
			ent.Name = name
			ent.InputSchema = normalizeSchema(ent.InputSchema)
			k := gatewayToolKey(ns, name)
			if idx, exists := seen[k]; exists {
				all[idx] = ent
			} else {
				seen[k] = len(all)
				all = append(all, ent)
			}
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Namespace != all[j].Namespace {
			return all[i].Namespace < all[j].Namespace
		}
		return all[i].Name < all[j].Name
	})
	return all
}

// ListTools executes vv_list_tools:
//   - Without `tool`: returns compact summaries (namespace, name, description — no inputSchema).
//   - With `tool`: returns that tool's full inputSchema and marks it disclosed for sessionKey.
func (g *Gateway) ListTools(ctx context.Context, sessionKey string, in ListToolsInput) core.ToolOutput {
	entries := g.collectEntries(ctx)
	nsFilter := strings.TrimSpace(in.Namespace)
	toolFilter := strings.TrimSpace(in.Tool)

	if toolFilter != "" {
		var matches []GatewayToolEntry
		for _, ent := range entries {
			if ent.Name != toolFilter {
				continue
			}
			if nsFilter != "" && ent.Namespace != nsFilter {
				continue
			}
			matches = append(matches, ent)
		}
		if len(matches) == 0 {
			if nsFilter != "" {
				return core.ToolOutputError(fmt.Sprintf("tool %q not found in namespace %q; call vv_list_tools({}) to browse available tools", toolFilter, nsFilter))
			}
			return core.ToolOutputError(fmt.Sprintf("tool %q not found; call vv_list_tools({}) to browse available tools", toolFilter))
		}
		if len(matches) > 1 {
			nss := make([]string, len(matches))
			for i, m := range matches {
				nss[i] = m.Namespace
			}
			return core.ToolOutputError(fmt.Sprintf("tool %q exists in multiple namespaces (%s); specify namespace explicitly", toolFilter, strings.Join(nss, ", ")))
		}
		ent := matches[0]
		g.markDisclosed(sessionKey, ent.Namespace, ent.Name)
		payload := struct {
			OK          bool            `json:"ok"`
			Namespace   string          `json:"namespace"`
			Tool        string          `json:"tool"`
			Description string          `json:"description,omitempty"`
			InputSchema json.RawMessage `json:"inputSchema"`
		}{
			OK:          true,
			Namespace:   ent.Namespace,
			Tool:        ent.Name,
			Description: ent.Description,
			InputSchema: ent.InputSchema,
		}
		raw, _ := json.Marshal(payload)
		return core.ToolOutputOK(string(raw))
	}

	type summary struct {
		Namespace   string `json:"namespace"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
	}
	nsSet := make(map[string]struct{})
	var summaries []summary
	for _, ent := range entries {
		nsSet[ent.Namespace] = struct{}{}
		if nsFilter != "" && ent.Namespace != nsFilter {
			continue
		}
		summaries = append(summaries, summary{
			Namespace:   ent.Namespace,
			Name:        ent.Name,
			Description: ent.Description,
		})
	}
	namespaces := make([]string, 0, len(nsSet))
	for ns := range nsSet {
		namespaces = append(namespaces, ns)
	}
	sort.Strings(namespaces)
	if summaries == nil {
		summaries = []summary{}
	}
	payload := struct {
		OK         bool      `json:"ok"`
		Namespaces []string  `json:"namespaces"`
		Tools      []summary `json:"tools"`
	}{
		OK:         true,
		Namespaces: namespaces,
		Tools:      summaries,
	}
	raw, _ := json.Marshal(payload)
	return core.ToolOutputOK(string(raw))
}

// CallTool executes vv_call_tool with fail-closed schema disclosure and Teach-via-Error schema hints.
func (g *Gateway) CallTool(ctx context.Context, sessionKey string, in CallToolInput, tctx *core.ToolContext) core.ToolOutput {
	ns := strings.TrimSpace(in.Namespace)
	name := strings.TrimSpace(in.Tool)
	if ns == "" || name == "" {
		return core.ToolOutputError(`vv_call_tool requires non-empty "namespace" and "tool" fields`)
	}

	entries := g.collectEntries(ctx)
	var target *GatewayToolEntry
	for i := range entries {
		if entries[i].Namespace == ns && entries[i].Name == name {
			target = &entries[i]
			break
		}
	}
	if target == nil {
		return core.ToolOutputError(fmt.Sprintf("tool %s/%s not found; call vv_list_tools({\"namespace\":%q}) to inspect available tools", ns, name, ns))
	}
	if !g.IsDisclosed(sessionKey, ns, name) {
		return core.ToolOutputError(fmt.Sprintf(
			"schema not yet inspected for %s/%s: call %s with {\"namespace\":%q,\"tool\":%q} before calling %s",
			ns, name, GatewayToolListName, ns, name, GatewayToolCallName,
		))
	}
	if target.Execute == nil {
		return core.ToolOutputError(fmt.Sprintf("tool %s/%s has no executor", ns, name))
	}
	args := in.Args
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	out := target.Execute(ctx, args, tctx)
	if out.IsError {
		hint := fmt.Sprintf("\nExpected args schema for %s/%s: %s", ns, name, string(target.InputSchema))
		if !strings.Contains(out.Text, "Expected args schema") {
			out.Text += hint
		}
	}
	return out
}

func normalizeSessionKey(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return defaultGatewaySessionKey
	}
	return s
}

func gatewayToolKey(ns, tool string) string {
	return strings.TrimSpace(ns) + "/" + strings.TrimSpace(tool)
}

func normalizeSchema(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return raw
}

// ── Vivian In-Process Core Extension ─────────────────────────────────────────

// GatewayExtension exposes a fixed 2-tool progressive gateway (vv_list_tools +
// vv_call_tool) plus a compact capability roster to Vivian's core.Engine while
// forwarding slash commands, custom prompt sections, and lifecycle hooks from
// all active plugins in Manager.
type GatewayExtension struct {
	core.BaseExtension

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

// Name implements core.Extension.
func (e *GatewayExtension) Name() string { return "vivian.gateway" }

// Tools implements core.Extension, returning strictly the 2 stable gateway tools.
func (e *GatewayExtension) Tools() []core.Tool {
	return []core.Tool{
		&gatewayListTool{gw: e.gateway},
		&gatewayCallTool{gw: e.gateway},
	}
}

// Sections implements core.Extension, injecting the compact plugin roster and
// any custom prompt sections declared by active plugins.
func (e *GatewayExtension) Sections() []core.PromptSection {
	var out []core.PromptSection
	if e.manager != nil {
		if roster := e.manager.FormatRoster(0, 0); roster != "" {
			out = append(out, core.NewPromptSection("vivian.roster", roster))
		}
		for _, p := range e.manager.Plugins() {
			out = append(out, p.Sections()...)
		}
	}
	return out
}

// Commands implements core.Extension, aggregating slash commands from active plugins.
func (e *GatewayExtension) Commands() []core.SlashCommand {
	if e.manager == nil {
		return nil
	}
	var out []core.SlashCommand
	for _, p := range e.manager.Plugins() {
		out = append(out, p.Commands()...)
	}
	return out
}

// OnBeforeTurn forwards to active plugins.
func (e *GatewayExtension) OnBeforeTurn(ctx context.Context, hctx *core.DurableHookCtx) (core.HookOutcome, error) {
	if e.manager == nil {
		return core.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnBeforeTurn(ctx, hctx)
		if err != nil || out.Kind != core.HookContinue {
			return out, err
		}
	}
	return core.OutcomeContinue(), nil
}

// OnContext forwards to active plugins.
func (e *GatewayExtension) OnContext(ctx context.Context, hctx *core.DurableHookCtx, messages *[]core.AgentMessage) error {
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
func (e *GatewayExtension) OnBeforeTool(ctx context.Context, tctx *core.ToolCallHookCtx) (core.HookOutcome, error) {
	if e.manager == nil {
		return core.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnBeforeTool(ctx, tctx)
		if err != nil || out.Kind != core.HookContinue {
			return out, err
		}
	}
	return core.OutcomeContinue(), nil
}

// OnAfterTool forwards to active plugins.
func (e *GatewayExtension) OnAfterTool(ctx context.Context, tctx *core.ToolCallHookCtx) (core.HookOutcome, error) {
	if e.manager == nil {
		return core.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnAfterTool(ctx, tctx)
		if err != nil || out.Kind != core.HookContinue {
			return out, err
		}
	}
	return core.OutcomeContinue(), nil
}

// OnBeforeCompact clears disclosed schemas for the compacted conversation and
// forwards the hook to active plugins.
func (e *GatewayExtension) OnBeforeCompact(ctx context.Context, cctx *core.CompactCtx) (core.HookOutcome, error) {
	if cctx != nil && strings.TrimSpace(cctx.ConversationID) != "" {
		e.gateway.ResetSession(cctx.ConversationID)
	} else {
		e.gateway.ResetAll()
	}
	if e.manager == nil {
		return core.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnBeforeCompact(ctx, cctx)
		if err != nil || out.Kind != core.HookContinue {
			return out, err
		}
	}
	return core.OutcomeContinue(), nil
}

// OnAfterRun forwards to active plugins.
func (e *GatewayExtension) OnAfterRun(ctx context.Context, rctx *core.RunEndCtx) (core.HookOutcome, error) {
	if e.manager == nil {
		return core.OutcomeContinue(), nil
	}
	for _, p := range e.manager.Plugins() {
		out, err := p.OnAfterRun(ctx, rctx)
		if err != nil || out.Kind != core.HookContinue {
			return out, err
		}
	}
	return core.OutcomeContinue(), nil
}

type gatewayListTool struct {
	gw *Gateway
}

func (t *gatewayListTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        GatewayToolListName,
		Description: "Discover available VibeValley and Vivian plugin tools. Call with {} or {namespace} to browse names without schemas; call with {namespace, tool} to inspect one tool's full inputSchema before invoking vv_call_tool.",
		Parameters:  GatewayListToolsSchema,
	}
}
func (t *gatewayListTool) IsMCP() bool      { return false }
func (t *gatewayListTool) ReplaySafe() bool { return true }
func (t *gatewayListTool) Execute(ctx context.Context, rawArgs json.RawMessage, tctx *core.ToolContext) core.ToolOutput {
	var in ListToolsInput
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &in); err != nil {
			return core.ToolOutputError("invalid vv_list_tools args: " + err.Error())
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
func (t *gatewayCallTool) Execute(ctx context.Context, rawArgs json.RawMessage, tctx *core.ToolContext) core.ToolOutput {
	var in CallToolInput
	if err := json.Unmarshal(rawArgs, &in); err != nil {
		return core.ToolOutputError("invalid vv_call_tool args: " + err.Error())
	}
	sessionKey := ""
	if tctx != nil {
		sessionKey = tctx.ConversationID
	}
	return t.gw.CallTool(ctx, sessionKey, in, tctx)
}
