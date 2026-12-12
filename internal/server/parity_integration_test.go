package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/store"
)

func httpPostEnvelope(t *testing.T, ctx context.Context, client *http.Client, url, bearer, body string) (*http.Response, protocol.Envelope) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest(%s): %v", url, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Do(%s): %v", url, err)
	}
	defer resp.Body.Close()
	var env protocol.Envelope
	_ = json.NewDecoder(resp.Body).Decode(&env)
	return resp, env
}

func makeIntegrationPNG(t *testing.T) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 16, 16))
	im.Set(0, 0, color.RGBA{R: 77, G: 122, B: 42, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestIntegrationRestartPersistsIssuesChannelsAndNotes(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	cfg1 := ConfigForTest(dir)
	cfg1.FakeMode = true
	app1, err := CreateApp(ctx, cfg1)
	if err != nil {
		t.Fatalf("CreateApp 1: %v", err)
	}
	iss, apiErr := gateway.InvokeTyped[protocol.IssueRequest, protocol.AppliedIssue](
		ctx, app1.InProc(), "issue.create", protocol.IssueRequest{Title: "Survives restart"},
	)
	if apiErr != nil {
		t.Fatalf("issue.create: %v", apiErr)
	}
	if _, apiErr := gateway.InvokeTyped[protocol.SayRequest, protocol.ChatMessage](
		ctx, app1.InProc(), "channel.message.send", protocol.SayRequest{Id: "general", Text: "Persisted chat"},
	); apiErr != nil {
		t.Fatalf("channel.message.send: %v", apiErr)
	}
	md := "# Persisted Note\n\nBody text."
	nt, apiErr := gateway.InvokeTyped[protocol.NoteRequest, protocol.Note](
		ctx, app1.InProc(), "note.create", protocol.NoteRequest{Title: "Persisted Note", NoteType: protocol.NoteTypeDoc, Markdown: &md},
	)
	if apiErr != nil {
		t.Fatalf("note.create: %v", apiErr)
	}
	if err := app1.Close(ctx); err != nil {
		t.Fatalf("app1.Close: %v", err)
	}

	// Reopen on the same SQLite directory.
	cfg2 := ConfigForTest(dir)
	cfg2.FakeMode = true
	app2, err := CreateApp(ctx, cfg2)
	if err != nil {
		t.Fatalf("CreateApp 2: %v", err)
	}
	defer func() { _ = app2.Close(ctx) }()

	gotIss, apiErr := gateway.InvokeTyped[struct {
		Id string `json:"id"`
	}, protocol.Issue](ctx, app2.InProc(), "issue.get", struct {
		Id string `json:"id"`
	}{Id: iss.Id})
	if apiErr != nil || gotIss.Title != "Survives restart" {
		t.Fatalf("reloaded issue mismatch: %+v err=%v", gotIss, apiErr)
	}
	msgs, apiErr := gateway.InvokeTyped[protocol.ChannelMessageListInput, []protocol.ChatMessage](
		ctx, app2.InProc(), "channel.message.list", protocol.ChannelMessageListInput{Id: "general"},
	)
	if apiErr != nil || len(msgs) == 0 || msgs[len(msgs)-1].Text != "Persisted chat" {
		t.Fatalf("reloaded channel messages mismatch: %+v err=%v", msgs, apiErr)
	}
	gotNote, apiErr := gateway.InvokeTyped[struct {
		Id protocol.NoteId `json:"id"`
	}, protocol.Note](
		ctx, app2.InProc(), "note.get", struct {
			Id protocol.NoteId `json:"id"`
		}{Id: nt.ID},
	)
	if apiErr != nil || gotNote.Title != "Persisted Note" {
		t.Fatalf("reloaded note mismatch: %+v err=%v", gotNote, apiErr)
	}
	if err := store.VerifySchema(ctx, app2.SQL().Database.Pool(), filepath.Join(dir, "server.db")); err != nil {
		t.Fatalf("VerifySchema after restart failed: %v", err)
	}
}

func TestIntegrationSSESliceOnceSnapshotAllSixSlices(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	client := &http.Client{Timeout: 5 * time.Second}
	for _, slice := range []string{"board", "sessions", "collab", "inbox", "ops", "farm"} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/slice/"+slice+"?once=1", nil)
		req.Header.Set("Authorization", "Bearer "+ln.LocalToken())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET slice %s failed: %v", slice, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !json.Valid(raw) {
			t.Fatalf("slice %s?once=1 invalid: status=%d body=%s", slice, resp.StatusCode, string(raw))
		}
	}
}

