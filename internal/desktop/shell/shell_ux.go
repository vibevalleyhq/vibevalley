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
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform/updater"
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
	defaultSidebarWidth   = float32(256)
	minSidebarWidth       = float32(180)
	maxSidebarWidth       = float32(420)
	defaultRightPaneWidth = float32(376)
	minRightPaneWidth     = float32(260)
	maxRightPaneWidth     = float32(960)
)

func clampWidth(w, def, lo, hi float32) float32 {
	if w <= 0 {
		return def
	}
	if w < lo {
		return lo
	}
	if w > hi {
		return hi
	}
	return w
}

func clampSidebarWidth(w float32) float32 {
	return clampWidth(w, defaultSidebarWidth, minSidebarWidth, maxSidebarWidth)
}

func clampRightPaneWidth(w float32) float32 {
	return clampWidth(w, defaultRightPaneWidth, minRightPaneWidth, maxRightPaneWidth)
}

// SidebarWidth returns the persisted workspace sidebar width in DIPs.
func (s *Shell) SidebarWidth() float32 {
	if s == nil {
		return defaultSidebarWidth
	}
	s.mu.RLock()
	w := s.sidebarWidth
	s.mu.RUnlock()
	return clampSidebarWidth(w)
}

// RightPaneWidth returns the persisted right companion pane width in DIPs.
func (s *Shell) RightPaneWidth() float32 {
	if s == nil {
		return defaultRightPaneWidth
	}
	s.mu.RLock()
	w := s.rightPaneWidth
	s.mu.RUnlock()
	return clampRightPaneWidth(w)
}

// SetSidebarWidth updates the workspace sidebar width (clamped to [180, 420]) and persists it.
func (s *Shell) SetSidebarWidth(width float32) {
	if s == nil {
		return
	}
	w := clampSidebarWidth(width)
	s.mu.Lock()
	s.sidebarWidth = w
	s.mu.Unlock()
	if s.SidebarWidthSig != nil && s.SidebarWidthSig.Peek() != w {
		s.SidebarWidthSig.Set(w)
	}
	s.saveLayoutPrefs()
}

// SetRightPaneWidth updates the right companion pane width (clamped to [260, 960]) and persists it.
func (s *Shell) SetRightPaneWidth(width float32) {
	if s == nil {
		return
	}
	w := clampRightPaneWidth(width)
	s.mu.Lock()
	s.rightPaneWidth = w
	s.mu.Unlock()
	if s.RightPaneWidthSig != nil && s.RightPaneWidthSig.Peek() != w {
		s.RightPaneWidthSig.Set(w)
	}
	s.saveLayoutPrefs()
}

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
	SidebarOpen    bool    `json:"sidebarOpen"`
	SplitPaneOpen  bool    `json:"splitPaneOpen"`
	SplitRatio     float32 `json:"splitRatio"`
	SidebarWidth   float32 `json:"sidebarWidth,omitempty"`
	RightPaneWidth float32 `json:"rightPaneWidth,omitempty"`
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
	prefs.SidebarWidth = clampSidebarWidth(prefs.SidebarWidth)
	prefs.RightPaneWidth = clampRightPaneWidth(prefs.RightPaneWidth)
	return prefs, true
}

