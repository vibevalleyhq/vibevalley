package shell_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/env"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
	kitnet "vibevalley.dev/vibevalley/kit/net"
)

func TestVDPGateAuthAll36CommandsAndScreenshotCapture(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), true)
	tester := myui.NewTester(sh.View, 640, 400)
	tester.Frame()

	home := t.TempDir()
	gate := vdp.NewGate(sh, home, func() (*image.RGBA, error) {
		tester.Frame()
		return tester.Image(), nil
	})
	ctx := context.Background()
	addr, err := gate.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start VDP gate: %v", err)
	}
	defer func() { _ = gate.Close(ctx) }()

	// Verify 0600 debug.json discovery works.
	info, ok := env.ReadDebugEndpoint(home)
	if !ok || info.Token != gate.Token() || info.Port == 0 {
		t.Fatalf("debug.json discovery mismatch: ok=%v info=%+v", ok, info)
	}

	// Reject unauthorized request.
	reqUnauth, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/vdp", bytes.NewBufferString(`{"id":"1","method":"Shell.getState"}`))
	respUnauth, err := http.DefaultClient.Do(reqUnauth)
	if err != nil {
		t.Fatalf("http unauth: %v", err)
	}
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", respUnauth.StatusCode)
	}

	// Authorized screenshot capture via HTTP returns valid PNG bytes.
	reqShot, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/vdp", bytes.NewBufferString(`{"id":"shot","method":"Page.captureScreenshot"}`))
	reqShot.Header.Set("Authorization", "Bearer "+gate.Token())
	respShot, err := http.DefaultClient.Do(reqShot)
	if err != nil {
		t.Fatalf("http screenshot: %v", err)
	}
	defer respShot.Body.Close()
	var cmdResp vdp.CommandResponse
	if err := json.NewDecoder(respShot.Body).Decode(&cmdResp); err != nil || !cmdResp.OK {
		t.Fatalf("screenshot response failed: %+v err=%v", cmdResp, err)
	}
	var shotPayload struct {
		Format string `json:"format"`
		Base64 string `json:"base64"`
		Bytes  int    `json:"bytes"`
	}
	if err := json.Unmarshal(cmdResp.Result, &shotPayload); err != nil {
		t.Fatalf("unmarshal shot: %v", err)
	}
	rawPNG, err := base64.StdEncoding.DecodeString(shotPayload.Base64)
	if err != nil {
		t.Fatalf("decode png base64: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(rawPNG)); err != nil {
		t.Fatalf("invalid PNG screenshot bytes: %v", err)
	}

	// Exhaustive test over ALL 36 vdpproto.VdpCommandMethodNames!
	if len(vdpproto.VdpCommandMethodNames) != 36 {
		t.Fatalf("expected 36 VDP methods, got %d", len(vdpproto.VdpCommandMethodNames))
	}
	for _, method := range vdpproto.VdpCommandMethodNames {
		req := vdp.CommandRequest{ID: method, Method: method}
		switch vdpproto.VdpCommandMethod(method) {
		case vdpproto.VdpCommandServerSlice:
			req.Params = json.RawMessage(`{"name":"board"}`)
		case vdpproto.VdpCommandUiHighlight, vdpproto.VdpCommandUiSetInspectorMode:
			r := gate.Dispatch(ctx, req)
			if r.OK || r.ErrorCode != vdpproto.VdpErrMethodNotFound || r.ErrObj == nil || r.ErrObj.Code != vdpproto.VdpErrMethodNotFound || !strings.Contains(r.Error, "not supported") {
				t.Fatalf("expected explicit not-supported error for %q, got %+v", method, r)
			}
			continue
		}
		r := gate.Dispatch(ctx, req)
		if !r.OK {
			t.Fatalf("VDP method %q failed: %s", method, r.Error)
		}
	}
}

func postVDP(t *testing.T, addr, token, method string, params any) vdp.CommandResponse {
	t.Helper()
	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			t.Fatalf("marshal params for %s: %v", method, err)
		}
		rawParams = b
	}
	payload, err := json.Marshal(vdp.CommandRequest{
		ID:     "req-" + method,
		Method: method,
		Params: rawParams,
	})
	if err != nil {
		t.Fatalf("marshal request for %s: %v", method, err)
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/vdp", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new request %s: %v", method, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post %s: %v", method, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unexpected HTTP status for %s: %d", method, resp.StatusCode)
	}
	var out vdp.CommandResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response for %s: %v", method, err)
	}
	return out
}

