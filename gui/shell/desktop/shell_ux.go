package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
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
	s.Toasts.Push(time.Now(), title, body, design.TagToneBad, 6*time.Second)
	s.BumpChrome()
}

// NotifyInfo pushes a neutral informational toast to the shell's ToastStack.
func (s *Shell) NotifyInfo(title, body string) {
	if s == nil || s.Toasts == nil {
		return
	}
	s.Toasts.Push(time.Now(), strings.TrimSpace(title), strings.TrimSpace(body), design.TagToneNeutral, 4*time.Second)
	s.BumpChrome()
}

// TriggerQuickSwitcher opens a window-level dialog without changing the underlying page.
func (s *Shell) TriggerQuickSwitcher() {
	if s == nil {
		return
	}
	s.mu.RLock()
	hook := s.OnOpenQuickSwitcher
	s.mu.RUnlock()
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
		s.Env.Layers.Push(design.LayerEntry{
			ID:             shortcutsModalLayerID,
			Kind:           design.LayerModal,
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

// SetReconnectHook allows the desktop host to retry startup until a transport exists.
func (s *Shell) SetReconnectHook(fn func()) {
	s.mu.Lock()
	s.OnReconnect = fn
	s.mu.Unlock()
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
	voiceCallLabel := "实时语音通话"
	voiceMuteLabel := "切换语音静音"
	killSwitchLabel := "紧急停止桌面接管"
	if isEn {
		quickSwitchLabel = "Quick Switcher"
		paletteLabel = "Command Palette"
		shortcutsLabel = "Keyboard Shortcuts"
		sidebarLabel = "Toggle Sidebar"
		inboxLabel = "Inbox"
		voiceCallLabel = "Toggle Live Voice Call"
		voiceMuteLabel = "Toggle Voice Mute"
		killSwitchLabel = "Emergency Stop Desktop Control"
	}
	return []shortcutDocRow{
		{Label: paletteLabel, Shortcut: FormatShortcut("Cmd+K")},
		{Label: s.NewLabel(), Shortcut: FormatShortcut("Cmd+N")},
		{Label: quickSwitchLabel, Shortcut: FormatShortcut("Cmd+J")},
		{Label: voiceCallLabel, Shortcut: FormatShortcut("Cmd+Shift+V")},
		{Label: voiceMuteLabel, Shortcut: FormatShortcut("Cmd+Shift+M")},
		{Label: killSwitchLabel, Shortcut: FormatShortcut("Cmd+Shift+.")},
		{Label: shortcutsLabel, Shortcut: "?"},
		{Label: locales.WebBasePlaceDashboardLabel(), Shortcut: FormatShortcut("Cmd+0")},
		{Label: locales.WebBasePlaceChatLabel(), Shortcut: FormatShortcut("Cmd+1")},
		{Label: locales.WebBasePlaceIssuesLabel(), Shortcut: FormatShortcut("Cmd+2")},
		{Label: locales.WebBasePlaceWorkspaceName(), Shortcut: FormatShortcut("Cmd+3")},
		{Label: locales.WebBasePlaceRunsLabel(), Shortcut: FormatShortcut("Cmd+4")},
		{Label: locales.WebBasePlaceContentLabel(), Shortcut: FormatShortcut("Cmd+5")},
		{Label: locales.WebBasePlaceMediaLabel(), Shortcut: FormatShortcut("Cmd+6")},
		{Label: locales.WebBasePlaceFarmLabel(), Shortcut: FormatShortcut("Cmd+7")},
		{Label: locales.WebBasePlaceRuntimesLabel(), Shortcut: FormatShortcut("Cmd+8")},
		{Label: locales.WebBasePlaceTeamLabel(), Shortcut: FormatShortcut("Cmd+9")},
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
			row("插入链接", "Insert Link", FormatShortcut("Cmd+Shift+K")),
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

func renderShortcutRows(rows []shortcutDocRow, p design.Palette) {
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
			design.EllipsisText(
				row.Label,
				style.Grow(1),
				style.MinWidth(0),
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.TextColor(p.Ink),
			)
			design.KeyCap(row.Shortcut, p)
		})
	}
}

func (s *Shell) renderShortcutsModal(p design.Palette) {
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
	design.Dialog(s.ShortcutsOpen, design.DialogOptions{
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
					myui.ScrollView().TrackScroll(s.ScrollState("shell:shortcuts")).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
						myui.Dynamic(func() {
							activeRoute := s.RouteSig.Get()
							pageTitle, pageRows := s.routeShortcutSection(activeRoute)
							rows := s.shortcutCatalog()
							myui.Column().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
								if len(pageRows) > 0 {
									myui.Column().Label("shortcuts-section-current-page").Style(style.Gap(4), style.MinWidth(0), style.PaddingBottom(6)).Children(func() {
										myui.Text(pageTitle).Style(
											style.Font(design.DefaultTypography.Sans),
											style.FontSize(design.DefaultTypography.SizeXS.Size),
											style.FontWeight(design.FontWeightRegular),
											style.TextColor(p.Accent),
											style.Padding(2, 4),
										)
										renderShortcutRows(pageRows, p)
									})
								}
								myui.Column().Label("shortcuts-section-global").Style(style.Gap(4), style.MinWidth(0)).Children(func() {
									myui.Text(globalHeading).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(design.DefaultTypography.SizeXS.Size),
										style.FontWeight(design.FontWeightRegular),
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

const (
	// Responsive breakpoints (#084): preserve main reading width >= 520px on narrow windows.
	ResponsiveCollapseRightPaneWidth = float32(1080)
	ResponsiveCompactRailWidth       = float32(860)
	ResponsiveMinMainReadingWidth    = float32(520)
	fullRailWidth                    = float32(76)
	compactRailWidth                 = float32(52)
)

// ResponsiveLayout describes adaptive window layout flags derived from the current viewport width.
type ResponsiveLayout struct {
	WindowWidth           float32
	AutoCollapseRightPane bool
	CompactRail           bool
	RailWidth             float32
}

// ResponsiveLayoutForWidth computes responsive layout decisions for a given viewport width in DIPs.
func ResponsiveLayoutForWidth(windowW float32) ResponsiveLayout {
	compact := isCompactRailWidth(windowW)
	railW := fullRailWidth
	if compact {
		railW = compactRailWidth
	}
	return ResponsiveLayout{
		WindowWidth:           windowW,
		AutoCollapseRightPane: shouldAutoCollapseRightPane(windowW),
		CompactRail:           compact,
		RailWidth:             railW,
	}
}

func shouldAutoCollapseRightPane(windowW float32) bool {
	return windowW > 0 && windowW < ResponsiveCollapseRightPaneWidth
}
func isCompactRailWidth(windowW float32) bool {
	return windowW > 0 && windowW < ResponsiveCompactRailWidth
}
func readWindowWidth(sz myui.Reader[myui.Size]) float32 {
	if sz == nil {
		return 0
	}
	return sz.Get().Width
}

// NotifyUndo pushes an actionable toast with an Undo button to the shell's ToastStack
// and triggers a chrome refresh. Clicking the undo button dismisses the toast and invokes
// onUndo at most once.
func (s *Shell) NotifyUndo(title, body, undoLabel string, ttl time.Duration, onUndo func()) {
	if s == nil || s.Toasts == nil {
		return
	}
	title, body, undoLabel = strings.TrimSpace(title), strings.TrimSpace(body), strings.TrimSpace(undoLabel)
	if undoLabel == "" {
		if s.LocaleCode() == "en" {
			undoLabel = "Undo"
		} else {
			undoLabel = "撤销"
		}
	}
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	s.Toasts.PushWithAction(time.Now(), title, body, design.TagToneNeutral, ttl, undoLabel, onUndo)
	s.BumpChrome()
}

func (s *Shell) initUXState(loaded shellLayoutPrefs, ok bool) {
	sw, rw := defaultSidebarWidth, defaultRightPaneWidth
	if ok {
		sw, rw = clampSidebarWidth(loaded.SidebarWidth), clampRightPaneWidth(loaded.RightPaneWidth)
	}
	s.sidebarWidth, s.rightPaneWidth = sw, rw
	s.SidebarWidthSig = myui.NewSignal[float32](sw)
	s.RightPaneWidthSig = myui.NewSignal[float32](rw)
	s.FocusTargetSig = myui.NewSignal[string]("")
	s.ReconnectCountdownSig = myui.NewSignal[int](0)
	s.lastFocusByRoute = map[RouteID]string{
		RouteProjects: "chat-composer-input",
		RouteChannels: "channel-composer-input",
	}
}

func (s *Shell) scheduleLayoutPrefsSaveLocked() {
	if strings.TrimSpace(s.prefsDir) == "" {
		return
	}
	if s.prefsSaveTimer != nil {
		s.prefsSaveTimer.Stop()
	}
	s.prefsSaveTimer = time.AfterFunc(250*time.Millisecond, func() { s.saveLayoutPrefs() })
}

func (s *Shell) syncSidebarWidth(width float32) {
	s.syncWidthField(&s.sidebarWidth, clampSidebarWidth(width))
}
func (s *Shell) syncRightPaneWidth(width float32) {
	s.syncWidthField(&s.rightPaneWidth, clampRightPaneWidth(width))
}
func (s *Shell) syncWidthField(dst *float32, w float32) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if *dst != w {
		*dst = w
		s.scheduleLayoutPrefsSaveLocked()
	}
	s.mu.Unlock()
}

func (s *Shell) flushLayoutPrefs() {
	if s == nil {
		return
	}
	s.mu.Lock()
	pending := s.prefsSaveTimer != nil
	if s.prefsSaveTimer != nil {
		s.prefsSaveTimer.Stop()
		s.prefsSaveTimer = nil
	}
	s.mu.Unlock()
	if pending {
		s.saveLayoutPrefs()
	}
}

// --- #036: Route focus tracking & restoration ---

func defaultFocusControlForRoute(route RouteID) string {
	switch route {
	case RouteProjects:
		return "chat-composer-input"
	case RouteChannels:
		return "channel-composer-input"
	default:
		return ""
	}
}

// RecordRouteFocus records the last focused control label for a top-level route.
func (s *Shell) RecordRouteFocus(route RouteID, controlID string) {
	controlID = strings.TrimSpace(controlID)
	if s == nil || controlID == "" {
		return
	}
	s.mu.Lock()
	if s.lastFocusByRoute == nil {
		s.lastFocusByRoute = make(map[RouteID]string)
	}
	s.lastFocusByRoute[route] = controlID
	s.mu.Unlock()
}

// LastRouteFocus returns the remembered control label for route (falling back to the route's default composer).
func (s *Shell) LastRouteFocus(route RouteID) string {
	if s == nil {
		return defaultFocusControlForRoute(route)
	}
	s.mu.RLock()
	lbl := s.lastFocusByRoute[route]
	s.mu.RUnlock()
	if lbl == "" {
		return defaultFocusControlForRoute(route)
	}
	return lbl
}

// BindRouteFocus binds an input/control element to the shell's route-focus restoration signal
// and records its controlID whenever it gains focus.
func (s *Shell) BindRouteFocus(route RouteID, controlID string, el myui.Element) myui.Element {
	if s == nil || s.FocusTargetSig == nil || controlID == "" {
		return el
	}
	return el.FocusBind(s.FocusTargetSig, controlID).OnFocus(func(focused bool) {
		if focused {
			s.RecordRouteFocus(route, controlID)
		}
	})
}

// PendingFocusRestore reports whether a focus restore target is waiting for route.
func (s *Shell) PendingFocusRestore(route RouteID) (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.RLock()
	ok := s.pendingFocusRoute == route && s.pendingFocusTarget != ""
	target := s.pendingFocusTarget
	s.mu.RUnlock()
	return target, ok
}

// ConsumeFocusRestore reads and clears the pending focus restore target for route.
func (s *Shell) ConsumeFocusRestore(route RouteID) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	target := ""
	if s.pendingFocusRoute == route && s.pendingFocusTarget != "" {
		target = s.pendingFocusTarget
		s.pendingFocusRoute, s.pendingFocusTarget = "", ""
	}
	s.mu.Unlock()
	return target
}

func (s *Shell) onRouteNavigated(prevRoute, nextRoute RouteID) {
	if s == nil || prevRoute == nextRoute {
		return
	}
	s.mu.Lock()
	if s.lastFocusByRoute == nil {
		s.lastFocusByRoute = make(map[RouteID]string)
	}
	if prevDef := defaultFocusControlForRoute(prevRoute); prevDef != "" && s.lastFocusByRoute[prevRoute] == "" {
		s.lastFocusByRoute[prevRoute] = prevDef
	}
	target := ""
	if nextRoute == RouteProjects || nextRoute == RouteChannels {
		target = s.lastFocusByRoute[nextRoute]
		if target == "" {
			target = defaultFocusControlForRoute(nextRoute)
		}
		s.pendingFocusRoute, s.pendingFocusTarget = nextRoute, target
	} else {
		s.pendingFocusRoute, s.pendingFocusTarget = "", ""
	}
	hook := s.OnRouteFocusRestore
	focusSig := s.FocusTargetSig
	s.mu.Unlock()

	if focusSig != nil {
		focusSig.Set(target)
	}
	if target != "" && hook != nil {
		hook(nextRoute, target)
	}
}

// --- #009 & #092: NavRail unread mention/approval badges, top-3 tooltips & background session indicator ---

type navBadgeInfo struct {
	Count        int
	Urgent       bool
	AmberBadge   bool
	WorkingDot   bool
	BadgeLabel   string
	TooltipLines []string
}

func truncateRunes(s string, maxLen int) string {
	return design.TruncateRunes(strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")), maxLen)
}

func isUrgentInboxKind(k protocol.InboxKind) bool {
	switch k {
	case protocol.InboxKindMention, protocol.InboxKindAsk, protocol.InboxKindCronAsk,
		protocol.InboxKindReview, protocol.InboxKindConflict:
		return true
	default:
		return false
	}
}

func formatInboxPreviewLine(it protocol.InboxItem, isEn bool) string {
	tag := ""
	switch it.Kind {
	case protocol.InboxKindMention:
		tag = "@"
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		tag = "[审批] "
		if isEn {
			tag = "[Approve] "
		}
	case protocol.InboxKindReview:
		tag = "[审查] "
		if isEn {
			tag = "[Review] "
		}
	}
	who := strings.TrimSpace(it.Who)
	text := strings.TrimSpace(it.Words.Title)
	if text == "" {
		text = strings.TrimSpace(it.Text)
	}
	if who != "" && text != "" {
		return truncateRunes(fmt.Sprintf("%s%s: %s", tag, who, text), 48)
	}
	if text != "" {
		return truncateRunes(tag+text, 48)
	}
	return truncateRunes(tag+who, 48)
}

func formatChannelUnreadLines(collab *protocol.CollabSlice, limit int) []string {
	if limit <= 0 || collab == nil || len(collab.ChannelSummary.UnreadUnder) == 0 {
		return nil
	}
	chTitles := map[string]string{}
	if collab.Chat != nil {
		for _, ch := range collab.Chat.Channels {
			lbl := strings.TrimSpace(ch.Title)
			if lbl == "" && ch.Name != nil {
				lbl = strings.TrimSpace(*ch.Name)
			}
			if lbl != "" {
				chTitles[ch.Id] = lbl
			}
		}
	}
	type chUnread struct {
		id    string
		count int64
	}
	var unreadList []chUnread
	for id, n := range collab.ChannelSummary.UnreadUnder {
		if n > 0 {
			unreadList = append(unreadList, chUnread{id: id, count: n})
		}
	}
	sort.Slice(unreadList, func(i, j int) bool {
		if unreadList[i].count != unreadList[j].count {
			return unreadList[i].count > unreadList[j].count
		}
		return unreadList[i].id < unreadList[j].id
	})
	var lines []string
	for _, u := range unreadList {
		if len(lines) >= limit {
			break
		}
		name := chTitles[u.id]
		if name == "" {
			name = u.id
		}
		lines = append(lines, fmt.Sprintf("#%s (%d)", truncateRunes(name, 28), u.count))
	}
	return lines
}

func (s *Shell) navBadgeForRoute(route RouteID) navBadgeInfo {
	if s == nil || s.Bridge == nil {
		return navBadgeInfo{}
	}
	isEn := s.LocaleCode() == "en"
	inbox, collab, sessions := s.Bridge.Inbox(), s.Bridge.Collab(), s.Bridge.Sessions()

	switch route {
	case RouteInbox:
		if s.InboxUnread != nil {
			return navBadgeInfo{Count: s.InboxUnread(), BadgeLabel: "nav-badge-inbox"}
		}
		return navBadgeInfo{}
	case RouteChannels:
		unreadChat := 0
		if collab != nil && collab.ChannelSummary.UnreadTotal > 0 {
			unreadChat = int(collab.ChannelSummary.UnreadTotal)
		}
		var lines []string
		urgent, mentionCount := false, 0
		if inbox != nil {
			for _, it := range inbox.Items {
				if it.Kind == protocol.InboxKindMention || it.Target.Kind == protocol.InboxTargetKindChat {
					urgent = true
					mentionCount++
					if len(lines) < 3 {
						lines = append(lines, formatInboxPreviewLine(it, isEn))
					}
				}
			}
		}
		lines = append(lines, formatChannelUnreadLines(collab, 3-len(lines))...)
		count := unreadChat
		if count == 0 && mentionCount > 0 {
			count = mentionCount
		}
		return navBadgeInfo{Count: count, Urgent: urgent, BadgeLabel: "nav-badge-channels", TooltipLines: lines}

	case RouteBoard:
		if inbox == nil || len(inbox.Items) == 0 {
			return navBadgeInfo{}
		}
		urgent := false
		var urgentItems, normalItems []protocol.InboxItem
		for _, it := range inbox.Items {
			if isUrgentInboxKind(it.Kind) {
				urgent = true
				urgentItems = append(urgentItems, it)
			} else {
				normalItems = append(normalItems, it)
			}
		}
		ordered := append(urgentItems, normalItems...)
		var lines []string
		for i := 0; i < len(ordered) && i < 3; i++ {
			if ln := formatInboxPreviewLine(ordered[i], isEn); ln != "" {
				lines = append(lines, ln)
			}
		}
		return navBadgeInfo{Count: len(inbox.Items), Urgent: urgent, BadgeLabel: "nav-badge-inbox", TooltipLines: lines}

	case RouteProjects:
		return s.projectsRailBadge(sessions, inbox, isEn)
	default:
		return navBadgeInfo{}
	}
}

func (s *Shell) projectsRailBadge(sessions *protocol.SessionsSlice, inbox *protocol.InboxSlice, isEn bool) navBadgeInfo {
	approvalIDs := map[string]bool{}
	var approvalLines, workingLines []string
	workingCount := 0

	if sessions != nil {
		for _, sess := range sessions.Sessions {
			name := strings.TrimSpace(sess.Name)
			if name == "" {
				name = string(sess.Id)
			}
			isWait := sess.Phase.Tag == protocol.PhaseKindWorking &&
				sess.Phase.Working != nil &&
				sess.Phase.Working.Doing.Action == protocol.SessionActionWait
			if isWait {
				approvalIDs[string(sess.Id)] = true
				if len(approvalLines) < 3 {
					prefix := "[待审批] "
					if isEn {
						prefix = "[Approve] "
					}
					approvalLines = append(approvalLines, prefix+truncateRunes(name, 34))
				}
				continue
			}
			if sess.Phase.Tag == protocol.PhaseKindWorking {
				workingCount++
				if len(workingLines) < 3 {
					detail := strings.TrimSpace(sess.PhaseText)
					if detail == "" && sess.Phase.Working != nil {
						detail = strings.TrimSpace(sess.Phase.Working.Doing.Label)
					}
					if detail != "" {
						workingLines = append(workingLines, truncateRunes(fmt.Sprintf("%s: %s", name, detail), 48))
					} else if isEn {
						workingLines = append(workingLines, fmt.Sprintf("%s (working)", truncateRunes(name, 34)))
					} else {
						workingLines = append(workingLines, fmt.Sprintf("%s（运行中）", truncateRunes(name, 34)))
					}
				}
			}
		}
	}
	if inbox != nil {
		for _, it := range inbox.Items {
			if (it.Kind == protocol.InboxKindAsk || it.Kind == protocol.InboxKindCronAsk) &&
				it.Target.Kind == protocol.InboxTargetKindSession && it.Target.Session != nil {
				sid := string(it.Target.Session.Id)
				if !approvalIDs[sid] {
					approvalIDs[sid] = true
					if len(approvalLines) < 3 {
						approvalLines = append(approvalLines, formatInboxPreviewLine(it, isEn))
					}
				}
			}
		}
	}
	if len(approvalIDs) > 0 {
		return navBadgeInfo{Count: len(approvalIDs), AmberBadge: true, BadgeLabel: "nav-projects-approval-badge", TooltipLines: approvalLines}
	}
	if workingCount > 0 {
		return navBadgeInfo{WorkingDot: true, BadgeLabel: "nav-projects-working-dot", TooltipLines: workingLines}
	}
	return navBadgeInfo{}
}

func buildNavTooltip(baseTitle string, info navBadgeInfo) string {
	if len(info.TooltipLines) == 0 {
		return baseTitle
	}
	return baseTitle + "\n" + strings.Join(info.TooltipLines, "\n")
}

func (s *Shell) heroTooltip(baseTitle string) string {
	return buildNavTooltip(baseTitle, s.navBadgeForRoute(RouteBoard))
}

func renderRailBadge(info navBadgeInfo, compact bool, p design.Palette) {
	topOff, rightOff := float32(2), float32(4)
	if compact {
		topOff, rightOff = 1, 1
	}
	if info.Count > 0 {
		badgeText := fmt.Sprintf("%d", info.Count)
		if info.Count > 99 {
			badgeText = "99+"
		}
		bg, fg := p.Wheat, p.BarkDark
		if info.Urgent {
			bg, fg = p.Accent, p.OnAccent
		} else if info.AmberBadge {
			bg, fg = p.Wheat, p.WarnInk
		}
		myui.Box().Label(info.BadgeLabel).Style(
			style.Position(style.Absolute), style.Top(topOff), style.Right(rightOff),
			style.Height(16), style.MinWidth(16), style.PaddingX(4), style.Radius(8),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Rail),
		).Children(func() {
			myui.Text(badgeText).Style(
				style.Font(design.DefaultTypography.Sans), style.FontSize(design.DefaultTypography.Size2XS.Size),
				style.FontWeight(design.FontWeightRegular), style.FontFeatures("tnum"), style.TextColor(fg), style.SingleLine(true),
			)
		})
		return
	}
	if info.WorkingDot {
		myui.Box().Label(info.BadgeLabel).Style(
			style.Position(style.Absolute), style.Top(topOff+2), style.Right(rightOff+2),
			style.Width(9), style.Height(9), style.Radius(5),
			style.Background(p.Leaf), style.BorderWidth(1.5), style.BorderColor(p.Rail),
		)
	}
}

// --- #076: Graceful disconnect/reconnect bottom banner with countdown & Retry Now ---

func reconnectBackoffSeconds(attempt int) int {
	steps := []int{5, 10, 15, 30}
	if attempt <= 1 {
		return steps[0]
	}
	if attempt-1 >= len(steps) {
		return steps[len(steps)-1]
	}
	return steps[attempt-1]
}

// ReconnectCountdownSeconds returns the remaining seconds before the next automatic reconnect attempt.
func (s *Shell) ReconnectCountdownSeconds() int {
	if s == nil || s.ReconnectCountdownSig == nil {
		return 0
	}
	return s.ReconnectCountdownSig.Peek()
}

func (s *Shell) invokeHook(get func() func(), fallback func()) {
	s.mu.RLock()
	fn := get()
	s.mu.RUnlock()
	if fn != nil {
		fn()
	} else if fallback != nil {
		fallback()
	}
}

func (s *Shell) onConnStatusChanged(status bridge.ConnectionStatus) {
	if s == nil {
		return
	}
	switch status {
	case bridge.ConnReady:
		s.mu.Lock()
		s.reconnectAttempt = 0
		s.reconnectNextAt = time.Time{}
		s.mu.Unlock()
		if s.ReconnectCountdownSig != nil && s.ReconnectCountdownSig.Peek() != 0 {
			s.ReconnectCountdownSig.Set(0)
		}
	case bridge.ConnFailed:
		s.mu.Lock()
		secs := 0
		if s.reconnectNextAt.IsZero() || !time.Now().Before(s.reconnectNextAt) {
			s.reconnectAttempt++
			secs = reconnectBackoffSeconds(s.reconnectAttempt)
			s.reconnectNextAt = time.Now().Add(time.Duration(secs) * time.Second)
		} else {
			secs = max(1, int(time.Until(s.reconnectNextAt).Seconds()+0.5))
		}
		startLoop := !s.reconnectLoopActive && platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil
		if startLoop {
			s.reconnectLoopActive = true
			if s.tasks == nil {
				s.tasks = kitcore.NewTaskGroup(context.Background())
			}
		}
		tg := s.tasks
		s.mu.Unlock()

		if s.ReconnectCountdownSig != nil {
			s.ReconnectCountdownSig.Set(secs)
		}
		if startLoop && tg != nil {
			tg.Go("shell-reconnect-countdown", s.runReconnectCountdownLoop)
		}
	case bridge.ConnReconnecting:
		if s.ReconnectCountdownSig != nil && s.ReconnectCountdownSig.Peek() != 0 {
			s.ReconnectCountdownSig.Set(0)
		}
	}
}

func (s *Shell) runReconnectCountdownLoop(ctx context.Context) {
	defer func() {
		s.mu.Lock()
		s.reconnectLoopActive = false
		s.mu.Unlock()
	}()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.Bridge == nil {
				return
			}
			st, _ := s.Bridge.Status()
			if st == bridge.ConnReady {
				s.Host.Update(func() {
					if s.ReconnectCountdownSig != nil {
						s.ReconnectCountdownSig.Set(0)
					}
				})
				return
			}
			if st != bridge.ConnFailed {
				continue
			}
			s.mu.RLock()
			nextAt := s.reconnectNextAt
			s.mu.RUnlock()
			rem := int(time.Until(nextAt).Seconds() + 0.5)
			s.Host.Update(func() {
				if s.ReconnectCountdownSig != nil {
					s.ReconnectCountdownSig.Set(max(0, rem))
				}
				if rem <= 0 {
					s.Reconnect()
				}
			})
		}
	}
}

// Disconnected tracks the same states as the shell's reconnect action.
func (s *Shell) Disconnected() bool {
	if s.ConnSig == nil {
		return false
	}
	status := s.ConnSig.Get()
	return status == bridge.ConnFailed || status == bridge.ConnReconnecting
}

func (s *Shell) renderReconnectBanner(p design.Palette, details *myui.Signal[bool]) {
	connStatus := s.ConnSig.Get()
	if connStatus != bridge.ConnFailed && connStatus != bridge.ConnReconnecting {
		return
	}
	countdown := 0
	if s.ReconnectCountdownSig != nil {
		countdown = s.ReconnectCountdownSig.Get()
	}
	_, connErr := s.Bridge.Status()
	isEn := s.LocaleCode() == "en"
	headline := s.formatReconnectHeadline(connStatus, connErr, countdown, isEn)
	retryNowLabel, bg, fg, iconName := "立即重试", p.BadSoft, p.Berry, "warn"
	if isEn {
		retryNowLabel = "Retry Now"
	}
	if connStatus == bridge.ConnReconnecting {
		bg, fg, iconName = p.WarnSoft, p.WarnInk, "refresh"
	}

	detailLabel := locales.ShellShowDiagnostics()
	if details.Get() {
		detailLabel = locales.CommonClose()
		myui.Column().Label("reconnect-details").Style(
			style.Width(style.Fill), style.NoShrink(true), style.Gap(4), style.Padding(10, 14), style.Background(bg),
		).Children(func() {
			design.Text(locales.ShellServiceDiagnostics(), design.RoleHeading, p)
			design.Text(formatConnLostMessage(s.Locale, connErr), design.RoleBody, p, style.Width(style.Fill), style.TextColor(fg))
		})
	}
	myui.Row().Label("connection-lost-banner").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.NoShrink(true),
		style.Align(style.Center), style.Gap(10), style.Padding(8, 14),
		style.Background(bg), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
		design.DefaultMotion.Transition(design.MotionFast, design.DefaultMotion.Out, func(tr *myui.Transition) {
			tr.Opacity, tr.Position = true, true
		}),
	).Children(func() {
		design.Icon(iconName, 14, fg)
		design.EllipsisText(
			headline, style.Grow(1), style.MinWidth(0),
			style.Font(design.DefaultTypography.Sans), style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightMedium), style.TextColor(fg),
		)
		design.ActionButtonWithIcon("retry", retryNowLabel, design.ButtonSecondary, p).
			Label("reconnect-retry-now").OnClick(func() { s.Reconnect() })
		design.ActionButton(detailLabel, design.ButtonGhost, p).
			Label("reconnect-diagnostics").OnClick(func() { details.Set(!details.Peek()) })
		design.ActionButton(locales.WebBasePlaceSettingsLabel(), design.ButtonGhost, p).
			OnClick(func() { s.Navigate(string(RouteSettings) + "/remote") })
	})
}

func (s *Shell) formatReconnectHeadline(st bridge.ConnectionStatus, connErr string, countdown int, isEn bool) string {
	if st == bridge.ConnReconnecting {
		if isEn {
			return "Reconnecting to local service... Draft preserved locally"
		}
		return "正在重新连接本地服务…草稿已本地保留"
	}
	base := formatConnLostMessage(s.Locale, connErr)
	if isEn {
		if countdown > 0 {
			return fmt.Sprintf("%s · Retrying in %ds · Draft preserved", base, countdown)
		}
		return base + " · Draft preserved"
	}
	if countdown > 0 {
		return fmt.Sprintf("%s · %ds 后自动重试 · 草稿已本地保留", base, countdown)
	}
	return base + " · 草稿已本地保留"
}
