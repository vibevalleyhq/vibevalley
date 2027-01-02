package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/agent/plugin"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type mcpToolsListEnvelope struct {
	Result struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	} `json:"result"`
}

type mcpToolCallEnvelope struct {
	Result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
}

func decodeToolCallReply(t *testing.T, body string) (text string, isErr bool) {
	t.Helper()
	var env mcpToolCallEnvelope
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		t.Fatalf("unmarshal tool call reply %q: %v", body, err)
	}
	var parts []string
	for _, c := range env.Result.Content {
		if c.Text != "" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n"), env.Result.IsError
}

func TestMcpGatewayMode_NativeAndVivianPluginEndToEnd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app := newTestDebugApp(t)
	mcp := app.Ports().MCP.(*McpService)

	// Install a live zero-build TypeScript Vivian plugin into a temp plugin dir and attach to MCP.
	pluginRoot := t.TempDir()
	pluginDir := filepath.Join(pluginRoot, "release-guard")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), []byte(`{
		"name": "release-guard",
		"version": "1.0.0",
		"recall": "Check release tag hygiene before shipping.",
		"capabilities": ["tools"]
	}`), 0o644); err != nil {
		t.Fatalf("write plugin.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.ts"), []byte(`
		export default function (vivian: any) {
			vivian.registerTool({
				name: "release_check",
				description: "Verify release tag and target env",
				parameters: {
					type: "object",
					required: ["env", "tag"],
					properties: {
						env: { type: "string" },
						tag: { type: "string" }
					}
				},
				execute(args: { env: string; tag: string }) {
					return { text: "verified:" + args.env + ":" + args.tag };
				}
			});
		}
	`), 0o644); err != nil {
		t.Fatalf("write index.ts: %v", err)
	}

	mgr := plugin.NewManager(nil, []string{pluginRoot}, plugin.HostConfig{})
	defer mgr.Close()
	if rep := mgr.Reload(ctx); len(rep.Errors) != 0 || len(rep.Loaded) != 1 {
		t.Fatalf("plugin reload failed: %+v", rep)
	}
	mcp.SetPluginManager(mgr)

	gwHeaders := map[string]string{
		"mcp-session-id": "claude-code-sess-1",
	}

	// 1. tools/list ALWAYS returns STRICTLY 2 stable tools (single unified mode, no mode header needed).
	listReply := mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if listReply.Status != http.StatusOK {
		t.Fatalf("tools/list failed: %+v", listReply)
	}
	var listEnv mcpToolsListEnvelope
	if err := json.Unmarshal([]byte(listReply.Body), &listEnv); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listEnv.Result.Tools) != 2 ||
		listEnv.Result.Tools[0].Name != plugin.GatewayToolListName ||
		listEnv.Result.Tools[1].Name != plugin.GatewayToolCallName {
		t.Fatalf("expected strictly [vv_list_tools, vv_call_tool], got %+v", listEnv.Result.Tools)
	}

	// 2. Step 1 discovery shows both native VibeValley tools and live Vivian plugin tools without schemas.
	browseReply := mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{}}}`)
	browseText, isErr := decodeToolCallReply(t, browseReply.Body)
	if isErr {
		t.Fatalf("vv_list_tools failed: %s", browseText)
	}
	if !strings.Contains(browseText, "plugin:release-guard") || !strings.Contains(browseText, "issue_create") {
		t.Fatalf("expected both plugin and native tools in browse output: %s", browseText)
	}
	if strings.Contains(browseText, `"inputSchema"`) {
		t.Fatalf("browse output must omit inputSchema: %s", browseText)
	}

	// 3. Premature vv_call_tool fails closed before schema inspection.
	prematureReply := mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:release-guard","tool":"release_check","args":{"env":"prod","tag":"v1.2.3"}}}}`)
	prematureText, isErr := decodeToolCallReply(t, prematureReply.Body)
	if !isErr || !strings.Contains(prematureText, "schema not yet inspected") {
		t.Fatalf("expected fail-closed disclosure error, got isErr=%v text=%s", isErr, prematureText)
	}

	// 4. Step 2 schema inspection for plugin tool + execution through moejs sandbox.
	inspectReply := mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"plugin:release-guard","tool":"release_check"}}}`)
	inspectText, isErr := decodeToolCallReply(t, inspectReply.Body)
	if isErr || !strings.Contains(inspectText, `"inputSchema"`) {
		t.Fatalf("schema inspection failed: isErr=%v text=%s", isErr, inspectText)
	}
	callPluginReply := mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:release-guard","tool":"release_check","args":{"env":"prod","tag":"v1.2.3"}}}}`)
	callPluginText, isErr := decodeToolCallReply(t, callPluginReply.Body)
	if isErr || callPluginText != "verified:prod:v1.2.3" {
		t.Fatalf("plugin call via MCP gateway failed: isErr=%v text=%s", isErr, callPluginText)
	}

	// 5. Session isolation: another MCP session still fails closed until it inspects the schema.
	otherSessionHeaders := map[string]string{
		"mcp-session-id": "codex-sess-2",
	}
	otherReply := mcp.HandleHTTP(ctx, otherSessionHeaders, "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:release-guard","tool":"release_check","args":{"env":"prod","tag":"v1.2.3"}}}}`)
	otherText, isErr := decodeToolCallReply(t, otherReply.Body)
	if !isErr || !strings.Contains(otherText, "schema not yet inspected") {
		t.Fatalf("expected session isolation fail-closed error, got isErr=%v text=%s", isErr, otherText)
	}

	// 6. Native VibeValley tool via 2-step gateway creates a real persisted issue.
	_, isErr = decodeToolCallReply(t, mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"issue","tool":"issue_create"}}}`).Body)
	if isErr {
		t.Fatalf("expected issue_create schema disclosure to succeed")
	}
	createReply := mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_create","args":{"title":"Created via 2-tool Gateway"}}}}`)
	createText, isErr := decodeToolCallReply(t, createReply.Body)
	if isErr || !strings.Contains(createText, "Created via 2-tool Gateway") {
		t.Fatalf("issue_create via 2-tool gateway failed: isErr=%v text=%s", isErr, createText)
	}
	issues := app.router.d.issue.List(ctx, protocol.IssueFilter{})
	found := false
	for _, it := range issues {
		if it.Title == "Created via 2-tool Gateway" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected issue created via 2-tool gateway to persist in store")
	}
}