func TestVDPUIQueryTypePressWaitForAndScreenshotEndToEnd(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.OpeningVisible = false
	sh.Route = shell.RouteProjects

	draft := myui.NewSignal("")
	var (
		mu          sync.Mutex
		sentPrompt  string
		replyText   string
		bannerOpen  = true
		submitCount int
		clickCount  int
	)

	sh.RenderMainView = func(s *shell.Shell) {
		mu.Lock()
		curReply := replyText
		showBanner := bannerOpen
		mu.Unlock()

		myui.Column().
			Label("vdp-test-chat").
			Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Padding(16), style.Gap(10)).
			Children(func() {
				if showBanner {
					myui.ButtonBase().
						Label("status-banner").
						Style(style.Height(28), style.PaddingX(10)).
						OnClick(func() {
							mu.Lock()
							bannerOpen = false
							mu.Unlock()
							s.Bump()
						}).
						Children(func() {
							myui.Text("Banner Visible")
						})
				}
				if curReply != "" {
					myui.Box().Label("chat-reply-ready").Style(style.Padding(8)).Children(func() {
						myui.Text(curReply)
					})
				}
				inp := myui.TextInput(draft)
				inp.Label("chat-composer-input")
				inp.Placeholder("Type prompt...")
				inp.Style(style.Width(320), style.Height(36))
				inp.OnSubmit(func() {
					mu.Lock()
					submitCount++
					mu.Unlock()
				})

				myui.ButtonBase().
					Label("chat-send").
					Style(style.Width(90), style.Height(34)).
					OnClick(func() {
						mu.Lock()
						clickCount++
						text := strings.TrimSpace(draft.Get())
						if text != "" {
							sentPrompt = text
						}
						mu.Unlock()
						if text != "" {
							draft.Set("")
							s.Bump()
							go func() {
								time.Sleep(80 * time.Millisecond)
								mu.Lock()
								replyText = "AGY_LIVE_OK"
								mu.Unlock()
								_ = s.RunOnUI(context.Background(), func() {
									s.Bump()
								})
							}()
						}
					}).
					Children(func() {
						myui.Text("Send")
					})
			})
	}

	tester := myui.NewTester(sh.View, 900, 600)
	tester.Frame()

	home := t.TempDir()
	gate := vdp.NewGate(sh, home, nil)
	gate.SetTester(tester)
	ctx := context.Background()
	addr, err := gate.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start VDP gate: %v", err)
	}
	defer func() { _ = gate.Close(ctx) }()

	// 1. UI.getTree returns live hierarchical nodes.
	treeResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiGetTree), map[string]any{"maxDepth": 6})
	if !treeResp.OK {
		t.Fatalf("UI.getTree failed: %s", treeResp.Error)
	}
	var tree vdpproto.VdpUiTreeResult
	if err := json.Unmarshal(treeResp.Result, &tree); err != nil || len(tree.Nodes) == 0 {
		t.Fatalf("expected non-empty UI tree, got %+v err=%v", tree, err)
	}

	// 2. UI.dumpLayout returns viewport and layout nodes.
	layoutResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiDumpLayout), nil)
	if !layoutResp.OK {
		t.Fatalf("UI.dumpLayout failed: %s", layoutResp.Error)
	}
	var layout vdpproto.VdpUiDumpLayoutResult
	if err := json.Unmarshal(layoutResp.Result, &layout); err != nil || len(layout.Surfaces) == 0 {
		t.Fatalf("expected non-empty layout dump, got %+v err=%v", layout, err)
	}

	// 3. UI.query locates chat-composer-input and chat-send with non-zero bounds.
	qResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiQuery), map[string]any{"testId": "chat-send"})
	if !qResp.OK {
		t.Fatalf("UI.query failed: %s", qResp.Error)
	}
	var qRes vdpproto.VdpUiQueryResult
	if err := json.Unmarshal(qResp.Result, &qRes); err != nil || len(qRes.Nodes) == 0 {
		t.Fatalf("expected chat-send node from UI.query, got %+v err=%v", qRes, err)
	}
	sendBounds := qRes.Nodes[0].Bounds
	if sendBounds == nil || sendBounds.Width <= 0 || sendBounds.Height <= 0 {
		t.Fatalf("expected non-zero chat-send bounds, got %+v", sendBounds)
	}

	// 4. UI.inspectAt hits chat-send at its center coordinates.
	insResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiInspectAt), map[string]any{
		"x": sendBounds.X + sendBounds.Width/2,
		"y": sendBounds.Y + sendBounds.Height/2,
	})
	if !insResp.OK {
		t.Fatalf("UI.inspectAt failed: %s", insResp.Error)
	}
	var insRes vdpproto.VdpUiInspectAtResult
	if err := json.Unmarshal(insResp.Result, &insRes); err != nil || !insRes.Hit {
		t.Fatalf("expected UI.inspectAt hit on chat-send, got %+v err=%v", insRes, err)
	}

	// 5. Input.typeText types directly into chat-composer-input's bound Signal, verified via UI.query + Signal.
	typeResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandInputTypeText), map[string]any{
		"testId": "chat-composer-input",
		"text":   "Reply with AGY_LIVE_OK",
	})
	if !typeResp.OK {
		t.Fatalf("Input.typeText failed: %s", typeResp.Error)
	}
	qInputResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiQuery), map[string]any{"testId": "chat-composer-input"})
	if !qInputResp.OK {
		t.Fatalf("UI.query chat-composer-input failed: %s", qInputResp.Error)
	}
	var qInput vdpproto.VdpUiQueryResult
	if err := json.Unmarshal(qInputResp.Result, &qInput); err != nil || len(qInput.Nodes) == 0 || qInput.Nodes[0].Text == nil || *qInput.Nodes[0].Text != "Reply with AGY_LIVE_OK" {
		t.Fatalf("expected UI.query to reflect typed text, got %+v err=%v", qInput, err)
	}
	var gotDraft string
	_ = sh.RunOnUI(ctx, func() { gotDraft = draft.Get() })
	if gotDraft != "Reply with AGY_LIVE_OK" {
		t.Fatalf("expected draft updated via VDP Input.typeText, got %q", gotDraft)
	}

	// 6. UI.press clicks chat-send and triggers the async reply.
	pressResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiPress), map[string]any{"testId": "chat-send"})
	if !pressResp.OK {
		t.Fatalf("UI.press failed: %s", pressResp.Error)
	}
	mu.Lock()
	gotPrompt := sentPrompt
	mu.Unlock()
	if gotPrompt != "Reply with AGY_LIVE_OK" {
		t.Fatalf("expected sentPrompt after UI.press, got %q", gotPrompt)
	}

	// 7. UI.waitFor polls until AGY_LIVE_OK appears in the live UI tree.
	waitResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiWaitFor), map[string]any{
		"text":      "AGY_LIVE_OK",
		"timeoutMs": 3000,
	})
	if !waitResp.OK {
		t.Fatalf("UI.waitFor AGY_LIVE_OK failed: %s", waitResp.Error)
	}
	var waitRes vdpproto.VdpUiWaitForResult
	if err := json.Unmarshal(waitResp.Result, &waitRes); err != nil || !waitRes.Matched || waitRes.Node == nil {
		t.Fatalf("expected matched node from UI.waitFor, got %+v err=%v", waitRes, err)
	}

	// 8. UI.press hides status-banner + UI.waitFor state=hidden confirms disappearance.
	if r := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiPress), map[string]any{"testId": "status-banner"}); !r.OK {
		t.Fatalf("UI.press status-banner failed: %s", r.Error)
	}
	hideResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandUiWaitFor), map[string]any{
		"testId":    "status-banner",
		"state":     "hidden",
		"timeoutMs": 2000,
	})
	if !hideResp.OK {
		t.Fatalf("UI.waitFor hidden failed: %s", hideResp.Error)
	}

	// 9. Input.typeText + Input.dispatchKey("Enter") fires TextInput OnSubmit, Escape dispatches cleanly, and Input.dispatchMouse clicks chat-send.
	if r := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandInputTypeText), map[string]any{
		"testId": "chat-composer-input",
		"text":   "second turn",
	}); !r.OK {
		t.Fatalf("Input.typeText second turn failed: %s", r.Error)
	}
	if r := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandInputDispatchKey), map[string]any{"keys": "Enter"}); !r.OK {
		t.Fatalf("Input.dispatchKey Enter failed: %s", r.Error)
	}
	if r := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandInputDispatchKey), map[string]any{"keys": "Escape"}); !r.OK {
		t.Fatalf("Input.dispatchKey Escape failed: %s", r.Error)
	}
	mu.Lock()
	gotSubmits := submitCount
	mu.Unlock()
	if gotSubmits < 1 {
		t.Fatalf("expected Input.dispatchKey(Enter) to trigger OnSubmit, got %d", gotSubmits)
	}
	if r := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandInputDispatchMouse), map[string]any{
		"kind": "click",
		"x":    sendBounds.X + sendBounds.Width/2,
		"y":    sendBounds.Y + sendBounds.Height/2,
	}); !r.OK {
		t.Fatalf("Input.dispatchMouse click failed: %s", r.Error)
	}
	mu.Lock()
	clicks := clickCount
	mu.Unlock()
	if clicks < 2 {
		t.Fatalf("expected Input.dispatchMouse click to increment clickCount >= 2, got %d", clicks)
	}

	// 10. Page.captureScreenshot succeeds via fallback tester image (even with capture==nil).
	shotResp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandPageCaptureScreenshot), nil)
	if !shotResp.OK {
		t.Fatalf("Page.captureScreenshot failed: %s", shotResp.Error)
	}
	var shotPayload struct {
		Base64 string `json:"base64"`
	}
	if err := json.Unmarshal(shotResp.Result, &shotPayload); err != nil {
		t.Fatalf("unmarshal screenshot: %v", err)
	}
	rawPNG, err := base64.StdEncoding.DecodeString(shotPayload.Base64)
	if err != nil {
		t.Fatalf("decode screenshot base64: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(rawPNG)); err != nil {
		t.Fatalf("invalid screenshot PNG: %v", err)
	}
}

