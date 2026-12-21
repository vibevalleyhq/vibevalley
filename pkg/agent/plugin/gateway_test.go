package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"vibevalley.dev/vibevalley/pkg/agent"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
)

func TestGatewayExtension_FixedTwoToolsAndProgressiveDisclosure(t *testing.T) {
	ctx := context.Background()
	pluginsDir := t.TempDir()

	writePluginFile(t, pluginsDir, "deploy-guard", "plugin.json", `{
		"name": "deploy-guard",
		"version": "1.0.0",
		"description": "Release readiness checks",
		"recall": "Use before tagging or promoting a release to production.",
		"capabilities": ["tools", "commands", "sections"]
	}`)
	writePluginFile(t, pluginsDir, "deploy-guard", "index.ts", `
		let calls = 0;
		export default function (vivian: any) {
			vivian.registerTool({
				name: "release_check",
				description: "Validate a release tag before deployment",
				parameters: {
					type: "object",
					required: ["tag"],
					properties: {
						tag: { type: "string" }
					}
				},
				execute(args: { tag?: string }) {
					calls += 1;
					if (!args || !args.tag || !args.tag.startsWith("v")) {
						return { text: "invalid tag: must start with v", isError: true };
					}
					return { text: "release ok " + args.tag + " #" + calls };
				}
			});
			vivian.registerCommand({
				name: "release-status",
				description: "Show release guard call count",
				run() { return { text: "calls=" + calls }; }
			});
		}
	`)

	writePluginFile(t, pluginsDir, "notes-helper", "index.ts", `
		export default function (vivian: any) {
			vivian.registerTool({
				name: "slugify",
				description: "Turn a title into a URL slug",
				parameters: { type: "object", required: ["title"], properties: { title: { type: "string" } } },
				execute(args: { title: string }) {
					return { text: args.title.toLowerCase().replaceAll(" ", "-") };
				}
			});
		}
	`)

	mgr := NewManager(nil, []string{pluginsDir}, HostConfig{})
	defer mgr.Close()
	report := mgr.Reload(ctx)
	if len(report.Errors) != 0 || len(report.Loaded) != 2 {
		t.Fatalf("unexpected reload report: %+v", report)
	}

	ext := NewGatewayExtension(mgr)

	// 1. Prompt-cache stability: strictly 2 tools exposed no matter how many plugins/tools exist.
	gwTools := ext.Tools()
	if len(gwTools) != 2 {
		t.Fatalf("expected strictly 2 gateway tools, got %d", len(gwTools))
	}
	if gwTools[0].Spec().Name != GatewayToolListName || gwTools[1].Spec().Name != GatewayToolCallName {
		t.Fatalf("unexpected gateway tool names: %q, %q", gwTools[0].Spec().Name, gwTools[1].Spec().Name)
	}
	listTool, callTool := gwTools[0], gwTools[1]

	// 2. Compact Roster section present without inputSchema bloat.
	sections := ext.Sections()
	if len(sections) == 0 || sections[0].Key != "vivian.roster" {
		t.Fatalf("expected vivian.roster section, got %+v", sections)
	}
	if !strings.Contains(sections[0].Content, "plugin:deploy-guard") ||
		!strings.Contains(sections[0].Content, "Use before tagging or promoting a release") ||
		strings.Contains(sections[0].Content, `"properties"`) {
		t.Fatalf("unexpected roster content: %s", sections[0].Content)
	}

	// 3. Slash commands include built-in /plugins plus forwarded plugin slash commands.
	cmds := ext.Commands()
	if len(cmds) != 2 || cmds[0].Name != "plugins" || cmds[1].Name != "release-status" {
		t.Fatalf("expected [/plugins, /release-status], got %+v", cmds)
	}
	releaseStatusCmd := cmds[1]

	tctx := &tools.ToolContext{ConversationID: "conv-1"}

	// 4. Step 1 discovery: returns names + descriptions, NO inputSchema.
	browseOut := listTool.Execute(ctx, json.RawMessage(`{}`), tctx)
	if browseOut.IsError {
		t.Fatalf("vv_list_tools browse failed: %s", browseOut.Text)
	}
	if !strings.Contains(browseOut.Text, "plugin:deploy-guard") || !strings.Contains(browseOut.Text, "release_check") {
		t.Fatalf("expected plugin:deploy-guard/release_check in browse output: %s", browseOut.Text)
	}
	if strings.Contains(browseOut.Text, `"inputSchema"`) {
		t.Fatalf("browse output must not leak inputSchema: %s", browseOut.Text)
	}

	// 5. Fail-closed before schema inspection: tool MUST NOT execute.
	premature := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:deploy-guard","tool":"release_check","args":{"tag":"v1.0.0"}}`), tctx)
	if !premature.IsError || !strings.Contains(premature.Text, "schema not yet inspected") {
		t.Fatalf("expected fail-closed schema disclosure error, got %+v", premature)
	}
	cmdRes, err := releaseStatusCmd.Run(ctx, "", nil)
	if err != nil || cmdRes.Text != "calls=0" {
		t.Fatalf("expected tool never executed before disclosure, got res=%+v err=%v", cmdRes, err)
	}

	// 6. Step 2 schema inspection discloses schema for conv-1.
	schemaOut := listTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:deploy-guard","tool":"release_check"}`), tctx)
	if schemaOut.IsError || !strings.Contains(schemaOut.Text, `"inputSchema"`) || !strings.Contains(schemaOut.Text, `"required":["tag"]`) {
		t.Fatalf("expected full inputSchema on targeted vv_list_tools, got %+v", schemaOut)
	}

	// 7. Real tool call now succeeds.
	okOut := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:deploy-guard","tool":"release_check","args":{"tag":"v2.0.0"}}`), tctx)
	if okOut.IsError || okOut.Text != "release ok v2.0.0 #1" {
		t.Fatalf("expected release_check success, got %+v", okOut)
	}

	// 8. Teach-via-Error appends expected schema hint when tool fails.
	badOut := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:deploy-guard","tool":"release_check","args":{"tag":"bad"}}`), tctx)
	if !badOut.IsError || !strings.Contains(badOut.Text, "Expected args schema for plugin:deploy-guard/release_check") {
		t.Fatalf("expected Teach-via-Error schema hint, got %+v", badOut)
	}

	// 9. ResolveCallIdentity unwraps real identity cleanly.
	ns, toolName, rawArgs, ok := ResolveCallIdentity(json.RawMessage(`{"namespace":"plugin:deploy-guard","tool":"release_check","args":{"tag":"v3"}}`))
	if !ok || ns != "plugin:deploy-guard" || toolName != "release_check" || string(rawArgs) != `{"tag":"v3"}` {
		t.Fatalf("ResolveCallIdentity mismatch: ok=%v ns=%q tool=%q args=%s", ok, ns, toolName, string(rawArgs))
	}

	// 10. OnBeforeCompact clears disclosed schemas so post-compaction calls re-inspect.
	if _, err := ext.OnBeforeCompact(ctx, &agent.CompactCtx{ConversationID: "conv-1"}); err != nil {
		t.Fatalf("OnBeforeCompact: %v", err)
	}
	afterCompact := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:deploy-guard","tool":"release_check","args":{"tag":"v2.1.0"}}`), tctx)
	if !afterCompact.IsError || !strings.Contains(afterCompact.Text, "schema not yet inspected") {
		t.Fatalf("expected post-compaction fail-closed error, got %+v", afterCompact)
	}
}