func TestIntegrationSSELastEventIDReplayAndLiveDelta(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	sseCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ln.URL()+"/api/v1/slice/board", nil)
	req.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer resp.Body.Close()

	// Trigger a live issue mutation so a second SSE frame is pushed.
	go func() {
		time.Sleep(40 * time.Millisecond)
		_, _ = gateway.InvokeTyped[protocol.IssueRequest, protocol.AppliedIssue](
			context.Background(), app.InProc(), "issue.create", protocol.IssueRequest{Title: "Live SSE Issue"},
		)
	}()

	scanner := bufio.NewScanner(resp.Body)
	var lastID string
	var sawLive bool
	for scanner.Scan() {
		line := scanner.Text()
		if after, ok := strings.CutPrefix(line, "id:"); ok {
			lastID = strings.TrimSpace(after)
		}
		if strings.HasPrefix(line, "data:") && strings.Contains(line, "Live SSE Issue") {
			sawLive = true
			break
		}
	}
	if !sawLive {
		t.Fatalf("did not receive live SSE board delta")
	}

	// Reconnect with Last-Event-ID and verify stream remains healthy.
	sseCtx2, cancel2 := context.WithTimeout(ctx, 3*time.Second)
	defer cancel2()
	req2, _ := http.NewRequestWithContext(sseCtx2, http.MethodGet, ln.URL()+"/api/v1/slice/board", nil)
	req2.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	if lastID != "" {
		req2.Header.Set("Last-Event-ID", lastID)
	}
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("SSE reconnect failed: err=%v resp=%v", err, resp2)
	}
	_ = resp2.Body.Close()
}

func TestIntegrationHTTPAuthRejectsAnonymousAndWrongBearer(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()
	client := &http.Client{Timeout: 5 * time.Second}

	r1, _ := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/issue/create", "", `{"title":"no auth"}`)
	if r1.StatusCode != http.StatusForbidden && r1.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401/403 for anonymous POST, got %d", r1.StatusCode)
	}
	r2, _ := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/issue/create", "vv_dev_invalid_token", `{"title":"bad auth"}`)
	if r2.StatusCode != http.StatusForbidden && r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401/403 for wrong bearer, got %d", r2.StatusCode)
	}
	r3, env3 := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/issue/create", ln.LocalToken(), `{"title":"ok auth"}`)
	if r3.StatusCode != http.StatusOK || env3.BizCode != 0 {
		t.Fatalf("expected 200 for valid bearer, got status=%d env=%+v", r3.StatusCode, env3)
	}
}

func TestIntegrationRemotePairingRejectsInvalidAndReusedCode(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()
	client := &http.Client{Timeout: 5 * time.Second}

	_, env := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/remote/enable", ln.LocalToken(), `{"bindAddr":"127.0.0.1","port":0}`)
	var rStatus protocol.RemoteStatus
	_ = json.Unmarshal(env.Data, &rStatus)
	defer func() {
		_, _ = httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/remote/disable", ln.LocalToken(), `{}`)
	}()

	// Invalid code fails.
	badBody, _ := json.Marshal(protocol.RemotePairExchangeRequest{Code: "ZZZZZZ", DeviceName: "Bad", Platform: protocol.RemotePlatformCli})
	_, badEnv := httpPostEnvelope(t, ctx, client, *rStatus.Url+"/api/v1/remote/pair/exchange", "", string(badBody))
	if badEnv.BizCode == 0 {
		t.Fatalf("invalid pair code should fail")
	}

	// Mint one-time code, use once, verify second use rejected.
	_, codeEnv := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/remote/pair/create", ln.LocalToken(), `{}`)
	var code protocol.RemotePairCode
	_ = json.Unmarshal(codeEnv.Data, &code)

	okBody, _ := json.Marshal(protocol.RemotePairExchangeRequest{Code: code.Code, DeviceName: "CLI", Platform: protocol.RemotePlatformCli})
	_, exch1 := httpPostEnvelope(t, ctx, client, *rStatus.Url+"/api/v1/remote/pair/exchange", "", string(okBody))
	if exch1.BizCode != 0 {
		t.Fatalf("first pair exchange failed: %+v", exch1)
	}
	_, exch2 := httpPostEnvelope(t, ctx, client, *rStatus.Url+"/api/v1/remote/pair/exchange", "", string(okBody))
	if exch2.BizCode == 0 {
		t.Fatalf("reused one-time pair code must be rejected")
	}
}

