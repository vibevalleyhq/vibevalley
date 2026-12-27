package state

import (
	"context"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/dictation"
)

// App is the shared pure-Go reactive workbench context passed to all gui/pages/* views
// and embedded by desktop.Shell.
type App struct {
	mu sync.RWMutex

	Store     *Store
	Bridge    *bridge.Bridge
	Env       *design.Environment
	Voice     *VoiceController
	Dictation *dictation.Controller
	Toasts    *design.ToastStack
	Port      HostPort

	// Reactive chrome signals (the 8 slice/conn/rev signals and Router live exclusively on Store).
	// SplitRatioSig holds the main pane split percentage in [25, 85] (bound directly to myui.SplitPercent).
	SidebarSig        *myui.Signal[bool]
	SplitSig          *myui.Signal[bool]
	SplitRatioSig     *myui.Signal[float32]
	SidebarWidthSig   *myui.Signal[float32]
	RightPaneWidthSig *myui.Signal[float32]
	FocusTargetSig    *myui.Signal[string]
	ChromeRev         *myui.Signal[uint64]
	DictationSig      *myui.Signal[dictation.Snapshot]
	ArchivedInbox     *myui.Store[map[string]bool]

	// Optional pluggable dictation engine factory (e.g. OS-native SFSpeechRecognizer, local model, or test stub).
	DictationEngineFactory func(a *App, lang string) (dictation.Engine, error)

	ThemeChoice    string // "light" | "dark" | "system"
	Locale         protocol.Locale
	DioramaClockMS *int64

	OnSelectTarget func(RouteID, string) bool
	OnLinkedNote   func(protocol.Note)
	CurrentObject  func(RouteID) string
	OnOpenTerminal func(cwd string)
	OnOpenFile     func(path string, line int)
	RouteView      func(*myui.Route)
	ExtraOverlay   func(design.Palette)

	// Single-direction location snapshot synchronized from Store.Router for race-free
	// background goroutine reads (CurrentRoute/CurrentSubRoute) and deduping Watch callbacks.
	lastLocation         string
	lastRoute            RouteID
	lastSubRoute         string
	sources              []returnPoint
	navigationEpoch      atomic.Uint64
	outbox               outboxConfirmation
	scrollStates         map[string]*myui.ScrollState
	tasks                *kitcore.TaskGroup
	dictationOnCommit    func(string)
	dictationCommitOwner string
	dictationWasActive   bool
	dictationSuppress    bool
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
	st.ApplyLocale(protocol.LocaleZh)
	a := &App{
		Store:             st,
		Bridge:            st.Bridge,
		Env:               st.Env,
		Voice:             NewVoiceController(),
		Dictation:         dictation.NewController(nil),
		Toasts:            design.NewToastStack(),
		SidebarSig:        myui.NewSignal[bool](true),
		SplitSig:          myui.NewSignal[bool](false),
		SplitRatioSig:     myui.NewSignal[float32](65),
		SidebarWidthSig:   myui.NewSignal[float32](256),
		RightPaneWidthSig: myui.NewSignal[float32](376),
		FocusTargetSig:    myui.NewSignal[string](""),
		ChromeRev:         myui.NewSignal[uint64](1),
		DictationSig:      myui.NewSignal(dictation.Snapshot{Phase: dictation.PhaseIdle}),
		ArchivedInbox:     myui.NewStore(map[string]bool{}),
		ThemeChoice:       themeChoice,
		Locale:            protocol.LocaleZh,
		lastLocation:      string(RouteBoard),
		lastRoute:         RouteBoard,
		outbox:            outboxConfirmation{open: myui.NewSignal(false)},
		tasks:             kitcore.NewTaskGroup(context.Background()),
	}
	a.Dictation.Subscribe(a.handleDictationSnapshot)
	return a
}

// WithLock executes fn while holding App's write lock (shared by embedding desktop.Shell).
func (a *App) WithLock(fn func()) {
	if a == nil || fn == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	fn()
}

