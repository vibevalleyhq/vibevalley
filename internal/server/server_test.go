package server

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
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

func bootTestApp(t *testing.T, debugEnabled bool) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := ConfigForTest(dir)
	cfg.DebugEnabled = debugEnabled
	cfg.FakeMode = true
	app, err := CreateApp(context.Background(), cfg)
	if err != nil {
		t.Fatalf("CreateApp failed: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Close(ctx)
	})
	return app, dir
}

func callInProc[Req, Resp any](ctx context.Context, b *gateway.InProcBridge, d protocol.Descriptor[Req, Resp], req Req) (Resp, *protocol.ApiError) {
	var zero Resp
	var raw json.RawMessage
	if !d.Spec().NoInput {
		var err error
		raw, err = json.Marshal(req)
		if err != nil {
			return zero, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
	}
	env := b.Call(ctx, d.Op(), raw)
	if env.BizCode != 0 {
		return zero, env.ApiErr()
	}
	if d.Spec().NoOutput || protocol.IsNullJSON(env.Data) {
		return zero, nil
	}
	var out Resp
	if err := json.Unmarshal(env.Data, &out); err != nil {
		return zero, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return out, nil
}

func TestAllEndpointsNativeAndSubscriptionsHandled(t *testing.T) {
	t.Parallel()
	app, _ := bootTestApp(t, true)
	ctx := context.Background()
	owner := gateway.LocalOwnerContext()

	if len(protocol.AllEndpointIds) != 238 {
		t.Fatalf("expected 238 unified EndpointIds (235 HTTP + 3 LocalOnly), got %d", len(protocol.AllEndpointIds))
	}
	localOnlyCount := 0
	for _, id := range protocol.AllEndpointIds {
		op := id.Op()
		if id.Spec().LocalOnly {
			localOnlyCount++
		}
		env := app.Server().Call(ctx, owner, op, json.RawMessage(`{}`))
		if env.BizCode == protocol.BizCodeRouteNotFound.Code() || strings.Contains(env.Message, "unhandled endpoint") {
			t.Errorf("endpoint %s (%d) not routed: bizCode=%d msg=%q", op, id, env.BizCode, env.Message)
		}
		if env.TraceId == nil || *env.TraceId == "" {
			t.Errorf("endpoint %s missing traceId", op)
		}
	}
	if localOnlyCount != 3 {
		t.Fatalf("expected 3 LocalOnly endpoints, got %d", localOnlyCount)
	}

	if len(protocol.AllSubscriptionIds) != 7 {
		t.Fatalf("expected 7 SubscriptionIds, got %d", len(protocol.AllSubscriptionIds))
	}
	for _, id := range protocol.AllSubscriptionIds {
		name := id.Name()
		ch, cancel, apiErr := app.Server().Subscribe(ctx, owner, name, json.RawMessage(`{}`))
		if apiErr != nil {
			t.Errorf("subscription %s failed: %v", name, apiErr)
			continue
		}
		select {
		case ev := <-ch:
			if ev.Event != name {
				t.Errorf("subscription %s got event %q", name, ev.Event)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("subscription %s timed out waiting for initial snapshot", name)
		}
		cancel()
	}
}

func TestHomeLockConflictReturnsAlreadyRunning(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := ConfigForTest(dir)

	app1, err := CreateApp(context.Background(), cfg)
	if err != nil {
		t.Fatalf("first CreateApp failed: %v", err)
	}

	_, err2 := CreateApp(context.Background(), cfg)
	if err2 == nil {
		t.Fatalf("expected second CreateApp on same home to fail with AlreadyRunning")
	}
	var se *StartError
	if !errors.As(err2, &se) || se.Kind != StartErrorKindAlreadyRunning {
		t.Fatalf("expected StartErrorKindAlreadyRunning, got: %v", err2)
	}

	if err := app1.Close(context.Background()); err != nil {
		t.Fatalf("app1.Close failed: %v", err)
	}

	app3, err3 := CreateApp(context.Background(), cfg)
	if err3 != nil {
		t.Fatalf("CreateApp after Close failed: %v", err3)
	}
	_ = app3.Close(context.Background())
}

func TestSQLite37TableSchemaZeroDriftAndOrchestration(t *testing.T) {
	t.Parallel()
	app, dir := bootTestApp(t, false)
	ctx := context.Background()
	bridge := app.InProc()

	// Create an issue via InProcBridge.
	created, apiErr := callInProc(ctx, bridge, protocol.OpIssueCreate, protocol.IssueRequest{Title: "Verify 37-table schema"})
	if apiErr != nil {
		t.Fatalf("issue.create failed: %v", apiErr)
	}
	if created.Id == "" || created.Number != 1 {
		t.Fatalf("unexpected created issue: %+v", created.Issue)
	}

	// Zero-copy StateFeed pointer reflects the new issue immediately.
	boardSnap := bridge.Board()
	if len(boardSnap.Data.Issues) != 1 || boardSnap.Data.Issues[0].Id != created.Id {
		t.Fatalf("BoardSlice did not update: %+v", boardSnap.Data.Issues)
	}

	// Initial shop coins = 100; moving issue to Done awards +25 coins via L4 Orchestration.
	shopBefore, apiErr := callInProc(ctx, bridge, protocol.OpGameShopList, protocol.NoInput{})
	if apiErr != nil || shopBefore.Coins != 100 {
		t.Fatalf("expected 100 initial coins, got %+v err=%v", shopBefore, apiErr)
	}

	_, apiErr = callInProc(ctx, bridge, protocol.OpIssueStatusUpdate, protocol.IssueStatusUpdateInput{Id: created.Id, Status: protocol.IssueStatusDone})
	if apiErr != nil {
		t.Fatalf("issue.status.update failed: %v", apiErr)
	}

	shopAfter, apiErr := callInProc(ctx, bridge, protocol.OpGameShopList, protocol.NoInput{})
	if apiErr != nil || shopAfter.Coins != 125 {
		t.Fatalf("expected 125 coins after Done orchestration, got %+v err=%v", shopAfter, apiErr)
	}

	// Verify 37-table SQLite schema still passes VerifySchema with ZERO drift!
	dbPath := filepath.Join(dir, "server.db")
	if err := store.VerifySchema(ctx, app.SQL().Database.Pool(), dbPath); err != nil {
		t.Fatalf("VerifySchema detected drift after live server mutations: %v", err)
	}
}

func TestHTTPGatewaySSEAttachmentRangeMCPAndRemote(t *testing.T) {
	t.Parallel()
	app, _ := bootTestApp(t, true)
	ctx := context.Background()

	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ServeLoopback failed: %v", err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	client := &http.Client{Timeout: 5 * time.Second}
	baseURL := ln.URL()
	tok := ln.LocalToken()

	// 1. Unauthenticated health check succeeds.
	resp, err := client.Get(baseURL + "/api/v1/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/health failed: err=%v resp=%v", err, resp)
	}
	_ = resp.Body.Close()

	// 2. Unauthenticated mutation rejected with 403 (LocalAnonymous denied by GatewayPolicy).
	resp, err = client.Post(baseURL+"/api/v1/issue/create", "application/json", strings.NewReader(`{"title":"unauth"}`))
	if err != nil {
		t.Fatalf("unauth POST failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthenticated POST, got %d", resp.StatusCode)
	}

	// 3. Authenticated issue.create succeeds & returns traceId.
	postJSON := func(url, bearer, body string) (*http.Response, protocol.Envelope) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		r, err := client.Do(req)
		if err != nil {
			t.Fatalf("Do(%s): %v", url, err)
		}
		defer r.Body.Close()
		var env protocol.Envelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			t.Fatalf("decode envelope from %s: %v", url, err)
		}
		return r, env
	}

	r, env := postJSON(baseURL+"/api/v1/issue/create", tok, `{"title":"HTTP Gateway Issue"}`)
	if r.StatusCode != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("authenticated issue.create failed: status=%d env=%+v", r.StatusCode, env)
	}

	// 4. Attachment upload + HTTP Range streaming (206 Partial Content).
	payloadBytes := []byte("0123456789abcdef")
	uploadBody, _ := json.Marshal(protocol.AttachmentUpload{
		Name: "sample.txt",
		Type: "text/plain",
		Data: base64.StdEncoding.EncodeToString(payloadBytes),
	})
	r, env = postJSON(baseURL+"/api/v1/attachment/create", tok, string(uploadBody))
	if r.StatusCode != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("attachment.create failed: status=%d env=%+v", r.StatusCode, env)
	}
	var att protocol.Attachment
	if err := json.Unmarshal(env.Data, &att); err != nil {
		t.Fatalf("unmarshal attachment: %v", err)
	}

	rangeReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v1/attachment/"+att.Id, nil)
	rangeReq.Header.Set("Authorization", "Bearer "+tok)
	rangeReq.Header.Set("Range", "bytes=2-6")
	rangeResp, err := client.Do(rangeReq)
	if err != nil {
		t.Fatalf("range GET failed: %v", err)
	}
	rangeBody, _ := io.ReadAll(rangeResp.Body)
	_ = rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || string(rangeBody) != "23456" {
		t.Fatalf("expected 206 '23456', got status=%d body=%q", rangeResp.StatusCode, string(rangeBody))
	}

	// 5. SSE slice stream with initial event.
	sseCtx, sseCancel := context.WithTimeout(ctx, 3*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, baseURL+"/api/v1/slice/board", nil)
	sseReq.Header.Set("Authorization", "Bearer "+tok)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE GET failed: %v", err)
	}
	scanner := bufio.NewScanner(sseResp.Body)
	gotData := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") && strings.Contains(line, "HTTP Gateway Issue") {
			gotData = true
			break
		}
	}
	_ = sseResp.Body.Close()
	if !gotData {
		t.Fatalf("SSE /api/v1/slice/board did not deliver board snapshot")
	}

	// 6. Stateless /mcp JSON-RPC 2.0 tools/list + tools/call.
	mcpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Authorization", "Bearer "+tok)
	mcpResp, err := client.Do(mcpReq)
	if err != nil {
		t.Fatalf("POST /mcp failed: %v", err)
	}
	mcpBytes, _ := io.ReadAll(mcpResp.Body)
	_ = mcpResp.Body.Close()
	if mcpResp.StatusCode != http.StatusOK || !bytes.Contains(mcpBytes, []byte("vv_list_tools")) || !bytes.Contains(mcpBytes, []byte("vv_call_tool")) {
		t.Fatalf("unexpected /mcp tools/list response: status=%d body=%s", mcpResp.StatusCode, string(mcpBytes))
	}

	// 7. Remote listener default OFF -> enable -> 6-char pair -> exchange -> whoami -> disable.
	_, env = postJSON(baseURL+"/api/v1/remote/status", tok, `{}`)
	var rStatus protocol.RemoteStatus
	_ = json.Unmarshal(env.Data, &rStatus)
	if rStatus.Enabled {
		t.Fatalf("remote listener must be disabled by default")
	}

	r, env = postJSON(baseURL+"/api/v1/remote/enable", tok, `{"bindAddr":"127.0.0.1","port":0}`)
	if r.StatusCode != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("remote.enable failed: status=%d env=%+v", r.StatusCode, env)
	}
	_ = json.Unmarshal(env.Data, &rStatus)
	if !rStatus.Enabled || rStatus.Url == nil || *rStatus.Url == "" {
		t.Fatalf("remote.enable did not start listener: %+v", rStatus)
	}

	r, env = postJSON(baseURL+"/api/v1/remote/pair/create", tok, `{}`)
	if r.StatusCode != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("remote.pair.create failed: %+v", env)
	}
	var pairCode protocol.RemotePairCode
	_ = json.Unmarshal(env.Data, &pairCode)
	if len(pairCode.Code) != 6 {
		t.Fatalf("expected 6-char pair code, got %q", pairCode.Code)
	}

	exchBody, _ := json.Marshal(protocol.RemotePairExchangeRequest{
		Code:       pairCode.Code,
		DeviceName: "iPhone Test",
		Platform:   protocol.RemotePlatformIos,
	})
	r, env = postJSON(*rStatus.Url+"/api/v1/remote/pair/exchange", "", string(exchBody))
	if r.StatusCode != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("remote.pair.exchange failed: status=%d env=%+v", r.StatusCode, env)
	}
	var exchRes protocol.RemotePairExchangeResult
	_ = json.Unmarshal(env.Data, &exchRes)
	if !strings.HasPrefix(exchRes.Token, gateway.DeviceTokenPrefix) {
		t.Fatalf("expected vv_dev_ token, got %q", exchRes.Token)
	}

	r, env = postJSON(*rStatus.Url+"/api/v1/remote/whoami", exchRes.Token, `{}`)
	if r.StatusCode != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("remote.whoami failed: status=%d env=%+v", r.StatusCode, env)
	}

	r, env = postJSON(baseURL+"/api/v1/remote/disable", tok, `{}`)
	if r.StatusCode != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("remote.disable failed: status=%d env=%+v", r.StatusCode, env)
	}
}

