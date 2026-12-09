package vdp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVdpEndpointInfoRedactionAndVersionProjection(t *testing.T) {
	info := VdpEndpointInfo{
		ProtocolVersion:  VdpProtocolVersion,
		Pid:              4242,
		Channel:          "dev",
		AppVersion:       "0.9.0",
		Home:             "/tmp/vv",
		Port:             9222,
		HttpUrl:          "http://127.0.0.1:9222",
		AutomationSocket: "/tmp/vv-auto.sock",
		Token:            "super_secret_token_xyz",
		StartedAt:        1700000000000,
	}

	if strings.Contains(info.String(), info.Token) {
		t.Fatalf("String() leaked token: %s", info.String())
	}
	if strings.Contains(info.GoString(), info.Token) {
		t.Fatalf("GoString() leaked token: %s", info.GoString())
	}
	if strings.Contains(info.LogValue().String(), info.Token) {
		t.Fatalf("LogValue() leaked token: %s", info.LogValue().String())
	}

	ver := info.VersionInfo()
	b, err := json.Marshal(ver)
	if err != nil {
		t.Fatalf("marshal VersionInfo: %v", err)
	}
	if strings.Contains(string(b), info.Token) {
		t.Fatalf("VersionInfo JSON leaked token: %s", b)
	}
	if ver.AutomationSocket != "/tmp/vv-auto.sock" {
		t.Fatalf("expected AutomationSocket preserved, got %+v", ver)
	}
}

func TestVdpCommandRoundTripAll11ConvergedMethods(t *testing.T) {
	if len(VdpCommandMethodNames) != 11 {
		t.Fatalf("expected 11 converged VDP commands, got %d", len(VdpCommandMethodNames))
	}

	dark := true
	enter := false
	secs := 42.5
	termID := "term-1"
	rawParams := json.RawMessage(`{"limit":5}`)

	samples := []VdpCommand{
		{Kind: VdpCommandShellGetState},
		{Kind: VdpCommandShellNavigate, ShellNavigate: &VdpShellNavigateParams{Route: "/projects"}},
		{Kind: VdpCommandShellSetTheme, ShellSetTheme: &VdpShellSetThemeParams{Dark: &dark}},
		{Kind: VdpCommandShellGetTerminalGrid, ShellGetTerminalGrid: &VdpShellGetTerminalGridParams{TerminalId: &termID}},
		{Kind: VdpCommandShellSendTerminalInput, ShellSendTerminalInput: &VdpShellSendTerminalInputParams{Text: "ls", Enter: &enter}},
		{Kind: VdpCommandShellGetUpdateState},
		{Kind: VdpCommandShellSetDioramaClock, ShellSetDioramaClock: &VdpShellSetDioramaClockParams{Seconds: &secs}},
		{Kind: VdpCommandShellQuit},
		{Kind: VdpCommandPageGetMetrics},
		{Kind: VdpCommandServerSlice, ServerSlice: &VdpServerSliceParams{Name: "board"}},
		{Kind: VdpCommandServerInvoke, ServerInvoke: &VdpServerInvokeParams{Method: "issue.list", Params: &rawParams}},
	}

	seen := map[string]bool{}
	for i, cmd := range samples {
		seen[cmd.Method()] = true
		req, err := VdpRequestFromCommand(uint64(i+1), cmd)
		if err != nil {
			t.Fatalf("VdpRequestFromCommand(%s): %v", cmd.Method(), err)
		}
		decoded, vdpErr := req.DecodeCommand()
		if vdpErr != nil {
			t.Fatalf("DecodeCommand(%s): %v", cmd.Method(), vdpErr)
		}
		if decoded.Kind != cmd.Kind {
			t.Fatalf("round-trip kind mismatch: got %q want %q", decoded.Kind, cmd.Kind)
		}
	}
	for _, name := range VdpCommandMethodNames {
		if !seen[name] {
			t.Fatalf("missing round-trip test for %q", name)
		}
	}
}

func TestVdpRemovedAndInvalidCommandsReturnStructuredErrors(t *testing.T) {
	for _, removed := range []string{"UI.query", "UI.getTree", "Input.typeText", "Page.captureScreenshot", "Target.list", "Log.enable"} {
		if _, err := VdpCommandFromWire(removed, nil); err == nil || err.Code != VdpErrMethodNotFound {
			t.Fatalf("expected VdpErrMethodNotFound for removed method %q, got %+v", removed, err)
		}
	}
	if _, err := VdpCommandFromWire(string(VdpCommandShellNavigate), json.RawMessage(`{}`)); err == nil || err.Code != VdpErrInvalidParams {
		t.Fatalf("expected VdpErrInvalidParams for missing route, got %+v", err)
	}
	if _, err := VdpCommandFromWire(string(VdpCommandServerSlice), json.RawMessage(`{"name":"board","extra":1}`)); err == nil || err.Code != VdpErrInvalidParams {
		t.Fatalf("expected VdpErrInvalidParams for unknown field, got %+v", err)
	}
}
