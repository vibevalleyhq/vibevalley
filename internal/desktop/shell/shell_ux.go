package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

const (
	shortcutsModalLayerID = "global-shortcuts-modal"
	shellLayoutPrefsFile  = "shell_layout.json"
	minSplitRatio         = float32(0.25)
	maxSplitRatio         = float32(0.85)
	defaultSplitRatio     = float32(0.65)
)

// FormatShortcut formats a logical chord like "Cmd+K" or "Cmd+Shift+Z" for the current OS
// ("⌘K" on macOS, "Ctrl+K" on Linux/Windows).
func FormatShortcut(chord string) string {
	return FormatShortcutForOS(runtime.GOOS, chord)
}

// FormatShortcutForOS formats a logical chord for the given GOOS value.
func FormatShortcutForOS(goos, chord string) string {
	chord = strings.TrimSpace(chord)
	if chord == "" {
		return ""
	}
	parts := strings.Split(chord, "+")
	if goos == "darwin" {
		var b strings.Builder
		for _, p := range parts {
			switch strings.ToLower(strings.TrimSpace(p)) {
			case "cmd", "command", "mod", "meta", "super":
				b.WriteString("⌘")
			case "shift":
				b.WriteString("⇧")
			case "alt", "opt", "option":
				b.WriteString("⌥")
			case "ctrl", "control":
				b.WriteString("⌃")
			default:
				b.WriteString(strings.TrimSpace(p))
			}
		}
		return b.String()
	}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "cmd", "command", "mod", "meta", "super":
			out = append(out, "Ctrl")
		case "shift":
			out = append(out, "Shift")
		case "alt", "opt", "option":
			out = append(out, "Alt")
		case "ctrl", "control":
			out = append(out, "Ctrl")
		default:
			out = append(out, strings.TrimSpace(p))
		}
	}
	return strings.Join(out, "+")
}

func clampSplitRatio(r float32) float32 {
	if r < minSplitRatio {
		return minSplitRatio
	}
	if r > maxSplitRatio {
		return maxSplitRatio
	}
	return r
}

func splitPaneWidthForWindow(windowW float32, ratio float32, sidebarOpen bool) float32 {
	if windowW <= 0 {
		windowW = 1200
	}
	avail := windowW
	if sidebarOpen {
		avail -= 76
	}
	if avail < 400 {
		avail = 400
	}
	r := clampSplitRatio(ratio)
	w := avail * (1 - r)
	if w < 240 {
		w = 240
	}
	if maxW := avail * 0.65; w > maxW {
		w = maxW
	}
	return w
}

type shellLayoutPrefs struct {
	SidebarOpen   bool    `json:"sidebarOpen"`
	SplitPaneOpen bool    `json:"splitPaneOpen"`
	SplitRatio    float32 `json:"splitRatio"`
}

func loadShellLayoutPrefs(dir string) (shellLayoutPrefs, bool) {
	if strings.TrimSpace(dir) == "" {
		return shellLayoutPrefs{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, shellLayoutPrefsFile))
	if err != nil {
		return shellLayoutPrefs{}, false
	}
	var prefs shellLayoutPrefs
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return shellLayoutPrefs{}, false
	}
	if prefs.SplitRatio <= 0 {
		prefs.SplitRatio = defaultSplitRatio
	}
	prefs.SplitRatio = clampSplitRatio(prefs.SplitRatio)
	return prefs, true
}

func (s *Shell) saveLayoutPrefs() {
	if s == nil {
		return
	}
	s.mu.RLock()
	dir := s.prefsDir
	prefs := shellLayoutPrefs{
		SidebarOpen:   s.SidebarOpen,
		SplitPaneOpen: s.SplitPaneOpen,
		SplitRatio:    clampSplitRatio(s.SplitRatio),
	}
	s.mu.RUnlock()
	if strings.TrimSpace(dir) == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return
	}
	dst := filepath.Join(dir, shellLayoutPrefsFile)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, dst)
}

// SetSidebarOpen updates sidebar visibility, signals, and persisted layout prefs.
func (s *Shell) SetSidebarOpen(open bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.SidebarOpen = open
	s.mu.Unlock()
	s.saveLayoutPrefs()
	s.BumpChrome()
}

// ToggleSidebar flips sidebar visibility and persists the preference.
func (s *Shell) ToggleSidebar() {
	if s == nil {
		return
	}
	s.mu.RLock()
	next := !s.SidebarOpen
	s.mu.RUnlock()
	s.SetSidebarOpen(next)
}

// SetSplitPaneOpen updates split-pane visibility, signals, and persisted layout prefs.
func (s *Shell) SetSplitPaneOpen(open bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.SplitPaneOpen = open
	s.mu.Unlock()
	s.saveLayoutPrefs()
	s.BumpChrome()
}

// ToggleSplitPane flips split-pane visibility and persists the preference.
func (s *Shell) ToggleSplitPane() {
	if s == nil {
		return
	}
	s.mu.RLock()
	next := !s.SplitPaneOpen
	s.mu.RUnlock()
	s.SetSplitPaneOpen(next)
}

