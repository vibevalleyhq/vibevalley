package shell

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// SetUpdater installs the active self-updater and wires state transitions to UI redraws.
func (s *Shell) SetUpdater(u *updater.Updater) {
	if s == nil || u == nil {
		return
	}
	snap := u.Snapshot()
	s.mu.Lock()
	s.Updater = u
	s.UpdateState = snap
	s.mu.Unlock()
	u.OnChange(func(next updater.UpdateSnapshot) {
		s.mu.Lock()
		s.UpdateState = next
		s.mu.Unlock()
		s.WakeFromBackground()
	})
}

// UpdateSnapshot returns the latest self-updater snapshot safely from any goroutine.
func (s *Shell) UpdateSnapshot() updater.UpdateSnapshot {
	if s == nil {
		return updater.UpdateSnapshot{Phase: updater.UpdateDisabled, CurrentVersion: "0.0.0"}
	}
	s.mu.RLock()
	u := s.Updater
	st := s.UpdateState
	s.mu.RUnlock()
	if u != nil {
		return u.Snapshot()
	}
	return st
}

// CheckForUpdates starts a non-blocking update check and returns the immediate snapshot.
func (s *Shell) CheckForUpdates() updater.UpdateSnapshot {
	if s == nil {
		return updater.UpdateSnapshot{Phase: updater.UpdateDisabled, CurrentVersion: "0.0.0"}
	}
	s.mu.Lock()
	u := s.Updater
	if s.tasks == nil {
		s.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := s.tasks
	s.mu.Unlock()
	if u == nil || !u.HasFeed() {
		return s.UpdateSnapshot()
	}
	if u.BeginCheck() {
		tg.Go("update-check", func(ctx context.Context) {
			_, _ = u.RunCheck(ctx)
		})
	}
	return u.Snapshot()
}

// InstallUpdateAndRestart hands the staged update to the post-exit swap helper and
// requests graceful app exit so the new bundle replaces the running app and relaunches.
func (s *Shell) InstallUpdateAndRestart() error {
	if s == nil {
		return errors.New("updater unavailable")
	}
	s.mu.RLock()
	u := s.Updater
	onQuit := s.OnQuit
	s.mu.RUnlock()
	if u == nil {
		return errors.New("updater unavailable")
	}
	if err := u.InstallUpdate(true); err != nil {
		return err
	}
	if onQuit != nil {
		onQuit()
	}
	return nil
}

// StartAutoUpdateLoop schedules periodic silent update checks when a feed is configured.
func (s *Shell) StartAutoUpdateLoop(ctx context.Context, initialDelay, interval time.Duration) {
	if s == nil {
		return
	}
	s.mu.RLock()
	u := s.Updater
	tg := s.tasks
	s.mu.RUnlock()
	if u == nil || !u.HasFeed() || tg == nil {
		return
	}
	if interval <= 0 {
		interval = 30 * time.Minute
	}
	tg.Go("update-auto-check", func(taskCtx context.Context) {
		runCtx := taskCtx
		if ctx != nil {
			var cancel context.CancelFunc
			runCtx, cancel = context.WithCancel(taskCtx)
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
		}
		if initialDelay > 0 {
			timer := time.NewTimer(initialDelay)
			select {
			case <-runCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		_, _ = u.CheckAndStage(runCtx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				_, _ = u.CheckAndStage(runCtx)
			}
		}
	})
}

// Navigate switches the active route and optional sub-route (e.g. "/settings/remote").
func (s *Shell) Navigate(path string) {
	s.navigate(path, false)
}

func (s *Shell) navigate(path string, retainSource bool) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	s.navigationEpoch.Add(1)
	s.mu.Lock()
	if !retainSource {
		s.sources = nil
	}
	prevRoute := s.Route
	switch {
	case strings.HasPrefix(p, "/dashboard"):
		s.Route = RouteDashboard
		s.SubRoute = strings.TrimPrefix(p, "/dashboard")
	case strings.HasPrefix(p, "/board"), strings.HasPrefix(p, "/issues"):
		s.Route = RouteBoard
		s.SubRoute = strings.TrimPrefix(strings.TrimPrefix(p, "/board"), "/issues")
	case strings.HasPrefix(p, "/projects"), strings.HasPrefix(p, "/repos"), strings.HasPrefix(p, "/workspace"):
		s.Route = RouteProjects
		s.SubRoute = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(p, "/projects"), "/repos"), "/workspace")
	case strings.HasPrefix(p, "/sessions"), strings.HasPrefix(p, "/terminal"):
		s.Route = RouteSessions
		s.SubRoute = strings.TrimPrefix(strings.TrimPrefix(p, "/sessions"), "/terminal")
	case strings.HasPrefix(p, "/channels"), strings.HasPrefix(p, "/chat"):
		s.Route = RouteChannels
		s.SubRoute = strings.TrimPrefix(strings.TrimPrefix(p, "/channels"), "/chat")
	case strings.HasPrefix(p, "/inbox"):
		s.Route = RouteInbox
		s.SubRoute = strings.TrimPrefix(p, "/inbox")
	case strings.HasPrefix(p, "/notes"):
		s.Route = RouteNotes
		s.SubRoute = strings.TrimPrefix(p, "/notes")
	case strings.HasPrefix(p, "/media"), strings.HasPrefix(p, "/library"):
		s.Route = RouteMedia
		s.SubRoute = strings.TrimPrefix(strings.TrimPrefix(p, "/media"), "/library")
	case strings.HasPrefix(p, "/farm"):
		s.Route = RouteFarm
		s.SubRoute = strings.TrimPrefix(p, "/farm")
	case strings.HasPrefix(p, "/runtimes"):
		s.Route = RouteRuntimes
		s.SubRoute = strings.TrimPrefix(p, "/runtimes")
	case strings.HasPrefix(p, "/agents"), strings.HasPrefix(p, "/team"):
		s.Route = RouteAgents
		s.SubRoute = strings.TrimPrefix(strings.TrimPrefix(p, "/agents"), "/team")
	case strings.HasPrefix(p, "/story"):
		s.Route = RouteStory
		s.SubRoute = strings.TrimPrefix(p, "/story")
	case strings.HasPrefix(p, "/settings"):
		s.Route = RouteSettings
		s.SubRoute = strings.TrimPrefix(p, "/settings")
	case strings.HasPrefix(p, "/devtools"):
		s.Route = RouteDevTools
		s.SubRoute = strings.TrimPrefix(p, "/devtools")
	default:
		s.Route = RouteBoard
		s.SubRoute = p
	}
	nextRoute := s.Route
	s.mu.Unlock()
	s.onRouteNavigated(prevRoute, nextRoute)
	if s.OnNewLabel != nil && prevRoute != nextRoute {
		s.OnNewLabel(s.NewLabel())
	}
	s.BumpChrome()
}

