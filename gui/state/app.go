package state

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	myi18n "github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// App is the shared pure-Go reactive workbench context passed to all gui/pages/* views
// and embedded by desktop.Shell.
type App struct {
	mu sync.RWMutex

	Store  *Store
	Bridge *bridge.Bridge
	Env    *design.Environment
	Voice  *VoiceController
	Toasts *design.ToastStack
	Port   HostPort

	// Reactive chrome signals (the 8 slice/conn/rev signals live exclusively on Store).
	RouteSig          *myui.Signal[RouteID]
	SidebarSig        *myui.Signal[bool]
	SplitSig          *myui.Signal[bool]
	SplitRatioSig     *myui.Signal[float32]
	SidebarWidthSig   *myui.Signal[float32]
	RightPaneWidthSig *myui.Signal[float32]
	FocusTargetSig    *myui.Signal[string]
	ChromeRev         *myui.Signal[uint64]

	Route          RouteID
	SubRoute       string
	ThemeChoice    string // "light" | "dark" | "system"
	Locale         protocol.Locale
	SidebarOpen    bool
	SplitPaneOpen  bool
	SplitRatio     float32
	DioramaClockMS *int64

	OnSelectTarget func(RouteID, string) bool
	OnLinkedNote   func(protocol.Note)
	CurrentObject  func(RouteID) string
	OnOpenTerminal func(cwd string)
	OnOpenFile     func(path string, line int)
	RenderView     func(*App)
	ExtraOverlay   func(design.Palette)

	sources         []returnPoint
	navigationEpoch atomic.Uint64
	outbox          outboxConfirmation
	scrollStates    map[string]*myui.ScrollState
	tasks           *kitcore.TaskGroup
}

// NewApp constructs a pure-Go App backed by a fresh Store for page tests and headless contexts.
func NewApp(b *bridge.Bridge, dark bool) *App {
	st := NewStoreWithBridge(b, dark, nil)
	return NewAppWithStore(st, dark)
}

// NewAppWithStore constructs a pure-Go App over an existing reactive Store.
func NewAppWithStore(st *Store, dark bool) *App {
	if st == nil {
		st = NewStore(dark, nil)
	}
	themeChoice := "light"
	if dark {
		themeChoice = "dark"
	}
	if st.Router != nil {
		st.Router.Transition = myui.PageNone
		st.Router.Replace(string(RouteBoard))
	}
	a := &App{
		Store:             st,
		Bridge:            st.Bridge,
		Env:               st.Env,
		Voice:             NewVoiceController(),
		Toasts:            design.NewToastStack(),
		RouteSig:          myui.NewSignal[RouteID](RouteBoard),
		SidebarSig:        myui.NewSignal[bool](true),
		SplitSig:          myui.NewSignal[bool](false),
		SplitRatioSig:     myui.NewSignal[float32](0.65),
		SidebarWidthSig:   myui.NewSignal[float32](256),
		RightPaneWidthSig: myui.NewSignal[float32](376),
		FocusTargetSig:    myui.NewSignal[string](""),
		ChromeRev:         myui.NewSignal[uint64](1),
		Route:             RouteBoard,
		ThemeChoice:       themeChoice,
		Locale:            protocol.LocaleZh,
		SidebarOpen:       true,
		SplitPaneOpen:     false,
		SplitRatio:        0.65,
		outbox:            outboxConfirmation{open: myui.NewSignal(false)},
		tasks:             kitcore.NewTaskGroup(context.Background()),
	}
	initLocaleBridge("zh-Hans")
	core.SetLocale("zh-Hans")
	return a
}

var (
	appLocaleBridgeOnce sync.Once
	appLocaleBridgeTag  atomic.Pointer[string]
)

func initLocaleBridge(tag string) {
	t := tag
	appLocaleBridgeTag.Store(&t)
	appLocaleBridgeOnce.Do(func() {
		myi18n.SetLocaleFunc(func() string {
			if p := appLocaleBridgeTag.Load(); p != nil {
				return *p
			}
			return "zh-Hans"
		})
	})
}

