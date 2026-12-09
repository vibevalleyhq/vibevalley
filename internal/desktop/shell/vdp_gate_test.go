package shell_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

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

func TestVDPGateAuthAll11ConvergedCommandsAndAutomationSocketDiscovery(t *testing.T) {
	t.Setenv("MYGO_AUTOMATION", "/tmp/vv-test-auto.sock")

	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), true)

	home := t.TempDir()
	gate := vdp.NewGate(sh, home)
	ctx := context.Background()
	addr, err := gate.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start VDP gate: %v", err)
	}
	defer func() { _ = gate.Close(ctx) }()

	// Verify 0600 debug.json discovery propagates MYGO_AUTOMATION socket.
	info, ok := env.ReadDebugEndpoint(home)
	if !ok || info.Token != gate.Token() || info.Port == 0 || info.AutomationSocket != "/tmp/vv-test-auto.sock" {
		t.Fatalf("debug.json discovery mismatch: ok=%v info=%+v", ok, info)
	}

	// Reject unauthorized requests on both POST /vdp and GET /json/version.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/vdp", `{"id":"1","method":"Shell.getState"}`},
		{http.MethodGet, "/json/version", ""},
	} {
		req, _ := http.NewRequest(tc.method, "http://"+addr+tc.path, strings.NewReader(tc.body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("unauth %s %s: %v", tc.method, tc.path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauth %s %s, got %d", tc.method, tc.path, resp.StatusCode)
		}
	}

	// Authorized GET /json/version returns AutomationSocket and never leaks bearer token.
	verReq, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/json/version", nil)
	verReq.Header.Set("Authorization", "Bearer "+gate.Token())
	verResp, err := http.DefaultClient.Do(verReq)
	if err != nil {
		t.Fatalf("GET /json/version: %v", err)
	}
	defer verResp.Body.Close()
	var ver vdpproto.VdpVersionInfo
	if err := json.NewDecoder(verResp.Body).Decode(&ver); err != nil {
		t.Fatalf("decode /json/version: %v", err)
	}
	if ver.ProtocolVersion != vdpproto.VdpProtocolVersion || ver.AutomationSocket != "/tmp/vv-test-auto.sock" {
		t.Fatalf("unexpected /json/version payload: %+v", ver)
	}

	// Exhaustive test over ALL 11 converged vdpproto.VdpCommandMethodNames.
	if len(vdpproto.VdpCommandMethodNames) != 11 {
		t.Fatalf("expected 11 converged VDP methods, got %d", len(vdpproto.VdpCommandMethodNames))
	}
	for _, method := range vdpproto.VdpCommandMethodNames {
		req := vdp.CommandRequest{ID: method, Method: method}
		if vdpproto.VdpCommandMethod(method) == vdpproto.VdpCommandServerSlice {
			req.Params = json.RawMessage(`{"name":"board"}`)
		}
		r := gate.Dispatch(ctx, req)
		if !r.OK {
			t.Fatalf("VDP method %q failed: %s", method, r.Error)
		}
	}

	// Superseded UI/Input/Screenshot/Target/Log methods must return VdpErrMethodNotFound.
	for _, removed := range []string{
		"UI.getTree",
		"UI.query",
		"UI.press",
		"Input.typeText",
		"Page.captureScreenshot",
		"Target.list",
		"Log.enable",
	} {
		r := postVDP(t, addr, gate.Token(), removed, nil)
		if r.OK || r.ErrorCode != vdpproto.VdpErrMethodNotFound {
			t.Fatalf("expected VdpErrMethodNotFound for superseded method %q, got %+v", removed, r)
		}
	}
}

func TestVDPGateDomainHooksTerminalNavigateThemeMetricsAndSlices(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)

	var sentText string
	var sentEnter bool
	sh.SetTerminalHooks(
		func(termID string) shell.TerminalGridSnapshot {
			return shell.TerminalGridSnapshot{
				TerminalID: termID,
				Cols:       120,
				Rows:       32,
				Text:       []string{"$ echo hello", "hello"},
			}
		},
		func(text string, enter bool) error {
			sentText = text
			sentEnter = enter
			return nil
		},
	)

	gate := vdp.NewGate(sh, t.TempDir())
	ctx := context.Background()
	addr, err := gate.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = gate.Close(ctx) }()

	// Navigate & Theme
	nav := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandShellNavigate), map[string]any{"route": "/notes"})
	if !nav.OK || !strings.Contains(string(nav.Result), `"/notes"`) {
		t.Fatalf("Shell.navigate failed: %+v", nav)
	}
	theme := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandShellSetTheme), map[string]any{"dark": true})
	if !theme.OK || !strings.Contains(string(theme.Result), `"dark"`) {
		t.Fatalf("Shell.setTheme failed: %+v", theme)
	}

	// Diorama clock
	clk := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandShellSetDioramaClock), map[string]any{"seconds": 12.5})
	if !clk.OK || sh.DioramaClockMS == nil || *sh.DioramaClockMS != 12500 {
		t.Fatalf("Shell.setDioramaClock mismatch: resp=%+v clock=%v", clk, sh.DioramaClockMS)
	}

	// Terminal input & grid readback
	send := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandShellSendTerminalInput), map[string]any{"text": "echo hi", "enter": true})
	if !send.OK || sentText != "echo hi" || !sentEnter {
		t.Fatalf("Shell.sendTerminalInput failed: resp=%+v text=%q enter=%v", send, sentText, sentEnter)
	}
	grid := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandShellGetTerminalGrid), map[string]any{"terminalId": "t1"})
	if !grid.OK || !strings.Contains(string(grid.Result), `"hello"`) {
		t.Fatalf("Shell.getTerminalGrid failed: %+v", grid)
	}

	// Page.getMetrics
	metrics := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandPageGetMetrics), nil)
	if !metrics.OK || !strings.Contains(string(metrics.Result), `"/notes"`) {
		t.Fatalf("Page.getMetrics failed: %+v", metrics)
	}

	// Server.slice valid & invalid
	for _, valid := range []protocol.SliceKind{
		protocol.SliceKindBoard,
		protocol.SliceKindSessions,
		protocol.SliceKindCollab,
		protocol.SliceKindInbox,
		protocol.SliceKindOps,
		protocol.SliceKindFarm,
	} {
		r := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandServerSlice), map[string]any{"name": string(valid)})
		if !r.OK {
			t.Fatalf("Server.slice(%s) failed: %+v", valid, r)
		}
	}
	bad := postVDP(t, addr, gate.Token(), string(vdpproto.VdpCommandServerSlice), map[string]any{"name": "unknown"})
	if bad.OK || bad.ErrorCode != vdpproto.VdpErrInvalidParams {
		t.Fatalf("expected VdpErrInvalidParams for unknown slice, got %+v", bad)
	}
}
