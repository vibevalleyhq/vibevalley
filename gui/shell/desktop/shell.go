// Package shell is Layer 3 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It provides reactive signal-driven window chrome on mygo@v1.0.0-beta.4, navigation rail, 2-pane split
// layout, command palette, shortcuts, single dismissible LayerStack, OpeningView boot curtain, closed
// exhaustive HostOp dispatch (all 55 ops), theme/motion policy, and global voice controller.
package shell

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	myi18n "github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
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
	RouteVideo     RouteID = "/video"
	RouteMedia     RouteID = "/media"
	RouteFarm      RouteID = "/farm"
	RouteRuntimes  RouteID = "/runtimes"
	RouteAgents    RouteID = "/agents"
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

// DefaultNavItems lists VibeValley's primary workbench destinations matching apps/mac/ui/app/places.ts.
var DefaultNavItems = []NavItem{
	{Route: RouteChannels, Path: "/channels", Icon: "chat", Label: "Channels", LabelFn: locales.WebBasePlaceChatLabel, Group: "work"},
	{Route: RouteBoard, Path: "/board", Icon: "issues", Label: "Board", LabelFn: locales.WebBasePlaceIssuesLabel, Group: "work"},
	{Route: RouteProjects, Path: "/projects", Icon: "terminal", Label: "Projects", LabelFn: locales.WebBasePlaceWorkspaceName, Group: "work"},
	{Route: RouteVideo, Path: "/video", Icon: "video", Label: "Video", LabelFn: locales.WebBasePlaceVideoLabel, Group: "work"},
	{Route: RouteNotes, Path: "/notes", Icon: "media", Label: "Notes", LabelFn: locales.WebBasePlaceContentLabel, Group: "work"},
	{Route: RouteFarm, Path: "/farm", Icon: "farm", Label: "Farm", LabelFn: locales.WebBasePlaceFarmLabel, Group: "work"},
	{Route: RouteRuntimes, Path: "/runtimes", Icon: "runtimes", Label: "Runtimes", LabelFn: locales.WebBasePlaceRuntimesLabel, Group: "setup"},
	{Route: RouteAgents, Path: "/agents", Icon: "agents", Label: "Teammates", LabelFn: locales.WebBasePlaceTeamLabel, Group: "setup"},
	{Route: RouteSettings, Path: "/settings", Icon: "settings", Label: "Settings", LabelFn: locales.WebBasePlaceSettingsLabel, Group: "bottom"},
}

// Shell owns reactive window-level workbench state without importing internal/desktop/views.
type Shell struct {
	mu sync.RWMutex

	Bridge       *bridge.Bridge
	Host         *platform.Host
	Env          *components.Environment
	Applets      *platform.AppletRegistry
	Updater      *updater.Updater
	UpdateState  updater.UpdateSnapshot
	Voice        *VoiceController
	Island       *island.IslandController
	Toasts       *widgets.ToastStack
	Workspace    *workspace.Layout
	ExtraOverlay func(p components.Palette)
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
	IslandMode          island.IslandMode
	DebugEnabled        bool
	PaletteState        *widgets.CommandPaletteState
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
		sidebarOpen = loadedPrefs.SidebarOpen
		splitPaneOpen = loadedPrefs.SplitPaneOpen
		splitRatio = loadedPrefs.SplitRatio
	}
	connStatus, _ := b.Status()
	sh := &Shell{
		Bridge:          b,
		Host:            host,
		Env:             components.NewEnvironment(dark),
		Applets:         platform.NewAppletRegistry(),
		Voice:           NewVoiceController(),
		Toasts:          widgets.NewToastStack(),
		Workspace:       &workspace.Layout{},
		tasks:           kitcore.NewTaskGroup(context.Background()),
		Rev:             myui.NewSignal[uint64](1),
		BoardSeq:        myui.NewSignal[int64](b.Board().Seq),
		SessionsSeq:     myui.NewSignal[int64](b.Sessions().Seq),
		CollabSeq:       myui.NewSignal[int64](b.Collab().Seq),
		InboxSeq:        myui.NewSignal[int64](b.Inbox().Seq),
		OpsSeq:          myui.NewSignal[int64](b.Ops().Seq),
		FarmSeq:         myui.NewSignal[int64](b.Farm().Seq),
		RouteSig:        myui.NewSignal[RouteID](RouteBoard),
		SidebarSig:      myui.NewSignal[bool](sidebarOpen),
		SplitSig:        myui.NewSignal[bool](splitPaneOpen),
		SplitRatioSig:   myui.NewSignal[float32](splitRatio),
		SplitPercentSig: myui.NewSignal[float32](splitRatio * 100),
		ConnSig:         myui.NewSignal[bridge.ConnectionStatus](connStatus),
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
		IslandMode:      island.IslandHidden,
		DebugEnabled:    os.Getenv("VIBEVALLEY_DEBUG") == "1",
		PaletteState:    widgets.NewCommandPaletteState(),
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
	if s == nil || s.Host == nil {
		return false
	}
	return s.Host.PickFilesAsync(title, multiple, onPicked)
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
	core.SetLocale(localeToBCP47(loc))
	if changed {
		s.SyncIsland()
		s.BumpChrome()
	}
}

