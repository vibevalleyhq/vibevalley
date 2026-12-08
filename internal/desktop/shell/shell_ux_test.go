package shell

import (
	"errors"
	"strings"
	"testing"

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