// SetTheme switches light/dark/system palette immediately.
func (s *Shell) SetTheme(choice string) {
	s.mu.Lock()
	s.ThemeChoice = choice
	dark := choice == "dark"
	if choice == "system" {
		dark = platform.DetectCapabilities().SystemDark
	}
	s.Env.SetDark(dark)
	if s.Store != nil && s.Store.Dark != nil {
		s.Store.Dark.Set(dark)
	}
	s.mu.Unlock()
	s.BumpChrome()
}

// ToggleTheme flips between dark and light palettes.
func (s *Shell) ToggleTheme() {
	if s.Env.Palette.Dark {
		s.SetTheme("light")
	} else {
		s.SetTheme("dark")
	}
}

// ToggleCommandPalette opens or closes the global Cmd+K command palette.
func (s *Shell) ToggleCommandPalette() {
	next := !s.PaletteState.Open.Peek()
	if next {
		s.PaletteState.Query.Set("")
		s.PaletteState.Selected.Set(0)
	}
	s.PaletteState.Open.Set(next)
}

// Commands builds the current command palette action catalog (localized + dynamic Bridge entities).
func (s *Shell) Commands() []widgets.CommandItem {
	isEn := s.LocaleCode() == "en"
	catNav, catApp, catView, catAppearance, catDebug := "导航", "应用", "视图", "外观", "调试"
	catIssue, catChannel, catRepo := "工单", "频道", "项目"
	titleInbox, titleStory, titleTheme, titleSidebar, titleShortcuts, titleQuickSwitch, titleDevTools :=
		"收件箱", "组件", "切换浅色 / 深色主题", "切换左侧栏", "快捷键一览", "快切频道 / 会话", "开发者工具"
	titleVoiceCall, titleVoiceMute, titleKillSwitch := "切换实时语音通话", "切换语音静音", "紧急停止桌面接管"
	if isEn {
		catNav, catApp, catView, catAppearance, catDebug = "Navigate", "App", "View", "Appearance", "Debug"
		catIssue, catChannel, catRepo = "Issue", "Channel", "Project"
		titleInbox, titleStory, titleTheme, titleSidebar, titleShortcuts, titleQuickSwitch, titleDevTools =
			"Inbox", "Story", "Toggle Light / Dark Theme", "Toggle Sidebar", "Keyboard Shortcuts", "Quick Switcher", "Open DevTools"
		titleVoiceCall, titleVoiceMute, titleKillSwitch = "Toggle Live Voice Call", "Toggle Voice Mute", "Emergency Stop Desktop Control"
	}

	items := []widgets.CommandItem{
		{ID: "nav-dashboard", Title: locales.WebBasePlaceDashboardLabel(), Category: catNav, Icon: "dashboard", Shortcut: FormatShortcut("Cmd+0"), Action: func() { s.Navigate(string(RouteDashboard)) }},
		{ID: "nav-channels", Title: locales.WebBasePlaceChatLabel(), Category: catNav, Icon: "chat", Shortcut: FormatShortcut("Cmd+1"), Action: func() { s.Navigate(string(RouteChannels)) }},
		{ID: "nav-board", Title: locales.WebBasePlaceIssuesLabel(), Category: catNav, Icon: "issues", Shortcut: FormatShortcut("Cmd+2"), Action: func() { s.Navigate(string(RouteBoard)) }},
		{ID: "nav-projects", Title: locales.WebBasePlaceWorkspaceName(), Category: catNav, Icon: "terminal", Shortcut: FormatShortcut("Cmd+3"), Action: func() { s.Navigate(string(RouteProjects)) }},
		{ID: "nav-sessions", Title: locales.DashboardRuns(), Category: catNav, Icon: "clock", Shortcut: FormatShortcut("Cmd+4"), Action: func() { s.Navigate(string(RouteSessions)) }},
		{ID: "nav-notes", Title: locales.WebBasePlaceContentLabel(), Category: catNav, Icon: "notes", Shortcut: FormatShortcut("Cmd+5"), Action: func() { s.Navigate(string(RouteNotes)) }},
		{ID: "nav-media", Title: locales.MediaMediaLibrary(), Category: catNav, Icon: "media", Shortcut: FormatShortcut("Cmd+6"), Action: func() { s.Navigate(string(RouteMedia)) }},
		{ID: "nav-farm", Title: locales.WebBasePlaceFarmLabel(), Category: catNav, Icon: "farm", Shortcut: FormatShortcut("Cmd+7"), Action: func() { s.Navigate(string(RouteFarm)) }},
		{ID: "nav-runtimes", Title: locales.WebBasePlaceRuntimesLabel(), Category: catNav, Icon: "runtimes", Shortcut: FormatShortcut("Cmd+8"), Action: func() { s.Navigate(string(RouteRuntimes)) }},
		{ID: "nav-agents", Title: locales.WebBasePlaceTeamLabel(), Category: catNav, Icon: "agents", Shortcut: FormatShortcut("Cmd+9"), Action: func() { s.Navigate(string(RouteAgents)) }},
		{ID: "nav-story", Title: titleStory, Category: catNav, Icon: "catalog", Keywords: []string{"story", "storybook", "components", "组件", "设计系统"}, Action: func() { s.Navigate(string(RouteStory)) }},
		{ID: "nav-inbox", Title: titleInbox, Category: catNav, Icon: "inbox", Shortcut: FormatShortcut("Cmd+I"), Action: func() { s.Navigate(string(RouteInbox)) }},
		{ID: "nav-settings", Title: locales.WebBasePlaceSettingsLabel(), Category: catApp, Icon: "settings", Shortcut: FormatShortcut("Cmd+,"), Action: func() { s.Navigate(string(RouteSettings)) }},
		{ID: "open-quick-switcher", Title: titleQuickSwitch, Category: catNav, Icon: "search", Shortcut: FormatShortcut("Cmd+J"), Action: func() { s.TriggerQuickSwitcher() }},
		{ID: "open-shortcuts", Title: titleShortcuts, Category: catApp, Icon: "help", Shortcut: "?", Action: func() { s.OpenShortcutsModal() }},
		{ID: "toggle-theme", Title: titleTheme, Category: catAppearance, Icon: "appearance", Keywords: []string{"theme", "dark", "light", "深色", "浅色", "深浅色", "主题"}, Action: func() { s.ToggleTheme() }},
		{ID: "toggle-sidebar", Title: titleSidebar, Category: catView, Icon: "sidebar", Shortcut: FormatShortcut("Cmd+B"), Action: func() { s.ToggleSidebar() }},
		{ID: "toggle-split", Title: locales.ShellSplitPane(), Category: catView, Icon: "sidebarRight", Shortcut: FormatShortcut("Cmd+\\"), Action: func() { s.ToggleSplitPane() }},
		{ID: "toggle-voice-call", Title: titleVoiceCall, Category: catApp, Icon: "call", Shortcut: FormatShortcut("Cmd+Shift+V"), Keywords: []string{"voice", "moss", "live", "call", "语音", "通话"}, Action: func() { s.ToggleVoiceCall(string(s.Route)) }},
		{ID: "toggle-voice-mute", Title: titleVoiceMute, Category: catApp, Icon: "audio", Shortcut: FormatShortcut("Cmd+Shift+M"), Keywords: []string{"mute", "mic", "静音", "麦克风"}, Action: func() { s.ToggleVoiceMute() }},
		{ID: "computer-emergency-stop", Title: titleKillSwitch, Category: catApp, Icon: "cross", Shortcut: FormatShortcut("Cmd+Shift+."), Keywords: []string{"stop", "kill", "computer", "紧急停止", "急停", "接管"}, Action: func() { s.EmergencyStopComputerAndVoiceTask() }},
	}
	items = append(items, s.workbenchActionCommands()...)
	if s.DebugEnabled {
		items = append(items, widgets.CommandItem{
			ID: "nav-devtools", Title: titleDevTools, Category: catDebug, Icon: "bug",
			Action: func() { s.Navigate(string(RouteDevTools)) },
		})
	}

	if s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			for _, iss := range board.Issues {
				id := string(iss.Id)
				title := fmt.Sprintf("#%d %s", iss.Number, iss.Title)
				items = append(items, widgets.CommandItem{
					ID: "issue-" + id, Title: title, Category: catIssue, Icon: "issues", Keywords: []string{fmt.Sprintf("#%d", iss.Number)},
					Action: func() { s.OpenTarget(RouteBoard, id) },
				})
			}
			for _, rh := range board.RepoHealth {
				if strings.TrimSpace(rh.Repo) == "" {
					continue
				}
				repoName := rh.Repo
				items = append(items, widgets.CommandItem{
					ID: "repo-" + repoName, Title: repoName, Category: catRepo, Icon: "repos",
					Action: func() { s.OpenTarget(RouteProjects, repoName) },
				})
			}
		}
		if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
			for _, ch := range collab.Chat.Channels {
				if ch.Archived != nil {
					continue
				}
				chID := ch.Id
				label := strings.TrimSpace(ch.Title)
				if label == "" && ch.Name != nil {
					label = strings.TrimSpace(*ch.Name)
				}
				if label == "" {
					label = chID
				}
				items = append(items, widgets.CommandItem{
					ID: "channel-" + chID, Title: "#" + label, Category: catChannel, Icon: "chat", Shortcut: chID,
					Action: func() { s.OpenTarget(RouteChannels, chID) },
				})
			}
		}
	}
	return items
}