// OpenIslandTarget focuses the main window (dispatching onto the UI main thread when called
// from the background island stdout reader goroutine) and navigates to the clicked Dynamic Island target.
func (s *Shell) OpenIslandTarget(issueID string) {
	if s == nil {
		return
	}
	id := strings.TrimSpace(issueID)
	if id == "" {
		return
	}
	if platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil && myui.Current() == nil {
		s.Host.Update(func() {
			s.openIslandTargetOnMain(id)
		})
		return
	}
	s.openIslandTargetOnMain(id)
}

func (s *Shell) openIslandTargetOnMain(id string) {
	if s.Host != nil {
		s.Host.FocusMainWindow()
	}
	target := s.resolveIslandClickTarget(id)
	if s.OnOpenIslandTarget != nil {
		s.OnOpenIslandTarget(target)
		return
	}
	switch target.Kind {
	case island.IslandTargetInbox:
		s.Navigate(string(RouteInbox))
	case island.IslandTargetWorkspaceSession:
		s.Navigate(string(RouteProjects) + "/" + target.SessionID)
	case island.IslandTargetChannel:
		s.Navigate(string(RouteChannels) + "/" + target.ChannelID)
	case island.IslandTargetOrchestrator:
		s.Navigate(string(RouteChannels))
	case island.IslandTargetSessionRun:
		s.Navigate(string(RouteSessions) + "/" + target.SessionID)
	default:
		s.Navigate(string(RouteBoard) + "/" + target.IssueID)
	}
	s.Bump()
}

func (s *Shell) resolveIslandClickTarget(id string) island.IslandClickTarget {
	if id == "inbox" || id == "voice:active" {
		return island.IslandClickTarget{Kind: island.IslandTargetInbox}
	}
	if s.Island != nil {
		if cached, ok := s.Island.ResolveTarget(id); ok {
			return cached
		}
	}
	if s.Bridge != nil {
		if sessions := s.Bridge.Sessions(); sessions != nil {
			for _, sess := range sessions.Sessions {
				if string(sess.Id) == id {
					return island.ClickTargetForSession(sess)
				}
			}
		}
		if board := s.Bridge.Board(); board != nil {
			for _, iss := range board.Issues {
				if string(iss.Id) == id || fmt.Sprintf("%d", iss.Number) == id || fmt.Sprintf("i%d", iss.Number) == id {
					return island.IslandClickTarget{Kind: island.IslandTargetIssue, IssueID: string(iss.Id)}
				}
			}
		}
	}
	if strings.HasPrefix(id, "sess") || strings.Contains(id, ":") {
		return island.IslandClickTarget{Kind: island.IslandTargetSessionRun, SessionID: id}
	}
	return island.IslandClickTarget{Kind: island.IslandTargetIssue, IssueID: id}
}

// SyncIsland projects the latest StateFeed slices and Voice state into the Dynamic Island controller.
func (s *Shell) SyncIsland() island.GlancePulse {
	if s == nil || s.Island == nil || s.Bridge == nil {
		return island.GlancePulse{Kind: island.PulseNone}
	}
	s.mu.RLock()
	isEn := s.Locale == protocol.LocaleEn
	s.mu.RUnlock()
	glance, targets := island.BuildGlanceAndTargetsFromSlices(
		s.Bridge.Board(),
		s.Bridge.Sessions(),
		s.Bridge.Inbox(),
		s.Voice != nil && s.Voice.Snapshot().Active,
		s.Island.Settings(),
		isEn,
	)
	s.Island.RecordTargets(targets)
	return s.Island.ApplyGlance(glance)
}

func advanceSeqSignal(sig *myui.Signal[int64], next int64) {
	if sig == nil {
		return
	}
	cur := sig.Get()
	if next > cur {
		sig.Set(next)
		return
	}
	sig.Set(cur + 1)
}

