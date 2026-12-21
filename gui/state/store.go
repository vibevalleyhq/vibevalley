// Package state provides VibeValley's cross-platform reactive client state store
// over internal/client/bridge, mapping all 6 immutable StateFeed slices and connection
// status into fine-grained MyGo Solid-2 Stores and Signals shared across Desktop and Mobile clients.
package state

import (
	"maps"
	"slices"
	"sync"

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
	Bridge  *bridge.Bridge
	Env     *design.Environment
	Catalog *CatalogStore
	Router  *myui.Router

	// Native Solid-2 fine-grained stores for all 6 StateFeed slices + DomainStamps.
	Board    *myui.Store[protocol.BoardSlice]
	Sessions *myui.Store[protocol.SessionsSlice]
	Collab   *myui.Store[protocol.CollabSlice]
	Inbox    *myui.Store[protocol.InboxSlice]
	Ops      *myui.Store[protocol.OpsSlice]
	Farm     *myui.Store[protocol.FarmFrame]
	Stamps   *myui.Store[protocol.DomainStamps]

	// Legacy per-slice sequence signals kept synced while desktop pages finish migrating.
	Rev        *myui.Signal[uint64]
	BoardSeq   *myui.Signal[int64]
	SessionSeq *myui.Signal[int64]
	CollabSeq  *myui.Signal[int64]
	InboxSeq   *myui.Signal[int64]
	OpsSeq     *myui.Signal[int64]
	FarmSeq    *myui.Signal[int64]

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
		Catalog:    NewCatalogStore(b, postUI),
		Router:     myui.NewRouter("/"),
		Board:      myui.NewStore(boardInit),
		Sessions:   myui.NewStore(sessionsInit),
		Collab:     myui.NewStore(collabInit),
		Inbox:      myui.NewStore(inboxInit),
		Ops:        myui.NewStore(opsInit),
		Farm:       myui.NewStore(farmInit),
		Stamps:     myui.NewStore(opsInit.Stamps),
		Rev:        myui.NewSignal[uint64](1),
		BoardSeq:   myui.NewSignal[int64](boardInit.Seq),
		SessionSeq: myui.NewSignal[int64](sessionsInit.Seq),
		CollabSeq:  myui.NewSignal[int64](collabInit.Seq),
		InboxSeq:   myui.NewSignal[int64](inboxInit.Seq),
		OpsSeq:     myui.NewSignal[int64](opsInit.Seq),
		FarmSeq:    myui.NewSignal[int64](farmInit.Seq),
		ConnStatus: myui.NewSignal(connStatus),
		ConnError:  myui.NewSignal(connErr),
		Dark:       myui.NewSignal(dark),
		Locale:     myui.NewSignal(protocol.LocaleZh),
		postUI:     postUI,
	}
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

func advanceSeqSignal(sig *myui.Signal[int64], next int64) {
	if sig == nil {
		return
	}
	cur := sig.Peek()
	if next > cur {
		sig.Set(next)
		return
	}
	sig.Set(cur + 1)
}