// LocaleCode returns "en" when the active locale is English, otherwise "zh".
func (a *App) LocaleCode() string {
	if a == nil {
		return "zh"
	}
	a.mu.RLock()
	loc := a.Locale
	a.mu.RUnlock()
	if loc == protocol.LocaleEn {
		return "en"
	}
	return "zh"
}

// LocaleTag returns the active BCP 47 locale tag ("zh-Hans" or "en").
func (a *App) LocaleTag() string {
	if a.LocaleCode() == "en" {
		return "en"
	}
	return "zh-Hans"
}

// Text returns en when the active locale is English, otherwise zh.
func (a *App) Text(zh, en string) string {
	if a != nil && a.LocaleCode() == "en" {
		return en
	}
	return zh
}

// SetLocale switches active locale, delegating to HostPort.SetLocale when mounted in desktop Shell.
func (a *App) SetLocale(loc protocol.Locale) {
	if a == nil {
		return
	}
	if a.Port.SetLocale != nil {
		a.Port.SetLocale(loc)
		return
	}
	if loc != protocol.LocaleEn {
		loc = protocol.LocaleZh
	}
	tag := "zh-Hans"
	if loc == protocol.LocaleEn {
		tag = "en"
	}
	a.mu.Lock()
	a.Locale = loc
	a.mu.Unlock()
	initLocaleBridge(tag)
	core.SetLocale(tag)
	if a.Store != nil && a.Store.Locale != nil {
		a.Store.Locale.Set(loc)
	}
	a.BumpChrome()
}

// SetTheme switches theme choice ("light" | "dark" | "system").
func (a *App) SetTheme(choice string) {
	if a == nil {
		return
	}
	if a.Port.SetTheme != nil {
		a.Port.SetTheme(choice)
		return
	}
	dark := choice == "dark"
	a.mu.Lock()
	a.ThemeChoice = choice
	a.mu.Unlock()
	if a.Env != nil {
		a.Env.SetDark(dark)
	}
	if a.Store != nil && a.Store.Dark != nil {
		a.Store.Dark.Set(dark)
	}
	a.BumpChrome()
}

// ToggleTheme flips between light and dark palettes.
func (a *App) ToggleTheme() {
	if a == nil {
		return
	}
	if a.Env != nil && a.Env.Palette.Dark {
		a.SetTheme("light")
	} else {
		a.SetTheme("dark")
	}
}