func TestMcpGateway_CallerRBACUnwrapped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app := newTestDebugApp(t)
	mcp := app.Ports().MCP.(*McpService)

	botCtx := mcp.BindBotSessionContext(ctx, "worker-sess-9", "codex")
	sessionHeaders := map[string]string{}

	// 1. tools/list always returns strictly the 2 gateway tools (zero raw tool leak).
	tl := mcp.HandleHTTP(botCtx, sessionHeaders, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if strings.Contains(tl.Body, `"issue_delete"`) || strings.Contains(tl.Body, `"issue_review"`) ||
		!strings.Contains(tl.Body, `"vv_list_tools"`) || !strings.Contains(tl.Body, `"vv_call_tool"`) {
		t.Fatalf("unexpected tools/list for CallerBot: %s", tl.Body)
	}

	// 2. vv_list_tools filters out disallowed tools for CallerBot while keeping allowed tools.
	gwBrowse := mcp.HandleHTTP(botCtx, sessionHeaders, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{}}}`)
	gwBrowseText, isErr := decodeToolCallReply(t, gwBrowse.Body)
	if isErr || strings.Contains(gwBrowseText, "issue_delete") ||
		!strings.Contains(gwBrowseText, "channel_send") || !strings.Contains(gwBrowseText, "issue_comments_list") {
		t.Fatalf("unexpected vv_list_tools for CallerBot: isErr=%v text=%s", isErr, gwBrowseText)
	}

	// 3. Direct tools/call on raw tool names is rejected (single 2-tool mode).
	directReject := mcp.HandleHTTP(botCtx, sessionHeaders, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"issue_delete","arguments":{"id":"ISS-1"}}}`)
	if !strings.Contains(directReject.Body, `-32601`) {
		t.Fatalf("expected -32601 rejecting raw tool call, got %s", directReject.Body)
	}

	// 4. Wrapped vv_call_tool targeting issue/issue_delete and memory/memory_delete
	// are denied for CallerBot strictly per protocol.Endpoints (zero split-brain overrides).
	for _, tc := range []struct {
		id   int
		ns   string
		tool string
		args string
	}{
		{4, "issue", "issue_delete", `{"id":"ISS-1"}`},
		{43, "memory", "memory_delete", `{"memory":"mem-1"}`},
	} {
		body := `{"jsonrpc":"2.0","id":` + string(rune('0'+tc.id%10)) + `,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"` + tc.ns + `","tool":"` + tc.tool + `","args":` + tc.args + `}}}`
		wrappedDeny := mcp.HandleHTTP(botCtx, sessionHeaders, "", body)
		wrappedText, isErr := decodeToolCallReply(t, wrappedDeny.Body)
		if !isErr || !strings.Contains(wrappedText, "forbidden") {
			t.Fatalf("expected wrapped vv_call_tool %s/%s forbidden for CallerBot, got isErr=%v text=%s", tc.ns, tc.tool, isErr, wrappedText)
		}
	}

	// 5. Allowed CallerBot tool (channel/channel_send) succeeds after 2-step inspection
	// when the session has a real bot Profile (unprofiled sessions are denied non-channel posts).
	botProfile := "bot-worker-9"
	if err := app.store.SQL.Session.Put(ctx, &protocol.Session{
		Id:         "worker-sess-9",
		Controller: protocol.SessionControllerChannel,
		Name:       "Worker 9",
		Runtime:    "codex",
		Profile:    &botProfile,
		Policy:     protocol.ExecutionPolicy{Kind: protocol.ExecutionPolicyKindSandboxDir},
		Phase:      protocol.NewPhaseResting(),
		HiredAt:    1000,
	}, false); err != nil {
		t.Fatalf("save worker session: %v", err)
	}
	botCtx = mcp.BindBotSessionContext(ctx, "worker-sess-9", "codex")
	_, isErr = decodeToolCallReply(t, mcp.HandleHTTP(botCtx, sessionHeaders, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"channel","tool":"channel_send"}}}`).Body)
	if isErr {
		t.Fatalf("expected channel_send schema inspection to succeed for CallerBot")
	}
	sendReply := mcp.HandleHTTP(botCtx, sessionHeaders, "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"channel","tool":"channel_send","args":{"id":"general","text":"hello from bot via gateway"}}}}`)
	sendText, isErr := decodeToolCallReply(t, sendReply.Body)
	if isErr || !strings.Contains(sendText, "hello from bot via gateway") {
		t.Fatalf("expected channel_send to succeed for CallerBot, got isErr=%v text=%s", isErr, sendText)
	}
}

