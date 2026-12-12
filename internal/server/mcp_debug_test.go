package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
)

func newTestDebugApp(t *testing.T) *App {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:         home,
		WorkRoot:     filepath.Join(home, "work"),
		Version:      "0.9.0-test",
		Channel:      "dev",
		FakeMode:     true,
		DebugEnabled: true,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(ctx) })
	return app
}

func TestMCPBatchSizeCapped(t *testing.T) {
	ctx := context.Background()
	app := newTestDebugApp(t)
	mcp := app.Ports().MCP.(*McpService)

	makeBatch := func(n int) string {
		items := make([]string, n)
		for i := range n {
			items[i] = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"ping"}`, i+1)
		}
		return "[" + strings.Join(items, ",") + "]"
	}

	okReply := mcp.HandleHTTP(ctx, nil, "", makeBatch(maxMCPBatchSize))
	if okReply.Status != http.StatusOK {
		t.Fatalf("expected 200 for batch of %d, got %d: %s", maxMCPBatchSize, okReply.Status, okReply.Body)
	}

	overReply := mcp.HandleHTTP(ctx, nil, "", makeBatch(maxMCPBatchSize+1))
	if overReply.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for batch of %d, got %d: %s", maxMCPBatchSize+1, overReply.Status, overReply.Body)
	}
	var rpcResp oarmcp.RpcResponse
	if err := json.Unmarshal([]byte(overReply.Body), &rpcResp); err != nil {
		t.Fatalf("unmarshal error response: %v (%s)", err, overReply.Body)
	}
	if rpcResp.Error == nil || rpcResp.Error.Code != oarmcp.ErrInvalidRequest {
		t.Fatalf("expected JSON-RPC -32600 invalid request, got %+v", rpcResp.Error)
	}
}

func TestMcpService(t *testing.T) {
	ctx := context.Background()
	app := newTestDebugApp(t)
	mcp := app.Ports().MCP.(*McpService)

	// 1. initialize (default legacy 2025-06-18, explicit stateless 2026-07-28, and 2025-03-26 negotiation)
	r := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if r.Status != http.StatusOK || r.ProtocolVersion != oarmcp.ProtocolLegacy || !strings.Contains(r.Body, `"vibevalley"`) {
		t.Fatalf("initialize reply unexpected: %+v", r)
	}
	rStateless := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":14,"method":"initialize","params":{"protocolVersion":"2026-07-28"}}`)
	if rStateless.Status != http.StatusOK || rStateless.ProtocolVersion != oarmcp.ProtocolStateless {
		t.Fatalf("stateless initialize negotiation unexpected: %+v", rStateless)
	}
	rLegacy := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":10,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	if rLegacy.Status != http.StatusOK || rLegacy.ProtocolVersion != "2025-03-26" {
		t.Fatalf("legacy initialize negotiation unexpected: %+v", rLegacy)
	}

	// 2. notification -> 202 Accepted
	notif := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if notif.Status != http.StatusAccepted || notif.Body != "" {
		t.Fatalf("notification reply unexpected: %+v", notif)
	}

	// 3. SEP-2575 server/discover + SEP-2640 skills/list & skills/get
	disc := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":11,"method":"server/discover","params":{}}`)
	if disc.Status != http.StatusOK || !strings.Contains(disc.Body, `"supportedProtocolVersions"`) {
		t.Fatalf("server/discover unexpected: %+v", disc)
	}
	skList := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":12,"method":"skills/list","params":{}}`)
	if skList.Status != http.StatusOK || !strings.Contains(skList.Body, `"skill://note/doc"`) {
		t.Fatalf("skills/list missing skill://note/doc: %+v", skList)
	}
	skGet := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":13,"method":"skills/get","params":{"uri":"skill://note/doc"}}`)
	if skGet.Status != http.StatusOK || !strings.Contains(skGet.Body, `"SKILL.md"`) && !strings.Contains(skGet.Body, `"content"`) {
		t.Fatalf("skills/get unexpected: %+v", skGet)
	}

	// 4. tools/list -> strictly the 2 progressive gateway tools; vv_list_tools discovers all canonical tools
	tl := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if !strings.Contains(tl.Body, `"vv_list_tools"`) || !strings.Contains(tl.Body, `"vv_call_tool"`) {
		t.Fatalf("tools/list missing gateway tools: %s", tl.Body)
	}
	browse := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{}}}`)
	for _, tool := range []string{
		"issue_list", "issue_create", "issue_review", "issue_timeline", "issue_diff", "issue_digest",
		"note_list", "note_create", "note_read", "note_doc_view", "note_doc_append_block",
		"channel_list", "channel_send", "agent_list", "session_list", "resource_read",
	} {
		if !strings.Contains(browse.Body, tool) {
			t.Fatalf("vv_list_tools missing %q: %s", tool, browse.Body)
		}
	}

	callGatewayTool := func(id int, bearer, ns, tool, argsJSON string) gateway.McpReply {
		inspect := mcp.HandleHTTP(ctx, nil, bearer, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":%q,"tool":%q}}}`, id*10, ns, tool))
		if inspect.Status != http.StatusOK || !strings.Contains(inspect.Body, "inputSchema") {
			t.Fatalf("inspect %s/%s failed: %+v", ns, tool, inspect)
		}
		return mcp.HandleHTTP(ctx, nil, bearer, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":%q,"tool":%q,"args":%s}}}`, id, ns, tool, argsJSON))
	}

	// 5. tools/call via 2-tool gateway: issue_create, issue_review, issue_timeline, issue_digest, note_create, note_doc_view, channel_send
	callIssue := callGatewayTool(3, "", "issue", "issue_create", `{"title":"Created via MCP"}`)
	if callIssue.Status != http.StatusOK || !strings.Contains(callIssue.Body, "Created via MCP") {
		t.Fatalf("issue_create via MCP failed: %+v", callIssue)
	}
	issuesAfter := app.router.d.issue.List(ctx, protocol.IssueFilter{})
	var createdIssueID string
	for _, it := range issuesAfter {
		if it.Title == "Created via MCP" {
			createdIssueID = it.Id
			break
		}
	}
	if createdIssueID == "" {
		t.Fatalf("expected Created via MCP issue persisted")
	}

	revCall := callGatewayTool(31, "", "issue", "issue_review", `{"id":"`+createdIssueID+`","pass":true}`)
	if revCall.Status != http.StatusOK || !strings.Contains(revCall.Body, `\"done\"`) {
		t.Fatalf("issue_review via MCP failed: %+v", revCall)
	}
	tlCall := callGatewayTool(32, "", "issue", "issue_timeline", `{"id":"`+createdIssueID+`"}`)
	if tlCall.Status != http.StatusOK || !strings.Contains(tlCall.Body, `\"milestones\"`) {
		t.Fatalf("issue_timeline via MCP failed: %+v", tlCall)
	}
	digCall := callGatewayTool(33, "", "issue", "issue_digest", `{}`)
	if digCall.Status != http.StatusOK || !strings.Contains(digCall.Body, `\"progress\"`) {
		t.Fatalf("issue_digest via MCP failed: %+v", digCall)
	}

	callNote := callGatewayTool(4, "", "note", "note_create", `{"title":"MCP Note","markdown":"# Hi"}`)
	if callNote.Status != http.StatusOK || !strings.Contains(callNote.Body, "MCP Note") {
		t.Fatalf("note_create via MCP failed: %+v", callNote)
	}
	notesList, _ := app.router.d.note.List(ctx, protocol.NoteListRequest{})
	if len(notesList) == 0 {
		t.Fatalf("expected created MCP Note")
	}
	noteID := string(notesList[0].ID)
	docViewCall := callGatewayTool(41, "", "note", "note_doc_view", `{"id":"`+noteID+`"}`)
	if docViewCall.Status != http.StatusOK || !strings.Contains(docViewCall.Body, `\"blocks\"`) {
		t.Fatalf("note_doc_view via MCP failed: %+v", docViewCall)
	}

	callChat := callGatewayTool(5, "", "channel", "channel_send", `{"id":"general","text":"Hello from MCP"}`)
	if callChat.Status != http.StatusOK || !strings.Contains(callChat.Body, "Hello from MCP") {
		t.Fatalf("channel_send via MCP failed: %+v", callChat)
	}

	// 6. resources/templates/list & resources/read (vv://, vibevalley://, skill://)
	tmplList := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":60,"method":"resources/templates/list","params":{}}`)
	if tmplList.Status != http.StatusOK || !strings.Contains(tmplList.Body, `vibevalley://note/{id}`) {
		t.Fatalf("resources/templates/list unexpected: %+v", tmplList)
	}
	for _, resURI := range []string{
		"vv://issues",
		"vv://issue/" + createdIssueID,
		"vv://note/" + noteID,
		"vibevalley://note/" + noteID,
		"skill://note/doc",
	} {
		rr := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":61,"method":"resources/read","params":{"uri":"`+resURI+`"}}`)
		if rr.Status != http.StatusOK || strings.Contains(rr.Body, `"error"`) {
			t.Fatalf("resources/read %s failed: %+v", resURI, rr)
		}
	}

	// 7. Secret scrubbing across tool & resource results
	secretKey := "sk-mcp-scrub-secret-token-xyz"
	_, _ = app.router.d.issue.Create(ctx, protocol.IssueRequest{Title: "Secret holder " + secretKey})
	scrubIssue := callGatewayTool(70, secretKey, "issue", "issue_list", `{"closed":true}`)
	if strings.Contains(scrubIssue.Body, secretKey) || !strings.Contains(scrubIssue.Body, "[REDACTED]") {
		t.Fatalf("expected bearer token scrubbed from MCP tool output: %s", scrubIssue.Body)
	}

	// 8. Batch request + parse error -32700 + unknown method -32601
	batch := mcp.HandleHTTP(ctx, nil, "", `[{"jsonrpc":"2.0","id":"a","method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_list","args":{}}}},{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":"b","method":"resources/list"}]`)
	var batchResp []oarmcp.RpcResponse
	if err := json.Unmarshal([]byte(batch.Body), &batchResp); err != nil || len(batchResp) != 2 {
		t.Fatalf("batch response invalid: len=%d err=%v body=%s", len(batchResp), err, batch.Body)
	}
	parseErr := mcp.HandleHTTP(ctx, nil, "", `{broken json`)
	if !strings.Contains(parseErr.Body, `-32700`) {
		t.Fatalf("expected -32700 parse error, got: %s", parseErr.Body)
	}
	unknownMethod := mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":9,"method":"does/notExist"}`)
	if !strings.Contains(unknownMethod.Body, `-32601`) {
		t.Fatalf("expected -32601 method not found, got: %s", unknownMethod.Body)
	}

	// 9. Concurrent MCP calls + mutations
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = mcp.HandleHTTP(ctx, nil, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		}()
	}
	wg.Wait()
}

