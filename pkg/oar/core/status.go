package core

import (
	"fmt"
	"slices"
	"sync/atomic"
)

const (
	// HistoryLimit is how many events a session keeps in memory for EventsWithHistory.
	HistoryLimit = 10_000
	// RecordHistoryLimit is the cap on in-memory voyage records when no disk RecordTo file is attached.
	RecordHistoryLimit = 1_024
	// EventSubscriberCapacity is the bounded per-subscriber queue capacity for live Session.Events receivers.
	EventSubscriberCapacity = 4_096
	// RecordSubscriberCapacity is the bounded per-subscriber queue capacity for live Session.SubscribeRecords receivers.
	RecordSubscriberCapacity = 1_024
)

// Rejection codes carried at the front of RejectedError ("busy: a turn is running").
const (
	RejectionBusy           = "busy"
	RejectionNoActiveTurn   = "no_active_turn"
	RejectionDisposed       = "disposed"
	RejectionRuntimeExited  = "runtime_exited"
	RejectionUnknownRequest = "unknown_request"
	RejectionUnsupported    = "unsupported"
	RejectionRuntimeRefused = "runtime_refused"
)

// Rejected constructs a typed AgentError with RejectionKind and "<code>: <detail>".
func Rejected(code, detail string) *AgentError {
	return RejectedError(fmt.Sprintf("%s: %s", code, detail))
}

// OarObserver receives every event emitted by any SessionCore.
type OarObserver interface {
	OnEvent(sessionID string, event Event)
}

type observerHolder struct {
	obs OarObserver
}

var globalObserver atomic.Pointer[observerHolder]

// SetObserver installs or clears the process-wide OAR event observer.
func SetObserver(obs OarObserver) {
	if obs == nil {
		globalObserver.Store(nil)
		return
	}
	globalObserver.Store(&observerHolder{obs: obs})
}

// HasObserver reports whether a global OarObserver is currently installed.
func HasObserver() bool {
	h := globalObserver.Load()
	return h != nil && h.obs != nil
}

func notifyObserver(sessionID string, event Event) {
	if h := globalObserver.Load(); h != nil && h.obs != nil {
		h.obs.OnEvent(sessionID, event)
	}
}

type pendingReq struct {
	id   string
	path []string
}

// StatusFold derives SessionStatus from events, one at a time.
type StatusFold struct {
	turnActive          bool
	pendingPermissions  []pendingReq
	pendingInteractions []pendingReq
	question            bool
	failed              bool
	ended               bool
}

func NewStatusFold() *StatusFold {
	return &StatusFold{}
}

func (f *StatusFold) Apply(event *Event) SessionStatus {
	root := len(event.AgentPath) == 0
	switch event.Kind.Type {
	case EventTurnStarted:
		if root {
			f.turnActive = true
			f.question = false
			f.failed = false
			f.pendingPermissions = f.pendingPermissions[:0]
			f.pendingInteractions = f.pendingInteractions[:0]
		}
	case EventPermissionRequested, EventPlanProposed:
		f.pendingPermissions = append(f.pendingPermissions, pendingReq{
			id:   event.Kind.RequestID,
			path: append([]string(nil), event.AgentPath...),
		})
	case EventPermissionResolved:
		f.pendingPermissions = slices.DeleteFunc(f.pendingPermissions, func(r pendingReq) bool {
			return r.id == event.Kind.RequestID
		})
	case EventInteractionRequested:
		f.pendingInteractions = append(f.pendingInteractions, pendingReq{
			id:   event.Kind.RequestID,
			path: append([]string(nil), event.AgentPath...),
		})
	case EventInteractionResolved:
		f.pendingInteractions = slices.DeleteFunc(f.pendingInteractions, func(r pendingReq) bool {
			return r.id == event.Kind.RequestID
		})
	case EventQuestion:
		if root {
			f.question = true
		}
	case EventTurnFinished:
		if root {
			f.turnActive = false
			f.pendingPermissions = f.pendingPermissions[:0]
			f.pendingInteractions = f.pendingInteractions[:0]
			f.failed = event.Kind.Reason == StopError
		}
	case EventError:
		if root && !f.turnActive {
			f.failed = true
		}
	case EventSessionEnded:
		f.ended = true
	}
	return f.Status()
}

func (f *StatusFold) Status() SessionStatus {
	switch {
	case f.ended:
		if f.failed {
			return StatusFailed
		}
		return StatusEnded
	case len(f.pendingInteractions) > 0:
		return StatusWaitingReply
	case f.turnActive:
		if len(f.pendingPermissions) == 0 {
			return StatusRunning
		}
		return StatusWaitingPermission
	case f.failed:
		return StatusFailed
	case f.question:
		return StatusWaitingReply
	default:
		return StatusIdle
	}
}

func (f *StatusFold) TurnActive() bool {
	return f.turnActive
}

func (f *StatusFold) PendingPermissions() []string {
	out := make([]string, len(f.pendingPermissions))
	for i, r := range f.pendingPermissions {
		out[i] = r.id
	}
	return out
}

func (f *StatusFold) PendingInteractions() []string {
	out := make([]string, len(f.pendingInteractions))
	for i, r := range f.pendingInteractions {
		out[i] = r.id
	}
	return out
}