func TestIntegrationRemoteDeviceRevokeBlocksSubsequentCalls(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()
	client := &http.Client{Timeout: 5 * time.Second}

	_, env := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/remote/enable", ln.LocalToken(), `{"bindAddr":"127.0.0.1","port":0}`)
	var rStatus protocol.RemoteStatus
	_ = json.Unmarshal(env.Data, &rStatus)
	defer func() {
		_, _ = httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/remote/disable", ln.LocalToken(), `{}`)
	}()

	_, codeEnv := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/remote/pair/create", ln.LocalToken(), `{}`)
	var code protocol.RemotePairCode
	_ = json.Unmarshal(codeEnv.Data, &code)

	exchBody, _ := json.Marshal(protocol.RemotePairExchangeRequest{Code: code.Code, DeviceName: "Phone", Platform: protocol.RemotePlatformIos})
	_, exchEnv := httpPostEnvelope(t, ctx, client, *rStatus.Url+"/api/v1/remote/pair/exchange", "", string(exchBody))
	var exchRes protocol.RemotePairExchangeResult
	_ = json.Unmarshal(exchEnv.Data, &exchRes)

	// Revoke paired device.
	revBody, _ := json.Marshal(struct {
		Id string `json:"id"`
	}{Id: exchRes.Device.Id})
	_, revEnv := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/remote/device/revoke", ln.LocalToken(), string(revBody))
	if revEnv.BizCode != 0 {
		t.Fatalf("revoke failed: %+v", revEnv)
	}

	// Revoked token must now be rejected.
	rAfter, _ := httpPostEnvelope(t, ctx, client, *rStatus.Url+"/api/v1/remote/whoami", exchRes.Token, `{}`)
	if rAfter.StatusCode == http.StatusOK {
		t.Fatalf("revoked device token should be rejected, got 200")
	}
}

func TestIntegrationAttachmentRangeInvalidAndNotFound(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()
	client := &http.Client{Timeout: 5 * time.Second}

	uploadBody, _ := json.Marshal(protocol.AttachmentUpload{
		Name: "tiny.txt",
		Type: "text/plain",
		Data: base64.StdEncoding.EncodeToString([]byte("abcdefgh")),
	})
	_, env := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/attachment/create", ln.LocalToken(), string(uploadBody))
	var att protocol.Attachment
	_ = json.Unmarshal(env.Data, &att)

	// Invalid range past EOF -> 416.
	req416, _ := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/attachment/"+att.Id, nil)
	req416.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	req416.Header.Set("Range", "bytes=100-200")
	resp416, err := client.Do(req416)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp416.Body.Close()
	if resp416.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("expected 416 for out-of-bounds range, got %d", resp416.StatusCode)
	}

	// Missing attachment -> 404.
	req404, _ := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/attachment/att_missing_xyz", nil)
	req404.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	resp404, err := client.Do(req404)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for missing attachment, got %d", resp404.StatusCode)
	}
}