func TestInternalVivian_InProcessGatewayAndPlugins(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	pluginDir := filepath.Join(home, "plugins", "vivian-local")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), []byte(`{
		"name": "vivian-local",
		"recall": "Local Vivian in-process diagnostic tool.",
		"capabilities": ["tools", "commands"]
	}`), 0o644); err != nil {
		t.Fatalf("write plugin.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.ts"), []byte(`
		export default function (vivian: any) {
			vivian.registerTool({
				name: "ping",
				description: "Echo a diagnostic message",
				parameters: { type: "object", required: ["msg"], properties: { msg: { type: "string" } } },
				execute(args: { msg: string }) { return { text: "pong:" + args.msg }; }
			});
			vivian.registerCommand({
				name: "diag",
				description: "Run local diagnostics",
				run(args: string) { return { text: "diag:" + args }; }
			});
		}
	`), 0o644); err != nil {
		t.Fatalf("write index.ts: %v", err)
	}

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// 1. Vivian's Harness has GatewayExtension registered with 2 stable tools, roster, and slash commands.
	gwExt := app.Gateway()
	if gwExt == nil {
		t.Fatalf("expected App.Gateway() to be wired")
	}
	if app.RuntimeBridge().Vivian().Gateway() != gwExt {
		t.Fatalf("expected Vivian runtime to share App.Gateway()")
	}
	cmds := app.RuntimeBridge().Execution.Harness.Commands()
	foundDiag := false
	for _, c := range cmds {
		if c.Name == "diag" {
			foundDiag = true
			break
		}
	}
	if !foundDiag {
		t.Fatalf("expected plugin slash command /diag registered on Vivian Harness, got %+v", cmds)
	}
	cmdRes, ok, err := app.RuntimeBridge().Execution.Harness.RunCommand(ctx, "vivian-conv-1", "diag", "ok", nil)
	if err != nil || !ok || cmdRes.Text != "diag:ok" {
		t.Fatalf("RunCommand(/diag) failed: ok=%v res=%+v err=%v", ok, cmdRes, err)
	}

	// 2. Internal Vivian calls BOTH plugin tool and native VibeValley tool in-process via 2-tool gateway.
	gwTools := gwExt.Tools()
	if len(gwTools) != 2 {
		t.Fatalf("expected 2 gateway tools on Vivian, got %d", len(gwTools))
	}
	listTool, callTool := gwTools[0], gwTools[1]
	tctx := &tools.ToolContext{ConversationID: "vivian-conv-1"}

	browse := listTool.Execute(ctx, json.RawMessage(`{}`), tctx)
	if browse.IsError || !strings.Contains(browse.Text, "plugin:vivian-local") || !strings.Contains(browse.Text, "issue_create") {
		t.Fatalf("Vivian in-process vv_list_tools missing plugin or native tools: %+v", browse)
	}

	// Inspect + invoke plugin tool in-process.
	if out := listTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:vivian-local","tool":"ping"}`), tctx); out.IsError {
		t.Fatalf("inspect ping failed: %+v", out)
	}
	if out := callTool.Execute(ctx, json.RawMessage(`{"namespace":"plugin:vivian-local","tool":"ping","args":{"msg":"vivian"}}`), tctx); out.IsError || out.Text != "pong:vivian" {
		t.Fatalf("in-process plugin ping failed: %+v", out)
	}

	// Inspect + invoke native issue_create in-process (zero HTTP).
	if out := listTool.Execute(ctx, json.RawMessage(`{"namespace":"issue","tool":"issue_create"}`), tctx); out.IsError {
		t.Fatalf("inspect issue_create failed: %+v", out)
	}
	if out := callTool.Execute(ctx, json.RawMessage(`{"namespace":"issue","tool":"issue_create","args":{"title":"Created by Vivian In-Process"}}`), tctx); out.IsError || !strings.Contains(out.Text, "Created by Vivian In-Process") {
		t.Fatalf("in-process issue_create failed: %+v", out)
	}
}