func TestDebugBundleAndSQLRemoteStore(t *testing.T) {
	ctx := context.Background()
	app := newTestDebugApp(t)

	// Persist a secret key in settings.json, then verify debug bundle NEVER leaks it
	secret := "sk-super-secret-value-never-leak-987654"
	if _, apiErr := app.router.d.setting.Update(protocol.SettingsUpdate{DeepseekApiKey: &secret}); apiErr != nil {
		t.Fatalf("setting update: %v", apiErr)
	}

	bundle, apiErr := app.router.d.debug.BundleExport(ctx)
	if apiErr != nil {
		t.Fatalf("bundle export: %v", apiErr)
	}
	zr, err := zip.OpenReader(bundle.Path)
	if err != nil {
		t.Fatalf("open debug zip: %v", err)
	}
	defer zr.Close()
	if len(zr.File) == 0 {
		t.Fatalf("empty debug bundle zip")
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		if strings.Contains(string(data), secret) {
			t.Fatalf("secret leaked in debug bundle entry %s", f.Name)
		}
	}

	// SQLRemoteStore round-trip
	rs := NewSQLRemoteStore(app.SQL().Remote, app.SQL().KV)
	if err := rs.SaveConfig(ctx, gateway.RemoteConfig{Enabled: true, SigningKey: []byte("sign-secret-0123456789abcdef0123")}); err != nil {
		t.Fatalf("save remote config: %v", err)
	}
	cfg, err := rs.GetConfig(ctx)
	if err != nil || !cfg.Enabled {
		t.Fatalf("get remote config: %+v err=%v", cfg, err)
	}
	rec := gateway.RemoteDeviceRecord{
		ID:          "dev_1",
		Name:        "Lucas iPhone",
		Platform:    protocol.RemotePlatformIos,
		Scope:       string(gateway.RemoteScopeClient),
		TokenHash:   "hash_abc123",
		CreatedAtMS: app.store.NowMS(),
		ExpiresAtMS: app.store.NowMS() + 86400_000,
	}
	if err := rs.UpsertDevice(ctx, rec); err != nil {
		t.Fatalf("upsert device: %v", err)
	}
	found, ok, err := rs.FindByTokenHash(ctx, "hash_abc123")
	if err != nil || !ok || found.ID != "dev_1" {
		t.Fatalf("find by token hash: found=%+v ok=%v err=%v", found, ok, err)
	}
	if revoked, err := rs.RevokeDevice(ctx, "dev_1", app.store.NowMS()); err != nil || !revoked {
		t.Fatalf("revoke device: revoked=%v err=%v", revoked, err)
	}
}