func TestVDPTerminalGridAndSendInputHooks(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := shell.NewShell(b, platform.NewHost(), false)
	defer sh.ClearVDPHooks()

	var (
		mu    sync.Mutex
		lines = []string{"$ pwd", "/tmp/work"}
	)
	sh.SetTerminalHooks(
		func(termID string) shell.TerminalGridSnapshot {
			mu.Lock()
			defer mu.Unlock()
			return shell.TerminalGridSnapshot{
				TerminalID: termID,
				Cols:       120,
				Rows:       32,
				Text:       append([]string(nil), lines...),
			}
		},
		func(text string, enter bool) error {
			mu.Lock()
			defer mu.Unlock()
			line := "$ " + text
			if enter {
				line += " [CR]"
			}
			lines = append(lines, line)
			return nil
		},
	)

	gate := vdp.NewGate(sh, t.TempDir(), nil)
	ctx := context.Background()

	// Send input via Shell.sendTerminalInput.
	sendParams, _ := json.Marshal(map[string]any{"text": "agy --version", "enter": true})
	rSend := gate.Dispatch(ctx, vdp.CommandRequest{
		ID:     "term-send",
		Method: string(vdpproto.VdpCommandShellSendTerminalInput),
		Params: sendParams,
	})
	if !rSend.OK {
		t.Fatalf("Shell.sendTerminalInput failed: %s", rSend.Error)
	}

	// Read grid via Shell.getTerminalGrid.
	gridParams, _ := json.Marshal(map[string]any{"terminalId": "pty-1"})
	rGrid := gate.Dispatch(ctx, vdp.CommandRequest{
		ID:     "term-grid",
		Method: string(vdpproto.VdpCommandShellGetTerminalGrid),
		Params: gridParams,
	})
	if !rGrid.OK {
		t.Fatalf("Shell.getTerminalGrid failed: %s", rGrid.Error)
	}
	var grid shell.TerminalGridSnapshot
	if err := json.Unmarshal(rGrid.Result, &grid); err != nil {
		t.Fatalf("unmarshal grid: %v", err)
	}
	if grid.Cols != 120 || grid.Rows != 32 || len(grid.Text) != 3 || grid.Text[2] != "$ agy --version [CR]" {
		t.Fatalf("unexpected terminal grid snapshot: %+v", grid)
	}
}

