// Package state provides VibeValley's cross-platform reactive client state store
// over internal/client/bridge, mapping all 6 immutable StateFeed slices and connection
// status into fine-grained MyGo UI Signals shared across Desktop and Mobile clients.
package state

import (
	"sync"

	myi18n "github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// Store wraps a *bridge.Bridge and exposes fine-grained MyGo UI signals updated on the UI thread.
type Store struct {
	Bridge *bridge.Bridge
	Env    *components.Environment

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

// NewStore creates a reactive client Store wired to b (creating a fresh Bridge if nil).
func NewStore(dark bool, postUI func(func())) *Store {
	s := &Store{
		Env:        components.NewEnvironment(dark),
		Rev:        myui.NewSignal[uint64](1),
		BoardSeq:   myui.NewSignal[int64](0),
		SessionSeq: myui.NewSignal[int64](0),
		CollabSeq:  myui.NewSignal[int64](0),
		InboxSeq:   myui.NewSignal[int64](0),
		OpsSeq:     myui.NewSignal[int64](0),
		FarmSeq:    myui.NewSignal[int64](0),
		ConnStatus: myui.NewSignal(bridge.ConnBooting),
		ConnError:  myui.NewSignal(""),
		Dark:       myui.NewSignal(dark),
		Locale:     myui.NewSignal(protocol.LocaleZh),
		postUI:     postUI,
	}
	s.Bridge = bridge.NewBridge(nil)
	s.Bridge.SetOnWakeSlice(s.onBridgeWake)
	return s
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

// SyncSignalsFromBridge refreshes fine-grained slice signals from Bridge atomic snapshots.
// Must be invoked on the MyGo UI thread.
func (s *Store) SyncSignalsFromBridge(mask protocol.SliceMask) {
	if s.Bridge == nil {
		return
	}
	st, errMsg := s.Bridge.Status()
	s.ConnStatus.Set(st)
	s.ConnError.Set(errMsg)

	all := mask == protocol.SliceMaskEmpty
	if all || mask.Contains(protocol.SliceKindBoard) {
		s.BoardSeq.Set(s.Bridge.Board().Seq)
	}
	if all || mask.Contains(protocol.SliceKindSessions) {
		s.SessionSeq.Set(s.Bridge.Sessions().Seq)
	}
	if all || mask.Contains(protocol.SliceKindCollab) {
		s.CollabSeq.Set(s.Bridge.Collab().Seq)
	}
	if all || mask.Contains(protocol.SliceKindInbox) {
		s.InboxSeq.Set(s.Bridge.Inbox().Seq)
	}
	if all || mask.Contains(protocol.SliceKindOps) {
		s.OpsSeq.Set(s.Bridge.Ops().Seq)
	}
	if all || mask.Contains(protocol.SliceKindFarm) {
		s.FarmSeq.Set(s.Bridge.Farm().Seq)
	}
	s.Rev.Update(func(v uint64) uint64 { return v + 1 })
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
