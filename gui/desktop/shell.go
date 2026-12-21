// Package desktop is VibeValley's unified native desktop client workbench.
// It owns reactive window chrome on github.com/egoist/mygo, navigation rail, native ui.Router
// (10-page LRU keep-alive + nested layouts), 2-pane split layout, command palette, shortcuts,
// single dismissible LayerStack, OpeningView boot curtain, self-updater, Dynamic Island bridge,
// and Workbench assembly of all gui/pages/* views.
package desktop

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	myi18n "github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// RouteID aliases state.RouteID for desktop callers.
type RouteID = state.RouteID

const (
	RouteDashboard = state.RouteDashboard
	RouteBoard     = state.RouteBoard
	RouteProjects  = state.RouteProjects
	RouteSessions  = state.RouteSessions
	RouteChannels  = state.RouteChannels
	RouteInbox     = state.RouteInbox
	RouteNotes     = state.RouteNotes
	RouteMedia     = state.RouteMedia
	RouteFarm      = state.RouteFarm
	RouteRuntimes  = state.RouteRuntimes
	RouteAgents    = state.RouteAgents
	RouteStory     = state.RouteStory
	RouteSettings  = state.RouteSettings
	RouteDev       = state.RouteDev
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
	TrackSeqSig              = state.TrackSeqSig
	TrackLocal               = state.TrackLocal
)

// NavItem describes one entry in the Papertrails left navigation rail.
type NavItem struct {
	Route   RouteID
	Path    string // optional sub-path target (e.g. "/settings/runtimes")
	Icon    string
	Label   string        // stable accessibility label (e.g. "Notes")
	LabelFn func() string // typed MyGo locales accessor
	Group   string        // "work" | "setup" | "bottom"
}

// DefaultNavItems lists VibeValley's primary workbench destinations in top-to-bottom rail order.
var DefaultNavItems = []NavItem{
	{Route: RouteInbox, Path: "/inbox", Icon: "inbox", Label: "Inbox", LabelFn: locales.InboxInbox, Group: "work"},
	{Route: RouteChannels, Path: "/channels", Icon: "chat", Label: "Channels", LabelFn: locales.WebBasePlaceChatLabel, Group: "work"},
	{Route: RouteBoard, Path: "/board", Icon: "issues", Label: "Board", LabelFn: locales.WebBasePlaceIssuesLabel, Group: "work"},
	{Route: RouteProjects, Path: "/projects", Icon: "terminal", Label: "Projects", LabelFn: locales.WebBasePlaceWorkspaceName, Group: "work"},
	{Route: RouteSessions, Path: "/sessions", Icon: "clock", Label: "Sessions", LabelFn: locales.WebBasePlaceRunsLabel, Group: "work"},
	{Route: RouteNotes, Path: "/notes", Icon: "notes", Label: "Notes", LabelFn: locales.WebBasePlaceContentLabel, Group: "work"},
	{Route: RouteMedia, Path: "/media", Icon: "media", Label: "Media", LabelFn: locales.WebBasePlaceMediaLabel, Group: "work"},
	{Route: RouteFarm, Path: "/farm", Icon: "farm", Label: "Farm", LabelFn: locales.WebBasePlaceFarmLabel, Group: "work"},
	{Route: RouteRuntimes, Path: "/runtimes", Icon: "runtimes", Label: "Runtimes", LabelFn: locales.RuntimesRuntimes, Group: "setup"},
	{Route: RouteAgents, Path: "/agents", Icon: "agents", Label: "Teammates", LabelFn: locales.WebBasePlaceTeamLabel, Group: "setup"},
	{Route: RouteStory, Path: "/story", Icon: "catalog", Label: "Story", LabelFn: func() string { return "Story" }, Group: "debug"},
	{Route: RouteSettings, Path: "/settings", Icon: "settings", Label: "Settings", LabelFn: locales.WebBasePlaceSettingsLabel, Group: "bottom"},
}