// ScrollState returns a persistent ScrollState scoped to this App instance and key name.
func (a *App) ScrollState(name string) *myui.ScrollState {
	if a == nil {
		return myui.NewScrollState()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scrollStates == nil {
		a.scrollStates = make(map[string]*myui.ScrollState)
	}
	if st, ok := a.scrollStates[name]; ok && st != nil {
		return st
	}
	st := myui.NewScrollState()
	a.scrollStates[name] = st
	return st
}

// PersistentScroll mounts a ScrollContainer outside myui.Dynamic backed by an App-scoped ScrollState.
func (a *App) PersistentScroll(p design.Palette, name string, body func()) myui.Element {
	return design.PersistentScroll(p, a.ScrollState(name), body)
}

// TrackRev reads Store.Rev and ChromeRev so a Dynamic block subscribes to refreshes.
func (a *App) TrackRev() {
	if a == nil {
		return
	}
	if a.Store != nil && a.Store.Rev != nil {
		_ = a.Store.Rev.Get()
	}
	if a.ChromeRev != nil {
		_ = a.ChromeRev.Get()
	}
}

// TrackSeqSig reads a slice sequence signal when non-nil so a Dynamic block subscribes to updates.
func TrackSeqSig(sig *myui.Signal[int64]) {
	if sig != nil {
		_ = sig.Get()
	}
}

// TrackLocal reads one or more page-local revision signals so a Dynamic or Memo scope subscribes.
func TrackLocal(sigs ...*myui.Signal[uint64]) {
	for _, sig := range sigs {
		if sig != nil {
			_ = sig.Get()
		}
	}
}

// TrackSlices reads Rev, ChromeRev, and the slice sequence signals selected by mask.
func (a *App) TrackSlices(mask protocol.SliceMask) {
	if a == nil {
		return
	}
	a.TrackRev()
	if a.Store == nil {
		return
	}
	if mask&protocol.SliceMaskBoard != 0 {
		TrackSeqSig(a.Store.BoardSeq)
	}
	if mask&protocol.SliceMaskSessions != 0 {
		TrackSeqSig(a.Store.SessionSeq)
	}
	if mask&protocol.SliceMaskCollab != 0 {
		TrackSeqSig(a.Store.CollabSeq)
	}
	if mask&protocol.SliceMaskInbox != 0 {
		TrackSeqSig(a.Store.InboxSeq)
	}
	if mask&protocol.SliceMaskOps != 0 {
		TrackSeqSig(a.Store.OpsSeq)
	}
	if mask&protocol.SliceMaskFarm != 0 {
		TrackSeqSig(a.Store.FarmSeq)
	}
}

// SyncConnSignal reconciles Store.ConnStatus with Bridge.Status on the UI thread.
func (a *App) SyncConnSignal() {
	if a == nil || a.Bridge == nil || a.Store == nil || a.Store.ConnStatus == nil {
		return
	}
	status, errMsg := a.Bridge.Status()
	if a.Store.ConnError != nil && a.Store.ConnError.Peek() != errMsg {
		a.Store.ConnError.Set(errMsg)
	}
	if a.Store.ConnStatus.Peek() != status {
		a.Store.ConnStatus.Set(status)
		if a.Port.OnConnStatusChanged != nil {
			a.Port.OnConnStatusChanged(status)
		}
	}
}

// SyncChromeSignals reconciles RouteSig, SidebarSig, SplitSig, Router path, and ConnStatus on the UI thread.
func (a *App) SyncChromeSignals() {
	if a == nil {
		return
	}
	a.mu.RLock()
	route := a.Route
	sub := a.SubRoute
	sidebar := a.SidebarOpen
	split := a.SplitPaneOpen
	a.mu.RUnlock()
	if a.RouteSig != nil && a.RouteSig.Peek() != route {
		a.RouteSig.Set(route)
	}
	if a.Store != nil && a.Store.Router != nil && route != "" {
		wantPath := string(route) + sub
		if myui.Untrack(a.Store.Router.Path) != wantPath {
			a.Store.Router.Replace(wantPath)
		}
	}
	if a.SidebarSig != nil && a.SidebarSig.Peek() != sidebar {
		a.SidebarSig.Set(sidebar)
	}
	if a.SplitSig != nil && a.SplitSig.Peek() != split {
		a.SplitSig.Set(split)
	}
	a.SyncConnSignal()
}

// Invalidate requests a repaint from the host window when mounted.
func (a *App) Invalidate() {
	if a != nil && a.Port.Invalidate != nil {
		a.Port.Invalidate()
	}
}

// BumpLocal increments only the supplied page-scoped revision signals without touching Store.Rev or ChromeRev.
func (a *App) BumpLocal(sigs ...*myui.Signal[uint64]) {
	for _, sig := range sigs {
		if sig != nil {
			sig.Set(sig.Peek() + 1)
		}
	}
	a.Invalidate()
}

// BumpSlice updates only the per-slice signal(s) named in mask on the UI thread.
func (a *App) BumpSlice(mask protocol.SliceMask) {
	if a == nil {
		return
	}
	if mask == protocol.SliceMaskEmpty || mask.Contains(protocol.SliceKindInbox) {
		a.SyncVoiceFromInbox()
	}
	if a.Store != nil {
		a.Store.AdvanceSlice(mask)
	}
	a.SyncConnSignal()
	if mask == protocol.SliceMaskEmpty && a.ChromeRev != nil {
		a.ChromeRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	a.Invalidate()
}

// BumpChrome refreshes only shell chrome signals without invalidating per-slice route subscribers.
func (a *App) BumpChrome() {
	if a == nil {
		return
	}
	a.SyncChromeSignals()
	if a.ChromeRev != nil {
		a.ChromeRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	a.Invalidate()
}

// Bump triggers a coarse reactive UI rebuild on the UI thread.
func (a *App) Bump() {
	if a == nil {
		return
	}
	a.SyncChromeSignals()
	if a.ChromeRev != nil {
		a.ChromeRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	if a.Store != nil && a.Store.Rev != nil {
		a.Store.Rev.Update(func(v uint64) uint64 { return v + 1 })
	}
	a.Invalidate()
}

// Disconnected reports whether the bridge is in ConnFailed or ConnReconnecting state.
func (a *App) Disconnected() bool {
	if a == nil || a.Store == nil || a.Store.ConnStatus == nil {
		return false
	}
	status := a.Store.ConnStatus.Get()
	return status == bridge.ConnFailed || status == bridge.ConnReconnecting
}

// IsAppRunning reports whether a live native desktop event loop is running.
func (a *App) IsAppRunning() bool {
	return a != nil && a.Port.IsAppRunning != nil && a.Port.IsAppRunning()
}

// HasLiveWindow reports whether a live desktop window is currently mounted.
func (a *App) HasLiveWindow() bool {
	return a != nil && a.Port.HasLiveWindow != nil && a.Port.HasLiveWindow()
}

// UpdateOnMain runs fn on the UI main thread when a live window is active, or synchronously in headless mode.
func (a *App) UpdateOnMain(fn func()) {
	if fn == nil {
		return
	}
	if a != nil && a.Store != nil && a.HasLiveWindow() {
		a.Store.DispatchUI(fn)
		return
	}
	fn()
}

// WakeFromBackground schedules a chrome refresh from any background goroutine.
func (a *App) WakeFromBackground() {
	if a == nil {
		return
	}
	if a.Port.WakeFromBackground != nil {
		a.Port.WakeFromBackground()
		return
	}
	a.UpdateOnMain(func() { a.BumpChrome() })
}

// WakeSliceFromBackground schedules a targeted slice refresh from any background goroutine.
func (a *App) WakeSliceFromBackground(mask protocol.SliceMask) {
	if a == nil {
		return
	}
	if a.Port.WakeSliceFromBackground != nil {
		a.Port.WakeSliceFromBackground(mask)
		return
	}
	a.UpdateOnMain(func() { a.BumpSlice(mask) })
}

func (a *App) ensureTasks() *kitcore.TaskGroup {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tasks == nil {
		a.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return a.tasks
}

// RunAsync runs work synchronously in headless test mode and on App's TaskGroup in live desktop mode.
func (a *App) RunAsync(name string, work func(context.Context)) {
	if work == nil {
		return
	}
	if a == nil || !a.IsAppRunning() {
		work(context.Background())
		return
	}
	a.ensureTasks().Go(name, func(ctx context.Context) {
		work(ctx)
		a.WakeFromBackground()
	})
}

// RunRPCAsync executes Bridge.CallRaw asynchronously in live app mode (delivering onDone on UI thread)
// and synchronously in headless test mode for deterministic tests.
func (a *App) RunRPCAsync(
	name string,
	timeout time.Duration,
	op string,
	req any,
	onDone func(bridge.CallReply, error),
) {
	if a == nil || a.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !a.IsAppRunning() || !a.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		reply, err := a.Bridge.CallRaw(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(reply, err)
		}
		return
	}
	a.ensureTasks().Go("rpc-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		reply, err := a.Bridge.CallRaw(ctx, op, req)
		cancel()
		if onDone != nil {
			a.UpdateOnMain(func() {
				onDone(reply, err)
			})
		}
	})
}