func (s *Shell) syncConnSignal() {
	if s == nil || s.Bridge == nil || s.ConnSig == nil {
		return
	}
	status, _ := s.Bridge.Status()
	if s.ConnSig.Get() != status {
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
	if s.RouteSig != nil && s.RouteSig.Get() != route {
		s.RouteSig.Set(route)
	}
	if s.SidebarSig != nil && s.SidebarSig.Get() != sidebar {
		s.SidebarSig.Set(sidebar)
	}
	if s.SplitSig != nil && s.SplitSig.Get() != split {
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
	if s.Bridge != nil {
		if mask.Contains(protocol.SliceKindBoard) {
			advanceSeqSignal(s.BoardSeq, s.Bridge.Board().Seq)
		}
		if mask.Contains(protocol.SliceKindSessions) {
			advanceSeqSignal(s.SessionsSeq, s.Bridge.Sessions().Seq)
		}
		if mask.Contains(protocol.SliceKindCollab) {
			advanceSeqSignal(s.CollabSeq, s.Bridge.Collab().Seq)
		}
		if mask.Contains(protocol.SliceKindInbox) {
			advanceSeqSignal(s.InboxSeq, s.Bridge.Inbox().Seq)
		}
		if mask.Contains(protocol.SliceKindOps) {
			advanceSeqSignal(s.OpsSeq, s.Bridge.Ops().Seq)
		}
		if mask.Contains(protocol.SliceKindFarm) {
			advanceSeqSignal(s.FarmSeq, s.Bridge.Farm().Seq)
		}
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
func (s *Shell) Bump() {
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
// without mutating UI-thread reactive signals off-thread.
func (s *Shell) WakeFromBackground() {
	if s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			s.BumpChrome()
		})
	}
}

// WakeSliceFromBackground safely schedules a targeted per-slice signal update from any
// non-UI goroutine (e.g. StateFeed slice subscriptions or SSE streams).
func (s *Shell) WakeSliceFromBackground(mask protocol.SliceMask) {
	if s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			s.BumpSlice(mask)
		})
	}
}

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
		return fmt.Errorf("updater unavailable")
	}
	s.mu.RLock()
	u := s.Updater
	onQuit := s.OnQuit
	s.mu.RUnlock()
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
	case strings.HasPrefix(p, "/video"):
		s.Route = RouteVideo
		s.SubRoute = strings.TrimPrefix(p, "/video")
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
	next := !s.PaletteState.Open.Get()
	if next {
		s.PaletteState.Query.Set("")
		s.PaletteState.Selected.Set(0)
	}
	s.PaletteState.Open.Set(next)
	s.BumpChrome()
}

