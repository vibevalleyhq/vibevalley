// Package state provides VibeValley's cross-platform reactive client state store
// over internal/client/bridge, mapping all 6 immutable StateFeed slices and connection
// status into fine-grained MyGo Solid-2 Stores and Signals shared across Desktop and Mobile clients.
package state

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	myi18n "github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Store wraps a *bridge.Bridge and exposes fine-grained MyGo Solid-2 stores and signals
// updated on the UI thread.
type Store struct {
	Bridge *bridge.Bridge
	Env    *design.Environment
	Router *myui.Router

	// Native Solid-2 fine-grained stores for all 6 StateFeed slices + DomainStamps.
	Board    *myui.Store[protocol.BoardSlice]
	Sessions *myui.Store[protocol.SessionsSlice]
	Collab   *myui.Store[protocol.CollabSlice]
	Inbox    *myui.Store[protocol.InboxSlice]
	Ops      *myui.Store[protocol.OpsSlice]
	Farm     *myui.Store[protocol.FarmFrame]
	Stamps   *myui.Store[protocol.DomainStamps]

	// Global coarse revision signal for theme/locale/manual bumps.
	Rev *myui.Signal[uint64]

	ConnStatus *myui.Signal[bridge.ConnectionStatus]
	ConnError  *myui.Signal[string]
	Dark       *myui.Signal[bool]
	Locale     *myui.Signal[protocol.Locale]

	mu     sync.RWMutex
	postUI func(func())
}

// NewStore creates a reactive client Store wired to a fresh Bridge.
func NewStore(dark bool, postUI func(func())) *Store {
	return NewStoreWithBridge(nil, dark, postUI)
}

// NewStoreWithBridge creates a reactive client Store over an existing Bridge (or allocates one if nil).
// When b is nil, the Store automatically attaches its wake hook to the newly allocated Bridge;
// when b is caller-owned (e.g. desktop Shell managing Host.Update wakeups), the caller retains wake control.
func NewStoreWithBridge(b *bridge.Bridge, dark bool, postUI func(func())) *Store {
	ownedBridge := b == nil
	if b == nil {
		b = bridge.NewBridge(nil)
	}
	connStatus, connErr := b.Status()
	boardInit := cloneBoardSlice(b.Board())
	sessionsInit := cloneSessionsSlice(b.Sessions())
	collabInit := cloneCollabSlice(b.Collab())
	inboxInit := cloneInboxSlice(b.Inbox())
	opsInit := cloneOpsSlice(b.Ops())
	farmInit := cloneFarmFrame(b.Farm())

	s := &Store{
		Bridge:     b,
		Env:        design.NewEnvironment(dark),
		Router:     myui.NewRouter("/"),
		Board:      myui.NewStore(boardInit),
		Sessions:   myui.NewStore(sessionsInit),
		Collab:     myui.NewStore(collabInit),
		Inbox:      myui.NewStore(inboxInit),
		Ops:        myui.NewStore(opsInit),
		Farm:       myui.NewStore(farmInit),
		Stamps:     myui.NewStore(opsInit.Stamps),
		Rev:        myui.NewSignal[uint64](1),
		ConnStatus: myui.NewSignal(connStatus),
		ConnError:  myui.NewSignal(connErr),
		Dark:       myui.NewSignal(dark),
		Locale:     myui.NewSignal(protocol.LocaleZh),
		postUI:     postUI,
	}
	s.ApplyLocale(protocol.LocaleZh)
	if ownedBridge {
		s.Bridge.SetOnWakeSlice(s.onBridgeWake)
	}
	return s
}

func cloneBoardSlice(src *protocol.BoardSlice) protocol.BoardSlice {
	if src == nil {
		return protocol.BoardSlice{}
	}
	cp := *src
	cp.Issues = slices.Clone(src.Issues)
	cp.TotalByStatus = maps.Clone(src.TotalByStatus)
	cp.RepoHealth = slices.Clone(src.RepoHealth)
	return cp
}

func cloneSessionsSlice(src *protocol.SessionsSlice) protocol.SessionsSlice {
	if src == nil {
		return protocol.SessionsSlice{}
	}
	cp := *src
	cp.Sessions = slices.Clone(src.Sessions)
	cp.Machines = slices.Clone(src.Machines)
	cp.Projects = slices.Clone(src.Projects)
	return cp
}

func cloneCollabSlice(src *protocol.CollabSlice) protocol.CollabSlice {
	if src == nil {
		return protocol.CollabSlice{}
	}
	cp := *src
	cp.Connectors = slices.Clone(src.Connectors)
	cp.Users = slices.Clone(src.Users)
	return cp
}

func cloneInboxSlice(src *protocol.InboxSlice) protocol.InboxSlice {
	if src == nil {
		return protocol.InboxSlice{}
	}
	cp := *src
	cp.Items = slices.Clone(src.Items)
	return cp
}

