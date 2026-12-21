package desktop

import (
	"sync/atomic"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestThreeTrackAllSevenWorkTrunksNeverPolluteShellRev(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)

	var siblingSplitRenders atomic.Int32
	sh.RenderSplitPane = func(s *Shell) {
		myui.Dynamic(func() {
			_ = s.Store.Rev.Get()
			siblingSplitRenders.Add(1)
		})
	}
	sh.ToggleSplitPane()

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	assertNoShellRevPollution := func(stage string, fn func()) {
		t.Helper()
		revBefore := sh.Store.Rev.Peek()
		splitBefore := siblingSplitRenders.Load()
		fn()
		tester.Frame()
		if got := sh.Store.Rev.Peek(); got != revBefore {
			t.Fatalf("%s: page-local state mutation polluted Shell.Rev (%d -> %d)", stage, revBefore, got)
		}
		if got := siblingSplitRenders.Load(); got != splitBefore {
			t.Fatalf("%s: page-local state mutation triggered sibling split-pane rebuild (%d -> %d)", stage, splitBefore, got)
		}
	}

	// 1. /inbox: Track 1 Filter signal & Track 2 keyboard J/K triage.
	sh.Navigate(string(state.RouteInbox))
	tester.Frame()
	assertNoShellRevPollution("inbox", func() {
		wb.Inbox.Filter.Set("mentions")
		_ = wb.Inbox.HandleKeyInput(sh.App, "j")
		_ = wb.Inbox.HandleKeyInput(sh.App, "r")
	})

	// 2. /channels: Track 1 createOpenSig + channel tab/filter switches.
	sh.Navigate(string(state.RouteChannels))
	tester.Frame()
	assertNoShellRevPollution("channels", func() {
		if err := tester.Click("channel-new-toggle"); err != nil {
			t.Fatalf("click channel-new-toggle: %v", err)
		}
		if err := tester.Click("channel-tab-issues"); err != nil {
			t.Fatalf("click channel-tab-issues: %v", err)
		}
	})

	// 3. /board: Track 1 create bar + Track 2 Kanban drag FSM transitions.
	sh.Navigate(string(state.RouteBoard))
	tester.Frame()
	assertNoShellRevPollution("board", func() {
		_ = wb.Board.HandleBoardKeyInput(sh.App, "c")
		if !wb.Board.CreateOpen() {
			t.Fatal("expected Board CreateOpen()=true after 'c'")
		}
		_ = wb.Board.HandleBoardKeyInput(sh.App, "Escape")
		wb.Board.BeginIssueDrag(sh.App, "iss-1", protocol.IssueStatusTodo)
		wb.Board.HoverIssueDrag(sh.App, protocol.IssueStatusInProgress)
		wb.Board.CancelIssueDrag(sh.App)
	})

	// 4. /projects: Track 1 MountOpenSig, ModelMenuSig, TelemetryOpenSig.
	sh.Navigate(string(state.RouteProjects))
	tester.Frame()
	assertNoShellRevPollution("projects", func() {
		wb.Projects.MountOpenSig.Set(true)
		wb.Projects.ModelMenuSig.Set(true)
		wb.Projects.TelemetryOpenSig.Set(true)
	})

	// 5. /notes: Single-source Track 1 popovers + Track 2 block/doc bumps.
	sh.Navigate(string(state.RouteNotes))
	tester.Frame()
	tester.Frame() // Apply the sidebar layout selected from the measured split width.
	assertNoShellRevPollution("notes", func() {
		// Split view leaves space for just one side panel. Reveal the page tree first.
		if err := tester.Click("notes-expand-sidebar"); err != nil {
			t.Fatalf("expand page tree in split view: %v", err)
		}
		tester.Frame()
		if err := tester.Click("notes-new-note"); err != nil {
			t.Fatalf("click notes-new-note: %v", err)
		}
		wb.Notes.BumpDoc(sh.App)
	})

	// 6. /farm: Track 3 retained 3D stage + Track 1 ShopOpen + Track 2 HUD presets.
	sh.Navigate(string(state.RouteFarm))
	tester.Frame()
	if _, ok := tester.Find("farm-view"); !ok {
		t.Fatal("expected retained farm-view stage mounted")
	}
	assertNoShellRevPollution("farm", func() {
		if err := tester.Click("farm-view-village"); err != nil {
			t.Fatalf("click farm-view-village: %v", err)
		}
		if err := tester.Click("Rain"); err != nil {
			t.Fatalf("click Rain: %v", err)
		}
		wb.Farm.ShopOpen.Set(true)
		stub.mu.Lock()
		stub.bundle.Farm.Seq++
		stub.mu.Unlock()
		sh.BumpSlice(protocol.SliceMaskFarm)
	})
	if _, ok := tester.Find("farm-shop-overlay"); !ok {
		t.Fatal("expected farm-shop-overlay visible when ShopOpen=true")
	}
}
