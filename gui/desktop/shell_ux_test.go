package desktop

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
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

	// Verify monotonic Cmd+1..9 matching DefaultNavItems visual order + dedicated Inbox shortcut.
	if ok, _, sc := findCmd("nav-channels"); !ok || sc != FormatShortcut("Cmd+1") {
		t.Fatalf("nav-channels shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+1"))
	}
	if ok, _, sc := findCmd("nav-board"); !ok || sc != FormatShortcut("Cmd+2") {
		t.Fatalf("nav-board shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+2"))
	}
	if ok, _, sc := findCmd("nav-sessions"); !ok || sc != FormatShortcut("Cmd+4") {
		t.Fatalf("nav-sessions shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+4"))
	}
	if ok, _, sc := findCmd("nav-notes"); !ok || sc != FormatShortcut("Cmd+5") {
		t.Fatalf("nav-notes shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+5"))
	}
	if ok, _, sc := findCmd("nav-media"); !ok || sc != FormatShortcut("Cmd+6") {
		t.Fatalf("nav-media shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+6"))
	}
	if ok, _, sc := findCmd("nav-agents"); !ok || sc != FormatShortcut("Cmd+9") {
		t.Fatalf("nav-agents shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+9"))
	}
	if ok, _, sc := findCmd("nav-inbox"); !ok || sc != FormatShortcut("Cmd+I") {
		t.Fatalf("nav-inbox shortcut = %q (ok=%v), want %q", sc, ok, FormatShortcut("Cmd+I"))
	}

	// Dynamic entities from Bridge slices.
	if ok, title, _ := findCmd("issue-iss_1"); !ok || !strings.Contains(title, "#42") {
		t.Fatalf("missing open issue command: ok=%v title=%q", ok, title)
	}
	if ok, _, _ := findCmd("issue-iss_done"); !ok {
		t.Fatalf("closed issue should remain searchable in dynamic palette commands")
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

	// TriggerQuickSwitcher preserves the current page and invokes OnOpenQuickSwitcher.
	called := false
	sh.OnOpenQuickSwitcher = func() { called = true }
	sh.Navigate(string(state.RouteNotes))
	sh.TriggerQuickSwitcher()
	if sh.CurrentRoute() != state.RouteNotes || !called {
		t.Fatalf("TriggerQuickSwitcher: route=%q called=%v, want /notes & true", sh.CurrentRoute(), called)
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

	// Restarting with the same PrefsDir always launches with the left rail visible
	// while restoring split pane state and ratio.
	sh2 := NewShellWithOptions(nil, nil, false, Options{PrefsDir: prefsDir})
	if sh2.SidebarOpen() != true || sh2.SplitPaneOpen() != true || sh2.SplitRatio() != 0.72 {
		t.Fatalf("restored layout mismatch: sidebar=%v split=%v ratio=%v", sh2.SidebarOpen(), sh2.SplitPaneOpen(), sh2.SplitRatio())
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
	sh.SetSplitPaneOpen(true)
	var scrollEl myui.Element
	sh.RouteView = func(_ *myui.Route) {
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
	sh.SetSplitPaneOpen(true)

	const winW, winH = 1200, 640
	tt := myui.NewTester(func() { sh.View() }, winW, winH)
	defer tt.Close()

	beforePane, ok := tt.AccessNamed("shell-right-split-pane")
	if !ok {
		t.Fatalf("expected shell-right-split-pane")
	}
	beforeRatio := sh.SplitRatio()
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
	if afterRatio := sh.SplitRatio(); afterRatio >= beforeRatio-0.05 {
		t.Fatalf("expected SplitRatio to decrease when widening right pane: before=%.3f after=%.3f", beforeRatio, afterRatio)
	}
}

func TestShellNotifyUndoAndLayoutWidthPersistence(t *testing.T) {
	prefsDir := t.TempDir()
	sh1 := NewShellWithOptions(nil, nil, false, Options{PrefsDir: prefsDir})
	defer sh1.Close()

	// #030: Persist SidebarWidth, RightPaneWidth, and SplitRatio cleanly.
	sh1.SetSidebarWidth(312)
	sh1.SetRightPaneWidth(440)
	sh1.SetSplitRatio(0.58)
	sh1.SetSplitPaneOpen(true)

	sh2 := NewShellWithOptions(nil, nil, false, Options{PrefsDir: prefsDir})
	defer sh2.Close()
	if sh2.SidebarWidth() != 312 || sh2.SidebarWidthSig.Peek() != 312 {
		t.Fatalf("restored SidebarWidth = %.1f (sig=%.1f), want 312", sh2.SidebarWidth(), sh2.SidebarWidthSig.Peek())
	}
	if sh2.RightPaneWidth() != 440 || sh2.RightPaneWidthSig.Peek() != 440 {
		t.Fatalf("restored RightPaneWidth = %.1f (sig=%.1f), want 440", sh2.RightPaneWidth(), sh2.RightPaneWidthSig.Peek())
	}
	if sh2.SplitRatio() != 0.58 || sh2.SplitRatioSig.Peek() != 58 {
		t.Fatalf("restored SplitRatio = %.2f (pct=%.1f), want 0.58 / 58", sh2.SplitRatio(), sh2.SplitRatioSig.Peek())
	}

	// Step 0: NotifyUndo defaults localized label and invokes onUndo once.
	sh2.SetLocale(protocol.LocaleZh)
	undone := 0
	sh2.NotifyUndo("已删除消息", "点击撤销恢复", "", 5*time.Second, func() { undone++ })
	items := sh2.Toasts.Items()
	if len(items) != 1 || items[0].ActionLabel != "撤销" {
		t.Fatalf("unexpected NotifyUndo toast: %+v", items)
	}
	if !sh2.Toasts.TriggerAction(items[0].ID) || undone != 1 {
		t.Fatalf("expected NotifyUndo action to invoke callback once, undone=%d", undone)
	}
}

func TestShellRouteFocusRestorationAndExpandedCommands(t *testing.T) {
	sh := NewShell(nil, nil, false)
	defer sh.Close()

	// #036: Navigate Projects -> Farm -> Projects restores composer focus target.
	var restoredRoute state.RouteID
	var restoredTarget string
	sh.OnRouteFocusRestore = func(route state.RouteID, target string) {
		restoredRoute, restoredTarget = route, target
	}
	sh.Navigate(string(state.RouteProjects))
	sh.RecordRouteFocus(state.RouteProjects, "chat-composer-input")
	sh.Navigate(string(state.RouteFarm))
	if sh.FocusTargetSig.Peek() != "" {
		t.Fatalf("expected FocusTargetSig cleared on Farm route, got %q", sh.FocusTargetSig.Peek())
	}
	sh.Navigate(string(state.RouteProjects))
	if restoredRoute != state.RouteProjects || restoredTarget != "chat-composer-input" {
		t.Fatalf("expected focus restored to Projects chat-composer-input, got route=%q target=%q", restoredRoute, restoredTarget)
	}
	if sh.FocusTargetSig.Peek() != "chat-composer-input" {
		t.Fatalf("expected FocusTargetSig=chat-composer-input, got %q", sh.FocusTargetSig.Peek())
	}
	if pending, ok := sh.PendingFocusRestore(state.RouteProjects); !ok || pending != "chat-composer-input" {
		t.Fatalf("expected pending focus restore for Projects, got %q ok=%v", pending, ok)
	}
	if got := sh.ConsumeFocusRestore(state.RouteProjects); got != "chat-composer-input" {
		t.Fatalf("ConsumeFocusRestore = %q, want chat-composer-input", got)
	}

	// #037: Expanded Cmd+K workbench actions invoke registered hooks.
	var newChat, shareCard, clearOutbox, compactCtx bool
	sh.OnNewChat = func() { newChat = true }
	sh.OnCreateShareCard = func() { shareCard = true }
	sh.OnClearOutbox = func() { clearOutbox = true }
	sh.OnCompactContext = func() { compactCtx = true }

	cmds := sh.Commands()
	runByID := func(id string) {
		for _, c := range cmds {
			if c.ID == id {
				c.Action()
				return
			}
		}
		t.Fatalf("missing command %q in Shell.Commands()", id)
	}
	runByID("action-new-chat")
	runByID("action-share-card")
	runByID("action-clear-outbox")
	runByID("action-compact-context")
	runByID("action-check-updates")
	if !newChat || !shareCard || !clearOutbox || !compactCtx {
		t.Fatalf("expected all workbench command hooks invoked: new=%v share=%v outbox=%v compact=%v",
			newChat, shareCard, clearOutbox, compactCtx)
	}
}

func TestShellNavBadgesProjectsIndicatorAndRouteShortcuts(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	chName := "design"
	b.ApplyBundle(protocol.SliceMaskInbox|protocol.SliceMaskCollab|protocol.SliceMaskSessions, protocol.SliceBundle{
		Seq: 5,
		Inbox: protocol.InboxSlice{
			Seq: 5,
			Items: []protocol.InboxItem{
				{
					Id: "inb-1", Kind: protocol.InboxKindMention, Who: "Alice", Text: "Please review PR #88",
					Target: protocol.InboxTarget{Kind: protocol.InboxTargetKindChat, Chat: &protocol.InboxTargetChat{Channel: "ch-1"}},
				},
				{
					Id: "inb-2", Kind: protocol.InboxKindAsk, Who: "Builder", Text: "Approve rm -rf dist",
					Target: protocol.InboxTarget{Kind: protocol.InboxTargetKindSession, Session: &protocol.InboxTargetSession{Id: "sess-wait"}},
				},
			},
		},
		Collab: protocol.CollabSlice{
			Seq: 5,
			Chat: &protocol.Chat{
				Channels: []protocol.Channel{{Id: "ch-1", Title: "Design", Name: &chName}},
			},
			ChannelSummary: protocol.ChannelSummary{
				UnreadTotal: 3,
				UnreadUnder: map[string]int64{"ch-1": 3},
			},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 5,
			Sessions: []protocol.SessionView{
				{
					Id: "sess-work", Name: "backend-refactor",
					Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking, Working: &protocol.PhaseWorkingView{Doing: protocol.DoingView{Action: protocol.SessionActionRunCommand, Label: "go test"}}},
				},
			},
		},
	})

	sh := NewShell(b, nil, false)
	defer sh.Close()
	sh.OpeningVisible = false
	sh.Navigate(string(state.RouteBoard))

	// #009: Channels badge is Urgent with mention preview lines; Board/Inbox badge is Urgent with top-3 items.
	chBadge := sh.navBadgeForRoute(state.RouteChannels)
	if !chBadge.Urgent || chBadge.Count != 3 || len(chBadge.TooltipLines) == 0 {
		t.Fatalf("unexpected Channels badge: %+v", chBadge)
	}
	boardBadge := sh.navBadgeForRoute(state.RouteBoard)
	if !boardBadge.Urgent || boardBadge.Count != 2 || len(boardBadge.TooltipLines) != 2 {
		t.Fatalf("unexpected Board/Inbox badge: %+v", boardBadge)
	}

	// #092: Pending approval takes priority as amber badge on Projects; without approvals, working session shows subtle dot.
	projBadge := sh.navBadgeForRoute(state.RouteProjects)
	if !projBadge.AmberBadge || projBadge.Count != 1 {
		t.Fatalf("expected amber approval badge on Projects, got %+v", projBadge)
	}

	tt := myui.NewTester(sh.View, 1280, 760)
	defer tt.Close()
	tt.Frame()
	if _, ok := tt.Find("nav-projects-approval-badge"); !ok {
		t.Fatalf("expected nav-projects-approval-badge mounted on rail")
	}

	// Clear approval inbox item -> Projects falls back to subtle working dot.
	b.ApplyBundle(protocol.SliceMaskInbox, protocol.SliceBundle{Seq: 6, Inbox: protocol.InboxSlice{Seq: 6}})
	sh.BumpSlice(protocol.SliceMaskInbox)
	tt.Frame()
	if _, ok := tt.Find("nav-projects-working-dot"); !ok {
		t.Fatalf("expected nav-projects-working-dot mounted when background session is active")
	}

	// #047: Shortcuts modal puts Current Page Shortcuts at top and updates per route.
	sh.Navigate(string(state.RouteProjects))
	sh.OpenShortcutsModal()
	tt.Frame()
	curSec, ok1 := tt.Find("shortcuts-section-current-page")
	globSec, ok2 := tt.Find("shortcuts-section-global")
	if !ok1 || !ok2 {
		t.Fatalf("expected both current-page and global shortcut sections, got cur=%v glob=%v", ok1, ok2)
	}
	if curSec.Y >= globSec.Y {
		t.Fatalf("expected current-page shortcuts above global shortcuts: cur.Y=%.1f glob.Y=%.1f", curSec.Y, globSec.Y)
	}
}

func TestShellReconnectBannerCountdownAndResponsiveBreakpoints(t *testing.T) {
	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnFailed, "dial tcp 127.0.0.1:4193: refused")
	sh := NewShell(b, nil, false)
	defer sh.Close()
	sh.OpeningVisible = false
	sh.SetSplitPaneOpen(true)

	// #076: Disconnected bridge sets countdown and exposes Retry Now action.
	if cd := sh.ReconnectCountdownSeconds(); cd <= 0 {
		t.Fatalf("expected positive reconnect countdown on ConnFailed, got %d", cd)
	}
	reconnected := false
	sh.OnReconnect = func() { reconnected = true }

	// #084: At 1280px, rail is 76px and split pane is visible.
	ttWide := myui.NewTester(sh.View, 1280, 720)
	ttWide.Frame()
	railWide, ok := ttWide.Find("nav-rail")
	if !ok || railWide.W < 70 {
		t.Fatalf("expected full 76px nav-rail at 1280px, got ok=%v w=%.1f", ok, railWide.W)
	}
	if _, ok := ttWide.Find("shell-right-split-pane"); !ok {
		t.Fatalf("expected shell-right-split-pane visible at 1280px")
	}
	if err := ttWide.Click("reconnect-retry-now"); err != nil {
		t.Fatalf("click reconnect-retry-now: %v", err)
	}
	if !reconnected {
		t.Fatalf("expected clicking Retry Now to invoke OnReconnect")
	}
	ttWide.Close()

	// At 1020px (<1080px), right split pane auto-collapses while rail remains full 76px.
	ttMid := myui.NewTester(sh.View, 1020, 720)
	ttMid.Frame()
	if _, ok := ttMid.Find("shell-right-split-pane"); ok {
		t.Fatalf("expected shell-right-split-pane to auto-collapse at 1020px (<1080px)")
	}
	railMid, _ := ttMid.Find("nav-rail")
	if railMid.W < 70 {
		t.Fatalf("expected full 76px rail at 1020px, got %.1f", railMid.W)
	}
	ttMid.Close()

	// At 800px (<860px), right split pane stays collapsed AND rail shrinks to 52px icon-only rail.
	ttNarrow := myui.NewTester(sh.View, 800, 720)
	ttNarrow.Frame()
	if _, ok := ttNarrow.Find("shell-right-split-pane"); ok {
		t.Fatalf("expected shell-right-split-pane collapsed at 800px")
	}
	railNarrow, ok := ttNarrow.Find("nav-rail")
	if !ok || railNarrow.W > 56 {
		t.Fatalf("expected compact 52px icon-only rail at 800px, got ok=%v w=%.1f", ok, railNarrow.W)
	}
	if err := ttNarrow.Click(locales.WebBasePlaceWorkspaceName()); err != nil {
		t.Fatalf("expected icon-only rail buttons to remain clickable at 800px: %v", err)
	}
	if sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("expected navigation to RouteProjects from compact rail, got %s", sh.CurrentRoute())
	}
	ttNarrow.Close()
}