func (f *StatusFold) permissionPath(requestID string) ([]string, bool) {
	for _, r := range f.pendingPermissions {
		if r.id == requestID {
			return append([]string(nil), r.path...), true
		}
	}
	return nil, false
}

func (f *StatusFold) interactionPath(requestID string) ([]string, bool) {
	for _, r := range f.pendingInteractions {
		if r.id == requestID {
			return append([]string(nil), r.path...), true
		}
	}
	return nil, false
}

// DeriveStatus folds an entire event sequence into a SessionStatus.
func DeriveStatus(events []Event) SessionStatus {
	var fold StatusFold
	for i := range events {
		fold.Apply(&events[i])
	}
	return fold.Status()
}

// CompactionState is an explicit state machine eliminating illegal compaction combinations.
type CompactionState uint8

const (
	CompactionIdle CompactionState = iota
	CompactionAuto
	CompactionManual
)

func (c CompactionState) IsActive() bool { return c != CompactionIdle }
func (c CompactionState) IsManual() bool { return c == CompactionManual }

// SessionLifecycle holds orthogonal termination, disposal, and exit/error state.
type SessionLifecycle struct {
	Ended       bool
	Disposed    bool
	Unresumable bool
	LastError   *string
	ProcessExit *ProcessExitInfo
	ExitError   *string
}

type ProcessExitInfo struct {
	Code   int
	Signal string
}

func (l *SessionLifecycle) Rejection() *AgentError {
	if l.Disposed {
		return Rejected(RejectionDisposed, "the session was disposed")
	}
	if l.Ended {
		return Rejected(RejectionRuntimeExited, "the runtime process has exited")
	}
	return nil
}

func (l *SessionLifecycle) MarkDisposed() bool {
	if l.Disposed {
		return false
	}
	l.Disposed = true
	return true
}

// ringBuffer keeps at most cap items in FIFO order plus total pushed count.
type ringBuffer[T any] struct {
	cap   int
	items []T
	total uint64
}

func newRingBuffer[T any](cap int) ringBuffer[T] {
	return ringBuffer[T]{cap: cap}
}

func (r *ringBuffer[T]) push(item T) {
	r.total++
	if r.cap <= 0 {
		return
	}
	if len(r.items) >= r.cap {
		copy(r.items, r.items[1:])
		r.items[len(r.items)-1] = item
		return
	}
	r.items = append(r.items, item)
}

func (r *ringBuffer[T]) snapshot() []T {
	out := make([]T, len(r.items))
	copy(out, r.items)
	return out
}

// RecordState holds orthogonal voyage record persistence, live fan-out, and frame buffers.
type RecordState struct {
	Recorder          *Recorder
	RecordPath        string
	RecordBase        uint64
	NextRecordSeq     uint64
	RetainedBytes     uint64
	RecordHub         ringBuffer[VoyageRecord]
	Frames            map[uint64]*VoyageRecord
	RecordSubscribers []chan VoyageRecord
}

func newRecordState(recorder *Recorder) RecordState {
	var path string
	var base uint64
	if recorder != nil {
		path = recorder.Path()
		base = recorder.Base()
	}
	return RecordState{
		Recorder:   recorder,
		RecordPath: path,
		RecordBase: base,
		RecordHub:  newRingBuffer[VoyageRecord](RecordHistoryLimit),
		Frames:     map[uint64]*VoyageRecord{},
	}
}

// BillingState holds orthogonal token and context-window accounting for root and children.
type BillingState struct {
	Meter         Meter
	ChildMeters   map[string]*Meter
	LastUsage     *TokenTotals
	PreviousTurn  *TokenTotals
	RootUsageSeen bool
}

func newBillingState() BillingState {
	zero := TokenTotals{}
	return BillingState{
		ChildMeters:  map[string]*Meter{},
		PreviousTurn: &zero,
	}
}

// TraceContext holds orthogonal request/span/trace correlation identifiers.
type TraceContext struct {
	InputID        string
	SpanID         string
	SessionTraceID *string
	TraceID        *string
}

func (t *TraceContext) SetTurn(inputID, spanID string, traceID *string) {
	t.InputID = inputID
	t.SpanID = spanID
	t.TraceID = traceID
}

func (t *TraceContext) ClearTurn() {
	t.SpanID = ""
	t.TraceID = nil
}

func (t *TraceContext) EffectiveTraceID(explicit *string) *string {
	if id := NormalizeTraceID(explicit); id != nil {
		return id
	}
	if t.TraceID != nil {
		v := *t.TraceID
		return &v
	}
	if t.SessionTraceID != nil {
		v := *t.SessionTraceID
		return &v
	}
	return nil
}


// FrameGuard scopes a raw wire frame so native events emitted during its processing
// are coalesced into the same VoyageRecord and flushed on Close.
type FrameGuard struct {
	core  *SessionCore
	token uint64
}

func (g *FrameGuard) Emit(agentPath []string, kind EventKind) {
	if g != nil && g.core != nil {
		g.core.emitWithToken(g.token, agentPath, kind)
	}
}

func (g *FrameGuard) EmitRoot(kind EventKind) { g.Emit(nil, kind) }

func (g *FrameGuard) Close() {
	if g != nil && g.core != nil {
		g.core.mu.Lock()
		g.core.flushFrameLocked(g.token)
		g.core.mu.Unlock()
	}
}