// SetSplitRatio updates the main/split ratio (clamped to [0.25, 0.85]) and persists it.
func (s *Shell) SetSplitRatio(ratio float32) {
	if s == nil {
		return
	}
	r := clampSplitRatio(ratio)
	s.mu.Lock()
	s.SplitRatio = r
	s.mu.Unlock()
	if s.SplitRatioSig != nil {
		s.SplitRatioSig.Set(r)
	}
	if s.SplitPercentSig != nil {
		s.SplitPercentSig.Set(r * 100)
	}
	s.saveLayoutPrefs()
}

func (s *Shell) syncSplitRatioFromPercent(pct float32) {
	if s == nil {
		return
	}
	r := clampSplitRatio(pct / 100)
	s.mu.Lock()
	changed := s.SplitRatio != r
	s.SplitRatio = r
	hasPrefsDir := strings.TrimSpace(s.prefsDir) != ""
	if changed && hasPrefsDir {
		if s.prefsSaveTimer != nil {
			s.prefsSaveTimer.Stop()
		}
		s.prefsSaveTimer = time.AfterFunc(250*time.Millisecond, func() {
			s.saveLayoutPrefs()
		})
	}
	s.mu.Unlock()
	if s.SplitRatioSig != nil && s.SplitRatioSig.Peek() != r {
		s.SplitRatioSig.Set(r)
	}
}

// NotifyError pushes a danger toast to the shell's ToastStack and triggers a chrome refresh.
func (s *Shell) NotifyError(title string, err error) {
	if s == nil || s.Toasts == nil {
		return
	}
	body := ""
	if err != nil {
		body = strings.TrimSpace(err.Error())
	}
	title = strings.TrimSpace(title)
	if title == "" {
		if s.LocaleCode() == "en" {
			title = "Operation failed"
		} else {
			title = "操作失败"
		}
	}
	s.Toasts.Push(time.Now(), title, body, components.TagToneBad, 6*time.Second)
	s.BumpChrome()
}

// NotifyInfo pushes a neutral informational toast to the shell's ToastStack.
func (s *Shell) NotifyInfo(title, body string) {
	if s == nil || s.Toasts == nil {
		return
	}
	s.Toasts.Push(time.Now(), strings.TrimSpace(title), strings.TrimSpace(body), components.TagToneNeutral, 4*time.Second)
	s.BumpChrome()
}

// TriggerQuickSwitcher navigates to Channels if needed and invokes the registered QuickSwitcher hook.
func (s *Shell) TriggerQuickSwitcher() {
	if s == nil {
		return
	}
	s.mu.RLock()
	curRoute := s.Route
	hook := s.OnOpenQuickSwitcher
	s.mu.RUnlock()
	if curRoute != RouteChannels {
		s.Navigate(string(RouteChannels))
	}
	if hook != nil {
		hook()
	}
}

// OpenShortcutsModal opens the global keyboard shortcuts modal and registers it in LayerStack.
func (s *Shell) OpenShortcutsModal() {
	if s == nil || s.ShortcutsOpen == nil {
		return
	}
	s.ShortcutsOpen.Set(true)
	if s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             shortcutsModalLayerID,
			Kind:           components.LayerModal,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      func() { s.CloseShortcutsModal() },
		})
	}
	s.BumpChrome()
}

// CloseShortcutsModal closes the global keyboard shortcuts modal and removes it from LayerStack.
func (s *Shell) CloseShortcutsModal() {
	if s == nil || s.ShortcutsOpen == nil {
		return
	}
	s.ShortcutsOpen.Set(false)
	if s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.DismissByID(shortcutsModalLayerID)
	}
	s.BumpChrome()
}

// ToggleShortcutsModal opens or closes the global keyboard shortcuts modal.
func (s *Shell) ToggleShortcutsModal() {
	if s == nil || s.ShortcutsOpen == nil {
		return
	}
	if s.ShortcutsOpen.Get() {
		s.CloseShortcutsModal()
	} else {
		s.OpenShortcutsModal()
	}
}

// Reconnect attempts to recover a failed Bridge connection, invoking OnReconnect if set.
func (s *Shell) Reconnect() {
	if s == nil {
		return
	}
	s.mu.RLock()
	hook := s.OnReconnect
	b := s.Bridge
	tg := s.tasks
	s.mu.RUnlock()
	if hook != nil {
		hook()
		return
	}
	if b == nil {
		return
	}
	b.SetStatus(bridge.ConnBooting, "")
	s.syncConnSignal()
	s.BumpChrome()
	if tg == nil {
		return
	}
	tg.Go("shell-reconnect", func(ctx context.Context) {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, err := b.Call(probeCtx, "setting.get", struct{}{}); err != nil {
			b.SetStatus(bridge.ConnFailed, err.Error())
		} else {
			b.SetStatus(bridge.ConnReady, "")
		}
		s.WakeFromBackground()
	})
}