func (s *Shell) saveLayoutPrefs() {
	if s == nil {
		return
	}
	s.mu.RLock()
	dir := s.prefsDir
	prefs := shellLayoutPrefs{
		SidebarOpen:    s.SidebarOpen,
		SplitPaneOpen:  s.SplitPaneOpen,
		SplitRatio:     clampSplitRatio(s.SplitRatio),
		SidebarWidth:   clampSidebarWidth(s.sidebarWidth),
		RightPaneWidth: clampRightPaneWidth(s.rightPaneWidth),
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

func (s *Shell) routeShortcutSection(route RouteID) (string, []shortcutDocRow) {
	isEn := s.LocaleCode() == "en"
	pick := func(zh, en string) string {
		if isEn {
			return en
		}
		return zh
	}
	row := func(zh, en, chord string) shortcutDocRow { return shortcutDocRow{Label: pick(zh, en), Shortcut: chord} }
	switch route {
	case RouteProjects, RouteSessions:
		return pick("当前页面 · 项目对话", "Current Page · Projects"), []shortcutDocRow{
			row("聚焦输入框", "Focus Composer", "/  /  "+FormatShortcut("Cmd+L")),
			row("切换权限模式", "Cycle Permission Mode", FormatShortcut("Shift+Tab")),
			row("提及文件 / 上下文", "Mention File / Context", "@"),
			row("打开斜杠命令", "Slash Commands", "/"),
			row("新建对话", "New Chat", FormatShortcut("Cmd+N")),
			row("切换会话", "Switch Sessions", FormatShortcut("Cmd+[")+" / "+FormatShortcut("Cmd+]")),
			row("停止当前生成", "Stop Generation", FormatShortcut("Cmd+.")),
			row("权限审批（允许 / 总是 / 拒绝）", "Permission (Allow / Always / Deny)", "Y / A / N"),
		}
	case RouteChannels:
		return pick("当前页面 · 频道", "Current Page · Channels"), []shortcutDocRow{
			row("快切频道 / 会话", "Quick Switcher", FormatShortcut("Cmd+J")),
			row("聚焦输入框", "Focus Composer", "/  /  "+FormatShortcut("Cmd+L")),
			row("提及队友", "Mention Teammate", "@"),
			row("发送 / 换行", "Send / Newline", "Enter / "+FormatShortcut("Shift+Enter")),
		}
	case RouteBoard:
		return pick("当前页面 · 看板", "Current Page · Board"), []shortcutDocRow{
			row("上下选择工单", "Select Previous / Next Issue", "K / J"),
			row("左右切换泳道", "Switch Columns Left / Right", "H / L"),
			row("打开工单详情", "Open Issue Detail", "Enter"),
			row("新建工单", "Create Issue", "C"),
			row("修改状态 / 优先级", "Change Status / Priority", "S / P"),
			row("撤销移动 / 取消", "Undo Move / Cancel", FormatShortcut("Cmd+Z")),
		}
	case RouteInbox, RouteDashboard:
		return pick("当前页面 · 收件箱与总览", "Current Page · Inbox & Overview"), []shortcutDocRow{
			row("上下浏览通知", "Next / Previous Notification", "J / K"),
			row("跳转到原上下文", "Open Source Context", "Enter"),
			row("归档当前项", "Archive Notification", "E"),
			row("标为未读", "Mark Unread", "U"),
		}
	case RouteNotes:
		return pick("当前页面 · 笔记", "Current Page · Notes"), []shortcutDocRow{
			row("插入块斜杠菜单", "Block Slash Menu", "/"),
			row("撤销 / 重做", "Undo / Redo", FormatShortcut("Cmd+Z")+" / "+FormatShortcut("Cmd+Shift+Z")),
		}
	case RouteFarm:
		return pick("当前页面 · 农场", "Current Page · Farm"), []shortcutDocRow{
			row("返回项目对话", "Return to Projects", FormatShortcut("Cmd+3")),
			row("返回频道", "Return to Channels", FormatShortcut("Cmd+1")),
		}
	case RouteSettings:
		return pick("当前页面 · 设置", "Current Page · Settings"), []shortcutDocRow{
			row("搜索设置项", "Search Settings", "/"),
		}
	default:
		return pick("当前页面", "Current Page"), nil
	}
}

func renderShortcutRows(rows []shortcutDocRow, p components.Palette) {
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
			components.EllipsisText(
				row.Label,
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.SizeSM.Size),
				style.TextColor(p.Ink),
			)
			components.KeyCap(row.Shortcut, p)
		})
	}
}