// --- #037: Expanded Cmd+K Command Palette workbench actions ---

func (s *Shell) workbenchActionCommands() []widgets.CommandItem {
	isEn := s.LocaleCode() == "en"
	pick := func(zh, en string) string {
		if isEn {
			return en
		}
		return zh
	}
	catAction, catApp := pick("动作", "Actions"), pick("应用", "App")
	newID := "action-new-chat"
	newKeywords := []string{"new", "chat", "session", "conversation", "新建", "对话", "会话"}
	if s.Route == RouteNotes {
		newID = "action-new-note"
		newKeywords = []string{"new", "note", "新建", "笔记"}
	}
	return []widgets.CommandItem{
		{
			ID: newID, Title: s.NewLabel(), Category: catAction, Icon: "add",
			Shortcut: FormatShortcut("Cmd+N"),
			Keywords: newKeywords,
			Action:   s.NewItem,
		},
		{
			ID: "action-share-card", Title: pick("生成当前回复分享卡片", "Create Share Card"), Category: catAction, Icon: "share",
			Keywords: []string{"share", "card", "watermark", "export", "png", "分享", "卡片", "水印"},
			Action:   func() { s.invokeHook(func() func() { return s.OnCreateShareCard }, nil) },
		},
		{
			ID: "action-clear-outbox", Title: pick("清理渠道未投递消息", "Clear Connector Outbox"), Category: catAction, Icon: "delete",
			Keywords: []string{"clear", "outbox", "connector", "queue", "wechat", "feishu", "清理", "待发", "未投递", "渠道"},
			Action: func() {
				s.invokeHook(func() func() { return s.OnClearOutbox }, func() { s.Navigate(string(RouteSettings) + "/connectors") })
			},
		},
		{
			ID: "action-compact-context", Title: pick("压缩当前上下文", "Compact Context"), Category: catAction, Icon: "collapse",
			Keywords: []string{"compact", "context", "token", "memory", "压缩", "上下文"},
			Action:   func() { s.invokeHook(func() func() { return s.OnCompactContext }, nil) },
		},
		{
			ID: "action-check-updates", Title: pick("检查更新", "Check for Updates"), Category: catApp, Icon: "update",
			Keywords: []string{"update", "upgrade", "version", "release", "检查", "更新", "版本"},
			Action: func() {
				snap := s.CheckForUpdates()
				switch snap.Phase {
				case updater.UpdateReady:
					s.NotifyInfo(pick("新版本已就绪", "Update ready"), fmt.Sprintf(pick("v%s 已下载，可随时重启安装", "v%s is ready to install"), snap.NextVersion))
				case updater.UpdateDisabled:
					s.NotifyInfo(pick("检查更新", "Updates"), pick("当前未配置更新源", "No update feed configured"))
				default:
					s.NotifyInfo(pick("正在检查更新", "Checking for updates"), fmt.Sprintf(pick("当前版本 v%s", "Current version v%s"), snap.CurrentVersion))
				}
			},
		},
	}
}