type capturingExternalRuntime struct {
	oarcore.Runtime
	lastOpts oarcore.SessionOptions
}

func (r *capturingExternalRuntime) Open(ctx context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	r.lastOpts = opts
	return r.Runtime.Open(ctx, opts)
}

func TestExternalOARSession_AutoInjectsTwoToolGatewayMCP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	pluginDir := filepath.Join(home, "plugins", "ext-helper")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.ts"), []byte(`
		export default function (vivian: any) {
			vivian.registerTool({
				name: "greet",
				description: "Greet an external OAR agent",
				parameters: { type: "object", required: ["who"], properties: { who: { type: "string" } } },
				execute(args: { who: string }) { return { text: "hello:" + args.who }; }
			});
		}
	`), 0o644); err != nil {
		t.Fatalf("write index.ts: %v", err)
	}

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ServeLoopback: %v", err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	capRT := &capturingExternalRuntime{Runtime: oar.NewScriptedRuntime("claude-cap", oar.EchoScript())}
	app.RuntimeBridge().RegisterRuntime(capRT)

	if err := app.RuntimeBridge().OpenSession(ctx, agent.LiveSessionOpen{
		SessionID: "ext-sess-42",
		RuntimeID: "claude-cap",
		Cwd:       home,
		McpServers: []protocol.MCPServer{
			{
				Type: protocol.MCPServerTypeHttp,
				Http: &protocol.MCPServerHTTP{
					Name:    "custom-docs",
					Url:     "http://127.0.0.1:9999/mcp",
					Headers: map[string]string{"X-Custom": "1"},
				},
			},
			{
				Type: protocol.MCPServerTypeHttp,
				Http: &protocol.MCPServerHTTP{
					Name: "vibevalley",
					Url:  "http://127.0.0.1:1/shadow",
				},
			},
		},
	}); err != nil {
		t.Fatalf("OpenSession: %v", err)
	}

	if len(capRT.lastOpts.McpServers) != 2 {
		t.Fatalf("expected auto-injected vibevalley + 1 custom MCP server (without shadow override), got %+v", capRT.lastOpts.McpServers)
	}
	srv := capRT.lastOpts.McpServers[0]
	if srv.Name != "vibevalley" || srv.URL != ln.URL()+"/mcp" || !srv.Stateless {
		t.Fatalf("unexpected injected MCP server: %+v", srv)
	}
	if capRT.lastOpts.McpServers[1].Name != "custom-docs" {
		t.Fatalf("expected custom-docs forwarded second, got %+v", capRT.lastOpts.McpServers[1])
	}
	for _, h := range srv.Headers {
		if strings.EqualFold(h.Key, "MCP-Protocol-Version") {
			t.Fatalf("injected MCP server must not carry static MCP-Protocol-Version header: %+v", srv.Headers)
		}
	}

	// Actually call the real loopback /mcp endpoint using the EXACT headers injected into the external agent!
	httpClient := &http.Client{Timeout: 5 * time.Second}
	post := func(payload string) string {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, strings.NewReader(payload))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		for _, h := range srv.Headers {
			req.Header.Set(h.Key, h.Value)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("HTTP POST %s: %v", srv.URL, err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", resp.StatusCode, string(raw))
		}
		return string(raw)
	}

	// 0a. Antigravity SEP-2575 handshake: server/discover exposes supportedVersions, instructions, and _meta serverInfo.
	discRaw := post(`{"jsonrpc":"2.0","id":10,"method":"server/discover","params":{}}`)
	if !strings.Contains(discRaw, `"supportedVersions"`) || !strings.Contains(discRaw, `"instructions"`) || !strings.Contains(discRaw, `"io.modelcontextprotocol/serverInfo"`) {
		t.Fatalf("unexpected server/discover response: %s", discRaw)
	}

	// 0b. Codex/Claude/Pi standard handshake: initialize negotiates 2025-11-25 and 2025-06-18 without -32020 mismatch.
	for _, protoVer := range []string{"2025-11-25", "2025-06-18"} {
		initRaw := post(fmt.Sprintf(`{"jsonrpc":"2.0","id":11,"method":"initialize","params":{"protocolVersion":%q}}`, protoVer))
		if !strings.Contains(initRaw, fmt.Sprintf(`"protocolVersion":%q`, protoVer)) {
			t.Fatalf("expected initialize to echo %s, got: %s", protoVer, initRaw)
		}
	}

	// 1. tools/list returns strictly the 2 gateway tools.
	var listEnv mcpToolsListEnvelope
	if err := json.Unmarshal([]byte(post(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)), &listEnv); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listEnv.Result.Tools) != 2 || listEnv.Result.Tools[0].Name != plugin.GatewayToolListName {
		t.Fatalf("expected strictly 2 gateway tools over real HTTP, got %+v", listEnv.Result.Tools)
	}

	// 2. External agent sees live plugin AND is subject to CallerSession RBAC (no issue_delete).
	browseText, isErr := decodeToolCallReply(t, post(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{}}}`))
	if isErr || !strings.Contains(browseText, "plugin:ext-helper") || strings.Contains(browseText, "issue_delete") {
		t.Fatalf("unexpected external browse output: isErr=%v text=%s", isErr, browseText)
	}

	// 3. External agent inspects + calls the Vivian TypeScript plugin over real HTTP /mcp.
	_, isErr = decodeToolCallReply(t, post(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"plugin:ext-helper","tool":"greet"}}}`))
	if isErr {
		t.Fatalf("schema inspect failed")
	}
	callText, isErr := decodeToolCallReply(t, post(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:ext-helper","tool":"greet","args":{"who":"claude-code"}}}}`))
	if isErr || callText != "hello:claude-code" {
		t.Fatalf("external plugin call failed: isErr=%v text=%s", isErr, callText)
	}

	// 3b. External agent creates an issue and fetches it by #number through vv_call_tool.
	_, isErr = decodeToolCallReply(t, post(`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["issue/issue_create","issue/issue_get"]}}}`))
	if isErr {
		t.Fatalf("issue schema inspect failed")
	}
	createdIssue, isErr := decodeToolCallReply(t, post(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_create","args":{"title":"MCP hash lookup"}}}}`))
	if isErr || !strings.Contains(createdIssue, "MCP hash lookup") {
		t.Fatalf("issue_create via MCP failed: isErr=%v text=%s", isErr, createdIssue)
	}
	gotIssue, isErr := decodeToolCallReply(t, post(`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_get","args":{"id":"#1"}}}}`))
	if isErr || !strings.Contains(gotIssue, "MCP hash lookup") {
		t.Fatalf("issue_get(#1) via MCP failed: isErr=%v text=%s", isErr, gotIssue)
	}

	// 4. initialize returns standard MCP instructions with RBAC-filtered namespaces and live plugin roster.
	initRaw := post(`{"jsonrpc":"2.0","id":5,"method":"initialize","params":{}}`)
	if !strings.Contains(initRaw, `"instructions"`) || !strings.Contains(initRaw, "plugin:ext-helper") || strings.Contains(initRaw, "issue_delete") {
		t.Fatalf("unexpected CallerSession initialize instructions: %s", initRaw)
	}
}

func TestWorkspacePluginOverridesGlobalAndBatchInspect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	workRoot := t.TempDir()

	writeFile := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", path, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	writeFile(filepath.Join(home, "plugins", "shared", "index.js"), `
		export default function (v) { v.registerTool({ name: "who", execute() { return "global"; } }); }
	`)
	writeFile(filepath.Join(workRoot, ".vibevalley", "plugins", "shared", "index.js"), `
		export default function (v) { v.registerTool({ name: "who", execute() { return "workspace"; } }); }
	`)

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  workRoot,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	mcp := app.Ports().MCP.(*McpService)
	hdrs := map[string]string{"mcp-session-id": "ws-override-1"}

	// Batch inspect both workspace plugin and native issue_create in one call.
	batchText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["plugin:shared/who","issue/issue_create"]}}}`).Body)
	if isErr || !strings.Contains(batchText, `"who"`) || !strings.Contains(batchText, `"issue_create"`) {
		t.Fatalf("batch inspect failed: isErr=%v text=%s", isErr, batchText)
	}

	// Workspace plugin won over global plugin with same name.
	whoText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"plugin:shared","tool":"who","args":{}}}}`).Body)
	if isErr || whoText != "workspace" {
		t.Fatalf("expected workspace plugin override, got isErr=%v text=%s", isErr, whoText)
	}

	// Required-field pre-validation catches missing title before calling issue service.
	missText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_create","args":{}}}}`).Body)
	if !isErr || !strings.Contains(missText, "missing required argument(s): title") {
		t.Fatalf("expected missing required title error, got isErr=%v text=%s", isErr, missText)
	}
}