func TestShellDoesNotSwallowQuestionMarkWhileEditingText(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := NewShell(b, nil, false)
	defer sh.Close()
	sh.OpeningVisible = false
	inputSig := myui.NewSignal("")
	sh.RouteView = func(*myui.Route) {
		myui.Column().Style(style.Gap(8)).Children(func() {
			myui.TextInput(inputSig).Label("shell-test-input")
			myui.ButtonBase().Label("shell-test-button").Children(func() {
				myui.Text("Action")
			})
		})
	}
	sh.Navigate(string(state.RouteProjects))

	qBubbled := false
	tester := myui.NewTester(func() {
		myui.Box().
			Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
			OnKey(func(k myui.KeyEvent) bool {
				if k.Mods == myui.Shift && k.Key == myui.KeySlash {
					qBubbled = true
				}
				return false
			}).
			Children(func() {
				sh.View()
			})
	}, 1200, 760)
	defer tester.Close()
	tester.Frame()

	// 1. Focused on text input: Shift+/ ('?') must bubble unhandled and NOT open shortcuts modal.
	if err := tester.Click("shell-test-input"); err != nil {
		t.Fatalf("focus shell-test-input: %v", err)
	}
	tester.Key(myui.Shift, myui.KeySlash)
	if !qBubbled {
		t.Fatalf("expected Shift+KeySlash ('?') to bubble unhandled while editing text")
	}
	if sh.ShortcutsOpen.Get() {
		t.Fatalf("expected shortcuts modal to stay closed while editing text")
	}

	// 2. Focused on a non-text button: Shift+/ ('?') opens shortcuts modal and consumes the key.
	qBubbled = false
	if err := tester.Focus("shell-test-button"); err != nil {
		t.Fatalf("focus shell-test-button: %v", err)
	}
	tester.Key(myui.Shift, myui.KeySlash)
	if !sh.ShortcutsOpen.Get() {
		t.Fatalf("expected shortcuts modal to open on Shift+KeySlash outside text input")
	}
	if qBubbled {
		t.Fatalf("expected Shift+KeySlash consumed when opening shortcuts modal")
	}
}

