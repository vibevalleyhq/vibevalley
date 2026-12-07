package shell_test

import (
	"context"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestShellOpeningToWorkbenchNavigationAndShortcuts(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := shell.NewShell(b, platform.NewHost(), true)

	tester := myui.NewTester(sh.View, 1024, 680)
	tester.Frame()
	if !sh.OpeningVisible {
		t.Fatalf("expected OpeningVisible=true while booting")
	}

	b.SetStatus(bridge.ConnReady, "")
	sh.Bump()
	tester.Frame()
	if sh.OpeningVisible {
		t.Fatalf("expected OpeningVisible=false once bridge is ready")
	}

	if err := tester.Click("Notes"); err != nil {
		t.Fatalf("click Notes rail button: %v", err)
	}
	if sh.Route != shell.RouteNotes {
		t.Fatalf("expected RouteNotes, got %s", sh.Route)
	}

	sh.ToggleCommandPalette()
	tester.Frame()
	if !sh.PaletteState.Open.Get() || sh.Env.Layers.Len() != 1 {
		t.Fatalf("expected command palette open in LayerStack")
	}
	if !sh.Env.Layers.HandleEscape() || sh.PaletteState.Open.Get() {
		t.Fatalf("expected Escape to dismiss command palette")
	}
}

func TestDispatchHostOpCoversAll55Ops(t *testing.T) {
	sh := shell.NewShell(bridge.NewBridge(nil), platform.NewHost(), false)
	ctx := context.Background()

	res, err := sh.DispatchHostOp(ctx, protocol.HostOp{
		Op:     protocol.HostOpSha256,
		Sha256: &protocol.HostSha256Payload{Text: "hello"},
	})
	if err != nil || !res.OK {
		t.Fatalf("host.sha256 failed: %+v err=%v", res, err)
	}

	callID := "call-1"
	res, err = sh.DispatchHostOp(ctx, protocol.HostOp{
		Op:        protocol.HostOpVoiceStart,
		IdPayload: &protocol.HostIdPayload{ID: &callID},
	})
	if err != nil || !res.OK || !sh.Voice.Snapshot().Active {
		t.Fatalf("host.voiceStart failed: %+v err=%v", res, err)
	}

	skipDialog := map[protocol.HostOpName]bool{
		protocol.HostOpPickFile:      true,
		protocol.HostOpPickFolder:    true,
		protocol.HostOpSaveFile:      true,
		protocol.HostOpReadFile:      true,
		protocol.HostOpAppletInstall: true,
		protocol.HostOpAppletOpen:    true,
	}
	for _, ep := range protocol.HostEndpoints {
		name := protocol.HostOpName(ep.Op)
		if skipDialog[name] {
			continue
		}
		_, err := sh.DispatchHostOp(ctx, protocol.HostOp{Op: name})
		if err != nil {
			t.Fatalf("DispatchHostOp(%s) returned error: %v", name, err)
		}
	}
}