func (s *Shell) renderShortcutsModal(p components.Palette) {
	if s.ShortcutsOpen == nil {
		return
	}
	isEn := s.LocaleCode() == "en"
	title := "快捷键"
	globalHeading := "全局快捷键"
	if isEn {
		title = "Keyboard Shortcuts"
		globalHeading = "Global Shortcuts"
	}
	components.Dialog(s.ShortcutsOpen, components.DialogOptions{
		ID:         shortcutsModalLayerID,
		Title:      title,
		CloseLabel: locales.CommonClose(),
		Width:      440,
		OnClose: func() {
			if s.Env != nil && s.Env.Layers != nil {
				s.Env.Layers.DismissByID(shortcutsModalLayerID)
			}
		},
		Body: func() {
			myui.Column().
				Label(shortcutsModalLayerID).
				Style(style.MaxHeight(420), style.MinHeight(0), style.MinWidth(0)).
				Children(func() {
					myui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
						myui.Dynamic(func() {
							activeRoute := s.RouteSig.Get()
							pageTitle, pageRows := s.routeShortcutSection(activeRoute)
							rows := s.shortcutCatalog()
							myui.Column().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
								if len(pageRows) > 0 {
									myui.Column().Label("shortcuts-section-current-page").Style(style.Gap(4), style.MinWidth(0), style.PaddingBottom(6)).Children(func() {
										myui.Text(pageTitle).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(components.DefaultTypography.SizeXS.Size),
											style.FontWeight(components.FontWeightMedium),
											style.TextColor(p.Accent),
											style.Padding(2, 4),
										)
										renderShortcutRows(pageRows, p)
									})
								}
								myui.Column().Label("shortcuts-section-global").Style(style.Gap(4), style.MinWidth(0)).Children(func() {
									myui.Text(globalHeading).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(components.DefaultTypography.SizeXS.Size),
										style.FontWeight(components.FontWeightMedium),
										style.TextColor(p.Muted),
										style.Padding(2, 4),
									)
									renderShortcutRows(rows, p)
								})
							})
						})
					})
				})
		},
	}, p)
}

func (s *Shell) renderRailUpdateSlot(p components.Palette, compact bool) {
	st := s.UpdateSnapshot()
	slotW, slotH, iconSz := float32(64), float32(50), float32(20)
	if compact {
		slotW, slotH, iconSz = 40, 40, 18
	}
	switch st.Phase {
	case updater.UpdateReady:
		tip := locales.ShellUpdateReadyTooltip()
		if st.NextVersion != "" {
			tip = fmt.Sprintf("v%s · %s", st.NextVersion, tip)
		}
		myui.ButtonBase().
			Label("rail-update-ready").
			Tooltip(tip).
			Style(
				style.Direction(style.Vertical),
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(components.DefaultRadii.LG),
				style.Background(p.OkSoft),
				style.BorderWidth(1),
				style.BorderColor(p.Accent.Alpha(0.32)),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Accent.Alpha(0.18))),
				style.Pressed(style.Opacity(0.86)),
			).
			OnClick(func() {
				if err := s.InstallUpdateAndRestart(); err != nil {
					s.NotifyError(locales.SettingsUpdateRestartInstall(), err)
				}
				s.BumpChrome()
			}).
			Children(func() {
				components.Icon("update", iconSz, p.OkInk)
				if !compact {
					components.EllipsisText(
						locales.ShellUpdateReady(),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(components.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(components.FontWeightMedium)),
						style.TextColor(p.OkInk),
						style.MaxWidth(60),
					)
				}
			})

	case updater.UpdateInstalling:
		myui.Column().
			Label("rail-update-installing").
			Style(
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(components.DefaultRadii.LG),
				style.Background(p.Selected),
			).
			Children(func() {
				components.Icon("update", iconSz, p.Muted)
				if !compact {
					components.EllipsisText(
						locales.ShellUpdateInstalling(),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(components.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(components.FontWeightMedium)),
						style.TextColor(p.Muted),
						style.MaxWidth(60),
					)
				}
			})

	case updater.UpdateManual:
		tip := locales.SettingsUpdateManualHint()
		if st.NextVersion != "" {
			tip = fmt.Sprintf("v%s · %s", st.NextVersion, tip)
		}
		myui.ButtonBase().
			Label("rail-update-manual").
			Tooltip(tip).
			Style(
				style.Direction(style.Vertical),
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(components.DefaultRadii.LG),
				style.Background(p.WarnSoft),
				style.BorderWidth(1),
				style.BorderColor(p.Wheat.Alpha(0.45)),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Wheat.Alpha(0.22))),
				style.Pressed(style.Opacity(0.86)),
			).
			OnClick(func() {
				s.Navigate(string(RouteSettings) + "/updates")
			}).
			Children(func() {
				components.Icon("update", iconSz, p.WarnInk)
				if !compact {
					components.EllipsisText(
						locales.ShellUpdateManual(),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(components.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(components.FontWeightMedium)),
						style.TextColor(p.WarnInk),
						style.MaxWidth(60),
					)
				}
			})
	}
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