func TestVDPLazyDriverResizeAndTimeoutErrors(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.OpeningVisible = false

	// No explicit SetTester or CaptureFunc — Gate lazily spins up a headless driver on sh.View.
	gate := vdp.NewGate(sh, t.TempDir(), nil)
	ctx := context.Background()

	resizeParams, _ := json.Marshal(map[string]any{"width": 1280, "height": 800})
	if r := gate.Dispatch(ctx, vdp.CommandRequest{
		ID:     "resize",
		Method: string(vdpproto.VdpCommandShellResize),
		Params: resizeParams,
	}); !r.OK {
		t.Fatalf("Shell.resize failed: %s", r.Error)
	}

	if r := gate.Dispatch(ctx, vdp.CommandRequest{
		ID:     "shot",
		Method: string(vdpproto.VdpCommandPageCaptureScreenshot),
	}); !r.OK {
		t.Fatalf("lazy Page.captureScreenshot failed: %s", r.Error)
	}

	// Missing press target must return OK=false.
	missPress, _ := json.Marshal(map[string]any{"testId": "nonexistent-button-xyz"})
	if r := gate.Dispatch(ctx, vdp.CommandRequest{
		ID:     "miss-press",
		Method: string(vdpproto.VdpCommandUiPress),
		Params: missPress,
	}); r.OK {
		t.Fatalf("expected UI.press on missing testId to return OK=false")
	}

	// Missing waitFor target must time out cleanly with OK=false.
	missWait, _ := json.Marshal(map[string]any{"testId": "never-appears-xyz", "timeoutMs": 120})
	if r := gate.Dispatch(ctx, vdp.CommandRequest{
		ID:     "miss-wait",
		Method: string(vdpproto.VdpCommandUiWaitFor),
		Params: missWait,
	}); r.OK {
		t.Fatalf("expected UI.waitFor timeout to return OK=false")
	}
}

