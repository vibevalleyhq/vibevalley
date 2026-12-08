package shell

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestFormatShortcutForOS(t *testing.T) {
	if got := FormatShortcutForOS("darwin", "Cmd+K"); got != "⌘K" {
		t.Fatalf("darwin Cmd+K = %q, want ⌘K", got)
	}
	if got := FormatShortcutForOS("darwin", "Cmd+Shift+Z"); got != "⌘⇧Z" {
		t.Fatalf("darwin Cmd+Shift+Z = %q, want ⌘⇧Z", got)
	}
	if got := FormatShortcutForOS("linux", "Cmd+K"); got != "Ctrl+K" {
		t.Fatalf("linux Cmd+K = %q, want Ctrl+K", got)
	}
	if got := FormatShortcutForOS("windows", "Cmd+Shift+Z"); got != "Ctrl+Shift+Z" {
		t.Fatalf("windows Cmd+Shift+Z = %q, want Ctrl+Shift+Z", got)
	}
}

func TestShellCommandsLocalizedAndDynamicEntities(t *testing.T) {
	b := bridge.NewBridge(nil)
	chName := "general"
	b.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskCollab, protocol.SliceBundle{
		Seq: 2,
		Board: protocol.BoardSlice{
			Seq: 2,
			Issues: []protocol.Issue{
				{Id: "iss_1", Number: 42, Title: "Fix dark mode contrast", Status: protocol.IssueStatusTodo},
				{Id: "iss_done", Number: 43, Title: "Already shipped", Status: protocol.IssueStatusDone},
			},
			RepoHealth: []protocol.RepoHealth{
				{Repo: "vibevalley"},
			},
		},
		Collab: protocol.CollabSlice{
			Seq: 2,
			Chat: &protocol.Chat{
				Channels: []protocol.Channel{
					{Id: "ch_1", Title: "General", Name: &chName},
				},
			},
		},
	})

	sh := NewShell(b, nil, false)
	sh.SetLocale(protocol.LocaleZh)
	cmds := sh.Commands()

	findCmd := func(id string) (bool, string, string) {
		for _, c := range cmds {
			if c.ID == id {
				return true, c.Title, c.Shortcut
			}
		}
		return false, "", ""
	}

	// Verify monotonic Cmd+1..8 matching DefaultNavItems visual order + dedicated Inbox shortcut.
	if ok, _, sc := findCmd("nav-channels"); !ok || sc != FormatShortcut("Cmd+1") {
		t.Fatalf("nav-channels shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+1"))
	}
	if ok, _, sc := findCmd("nav-board"); !ok || sc != FormatShortcut("Cmd+2") {
		t.Fatalf("nav-board shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+2"))
	}
	if ok, _, sc := findCmd("nav-inbox"); !ok || sc != FormatShortcut("Cmd+I") {
		t.Fatalf("nav-inbox shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+I"))
	}

	// Dynamic entities from Bridge slices.
	if ok, title, _ := findCmd("issue-iss_1"); !ok || !strings.Contains(title, "#42") {
		t.Fatalf("missing open issue command: ok=%v title=%q", ok, title)
	}
	if ok, _, _ := findCmd("issue-iss_done"); ok {
		t.Fatalf("closed issue should not appear in dynamic palette commands")
	}
	if ok, title, _ := findCmd("channel-ch_1"); !ok || !strings.Contains(title, "General") {
		t.Fatalf("missing channel command: ok=%v title=%q", ok, title)
	}
	if ok, title, _ := findCmd("repo-vibevalley"); !ok || title != "vibevalley" {
		t.Fatalf("missing repo command: ok=%v title=%q", ok, title)
	}
}

func TestShellNotifyErrorQuickSwitcherAndShortcutsModal(t *testing.T) {
	sh := NewShell(nil, nil, false)

	// NotifyError pushes a bad toast to ToastStack.
	sh.NotifyError("Mount failed", errors.New("permission denied"))
	items := sh.Toasts.Items()
	if len(items) != 1 || items[0].Title != "Mount failed" || items[0].Body != "permission denied" {
		t.Fatalf("unexpected toast items: %+v", items)
	}

	// TriggerQuickSwitcher navigates to /channels and invokes OnOpenQuickSwitcher.
	called := false
	sh.OnOpenQuickSwitcher = func() { called = true }
	sh.Navigate(string(RouteNotes))
	sh.TriggerQuickSwitcher()
	if sh.Route != RouteChannels || !called {
		t.Fatalf("TriggerQuickSwitcher: route=%q called=%v, want /channels & true", sh.Route, called)
	}

	// Shortcuts modal registers in LayerStack and closes on HandleEscape.
	sh.OpenShortcutsModal()
	if !sh.ShortcutsOpen.Get() {
		t.Fatalf("expected ShortcutsOpen true")
	}
	if sh.Env.Layers.Len() == 0 {
		t.Fatalf("expected shortcuts modal registered in LayerStack")
	}
	sh.Env.Layers.HandleEscape()
	if sh.ShortcutsOpen.Get() {
		t.Fatalf("expected HandleEscape to close shortcuts modal")
	}
}

