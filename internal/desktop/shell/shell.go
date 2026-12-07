// Package shell is Layer 3 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It provides reactive signal-driven window chrome on mygo@v1.0.0-beta.4, navigation rail, 2-pane split
// layout, command palette, shortcuts, single dismissible LayerStack, OpeningView boot curtain, closed
// exhaustive HostOp dispatch (all 55 ops), theme/motion policy, and global voice controller.
package shell

import (
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/workspace"
	kitui "vibevalley.dev/vibevalley/kit/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// RouteID identifies one top-level workbench destination in the left rail.
type RouteID string

const (
	RouteBoard    RouteID = "/board"
	RouteSessions RouteID = "/sessions"
	RouteChannels RouteID = "/channels"
	RouteInbox    RouteID = "/inbox"
	RouteNotes    RouteID = "/notes"
	RouteMedia    RouteID = "/media"
	RouteFarm     RouteID = "/farm"
	RouteSettings RouteID = "/settings"
	RouteDevTools RouteID = "/devtools"
)

// NavItem describes one entry in the left navigation rail.
type NavItem struct {
	Route RouteID
	Icon  string
	Label string
}

// DefaultNavItems lists VibeValley's primary workbench destinations.
var DefaultNavItems = []NavItem{
	{Route: RouteBoard, Icon: "issues", Label: "Board"},
	{Route: RouteSessions, Icon: "terminal", Label: "Sessions"},
	{Route: RouteChannels, Icon: "chat", Label: "Channels"},
	{Route: RouteInbox, Icon: "inbox", Label: "Inbox"},
	{Route: RouteNotes, Icon: "notes", Label: "Notes"},
	{Route: RouteMedia, Icon: "media", Label: "Media"},
	{Route: RouteFarm, Icon: "farm", Label: "Farm"},
	{Route: RouteSettings, Icon: "settings", Label: "Settings"},
}

// Shell owns reactive window-level workbench state without importing internal/desktop/views.
type Shell struct {
	mu sync.RWMutex

	Bridge      *bridge.Bridge
	Host        *platform.Host
	Env         *kitui.Environment
	Applets     *platform.AppletRegistry
	Updater     *platform.Updater
	UpdateState platform.UpdateSnapshot
	Voice       *VoiceController
	Island      *platform.IslandController
	Toasts      *widgets.ToastStack
	Workspace   *workspace.Layout

	// Reactive UI signals driving fine-grained updates in mygo@v1.0.0-beta.4.
	Rev            *myui.Signal[uint64]
	Route          RouteID
	SubRoute       string
	ThemeChoice    string // "light" | "dark" | "system"
	Locale         protocol.Locale
	SidebarOpen    bool
	SplitPaneOpen  bool
	SplitRatio     float32
	OpeningVisible bool
	IslandMode     platform.IslandMode
	DebugEnabled   bool
	PaletteState   *widgets.CommandPaletteState
	DioramaClockMS *int64

	// View hooks injected by Layer 4 (views) or cmd/vibevalley.
	RenderMainView  func(s *Shell)
	RenderSplitPane func(s *Shell)
	OnOpenTerminal  func(cwd string)
	OnOpenFile      func(path string, line int)
	OnQuit          func()
}

// NewShell constructs a Shell with sensible defaults.
func NewShell(b *bridge.Bridge, host *platform.Host, dark bool) *Shell {
	if b == nil {
		b = bridge.NewBridge(nil)
	}
	if host == nil {
		host = platform.NewHost()
	}
	themeChoice := "light"
	if dark {
		themeChoice = "dark"
	}
	sh := &Shell{
		Bridge:         b,
		Host:           host,
		Env:            kitui.NewEnvironment(dark),
		Applets:        platform.NewAppletRegistry(),
		Updater:        &platform.Updater{CurrentVersion: "0.1.0-mygo"},
		UpdateState:    platform.UpdateSnapshot{Phase: platform.UpdateIdle, CurrentVersion: "0.1.0-mygo"},
		Voice:          NewVoiceController(),
		Toasts:         widgets.NewToastStack(),
		Workspace:      &workspace.Layout{},
		Rev:            myui.NewSignal[uint64](1),
		Route:          RouteBoard,
		ThemeChoice:    themeChoice,
		Locale:         protocol.LocaleZh,
		SidebarOpen:    true,
		SplitRatio:     0.65,
		OpeningVisible: true,
		IslandMode:     platform.IslandHidden,
		DebugEnabled:   os.Getenv("VIBEVALLEY_DEBUG") == "1",
		PaletteState:   widgets.NewCommandPaletteState(),
	}
	sh.Island = platform.NewIslandController(host, func(issueID string) {
		sh.OpenIslandTarget(issueID)
	}, func() {
		sh.WakeFromBackground()
	})
	return sh
}

// OpenIslandTarget focuses the main window (when live) and navigates to the clicked Dynamic Island target.
func (s *Shell) OpenIslandTarget(issueID string) {
	if s.Host != nil {
		if win := s.Host.MainWindow(); win != nil && platform.IsAppRunning() {
			win.Show()
			win.Focus()
		}
	}
	if issueID == "voice:active" {
		s.Navigate(string(RouteInbox))
		return
	}
	if strings.HasPrefix(issueID, "sess") || strings.Contains(issueID, ":") {
		s.Navigate(string(RouteSessions) + "/" + issueID)
		return
	}
	s.Navigate(string(RouteBoard) + "/" + issueID)
}

// SyncIsland projects the latest StateFeed slices and Voice state into the Dynamic Island controller.
func (s *Shell) SyncIsland() platform.GlancePulse {
	if s == nil || s.Island == nil || s.Bridge == nil {
		return platform.GlancePulse{Kind: platform.PulseNone}
	}
	s.mu.RLock()
	isEn := s.Locale == protocol.LocaleEn
	s.mu.RUnlock()
	glance := platform.BuildGlanceFromSlices(
		s.Bridge.Board(),
		s.Bridge.Sessions(),
		s.Bridge.Inbox(),
		s.Voice != nil && s.Voice.Snapshot().Active,
		s.Island.Settings(),
		isEn,
	)
	return s.Island.ApplyGlance(glance)
}

// Bump triggers a reactive UI rebuild on the UI thread.
func (s *Shell) Bump() {
	if s.Rev != nil {
		s.Rev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s.Host != nil {
		s.Host.Invalidate()
	}
}

// WakeFromBackground safely schedules a UI rebuild from any non-UI goroutine
// (e.g. StateFeed slice subscriptions or SSE streams) without mutating UI-thread
// reactive signals off-thread.
func (s *Shell) WakeFromBackground() {
	if s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			s.Bump()
		})
	}
}