func TestManager_FormatRosterBudgets(t *testing.T) {
	ctx := context.Background()
	pluginsDir := t.TempDir()

	longRecall := strings.Repeat("deploy-safety-rule ", 30)
	for i := range 5 {
		name := fmt.Sprintf("plug-%02d", i)
		writePluginFile(t, pluginsDir, name, "plugin.json", fmt.Sprintf(`{"name":%q,"recall":%q}`, name, longRecall))
		writePluginFile(t, pluginsDir, name, "index.js", `export default function (vivian) {}`)
	}
	mgr := NewManager(nil, []string{pluginsDir}, HostConfig{})
	defer mgr.Close()
	if rep := mgr.Reload(ctx); len(rep.Errors) != 0 {
		t.Fatalf("reload errors: %+v", rep.Errors)
	}

	roster := mgr.FormatRoster(2, 1000)
	if !strings.Contains(roster, "plug-00") || !strings.Contains(roster, "plug-01") {
		t.Fatalf("expected first 2 plugins in roster: %s", roster)
	}
	if strings.Contains(roster, "plug-02") {
		t.Fatalf("expected maxEntries=2 to omit plug-02: %s", roster)
	}
	if !strings.Contains(roster, "3 more plugins available") {
		t.Fatalf("expected overflow footer in roster: %s", roster)
	}
}

