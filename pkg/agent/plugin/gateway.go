package plugin

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
)

const (
	// GatewayToolListName is the stable discovery tool exposed by the 2-tool progressive gateway.
	GatewayToolListName = "vv_list_tools"
	// GatewayToolCallName is the stable invocation tool exposed by the 2-tool progressive gateway.
	GatewayToolCallName = "vv_call_tool"

	// DefaultMaxToolOutputBytes caps single vv_call_tool outputs so one giant payload
	// (e.g. a DOM snapshot or unbounded list) cannot exhaust the LLM context window.
	DefaultMaxToolOutputBytes = 32 << 10

	defaultGatewaySessionKey = "default"
	maxTrackedSessions       = 256
)

// GatewayListToolsSchema is the canonical JSON Schema for vv_list_tools.
var GatewayListToolsSchema = json.RawMessage(`{"type":"object","properties":{"namespace":{"type":"string","description":"Optional namespace filter (e.g. 'issue', 'note', 'plugin:my-plugin')."},"tool":{"type":"string","description":"Single tool name within namespace (or 'namespace/tool') to inspect its full inputSchema before calling vv_call_tool."},"tools":{"type":"array","items":{"type":"string"},"description":"Batch of tool names within namespace (or 'namespace/tool' entries) to inspect multiple inputSchemas in one round-trip."}}}`)

// GatewayCallToolSchema is the canonical JSON Schema for vv_call_tool.
var GatewayCallToolSchema = json.RawMessage(`{"type":"object","required":["namespace","tool"],"properties":{"namespace":{"type":"string","description":"Tool namespace returned by vv_list_tools."},"tool":{"type":"string","description":"Tool name returned by vv_list_tools (must inspect schema with vv_list_tools first)."},"args":{"type":"object","description":"JSON arguments matching the tool's inputSchema."}}}`)

// GatewayToolEntry describes one discoverable & callable tool behind the 2-tool progressive gateway.
type GatewayToolEntry struct {
	Namespace   string
	Name        string
	Description string
	InputSchema json.RawMessage
	ReplaySafe  bool
	ReadOnly    bool
	Destructive bool
	Execute     func(ctx context.Context, args json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput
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
			entry := GatewayToolEntry{
				Namespace:   ns,
				Name:        spec.Name,
				Description: spec.Description,
				InputSchema: normalizeSchema(spec.Parameters),
				ReplaySafe:  tool.ReplaySafe(),
				Execute: func(ctx context.Context, args json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput {
					return tool.Execute(ctx, args, tctx)
				},
			}
			if jt, ok := tool.(*jsPluginTool); ok {
				entry.ReadOnly = jt.ReadOnly()
				entry.Destructive = jt.Destructive()
			}
			out = append(out, entry)
		}
	}
	return out
}

// ListToolsInput is the decoded input for vv_list_tools.
type ListToolsInput struct {
	Namespace string   `json:"namespace,omitempty"`
	Tool      string   `json:"tool,omitempty"`
	Tools     []string `json:"tools,omitempty"`
}

// CallToolInput is the decoded input for vv_call_tool.
type CallToolInput struct {
	Namespace string          `json:"namespace"`
	Tool      string          `json:"tool"`
	Args      json.RawMessage `json:"args,omitempty"`
}

// Gateway implements Cindy-style 2-step progressive tool discovery, fail-closed
// schema disclosure, required-field pre-validation, and output truncation over
// one or more dynamic GatewaySource providers.
type Gateway struct {
	mu             sync.Mutex
	sources        []GatewaySource
	disclosed      map[string]map[string]struct{} // sessionKey -> set("namespace/tool")
	sessionOrder   []string
	maxOutputBytes int
	contextBinder  func(ctx context.Context, sessionKey string) (context.Context, string)
}

// SetContextBinder installs an optional hook invoked at entry to ListTools and CallTool
// to map a runtime conversation ID (e.g. "worker:vv-...") onto its canonical session identity
// and bind caller/actor provenance onto ctx.
func (g *Gateway) SetContextBinder(fn func(ctx context.Context, sessionKey string) (context.Context, string)) {
	g.mu.Lock()
	g.contextBinder = fn
	g.mu.Unlock()
}

func (g *Gateway) bindContext(ctx context.Context, sessionKey string) (context.Context, string) {
	g.mu.Lock()
	fn := g.contextBinder
	g.mu.Unlock()
	if fn == nil {
		return ctx, sessionKey
	}
	return fn(ctx, sessionKey)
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
		sources:        clean,
		disclosed:      make(map[string]map[string]struct{}),
		maxOutputBytes: DefaultMaxToolOutputBytes,
	}
}

