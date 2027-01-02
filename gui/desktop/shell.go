// Package desktop is VibeValley's unified native desktop client workbench.
// It owns reactive window chrome on github.com/egoist/mygo, navigation rail, native ui.Router
// (nested layouts with single-active-page lifecycle for singleton workbench pages), 2-pane split layout,
// command palette, shortcuts, single dismissible LayerStack, OpeningView boot curtain, self-updater,
// Dynamic Island bridge, and Workbench assembly of all gui/pages/* views.
package desktop

import (
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Type aliases for pure-Go state types used across desktop tests and callers.
type (
	VoiceSnapshot    = state.VoiceSnapshot
	VoiceController  = state.VoiceController
	ResponsiveLayout = state.ResponsiveLayout
)

// Pure-Go helpers re-exported for desktop callers and tests.
var (
	NewVoiceController       = state.NewVoiceController
	VoiceTurnPhaseSummary    = state.VoiceTurnPhaseSummary
	FormatShortcut           = state.FormatShortcut
	FormatShortcutForOS      = state.FormatShortcutForOS
	ResponsiveLayoutForWidth = state.ResponsiveLayoutForWidth
	TrackLocal               = state.TrackLocal
)

// NavItem describes one entry in the Papertrails left navigation rail.
type NavItem struct {
	Route   state.RouteID
	Path    string // optional sub-path target (e.g. "/settings/runtimes")
	Icon    string
	Label   string        // stable accessibility label (e.g. "Notes")
	LabelFn func() string // typed MyGo locales accessor
	Group   string        // "work" | "setup" | "bottom"
}

// DefaultNavItems lists VibeValley's primary workbench destinations in top-to-bottom rail order.
var DefaultNavItems = []NavItem{
	{Route: state.RouteInbox, Path: "/inbox", Icon: "inbox", Label: "Inbox", LabelFn: locales.InboxInbox, Group: "work"},
	{Route: state.RouteChannels, Path: "/channels", Icon: "chat", Label: "Channels", LabelFn: locales.WebBasePlaceChatLabel, Group: "work"},
	{Route: state.RouteBoard, Path: "/board", Icon: "issues", Label: "Board", LabelFn: locales.WebBasePlaceIssuesLabel, Group: "work"},
	{Route: state.RouteProjects, Path: "/projects", Icon: "terminal", Label: "Projects", LabelFn: locales.WebBasePlaceWorkspaceName, Group: "work"},
	{Route: state.RouteNotes, Path: "/notes", Icon: "notes", Label: "Notes", LabelFn: locales.WebBasePlaceContentLabel, Group: "work"},
	{Route: state.RouteMedia, Path: "/media", Icon: "media", Label: "Media", LabelFn: locales.WebBasePlaceMediaLabel, Group: "work"},
	{Route: state.RouteFarm, Path: "/farm", Icon: "farm", Label: "Farm", LabelFn: locales.WebBasePlaceFarmLabel, Group: "work"},
	{Route: state.RouteRuntimes, Path: "/runtimes", Icon: "runtimes", Label: "Runtimes", LabelFn: locales.RuntimesRuntimes, Group: "setup"},
	{Route: state.RouteAgents, Path: "/agents", Icon: "agents", Label: "Teammates", LabelFn: locales.WebBasePlaceTeamLabel, Group: "setup"},
	{Route: state.RouteStory, Path: "/story", Icon: "catalog", Label: "Story", LabelFn: func() string { return "Story" }, Group: "debug"},
	{Route: state.RouteSettings, Path: "/settings", Icon: "settings", Label: "Settings", LabelFn: locales.WebBasePlaceSettingsLabel, Group: "bottom"},
}

// Shell owns desktop window chrome, native host integrations, and embeds *state.App
// (which holds Store, Bridge, Env, Voice, Toasts, chrome signals, tasks, and lock without duplication).
type Shell struct {
	*state.App

	InboxUnread func() int

	Host    *platform.Host
	Applets *platform.AppletRegistry
	Updater *updater.Updater
	Island  *island.Controller

	// Desktop-only reactive signals.
	ReconnectCountdownSig *myui.Signal[int]
	ShortcutsOpen         *myui.Signal[bool]

	nativeLocale        bool
	prefsDir            string
	prefsSaveTimer      *time.Timer
	lastFocusByRoute    map[state.RouteID]string
	pendingFocusRoute   state.RouteID
	pendingFocusTarget  string
	reconnectAttempt    int
	reconnectNextAt     time.Time
	reconnectLoopActive bool
	OpeningVisible      bool
	openingStep         func() string
	pendingWakeMask     atomic.Uint32
	pendingWakeFull     atomic.Bool
	islandAgentsStamp   int64
	islandAgentsLoaded  bool
	islandAgentsLoading bool
	computer            computerPanel
	DebugEnabled        bool
	PaletteState        *design.CommandPaletteState

	// Router & workbench hooks wired by Workbench or tests.
	OnRouterLocation    func(loc string)
	RenderSplitPane     func(s *Shell)
	OnOpenQuickSwitcher func()
	OnReconnect         func()
	OnOpenIslandTarget  func(target island.ClickTarget)
	OnRouteFocusRestore func(route state.RouteID, target string)
	OnNewNote           func()
	OnNewLabel          func(string)
	OnNewChat           func()
	OnCreateShareCard   func()
	OnClearOutbox       func()
	OnCompactContext    func()
	OnQuit              func()
}

// Options configures Shell construction for native GUI vs. headless/test runs.
type Options struct {
	NativeLocale bool
	PrefsDir     string
}

// NewShell constructs a Shell with sensible defaults for headless/test use.
func NewShell(b *bridge.Bridge, host *platform.Host, dark bool) *Shell {
	return NewShellWithOptions(b, host, dark, Options{})
}

// NewShellWithOptions constructs a Shell with explicit runtime integration options.
func NewShellWithOptions(b *bridge.Bridge, host *platform.Host, dark bool, opts Options) *Shell {
	if b == nil {
		b = bridge.NewBridge(nil)
	}
	if host == nil {
		host = platform.NewHost()
	}
	prefsDir := strings.TrimSpace(opts.PrefsDir)
	if prefsDir == "" && opts.NativeLocale {
		prefsDir = env.Home()
	}
	sidebarOpen := true
	splitPaneOpen := false
	splitRatio := defaultSplitRatio
	loadedPrefs, loadedPrefsOK := loadShellLayoutPrefs(prefsDir)
	if loadedPrefsOK {
		splitPaneOpen = loadedPrefs.SplitPaneOpen
		splitRatio = loadedPrefs.SplitRatio
	}
	connStatus, _ := b.Status()
	st := state.NewStoreWithBridge(b, dark, func(fn func()) {
		if host != nil && host.MainWindow() != nil {
			host.Update(fn)
			return
		}
		fn()
	})
	app := state.NewAppWithStore(st, dark)
	if st.Router != nil {
		// Desktop routes render singleton Workbench page structs whose reactive signals
		// (menus, popovers, drawers, watchers) are shared across visits. Keeping hidden
		// duplicate history pages alive causes hidden anchors to dismiss active popups
		// and multiplies background reactive work. Shared layouts still stay mounted
		// across sub-route changes, and history Back/Forward stays intact.
		st.Router.MaxKeepAlive = -1
	}
	app.SidebarSig.Set(sidebarOpen)
	app.SplitSig.Set(splitPaneOpen)
	app.SplitRatioSig.Set(splitRatio * 100)

	sh := &Shell{
		App:            app,
		Host:           host,
		Applets:        platform.NewAppletRegistry(),
		ShortcutsOpen:  myui.NewSignal[bool](false),
		nativeLocale:   opts.NativeLocale,
		prefsDir:       prefsDir,
		OpeningVisible: true,
		DebugEnabled:   env.VarFlag("VIBEVALLEY_DEBUG"),
		PaletteState:   design.NewCommandPaletteState(),
	}
	sh.bindHostPort()
	sh.initUXState(loadedPrefs, loadedPrefsOK)
	if connStatus == bridge.ConnFailed {
		sh.onConnStatusChanged(connStatus)
	}
	sh.SetUpdater(updater.NewUpdaterFromEnv(env.Home()))
	sh.Toasts.SetOnInvalidate(func() {
		sh.WakeFromBackground()
	})
	sh.Island = island.NewIslandController(host, func(issueID string) {
		sh.OpenIslandTarget(issueID)
	}, func() {
		sh.WakeFromBackground()
	})
	if opts.NativeLocale {
		sh.SyncExternalLocale(mygo.App.Locale())
	}
	return sh
}

func (s *Shell) bindHostPort() {
	s.App.Port = state.HostPort{
		IsAppRunning: platform.IsAppRunning,
		HasLiveWindow: func() bool {
			return s.Host != nil && s.Host.MainWindow() != nil
		},
		Invalidate: func() {
			if s.Host != nil {
				s.Host.Invalidate()
			}
		},
		WakeFromBackground:      s.WakeFromBackground,
		WakeSliceFromBackground: s.WakeSliceFromBackground,
		OpenLocalPath: func(path string) error {
			if platform.IsAppRunning() {
				return platform.OpenInEditor("", path, 0)
			}
			return nil
		},
		PickFile:       s.PickFile,
		PickFilesAsync: s.PickFilesAsync,
		CanPickFiles: func() bool {
			return s.Host != nil
		},
		PickFolder: func(title string) (string, error) {
			if s.Host == nil {
				return "", nil
			}
			return s.Host.PickFolder(title)
		},
		SaveExportFile: s.SaveExportFile,
		ResolveSystemDark: func() bool {
			return platform.DetectCapabilities().SystemDark
		},
		OnLocaleChanged: func(loc protocol.Locale) {
			if s.OnNewLabel != nil {
				s.OnNewLabel(s.NewLabel())
			}
			if s.nativeLocale && platform.IsAppRunning() {
				mygo.App.SetLocale(state.LocaleToBCP47(loc))
			}
		},
		ToggleCommandPalette:    s.ToggleCommandPalette,
		TriggerQuickSwitcher:    s.TriggerQuickSwitcher,
		OpenShortcutsModal:      s.OpenShortcutsModal,
		SetSidebarOpen:          s.SetSidebarOpen,
		SetSplitPaneOpen:        s.SetSplitPaneOpen,
		UpdateSnapshot:          func() state.UpdateInfo { return updateSnapshotToInfo(s.UpdateSnapshot()) },
		CheckForUpdates:         func() state.UpdateInfo { return updateSnapshotToInfo(s.CheckForUpdates()) },
		InstallUpdateAndRestart: s.InstallUpdateAndRestart,
		HasIsland:               func() bool { return s.Island != nil },
		IslandSettings:          func() state.IslandSettings { return s.islandSettingsSnapshot() },
		UpdateIslandSettings:    s.applyIslandSettingsPatch,
		SyncIsland:              func() { _ = s.SyncIsland() },
		OnRouteNavigated: func(prev, next state.RouteID) {
			s.onRouteNavigated(prev, next)
			if s.OnNewLabel != nil && prev != next {
				s.OnNewLabel(s.NewLabel())
			}
		},
		OnLocationChanged: func(loc string) {
			if s.OnRouterLocation != nil {
				s.OnRouterLocation(loc)
			}
		},
		OnConnStatusChanged: s.onConnStatusChanged,
	}
}

// NewDefaultShell constructs a Shell with VibeValley's canonical Papertrails Warm Light theme
// and default Chinese locale ("zh").
func NewDefaultShell(b *bridge.Bridge, host *platform.Host) *Shell {
	return NewShell(b, host, false)
}

// PickFilesAsync opens a native OS file picker when running in a live desktop window.
func (s *Shell) PickFilesAsync(title string, multiple bool, onPicked func(paths []string)) bool {
	if s == nil || s.Host == nil {
		return false
	}
	return s.Host.PickFilesAsync(title, multiple, onPicked)
}

// SyncFromAppLocale updates Shell, Store, i18n bridge, and core state when MyGo's OS/app locale changes externally.
func (s *Shell) SyncFromAppLocale(tag string) {
	if s == nil {
		return
	}
	if s.SyncExternalLocale(tag) {
		if s.OnNewLabel != nil {
			s.OnNewLabel(s.NewLabel())
		}
		s.SyncIsland()
		s.BumpChrome()
	}
}

// WakeFromBackground safely schedules a chrome/coarse UI rebuild from any non-UI goroutine.
func (s *Shell) WakeFromBackground() {
	if s == nil {
		return
	}
	if s.HasLiveWindow() {
		s.UpdateOnMain(func() {
			s.BumpChrome()
		})
		return
	}
	s.pendingWakeFull.Store(true)
}

// WakeSliceFromBackground safely schedules a targeted per-slice signal update from any non-UI goroutine.
func (s *Shell) WakeSliceFromBackground(mask protocol.SliceMask) {
	if s == nil {
		return
	}
	if s.HasLiveWindow() {
		s.UpdateOnMain(func() {
			s.BumpSlice(mask)
		})
		return
	}
	if mask == protocol.SliceMaskEmpty {
		s.pendingWakeFull.Store(true)
		return
	}
	for {
		cur := s.pendingWakeMask.Load()
		next := cur | uint32(mask)
		if cur == next || s.pendingWakeMask.CompareAndSwap(cur, next) {
			return
		}
	}
}

// FlushPendingWake replays any Bridge status/slice updates that arrived before MainWindow was ready.
func (s *Shell) FlushPendingWake() {
	if s == nil {
		return
	}
	full := s.pendingWakeFull.Swap(false)
	mask := protocol.SliceMask(s.pendingWakeMask.Swap(0))
	if mask != protocol.SliceMaskEmpty {
		s.BumpSlice(mask)
	}
	if full {
		s.BumpChrome()
	} else if mask == protocol.SliceMaskEmpty {
		s.SyncConnSignal()
	}
}

// Close cancels background shell tasks, silently stages a ready update on quit,
// and tears down the Dynamic Island companion.
func (s *Shell) Close() {
	if s == nil {
		return
	}
	s.flushLayoutPrefs()
	var u *updater.Updater
	var isl *island.Controller
	s.WithRLock(func() {
		u = s.Updater
		isl = s.Island
	})

	if s.App != nil {
		s.App.Close()
	}
	if u != nil && u.HasReadyUpdate() {
		_ = u.InstallUpdate(false)
	}
	if isl != nil {
		isl.Close()
	}
}