// WithRLock executes fn while holding App's read lock (shared by embedding desktop.Shell).
func (a *App) WithRLock(fn func()) {
	if a == nil || fn == nil {
		return
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	fn()
}

// Tasks returns App's managed background TaskGroup, allocating one lazily if needed.
func (a *App) Tasks() *kitcore.TaskGroup {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.tasks == nil {
		a.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return a.tasks
}

// SidebarOpen reports whether the left navigation rail is expanded (non-reactive peek).
func (a *App) SidebarOpen() bool {
	if a == nil || a.SidebarSig == nil {
		return true
	}
	return a.SidebarSig.Peek()
}

// SetSidebarOpen updates left navigation rail visibility.
func (a *App) SetSidebarOpen(open bool) {
	if a == nil {
		return
	}
	if a.Port.SetSidebarOpen != nil {
		a.Port.SetSidebarOpen(open)
		return
	}
	if a.SidebarSig != nil && a.SidebarSig.Peek() != open {
		a.SidebarSig.Set(open)
	}
	a.BumpChrome()
}

// SplitPaneOpen reports whether the right split pane is currently open (non-reactive peek).
func (a *App) SplitPaneOpen() bool {
	if a == nil || a.SplitSig == nil {
		return false
	}
	return a.SplitSig.Peek()
}

// SetSplitPaneOpen updates right split-pane visibility.
func (a *App) SetSplitPaneOpen(open bool) {
	if a == nil {
		return
	}
	if a.Port.SetSplitPaneOpen != nil {
		a.Port.SetSplitPaneOpen(open)
		return
	}
	if a.SplitSig != nil && a.SplitSig.Peek() != open {
		a.SplitSig.Set(open)
	}
	a.BumpChrome()
}

// SplitRatio returns the main/split ratio in [0.25, 0.85] (non-reactive peek).
func (a *App) SplitRatio() float32 {
	if a == nil || a.SplitRatioSig == nil {
		return 0.65
	}
	return a.SplitRatioSig.Peek() / 100
}

// SplitRatioReactive returns the main/split ratio in [0.25, 0.85] and subscribes to SplitRatioSig.
func (a *App) SplitRatioReactive() float32 {
	if a == nil || a.SplitRatioSig == nil {
		return 0.65
	}
	return a.SplitRatioSig.Get() / 100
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

// IsZh reports whether the active UI locale is Chinese (the default, also when unset).
func (a *App) IsZh() bool {
	return a.LocaleCode() != "en"
}

// SetLocale switches active locale across Store, core projections, the single i18n bridge,
// and notifies HostPort.OnLocaleChanged when mounted in desktop Shell.
func (a *App) SetLocale(loc protocol.Locale) {
	if a == nil {
		return
	}
	if a.Store != nil {
		loc = a.Store.ApplyLocale(loc)
	} else if loc != protocol.LocaleEn {
		loc = protocol.LocaleZh
	}
	a.mu.Lock()
	a.Locale = loc
	a.mu.Unlock()
	if a.Port.OnLocaleChanged != nil {
		a.Port.OnLocaleChanged(loc)
	}
	a.BumpChrome()
}

// SyncExternalLocale reconciles Store, i18n bridge, core, and App.Locale from an external BCP 47 tag.
// Returns true if the active locale changed.
func (a *App) SyncExternalLocale(tag string) bool {
	if a == nil {
		return false
	}
	loc := protocol.LocaleZh
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(tag)), "en") {
		loc = protocol.LocaleEn
	}
	if a.Store != nil {
		loc = a.Store.ApplyLocale(loc)
	}
	a.mu.Lock()
	changed := a.Locale != loc
	a.Locale = loc
	a.mu.Unlock()
	return changed
}

// IsDark reports the actual resolved dark mode (even when ThemeChoice is "system").
func (a *App) IsDark() bool {
	if a == nil {
		return false
	}
	if a.Store != nil && a.Store.Dark != nil {
		return a.Store.Dark.Peek()
	}
	return a.Env != nil && a.Env.Palette.Dark
}

// SetTheme switches theme choice ("light" | "dark" | "system") and updates Store.Dark + Env.Palette.
func (a *App) SetTheme(choice string) {
	if a == nil {
		return
	}
	dark := choice == "dark"
	if choice == "system" && a.Port.ResolveSystemDark != nil {
		dark = a.Port.ResolveSystemDark()
	}
	a.mu.Lock()
	a.ThemeChoice = choice
	a.mu.Unlock()
	if a.Store != nil {
		a.Store.ApplyDark(dark)
	} else if a.Env != nil {
		a.Env.SetDark(dark)
	}
	a.BumpChrome()
}

// ToggleTheme flips between light and dark palettes.
func (a *App) ToggleTheme() {
	if a == nil {
		return
	}
	if a.IsDark() {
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

// PersistentScroll mounts a retained ScrollContainer backed by an App-scoped ScrollState.
func (a *App) PersistentScroll(p design.Palette, name string, body func()) myui.Element {
	return design.PersistentScroll(p, a.ScrollState(name), body)
}

// TrackRev reads Store.Rev and ChromeRev so a Dynamic block subscribes to coarse refreshes.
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

// TrackLocal reads one or more page-local revision signals so a Dynamic or Memo scope subscribes.
func TrackLocal(sigs ...*myui.Signal[uint64]) {
	for _, sig := range sigs {
		if sig != nil {
			_ = sig.Get()
		}
	}
}

// TrackSlices subscribes strictly to the native Solid-2 slice store(s) selected by mask
// without subscribing to coarse Store.Rev or ChromeRev signals.
func (a *App) TrackSlices(mask protocol.SliceMask) {
	if a == nil || a.Store == nil {
		return
	}
	if mask&protocol.SliceMaskBoard != 0 && a.Store.Board != nil {
		_ = a.Store.Board.Get()
	}
	if mask&protocol.SliceMaskSessions != 0 && a.Store.Sessions != nil {
		_ = a.Store.Sessions.Get()
	}
	if mask&protocol.SliceMaskCollab != 0 && a.Store.Collab != nil {
		_ = a.Store.Collab.Get()
	}
	if mask&protocol.SliceMaskInbox != 0 && a.Store.Inbox != nil {
		_ = a.Store.Inbox.Get()
	}
	if mask&protocol.SliceMaskOps != 0 && a.Store.Ops != nil {
		_ = a.Store.Ops.Get()
	}
	if mask&protocol.SliceMaskFarm != 0 && a.Store.Farm != nil {
		_ = a.Store.Farm.Get()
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

// BumpSlice reconciles only the per-slice signal(s) named in mask from Bridge on the UI thread.
func (a *App) BumpSlice(mask protocol.SliceMask) {
	if a == nil {
		return
	}
	a.SyncConnSignal()
	if a.Store != nil {
		a.Store.SyncSignalsFromBridge(mask)
	}
	if mask == protocol.SliceMaskEmpty || mask.Contains(protocol.SliceKindInbox) {
		a.SyncVoiceFromInbox()
	}
	if mask == protocol.SliceMaskEmpty && a.ChromeRev != nil {
		a.ChromeRev.Update(func(v uint64) uint64 { return v + 1 })
	}
	a.Invalidate()
}

func (a *App) ensureArchivedInbox() *myui.Store[map[string]bool] {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ArchivedInbox == nil {
		a.ArchivedInbox = myui.NewStore(map[string]bool{})
	}
	return a.ArchivedInbox
}

// IsInboxArchived reports whether an inbox item ID is locally archived (non-reactive peek).
func (a *App) IsInboxArchived(id string) bool {
	if a == nil || id == "" {
		return false
	}
	st := a.ensureArchivedInbox()
	if st == nil {
		return false
	}
	return st.Peek()[id]
}

// ArchiveInboxItem marks a single inbox item ID as locally archived.
func (a *App) ArchiveInboxItem(id string) {
	if id == "" {
		return
	}
	a.ArchiveInboxItems(id)
}

// ArchiveInboxItems marks one or more inbox item IDs as locally archived in a single store update.
func (a *App) ArchiveInboxItems(ids ...string) {
	st := a.ensureArchivedInbox()
	if st == nil || len(ids) == 0 {
		return
	}
	cur := st.Peek()
	changed := false
	for _, id := range ids {
		if id != "" && !cur[id] {
			changed = true
			break
		}
	}
	if !changed {
		return
	}
	next := maps.Clone(cur)
	if next == nil {
		next = make(map[string]bool, len(ids))
	}
	for _, id := range ids {
		if id != "" {
			next[id] = true
		}
	}
	st.Set(next)
}

// UnarchiveInboxItems restores one or more locally archived inbox item IDs in a single store update.
func (a *App) UnarchiveInboxItems(ids ...string) {
	st := a.ensureArchivedInbox()
	if st == nil || len(ids) == 0 {
		return
	}
	cur := st.Peek()
	changed := false
	for _, id := range ids {
		if id != "" && cur[id] {
			changed = true
			break
		}
	}
	if !changed {
		return
	}
	next := maps.Clone(cur)
	for _, id := range ids {
		delete(next, id)
	}
	st.Set(next)
}

// ArchivedInboxSnapshot returns a detached copy of all locally archived inbox item IDs (non-reactive peek).
func (a *App) ArchivedInboxSnapshot() map[string]bool {
	st := a.ensureArchivedInbox()
	if st == nil {
		return map[string]bool{}
	}
	cur := st.Peek()
	out := make(map[string]bool, len(cur))
	maps.Copy(out, cur)
	return out
}

// BumpChrome refreshes only shell chrome signals without invalidating per-slice route subscribers.
func (a *App) BumpChrome() {
	if a == nil {
		return
	}
	a.SyncConnSignal()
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
	a.SyncConnSignal()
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

// IsLiveUI reports whether both the native event loop and a live main window are active.
// Use IsLiveUI to choose between off-thread TaskGroup execution (live) and synchronous execution (headless tests).
func (a *App) IsLiveUI() bool {
	return a.IsAppRunning() && a.HasLiveWindow()
}

// UpdateOnMain runs fn on the UI main thread via Store.DispatchUI (or synchronously in headless mode).
func (a *App) UpdateOnMain(fn func()) {
	if fn == nil {
		return
	}
	if a != nil && a.Store != nil {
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

// RunAsync runs work synchronously in headless test mode and on App's TaskGroup in live desktop mode.
func (a *App) RunAsync(name string, work func(context.Context)) {
	if work == nil {
		return
	}
	if a == nil || !a.IsLiveUI() {
		work(context.Background())
		return
	}
	a.Tasks().Go(name, func(ctx context.Context) {
		work(ctx)
		a.WakeFromBackground()
	})
}

// CallOp executes a typed Bridge RPC off the UI thread on App.Tasks()
// and invokes onDone on the UI main thread. In headless/test mode (!IsLiveUI()), it executes synchronously.
func (a *App) CallOp[Req, Resp any](
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if a == nil || a.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !a.IsLiveUI() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := a.Bridge.Call(ctx, op, req) //cse:allow sync-ui-rpc headless test mode only; live app dispatches off-thread below
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	a.Tasks().Go(name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := a.Bridge.Call(ctx, op, req) //cse:allow sync-ui-rpc executed on background TaskGroup goroutine
		cancel()
		if onDone != nil {
			a.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

// CallOpVoid executes a typed Bridge RPC returning protocol.NoOutput and invokes onDone on the UI thread.
func (a *App) CallOpVoid[Req any](
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, protocol.NoOutput],
	req Req,
	onDone func(error),
) {
	a.CallOp(name, timeout, op, req, func(_ protocol.NoOutput, err error) {
		if onDone != nil {
			onDone(err)
		}
	})
}