// Commands builds the current command palette action catalog (localized + dynamic Bridge entities).
func (s *Shell) Commands() []widgets.CommandItem {
	isEn := s.LocaleCode() == "en"
	catNav, catApp, catView, catAppearance, catDebug := "导航", "应用", "视图", "外观", "调试"
	catIssue, catChannel, catRepo := "工单", "频道", "项目"
	titleInbox, titleTheme, titleSidebar, titleShortcuts, titleQuickSwitch, titleDevTools :=
		"收件箱", "切换浅色 / 深色主题", "切换左侧栏", "快捷键一览", "快切频道 / 会话", "开发者工具"
	if isEn {
		catNav, catApp, catView, catAppearance, catDebug = "Navigate", "App", "View", "Appearance", "Debug"
		catIssue, catChannel, catRepo = "Issue", "Channel", "Project"
		titleInbox, titleTheme, titleSidebar, titleShortcuts, titleQuickSwitch, titleDevTools =
			"Inbox", "Toggle Light / Dark Theme", "Toggle Sidebar", "Keyboard Shortcuts", "Quick Switcher", "Open DevTools"
	}

	items := []widgets.CommandItem{
		{ID: "nav-dashboard", Title: locales.WebBasePlaceDashboardLabel(), Category: catNav, Icon: "log", Shortcut: FormatShortcut("Cmd+0"), Action: func() { s.Navigate(string(RouteDashboard)) }},
		{ID: "nav-channels", Title: locales.WebBasePlaceChatLabel(), Category: catNav, Icon: "chat", Shortcut: FormatShortcut("Cmd+1"), Action: func() { s.Navigate(string(RouteChannels)) }},
		{ID: "nav-board", Title: locales.WebBasePlaceIssuesLabel(), Category: catNav, Icon: "issues", Shortcut: FormatShortcut("Cmd+2"), Action: func() { s.Navigate(string(RouteBoard)) }},
		{ID: "nav-projects", Title: locales.WebBasePlaceWorkspaceName(), Category: catNav, Icon: "terminal", Shortcut: FormatShortcut("Cmd+3"), Action: func() { s.Navigate(string(RouteProjects)) }},
		{ID: "nav-video", Title: locales.WebBasePlaceVideoLabel(), Category: catNav, Icon: "video", Shortcut: FormatShortcut("Cmd+4"), Action: func() { s.Navigate(string(RouteVideo)) }},
		{ID: "nav-notes", Title: locales.WebBasePlaceContentLabel(), Category: catNav, Icon: "media", Shortcut: FormatShortcut("Cmd+5"), Action: func() { s.Navigate(string(RouteNotes)) }},
		{ID: "nav-farm", Title: locales.WebBasePlaceFarmLabel(), Category: catNav, Icon: "farm", Shortcut: FormatShortcut("Cmd+6"), Action: func() { s.Navigate(string(RouteFarm)) }},
		{ID: "nav-runtimes", Title: locales.WebBasePlaceRuntimesLabel(), Category: catNav, Icon: "runtimes", Shortcut: FormatShortcut("Cmd+7"), Action: func() { s.Navigate(string(RouteRuntimes)) }},
		{ID: "nav-agents", Title: locales.WebBasePlaceTeamLabel(), Category: catNav, Icon: "agents", Shortcut: FormatShortcut("Cmd+8"), Action: func() { s.Navigate(string(RouteAgents)) }},
		{ID: "nav-inbox", Title: titleInbox, Category: catNav, Icon: "inbox", Shortcut: FormatShortcut("Cmd+I"), Action: func() { s.Navigate(string(RouteInbox)) }},
		{ID: "nav-settings", Title: locales.WebBasePlaceSettingsLabel(), Category: catApp, Icon: "settings", Shortcut: FormatShortcut("Cmd+,"), Action: func() { s.Navigate(string(RouteSettings)) }},
		{ID: "open-quick-switcher", Title: titleQuickSwitch, Category: catNav, Icon: "search", Shortcut: FormatShortcut("Cmd+J"), Action: func() { s.TriggerQuickSwitcher() }},
		{ID: "open-shortcuts", Title: titleShortcuts, Category: catApp, Icon: "help", Shortcut: "?", Action: func() { s.OpenShortcutsModal() }},
		{ID: "toggle-theme", Title: titleTheme, Category: catAppearance, Icon: "appearance", Keywords: []string{"theme", "dark", "light", "深色", "浅色", "深浅色", "主题"}, Action: func() { s.ToggleTheme() }},
		{ID: "toggle-sidebar", Title: titleSidebar, Category: catView, Icon: "sidebar", Shortcut: FormatShortcut("Cmd+B"), Action: func() { s.ToggleSidebar() }},
		{ID: "toggle-split", Title: locales.ShellSplitPane(), Category: catView, Icon: "sidebarRight", Shortcut: FormatShortcut("Cmd+\\"), Action: func() { s.ToggleSplitPane() }},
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
			const maxEntities = 20
			added := 0
			for _, iss := range board.Issues {
				if added >= maxEntities {
					break
				}
				if iss.Status == protocol.IssueStatusDone || iss.Status == protocol.IssueStatusCanceled {
					continue
				}
				id := string(iss.Id)
				title := fmt.Sprintf("#%d %s", iss.Number, iss.Title)
				items = append(items, widgets.CommandItem{
					ID: "issue-" + id, Title: title, Category: catIssue, Icon: "issues",
					Action: func() { s.Navigate(string(RouteBoard) + "/" + id) },
				})
				added++
			}
			for i, rh := range board.RepoHealth {
				if i >= maxEntities || strings.TrimSpace(rh.Repo) == "" {
					break
				}
				repoName := rh.Repo
				items = append(items, widgets.CommandItem{
					ID: "repo-" + repoName, Title: repoName, Category: catRepo, Icon: "terminal",
					Action: func() { s.Navigate(string(RouteProjects) + "/" + repoName) },
				})
			}
		}
		if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
			const maxChannels = 20
			added := 0
			for _, ch := range collab.Chat.Channels {
				if added >= maxChannels || ch.Archived != nil {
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
					ID: "channel-" + chID, Title: "#" + label, Category: catChannel, Icon: "chat",
					Action: func() { s.Navigate(string(RouteChannels) + "/" + chID) },
				})
				added++
			}
		}
	}
	return items
}