func TestVDPWebSocketJSONRPC2AndDiscoveryWireCompatibility(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.OpeningVisible = false
	sh.Route = shell.RouteProjects
	defer sh.ClearVDPHooks()

	var (
		mu         sync.Mutex
		openedKind string
		closedKind string
		pressedOK  bool
	)
	sh.SetPaneHooks(
		func(kind string, _ json.RawMessage) error {
			mu.Lock()
			openedKind = kind
			mu.Unlock()
			return nil
		},
		func(kind string, _ *uint64, _ string) error {
			mu.Lock()
			closedKind = kind
			mu.Unlock()
			return nil
		},
	)

	draft := myui.NewSignal("")
	sh.RenderMainView = func(s *shell.Shell) {
		myui.Column().Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Padding(12), style.Gap(8)).Children(func() {
			inp := myui.TextInput(draft)
			inp.Label("ws-input")
			inp.Style(style.Width(260), style.Height(34))
			myui.ButtonBase().Label("ws-go").Style(style.Width(80), style.Height(32)).OnClick(func() {
				mu.Lock()
				pressedOK = true
				mu.Unlock()
				s.Bump()
			}).Children(func() {
				myui.Text("Go")
			})
		})
	}

	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	home := t.TempDir()
	gate := vdp.NewGate(sh, home, nil)
	gate.SetTester(tester)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	addr, err := gate.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start VDP gate: %v", err)
	}
	defer func() { _ = gate.Close(context.Background()) }()

	// 1. debug.json advertises wsUrl pointing to /devtools matching packages/vdp/src/client.ts.
	ep, ok := env.ReadDebugEndpoint(home)
	if !ok || !strings.HasSuffix(ep.WsUrl, "/devtools") {
		t.Fatalf("expected debug.json wsUrl ending with /devtools, got ok=%v info=%+v", ok, ep)
	}

	// 2. Unauthorized GET /json/version & GET /devtools must return 401.
	respUnauth, err := http.Get("http://" + addr + "/json/version")
	if err != nil {
		t.Fatalf("unauth /json/version: %v", err)
	}
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauth /json/version, got %d", respUnauth.StatusCode)
	}
	if _, wsResp, err := kitnet.DialWS(ctx, "ws://"+addr+"/devtools", nil); err == nil {
		t.Fatalf("expected unauth WS dial to fail")
	} else if wsResp != nil && wsResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauth WS dial, got %d", wsResp.StatusCode)
	}

	// 3. Authorized GET /json/version (?token=) and GET /json/list (Bearer) return exact protocol schemas.
	verResp, err := http.Get("http://" + addr + "/json/version?token=" + gate.Token())
	if err != nil {
		t.Fatalf("GET /json/version: %v", err)
	}
	defer verResp.Body.Close()
	if verResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /json/version, got %d", verResp.StatusCode)
	}
	var ver vdpproto.VdpVersionInfo
	if err := json.NewDecoder(verResp.Body).Decode(&ver); err != nil {
		t.Fatalf("decode /json/version: %v", err)
	}
	if ver.ProtocolVersion != "1" || !strings.HasSuffix(ver.WsUrl, "/devtools") || ver.Port == 0 {
		t.Fatalf("unexpected VdpVersionInfo: %+v", ver)
	}

	listReq, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/json/list", nil)
	listReq.Header.Set("Authorization", "Bearer "+gate.Token())
	listResp, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatalf("GET /json/list: %v", err)
	}
	defer listResp.Body.Close()
	var targets []vdpproto.VdpTarget
	if err := json.NewDecoder(listResp.Body).Decode(&targets); err != nil || len(targets) != 1 || targets[0].ID != "main" {
		t.Fatalf("unexpected /json/list targets: %+v err=%v", targets, err)
	}

	// 4. Dial RFC 6455 WebSocket at /devtools?token=<token> (exact VdpWsClient path!).
	wsConn, _, err := kitnet.DialWS(ctx, ep.WsUrl+"?token="+gate.Token(), &kitnet.WSDialOptions{ReadLimit: 16 << 20})
	if err != nil {
		t.Fatalf("DialWS /devtools: %v", err)
	}
	defer func() { _ = wsConn.CloseNormal("done") }()

	type rpcReply struct {
		JSONRPC string             `json:"jsonrpc"`
		ID      json.RawMessage    `json:"id"`
		Result  json.RawMessage    `json:"result"`
		Error   *vdpproto.VdpError `json:"error"`
	}
	wsCall := func(id any, method string, params any) rpcReply {
		t.Helper()
		reqBody := map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  method,
			"params":  params,
		}
		if err := wsConn.WriteJSON(ctx, reqBody); err != nil {
			t.Fatalf("ws write %s: %v", method, err)
		}
		var rep rpcReply
		if err := wsConn.ReadJSON(ctx, &rep); err != nil {
			t.Fatalf("ws read %s: %v", method, err)
		}
		return rep
	}

	// 4a. Shell.getState matches ShellStateSchema (loaded:true, load_error:null, workbench.errors:[], projects:[]).
	stRep := wsCall(1, "Shell.getState", map[string]any{})
	if stRep.Error != nil || string(stRep.ID) != "1" || stRep.JSONRPC != "2.0" {
		t.Fatalf("Shell.getState WS error: %+v", stRep)
	}
	var stMap map[string]any
	if err := json.Unmarshal(stRep.Result, &stMap); err != nil {
		t.Fatalf("unmarshal Shell.getState: %v", err)
	}
	if loaded, _ := stMap["loaded"].(bool); !loaded {
		t.Fatalf("expected Shell.getState loaded=true, got %+v", stMap)
	}
	if v, exists := stMap["load_error"]; !exists || v != nil {
		t.Fatalf("expected Shell.getState load_error=null, got exists=%v val=%v", exists, v)
	}
	if _, ok := stMap["projects"].([]any); !ok {
		t.Fatalf("expected Shell.getState projects array, got %T", stMap["projects"])
	}

	// 4b. Page.getMetrics matches PageMetricsSchema (width, height, scaleFactor, themeDark).
	metRep := wsCall(2, "Page.getMetrics", map[string]any{})
	if metRep.Error != nil || string(metRep.ID) != "2" {
		t.Fatalf("Page.getMetrics WS error: %+v", metRep)
	}
	var metrics struct {
		Width       float32 `json:"width"`
		Height      float32 `json:"height"`
		ScaleFactor float32 `json:"scaleFactor"`
		ThemeDark   bool    `json:"themeDark"`
	}
	if err := json.Unmarshal(metRep.Result, &metrics); err != nil || metrics.Width <= 0 || metrics.Height <= 0 || metrics.ScaleFactor <= 0 {
		t.Fatalf("unexpected Page.getMetrics: %+v err=%v", metrics, err)
	}

	// 4c. Page.captureScreenshot returns {mime:"image/png", data, width, height, bytes}.
	shotRep := wsCall(3, "Page.captureScreenshot", map[string]any{"target": "shell"})
	if shotRep.Error != nil || string(shotRep.ID) != "3" {
		t.Fatalf("Page.captureScreenshot WS error: %+v", shotRep)
	}
	var shot struct {
		Mime   string `json:"mime"`
		Data   string `json:"data"`
		Width  uint32 `json:"width"`
		Height uint32 `json:"height"`
		Bytes  int    `json:"bytes"`
	}
	if err := json.Unmarshal(shotRep.Result, &shot); err != nil || shot.Mime != "image/png" || shot.Width != 1440 || shot.Height != 900 || shot.Bytes == 0 {
		t.Fatalf("unexpected screenshot wire payload: mime=%q %dx%d bytes=%d err=%v", shot.Mime, shot.Width, shot.Height, shot.Bytes, err)
	}
	rawShot, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		t.Fatalf("decode WS screenshot base64: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(rawShot)); err != nil {
		t.Fatalf("invalid WS screenshot PNG: %v", err)
	}

	// 4d. Shell.openPane & Shell.closePane route via pane hooks, preserving string JSON-RPC IDs too.
	openRep := wsCall("pane-1", "Shell.openPane", map[string]any{"kind": "terminal"})
	if openRep.Error != nil || string(openRep.ID) != `"pane-1"` {
		t.Fatalf("Shell.openPane WS error: %+v", openRep)
	}
	closeRep := wsCall("pane-2", "Shell.closePane", map[string]any{"kind": "terminal"})
	if closeRep.Error != nil || string(closeRep.ID) != `"pane-2"` {
		t.Fatalf("Shell.closePane WS error: %+v", closeRep)
	}
	mu.Lock()
	gotOpen, gotClose := openedKind, closedKind
	mu.Unlock()
	if gotOpen != "terminal" || gotClose != "terminal" {
		t.Fatalf("expected pane hooks opened=terminal closed=terminal, got open=%q close=%q", gotOpen, gotClose)
	}

	// 4e. UI.query (with count) + Input.typeText + UI.press over WS.
	qRep := wsCall(4, "UI.query", map[string]any{"testId": "ws-go"})
	if qRep.Error != nil {
		t.Fatalf("UI.query WS error: %+v", qRep)
	}
	var qRes struct {
		Count int                  `json:"count"`
		Nodes []vdpproto.VdpUiNode `json:"nodes"`
	}
	if err := json.Unmarshal(qRep.Result, &qRes); err != nil || qRes.Count != 1 || len(qRes.Nodes) != 1 {
		t.Fatalf("expected count=1 node from WS UI.query, got %+v err=%v", qRes, err)
	}
	if rep := wsCall(5, "Input.typeText", map[string]any{"testId": "ws-input", "text": "hello ws"}); rep.Error != nil {
		t.Fatalf("Input.typeText WS error: %+v", rep.Error)
	}
	if rep := wsCall(6, "UI.press", map[string]any{"testId": "ws-go"}); rep.Error != nil {
		t.Fatalf("UI.press WS error: %+v", rep.Error)
	}
	mu.Lock()
	gotPressed := pressedOK
	mu.Unlock()
	if !gotPressed {
		t.Fatalf("expected WS UI.press to trigger ws-go OnClick")
	}

	// 4f. Malformed JSON frame returns JSON-RPC 2.0 parse error (-32700) without dropping the socket.
	if err := wsConn.WriteText(ctx, "{not-valid-json"); err != nil {
		t.Fatalf("write malformed frame: %v", err)
	}
	var errRep rpcReply
	if err := wsConn.ReadJSON(ctx, &errRep); err != nil {
		t.Fatalf("read parse-error frame: %v", err)
	}
	if errRep.Error == nil || errRep.Error.Code != vdpproto.VdpErrParseError {
		t.Fatalf("expected -32700 parse error, got %+v", errRep)
	}

	// 5. Verify /vdp WS alias with Authorization: Bearer header also upgrades cleanly.
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+gate.Token())
	wsAlias, _, err := kitnet.DialWS(ctx, "ws://"+addr+"/vdp", &kitnet.WSDialOptions{Headers: hdr})
	if err != nil {
		t.Fatalf("DialWS /vdp alias with Bearer: %v", err)
	}
	_ = wsAlias.CloseNormal("done")
}