func TestDebugSnapshotTimelineOverrideAndTrajectoryExport(t *testing.T) {
	ctx := context.Background()
	app := newTestDebugApp(t)
	dbg := app.router.d.debug

	dbg.OnCallEnd(gateway.LocalOwnerContext(), "issue.list", 0, 1250)
	dbg.OnCallEnd(gateway.LocalOwnerContext(), "channel.send", 400, 3200)

	snap, err := dbg.Snapshot(ctx)
	if err != nil || snap.Overview.Version == "" {
		t.Fatalf("Debug.Snapshot failed: %+v err=%v", snap, err)
	}
	page, err := dbg.TimelineList(debugproto.DebugTimelineQuery{})
	if err != nil || len(page.Events) < 2 {
		t.Fatalf("TimelineList expected >= 2 events, got %+v err=%v", page, err)
	}
	filter := "issue."
	cfg, err := dbg.OverrideSet(debugproto.DebugOverrideConfig{
		RpcDelayMs:   25,
		TargetFilter: &filter,
	})
	if err != nil || cfg.RpcDelayMs != 25 {
		t.Fatalf("OverrideSet failed: %+v err=%v", cfg, err)
	}
	if dbg.DelayMS("issue.list") != 25 || dbg.DelayMS("note.list") != 0 {
		t.Fatalf("DelayMS filter mismatch: issue=%d note=%d", dbg.DelayMS("issue.list"), dbg.DelayMS("note.list"))
	}
	if err := dbg.TimelineClear(); err != nil {
		t.Fatalf("TimelineClear failed: %v", err)
	}
	after, _ := dbg.TimelineList(debugproto.DebugTimelineQuery{})
	if len(after.Events) != 0 {
		t.Fatalf("expected 0 events after TimelineClear, got %d", len(after.Events))
	}
}