// View builds the root reactive mygo/ui tree for the VibeValley desktop shell.
// Outer structure only remounts on opening/theme/locale switches; active routes
// and split terminals stay mounted across s.Bump() refreshes so focused inputs
// and interactive Ghostty terminals never lose focus or drop IME composition.
func (s *Shell) View() {
	type shellOuterKey struct {
		opening bool
		dark    bool
		locale  protocol.Locale
	}

	myui.DynamicOn(func() shellOuterKey {
		_ = s.ChromeRev.Get()
		connStatus := s.ConnSig.Get()
		if connStatus == bridge.ConnReady && s.OpeningVisible {
			s.OpeningVisible = false
		}
		return shellOuterKey{
			opening: s.OpeningVisible && connStatus == bridge.ConnBooting,
			dark:    s.Env.Palette.Dark,
			locale:  s.Locale,
		}
	}, func(ok shellOuterKey) {
		s.Env.BeginFrame()
		p := s.Env.Palette
		winSize := myui.Current().Size()

		shellRow := myui.Row().
			Label("vibevalley-shell").
			Style(
				style.Grow(1),
				style.Width(style.Percent(100)),
				style.Height(style.Percent(100)),
				style.Background(p.Page),
			).
			OnShortcut(myui.Cmd, myui.KeyK, func() { s.ToggleCommandPalette() }).
			OnShortcut(myui.Cmd, myui.KeyB, func() { s.ToggleSidebar() }).
			OnShortcut(myui.Cmd, myui.KeyBackslash, func() { s.ToggleSplitPane() }).
			OnShortcut(myui.Cmd, myui.KeyComma, func() { s.Navigate(string(RouteSettings)) }).
			OnShortcut(myui.Cmd, myui.Key0, func() { s.Navigate(string(RouteDashboard)) }).
			OnShortcut(myui.Cmd, myui.Key1, func() { s.Navigate(string(RouteChannels)) }).
			OnShortcut(myui.Cmd, myui.Key2, func() { s.Navigate(string(RouteBoard)) }).
			OnShortcut(myui.Cmd, myui.Key3, func() { s.Navigate(string(RouteProjects)) }).
			OnShortcut(myui.Cmd, myui.Key4, func() { s.Navigate(string(RouteVideo)) }).
			OnShortcut(myui.Cmd, myui.Key5, func() { s.Navigate(string(RouteNotes)) }).
			OnShortcut(myui.Cmd, myui.Key6, func() { s.Navigate(string(RouteFarm)) }).
			OnShortcut(myui.Cmd, myui.Key7, func() { s.Navigate(string(RouteRuntimes)) }).
			OnShortcut(myui.Cmd, myui.Key8, func() { s.Navigate(string(RouteAgents)) }).
			OnShortcut(myui.Cmd, myui.KeyI, func() { s.Navigate(string(RouteInbox)) }).
			OnShortcut(myui.Cmd, myui.KeyJ, func() { s.TriggerQuickSwitcher() }).
			OnShortcut(0, myui.KeyEscape, func() { s.Env.Layers.HandleEscape(); s.BumpChrome() })
		guiui.OnKeyOutsideText(shellRow, myui.Shift, myui.KeySlash, func() { s.ToggleShortcutsModal() }).
			Children(func() {
				if ok.opening {
					s.renderOpeningView(p)
					return
				}

				myui.Dynamic(func() {
					_ = s.ChromeRev.Get()
					_ = s.RouteSig.Get()
					_ = s.InboxSeq.Get()
					_ = s.CollabSeq.Get()
					_ = s.SessionsSeq.Get()
					connStatus := s.ConnSig.Get()
					compactRail := isCompactRailWidth(readWindowWidth(winSize))
					if s.SidebarSig.Get() {
						s.renderRail(p, connStatus, compactRail)
					}
				})

				// Main content area sits directly beside the Papertrails rail with NO
				// redundant shell top bar — each view owns its own single clean 44px draggable header.
				myui.Column().Style(
					style.Grow(1), style.MinWidth(0), style.MinHeight(0),
					style.Height(style.Percent(100)),
					style.Background(p.Page),
				).Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
						renderMainPane := func() {
							myui.Column().Style(
								style.Grow(1),
								style.MinWidth(0), style.MinHeight(0),
								style.Width(style.Percent(100)),
								style.Height(style.Percent(100)),
								style.Overflow(style.Clip),
							).Children(func() {
								if s.ReactiveMainView && s.RenderMainView != nil {
									myui.DynamicOn(func() RouteID {
										return s.RouteSig.Get()
									}, func(_ RouteID) {
										s.RenderMainView(s)
									})
								} else {
									myui.Dynamic(func() {
										_ = s.RouteSig.Get()
										_ = s.ChromeRev.Get()
										_ = s.Rev.Get()
										if s.RenderMainView != nil {
											s.RenderMainView(s)
										} else {
											s.renderDefaultPlaceholder(p)
										}
									})
								}
							})
						}
						renderRightSplit := func() {
							myui.Column().
								Label("shell-right-split-pane").
								Style(
									style.Grow(1),
									style.MinWidth(0), style.MinHeight(0),
									style.Width(style.Percent(100)),
									style.Height(style.Percent(100)),
									style.Background(p.Side),
									style.Overflow(style.Clip),
								).Children(func() {
								if s.ReactiveMainView && s.RenderSplitPane != nil {
									s.RenderSplitPane(s)
								} else {
									myui.Dynamic(func() {
										_ = s.ChromeRev.Get()
										_ = s.Rev.Get()
										if s.RenderSplitPane != nil {
											s.RenderSplitPane(s)
										} else {
											myui.Box().Style(style.Padding(16), style.MinWidth(0)).Children(func() {
												components.EllipsisText(locales.ShellSplitPane(), style.TextColor(p.Muted))
											})
										}
									})
								}
							})
						}
						myui.Watch(s.SplitPercentSig.Get, func(pct, _ float32) {
							s.syncSplitRatioFromPercent(pct)
						})
						if s.SidebarWidthSig != nil {
							myui.Watch(s.SidebarWidthSig.Get, func(w, _ float32) { s.syncSidebarWidth(w) })
						}
						if s.RightPaneWidthSig != nil {
							myui.Watch(s.RightPaneWidthSig.Get, func(w, _ float32) { s.syncRightPaneWidth(w) })
						}
						myui.DynamicOn(func() bool {
							return s.SplitSig.Get() && !shouldAutoCollapseRightPane(readWindowWidth(winSize))
						}, func(open bool) {
							if !open {
								renderMainPane()
								return
							}
							components.SplitPercent(s.SplitPercentSig, renderMainPane, renderRightSplit).
								Limits(myui.SplitLimits{FirstMin: ResponsiveMinMainReadingWidth, SecondMin: 240}).
								Reset(defaultSplitRatio * 100).
								Label("shell-split-pane")
						})
					})
					myui.Dynamic(func() {
						s.renderReconnectBanner(p)
					})
				})

				paletteLabels := widgets.CommandPaletteLabels{
					Placeholder: "搜索页面、工单、频道或命令…",
					EmptyText:   "没有匹配的命令",
					ClearLabel:  locales.CommonClose(),
				}
				if ok.locale == protocol.LocaleEn {
					paletteLabels = widgets.CommandPaletteLabels{
						Placeholder: "Search pages, issues, channels, or commands...",
						EmptyText:   "No matching commands",
						ClearLabel:  locales.CommonClose(),
					}
				}
				widgets.CommandPaletteWithLabels(p, s.Env.Layers, s.PaletteState, s.Commands(), paletteLabels)
				s.renderShortcutsModal(p)
				if s.ExtraOverlay != nil {
					s.ExtraOverlay(p)
				}
				myui.Dynamic(func() {
					_ = s.ChromeRev.Get()
					if s.Toasts != nil {
						_ = s.Toasts.Rev().Get()
						s.Toasts.SetLabels(widgets.ToastLabels{DismissLabel: locales.CommonDismiss()})
						s.Toasts.Render(p)
					}
				})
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
			components.AgentAvatar("owner", "owner", 52, p)
			myui.Text("VibeValley").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.Size2XL.Size),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)
			myui.Text(locales.ShellStartingNativeWorkspace()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.SizeSM.Size),
				style.TextColor(p.Muted),
			)
		})
}

