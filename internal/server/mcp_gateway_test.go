package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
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

	mgr := vivianplugin.NewManager(nil, []string{pluginRoot}, vivianplugin.HostConfig{})
	defer mgr.Close()
	if rep := mgr.Reload(ctx); len(rep.Errors) != 0 || len(rep.Loaded) != 1 {
		t.Fatalf("plugin reload failed: %+v", rep)
	}
	mcp.SetPluginManager(mgr)

	gwHeaders := map[string]string{
		HeaderMCPMode:      "gateway",
		HeaderMCPSessionID: "claude-code-sess-1",
	}

	// 1. Gateway mode tools/list returns STRICTLY 2 stable tools.
	listReply := mcp.HandleHTTP(ctx, gwHeaders, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if listReply.Status != http.StatusOK {
		t.Fatalf("tools/list failed: %+v", listReply)
	}
	var listEnv mcpToolsListEnvelope
	if err := json.Unmarshal([]byte(listReply.Body), &listEnv); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listEnv.Result.Tools) != 2 ||
		listEnv.Result.Tools[0].Name != vivianplugin.GatewayToolListName ||
		listEnv.Result.Tools[1].Name != vivianplugin.GatewayToolCallName {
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
		HeaderMCPMode:      "gateway",
		HeaderMCPSessionID: "codex-sess-2",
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
	ctx := context.Background()
	app := newTestDebugApp(t)
	mcp := app.Ports().MCP.(*McpService)

	sessionHeaders := map[string]string{
		HeaderMCPCaller:    "session",
		HeaderMCPSessionID: "worker-sess-9",
	}

	// 1. Default tools/list hides user/orchestrator-only tools from CallerSession.
	tl := mcp.HandleHTTP(ctx, sessionHeaders, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if strings.Contains(tl.Body, `"issue_delete"`) || strings.Contains(tl.Body, `"issue_review"`) {
		t.Fatalf("CallerSession tools/list leaked privileged tools: %s", tl.Body)
	}
	if !strings.Contains(tl.Body, `"channel_send"`) || !strings.Contains(tl.Body, `"issue_comments_list"`) {
		t.Fatalf("CallerSession tools/list missing allowed tools: %s", tl.Body)
	}

	// 2. vv_list_tools also filters out disallowed tools for CallerSession.
	gwBrowse := mcp.HandleHTTP(ctx, sessionHeaders, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{}}}`)
	gwBrowseText, isErr := decodeToolCallReply(t, gwBrowse.Body)
	if isErr || strings.Contains(gwBrowseText, "issue_delete") || strings.Contains(gwBrowseText, "issue_review") {
		t.Fatalf("vv_list_tools leaked privileged tools to CallerSession: isErr=%v text=%s", isErr, gwBrowseText)
	}

	// 3. Direct tools/call on issue_delete is denied.
	directDeny := mcp.HandleHTTP(ctx, sessionHeaders, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"issue_delete","arguments":{"id":"ISS-1"}}}`)
	directText, isErr := decodeToolCallReply(t, directDeny.Body)
	if !isErr || !strings.Contains(directText, "forbidden") {
		t.Fatalf("expected direct issue_delete forbidden for CallerSession, got isErr=%v text=%s", isErr, directText)
	}

	// 4. Wrapped vv_call_tool targeting issue/issue_delete is ALSO denied on unwrapped real identity.
	wrappedDeny := mcp.HandleHTTP(ctx, sessionHeaders, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_delete","args":{"id":"ISS-1"}}}}`)
	wrappedText, isErr := decodeToolCallReply(t, wrappedDeny.Body)
	if !isErr || !strings.Contains(wrappedText, "forbidden") {
		t.Fatalf("expected wrapped vv_call_tool issue_delete forbidden for CallerSession, got isErr=%v text=%s", isErr, wrappedText)
	}

	// 5. Allowed CallerSession tool (channel/channel_send) succeeds after 2-step inspection.
	_, isErr = decodeToolCallReply(t, mcp.HandleHTTP(ctx, sessionHeaders, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"channel","tool":"channel_send"}}}`).Body)
	if isErr {
		t.Fatalf("expected channel_send schema inspection to succeed for CallerSession")
	}
	sendReply := mcp.HandleHTTP(ctx, sessionHeaders, "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"channel","tool":"channel_send","args":{"id":"general","text":"hello from session via gateway"}}}}`)
	sendText, isErr := decodeToolCallReply(t, sendReply.Body)
	if isErr || !strings.Contains(sendText, "hello from session via gateway") {
		t.Fatalf("expected channel_send to succeed for CallerSession, got isErr=%v text=%s", isErr, sendText)
	}
}