type shortcutDocRow struct {
	Label    string
	Shortcut string
}

func (s *Shell) shortcutCatalog() []shortcutDocRow {
	isEn := s.LocaleCode() == "en"
	quickSwitchLabel := "快切频道 / 会话"
	paletteLabel := "命令面板"
	shortcutsLabel := "快捷键一览"
	sidebarLabel := "切换左侧栏"
	inboxLabel := "收件箱"
	if isEn {
		quickSwitchLabel = "Quick Switcher"
		paletteLabel = "Command Palette"
		shortcutsLabel = "Keyboard Shortcuts"
		sidebarLabel = "Toggle Sidebar"
		inboxLabel = "Inbox"
	}
	return []shortcutDocRow{
		{Label: paletteLabel, Shortcut: FormatShortcut("Cmd+K")},
		{Label: quickSwitchLabel, Shortcut: FormatShortcut("Cmd+J")},
		{Label: shortcutsLabel, Shortcut: "?"},
		{Label: locales.WebBasePlaceDashboardLabel(), Shortcut: FormatShortcut("Cmd+0")},
		{Label: locales.WebBasePlaceChatLabel(), Shortcut: FormatShortcut("Cmd+1")},
		{Label: locales.WebBasePlaceIssuesLabel(), Shortcut: FormatShortcut("Cmd+2")},
		{Label: locales.WebBasePlaceWorkspaceName(), Shortcut: FormatShortcut("Cmd+3")},
		{Label: locales.WebBasePlaceVideoLabel(), Shortcut: FormatShortcut("Cmd+4")},
		{Label: locales.WebBasePlaceContentLabel(), Shortcut: FormatShortcut("Cmd+5")},
		{Label: locales.WebBasePlaceFarmLabel(), Shortcut: FormatShortcut("Cmd+6")},
		{Label: locales.WebBasePlaceRuntimesLabel(), Shortcut: FormatShortcut("Cmd+7")},
		{Label: locales.WebBasePlaceTeamLabel(), Shortcut: FormatShortcut("Cmd+8")},
		{Label: inboxLabel, Shortcut: FormatShortcut("Cmd+I")},
		{Label: locales.WebBasePlaceSettingsLabel(), Shortcut: FormatShortcut("Cmd+,")},
		{Label: sidebarLabel, Shortcut: FormatShortcut("Cmd+B")},
		{Label: locales.ShellSplitPane(), Shortcut: FormatShortcut("Cmd+\\")},
	}
}

func (s *Shell) renderShortcutsModal(p components.Palette) {
	if s.ShortcutsOpen == nil || !s.ShortcutsOpen.Get() {
		return
	}
	isEn := s.LocaleCode() == "en"
	title := "快捷键"
	if isEn {
		title = "Keyboard Shortcuts"
	}
	rows := s.shortcutCatalog()
	myui.Row().
		Label("shortcuts-modal-scrim").
		Style(
			style.Position(style.Absolute),
			style.Top(0), style.Left(0), style.Right(0), style.Bottom(0),
			style.ZIndex(920),
			style.Background(p.Ink.Alpha(0.35)),
			style.Align(style.Center),
			style.Justify(style.Center),
		).
		OnClick(func() { s.CloseShortcutsModal() }).
		Children(func() {
			myui.Column().
				Label("global-shortcuts-modal").
				Style(
					style.Width(440),
					style.MaxWidth(style.Percent(90)),
					style.MaxHeight(style.Percent(80)),
					style.MinHeight(0),
					style.Padding(20),
					style.Gap(12),
					style.Background(p.Elevated),
					style.Radius(components.DefaultRadii.LG),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{Y: 12, Blur: 32, Color: p.Float}),
				).
				OnClick(func() {}).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8), style.MinWidth(0)).Children(func() {
						myui.Text(title).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.SingleLine(true),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(components.DefaultTypography.SizeLG.Size),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).OnClick(func() {
							s.CloseShortcutsModal()
						})
					})
					myui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
						myui.Column().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
							for _, row := range rows {
								myui.Row().Style(
									style.Align(style.Center),
									style.Justify(style.SpaceBetween),
									style.Gap(12),
									style.MinWidth(0),
									style.Padding(6, 4),
									style.BorderWidth(0, 0, 1, 0),
									style.BorderColor(p.Line),
								).Children(func() {
									myui.Text(row.Label).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.SingleLine(true),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(components.DefaultTypography.SizeSM.Size),
										style.TextColor(p.Ink),
									)
									components.KeyCap(row.Shortcut, p)
								})
							}
						})
					})
				})
		})
}

func formatConnLostMessage(loc protocol.Locale, connErr string) string {
	msg := locales.ShellConnectionLost()
	if strings.TrimSpace(connErr) == "" {
		return msg
	}
	if loc == protocol.LocaleEn {
		return fmt.Sprintf("%s: %s", msg, connErr)
	}
	return fmt.Sprintf("%s：%s", msg, connErr)
}
