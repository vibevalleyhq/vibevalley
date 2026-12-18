// Package shell is Layer 3 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It provides reactive signal-driven window chrome on mygo@v1.0.0-beta.4, navigation rail, 2-pane split
// layout, command palette, shortcuts, single dismissible LayerStack, OpeningView boot curtain, closed
// exhaustive HostOp dispatch (all 55 ops), theme/motion policy, and global voice controller.
package shell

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
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// RouteID identifies one top-level workbench destination in the left rail.
type RouteID string

const (
	RouteDashboard RouteID = "/dashboard"
	RouteBoard     RouteID = "/board"
	RouteProjects  RouteID = "/projects"
	RouteSessions  RouteID = "/sessions"
	RouteChannels  RouteID = "/channels"
	RouteInbox     RouteID = "/inbox"
	RouteNotes     RouteID = "/notes"
	RouteMedia     RouteID = "/media"
	RouteFarm      RouteID = "/farm"
	RouteRuntimes  RouteID = "/runtimes"
	RouteAgents    RouteID = "/agents"
	RouteStory     RouteID = "/story"
	RouteSettings  RouteID = "/settings"
	RouteDevTools  RouteID = "/devtools"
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

// Shell owns reactive window-level workbench state without importing gui/desktop.
type Shell struct {
	InboxUnread func() int

	mu sync.RWMutex

	Store        *state.Store
	Bridge       *bridge.Bridge
	Host         *platform.Host
	Env          *design.Environment
	Applets      *platform.AppletRegistry
	Updater      *updater.Updater
	UpdateState  updater.UpdateSnapshot
	Voice        *VoiceController
	Island       *island.IslandController
	Toasts       *widgets.ToastStack
	ExtraOverlay func(p design.Palette)
	tasks        *kitcore.TaskGroup

	// Reactive UI signals driving fine-grained updates in mygo@v1.0.0-beta.4.
	Rev                   *myui.Signal[uint64]
	BoardSeq              *myui.Signal[int64]
	SessionsSeq           *myui.Signal[int64]
	CollabSeq             *myui.Signal[int64]
	InboxSeq              *myui.Signal[int64]
	OpsSeq                *myui.Signal[int64]
	FarmSeq               *myui.Signal[int64]
	RouteSig              *myui.Signal[RouteID]
	SidebarSig            *myui.Signal[bool]
	SplitSig              *myui.Signal[bool]
	SplitRatioSig         *myui.Signal[float32]
	SplitPercentSig       *myui.Signal[float32]
	SidebarWidthSig       *myui.Signal[float32]
	RightPaneWidthSig     *myui.Signal[float32]
	FocusTargetSig        *myui.Signal[string]
	ReconnectCountdownSig *myui.Signal[int]
	ConnSig               *myui.Signal[bridge.ConnectionStatus]
	ChromeRev             *myui.Signal[uint64]
	ShortcutsOpen         *myui.Signal[bool]

	Route               RouteID
	SubRoute            string
	sources             []returnPoint
	navigationEpoch     atomic.Uint64
	OnSelectTarget      func(RouteID, string) bool
	OnLinkedNote        func(protocol.Note)
	CurrentObject       func(RouteID) string
	OnNewNote           func()
	OnNewLabel          func(string)
	ThemeChoice         string // "light" | "dark" | "system"
	Locale              protocol.Locale
	nativeLocale        bool
	prefsDir            string
	prefsSaveTimer      *time.Timer
	SidebarOpen         bool
	SplitPaneOpen       bool
	SplitRatio          float32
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
	PaletteState        *widgets.CommandPaletteState
	outbox              outboxConfirmation
	DioramaClockMS      *int64
	scrollStates        map[string]*myui.ScrollState

	// View hooks injected by Layer 4 (views) or cmd/vibevalley.
	ReactiveMainView    bool
	RenderMainView      func(s *Shell)
	RenderSplitPane     func(s *Shell)
	OnOpenQuickSwitcher func()
	OnReconnect         func()
	OnOpenTerminal      func(cwd string)
	OnOpenFile          func(path string, line int)
	OnOpenIslandTarget  func(target island.IslandClickTarget)
	OnRouteFocusRestore func(route RouteID, target string)
	OnNewChat           func()
	OnCreateShareCard   func()
	OnClearOutbox       func()
	OnCompactContext    func()
	OnQuit              func()
}

// Options configures Shell construction for native GUI vs. headless/test runs.
type Options struct {
	// NativeLocale reads initial locale from mygo.App.Locale() and forwards SetLocale
	// to mygo.App.SetLocale when the native app event loop is running. When false
	// (default for headless/tests), Shell uses an in-process myi18n locale bridge
	// initialized to "zh-Hans".
	NativeLocale bool
	// PrefsDir overrides the directory used to persist local shell layout preferences
	// (SidebarOpen, SplitPaneOpen, SplitRatio). When empty and NativeLocale is true,
	// env.Home() is used; when empty in headless/tests, persistence is disabled.
	PrefsDir string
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
	themeChoice := "light"
	if dark {
		themeChoice = "dark"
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
		// Always show the left navigation rail on startup so a stale saved
		// collapse state cannot strand the user without navigation.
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
	st.OnLocaleChange = core.SetLocale
	sh := &Shell{
		Store:           st,
		Bridge:          b,
		Host:            host,
		Env:             design.NewEnvironment(dark),
		Applets:         platform.NewAppletRegistry(),
		Voice:           NewVoiceController(),
		Toasts:          widgets.NewToastStack(),
		tasks:           kitcore.NewTaskGroup(context.Background()),
		Rev:             st.Rev,
		BoardSeq:        st.BoardSeq,
		SessionsSeq:     st.SessionSeq,
		CollabSeq:       st.CollabSeq,
		InboxSeq:        st.InboxSeq,
		OpsSeq:          st.OpsSeq,
		FarmSeq:         st.FarmSeq,
		RouteSig:        myui.NewSignal[RouteID](RouteBoard),
		SidebarSig:      myui.NewSignal[bool](sidebarOpen),
		SplitSig:        myui.NewSignal[bool](splitPaneOpen),
		SplitRatioSig:   myui.NewSignal[float32](splitRatio),
		SplitPercentSig: myui.NewSignal[float32](splitRatio * 100),
		ConnSig:         st.ConnStatus,
		ChromeRev:       myui.NewSignal[uint64](1),
		ShortcutsOpen:   myui.NewSignal[bool](false),
		Route:           RouteBoard,
		ThemeChoice:     themeChoice,
		Locale:          protocol.LocaleZh,
		nativeLocale:    opts.NativeLocale,
		prefsDir:        prefsDir,
		SidebarOpen:     sidebarOpen,
		SplitPaneOpen:   splitPaneOpen,
		SplitRatio:      splitRatio,
		OpeningVisible:  true,
		DebugEnabled:    env.VarFlag("VIBEVALLEY_DEBUG"),
		PaletteState:    widgets.NewCommandPaletteState(),
		outbox:          outboxConfirmation{open: myui.NewSignal(false)},
	}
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
// Returns false in headless/unit-test mode.
func (s *Shell) PickFilesAsync(title string, multiple bool, onPicked func(paths []string)) bool {
	if s == nil || s.Host == nil || !platform.IsAppRunning() || onPicked == nil {
		return false
	}
	host := s.Host
	s.ensureTasks().Go("file-picker-dialog", func(_ context.Context) {
		paths, err := host.PickFiles(title, multiple)
		if err != nil || len(paths) == 0 {
			return
		}
		onPicked(paths)
	})
	return true
}

// LocaleCode returns the active locale code ("zh" or "en"), defaulting to "zh".
func (s *Shell) LocaleCode() string {
	if s == nil {
		return "zh"
	}
	s.mu.RLock()
	loc := s.Locale
	s.mu.RUnlock()
	if loc == protocol.LocaleEn {
		return "en"
	}
	return "zh"
}

// LocaleTag returns the active BCP 47 locale tag ("zh-Hans" or "en").
func (s *Shell) LocaleTag() string {
	if s == nil {
		return "zh-Hans"
	}
	s.mu.RLock()
	loc := s.Locale
	s.mu.RUnlock()
	return localeToBCP47(loc)
}

// SetLocale switches the shell's active locale ("zh" or "en"), syncs MyGo's native app
// locale (menus, controls, CJK text shaping, in-place catalog updates), and triggers a rebuild.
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

// RelativeAgo renders a localized, compact age for timestamps in milliseconds.
func RelativeAgo(tsMs, nowMs int64) string {
	if tsMs <= 0 {
		return ""
	}
	diff := nowMs - tsMs
	if diff < 60_000 {
		return locales.DashboardJustNow()
	}
	mins := diff / 60_000
	if mins < 60 {
		return locales.DashboardDmAgo(int(mins))
	}
	hours := mins / 60
	if hours < 24 {
		return locales.DashboardDhAgo(int(hours))
	}
	days := hours / 24
	return locales.DashboardDdAgo(int(days))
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
	core.SetLocale(localeToBCP47(loc))
	if changed {
		if s.OnNewLabel != nil {
			s.OnNewLabel(s.NewLabel())
		}
		s.SyncIsland()
		s.BumpChrome()
	}
}

func (s *Shell) syncConnSignal() {
	if s == nil || s.Bridge == nil || s.ConnSig == nil {
		return
	}
	status, _ := s.Bridge.Status()
	if s.ConnSig.Peek() != status {
		s.ConnSig.Set(status)
		s.onConnStatusChanged(status)
	}
}

func (s *Shell) syncChromeSignals() {
	if s == nil {
		return
	}
	s.mu.RLock()
	route := s.Route
	sidebar := s.SidebarOpen
	split := s.SplitPaneOpen
	s.mu.RUnlock()
	if s.RouteSig != nil && s.RouteSig.Peek() != route {
		s.RouteSig.Set(route)
	}
	if s.SidebarSig != nil && s.SidebarSig.Peek() != sidebar {
		s.SidebarSig.Set(sidebar)
	}
	if s.SplitSig != nil && s.SplitSig.Peek() != split {
		s.SplitSig.Set(split)
	}
	s.syncConnSignal()
}

// BumpSlice updates only the per-slice signal(s) named in mask (plus ConnSig if connection
// status changed) on the UI thread, avoiding coarse full-shell rebuilds.
func (s *Shell) BumpSlice(mask protocol.SliceMask) {
	if s == nil {
		return
	}
	if mask == protocol.SliceMaskEmpty || mask.Contains(protocol.SliceKindInbox) {
		s.SyncVoiceFromInbox()
	}
	if s.Store != nil {
		s.Store.AdvanceSlice(mask)
	}
	s.syncConnSignal()
	if mask == protocol.SliceMaskEmpty && s.ChromeRev != nil {
		s.ChromeRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s.Host != nil {
		s.Host.Invalidate()
	}
}

// BumpChrome refreshes only shell chrome signals (route, sidebar, split pane, theme/locale,
// connection banner, toasts) without invalidating per-slice route subscribers.
func (s *Shell) BumpChrome() {
	if s == nil {
		return
	}
	s.syncChromeSignals()
	if s.ChromeRev != nil {
		s.ChromeRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s.Host != nil {
		s.Host.Invalidate()
	}
}

// Bump triggers a coarse reactive UI rebuild on the UI thread (kept for legacy callers).
func (s *Shell) MarkDirty() {
	if s == nil {
		return
	}
	s.syncChromeSignals()
	if s.ChromeRev != nil {
		s.ChromeRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s.Rev != nil {
		s.Rev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s.Host != nil {
		s.Host.Invalidate()
	}
}

// WakeFromBackground safely schedules a chrome/coarse UI rebuild from any non-UI goroutine
// without mutating UI-thread reactive signals off-thread. If invoked before the main window
// exists (e.g. AsyncBoot finishing ahead of mygo.App.OnReady), the wakeup is latched so
// FlushPendingWake replays it as soon as the window mounts.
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

// WakeSliceFromBackground safely schedules a targeted per-slice signal update from any
// non-UI goroutine (e.g. StateFeed slice subscriptions or SSE streams). If invoked before
// the main window exists, the slice mask is latched for FlushPendingWake.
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

// FlushPendingWake replays any Bridge status/slice updates that arrived before MainWindow
// was ready and ensures ConnSig reflects the live Bridge status. Must run on the UI thread.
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
		s.syncConnSignal()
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
	island := s.Island
	s.mu.Unlock()

	if tg != nil {
		_ = tg.Shutdown(2 * time.Second)
	}
	if u != nil && u.HasReadyUpdate() {
		_ = u.InstallUpdate(false)
	}
	if island != nil {
		island.Close()
	}
}