func TestDebugGatingAndRedactedBundleExport(t *testing.T) {
	t.Parallel()
	// Debug OFF must refuse debug.snapshot with BizCodeForbidden.
	appOff, _ := bootTestApp(t, false)
	env := appOff.InProc().Call(context.Background(), "debug.snapshot", nil)
	if env.BizCode != protocol.BizCodeForbidden.Code() {
		t.Fatalf("expected BizCodeForbidden when DebugEnabled=false, got %+v", env)
	}

	// Debug ON exports a readable debug-bundle-*.zip archive.
	appOn, _ := bootTestApp(t, true)
	ctx := context.Background()
	_, apiErr := callInProc(ctx, appOn.InProc(), protocol.OpIssueCreate, protocol.IssueRequest{Title: "Secret sk-test1234567890abcd"})
	if apiErr != nil {
		t.Fatalf("issue.create failed: %v", apiErr)
	}

	bundle, apiErr := callInProc(ctx, appOn.InProc(), debugproto.OpDebugBundleExport, protocol.NoInput{})
	if apiErr != nil {
		t.Fatalf("debug.bundle.export failed: %v", apiErr)
	}
	if !strings.HasSuffix(bundle.Path, ".zip") || bundle.SizeBytes <= 0 {
		t.Fatalf("invalid debug bundle result: %+v", bundle)
	}
	zr, err := zip.OpenReader(bundle.Path)
	if err != nil {
		t.Fatalf("zip.OpenReader(%s): %v", bundle.Path, err)
	}
	defer zr.Close()
	if len(zr.File) < 2 {
		t.Fatalf("expected at least 2 files in debug bundle, got %d", len(zr.File))
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		raw, _ := io.ReadAll(rc)
		_ = rc.Close()
		if strings.Contains(string(raw), "sk-test1234567890abcd") {
			t.Fatalf("debug bundle entry %s leaked unredacted secret!", f.Name)
		}
	}
}