// Navigate switches the active route and optional sub-route (e.g. "/settings/remote").
func (s *Shell) Navigate(path string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	s.mu.Lock()
	switch {
	case strings.HasPrefix(p, "/board"), strings.HasPrefix(p, "/issues"):
		s.Route = RouteBoard
		s.SubRoute = strings.TrimPrefix(p, "/board")
	case strings.HasPrefix(p, "/sessions"), strings.HasPrefix(p, "/terminal"):
		s.Route = RouteSessions
		s.SubRoute = strings.TrimPrefix(p, "/sessions")
	case strings.HasPrefix(p, "/channels"), strings.HasPrefix(p, "/chat"):
		s.Route = RouteChannels
		s.SubRoute = strings.TrimPrefix(p, "/channels")
	case strings.HasPrefix(p, "/inbox"):
		s.Route = RouteInbox
		s.SubRoute = strings.TrimPrefix(p, "/inbox")
	case strings.HasPrefix(p, "/notes"):
		s.Route = RouteNotes
		s.SubRoute = strings.TrimPrefix(p, "/notes")
	case strings.HasPrefix(p, "/media"), strings.HasPrefix(p, "/library"):
		s.Route = RouteMedia
		s.SubRoute = strings.TrimPrefix(p, "/media")
	case strings.HasPrefix(p, "/farm"):
		s.Route = RouteFarm
		s.SubRoute = strings.TrimPrefix(p, "/farm")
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
	s.mu.Unlock()
	s.Bump()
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
	s.mu.Unlock()
	s.Bump()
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
	next := !s.PaletteState.Open.Get()
	if next {
		s.PaletteState.Query.Set("")
		s.PaletteState.Selected.Set(0)
	}
	s.PaletteState.Open.Set(next)
	s.Bump()
}

// Commands builds the current command palette action catalog.
func (s *Shell) Commands() []widgets.CommandItem {
	items := []widgets.CommandItem{
		{ID: "nav-board", Title: "Go to Board & Issues", Category: "Navigate", Icon: "issues", Shortcut: "Cmd+1", Action: func() { s.Navigate(string(RouteBoard)) }},
		{ID: "nav-sessions", Title: "Go to Sessions & Terminal", Category: "Navigate", Icon: "terminal", Shortcut: "Cmd+2", Action: func() { s.Navigate(string(RouteSessions)) }},
		{ID: "nav-channels", Title: "Go to Channels & Chat", Category: "Navigate", Icon: "chat", Shortcut: "Cmd+3", Action: func() { s.Navigate(string(RouteChannels)) }},
		{ID: "nav-inbox", Title: "Go to Inbox", Category: "Navigate", Icon: "inbox", Shortcut: "Cmd+4", Action: func() { s.Navigate(string(RouteInbox)) }},
		{ID: "nav-notes", Title: "Go to Notes & Base", Category: "Navigate", Icon: "notes", Shortcut: "Cmd+5", Action: func() { s.Navigate(string(RouteNotes)) }},
		{ID: "nav-media", Title: "Go to Media Library", Category: "Navigate", Icon: "media", Shortcut: "Cmd+6", Action: func() { s.Navigate(string(RouteMedia)) }},
		{ID: "nav-farm", Title: "Go to Pixelcore Farm", Category: "Navigate", Icon: "farm", Shortcut: "Cmd+7", Action: func() { s.Navigate(string(RouteFarm)) }},
		{ID: "nav-settings", Title: "Open Settings", Category: "App", Icon: "settings", Shortcut: "Cmd+,", Action: func() { s.Navigate(string(RouteSettings)) }},
		{ID: "toggle-theme", Title: "Toggle Light / Dark Theme", Category: "Appearance", Icon: "appearance", Action: func() { s.ToggleTheme() }},
		{ID: "toggle-sidebar", Title: "Toggle Sidebar", Category: "View", Icon: "sidebar", Shortcut: "Cmd+B", Action: func() { s.SidebarOpen = !s.SidebarOpen; s.Bump() }},
		{ID: "toggle-split", Title: "Toggle Split Pane", Category: "View", Icon: "sidebarRight", Shortcut: "Cmd+\\", Action: func() { s.SplitPaneOpen = !s.SplitPaneOpen; s.Bump() }},
	}
	if s.DebugEnabled {
		items = append(items, widgets.CommandItem{
			ID: "nav-devtools", Title: "Open DevTools", Category: "Debug", Icon: "bug",
			Action: func() { s.Navigate(string(RouteDevTools)) },
		})
	}
	return items
}

// View builds the root reactive mygo/ui tree for the VibeValley desktop shell.
func (s *Shell) View() {
	myui.Dynamic(func() {
		_ = s.Rev.Get()
		s.Env.BeginFrame()
		p := s.Env.Palette

		connStatus, connErr := s.Bridge.Status()
		if connStatus == bridge.ConnReady && s.OpeningVisible {
			s.OpeningVisible = false
		}

		myui.Row().
			Label("vibevalley-shell").
			Style(
				style.Grow(1),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.Background(p.Page),
			).
			OnShortcut(myui.Cmd, myui.KeyK, func() { s.ToggleCommandPalette() }).
			OnShortcut(myui.Cmd, myui.KeyB, func() { s.SidebarOpen = !s.SidebarOpen; s.Bump() }).
			OnShortcut(0, myui.KeyEscape, func() { s.Env.Layers.HandleEscape(); s.Bump() }).
			Children(func() {
				if s.OpeningVisible && connStatus == bridge.ConnBooting {
					s.renderOpeningView(p)
					return
				}

				if s.SidebarOpen {
					s.renderRail(p)
				}

				myui.Column().Style(style.Grow(1), style.Height(style.Percent(100))).Children(func() {
					s.renderTopBar(p, connStatus, connErr)
					components.Divider(p)

					myui.Row().Style(style.Grow(1), style.Width(style.Percent(100))).Children(func() {
						myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.Overflow(style.Clip)).Children(func() {
							if s.RenderMainView != nil {
								s.RenderMainView(s)
							} else {
								s.renderDefaultPlaceholder(p)
							}
						})

						if s.SplitPaneOpen {
							myui.Box().Style(style.Width(1), style.Height(style.Percent(100)), style.Background(p.Line))
							myui.Column().Style(style.Width(420), style.Height(style.Percent(100)), style.Background(p.Side), style.Overflow(style.Clip)).Children(func() {
								if s.RenderSplitPane != nil {
									s.RenderSplitPane(s)
								} else {
									myui.Box().Style(style.Padding(16)).Children(func() {
										myui.Text("Split Pane").Style(style.TextColor(p.Muted))
									})
								}
							})
						}
					})
				})

				widgets.CommandPalette(p, s.Env.Layers, s.PaletteState, s.Commands())
				if s.Toasts != nil {
					s.Toasts.Render(p)
				}
			})
	})
}