func (s *Store) reconcileMatchingStores(mask protocol.SliceMask, matchEmpty bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	all := matchEmpty && mask == protocol.SliceMaskEmpty
	if all || mask.Contains(protocol.SliceKindBoard) {
		if fresh := s.Bridge.Board(); fresh != nil && s.Board != nil {
			s.Board.Update(func(cur *protocol.BoardSlice) {
				cur.Seq = fresh.Seq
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
				cur.Seq = fresh.Seq
				myui.Reconcile(&cur.Sessions, fresh.Sessions, func(v protocol.SessionView) protocol.SessionId { return v.Id })
				myui.Reconcile(&cur.Machines, fresh.Machines, func(m protocol.Machine) string { return m.Id })
				myui.Reconcile(&cur.Projects, fresh.Projects, func(p protocol.Project) protocol.ProjectId { return p.Id })
			})
		}
	}
	if all || mask.Contains(protocol.SliceKindCollab) {
		if fresh := s.Bridge.Collab(); fresh != nil && s.Collab != nil {
			s.Collab.Update(func(cur *protocol.CollabSlice) {
				cur.Seq = fresh.Seq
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
				cur.Seq = fresh.Seq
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
				s.Ops.Set(cloneOpsSlice(fresh))
			}
			if s.Stamps != nil {
				s.Stamps.Set(fresh.Stamps)
			}
		}
	}
	if all || mask.Contains(protocol.SliceKindFarm) {
		if fresh := s.Bridge.Farm(); fresh != nil && s.Farm != nil {
			s.Farm.Set(cloneFarmFrame(fresh))
		}
	}
}

func (s *Store) visitMatchingSlices(mask protocol.SliceMask, matchEmpty bool, visit func(sig *myui.Signal[int64], snapshotSeq int64)) {
	if s == nil || s.Bridge == nil {
		return
	}
	all := matchEmpty && mask == protocol.SliceMaskEmpty
	if all || mask.Contains(protocol.SliceKindBoard) {
		visit(s.BoardSeq, s.Bridge.Board().Seq)
	}
	if all || mask.Contains(protocol.SliceKindSessions) {
		visit(s.SessionSeq, s.Bridge.Sessions().Seq)
	}
	if all || mask.Contains(protocol.SliceKindCollab) {
		visit(s.CollabSeq, s.Bridge.Collab().Seq)
	}
	if all || mask.Contains(protocol.SliceKindInbox) {
		visit(s.InboxSeq, s.Bridge.Inbox().Seq)
	}
	if all || mask.Contains(protocol.SliceKindOps) {
		visit(s.OpsSeq, s.Bridge.Ops().Seq)
	}
	if all || mask.Contains(protocol.SliceKindFarm) {
		visit(s.FarmSeq, s.Bridge.Farm().Seq)
	}
}

// AdvanceSlice reconciles matching native Solid-2 stores from Bridge and monotonically advances
// only the per-slice sequence signals named in mask on the UI thread, guaranteeing downstream
// readers wake even when a local mutation did not bump server sequence numbers.
func (s *Store) AdvanceSlice(mask protocol.SliceMask) {
	s.reconcileMatchingStores(mask, false)
	s.visitMatchingSlices(mask, false, advanceSeqSignal)
	if mask.Contains(protocol.SliceKindSessions) && s.Catalog != nil {
		if rts, ok := s.Catalog.Runtimes(); ok && !RuntimesHaveLiveModels(rts) {
			s.Catalog.Invalidate(CatalogRuntimes)
		}
	}
}

// SetPostUI installs or replaces the main-thread dispatcher (e.g. win.Update).
func (s *Store) SetPostUI(fn func(func())) {
	s.mu.Lock()
	s.postUI = fn
	s.mu.Unlock()
	if s.Catalog != nil {
		s.Catalog.setPostUI(fn)
	}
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

// SyncSignalsFromBridge refreshes fine-grained Solid-2 slice stores and sequence signals
// from Bridge atomic snapshots. Must be invoked on the MyGo UI thread.
func (s *Store) SyncSignalsFromBridge(mask protocol.SliceMask) {
	if s == nil || s.Bridge == nil {
		return
	}
	st, errMsg := s.Bridge.Status()
	s.ConnStatus.Set(st)
	s.ConnError.Set(errMsg)

	s.reconcileMatchingStores(mask, true)
	s.visitMatchingSlices(mask, true, func(sig *myui.Signal[int64], snapshotSeq int64) {
		sig.Set(snapshotSeq)
	})
}

// Bump increments Rev on the UI thread to trigger dependent Dynamic scopes.
func (s *Store) Bump() {
	s.Rev.Update(func(v uint64) uint64 { return v + 1 })
}

// SetDark updates the Paper palette mode on the UI thread.
func (s *Store) SetDark(dark bool) {
	s.Env.SetDark(dark)
	s.Dark.Set(dark)
	s.Bump()
}

// SetLocale switches active locale ("zh" or "en") across core projections and MyGo i18n.
func (s *Store) SetLocale(loc protocol.Locale) {
	tag := "zh-Hans"
	if loc == protocol.LocaleEn {
		tag = "en"
	}
	core.SetLocale(tag)
	myi18n.SetLocaleFunc(func() string { return tag })
	s.Locale.Set(loc)
	s.Bump()
}

// UnreadInboxCount returns the current number of actionable inbox items (reactive when read inside Dynamic/Memo).
func (s *Store) UnreadInboxCount() int {
	_ = s.InboxSeq.Get()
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
	_ = s.SessionSeq.Get()
	if s.Bridge == nil {
		return 0
	}
	ss := s.Bridge.Sessions()
	if ss == nil {
		return 0
	}
	n := 0
	for _, sv := range ss.Sessions {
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
