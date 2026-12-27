package desktop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/locales"
)

// SetUpdater installs the active self-updater and wires state transitions to UI redraws.
func (s *Shell) SetUpdater(u *updater.Updater) {
	if s == nil || u == nil {
		return
	}
	s.WithLock(func() {
		s.Updater = u
	})
	u.OnChange(func(_ updater.UpdateSnapshot) {
		s.WakeFromBackground()
	})
}

// UpdateSnapshot returns the latest self-updater snapshot safely from any goroutine.
func (s *Shell) UpdateSnapshot() updater.UpdateSnapshot {
	if s == nil {
		return updater.UpdateSnapshot{Phase: updater.UpdateDisabled, CurrentVersion: "0.0.0"}
	}
	var u *updater.Updater
	s.WithRLock(func() {
		u = s.Updater
	})
	if u != nil {
		return u.Snapshot()
	}
	return updater.UpdateSnapshot{Phase: updater.UpdateDisabled, CurrentVersion: "0.0.0"}
}

// CheckForUpdates starts a non-blocking update check and returns the immediate snapshot.
func (s *Shell) CheckForUpdates() updater.UpdateSnapshot {
	if s == nil {
		return updater.UpdateSnapshot{Phase: updater.UpdateDisabled, CurrentVersion: "0.0.0"}
	}
	var u *updater.Updater
	s.WithRLock(func() {
		u = s.Updater
	})
	if u == nil || !u.HasFeed() {
		return s.UpdateSnapshot()
	}
	if u.BeginCheck() {
		s.Tasks().Go("update-check", func(ctx context.Context) {
			_, _ = u.RunCheck(ctx)
		})
	}
	return u.Snapshot()
}