func TestVDPContractVV081(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.OpeningVisible = false

	home := t.TempDir()
	gate := vdp.NewGate(sh, home, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	addr, err := gate.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start VDP gate: %v", err)
	}
	defer func() { _ = gate.Close(context.Background()) }()

	// 1. Server.slice rejects unknown/misspelled/empty slice names instead of falling back to Board.
	for _, badSlice := range []string{"", "bard", "nonexistent"} {
		resp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandServerSlice), map[string]any{"name": badSlice})
		if resp.OK {
			t.Fatalf("Server.slice(%q) must fail, got OK with result=%s", badSlice, string(resp.Result))
		}
		if resp.ErrorCode != vdpproto.VdpErrInvalidParams || resp.ErrObj == nil || resp.ErrObj.Code != vdpproto.VdpErrInvalidParams {
			t.Fatalf("Server.slice(%q) expected VdpErrInvalidParams (%d), got %+v", badSlice, vdpproto.VdpErrInvalidParams, resp)
		}
		for _, valid := range []string{"board", "sessions", "collab", "inbox", "ops", "farm"} {
			if !strings.Contains(resp.Error, valid) {
				t.Fatalf("Server.slice(%q) error %q should list valid slice %q", badSlice, resp.Error, valid)
			}
		}
	}
	for _, validSlice := range []string{"board", "sessions", "collab", "inbox", "ops", "farm"} {
		resp := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandServerSlice), map[string]any{"name": validSlice})
		if !resp.OK {
			t.Fatalf("Server.slice(%q) failed: %+v", validSlice, resp)
		}
	}

	// 2. HTTP POST /vdp invalid JSON returns HTTP 400 + application/json + structured VdpParseError (-32700).
	reqBadJSON, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/vdp", bytes.NewBufferString("{not-valid-json"))
	if err != nil {
		t.Fatalf("build bad JSON request: %v", err)
	}
	reqBadJSON.Header.Set("Authorization", "Bearer "+gate.Token())
	reqBadJSON.Header.Set("Content-Type", "application/json")
	httpBadResp, err := http.DefaultClient.Do(reqBadJSON)
	if err != nil {
		t.Fatalf("POST /vdp bad JSON: %v", err)
	}
	defer httpBadResp.Body.Close()
	if httpBadResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400 for invalid JSON, got %d", httpBadResp.StatusCode)
	}
	if ct := httpBadResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("expected Content-Type application/json for invalid JSON, got %q", ct)
	}
	var badCmdResp vdp.CommandResponse
	if err := json.NewDecoder(httpBadResp.Body).Decode(&badCmdResp); err != nil {
		t.Fatalf("decode bad JSON response: %v", err)
	}
	if badCmdResp.OK || badCmdResp.ErrorCode != vdpproto.VdpErrParseError || badCmdResp.ErrObj == nil || badCmdResp.ErrObj.Code != vdpproto.VdpErrParseError {
		t.Fatalf("expected structured VdpErrParseError (-32700), got %+v", badCmdResp)
	}

	// 3. HTTP POST /vdp vs WS /devtools error envelope parity (numeric codes match).
	wsConn, _, err := kitnet.DialWS(ctx, "ws://"+addr+"/devtools?token="+gate.Token(), &kitnet.WSDialOptions{ReadLimit: 16 << 20})
	if err != nil {
		t.Fatalf("DialWS /devtools: %v", err)
	}
	defer func() { _ = wsConn.CloseNormal("done") }()

	type wsReply struct {
		JSONRPC string             `json:"jsonrpc"`
		ID      json.RawMessage    `json:"id"`
		Result  json.RawMessage    `json:"result"`
		Error   *vdpproto.VdpError `json:"error"`
	}
	wsCall := func(id int, method string, params any) wsReply {
		t.Helper()
		if err := wsConn.WriteJSON(ctx, map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  method,
			"params":  params,
		}); err != nil {
			t.Fatalf("ws write %s: %v", method, err)
		}
		var rep wsReply
		if err := wsConn.ReadJSON(ctx, &rep); err != nil {
			t.Fatalf("ws read %s: %v", method, err)
		}
		return rep
	}

	parityCases := []struct {
		name     string
		method   string
		params   any
		wantCode int32
	}{
		{
			name:     "unknown slice",
			method:   string(vdpproto.VdpCommandServerSlice),
			params:   map[string]any{"name": "bogus"},
			wantCode: vdpproto.VdpErrInvalidParams,
		},
		{
			name:     "unknown method",
			method:   "Shell.doesNotExist",
			params:   map[string]any{},
			wantCode: vdpproto.VdpErrMethodNotFound,
		},
		{
			name:     "UI.highlight not supported",
			method:   string(vdpproto.VdpCommandUiHighlight),
			params:   map[string]any{"testId": "any"},
			wantCode: vdpproto.VdpErrMethodNotFound,
		},
		{
			name:     "UI.setInspectorMode not supported",
			method:   string(vdpproto.VdpCommandUiSetInspectorMode),
			params:   map[string]any{"enabled": true},
			wantCode: vdpproto.VdpErrMethodNotFound,
		},
	}
	for i, tc := range parityCases {
		httpResp := postVDP(t, addr, gate.Token(), tc.method, tc.params)
		wsResp := wsCall(100+i, tc.method, tc.params)
		if httpResp.OK {
			t.Fatalf("%s: expected HTTP OK=false", tc.name)
		}
		if httpResp.ErrObj == nil || httpResp.ErrorCode != tc.wantCode || httpResp.ErrObj.Code != tc.wantCode {
			t.Fatalf("%s: HTTP error code mismatch: got %+v, want %d", tc.name, httpResp, tc.wantCode)
		}
		if wsResp.Error == nil || wsResp.Error.Code != tc.wantCode {
			t.Fatalf("%s: WS error code mismatch: got %+v, want %d", tc.name, wsResp, tc.wantCode)
		}
		if httpResp.ErrObj.Code != wsResp.Error.Code || httpResp.ErrObj.Message != wsResp.Error.Message {
			t.Fatalf("%s: HTTP vs WS error mismatch: http=%+v ws=%+v", tc.name, httpResp.ErrObj, wsResp.Error)
		}
	}

	// 4. parseVDPKeyChord maps Cmd, Command, and Mod consistently to myui.Cmd.
	for _, spec := range []string{"Cmd+K", "Command+K", "Mod+K", "cmd+k", "mod+k"} {
		mods, key, ok := vdp.ParseVDPKeyChord(spec)
		if !ok || mods != myui.Cmd || key != myui.KeyK {
			t.Fatalf("ParseVDPKeyChord(%q) = (mods=%v, key=%v, ok=%v), want (Cmd=%v, KeyK=%v, true)", spec, mods, key, ok, myui.Cmd, myui.KeyK)
		}
	}
	for _, spec := range []string{"Super+K", "Meta+K"} {
		mods, key, ok := vdp.ParseVDPKeyChord(spec)
		if !ok || mods != myui.Super || key != myui.KeyK {
			t.Fatalf("ParseVDPKeyChord(%q) = (mods=%v, key=%v, ok=%v), want (Super=%v, KeyK=%v, true)", spec, mods, key, ok, myui.Super, myui.KeyK)
		}
	}
}
