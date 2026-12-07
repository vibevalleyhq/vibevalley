package vdp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/vdp"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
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

	// Exhaustive test over ALL 36 protocol.VdpCommandMethodNames!
	if len(protocol.VdpCommandMethodNames) != 36 {
		t.Fatalf("expected 36 VDP methods, got %d", len(protocol.VdpCommandMethodNames))
	}
	for _, method := range protocol.VdpCommandMethodNames {
		r := gate.Dispatch(ctx, vdp.CommandRequest{ID: method, Method: method})
		if !r.OK {
			t.Fatalf("VDP method %q failed: %s", method, r.Error)
		}
	}
}