func (s *Shell) navItemActive(it NavItem) bool {
	s.mu.RLock()
	route := s.Route
	sub := s.SubRoute
	s.mu.RUnlock()

	switch it.Route {
	case RouteProjects:
		return route == RouteProjects || route == RouteSessions
	case RouteVideo:
		return route == RouteVideo || route == RouteMedia
	case RouteRuntimes:
		return route == RouteRuntimes || (route == RouteSettings && strings.HasPrefix(sub, "/runtimes"))
	case RouteAgents:
		return route == RouteAgents || (route == RouteSettings && strings.HasPrefix(sub, "/agents"))
	case RouteSettings:
		return route == RouteSettings && !strings.HasPrefix(sub, "/runtimes") && !strings.HasPrefix(sub, "/agents")
	default:
		return route == it.Route
	}
}

func (s *Shell) navItemTitle(it NavItem) string {
	if it.LabelFn != nil {
		if translated := it.LabelFn(); translated != "" {
			return translated
		}
	}
	return it.Label
}

func (s *Shell) renderRail(p components.Palette, connStatus bridge.ConnectionStatus, compact bool) {
	railW := fullRailWidth
	if compact {
		railW = compactRailWidth
	}

	myui.Column().
		Label("nav-rail").
		Style(
			style.Width(railW),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.PaddingLeft(1),
			style.Align(style.Center),
			style.Background(p.Rail),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Top 28px (h-7) draggable window titlebar strip aligning with macOS traffic lights at (12, 11).
			myui.Box().DragWindow().Style(
				style.Dynamic(func() style.Attr {
					topSpacer := float32(28)
					if bar := myui.Current().TitleBar().Get(); bar.Bottom+4 > topSpacer {
						topSpacer = bar.Bottom + 4
					}
					return style.Height(topSpacer)
				}),
				style.Width(style.Percent(100)),
				style.NoShrink(true),
			)

			// Hero owner avatar slot ("总览") with pt-1 pb-2 matching apps/mac/ui/app/Shell.tsx:317.
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.NoShrink(true),
				style.PaddingTop(4),
				style.PaddingBottom(8),
				style.Align(style.Center),
			).Children(func() {
				s.renderRailHeroSlot(p, connStatus, compact)
			})

			s.renderRailDivider(p, 0, 0, compact)

			// Primary work & setup navigation groups (py-2, gap-1 = 4px).
			myui.Column().Style(
				style.Grow(1),
				style.MinHeight(0),
				style.Width(style.Percent(100)),
				style.PaddingY(8),
				style.Gap(4),
				style.Align(style.Center),
			).Children(func() {
				for _, item := range DefaultNavItems {
					if item.Group != "work" {
						continue
					}
					s.renderRailNavSlot(item, s.navBadgeForRoute(item.Route), compact, p)
				}

				s.renderRailDivider(p, 4, 4, compact)

				for _, item := range DefaultNavItems {
					if item.Group != "setup" {
						continue
					}
					s.renderRailNavSlot(item, navBadgeInfo{}, compact, p)
				}

				if s.DebugEnabled {
					s.renderRailNavSlot(NavItem{
						Route: RouteDevTools, Path: string(RouteDevTools), Icon: "bug", Label: "DevTools",
					}, navBadgeInfo{}, compact, p)
				}
			})

			// Bottom pinned section: divider + optional update slot + Settings slot.
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.NoShrink(true),
				style.PaddingTop(8),
				style.PaddingBottom(12),
				style.Gap(4),
				style.Align(style.Center),
			).Children(func() {
				s.renderRailDivider(p, 0, 4, compact)
				s.renderRailUpdateSlot(p, compact)
				for _, item := range DefaultNavItems {
					if item.Group == "bottom" {
						s.renderRailNavSlot(item, navBadgeInfo{}, compact, p)
					}
				}
			})
		})
}

