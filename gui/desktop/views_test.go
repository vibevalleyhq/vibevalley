package desktop_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func newTestWorkbench(t *testing.T) (*shell.Shell, *desktop.Workbench, *myui.Tester) {
	t.Helper()
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	cwd := "/workspace/vibevalley"
	b.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Board: protocol.BoardSlice{
			Seq: 3,
			Issues: []protocol.Issue{
				{Id: "iss-1", Number: 42, Title: "Ship native MyGo workbench", Status: protocol.IssueStatus("queued")},
			},
			BoardSummary: protocol.BoardSummary{RunningSlots: 1, MaxRunning: 4},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 5,
			Sessions: []protocol.SessionView{
				{
					Id:        "sess-1",
					Name:      "mygo-ui-spike",
					Runtime:   "codex",
					Brief:     "Building native desktop views for #42 with [[note:n1|Architecture]]",
					Cwd:       &cwd,
					Runs:      3,
					Phase:     protocol.PhaseView{Tag: protocol.PhaseKindWorking},
					PhaseText: "Editing views",
				},
			},
			Machines: []protocol.Machine{
				{Id: "m-local", Name: "MacBook-Pro", Here: true, Online: true},
			},
		},
		Farm: protocol.FarmFrame{
			Seq: 2,
			View: protocol.FarmView{
				Level: protocol.FarmLevel{Level: 3, Xp: 40, Need: 100},
			},
			Progress: &protocol.Progress{
				Coins:  250,
				Streak: 7,
			},
		},
	})
	sh := shell.NewShell(b, platform.NewHost(), true)
	sh.DebugEnabled = true
	wb := desktop.NewWorkbench()
	wb.Bind(sh)
	tester := myui.NewTester(sh.View, 1280, 760)
	return sh, wb, tester
}

func TestSessionsFarmSettingsDevToolsAndSplitPane(t *testing.T) {
	sh, wb, tester := newTestWorkbench(t)

	// 1. Sessions: Trajectory -> Terminal -> Files -> Diff Review + Split Pane
	sh.Navigate(string(shell.RouteSessions))
	tester.Frame()
	for _, tabBtn := range []string{"Terminal", "Files", "Diff Review", "Trajectory"} {
		if err := tester.Click(tabBtn); err != nil {
			t.Fatalf("click sessions tab %q: %v", tabBtn, err)
		}
		tester.Frame()
	}
	sh.SplitPaneOpen = true
	sh.Bump()
	tester.Frame()
	if err := tester.Click("Viewer"); err != nil {
		t.Fatalf("click split pane Viewer toggle: %v", err)
	}
	tester.Frame()
	sh.SplitPaneOpen = false
	sh.Bump()

	// 2. Pixelcore Jiangnan Farm with deterministic VDP diorama clock
	sh.Navigate(string(shell.RouteFarm))
	clock := int64(12000)
	sh.DioramaClockMS = &clock
	sh.Bump()
	tester.Frame()
	if err := tester.Click("Dusk"); err != nil {
		t.Fatalf("click Dusk sky toggle: %v", err)
	}
	if err := tester.Click(locales.FarmShop()); err != nil {
		t.Fatalf("click Farm shop: %v", err)
	}
	tester.Frame()

	// 3. Settings: General, 13 Providers, Remote Pairing, Updates
	sh.Navigate(string(shell.RouteSettings))
	tester.Frame()
	if len(wb.Settings.ProviderConfigs) != 13 {
		t.Fatalf("expected 13 provider configs, got %d", len(wb.Settings.ProviderConfigs))
	}
	for _, tabBtn := range []string{"Providers (13)", "Remote Pairing", "Updates", "General"} {
		if err := tester.Click(tabBtn); err != nil {
			t.Fatalf("click settings tab %q: %v", tabBtn, err)
		}
		tester.Frame()
	}
	sh.Navigate("/settings/remote")
	tester.Frame()
	if err := tester.Click("remote-toggle"); err != nil {
		t.Fatalf("click remote-toggle: %v", err)
	}
	tester.Frame()
	if tester.HasText("关闭远程访问") || tester.HasText("Disable remote access") {
		t.Fatal("a disconnected desktop must not report remote access as enabled")
	}

	// 4. DevTools: all 5 inspector tabs
	sh.Navigate(string(shell.RouteDevTools))
	tester.Frame()
	for _, tabBtn := range []string{"LayerStack", "LayoutCache", "VDP Gates", "Optimistic Queue", "6 Slices"} {
		if err := tester.Click(tabBtn); err != nil {
			t.Fatalf("click devtools tab %q: %v", tabBtn, err)
		}
		tester.Frame()
	}
}