// SetMaxOutputBytes overrides the per-call output truncation limit (bytes).
// Passing <= 0 restores DefaultMaxToolOutputBytes.
func (g *Gateway) SetMaxOutputBytes(limit int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if limit <= 0 {
		g.maxOutputBytes = DefaultMaxToolOutputBytes
	} else {
		g.maxOutputBytes = limit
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
// from a raw vv_call_tool payload so RBAC / approval / audit / UI layers inspect the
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
	slices.SortFunc(all, func(a, b GatewayToolEntry) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	return all
}

// ListTools executes vv_list_tools:
//   - Without `tool`/`tools`: returns compact summaries (namespace, name, description, readOnly/destructive — no inputSchema).
//   - With `tool`: returns that tool's full inputSchema and marks it disclosed for sessionKey.
//   - With `tools`: batch-inspects multiple tools in one round-trip and marks all matched tools disclosed.
func (g *Gateway) ListTools(ctx context.Context, sessionKey string, in ListToolsInput) tools.ToolOutput {
	ctx, sessionKey = g.bindContext(ctx, sessionKey)
	entries := g.collectEntries(ctx)
	nsFilter := strings.TrimSpace(in.Namespace)
	toolFilter := strings.TrimSpace(in.Tool)

	if len(in.Tools) > 0 {
		return g.inspectBatch(sessionKey, entries, nsFilter, in.Tools)
	}
	if toolFilter != "" {
		ent, errMsg := resolveSingleTool(entries, nsFilter, toolFilter)
		if errMsg != "" {
			return tools.ToolOutputError(errMsg)
		}
		g.markDisclosed(sessionKey, ent.Namespace, ent.Name)
		payload := struct {
			OK          bool            `json:"ok"`
			Namespace   string          `json:"namespace"`
			Tool        string          `json:"tool"`
			Description string          `json:"description,omitempty"`
			ReadOnly    bool            `json:"readOnly,omitempty"`
			Destructive bool            `json:"destructive,omitempty"`
			InputSchema json.RawMessage `json:"inputSchema"`
		}{
			OK:          true,
			Namespace:   ent.Namespace,
			Tool:        ent.Name,
			Description: ent.Description,
			ReadOnly:    ent.ReadOnly,
			Destructive: ent.Destructive,
			InputSchema: ent.InputSchema,
		}
		raw, _ := json.Marshal(payload)
		return tools.ToolOutputOK(string(raw))
	}

	type summary struct {
		Namespace   string `json:"namespace"`
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		ReadOnly    bool   `json:"readOnly,omitempty"`
		Destructive bool   `json:"destructive,omitempty"`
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
			ReadOnly:    ent.ReadOnly,
			Destructive: ent.Destructive,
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
	return tools.ToolOutputOK(string(raw))
}

func (g *Gateway) inspectBatch(sessionKey string, entries []GatewayToolEntry, defaultNS string, reqTools []string) tools.ToolOutput {
	type inspectedTool struct {
		Namespace   string          `json:"namespace"`
		Tool        string          `json:"tool"`
		Description string          `json:"description,omitempty"`
		ReadOnly    bool            `json:"readOnly,omitempty"`
		Destructive bool            `json:"destructive,omitempty"`
		InputSchema json.RawMessage `json:"inputSchema"`
	}
	var found []inspectedTool
	var errs []string
	seen := make(map[string]struct{})
	for _, rawSpec := range reqTools {
		spec := strings.TrimSpace(rawSpec)
		if spec == "" {
			continue
		}
		ent, errMsg := resolveSingleTool(entries, defaultNS, spec)
		if errMsg != "" {
			errs = append(errs, errMsg)
			continue
		}
		k := gatewayToolKey(ent.Namespace, ent.Name)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		g.markDisclosed(sessionKey, ent.Namespace, ent.Name)
		found = append(found, inspectedTool{
			Namespace:   ent.Namespace,
			Tool:        ent.Name,
			Description: ent.Description,
			ReadOnly:    ent.ReadOnly,
			Destructive: ent.Destructive,
			InputSchema: ent.InputSchema,
		})
	}
	if len(found) == 0 {
		if len(errs) > 0 {
			return tools.ToolOutputError(strings.Join(errs, "; "))
		}
		return tools.ToolOutputError("tools array contained no valid tool names")
	}
	payload := struct {
		OK     bool            `json:"ok"`
		Tools  []inspectedTool `json:"tools"`
		Errors []string        `json:"errors,omitempty"`
	}{
		OK:     true,
		Tools:  found,
		Errors: errs,
	}
	raw, _ := json.Marshal(payload)
	return tools.ToolOutputOK(string(raw))
}

func resolveSingleTool(entries []GatewayToolEntry, defaultNS, spec string) (GatewayToolEntry, string) {
	nsFilter := strings.TrimSpace(defaultNS)
	toolFilter := strings.TrimSpace(spec)
	if idx := strings.LastIndex(toolFilter, "/"); idx > 0 && idx < len(toolFilter)-1 {
		nsFilter = strings.TrimSpace(toolFilter[:idx])
		toolFilter = strings.TrimSpace(toolFilter[idx+1:])
	}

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
			return GatewayToolEntry{}, fmt.Sprintf("tool %q not found in namespace %q; call vv_list_tools({}) to browse available tools", toolFilter, nsFilter)
		}
		return GatewayToolEntry{}, fmt.Sprintf("tool %q not found; call vv_list_tools({}) to browse available tools", toolFilter)
	}
	if len(matches) > 1 {
		nss := make([]string, len(matches))
		for i, m := range matches {
			nss[i] = m.Namespace
		}
		return GatewayToolEntry{}, fmt.Sprintf("tool %q exists in multiple namespaces (%s); specify namespace explicitly", toolFilter, strings.Join(nss, ", "))
	}
	return matches[0], ""
}

// CallTool executes vv_call_tool with fail-closed schema disclosure, required-field
// pre-validation, 32KB output truncation, and Teach-via-Error schema hints.
func (g *Gateway) CallTool(ctx context.Context, sessionKey string, in CallToolInput, tctx *tools.ToolContext) tools.ToolOutput {
	ctx, sessionKey = g.bindContext(ctx, sessionKey)
	if tctx != nil && sessionKey != "" {
		cp := *tctx
		cp.ConversationID = sessionKey
		tctx = &cp
	}
	ns := strings.TrimSpace(in.Namespace)
	name := strings.TrimSpace(in.Tool)
	if ns == "" || name == "" {
		return tools.ToolOutputError(`vv_call_tool requires non-empty "namespace" and "tool" fields`)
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
		return tools.ToolOutputError(fmt.Sprintf("tool %s/%s not found; call vv_list_tools({\"namespace\":%q}) to inspect available tools", ns, name, ns))
	}
	if !g.IsDisclosed(sessionKey, ns, name) {
		return tools.ToolOutputError(fmt.Sprintf(
			"schema not yet inspected for %s/%s: call %s with {\"namespace\":%q,\"tool\":%q} before calling %s",
			ns, name, GatewayToolListName, ns, name, GatewayToolCallName,
		))
	}
	if target.Execute == nil {
		return tools.ToolOutputError(fmt.Sprintf("tool %s/%s has no executor", ns, name))
	}

	args := in.Args
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if errMsg := validateRequiredArgs(target.InputSchema, args); errMsg != "" {
		return tools.ToolOutputError(fmt.Sprintf(
			"invalid arguments for %s/%s: %s\nExpected args schema for %s/%s: %s",
			ns, name, errMsg, ns, name, string(target.InputSchema),
		))
	}

	out := target.Execute(ctx, args, tctx)

	g.mu.Lock()
	limit := g.maxOutputBytes
	g.mu.Unlock()
	if limit > 0 && len(out.Text) > limit {
		out.Text = truncateToolOutput(out.Text, limit)
	}

	if out.IsError {
		hint := fmt.Sprintf("\nExpected args schema for %s/%s: %s", ns, name, string(target.InputSchema))
		if !strings.Contains(out.Text, "Expected args schema") {
			out.Text += hint
		}
	}
	return out
}

func validateRequiredArgs(schemaRaw, argsRaw json.RawMessage) string {
	var argsObj map[string]json.RawMessage
	if err := json.Unmarshal(argsRaw, &argsObj); err != nil || argsObj == nil {
		return "args must be a JSON object"
	}
	var schema struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(schemaRaw, &schema); err != nil || len(schema.Required) == 0 {
		return ""
	}
	var missing []string
	for _, req := range schema.Required {
		val, ok := argsObj[req]
		if !ok || strings.TrimSpace(string(val)) == "null" {
			missing = append(missing, req)
		}
	}
	if len(missing) > 0 {
		return fmt.Sprintf("missing required argument(s): %s", strings.Join(missing, ", "))
	}
	return ""
}

func truncateToolOutput(s string, maxBytes int) string {
	origLen := len(s)
	if origLen <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return fmt.Sprintf("%s\n... [output truncated from %d bytes to %d bytes; refine query/filters or inspect a narrower range]", s[:cut], origLen, cut)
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