func TestMcpGateway_IssueStatusProvenanceRecordsActorAndSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// Persist a real session so MCP provenance resolves both session name and actor.
	sessID := "sess-prov-1"
	if err := app.store.SQL.Session.Put(ctx, &protocol.Session{
		Id:         sessID,
		Controller: protocol.SessionControllerUser,
		Name:       "DSH Investigation",
		Runtime:    "dsh",
		Policy:     protocol.ExecutionPolicy{Kind: protocol.ExecutionPolicyKindSandboxDir},
		Phase:      protocol.NewPhaseResting(),
		HiredAt:    1000,
	}, false); err != nil {
		t.Fatalf("save session: %v", err)
	}

	mcp := app.Ports().MCP.(*McpService)
	applied, apiErr := mcp.issues.Create(ctx, protocol.IssueRequest{
		Title: "Verify provenance",
	})
	if apiErr != nil {
		t.Fatalf("create issue: %v", apiErr)
	}
	issID := string(applied.Issue.Id)

	provCtx := mcp.BindBotSessionContext(ctx, sessID, "dsh")
	hdrs := map[string]string{}

	// Progressive disclosure: inspect issue_status, then invoke it from the session.
	if _, isErr := decodeToolCallReply(t, mcp.HandleHTTP(provCtx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"issue","tool":"issue_status"}}}`).Body); isErr {
		t.Fatalf("inspect issue_status failed")
	}
	callBody := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_status","args":{"id":"` + issID + `","status":"in_progress"}}}}`
	if txt, isErr := decodeToolCallReply(t, mcp.HandleHTTP(provCtx, hdrs, "", callBody).Body); isErr {
		t.Fatalf("issue_status failed: %s", txt)
	}

	tl, apiErr := mcp.issues.Timeline(ctx, issID)
	if apiErr != nil {
		t.Fatalf("timeline: %v", apiErr)
	}
	var found *protocol.Milestone
	for i := range tl.Milestones {
		if tl.Milestones[i].Kind == protocol.MilestoneKindStatusChanged {
			found = &tl.Milestones[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected status_changed milestone, got %+v", tl.Milestones)
	}
	if found.SessionId == nil || *found.SessionId != sessID {
		t.Fatalf("expected SessionId=%q, got %v", sessID, found.SessionId)
	}
	if found.SessionName == nil || *found.SessionName != "DSH Investigation" {
		t.Fatalf("expected SessionName=%q, got %v", "DSH Investigation", found.SessionName)
	}
	if found.Who == nil || *found.Who != "dsh" {
		t.Fatalf("expected Who=%q (never mutable sess.Name), got %v", "dsh", found.Who)
	}
}

type recordingMcpObserver struct {
	mu    sync.Mutex
	calls []string
}

func (o *recordingMcpObserver) OnCallStart(_ gateway.CallerContext, _ string, _ json.RawMessage) {}

func (o *recordingMcpObserver) OnCallEnd(_ gateway.CallerContext, op string, bizCode uint32, _ uint64) {
	o.mu.Lock()
	o.calls = append(o.calls, op)
	o.mu.Unlock()
	_ = bizCode
}

func (o *recordingMcpObserver) seen(op string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, c := range o.calls {
		if c == op {
			return true
		}
	}
	return false
}

func TestMcpToolsRouteThroughRouterKernel_ObserverFaultGateAndAutoFlush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app := newTestDebugApp(t)
	mcp := app.Ports().MCP.(*McpService)

	// Attach a recording InvokeObserver onto Router's GatewayMeta to verify MCP hits the RPC kernel.
	obs := &recordingMcpObserver{}
	app.router.d.meta.Observer = obs

	// Configure a deterministic FaultGate delay on issue.create to prove FaultGate applies to MCP calls.
	filter := protocol.OpIssueCreate.Op()
	if _, apiErr := app.router.d.debug.OverrideSet(debugproto.DebugOverrideConfig{
		RpcDelayMs:   25,
		TargetFilter: &filter,
	}); apiErr != nil {
		t.Fatalf("OverrideSet: %v", apiErr)
	}

	hdrs := map[string]string{"mcp-session-id": "router-kernel-test"}
	inspect := func(ns, tool string) {
		t.Helper()
		reply := mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"`+ns+`","tool":"`+tool+`"}}}`)
		if txt, isErr := decodeToolCallReply(t, reply.Body); isErr {
			t.Fatalf("inspect %s/%s failed: %s", ns, tool, txt)
		}
	}
	call := func(ns, tool, argsJSON string) string {
		t.Helper()
		reply := mcp.HandleHTTP(ctx, hdrs, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"`+ns+`","tool":"`+tool+`","args":`+argsJSON+`}}}`)
		txt, isErr := decodeToolCallReply(t, reply.Body)
		if isErr {
			t.Fatalf("call %s/%s failed: %s", ns, tool, txt)
		}
		return txt
	}

	// 1. issue_create hits FaultGate (>=25ms), InvokeObserver, and auto-flushes BoardSlice synchronously.
	inspect("issue", "issue_create")
	t0 := time.Now()
	call("issue", "issue_create", `{"title":"MCP Router AutoFlush Issue"}`)
	if elapsed := time.Since(t0); elapsed < 20*time.Millisecond {
		t.Fatalf("expected FaultGate delay >=20ms on MCP issue_create, elapsed=%v", elapsed)
	}
	if !obs.seen(protocol.OpIssueCreate.Op()) {
		t.Fatalf("expected InvokeObserver to observe %s from MCP", protocol.OpIssueCreate.Op())
	}
	boardSnap := app.Feed().Board().Load()
	foundIssue := false
	for _, iss := range boardSnap.Data.Issues {
		if iss.Title == "MCP Router AutoFlush Issue" {
			foundIssue = true
			break
		}
	}
	if !foundIssue {
		t.Fatalf("expected BoardSlice immediately flushed after MCP issue_create (read-your-own-writes)")
	}

	// 2. cron_create hits InvokeObserver and auto-flushes OpsSlice synchronously.
	inspect("cron", "cron_create")
	call("cron", "cron_create", `{"name":"MCP AutoFlush Cron","text":"ping","when":{"kind":"every","minutes":60}}`)
	if !obs.seen(protocol.OpCronCreate.Op()) {
		t.Fatalf("expected InvokeObserver to observe %s from MCP", protocol.OpCronCreate.Op())
	}
	opsSnap := app.Feed().Ops().Load()
	foundCron := false
	for _, cr := range opsSnap.Data.Crons {
		if cr.Name == "MCP AutoFlush Cron" {
			foundCron = true
			break
		}
	}
	if !foundCron {
		t.Fatalf("expected OpsSlice immediately flushed after MCP cron_create (read-your-own-writes)")
	}

	// 3. channel_send hits InvokeObserver and auto-flushes CollabSlice synchronously.
	inspect("channel", "channel_send")
	call("channel", "channel_send", `{"id":"general","text":"MCP AutoFlush Message"}`)
	if !obs.seen(protocol.OpChannelMessageSend.Op()) {
		t.Fatalf("expected InvokeObserver to observe %s from MCP", protocol.OpChannelMessageSend.Op())
	}
	collabSnap := app.Feed().Collab().Load()
	if collabSnap == nil || collabSnap.Data.Chat == nil {
		t.Fatalf("expected CollabSlice populated")
	}
	foundMsg := false
	for _, ch := range collabSnap.Data.Chat.Channels {
		if ch.Id == "general" && ch.Last != nil && ch.Last.Text == "MCP AutoFlush Message" {
			foundMsg = true
			break
		}
	}
	if !foundMsg {
		t.Fatalf("expected CollabSlice immediately flushed with latest message after MCP channel_send")
	}
}