func TestIntegrationNoteCoverAndHTMLExportHTTPHandlers(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	md := "# Exported Doc\n\nRendered via HTTP."
	nt, apiErr := gateway.InvokeTyped[protocol.NoteRequest, protocol.Note](
		ctx, app.InProc(), "note.create", protocol.NoteRequest{Title: "HTTP Note", NoteType: protocol.NoteTypeDoc, Markdown: &md},
	)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	pngB64 := base64.StdEncoding.EncodeToString(makeIntegrationPNG(t))
	mime := "image/png"
	if _, apiErr := gateway.InvokeTyped[protocol.NoteCoverSetRequest, *protocol.NoteCover](
		ctx, app.InProc(), "note.cover.set", protocol.NoteCoverSetRequest{ID: nt.ID, Mime: &mime, Data: &pngB64},
	); apiErr != nil {
		t.Fatal(apiErr)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	covReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/note/"+string(nt.ID)+"/cover", nil)
	covReq.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	covResp, err := client.Do(covReq)
	if err != nil {
		t.Fatal(err)
	}
	covBytes, _ := io.ReadAll(covResp.Body)
	_ = covResp.Body.Close()
	if covResp.StatusCode != http.StatusOK || len(covBytes) == 0 {
		t.Fatalf("GET note cover failed: status=%d len=%d", covResp.StatusCode, len(covBytes))
	}

	htmlReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/note/"+string(nt.ID)+"/export.html", nil)
	htmlReq.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	htmlResp, err := client.Do(htmlReq)
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, _ := io.ReadAll(htmlResp.Body)
	_ = htmlResp.Body.Close()
	if htmlResp.StatusCode != http.StatusOK || !strings.Contains(string(htmlBytes), "Exported Doc") {
		t.Fatalf("GET note export html failed: status=%d body=%s", htmlResp.StatusCode, string(htmlBytes))
	}
}

func TestIntegrationMediaInputHTTPUploadAndDownload(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	inp, apiErr := gateway.InvokeTyped[protocol.MediaInputRequest, protocol.MediaInput](
		ctx, app.InProc(), "media.input.create", protocol.MediaInputRequest{
			Kind: protocol.MediaInputKindAudio,
			Name: "raw.wav",
			Mime: "audio/wav",
			Size: 12,
		},
	)
	if apiErr != nil {
		t.Fatal(apiErr)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	putReq, _ := http.NewRequestWithContext(ctx, http.MethodPut, ln.URL()+"/api/v1/media/input/"+inp.Id+"/content", strings.NewReader("RIFF1234WAVE"))
	putReq.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	putReq.Header.Set("Content-Type", "audio/wav")
	putResp, err := client.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT media input failed: %d", putResp.StatusCode)
	}

	getReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/media/input/"+inp.Id+"/content", nil)
	getReq.Header.Set("Authorization", "Bearer "+ln.LocalToken())
	getResp, err := client.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(getResp.Body)
	_ = getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK || string(got) != "RIFF1234WAVE" {
		t.Fatalf("GET media input mismatch: status=%d body=%q", getResp.StatusCode, string(got))
	}
}

func TestIntegrationMCPToolsCallCreateAndListEndToEnd(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()
	client := &http.Client{Timeout: 5 * time.Second}

	callMCP := func(payload string) (int, string) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ln.URL()+"/mcp", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+ln.LocalToken())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, string(raw)
	}

	st, body := callMCP(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if st != http.StatusOK || !strings.Contains(body, "vibevalley") {
		t.Fatalf("MCP initialize failed: %d %s", st, body)
	}
	st, body = callMCP(`{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"issue","tool":"issue_create"}}}`)
	if st != http.StatusOK || !strings.Contains(body, "inputSchema") {
		t.Fatalf("MCP inspect issue_create failed: %d %s", st, body)
	}
	st, body = callMCP(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_create","args":{"title":"From HTTP MCP"}}}}`)
	if st != http.StatusOK || !strings.Contains(body, "From HTTP MCP") {
		t.Fatalf("MCP issue_create failed: %d %s", st, body)
	}
	st, body = callMCP(`{"jsonrpc":"2.0","id":30,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"issue","tool":"issue_list"}}}`)
	if st != http.StatusOK || !strings.Contains(body, "inputSchema") {
		t.Fatalf("MCP inspect issue_list failed: %d %s", st, body)
	}
	st, body = callMCP(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_list","args":{}}}}`)
	if st != http.StatusOK || !strings.Contains(body, "From HTTP MCP") {
		t.Fatalf("MCP issue_list missing created issue: %d %s", st, body)
	}

	// Verify runtime.mcp.list reflects the actual bound loopback listener URL.
	env := app.InProc().Call(ctx, protocol.EndpointRuntimeMcpList.Op(), json.RawMessage("{}"))
	if env.BizCode != 0 {
		t.Fatalf("runtime.mcp.list failed: %+v", env)
	}
	var mcpList protocol.McpListResult
	if err := json.Unmarshal(env.Data, &mcpList); err != nil {
		t.Fatalf("decode runtime.mcp.list: %v", err)
	}
	wantURL := ln.URL() + "/mcp"
	if mcpList.HttpUrl == nil || *mcpList.HttpUrl != wantURL {
		t.Fatalf("expected runtime.mcp.list HttpUrl=%q, got %+v", wantURL, mcpList.HttpUrl)
	}
}

func TestIntegrationMCPBatchAndMalformedJSONErrors(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()
	client := &http.Client{Timeout: 5 * time.Second}

	postMCP := func(payload string) string {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ln.URL()+"/mcp", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+ln.LocalToken())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return string(raw)
	}

	if got := postMCP(`{not-json`); !strings.Contains(got, "-32700") {
		t.Fatalf("expected -32700 parse error, got %s", got)
	}
	if got := postMCP(`{"jsonrpc":"2.0","id":9,"method":"unknown/op"}`); !strings.Contains(got, "-32601") {
		t.Fatalf("expected -32601 unknown method, got %s", got)
	}
}

func TestIntegrationInProcStateFeedPublishesAllSixSlices(t *testing.T) {
	app, _ := bootTestApp(t, false)
	bridge := app.InProc()
	if bridge.Board() == nil || bridge.Sessions() == nil || bridge.Collab() == nil ||
		bridge.Inbox() == nil || bridge.Ops() == nil || bridge.Farm() == nil {
		t.Fatalf("all 6 StateFeed slices must be initialized at boot")
	}
}

func TestIntegrationOrchestrationIssueDoneAwardsFarmCoins(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	bridge := app.InProc()

	i1, _ := gateway.InvokeTyped[protocol.IssueRequest, protocol.AppliedIssue](
		ctx, bridge, "issue.create", protocol.IssueRequest{Title: "Coin task 1"},
	)
	i2, _ := gateway.InvokeTyped[protocol.IssueRequest, protocol.AppliedIssue](
		ctx, bridge, "issue.create", protocol.IssueRequest{Title: "Coin task 2"},
	)
	_, _ = gateway.InvokeTyped[protocol.IssueStatusUpdateInput, protocol.AppliedIssue](
		ctx, bridge, "issue.status.update", protocol.IssueStatusUpdateInput{Id: i1.Id, Status: protocol.IssueStatusDone},
	)
	_, _ = gateway.InvokeTyped[protocol.IssueStatusUpdateInput, protocol.AppliedIssue](
		ctx, bridge, "issue.status.update", protocol.IssueStatusUpdateInput{Id: i2.Id, Status: protocol.IssueStatusDone},
	)
	shop, apiErr := gateway.InvokeTyped[struct{}, protocol.FarmShopView](ctx, bridge, "game.shop.list", struct{}{})
	if apiErr != nil || shop.Coins != 150 {
		t.Fatalf("expected 150 coins (100 + 25*2), got %+v err=%v", shop, apiErr)
	}
}

func TestIntegrationDebugTrajectoryListGetAndExport(t *testing.T) {
	app, _ := bootTestApp(t, true)
	ctx := context.Background()
	bridge := app.InProc()

	title := "Debug Trajectory Session"
	ws, apiErr := gateway.InvokeTyped[protocol.SessionOpenWorkspaceInput, protocol.SessionWorkspace](
		ctx, bridge, "session.openWorkspace", protocol.SessionOpenWorkspaceInput{Runtime: "vivian", Title: &title},
	)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	if _, apiErr := gateway.InvokeTyped[protocol.SessionSendInput, struct{}](
		ctx, bridge, "session.send", protocol.SessionSendInput{Id: ws.Id, Text: "Explain architecture"},
	); apiErr != nil {
		t.Fatal(apiErr)
	}

	list, apiErr := gateway.InvokeTyped[struct{}, []debugproto.DebugTrajectorySummary](ctx, bridge, "debug.trajectory.list", struct{}{})
	if apiErr != nil || len(list) == 0 {
		t.Fatalf("debug.trajectory.list failed: len=%d err=%v", len(list), apiErr)
	}
	detail, apiErr := gateway.InvokeTyped[debugproto.DebugTrajectoryGetRequest, debugproto.DebugTrajectoryDetail](
		ctx, bridge, "debug.trajectory.get", debugproto.DebugTrajectoryGetRequest{Id: ws.Id},
	)
	if apiErr != nil || detail.Summary.Id != ws.Id {
		t.Fatalf("debug.trajectory.get mismatch: %+v err=%v", detail, apiErr)
	}
	exp, apiErr := gateway.InvokeTyped[debugproto.DebugTrajectoryExportRequest, debugproto.DebugTrajectoryExportResult](
		ctx, bridge, "debug.trajectory.export", debugproto.DebugTrajectoryExportRequest{Id: ws.Id},
	)
	if apiErr != nil || exp.Dir == "" {
		t.Fatalf("debug.trajectory.export failed: %+v err=%v", exp, apiErr)
	}
}

func TestIntegrationDebugTimelineRecordsAndClears(t *testing.T) {
	app, _ := bootTestApp(t, true)
	ctx := context.Background()
	bridge := app.InProc()

	_ = bridge.Call(ctx, "issue.list", nil)
	page, apiErr := gateway.InvokeTyped[debugproto.DebugTimelineQuery, debugproto.DebugTimelinePage](
		ctx, bridge, "debug.timeline.list", debugproto.DebugTimelineQuery{},
	)
	if apiErr != nil || len(page.Events) == 0 {
		t.Fatalf("expected recorded timeline events, got %+v err=%v", page, apiErr)
	}
	if env := bridge.Call(ctx, "debug.timeline.clear", nil); env.BizCode != 0 {
		t.Fatalf("debug.timeline.clear failed: %+v", env)
	}
}

func TestIntegrationUnknownRouteReturnsBizCodeRouteNotFound(t *testing.T) {
	app, _ := bootTestApp(t, false)
	env := app.InProc().Call(context.Background(), "does.not.exist", nil)
	if env.BizCode != protocol.BizCodeRouteNotFound.Code() {
		t.Fatalf("expected BizCodeRouteNotFound (%d), got %+v", protocol.BizCodeRouteNotFound.Code(), env)
	}
	if env.TraceId == nil || *env.TraceId == "" {
		t.Fatalf("expected traceId on error envelope")
	}
}

func TestIntegrationMalformedJSONBodyReturnsInvalidInput(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := context.Background()
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()
	client := &http.Client{Timeout: 5 * time.Second}

	_, env := httpPostEnvelope(t, ctx, client, ln.URL()+"/api/v1/issue/create", ln.LocalToken(), `{broken json`)
	if env.BizCode == 0 {
		t.Fatalf("malformed JSON must return non-zero bizCode, got %+v", env)
	}
}

func TestIntegrationFullWorkflowIssueChannelNoteSession(t *testing.T) {
	app, _ := bootTestApp(t, true)
	ctx := context.Background()
	bridge := app.InProc()

	// 1. Create issue
	iss, apiErr := gateway.InvokeTyped[protocol.IssueRequest, protocol.AppliedIssue](
		ctx, bridge, "issue.create", protocol.IssueRequest{Title: "End-to-end feature"},
	)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	// 2. Discuss in channel
	if env := bridge.Call(ctx, "channel.message.send", mustMarshal(protocol.SayRequest{Id: "general", Text: "Working on #1"})); env.BizCode != 0 {
		t.Fatalf("channel send failed: %+v", env)
	}
	msgs, apiErr := gateway.InvokeTyped[protocol.ChannelMessageListInput, []protocol.ChatMessage](
		ctx, bridge, "channel.message.list", protocol.ChannelMessageListInput{Id: "general"},
	)
	if apiErr != nil || len(msgs) == 0 || msgs[len(msgs)-1].Text != "Working on #1" {
		t.Fatalf("channel message list mismatch: %+v err=%v", msgs, apiErr)
	}
	// 3. Create doc note and link to issue
	nt, apiErr := gateway.InvokeTyped[protocol.NoteRequest, protocol.Note](
		ctx, bridge, "note.create", protocol.NoteRequest{Title: "Spec #1", NoteType: protocol.NoteTypeDoc},
	)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	if _, apiErr := gateway.InvokeTyped[protocol.EntityLinkUpsertRequest, protocol.EntityLink](
		ctx, bridge, "entity.link.upsert", protocol.EntityLinkUpsertRequest{
			Source: protocol.EntityRef{Kind: protocol.EntityKindNote, ID: nt.ID},
			Kind:   protocol.RelationKindRelated,
			Target: protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: iss.Id},
		},
	); apiErr != nil {
		t.Fatalf("entity.link.upsert failed: %v", apiErr)
	}
	// 4. Open session, send prompt, close session
	ws, apiErr := gateway.InvokeTyped[protocol.SessionOpenWorkspaceInput, protocol.SessionWorkspace](
		ctx, bridge, "session.openWorkspace", protocol.SessionOpenWorkspaceInput{Runtime: "vivian"},
	)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	if env := bridge.Call(ctx, "session.send", mustMarshal(protocol.SessionSendInput{Id: ws.Id, Text: "Verify build"})); env.BizCode != 0 {
		t.Fatalf("session.send failed: %+v", env)
	}
	if env := bridge.Call(ctx, "session.closeWorkspace", mustMarshal(struct {
		Id string `json:"id"`
	}{Id: ws.Id})); env.BizCode != 0 {
		t.Fatalf("session.closeWorkspace failed: %+v", env)
	}
}

func mustMarshal(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