func (s *Shell) renderRailDivider(p components.Palette, marginTop, marginBottom float32, compact bool) {
	divW := float32(32)
	if compact {
		divW = 24
	}
	attrs := []style.Attr{
		style.Height(1),
		style.Width(divW),
		style.NoShrink(true),
		style.Background(p.OnRail.Alpha(0.10)),
	}
	if marginTop > 0 {
		attrs = append(attrs, style.MarginTop(marginTop))
	}
	if marginBottom > 0 {
		attrs = append(attrs, style.MarginBottom(marginBottom))
	}
	myui.Box().Style(attrs...)
}

func (s *Shell) renderRailHeroSlot(p components.Palette, connStatus bridge.ConnectionStatus, compact bool) {
	active := s.Route == RouteDashboard || s.Route == RouteInbox
	title := locales.WebBasePlaceDashboardLabel()
	if title == "" {
		title = locales.ShellOverview()
	}
	slotW, slotH, avSz, barTop := float32(64), float32(64), float32(40), float32(24)
	if compact {
		slotW, slotH, avSz, barTop = 40, 40, 32, 12
	}

	attrs := []style.Attr{
		style.Direction(style.Vertical),
		style.Width(slotW), style.Height(slotH), style.PaddingX(2), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center), style.Gap(2),
		style.Radius(components.DefaultRadii.LG), style.Cursor(style.CursorPointer),
	}
	textColor := p.OnRail.Alpha(0.65)
	if active {
		attrs = append(attrs, style.Background(p.RailActive))
		textColor = p.OnRail
	} else {
		attrs = append(attrs, style.Hover(style.Background(p.Hover)))
	}

	dotColor := p.Leaf
	if connStatus == bridge.ConnFailed {
		dotColor = p.Berry
	} else if connStatus == bridge.ConnReconnecting || connStatus == bridge.ConnBooting {
		dotColor = p.Faint
	}

	myui.ButtonBase().
		Label("Dashboard").
		Tooltip(s.heroTooltip(title)).
		Style(attrs...).
		OnClick(func() { s.Navigate(string(RouteDashboard)) }).
		Children(func() {
			if active {
				myui.Box().Style(
					style.Position(style.Absolute), style.Left(0), style.Top(barTop),
					style.Width(2), style.Height(16), style.Radius(1), style.Background(p.Accent),
				)
			}
			myui.Box().Style(style.Width(avSz), style.Height(avSz), style.NoShrink(true)).Children(func() {
				components.AgentAvatar("owner", "owner", avSz, p)
				myui.Box().Style(
					style.Position(style.Absolute), style.Right(-2), style.Bottom(-2),
					style.Width(12), style.Height(12), style.Radius(6),
					style.Background(dotColor), style.BorderWidth(2), style.BorderColor(p.Rail),
				)
			})
			if !compact {
				components.EllipsisText(
					title,
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(components.DefaultTypography.Size2XS.Size),
					style.FontWeight(400),
					style.TextColor(textColor),
					style.MaxWidth(60),
				)
			}
		})
}