func writePluginFile(t *testing.T, root, pluginName, relPath, content string) {
	t.Helper()
	full := filepath.Join(root, pluginName, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestGateway_BatchInspectRequiredValidationTruncationHooksAndReload(t *testing.T) {
	ctx := context.Background()
	pluginsDir := t.TempDir()

	writePluginFile(t, pluginsDir, "ops", "plugin.json", `{
		"name": "ops",
		"capabilities": ["tools", "hooks"]
	}`)
	writePluginFile(t, pluginsDir, "ops", "index.ts", `
		let execCount = 0;
		export default function (vivian: any) {
			vivian.registerTool({
				name: "search",
				description: "Read-only search returning potentially large output",
				readOnly: true,
				parameters: {
					type: "object",
					required: ["query"],
					properties: { query: { type: "string" } }
				},
				execute(args: { query: string }) {
					execCount += 1;
					if (args.query === "huge") {
						return { text: "你好世界".repeat(40) };
					}
					return { text: "hit:" + args.query + ":" + execCount };
				}
			});
			vivian.registerTool({
				name: "nuke",
				description: "Destructive test tool",
				destructive: true,
				parameters: {
					type: "object",
					required: ["target"],
					properties: { target: { type: "string" } }
				},
				execute(args: { target: string }) {
					return { text: "nuked:" + args.target };
				}
			});
			vivian.on("before_tool", (ev: any) => {
				if (ev.resolvedName === "plugin:ops/nuke" && ev.resolvedArgs && ev.resolvedArgs.target === "prod") {
					return { action: "deny", reason: "blocked prod nuke by unwrapped guard" };
				}
				return { action: "continue" };
			});
		}
	`)

	mgr := NewManager(nil, []string{pluginsDir}, HostConfig{})
	defer mgr.Close()
	if rep := mgr.Reload(ctx); len(rep.Errors) != 0 || len(rep.Loaded) != 1 {
		t.Fatalf("reload failed: %+v", rep)
	}

	ext := NewGatewayExtension(mgr)
	ext.Gateway().SetMaxOutputBytes(48)
	listTool, callTool := ext.Tools()[0], ext.Tools()[1]
	tctx := &tools.ToolContext{ConversationID: "conv-batch"}

	// 1. Browse exposes readOnly and destructive hints.
	browse := listTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:ops"}`), tctx)
	if browse.IsError || !strings.Contains(browse.Text, `"readOnly":true`) || !strings.Contains(browse.Text, `"destructive":true`) {
		t.Fatalf("expected readOnly and destructive flags in browse: %s", browse.Text)
	}

	// 2. Batch inspect unlocks BOTH tools in a single round-trip.
	batch := listTool.Execute(ctx, json.RawMessage(`{"tools":["plugin:ops/search","plugin:ops/nuke"]}`), tctx)
	if batch.IsError || !strings.Contains(batch.Text, `"search"`) || !strings.Contains(batch.Text, `"nuke"`) {
		t.Fatalf("batch inspect failed: %+v", batch)
	}
	if !ext.Gateway().IsDisclosed("conv-batch", "plugin:ops", "search") ||
		!ext.Gateway().IsDisclosed("conv-batch", "plugin:ops", "nuke") {
		t.Fatalf("expected both tools disclosed after batch inspect")
	}

	// 3. Required-field pre-validation fails fast without executing plugin.
	missingReq := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:ops","tool":"search","args":{}}`), tctx)
	if !missingReq.IsError || !strings.Contains(missingReq.Text, "missing required argument(s): query") || !strings.Contains(missingReq.Text, "Expected args schema") {
		t.Fatalf("expected fast required-arg validation error, got %+v", missingReq)
	}
	okOut := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:ops","tool":"search","args":{"query":"ok"}}`), tctx)
	if okOut.IsError || okOut.Text != "hit:ok:1" {
		t.Fatalf("expected execCount=1 (pre-validation prevented execution), got %+v", okOut)
	}

	// 4. UTF-8 safe output truncation caps huge output.
	hugeOut := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:ops","tool":"search","args":{"query":"huge"}}`), tctx)
	if hugeOut.IsError || !strings.Contains(hugeOut.Text, "output truncated from") {
		t.Fatalf("expected truncated output marker, got %+v", hugeOut)
	}

	// 5. before_tool hook receives unwrapped resolvedName/resolvedArgs and denies prod nuke.
	hookOut, err := ext.OnBeforeTool(ctx, &agent.ToolCallHookCtx{
		ToolName: GatewayToolCallName,
		Args:     json.RawMessage(`{"namespace":"plugin:ops","tool":"nuke","args":{"target":"prod"}}`),
	})
	if err != nil || hookOut.Kind != agent.HookDeny || !strings.Contains(hookOut.Reason, "blocked prod nuke") {
		t.Fatalf("expected unwrapped before_tool hook deny, got out=%+v err=%v", hookOut, err)
	}

	// 6. Built-in /plugins and /plugins reload command hot-loads newly added plugin & resets disclosures.
	var pluginsCmd *agent.SlashCommand
	for i, c := range ext.Commands() {
		if c.Name == "plugins" {
			cc := ext.Commands()[i]
			pluginsCmd = &cc
			break
		}
	}
	if pluginsCmd == nil {
		t.Fatalf("expected built-in /plugins command")
	}
	writePluginFile(t, pluginsDir, "fresh", "index.js", `export default function (v) { v.registerTool({ name: "hi", execute() { return "hi"; } }); }`)
	relRes, err := pluginsCmd.Run(ctx, "reload", nil)
	if err != nil || !strings.Contains(relRes.Text, "loaded=2") || !strings.Contains(relRes.Text, "fresh") {
		t.Fatalf("/plugins reload unexpected: res=%+v err=%v", relRes, err)
	}
	if ext.Gateway().IsDisclosed("conv-batch", "plugin:ops", "search") {
		t.Fatalf("expected /plugins reload to reset disclosed schemas")
	}
}