// InstallUpdateAndRestart hands the staged update to the post-exit swap helper and
// requests graceful app exit so the new bundle replaces the running app and relaunches.
func (s *Shell) InstallUpdateAndRestart() error {
	if s == nil {
		return fmt.Errorf("updater unavailable")
	}
	var u *updater.Updater
	var onQuit func()
	s.WithRLock(func() {
		u = s.Updater
		onQuit = s.OnQuit
	})
	if u == nil {
		return fmt.Errorf("updater unavailable")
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
	var u *updater.Updater
	s.WithRLock(func() {
		u = s.Updater
	})
	tg := s.Tasks()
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
func (s *Shell) Commands() []design.CommandItem {
	catNav, catApp, catView, catAppearance, catDebug := locales.ShellCatNav(), locales.ShellCatApp(), locales.ShellCatView(), locales.ShellCatAppearance(), locales.ShellCatDebug()
	catIssue, catChannel, catRepo := locales.ShellCatIssue(), locales.ShellCatChannel(), locales.ShellCatRepo()
	titleInbox, titleStory, titleTheme, titleSidebar, titleShortcuts, titleQuickSwitch, titleDevTools :=
		locales.ShellCmdInbox(), locales.ShellCmdStory(), locales.ShellCmdTheme(), locales.ShellCmdSidebar(), locales.ShellCmdShortcuts(), locales.ShellCmdQuickSwitch(), locales.ShellCmdDevTools()
	titleVoiceCall, titleVoiceMute, titleKillSwitch := locales.ShellCmdVoiceCall(), locales.ShellCmdVoiceMute(), locales.ShellCmdKillSwitch()

	items := []design.CommandItem{
		{ID: "nav-dashboard", Title: locales.WebBasePlaceDashboardLabel(), Category: catNav, Icon: "log", Shortcut: FormatShortcut("Cmd+0"), Action: func() { s.Navigate(string(state.RouteDashboard)) }},
		{ID: "nav-channels", Title: locales.WebBasePlaceChatLabel(), Category: catNav, Icon: "chat", Shortcut: FormatShortcut("Cmd+1"), Action: func() { s.Navigate(string(state.RouteChannels)) }},
		{ID: "nav-board", Title: locales.WebBasePlaceIssuesLabel(), Category: catNav, Icon: "issues", Shortcut: FormatShortcut("Cmd+2"), Action: func() { s.Navigate(string(state.RouteBoard)) }},
		{ID: "nav-projects", Title: locales.WebBasePlaceWorkspaceName(), Category: catNav, Icon: "terminal", Shortcut: FormatShortcut("Cmd+3"), Action: func() { s.Navigate(string(state.RouteProjects)) }},
		{ID: "nav-notes", Title: locales.WebBasePlaceContentLabel(), Category: catNav, Icon: "notes", Shortcut: FormatShortcut("Cmd+4"), Action: func() { s.Navigate(string(state.RouteNotes)) }},
		{ID: "nav-media", Title: locales.MediaMediaLibrary(), Category: catNav, Icon: "media", Shortcut: FormatShortcut("Cmd+5"), Action: func() { s.Navigate(string(state.RouteMedia)) }},
		{ID: "nav-farm", Title: locales.WebBasePlaceFarmLabel(), Category: catNav, Icon: "farm", Shortcut: FormatShortcut("Cmd+6"), Action: func() { s.Navigate(string(state.RouteFarm)) }},
		{ID: "nav-runtimes", Title: locales.WebBasePlaceRuntimesLabel(), Category: catNav, Icon: "runtimes", Shortcut: FormatShortcut("Cmd+7"), Action: func() { s.Navigate(string(state.RouteRuntimes)) }},
		{ID: "nav-agents", Title: locales.WebBasePlaceTeamLabel(), Category: catNav, Icon: "agents", Shortcut: FormatShortcut("Cmd+8"), Action: func() { s.Navigate(string(state.RouteAgents)) }},
		{ID: "nav-story", Title: titleStory, Category: catNav, Icon: "catalog", Keywords: []string{"story", "storybook", "components", "组件", "设计系统"}, Action: func() { s.Navigate(string(state.RouteStory)) }},
		{ID: "nav-inbox", Title: titleInbox, Category: catNav, Icon: "inbox", Shortcut: FormatShortcut("Cmd+I"), Action: func() { s.Navigate(string(state.RouteInbox)) }},
		{ID: "nav-settings", Title: locales.WebBasePlaceSettingsLabel(), Category: catApp, Icon: "settings", Shortcut: FormatShortcut("Cmd+,"), Action: func() { s.Navigate(string(state.RouteSettings)) }},
		{ID: "open-quick-switcher", Title: titleQuickSwitch, Category: catNav, Icon: "search", Shortcut: FormatShortcut("Cmd+J"), Action: func() { s.TriggerQuickSwitcher() }},
		{ID: "open-shortcuts", Title: titleShortcuts, Category: catApp, Icon: "help", Shortcut: "?", Action: func() { s.OpenShortcutsModal() }},
		{ID: "toggle-theme", Title: titleTheme, Category: catAppearance, Icon: "appearance", Keywords: []string{"theme", "dark", "light", "深色", "浅色", "深浅色", "主题"}, Action: func() { s.ToggleTheme() }},
		{ID: "toggle-sidebar", Title: titleSidebar, Category: catView, Icon: "sidebar", Shortcut: FormatShortcut("Cmd+B"), Action: func() { s.ToggleSidebar() }},
		{ID: "toggle-split", Title: locales.ShellSplitPane(), Category: catView, Icon: "sidebarRight", Shortcut: FormatShortcut("Cmd+\\"), Action: func() { s.ToggleSplitPane() }},
		{ID: "toggle-voice-call", Title: titleVoiceCall, Category: catApp, Icon: "call", Shortcut: FormatShortcut("Cmd+Shift+V"), Keywords: []string{"voice", "moss", "live", "call", "语音", "通话"}, Action: func() { s.ToggleVoiceCall(string(s.CurrentRoute())) }},
		{ID: "toggle-voice-mute", Title: titleVoiceMute, Category: catApp, Icon: "audio", Shortcut: FormatShortcut("Cmd+Shift+M"), Keywords: []string{"mute", "mic", "静音", "麦克风"}, Action: func() { s.ToggleVoiceMute() }},
		{ID: "computer-emergency-stop", Title: titleKillSwitch, Category: catApp, Icon: "cross", Shortcut: FormatShortcut("Cmd+Shift+."), Keywords: []string{"stop", "kill", "computer", "紧急停止", "急停", "接管"}, Action: func() { s.EmergencyStopComputerAndVoiceTask() }},
	}
	items = append(items, s.workbenchActionCommands()...)
	if s.DebugEnabled {
		items = append(items, design.CommandItem{
			ID: "nav-dev", Title: titleDevTools, Category: catDebug, Icon: "bug",
			Action: func() { s.Navigate(string(state.RouteDev)) },
		})
	}

	if s.Store != nil {
		if s.Store.Board != nil {
			board := s.Store.Board.Peek()
			for _, iss := range board.Issues {
				id := string(iss.Id)
				title := fmt.Sprintf("#%d %s", iss.Number, iss.Title)
				items = append(items, design.CommandItem{
					ID: "issue-" + id, Title: title, Category: catIssue, Icon: "issues", Keywords: []string{fmt.Sprintf("#%d", iss.Number)},
					Action: func() { s.OpenTarget(state.RouteBoard, id) },
				})
			}
			for _, rh := range board.RepoHealth {
				if strings.TrimSpace(rh.Repo) == "" {
					continue
				}
				repoName := rh.Repo
				items = append(items, design.CommandItem{
					ID: "repo-" + repoName, Title: repoName, Category: catRepo, Icon: "terminal",
					Action: func() { s.OpenTarget(state.RouteProjects, repoName) },
				})
			}
		}
		if s.Store.Collab != nil {
			if collab := s.Store.Collab.Peek(); collab.Chat != nil {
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
					items = append(items, design.CommandItem{
						ID: "channel-" + chID, Title: "#" + label, Category: catChannel, Icon: "chat", Shortcut: chID,
						Action: func() { s.OpenTarget(state.RouteChannels, chID) },
					})
				}
			}
		}
	}
	return items
}

// --- #037: Expanded Cmd+K Command Palette workbench actions ---

func (s *Shell) workbenchActionCommands() []design.CommandItem {
	catAction, catApp := locales.ShellActions(), locales.ShellApp()
	newID := "action-new-chat"
	newKeywords := []string{"new", "chat", "session", "conversation", "新建", "对话", "会话"}
	if s.CurrentRoute() == state.RouteNotes {
		newID = "action-new-note"
		newKeywords = []string{"new", "note", "新建", "笔记"}
	}
	return []design.CommandItem{
		{
			ID: newID, Title: s.NewLabel(), Category: catAction, Icon: "add",
			Shortcut: FormatShortcut("Cmd+N"),
			Keywords: newKeywords,
			Action:   s.NewItem,
		},
		{
			ID: "action-share-card", Title: locales.ShellCreateShareCard(), Category: catAction, Icon: "image",
			Keywords: []string{"share", "card", "watermark", "export", "png", "分享", "卡片", "水印"},
			Action:   func() { s.invokeHook(func() func() { return s.OnCreateShareCard }, nil) },
		},
		{
			ID: "action-clear-outbox", Title: locales.ShellClearConnectorOutbox(), Category: catAction, Icon: "delete",
			Keywords: []string{"clear", "outbox", "connector", "queue", "wechat", "feishu", "清理", "待发", "未投递", "渠道"},
			Action: func() {
				s.invokeHook(func() func() { return s.OnClearOutbox }, func() { s.Navigate(string(state.RouteSettings) + "/connectors") })
			},
		},
		{
			ID: "action-compact-context", Title: locales.ShellCompactContext(), Category: catAction, Icon: "collapse",
			Keywords: []string{"compact", "context", "token", "memory", "压缩", "上下文"},
			Action:   func() { s.invokeHook(func() func() { return s.OnCompactContext }, nil) },
		},
		{
			ID: "action-check-updates", Title: locales.ShellCheckForUpdates(), Category: catApp, Icon: "update",
			Keywords: []string{"update", "upgrade", "version", "release", "检查", "更新", "版本"},
			Action: func() {
				snap := s.CheckForUpdates()
				switch snap.Phase {
				case updater.UpdateReady:
					s.NotifyInfo(locales.ShellUpdateReady2(), fmt.Sprintf(locales.ShellVSIsReadyTo(), snap.NextVersion))
				case updater.UpdateDisabled:
					s.NotifyInfo(locales.ShellUpdates(), locales.ShellNoUpdateFeedConfigured())
				default:
					s.NotifyInfo(locales.ShellCheckingForUpdates(), fmt.Sprintf(locales.ShellCurrentVersionVS(), snap.CurrentVersion))
				}
			},
		},
	}
}