func (s *Shell) renderOpeningView(p components.Palette) {
	myui.Column().
		Label("opening-view").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Gap(12),
			style.Background(p.Page),
		).
		Children(func() {
			components.Icon("farm", 40, p.Accent)
			myui.Text("VibeValley").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.Size2XL.Size),
				style.FontWeight(700),
				style.TextColor(p.Ink),
			)
			myui.Text("Starting native workspace...").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.SizeSM.Size),
				style.TextColor(p.Muted),
			)
		})
}

func (s *Shell) renderRail(p components.Palette) {
	inboxCount := len(s.Bridge.Inbox().Items)
	myui.Column().
		Label("nav-rail").
		Style(
			style.Width(56),
			style.Height(style.Percent(100)),
			style.PaddingY(10),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Rail),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Column().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				for _, item := range DefaultNavItems {
					it := item
					active := s.Route == it.Route
					components.IconToggleButton(it.Icon, 16, it.Label, active, p).
						OnClick(func() { s.Navigate(string(it.Route)) })
					if it.Route == RouteInbox && inboxCount > 0 {
						components.StatusDot(6, p.Berry)
					}
				}
				if s.DebugEnabled {
					components.IconToggleButton("bug", 16, "DevTools", s.Route == RouteDevTools, p).
						OnClick(func() { s.Navigate(string(RouteDevTools)) })
				}
			})

			myui.Column().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				voiceActive := s.Voice.Snapshot().Active
				components.IconButton("call", "Voice Call", voiceActive, p).OnClick(func() {
					if voiceActive {
						s.Voice.StopCall()
					} else {
						s.Voice.StartCall("live")
					}
					s.Bump()
				})
				themeIcon := "themeDark"
				if p.Dark {
					themeIcon = "themeLight"
				}
				components.IconButton(themeIcon, "Toggle theme", false, p).OnClick(func() {
					s.ToggleTheme()
				})
			})
		})
}