func cloneOpsSlice(src *protocol.OpsSlice) protocol.OpsSlice {
	if src == nil {
		return protocol.OpsSlice{}
	}
	cp := *src
	cp.Crons = slices.Clone(src.Crons)
	return cp
}

func cloneFarmFrame(src *protocol.FarmFrame) protocol.FarmFrame {
	if src == nil {
		return protocol.FarmFrame{}
	}
	cp := *src
	cp.Effects = slices.Clone(src.Effects)
	return cp
}

func nextSliceSeq(cur, fresh int64, monotonic bool) int64 {
	if !monotonic || fresh > cur {
		return fresh
	}
	return cur + 1
}

func (s *Store) reconcileMatchingStores(mask protocol.SliceMask, matchEmpty, monotonicSeq bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	all := matchEmpty && mask == protocol.SliceMaskEmpty
	if all || mask.Contains(protocol.SliceKindBoard) {
		if fresh := s.Bridge.Board(); fresh != nil && s.Board != nil {
			s.Board.Update(func(cur *protocol.BoardSlice) {
				cur.Seq = nextSliceSeq(cur.Seq, fresh.Seq, monotonicSeq)
				myui.Reconcile(&cur.Issues, fresh.Issues, func(i protocol.Issue) protocol.IssueId { return i.Id })
				cur.BoardSummary = fresh.BoardSummary
				cur.TotalIssues = fresh.TotalIssues
				cur.TotalByStatus = maps.Clone(fresh.TotalByStatus)
				cur.Commits = fresh.Commits
				cur.RepoHealth = slices.Clone(fresh.RepoHealth)
			})
		}
	}
	if all || mask.Contains(protocol.SliceKindSessions) {
		if fresh := s.Bridge.Sessions(); fresh != nil && s.Sessions != nil {
			s.Sessions.Update(func(cur *protocol.SessionsSlice) {
				cur.Seq = nextSliceSeq(cur.Seq, fresh.Seq, monotonicSeq)
				myui.Reconcile(&cur.Sessions, fresh.Sessions, func(v protocol.SessionView) protocol.SessionId { return v.Id })
				myui.Reconcile(&cur.Machines, fresh.Machines, func(m protocol.Machine) string { return m.Id })
				myui.Reconcile(&cur.Projects, fresh.Projects, func(p protocol.Project) protocol.ProjectId { return p.Id })
			})
		}
	}
	if all || mask.Contains(protocol.SliceKindCollab) {
		if fresh := s.Bridge.Collab(); fresh != nil && s.Collab != nil {
			s.Collab.Update(func(cur *protocol.CollabSlice) {
				cur.Seq = nextSliceSeq(cur.Seq, fresh.Seq, monotonicSeq)
				cur.Chat = fresh.Chat
				cur.ChannelSummary = fresh.ChannelSummary
				myui.Reconcile(&cur.Connectors, fresh.Connectors, func(c protocol.ConnectorStatus) protocol.ConnectorID { return c.Id })
				myui.Reconcile(&cur.Users, fresh.Users, func(u protocol.UserSummary) string { return u.Id })
			})
		}
	}
	if all || mask.Contains(protocol.SliceKindInbox) {
		if fresh := s.Bridge.Inbox(); fresh != nil && s.Inbox != nil {
			s.Inbox.Update(func(cur *protocol.InboxSlice) {
				cur.Seq = nextSliceSeq(cur.Seq, fresh.Seq, monotonicSeq)
				myui.Reconcile(&cur.Items, fresh.Items, func(it protocol.InboxItem) string { return it.Id })
				cur.Call = fresh.Call
				cur.CallReason = fresh.CallReason
				cur.VoiceCall = fresh.VoiceCall
				cur.ComputerTakeover = fresh.ComputerTakeover
			})
		}
	}
	if all || mask.Contains(protocol.SliceKindOps) {
		if fresh := s.Bridge.Ops(); fresh != nil {
			if s.Ops != nil {
				s.Ops.Update(func(cur *protocol.OpsSlice) {
					next := cloneOpsSlice(fresh)
					next.Seq = nextSliceSeq(cur.Seq, fresh.Seq, monotonicSeq)
					*cur = next
				})
			}
			if s.Stamps != nil {
				s.Stamps.Set(fresh.Stamps)
			}
		}
	}
	if all || mask.Contains(protocol.SliceKindFarm) {
		if fresh := s.Bridge.Farm(); fresh != nil && s.Farm != nil {
			s.Farm.Update(func(cur *protocol.FarmFrame) {
				next := cloneFarmFrame(fresh)
				next.Seq = nextSliceSeq(cur.Seq, fresh.Seq, monotonicSeq)
				*cur = next
			})
		}
	}
}

// AdvanceSlice reconciles matching native Solid-2 stores from Bridge and monotonically advances
// their Seq fields on the UI thread, guaranteeing downstream readers wake even when a local
// mutation did not bump server sequence numbers.
func (s *Store) AdvanceSlice(mask protocol.SliceMask) {
	s.reconcileMatchingStores(mask, false, true)
}