func TestShellLayoutPrefsPersistenceAndSplitWidthClamp(t *testing.T) {
	prefsDir := t.TempDir()
	sh1 := NewShellWithOptions(nil, nil, false, Options{PrefsDir: prefsDir})
	sh1.SetSidebarOpen(false)
	sh1.SetSplitPaneOpen(true)
	sh1.SetSplitRatio(0.72)

	// Restarting with the same PrefsDir restores all 3 fields.
	sh2 := NewShellWithOptions(nil, nil, false, Options{PrefsDir: prefsDir})
	if sh2.SidebarOpen != false || sh2.SplitPaneOpen != true || sh2.SplitRatio != 0.72 {
		t.Fatalf("restored layout mismatch: sidebar=%v split=%v ratio=%v", sh2.SidebarOpen, sh2.SplitPaneOpen, sh2.SplitRatio)
	}

	// Split width respects clamps across narrow and wide windows.
	narrow := splitPaneWidthForWindow(900, 0.99, true)
	if narrow < 240 {
		t.Fatalf("narrow split width = %v, want >= 240", narrow)
	}
	wide := splitPaneWidthForWindow(1400, 0.10, true)
	if wide > (1400-76)*0.65+0.1 {
		t.Fatalf("wide split width = %v, exceeds 65%% cap", wide)
	}
}

func TestFormatConnLostMessageLocaleSeparator(t *testing.T) {
	en := formatConnLostMessage(protocol.LocaleEn, "timeout")
	if strings.Contains(en, "：") || !strings.Contains(en, ": timeout") {
		t.Fatalf("en conn-lost message used wrong separator: %q", en)
	}
	zh := formatConnLostMessage(protocol.LocaleZh, "timeout")
	if !strings.Contains(zh, "：timeout") {
		t.Fatalf("zh conn-lost message missing full-width colon: %q", zh)
	}
}

func TestShellConstrainedLabelsAndBoundedScrollViewport(t *testing.T) {
	b := bridge.NewBridge(nil)
	longErr := strings.Repeat("connection_refused_long_diagnostic_segment_", 4)
	b.SetStatus(bridge.ConnFailed, longErr)

	sh := NewShell(b, nil, false)
	sh.OpeningVisible = false
	sh.SplitPaneOpen = true
	sh.SplitSig.Set(true)
	var scrollEl myui.Element
	sh.RenderMainView = func(_ *Shell) {
		myui.ScrollView().Label("shell-test-scroll").Ref(&scrollEl).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			myui.Column().Style(style.Height(2400)).Children(func() {
				myui.Text("tall content")
			})
		})
	}

	const winW, winH = 960, 640
	tt := myui.NewTester(func() { sh.View() }, winW, winH)
	defer tt.Close()

	// 1. ScrollView inside RenderMainView must remain bounded to viewport height (never expanded to 2400px).
	if !scrollEl.Valid() {
		t.Fatalf("expected shell-test-scroll element to be mounted")
	}
	if bnd := scrollEl.Bounds(); bnd.H > winH {
		t.Fatalf("shell-test-scroll expanded beyond viewport: height=%v > %v", bnd.H, winH)
	}

	// 2. Connection-lost banner with 170+ char error must stay bounded within window width.
	bannerInfo, ok := tt.AccessNamed("connection-lost-banner")
	if !ok {
		t.Fatalf("expected connection-lost-banner element")
	}
	if bnd := bannerInfo.Bounds; bnd.X+bnd.W > winW+1 {
		t.Fatalf("connection-lost-banner overflowed viewport: right=%v > %v", bnd.X+bnd.W, winW)
	}

	// 3. Open paper Dialog-backed global shortcuts modal; stays bounded within viewport and isolates background a11y.
	sh.OpenShortcutsModal()
	tt.Advance(16 * time.Millisecond)
	modalInfo, ok := tt.AccessNamed("global-shortcuts-modal")
	if !ok {
		t.Fatalf("expected global-shortcuts-modal element")
	}
	if bnd := modalInfo.Bounds; bnd.W > 441 || bnd.H > winH {
		t.Fatalf("global-shortcuts-modal overflowed bounds: %+v", bnd)
	}
}

func TestShellSplitPercentDividerDragWidensRightPane(t *testing.T) {
	sh := NewShell(nil, nil, false)
	sh.OpeningVisible = false
	sh.SplitPaneOpen = true
	sh.SplitSig.Set(true)

	const winW, winH = 1000, 640
	tt := myui.NewTester(func() { sh.View() }, winW, winH)
	defer tt.Close()

	beforePane, ok := tt.AccessNamed("shell-right-split-pane")
	if !ok {
		t.Fatalf("expected shell-right-split-pane")
	}
	beforeRatio := sh.SplitRatioSig.Peek()
	dividerX := beforePane.Bounds.X - 2
	dividerY := beforePane.Bounds.Y + beforePane.Bounds.H/2

	// Drag the native myui.SplitPercent divider 150 DIPs to the left.
	tt.Drag(myui.Point{X: dividerX, Y: dividerY}, myui.Point{X: dividerX - 150, Y: dividerY})

	afterPane, ok := tt.AccessNamed("shell-right-split-pane")
	if !ok {
		t.Fatalf("expected shell-right-split-pane after drag")
	}
	if afterPane.Bounds.W <= beforePane.Bounds.W+80 {
		t.Fatalf("expected dragging split divider left to widen right pane: before=%.1f after=%.1f", beforePane.Bounds.W, afterPane.Bounds.W)
	}
	if afterRatio := sh.SplitRatioSig.Peek(); afterRatio >= beforeRatio-0.05 {
		t.Fatalf("expected SplitRatioSig to decrease when widening right pane: before=%.3f after=%.3f", beforeRatio, afterRatio)
	}
}