func (s *Shell) renderTopBar(p components.Palette, status bridge.ConnectionStatus, errMsg string) {
	myui.Row().
		Label("shell-topbar").
		Style(
			style.Height(40),
			style.Width(style.Percent(100)),
			style.PaddingX(12),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.IconButton("sidebar", "Toggle sidebar", s.SidebarOpen, p).OnClick(func() {
					s.SidebarOpen = !s.SidebarOpen
					s.Bump()
				})
				myui.Text(routeDisplayName(s.Route)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(components.DefaultTypography.SizeBase.Size),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)

				modeLabel := "Local"
				tone := components.TagToneOk
				if s.Bridge.Mode() == bridge.ModeRemote {
					modeLabel = "Remote"
					tone = components.TagToneInfo
				}
				if status == bridge.ConnFailed {
					modeLabel = "Disconnected"
					tone = components.TagToneBad
				} else if status == bridge.ConnReconnecting {
					modeLabel = "Reconnecting"
					tone = components.TagToneWait
				}
				components.Tag(modeLabel, tone, p)
				if errMsg != "" && status == bridge.ConnFailed {
					myui.Text(errMsg).Style(style.FontSize(11), style.TextColor(p.Berry))
				}
			})

			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if pending := s.Bridge.Optimistic().Count(); pending > 0 {
					components.Tag("Syncing", components.TagToneWait, p)
				}
				components.IconButton("search", "Command palette (Cmd+K)", s.PaletteState.Open.Get(), p).OnClick(func() {
					s.ToggleCommandPalette()
				})
				components.IconButton("sidebarRight", "Toggle split pane", s.SplitPaneOpen, p).OnClick(func() {
					s.SplitPaneOpen = !s.SplitPaneOpen
					s.Bump()
				})
			})
		})
}

func (s *Shell) renderDefaultPlaceholder(p components.Palette) {
	myui.Box().Style(style.Grow(1), style.Padding(24)).Children(func() {
		myui.Text(routeDisplayName(s.Route)).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(components.DefaultTypography.SizeXL.Size),
			style.FontWeight(600),
			style.TextColor(p.Ink),
		)
	})
}

func routeDisplayName(r RouteID) string {
	switch r {
	case RouteBoard:
		return "Board & Issues"
	case RouteSessions:
		return "Sessions & Terminal"
	case RouteChannels:
		return "Channels"
	case RouteInbox:
		return "Inbox"
	case RouteNotes:
		return "Notes & Base"
	case RouteMedia:
		return "Media Library"
	case RouteFarm:
		return "Pixelcore Farm"
	case RouteSettings:
		return "Settings"
	case RouteDevTools:
		return "DevTools"
	default:
		return "VibeValley"
	}
}