func (s *Shell) renderRailNavSlot(it NavItem, badge navBadgeInfo, compact bool, p components.Palette) {
	active := s.navItemActive(it)
	title := s.navItemTitle(it)
	targetPath := it.Path
	if targetPath == "" {
		targetPath = string(it.Route)
	}
	slotW, slotH, iconSz, barTop := float32(64), float32(50), float32(24), float32(17)
	if compact {
		slotW, slotH, iconSz, barTop = 40, 40, 20, 12
	}

	attrs := []style.Attr{
		style.Direction(style.Vertical),
		style.Width(slotW), style.Height(slotH), style.PaddingX(2), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center), style.Gap(2),
		style.Radius(components.DefaultRadii.LG), style.Cursor(style.CursorPointer),
	}
	iconColor := p.OnRail.Alpha(0.65)
	textColor := p.OnRail.Alpha(0.65)
	if active {
		attrs = append(attrs, style.Background(p.RailActive))
		iconColor = p.OnRail
		textColor = p.OnRail
	} else {
		attrs = append(attrs, style.Hover(style.Background(p.Hover)))
	}

	myui.ButtonBase().
		Label(it.Label).
		Tooltip(buildNavTooltip(title, badge)).
		Style(attrs...).
		OnClick(func() { s.Navigate(targetPath) }).
		Children(func() {
			if active {
				myui.Box().Style(
					style.Position(style.Absolute), style.Left(0), style.Top(barTop),
					style.Width(2), style.Height(16), style.Radius(1), style.Background(p.Accent),
				)
			}
			components.Icon(it.Icon, iconSz, iconColor)
			if !compact {
				// VV-058: Lock rail nav label to constant Medium weight to prevent layout shift on active switch.
				components.EllipsisText(
					title,
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(components.DefaultTypography.Size2XS.Size),
					style.FontWeight(style.Weight(components.FontWeightMedium)),
					style.TextColor(textColor),
					style.MaxWidth(60),
				)
			}
			renderRailBadge(badge, compact, p)
		})
}

func (s *Shell) renderDefaultPlaceholder(p components.Palette) {
	myui.Box().Style(style.Grow(1), style.Padding(24)).Children(func() {
		myui.Text(routeDisplayName(s.Route)).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(components.DefaultTypography.SizeXL.Size),
			style.FontWeight(500),
			style.TextColor(p.Ink),
		)
	})
}

func routeDisplayName(r RouteID) string {
	switch r {
	case RouteDashboard, RouteInbox:
		return "总览"
	case RouteBoard:
		return "工单"
	case RouteProjects, RouteSessions:
		return "项目"
	case RouteChannels:
		return "频道"
	case RouteNotes:
		return "笔记"
	case RouteVideo, RouteMedia:
		return "视频"
	case RouteFarm:
		return "农场"
	case RouteRuntimes:
		return "环境"
	case RouteAgents:
		return "队友"
	case RouteSettings:
		return "设置"
	case RouteDevTools:
		return "调试"
	default:
		return "VibeValley"
	}
}