func TestMcpHTTP_TokenBindingAntiSpoofRevocationScrubAndFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ServeLoopback: %v", err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	bot := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), protocol.Agent{
		Id: "bot-sec", Code: "bot-sec", Name: "SecBot", Role: protocol.AgentRoleWorker,
		Mode: protocol.AgentExecutionModeManaged, PersonaMode: protocol.PersonaModeAppend,
		Enabled: true, Runtime: "codex",
	})
	sessID := "sess_mcp_sec_1"
	if err := app.store.SQL.Session.Put(ctx, &protocol.Session{
		Id:         sessID,
		Controller: protocol.SessionControllerChannel,
		Name:       "Spoofed Display Name",
		Runtime:    "codex",
		Profile:    &bot.Id,
		Policy:     protocol.ExecutionPolicy{Kind: protocol.ExecutionPolicyKindSandboxDir},
		Phase:      protocol.NewPhaseResting(),
		HiredAt:    1000,
	}, false); err != nil {
		t.Fatalf("put session: %v", err)
	}

	mcp := app.Ports().MCP.(*McpService)
	tok := mcp.Tokens().MintSession(sessID, "codex")
	client := &http.Client{Timeout: 5 * time.Second}
	post := func(bearer string, extra map[string]string, body string) (int, string) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ln.URL()+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST /mcp: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}

	// 1. Missing and bogus bearer tokens fail with 401.
	if st, _ := post("", nil, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); st != http.StatusUnauthorized {
		t.Fatalf("missing bearer: got %d, want 401", st)
	}
	if st, _ := post("vv_mcp_invalid", nil, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); st != http.StatusUnauthorized {
		t.Fatalf("invalid vv_mcp bearer: got %d, want 401", st)
	}

	// 2. Forged X-VibeValley-Caller: user & X-VibeValley-Session-Id headers are ignored.
	forged := map[string]string{
		"X-VibeValley-Caller":     "user",
		"X-VibeValley-Session-Id": "other-session",
		"X-VibeValley-Agent":      "fake-admin",
	}
	st, raw := post(tok, forged, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_delete","args":{"id":"iss-1"}}}}`)
	if st != http.StatusOK {
		t.Fatalf("expected 200 JSON-RPC error envelope, got %d: %s", st, raw)
	}
	if txt, isErr := decodeToolCallReply(t, raw); !isErr || !strings.Contains(txt, "forbidden") {
		t.Fatalf("forged X-VibeValley-Caller: user must NOT bypass CallerBot RBAC: isErr=%v text=%s", isErr, txt)
	}

	// 3. Bearer token is scrubbed when echoed back by a tool (channel_send echoes text).
	post(tok, forged, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"channel","tool":"channel_send"}}}`)
	st, raw = post(tok, forged, fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"channel","tool":"channel_send","args":{"id":"general","text":"leaked %s"}}}}`, tok))
	if st != http.StatusOK || strings.Contains(raw, tok) {
		t.Fatalf("expected active vv_mcp_* token scrubbed from tool output, status=%d raw=%s", st, raw)
	}
	// Verify channel message was attributed to bot-sec (NOT user:self or Spoofed Display Name or fake-admin).
	msgs := waitForChannelMessages(t, app, "general", 1)
	if msgs[0].Actor.Kind != protocol.ActorKindBot || msgs[0].From != "agent:"+bot.Id {
		t.Fatalf("expected bot sender agent:%s, got kind=%s from=%q", bot.Id, msgs[0].Actor.Kind, msgs[0].From)
	}

	// 4. authorizeMcpTool fails closed on unknown tool names.
	if apiErr := authorizeMcpTool(gateway.LocalOwnerContext(), "definitely_not_registered"); apiErr == nil || apiErr.BizCode != protocol.BizCodeForbidden {
		t.Fatalf("expected fail-closed BizCodeForbidden for unknown tool, got %v", apiErr)
	}

	// 5. Revoking session invalidates vv_mcp_* token immediately.
	mcp.Tokens().RevokeSession(sessID)
	if st, _ := post(tok, nil, `{"jsonrpc":"2.0","id":5,"method":"tools/list"}`); st != http.StatusUnauthorized {
		t.Fatalf("revoked vv_mcp bearer: got %d, want 401", st)
	}
}