// Shell owns desktop window chrome, native host integrations, and embeds *state.App
// (which holds Store, Bridge, Env, Voice, Toasts, and chrome signals without duplicating Store's 8 slice/conn/rev signals).
type Shell struct {
	*state.App

	InboxUnread func() int

	mu sync.RWMutex

	Host        *platform.Host
	Applets     *platform.AppletRegistry
	Updater     *updater.Updater
	UpdateState updater.UpdateSnapshot
	Island      *island.IslandController
	tasks       *kitcore.TaskGroup

	// Desktop-only reactive signals.
	SplitPercentSig       *myui.Signal[float32]
	ReconnectCountdownSig *myui.Signal[int]
	ShortcutsOpen         *myui.Signal[bool]

	nativeLocale        bool
	prefsDir            string
	prefsSaveTimer      *time.Timer
	sidebarWidth        float32
	rightPaneWidth      float32
	lastFocusByRoute    map[RouteID]string
	pendingFocusRoute   RouteID
	pendingFocusTarget  string
	reconnectAttempt    int
	reconnectNextAt     time.Time
	reconnectLoopActive bool
	OpeningVisible      bool
	openingStep         func() string
	pendingWakeMask     atomic.Uint32
	pendingWakeFull     atomic.Bool
	computer            computerPanel
	DebugEnabled        bool
	PaletteState        *design.CommandPaletteState

	// View & router hooks wired by Workbench or tests.
	ReactiveMainView    bool
	RenderRouter        func(r *myui.Route)
	OnRouterLocation    func(loc string)
	RenderMainView      func(s *Shell)
	RenderSplitPane     func(s *Shell)
	OnOpenQuickSwitcher func()
	OnReconnect         func()
	OnOpenIslandTarget  func(target island.IslandClickTarget)
	OnRouteFocusRestore func(route RouteID, target string)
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
	app.SidebarOpen = sidebarOpen
	app.SplitPaneOpen = splitPaneOpen
	app.SplitRatio = splitRatio
	app.SidebarSig.Set(sidebarOpen)
	app.SplitSig.Set(splitPaneOpen)
	app.SplitRatioSig.Set(splitRatio)

	sh := &Shell{
		App:             app,
		Host:            host,
		Applets:         platform.NewAppletRegistry(),
		tasks:           kitcore.NewTaskGroup(context.Background()),
		SplitPercentSig: myui.NewSignal[float32](splitRatio * 100),
		ShortcutsOpen:   myui.NewSignal[bool](false),
		nativeLocale:    opts.NativeLocale,
		prefsDir:        prefsDir,
		OpeningVisible:  true,
		DebugEnabled:    env.VarFlag("VIBEVALLEY_DEBUG"),
		PaletteState:    design.NewCommandPaletteState(),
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
		initialTag := mygo.App.Locale()
		if strings.HasPrefix(strings.ToLower(initialTag), "en") {
			sh.Locale = protocol.LocaleEn
			core.SetLocale("en")
		} else {
			sh.Locale = protocol.LocaleZh
			core.SetLocale("zh-Hans")
		}
	} else {
		initLocaleBridge("zh-Hans")
		core.SetLocale("zh-Hans")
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
			if platform.AppRunning() {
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
		SaveExportFile:          s.SaveExportFile,
		SetTheme:                s.SetTheme,
		SetLocale:               s.SetLocale,
		ToggleCommandPalette:    s.ToggleCommandPalette,
		TriggerQuickSwitcher:    s.TriggerQuickSwitcher,
		OpenShortcutsModal:      s.OpenShortcutsModal,
		SetSplitPaneOpen:        s.SetSplitPaneOpen,
		UpdateSnapshot:          func() state.UpdateInfo { return updateSnapshotToInfo(s.UpdateSnapshot()) },
		CheckForUpdates:         func() state.UpdateInfo { return updateSnapshotToInfo(s.CheckForUpdates()) },
		InstallUpdateAndRestart: s.InstallUpdateAndRestart,
		HasIsland:               func() bool { return s.Island != nil },
		IslandSettings:          func() state.IslandSettings { return s.islandSettingsSnapshot() },
		UpdateIslandSettings:    s.applyIslandSettingsPatch,
		SyncIsland:              func() { _ = s.SyncIsland() },
		OnRouteNavigated: func(prev, next RouteID) {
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
		DestinationName:     s.destinationName,
	}
}

var (
	localeBridgeOnce sync.Once
	localeBridgeTag  atomic.Pointer[string]
)

func initLocaleBridge(tag string) {
	t := tag
	localeBridgeTag.Store(&t)
	localeBridgeOnce.Do(func() {
		myi18n.SetLocaleFunc(func() string {
			if p := localeBridgeTag.Load(); p != nil {
				return *p
			}
			return "zh-Hans"
		})
	})
}

func localeToBCP47(loc protocol.Locale) string {
	if loc == protocol.LocaleEn {
		return "en"
	}
	return "zh-Hans"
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

// SetLocale switches the shell's active locale ("zh" or "en"), syncs MyGo's native app
// locale, and triggers a chrome rebuild.
func (s *Shell) SetLocale(loc protocol.Locale) {
	if s == nil {
		return
	}
	if loc != protocol.LocaleEn {
		loc = protocol.LocaleZh
	}
	tag := localeToBCP47(loc)
	s.mu.Lock()
	s.Locale = loc
	s.mu.Unlock()
	if s.Store != nil && s.Store.Locale != nil {
		s.Store.Locale.Set(loc)
	}
	core.SetLocale(tag)
	if s.OnNewLabel != nil {
		s.OnNewLabel(s.NewLabel())
	}
	if !s.nativeLocale {
		initLocaleBridge(tag)
	} else if platform.IsAppRunning() {
		mygo.App.SetLocale(tag)
	}
	s.BumpChrome()
}

// SyncFromAppLocale updates Shell and core state when MyGo's OS/app locale changes externally.
func (s *Shell) SyncFromAppLocale(tag string) {
	if s == nil {
		return
	}
	loc := protocol.LocaleZh
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(tag)), "en") {
		loc = protocol.LocaleEn
	}
	s.mu.Lock()
	changed := s.Locale != loc
	s.Locale = loc
	s.mu.Unlock()
	if s.Store != nil && s.Store.Locale != nil {
		s.Store.Locale.Set(loc)
	}
	core.SetLocale(localeToBCP47(loc))
	if changed {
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
	if s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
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
	if s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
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
	s.mu.Lock()
	tg := s.tasks
	u := s.Updater
	isl := s.Island
	s.mu.Unlock()

	if s.App != nil {
		s.App.Close()
	}
	if tg != nil {
		_ = tg.Shutdown(2 * time.Second)
	}
	if u != nil && u.HasReadyUpdate() {
		_ = u.InstallUpdate(false)
	}
	if isl != nil {
		isl.Close()
	}
}