// RuntimesHaveLiveModels reports whether any runtime in the slice has probed model entries.
func RuntimesHaveLiveModels(runtimes []protocol.RuntimeInfo) bool {
	for _, rt := range runtimes {
		if rt.Models != nil && len(*rt.Models) > 0 {
			return true
		}
	}
	return false
}

// SetPostUI installs or replaces the main-thread dispatcher (e.g. win.Update).
func (s *Store) SetPostUI(fn func(func())) {
	s.mu.Lock()
	s.postUI = fn
	s.mu.Unlock()
}

// DispatchUI runs fn on the UI loop if a dispatcher is registered, or synchronously in headless tests.
func (s *Store) DispatchUI(fn func()) {
	if fn == nil {
		return
	}
	s.mu.RLock()
	post := s.postUI
	s.mu.RUnlock()
	if post != nil {
		post(fn)
		return
	}
	fn()
}

func (s *Store) onBridgeWake(mask protocol.SliceMask) {
	//ward:allow off-thread-signal dispatched onto MyGo main thread via DispatchUI / win.Update
	s.DispatchUI(func() {
		s.SyncSignalsFromBridge(mask)
	})
}

// SyncSignalsFromBridge refreshes fine-grained Solid-2 slice stores and connection signals
// from Bridge atomic snapshots. Must be invoked on the MyGo UI thread.
func (s *Store) SyncSignalsFromBridge(mask protocol.SliceMask) {
	if s == nil || s.Bridge == nil {
		return
	}
	st, errMsg := s.Bridge.Status()
	s.ConnStatus.Set(st)
	s.ConnError.Set(errMsg)

	s.reconcileMatchingStores(mask, true, false)
}

// Bump increments Rev on the UI thread to trigger dependent Dynamic scopes.
func (s *Store) Bump() {
	s.Rev.Update(func(v uint64) uint64 { return v + 1 })
}

var (
	localeBridgeOnce sync.Once
	localeBridgeTag  atomic.Pointer[string]
)

// LocaleToBCP47 maps VibeValley's protocol.Locale to a BCP 47 tag ("zh-Hans" or "en").
func LocaleToBCP47(loc protocol.Locale) string {
	if loc == protocol.LocaleEn {
		return "en"
	}
	return "zh-Hans"
}

// InstallLocaleBridge updates the active locale tag used by MyGo's i18n package
// through a single process-wide sync.Once hook.
func InstallLocaleBridge(tag string) {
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

// ApplyDark updates the Paper palette mode and Dark signal on the UI thread without bumping Rev.
func (s *Store) ApplyDark(dark bool) {
	if s == nil {
		return
	}
	if s.Env != nil {
		s.Env.SetDark(dark)
	}
	if s.Dark != nil {
		s.Dark.Set(dark)
	}
}

// SetDark updates the Paper palette mode on the UI thread and bumps Rev.
func (s *Store) SetDark(dark bool) {
	if s == nil {
		return
	}
	s.ApplyDark(dark)
	s.Bump()
}

// ApplyLocale switches active locale ("zh" or "en") across core projections, the single
// MyGo i18n bridge, and Store.Locale without bumping Rev. Returns the normalized locale.
func (s *Store) ApplyLocale(loc protocol.Locale) protocol.Locale {
	if loc != protocol.LocaleEn {
		loc = protocol.LocaleZh
	}
	tag := LocaleToBCP47(loc)
	InstallLocaleBridge(tag)
	core.SetLocale(tag)
	if s != nil && s.Locale != nil {
		s.Locale.Set(loc)
	}
	return loc
}

// SetLocale switches active locale ("zh" or "en") across core projections, MyGo i18n, and bumps Rev.
func (s *Store) SetLocale(loc protocol.Locale) {
	if s == nil {
		return
	}
	s.ApplyLocale(loc)
	s.Bump()
}

// UnreadInboxCount returns the current number of actionable inbox items (reactive when read inside Dynamic/Memo).
func (s *Store) UnreadInboxCount() int {
	if s == nil {
		return 0
	}
	if s.Inbox != nil {
		return len(s.Inbox.Get().Items)
	}
	if s.Bridge == nil {
		return 0
	}
	in := s.Bridge.Inbox()
	if in == nil {
		return 0
	}
	return len(in.Items)
}

// RunningSessionsCount returns the number of currently working agent sessions.
func (s *Store) RunningSessionsCount() int {
	if s == nil {
		return 0
	}
	var sessions []protocol.SessionView
	if s.Sessions != nil {
		sessions = s.Sessions.Get().Sessions
	} else if s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			sessions = ss.Sessions
		}
	}
	n := 0
	for _, sv := range sessions {
		if sv.Phase.Tag == protocol.PhaseKindWorking {
			n++
		}
	}
	return n
}

// Close shuts down the underlying Bridge transport cleanly.
func (s *Store) Close() {
	if s.Bridge != nil {
		s.Bridge.Close()
	}
}