func TestRailDirectRunsAndMediaWithoutMoreMenu(t *testing.T) {
	sh := NewShellWithOptions(nil, nil, false, Options{PrefsDir: t.TempDir()})
	defer sh.Close()
	sh.OpeningVisible = false
	sh.SetLocale(protocol.LocaleZh)
	sh.Navigate(string(state.RouteMedia))

	for _, it := range DefaultNavItems {
		if sh.navItemActive(it) != (it.Route == state.RouteMedia) {
			t.Fatalf("media wrongly activates %s", it.Route)
		}
		wantVisible := it.Route != state.RouteStory
		if sh.railVisible(it) != wantVisible {
			t.Fatalf("railVisible(%s) = %v, want %v", it.Route, sh.railVisible(it), wantVisible)
		}
	}

	tt := myui.NewTester(sh.View, 1280, 820)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find(locales.RailMore()); ok {
		t.Fatal("expected More button removed from left rail")
	}
	runsSlot, okRuns := tt.Find(locales.WebBasePlaceRunsLabel())
	mediaSlot, okMedia := tt.Find(locales.WebBasePlaceMediaLabel())
	if !okRuns || runsSlot.Empty() || !okMedia || mediaSlot.Empty() {
		t.Fatalf("expected Runs and Media directly visible in left rail, got runs=%+v (%v) media=%+v (%v)", runsSlot, okRuns, mediaSlot, okMedia)
	}
	if err := tt.Click(locales.WebBasePlaceRunsLabel()); err != nil {
		t.Fatalf("click Runs rail button: %v", err)
	}
	tt.Frame()
	if sh.CurrentRoute() != state.RouteSessions {
		t.Fatalf("expected RouteSessions after clicking Runs, got %s", sh.CurrentRoute())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Errorf("untracked %v, static effects %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestOpeningServiceStepAndDisconnectedDiagnostics(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	sh := NewShell(b, nil, false)
	defer sh.Close()
	tt := myui.NewTester(sh.View, 1100, 720)
	defer tt.Close()
	tt.Frame()
	tt.Advance(3 * time.Second)
	if !tt.HasText(locales.ShellConnectingService()) {
		t.Fatalf("missing boot step: %v", tt.Texts())
	}
	for _, step := range []func() string{locales.ShellBootOpeningData, locales.ShellBootStartingListener} {
		sh.SetOpeningStep(step)
		sh.FlushPendingWake()
		tt.Frame()
		if !tt.HasText(step()) {
			t.Fatalf("missing boot step %s", step())
		}
	}
	b.SetStatus(bridge.ConnFailed, "connection refused")
	sh.Bump()
	tt.Frame()
	if err := tt.Click("reconnect-diagnostics"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.ShellServiceDiagnostics()) || !tt.HasText(formatConnLostMessage(sh.Locale, "connection refused")) {
		t.Fatalf("missing diagnostic detail: %v", tt.Texts())
	}
	retry := false
	sh.OnReconnect = func() { retry = true }
	if err := tt.Click("reconnect-retry-now"); err != nil || !retry {
		t.Fatalf("retry was not dispatched: %v", err)
	}
}

func TestCollapsedRailShowsReopenTriggerAndRestoresRail(t *testing.T) {
	sh := NewShellWithOptions(nil, nil, false, Options{PrefsDir: t.TempDir()})
	defer sh.Close()
	sh.OpeningVisible = false

	tt := myui.NewTester(sh.View, 1280, 820)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find("nav-rail"); !ok {
		t.Fatal("expected nav-rail visible on startup")
	}

	sh.SetSidebarOpen(false)
	tt.Frame()
	if _, ok := tt.Find("nav-rail"); ok {
		t.Fatal("expected nav-rail hidden when collapsed")
	}
	if _, ok := tt.Find("nav-rail-reopen"); !ok {
		t.Fatal("expected nav-rail-reopen strip visible when rail is collapsed")
	}

	if err := tt.Click(locales.ProjectsShowSidebar()); err != nil {
		t.Fatalf("click reopen sidebar button: %v", err)
	}
	tt.Frame()
	if !sh.SidebarOpen() {
		t.Fatal("expected SidebarOpen true after clicking reopen trigger")
	}
	if _, ok := tt.Find("nav-rail"); !ok {
		t.Fatal("expected nav-rail restored after clicking reopen trigger")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Errorf("untracked %v, static effects %v", tt.Untracked(), tt.StaticEffects())
	}
}