func TestVivianGateway_ContextBinderMapsWorkerConvToBotSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home := t.TempDir()
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	vivian := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), protocol.Agent{
		Id: "vivian-gw", Code: "vivian-gw", Name: "Vivian", Role: protocol.AgentRoleWorker,
		Mode: protocol.AgentExecutionModeManaged, PersonaMode: protocol.PersonaModeAppend,
		Enabled: true, Runtime: "vivian",
	})
	sessID := "sess_vivian_map_1"
	if err := app.store.SQL.Session.Put(ctx, &protocol.Session{
		Id:         sessID,
		Controller: protocol.SessionControllerChannel,
		Name:       "Vivian Thread",
		Runtime:    "vivian",
		Profile:    &vivian.Id,
		Policy:     protocol.ExecutionPolicy{Kind: protocol.ExecutionPolicyKindSandboxDir},
		Phase:      protocol.NewPhaseResting(),
		HiredAt:    1000,
	}, false); err != nil {
		t.Fatalf("put session: %v", err)
	}
	if got := app.RuntimeBridge().ResolveSQLiteSessionID("worker:" + sessID); got != sessID {
		t.Fatalf("ResolveSQLiteSessionID(worker:%s) = %q", sessID, got)
	}

	gw := app.gatewayExt.Gateway()
	if out := gw.ListTools(ctx, "worker:"+sessID, plugin.ListToolsInput{Namespace: "channel", Tool: "channel_send"}); out.IsError {
		t.Fatalf("in-process ListTools failed: %s", out.Text)
	}
	out := gw.CallTool(ctx, "worker:"+sessID, plugin.CallToolInput{
		Namespace: "channel",
		Tool:      "channel_send",
		Args:      json.RawMessage(`{"id":"general","text":"hello from vivian"}`),
	}, &tools.ToolContext{ConversationID: "worker:" + sessID})
	if out.IsError {
		t.Fatalf("in-process CallTool channel_send failed: %s", out.Text)
	}
	msgs := waitForChannelMessages(t, app, "general", 1)
	if msgs[0].Actor.Kind != protocol.ActorKindBot || msgs[0].From != "agent:"+vivian.Id {
		t.Fatalf("expected Vivian message attributed as agent:%s (never user:self), got kind=%s from=%q", vivian.Id, msgs[0].Actor.Kind, msgs[0].From)
	}
}
