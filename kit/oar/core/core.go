package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	kitcore "vibevalley.dev/vibevalley/kit/core"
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

type queuedInput struct {
	content []ContentBlock
	id      string
	span    string
	traceID *string
}

// CoreState groups all mutable session kernel state into orthogonal sub-structs.
type CoreState struct {
	Subscribers []chan Event
	EventHub    ringBuffer[Event]
	Fold        StatusFold
	Queue       []queuedInput
	Extras      Frames
	Compaction  CompactionState
	Lifecycle   SessionLifecycle
	Recording   RecordState
	Billing     BillingState
	Trace       TraceContext
}

// SessionCore is the shared session kernel: sequencing, fan-out, status, history,
// record writer, billing, and control rules every driver obeys.
type SessionCore struct {
	runtimeID      string
	sessionIDMu    sync.Mutex
	sessionID      string
	mu             sync.Mutex
	state          CoreState
	afterTurnMu    sync.Mutex
	afterTurn      func()
	nextFrameToken atomic.Uint64
	tasks          *kitcore.TaskGroup
}

// FrameGuard scopes a raw wire frame so native events emitted during its processing
// are coalesced into the same VoyageRecord and flushed on Close.
type FrameGuard struct {
	core  *SessionCore
	token uint64
}

// Emit emits an event associated with this raw wire frame.
func (g *FrameGuard) Emit(agentPath []string, kind EventKind) {
	if g == nil || g.core == nil {
		return
	}
	g.core.emitWithToken(g.token, agentPath, kind)
}

// EmitRoot emits a root-path event associated with this raw wire frame.
func (g *FrameGuard) EmitRoot(kind EventKind) {
	g.Emit(nil, kind)
}

// Close flushes the buffered frame record.
func (g *FrameGuard) Close() {
	if g == nil || g.core == nil {
		return
	}
	g.core.mu.Lock()
	g.core.flushFrameLocked(g.token)
	g.core.mu.Unlock()
}

func NewSessionCore(runtimeID, sessionID string, recorder *Recorder) *SessionCore {
	return &SessionCore{
		runtimeID: runtimeID,
		sessionID: sessionID,
		state: CoreState{
			EventHub:  newRingBuffer[Event](HistoryLimit),
			Recording: newRecordState(recorder),
			Billing:   newBillingState(),
		},
		tasks: kitcore.NewTaskGroup(context.Background()),
	}
}

// Tasks returns the managed TaskGroup for this session.
func (c *SessionCore) Tasks() *kitcore.TaskGroup {
	return c.tasks
}

// Spawn tracks a background goroutine owned by this session.
func (c *SessionCore) Spawn(fn func()) {
	c.tasks.Go("oar.session_task", func(context.Context) {
		fn()
	})
}

// WaitTasks waits up to timeout for tracked background goroutines to exit.
func (c *SessionCore) WaitTasks(timeout time.Duration) bool {
	return c.tasks.Shutdown(timeout)
}

func (c *SessionCore) SetSessionTraceID(traceID *string) {
	c.mu.Lock()
	c.state.Trace.SessionTraceID = NormalizeTraceID(traceID)
	c.mu.Unlock()
}

func (c *SessionCore) SessionID() string {
	c.sessionIDMu.Lock()
	defer c.sessionIDMu.Unlock()
	return c.sessionID
}

func (c *SessionCore) Identify(id string) bool {
	c.sessionIDMu.Lock()
	defer c.sessionIDMu.Unlock()
	if c.sessionID == id {
		return false
	}
	c.sessionID = id
	return true
}

func (c *SessionCore) RuntimeID() string {
	return c.runtimeID
}

func (c *SessionCore) MarkUnresumable() {
	c.mu.Lock()
	c.state.Lifecycle.Unresumable = true
	c.mu.Unlock()
}

func (c *SessionCore) external() bool {
	switch c.runtimeID {
	case "claude", "codex", "antigravity", "qwen", "qoder", "kimi", "grok", "opencode", "codebuddy":
		return true
	}
	return strings.HasPrefix(c.runtimeID, "acp:")
}

func (c *SessionCore) SpanID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Trace.SpanID
}

func (c *SessionCore) Status() SessionStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Fold.Status()
}

func (c *SessionCore) TurnActive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Fold.TurnActive()
}

func (c *SessionCore) IsDisposed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Lifecycle.Disposed
}

func (c *SessionCore) Compaction() CompactionState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Compaction
}

func (c *SessionCore) ResumeMeter(base json.RawMessage, reason string) {
	c.mu.Lock()
	c.state.Billing.Meter.Resume(reason)
	c.state.Billing.Meter.Baseline(base)
	c.mu.Unlock()
}

func (c *SessionCore) ObserveExit(code int, signal string, hasStatus bool) {
	if !hasStatus {
		return
	}
	c.mu.Lock()
	c.state.Lifecycle.ProcessExit = &ProcessExitInfo{Code: code, Signal: signal}
	c.mu.Unlock()
}

func (c *SessionCore) ChildSession(parent, child string, path []string) {
	rec := NewVoyageRecord(VoyageMarker, c.SessionID(), NowMs())
	if c.runtimeID == "codex" {
		rec.FrameType = "child_thread_associated"
	} else {
		rec.FrameType = "child_session_associated"
	}
	rec.AgentPath = append([]string{}, path...)
	rec.Events = append(rec.Events, mustJSON(struct {
		Kind            string `json:"kind"`
		ParentSessionID string `json:"parentSessionId"`
		ChildSessionID  string `json:"childSessionId"`
	}{Kind: "child_session", ParentSessionID: parent, ChildSessionID: child}))
	c.mu.Lock()
	c.recordLocked(rec)
	c.mu.Unlock()
}

func (c *SessionCore) compactEventLocked(start bool, why string) {
	rec := NewVoyageRecord(VoyageFrame, c.SessionID(), NowMs())
	var ev json.RawMessage
	if start {
		rec.FrameType = "compaction_started"
		ev = mustJSON(struct {
			Kind    string `json:"kind"`
			Trigger string `json:"trigger"`
		}{Kind: "compaction_started", Trigger: why})
	} else {
		rec.FrameType = "compaction_ended"
		ev = mustJSON(struct {
			Kind              string `json:"kind"`
			CompactionOutcome string `json:"compactionOutcome"`
		}{Kind: "compaction_ended", CompactionOutcome: why})
	}
	rec.Events = append(rec.Events, ev)
	c.recordLocked(rec)
}

func fanoutEvents(subs *[]chan Event, ev Event, sessionID string) {
	kept := (*subs)[:0]
	for _, ch := range *subs {
		select {
		case ch <- ev:
			kept = append(kept, ch)
		default:
			slog.Warn("oar subscriber buffer full; evicting slow subscriber",
				"session_id", sessionID, "seq", ev.Seq, "kind", "event")
			close(ch)
		}
	}
	*subs = kept
}

func fanoutRecords(subs *[]chan VoyageRecord, rec VoyageRecord, sessionID string) {
	kept := (*subs)[:0]
	for _, ch := range *subs {
		select {
		case ch <- rec.Clone():
			kept = append(kept, ch)
		default:
			slog.Warn("oar subscriber buffer full; evicting slow subscriber",
				"session_id", sessionID, "seq", rec.Seq, "kind", "record")
			close(ch)
		}
	}
	*subs = kept
}

func (c *SessionCore) recordLocked(rec VoyageRecord) {
	rec.Seq = c.state.Recording.NextRecordSeq
	c.state.Recording.NextRecordSeq++
	if rec.SpanID == "" {
		rec.SpanID = c.state.Trace.SpanID
	}
	rec.TraceID = c.state.Trace.EffectiveTraceID(rec.TraceID)
	if len(rec.AgentPath) == 0 {
		for _, ev := range rec.Events {
			obj := decodeJSONObj(ev)
			if k, ok := getStringField(obj, "kind"); ok && k == "usage" {
				usageObj := decodeJSONObj(obj["usage"])
				if usageObj != nil {
					if tokRaw, exists := usageObj["tokens"]; exists && !isJSONNull(tokRaw) {
						var tt TokenTotals
						if json.Unmarshal(tokRaw, &tt) == nil {
							c.state.Billing.LastUsage = &tt
						} else {
							c.state.Billing.LastUsage = nil
						}
					} else {
						c.state.Billing.LastUsage = nil
					}
				}
			}
		}
	}
	if c.state.Recording.Recorder != nil {
		if err := c.state.Recording.Recorder.Write(&rec); err != nil {
			slog.Error("oar voyage recorder write failed; disabling disk recorder",
				"session_id", c.SessionID(), "seq", rec.Seq, "error", err)
			_ = c.state.Recording.Recorder.Close()
			c.state.Recording.Recorder = nil
		}
	}
	if len(c.state.Recording.RecordSubscribers) > 0 {
		fanoutRecords(&c.state.Recording.RecordSubscribers, rec, c.SessionID())
	}
	if c.state.Recording.RecordPath == "" {
		c.state.Recording.RecordHub.push(rec)
	}
}

func (c *SessionCore) flushFrameLocked(token uint64) {
	rec, ok := c.state.Recording.Frames[token]
	if !ok || rec == nil {
		return
	}
	delete(c.state.Recording.Frames, token)
	// Move usage events to the end, preserving relative order.
	slices.SortStableFunc(rec.Events, func(a, b json.RawMessage) int {
		aUsage := isUsageEvent(a)
		bUsage := isUsageEvent(b)
		if aUsage == bUsage {
			return 0
		}
		if aUsage {
			return 1
		}
		return -1
	})
	if c.runtimeID == "codex" && (rec.FrameType == "item/started" || rec.FrameType == "item/completed") {
		rawObj := decodeJSONObj(rec.Raw)
		paramsObj := decodeJSONObj(rawObj["params"])
		itemObj := decodeJSONObj(paramsObj["item"])
		if itemObj != nil {
			itemType, _ := getStringField(itemObj, "type")
			var exitCode *int64
			if ecRaw, ok := itemObj["exitCode"]; ok {
				var v int64
				if json.Unmarshal(ecRaw, &v) == nil {
					exitCode = &v
				}
			}
			for i, ev := range rec.Events {
				evObj := decodeJSONObj(ev)
				if evObj == nil {
					continue
				}
				evKind, _ := getStringField(evObj, "kind")
				changed := false
				if evKind == "tool_call_started" && itemType == "commandExecution" {
					evObj["tool"] = json.RawMessage(`"bash"`)
					changed = true
				}
				if evKind == "tool_call_ended" && exitCode != nil {
					evObj["exitCode"] = mustJSON(*exitCode)
					changed = true
				}
				if changed {
					rec.Events[i] = mustJSON(evObj)
				}
			}
		}
	}
	c.recordLocked(*rec)
}

func isUsageEvent(ev json.RawMessage) bool {
	k, ok := getStringField(decodeJSONObj(ev), "kind")
	return ok && k == "usage"
}

// RecordRaw opens a raw wire-frame recording scope and updates compaction/billing meters.
func (c *SessionCore) RecordRaw(kind string, path []string, line string, frame json.RawMessage) *FrameGuard {
	token := c.nextFrameToken.Add(1)
	guard := &FrameGuard{core: c, token: token}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Lifecycle.Ended {
		return guard
	}
	rec := NewVoyageRecord(VoyageFrame, c.SessionID(), NowMs())
	frameObj := decodeJSONObj(frame)
	itemObj := decodeJSONObj(frameObj["item"])
	itemType, _ := getStringField(itemObj, "type")
	compactItem := itemType == "contextCompaction" || itemType == "compaction"
	statusStr, _ := getStringField(frameObj, "status")
	if ((kind == "system/status" && statusStr == "compacting") || (kind == "item/started" && compactItem)) && !c.state.Compaction.IsActive() {
		c.state.Compaction = CompactionAuto
		c.compactEventLocked(true, "auto")
	}
	if kind == "system/compact_boundary" || (kind == "item/completed" && compactItem) {
		c.compactEventLocked(false, "completed")
		c.state.Compaction = CompactionIdle
	}
	var meter *Meter
	if len(path) == 0 {
		meter = &c.state.Billing.Meter
	} else {
		pathKey := strings.Join(path, "\x00")
		meter = c.state.Billing.ChildMeters[pathKey]
		if meter == nil {
			meter = &Meter{}
			c.state.Billing.ChildMeters[pathKey] = meter
		}
	}
	var telemetry json.RawMessage
	switch c.runtimeID {
	case "claude", "qwen", "qoder":
		telemetry = meter.Stream(c.runtimeID, frame)
	case "codex":
		telemetry = meter.Codex(kind, frame, len(path) == 0)
	default:
		if kind == "session/prompt_result" {
			ctxObj := decodeJSONObj(frameObj["context"])
			used := frameObj["used"]
			if len(used) == 0 && ctxObj != nil {
				used = ctxObj["used"]
			}
			size := frameObj["size"]
			if len(size) == 0 && ctxObj != nil {
				size = ctxObj["size"]
			}
			synth := mustJSON(struct {
				SessionUpdate string          `json:"sessionUpdate"`
				Usage         json.RawMessage `json:"usage,omitempty"`
				Used          json.RawMessage `json:"used,omitempty"`
				Size          json.RawMessage `json:"size,omitempty"`
			}{
				SessionUpdate: "usage_update",
				Usage:         frameObj["usage"],
				Used:          used,
				Size:          size,
			})
			telemetry = meter.Acp(c.runtimeID, synth)
		} else {
			telemetry = meter.Acp(c.runtimeID, frameObj["update"])
		}
	}
	if len(telemetry) > 0 {
		if len(path) == 0 {
			c.state.Billing.RootUsageSeen = true
		}
		rec.Events = append(rec.Events, telemetry)
	}
	rec.Events = append(rec.Events, c.state.Extras.Extras(kind, path, frame)...)
	rec.AgentPath = append([]string{}, path...)
	rec.Raw = []byte(line)
	rec.FrameType = kind
	rec.SpanID = c.state.Trace.SpanID
	rec.TraceID = c.state.Trace.EffectiveTraceID(nil)
	c.state.Recording.Frames[token] = &rec
	return guard
}

func (c *SessionCore) emitLocked(frameToken uint64, agentPath []string, kind EventKind) (string, *Event) {
	if c.state.Lifecycle.Ended {
		return "", nil
	}
	if len(agentPath) == 0 && c.external() {
		switch kind.Type {
		case EventTurnStarted:
			c.state.Billing.RootUsageSeen = false
			c.state.Billing.Meter.TurnLocal = nil
		case EventTurnFinished:
			var total *TokenTotals
			if c.state.Billing.RootUsageSeen && c.state.Billing.Meter.Totals != nil {
				cp := *c.state.Billing.Meter.Totals
				total = &cp
			}
			var delta *TokenTotals
			if total != nil {
				if c.state.Billing.Meter.TurnLocal != nil {
					cp := *c.state.Billing.Meter.TurnLocal
					delta = &cp
				} else if c.state.Billing.PreviousTurn != nil {
					base := *c.state.Billing.PreviousTurn
					if base.isZero() {
						cp := *total
						delta = &cp
					} else if total.InputTokens >= base.InputTokens && total.OutputTokens >= base.OutputTokens {
						d := total.Subtract(base)
						delta = &d
					}
				}
			}
			if delta != nil {
				kind.Usage = delta.NativeWithContext(c.state.Billing.Meter.LastContextPair)
			} else {
				var u Usage
				if pair := c.state.Billing.Meter.LastContextPair; pair != nil && pair[0] > 0 && pair[1] > 0 {
					used, win := pair[0], pair[1]
					u.ContextUsedTokens = &used
					u.ContextWindowTokens = &win
				}
				kind.Usage = u
			}
			c.state.Billing.PreviousTurn = total
		}
	}
	if c.state.Compaction.IsManual() && len(agentPath) == 0 && kind.Type == EventTurnFinished {
		c.compactEventLocked(false, "completed")
		c.state.Compaction = CompactionIdle
		c.state.Trace.ClearTurn()
		return "", nil
	}
	if agentPath == nil {
		agentPath = []string{}
	}
	ev := Event{
		Seq:       c.state.EventHub.total,
		AgentPath: agentPath,
		AtMs:      NowMs(),
		Kind:      kind,
	}
	c.state.Fold.Apply(&ev)
	if len(ev.AgentPath) == 0 && ev.Kind.Type == EventTurnStarted && c.state.Trace.SpanID == "" {
		c.state.Trace.SpanID = fmt.Sprintf("turn-%d", ev.Seq)
	}
	sid := c.SessionID()
	envelope := VoyageRecordFromEvent(sid, &ev)
	var observed *Event
	if HasObserver() {
		cp := ev
		observed = &cp
	}
	if len(ev.AgentPath) == 0 {
		if ev.Kind.Type == EventError {
			msg := ev.Kind.Message
			c.state.Lifecycle.LastError = &msg
		}
		if ev.Kind.Type == EventTurnStarted {
			switch c.runtimeID {
			case "claude", "qwen", "qoder":
				envelope.FrameType = "user_prompt"
			case "codex":
				envelope.FrameType = "turn/start"
			default:
				envelope.FrameType = "session/prompt"
			}
			if c.state.Trace.InputID != "" && len(envelope.Events) > 0 {
				if evObj := decodeJSONObj(envelope.Events[0]); evObj != nil {
					evObj["requestId"] = mustJSON(c.state.Trace.InputID)
					envelope.Events[0] = mustJSON(evObj)
				}
			}
			c.state.Lifecycle.LastError = nil
		}
		if ev.Kind.Type == EventTurnFinished && ev.Kind.Reason == StopError {
			for i, rawEv := range envelope.Events {
				evObj := decodeJSONObj(rawEv)
				if k, ok := getStringField(evObj, "kind"); ok && k == "turn_ended" {
					outObj := decodeJSONObj(evObj["outcome"])
					if outObj == nil {
						outObj = jsonObj{}
					}
					reason := "runtime failed"
					if c.state.Lifecycle.LastError != nil {
						reason = *c.state.Lifecycle.LastError
					}
					outObj["reason"] = mustJSON(reason)
					outObj["failure"] = mustJSON(ClassifyFailure(reason))
					evObj["outcome"] = mustJSON(outObj)
					envelope.Events[i] = mustJSON(evObj)
					break
				}
			}
		}
	}
	if ev.Kind.Type == EventSessionEnded && c.state.Lifecycle.ProcessExit != nil {
		pe := c.state.Lifecycle.ProcessExit
		envelope.FrameType = "exited"
		envelope.Marker = mustJSON(struct {
			Name string `json:"name"`
		}{Name: "exited"})
		envelope.Events = []json.RawMessage{mustJSON(struct {
			Kind   string `json:"kind"`
			Code   int    `json:"code"`
			Signal string `json:"signal,omitempty"`
		}{Kind: "exited", Code: pe.Code, Signal: pe.Signal})}
	}
	if c.external() {
		filtered := envelope.Events[:0]
		for _, e := range envelope.Events {
			if !isUsageEvent(e) {
				filtered = append(filtered, e)
			}
		}
		envelope.Events = filtered
	}
	if frameToken != 0 {
		if frame, ok := c.state.Recording.Frames[frameToken]; ok && slices.Equal(frame.AgentPath, ev.AgentPath) {
			frame.Events = append(frame.Events, envelope.Events...)
			frame.NativeEvents = append(frame.NativeEvents, envelope.NativeEvents...)
			if ev.Kind.Type == EventTurnFinished || ev.Kind.Type == EventSessionEnded {
				c.flushFrameLocked(frameToken)
			}
		} else {
			if ok && len(frame.NativeEvents) > 0 {
				c.flushFrameLocked(frameToken)
			}
			c.recordLocked(envelope)
		}
	} else {
		c.recordLocked(envelope)
	}
	if len(ev.AgentPath) == 0 && ev.Kind.Type == EventTurnFinished {
		c.state.Trace.ClearTurn()
	}
	fanoutEvents(&c.state.Subscribers, ev, sid)
	if ev.Kind.Type == EventSessionEnded {
		c.state.Lifecycle.Ended = true
		if c.state.Recording.Recorder != nil {
			_ = c.state.Recording.Recorder.Close()
			c.state.Recording.Recorder = nil
		}
		for _, ch := range c.state.Recording.RecordSubscribers {
			close(ch)
		}
		c.state.Recording.RecordSubscribers = nil
		for _, ch := range c.state.Subscribers {
			close(ch)
		}
		c.state.Subscribers = nil
	}
	c.state.EventHub.push(ev)
	return sid, observed
}

func (c *SessionCore) emitWithToken(token uint64, agentPath []string, kind EventKind) {
	finishedRootTurn := len(agentPath) == 0 && kind.Type == EventTurnFinished
	c.mu.Lock()
	sid, observed := c.emitLocked(token, agentPath, kind)
	c.mu.Unlock()
	if observed != nil {
		notifyObserver(sid, *observed)
	}
	if finishedRootTurn {
		c.afterTurnMu.Lock()
		hook := c.afterTurn
		c.afterTurnMu.Unlock()
		if hook != nil {
			hook()
		}
	}
}

func (c *SessionCore) Emit(agentPath []string, kind EventKind) {
	c.emitWithToken(0, agentPath, kind)
}

func (c *SessionCore) EmitRoot(kind EventKind) {
	c.emitWithToken(0, nil, kind)
}

func (c *SessionCore) Subscribe(withHistory bool) <-chan Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	var history []Event
	if withHistory {
		history = c.state.EventHub.snapshot()
	}
	capSize := EventSubscriberCapacity
	if withHistory && len(history)+256 > capSize {
		capSize = len(history) + 256
	}
	ch := make(chan Event, capSize)
	for _, ev := range history {
		ch <- ev
	}
	if c.state.Lifecycle.Ended {
		close(ch)
	} else {
		c.state.Subscribers = append(c.state.Subscribers, ch)
	}
	return ch
}

// SubscribeWithCapacity creates a live event channel with custom buffer capacity (for tests).
func (c *SessionCore) SubscribeWithCapacity(capacity int) <-chan Event {
	if capacity < 1 {
		capacity = 1
	}
	ch := make(chan Event, capacity)
	c.mu.Lock()
	if c.state.Lifecycle.Ended {
		close(ch)
	} else {
		c.state.Subscribers = append(c.state.Subscribers, ch)
	}
	c.mu.Unlock()
	return ch
}

func (c *SessionCore) BeginTurn(prompt string) error {
	return c.BeginTurnWith(prompt, TurnOptions{})
}

func (c *SessionCore) BeginTurnWith(prompt string, opts TurnOptions) error {
	return c.beginSpan(prompt, "", "", opts.TraceID)
}

func (c *SessionCore) beginSpan(prompt, inputID, span string, traceID *string) error {
	c.mu.Lock()
	if err := c.state.Lifecycle.Rejection(); err != nil {
		c.mu.Unlock()
		return err
	}
	if c.state.Compaction.IsActive() {
		c.mu.Unlock()
		return Rejected("compacting", "compaction is running")
	}
	if c.state.Fold.TurnActive() {
		c.mu.Unlock()
		return Rejected(RejectionBusy, "a turn is running; use steer or queue")
	}
	c.state.Trace.SetTurn(inputID, span, NormalizeTraceID(traceID))
	sid, observed := c.emitLocked(0, nil, EventKind{Type: EventTurnStarted, Prompt: prompt})
	c.mu.Unlock()
	if observed != nil {
		notifyObserver(sid, *observed)
	}
	return nil
}

func (c *SessionCore) beginTurnOrQueue(content []ContentBlock, id, span string, traceID *string) (bool, error) {
	normTrace := NormalizeTraceID(traceID)
	c.mu.Lock()
	if err := c.state.Lifecycle.Rejection(); err != nil {
		c.mu.Unlock()
		return false, err
	}
	if c.state.Compaction.IsActive() && c.runtimeID == "codex" {
		c.mu.Unlock()
		return false, Rejected("compacting", "manual compaction is running")
	}
	if c.state.Compaction.IsActive() || c.state.Fold.TurnActive() || len(c.state.Queue) > 0 {
		c.state.Queue = append(c.state.Queue, queuedInput{
			content: append([]ContentBlock(nil), content...),
			id:      id,
			span:    span,
			traceID: normTrace,
		})
		c.mu.Unlock()
		return false, nil
	}
	c.state.Trace.SetTurn(id, span, normTrace)
	sid, observed := c.emitLocked(0, nil, EventKind{Type: EventTurnStarted, Prompt: RenderText(content)})
	c.mu.Unlock()
	if observed != nil {
		notifyObserver(sid, *observed)
	}
	return true, nil
}

func (c *SessionCore) nextQueued() ([]ContentBlock, bool) {
	c.mu.Lock()
	if c.state.Lifecycle.Ended || c.state.Compaction.IsActive() || c.state.Fold.TurnActive() || len(c.state.Queue) == 0 {
		c.mu.Unlock()
		return nil, false
	}
	input := c.state.Queue[0]
	c.state.Queue = c.state.Queue[1:]
	c.state.Trace.SetTurn(input.id, input.span, input.traceID)
	sid, observed := c.emitLocked(0, nil, EventKind{Type: EventTurnStarted, Prompt: RenderText(input.content)})
	c.mu.Unlock()
	if observed != nil {
		notifyObserver(sid, *observed)
	}
	return input.content, true
}

// Finish ends the session stream idempotently: optional error, open turn end, SessionEnded.
func (c *SessionCore) Finish(errMsg *string) {
	type obs struct {
		sid string
		ev  Event
	}
	var out [3]*obs
	c.mu.Lock()
	if c.state.Lifecycle.Ended {
		c.mu.Unlock()
		return
	}
	disposed := c.state.Lifecycle.Disposed
	clean := c.state.Lifecycle.ProcessExit != nil && c.state.Lifecycle.ProcessExit.Code == 0
	if errMsg != nil && !clean && !disposed {
		msg := *errMsg
		c.state.Lifecycle.ExitError = &msg
		if sid, ev := c.emitLocked(0, nil, EventKind{Type: EventError, Message: msg}); ev != nil {
			out[0] = &obs{sid, *ev}
		}
	}
	if c.state.Fold.TurnActive() {
		reason := StopError
		if disposed || clean {
			reason = StopAborted
		}
		if sid, ev := c.emitLocked(0, nil, EventKind{Type: EventTurnFinished, Reason: reason}); ev != nil {
			out[1] = &obs{sid, *ev}
		}
	}
	c.state.Queue = nil
	if sid, ev := c.emitLocked(0, nil, EventKind{Type: EventSessionEnded}); ev != nil {
		out[2] = &obs{sid, *ev}
	}
	c.mu.Unlock()
	for _, item := range out {
		if item != nil {
			notifyObserver(item.sid, item.ev)
		}
	}
}

// Driver is the narrow adapter interface wrapped by CoreSession.
type Driver interface {
	ReadSubagent(ctx context.Context, threadID string, turnID *string) (SubagentSnapshot, error)
	SwarmSnapshot() *SwarmSnapshot
	ReadChildTranscript(conversationID string, limit int) []ChildTranscriptStep
	SessionTitle() *string
	ProcessGroupID() *uint32
	CheckContent(content []ContentBlock) error
	StartTurn(ctx context.Context, content []ContentBlock) error
	Steer(ctx context.Context, content []ContentBlock) error
	Abort(ctx context.Context) error
	Compact(ctx context.Context) error
	StopTask(ctx context.Context, id string) error
	RespondPermission(ctx context.Context, requestID string, decision PermissionDecision) error
	RespondInteraction(ctx context.Context, requestID string, decision InteractionDecision) error
	SetConfig(ctx context.Context, model *string, effort *string, permissionMode *PermissionMode) error
	Dispose(ctx context.Context)
	SignalDispose()
}

// BaseDriver provides default implementations for optional Driver methods.
type BaseDriver struct{}

func (BaseDriver) ReadSubagent(_ context.Context, _ string, _ *string) (SubagentSnapshot, error) {
	return SubagentSnapshot{}, SubagentSnapshotUnsupported()
}
func (BaseDriver) SwarmSnapshot() *SwarmSnapshot                             { return nil }
func (BaseDriver) ReadChildTranscript(_ string, _ int) []ChildTranscriptStep { return nil }
func (BaseDriver) SessionTitle() *string                                     { return nil }
func (BaseDriver) ProcessGroupID() *uint32                                   { return nil }
func (BaseDriver) CheckContent(_ []ContentBlock) error                       { return nil }
func (BaseDriver) Compact(_ context.Context) error {
	return UnsupportedError("compact", "runtime has no manual compaction")
}
func (BaseDriver) StopTask(_ context.Context, _ string) error {
	return UnsupportedError("stop_task", "runtime cannot stop individual tasks")
}
func (BaseDriver) RespondInteraction(_ context.Context, _ string, _ InteractionDecision) error {
	return UnsupportedError("respond_interaction", "runtime has no interactive question channel")
}
func (BaseDriver) SetConfig(_ context.Context, _ *string, _ *string, _ *PermissionMode) error {
	return UnsupportedError("set_config", "runtime does not support live config updates")
}
func (BaseDriver) SignalDispose() {}

// CoreSession wraps a Driver with shared lifecycle, queuing, control, and recording rules.
type CoreSession struct {
	core         *SessionCore
	driver       Driver
	capabilities Capabilities
}

func NewCoreSession(core *SessionCore, driver Driver, caps Capabilities) *CoreSession {
	s := &CoreSession{
		core:         core,
		driver:       driver,
		capabilities: caps,
	}
	core.afterTurnMu.Lock()
	core.afterTurn = func() { s.drainQueue() }
	core.afterTurnMu.Unlock()
	return s
}

func (s *CoreSession) Core() *SessionCore { return s.core }

func (s *CoreSession) drainQueue() {
	if content, ok := s.core.nextQueued(); ok {
		s.core.Spawn(func() {
			_ = s.runTurn(context.Background(), content)
		})
	}
}

func (s *CoreSession) runTurn(ctx context.Context, content []ContentBlock) error {
	if err := s.driver.StartTurn(ctx, content); err != nil {
		s.core.EmitRoot(EventKind{Type: EventError, Message: err.Error()})
		s.core.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopError})
		return err
	}
	return nil
}

func (s *CoreSession) check(content []ContentBlock) error {
	if len(content) == 0 {
		return Rejected(RejectionUnsupported, "empty input")
	}
	return s.driver.CheckContent(content)
}

func (s *CoreSession) steerInput(ctx context.Context, content []ContentBlock) error {
	if !s.capabilities.Steer {
		return UnsupportedError("steer", fmt.Sprintf("%s cannot inject input into a running turn; use queue", s.core.RuntimeID()))
	}
	if err := s.check(content); err != nil {
		return err
	}
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	if !s.core.state.Fold.TurnActive() {
		s.core.mu.Unlock()
		return Rejected(RejectionNoActiveTurn, "nothing is running; use prompt")
	}
	s.core.mu.Unlock()
	return s.driver.Steer(ctx, content)
}

func (s *CoreSession) abortInput(ctx context.Context) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	if !s.core.state.Fold.TurnActive() {
		s.core.mu.Unlock()
		return Rejected(RejectionNoActiveTurn, "nothing is running")
	}
	s.core.state.Queue = nil
	s.core.mu.Unlock()
	return s.driver.Abort(ctx)
}

func (s *CoreSession) dispatch(ctx context.Context, action ControlAction, content []ContentBlock, arg, inputID, spanID string, opts TurnOptions) (ControlOutcome, error, error) {
	traceID := NormalizeTraceID(opts.TraceID)
	var actionErr error
	switch action {
	case ActionPrompt:
		if err := s.check(content); err != nil {
			actionErr = err
		} else if err := s.core.beginSpan(RenderText(content), inputID, spanID, traceID); err != nil {
			actionErr = err
		} else {
			actionErr = s.runTurn(ctx, content)
		}
	case ActionSteer:
		actionErr = s.steerInput(ctx, content)
	case ActionQueue:
		if !s.capabilities.Queue {
			actionErr = UnsupportedError("queue", "runtime does not hold input")
		} else if err := s.check(content); err != nil {
			actionErr = err
		} else {
			started, err := s.core.beginTurnOrQueue(content, inputID, spanID, traceID)
			if err != nil {
				actionErr = err
			} else if started {
				actionErr = s.runTurn(ctx, content)
			}
		}
	case ActionAbort:
		actionErr = s.abortInput(ctx)
	case ActionWithdraw:
		s.core.mu.Lock()
		if err := s.core.state.Lifecycle.Rejection(); err != nil {
			actionErr = err
		} else {
			idx := -1
			if arg != "" {
				for i, q := range s.core.state.Queue {
					if q.id == arg {
						idx = i
						break
					}
				}
			}
			if idx >= 0 {
				s.core.state.Queue = append(s.core.state.Queue[:idx], s.core.state.Queue[idx+1:]...)
			} else {
				actionErr = Rejected("not_found", "input is not queued")
			}
		}
		s.core.mu.Unlock()
	case ActionCompact:
		if !RuntimeTakesManualCompaction(s.RuntimeID()) {
			actionErr = UnsupportedError("compact", "no manual compaction")
		} else {
			s.core.mu.Lock()
			if err := s.core.state.Lifecycle.Rejection(); err != nil {
				actionErr = err
			} else if s.core.state.Fold.TurnActive() || s.core.state.Compaction.IsActive() {
				actionErr = Rejected(RejectionBusy, "cannot compact during a turn")
			} else {
				s.core.state.Compaction = CompactionManual
				s.core.state.Trace.SpanID = fmt.Sprintf("compact-%d", s.core.state.Recording.NextRecordSeq)
				s.core.state.Trace.TraceID = traceID
				s.core.compactEventLocked(true, "manual")
			}
			s.core.mu.Unlock()
			if actionErr == nil {
				actionErr = s.driver.Compact(ctx)
				if actionErr != nil || s.RuntimeID() == "vivian" {
					s.core.mu.Lock()
					s.core.state.Compaction = CompactionIdle
					outcomeStr := "completed"
					if actionErr != nil {
						outcomeStr = "failed"
					}
					s.core.compactEventLocked(false, outcomeStr)
					s.core.state.Trace.ClearTurn()
					s.core.mu.Unlock()
				}
			}
		}
	case ActionStopTask:
		s.core.mu.Lock()
		if err := s.core.state.Lifecycle.Rejection(); err != nil {
			actionErr = err
		} else if strings.TrimSpace(arg) == "" {
			actionErr = Rejected("invalid_task_id", "task identifier is empty")
		}
		s.core.mu.Unlock()
		if actionErr == nil {
			actionErr = s.driver.StopTask(ctx, arg)
		}
	}

	var status ControlStatus
	var code, reason string
	if actionErr == nil {
		status = ControlAccepted
	} else if ae, ok := actionErr.(*AgentError); ok && ae.Kind == ErrUnsupported {
		status = ControlUnsupported
		code = "unsupported"
		reason = ae.Reason
	} else if ae, ok := actionErr.(*AgentError); ok && ae.Kind == ErrRejected {
		rc, _ := ae.RejectionCode()
		if rc == "" {
			rc = "rejected"
		}
		if rc == RejectionDisposed || rc == RejectionRuntimeExited {
			status = ControlNotRunning
			code = "not_running"
		} else {
			status = ControlRejected
			code = rc
		}
		reason = ae.Error()
	} else {
		return ControlOutcome{}, nil, actionErr
	}

	s.core.mu.Lock()
	span := spanID
	if span == "" {
		span = s.core.state.Trace.SpanID
	}
	outInputID := inputID
	if action == ActionWithdraw {
		outInputID = arg
	}
	outcome := ControlOutcome{
		Action:  action,
		Status:  status,
		Code:    code,
		Reason:  reason,
		SpanID:  span,
		InputID: outInputID,
	}
	rec := NewVoyageRecord(VoyageControl, s.ID(), NowMs())
	rec.SpanID = span
	rec.TraceID = s.core.state.Trace.EffectiveTraceID(traceID)
	rec.FrameType = string(action)
	type ctrlWire struct {
		Action  ControlAction  `json:"action"`
		Outcome ControlOutcome `json:"outcome"`
		InputID string         `json:"inputId,omitempty"`
		TaskID  string         `json:"taskId,omitempty"`
	}
	cw := ctrlWire{Action: action, Outcome: outcome, InputID: outcome.InputID}
	if action == ActionStopTask {
		cw.TaskID = arg
	}
	rec.Control = mustJSON(cw)
	c := s.core
	c.recordLocked(rec)
	c.mu.Unlock()
	return outcome, actionErr, nil
}

func (s *CoreSession) legacyControl(ctx context.Context, action ControlAction, content []ContentBlock, opts TurnOptions) error {
	_, actionErr, fatalErr := s.dispatch(ctx, action, content, "", "", "", opts)
	if fatalErr != nil {
		return fatalErr
	}
	return actionErr
}

// Session interface implementation on CoreSession:

func (s *CoreSession) ID() string              { return s.core.SessionID() }
func (s *CoreSession) RuntimeID() string       { return s.core.RuntimeID() }
func (s *CoreSession) Status() SessionStatus   { return s.core.Status() }
func (s *CoreSession) ProcessGroupID() *uint32 { return s.driver.ProcessGroupID() }
func (s *CoreSession) SwarmSnapshot() *SwarmSnapshot {
	return s.driver.SwarmSnapshot()
}
func (s *CoreSession) ReadChildTranscript(conversationID string, limit int) []ChildTranscriptStep {
	return s.driver.ReadChildTranscript(conversationID, limit)
}
func (s *CoreSession) SessionTitle() *string { return s.driver.SessionTitle() }
func (s *CoreSession) Events() <-chan Event  { return s.core.Subscribe(false) }
func (s *CoreSession) EventsWithHistory() <-chan Event {
	return s.core.Subscribe(true)
}

func (s *CoreSession) Control(ctx context.Context, action ControlAction, arg, inputID, spanID string) (ControlOutcome, error) {
	return s.ControlWith(ctx, action, arg, inputID, spanID, TurnOptions{})
}

func (s *CoreSession) ControlWith(ctx context.Context, action ControlAction, arg, inputID, spanID string, opts TurnOptions) (ControlOutcome, error) {
	outcome, _, fatalErr := s.dispatch(ctx, action, []ContentBlock{TextBlock(arg)}, arg, inputID, spanID, opts)
	if fatalErr != nil {
		return ControlOutcome{}, fatalErr
	}
	return outcome, nil
}

func (s *CoreSession) Wait(ctx context.Context) error {
	rx := s.Events()
	for {
		select {
		case <-ctx.Done():
			return IoError(ctx.Err().Error())
		case ev, ok := <-rx:
			if !ok {
				goto done
			}
			if ev.Kind.Type == EventSessionEnded {
				goto done
			}
		}
	}
done:
	s.core.mu.Lock()
	exitErr := s.core.state.Lifecycle.ExitError
	s.core.mu.Unlock()
	if exitErr != nil {
		return IoError(*exitErr)
	}
	return nil
}

func (s *CoreSession) Usage() *TokenTotals {
	s.core.mu.Lock()
	defer s.core.mu.Unlock()
	if s.core.state.Billing.LastUsage == nil {
		return nil
	}
	cp := *s.core.state.Billing.LastUsage
	return &cp
}

func (s *CoreSession) Records() []VoyageRecord {
	s.core.mu.Lock()
	path := s.core.state.Recording.RecordPath
	base := s.core.state.Recording.RecordBase
	count := s.core.state.Recording.NextRecordSeq
	if path != "" {
		if s.core.state.Recording.Recorder != nil {
			_ = s.core.state.Recording.Recorder.Flush()
		}
		s.core.mu.Unlock()
		return ReadSessionRecords(path, base, count)
	}
	out := s.core.state.Recording.RecordHub.snapshot()
	s.core.mu.Unlock()
	return out
}

func (s *CoreSession) SubscribeRecords(after *uint64) <-chan VoyageRecord {
	s.core.mu.Lock()
	defer s.core.mu.Unlock()
	needsHistory := after == nil || (*after+1 < s.core.state.Recording.NextRecordSeq)
	var history []VoyageRecord
	if needsHistory {
		var all []VoyageRecord
		if s.core.state.Recording.RecordPath != "" {
			if s.core.state.Recording.Recorder != nil {
				_ = s.core.state.Recording.Recorder.Flush()
			}
			all = ReadSessionRecords(s.core.state.Recording.RecordPath, s.core.state.Recording.RecordBase, s.core.state.Recording.NextRecordSeq)
		} else {
			all = s.core.state.Recording.RecordHub.snapshot()
		}
		for _, rec := range all {
			if after == nil || rec.Seq > *after {
				history = append(history, rec)
			}
		}
	}
	capSize := RecordSubscriberCapacity
	if len(history)+RecordSubscriberCapacity > capSize {
		capSize = len(history) + RecordSubscriberCapacity
	}
	ch := make(chan VoyageRecord, capSize)
	for _, rec := range history {
		ch <- rec
	}
	if s.core.state.Lifecycle.Ended {
		close(ch)
	} else {
		s.core.state.Recording.RecordSubscribers = append(s.core.state.Recording.RecordSubscribers, ch)
	}
	return ch
}

func (s *CoreSession) ResumeID() *string {
	s.core.mu.Lock()
	unresumable := s.core.state.Lifecycle.Unresumable
	s.core.mu.Unlock()
	if unresumable {
		return nil
	}
	id := s.ID()
	if (s.RuntimeID() == "qwen" && id == "qwen-pending") || (s.RuntimeID() == "qoder" && id == "qoder-pending") {
		return nil
	}
	return &id
}

func (s *CoreSession) ReadSubagent(ctx context.Context, threadID string, turnID *string) (SubagentSnapshot, error) {
	return s.driver.ReadSubagent(ctx, threadID, turnID)
}

func (s *CoreSession) Prompt(ctx context.Context, content []ContentBlock) error {
	return s.PromptWith(ctx, content, TurnOptions{})
}

func (s *CoreSession) PromptWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error {
	return s.legacyControl(ctx, ActionPrompt, content, opts)
}

func (s *CoreSession) Steer(ctx context.Context, content []ContentBlock) error {
	return s.legacyControl(ctx, ActionSteer, content, TurnOptions{})
}

func (s *CoreSession) Queue(ctx context.Context, content []ContentBlock) error {
	return s.QueueWith(ctx, content, TurnOptions{})
}

func (s *CoreSession) QueueWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error {
	return s.legacyControl(ctx, ActionQueue, content, opts)
}

func (s *CoreSession) Abort(ctx context.Context) error {
	return s.legacyControl(ctx, ActionAbort, nil, TurnOptions{})
}

func (s *CoreSession) RespondPermission(ctx context.Context, requestID string, decision PermissionDecision) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	path, ok := s.core.state.Fold.permissionPath(requestID)
	s.core.mu.Unlock()
	if !ok {
		return Rejected(RejectionUnknownRequest, fmt.Sprintf("no permission request `%s` is waiting", requestID))
	}
	if err := s.driver.RespondPermission(ctx, requestID, decision); err != nil {
		return err
	}
	d := decision
	s.core.Emit(path, EventKind{
		Type:               EventPermissionResolved,
		RequestID:          requestID,
		PermissionDecision: &d,
	})
	return nil
}

func (s *CoreSession) RespondInteraction(ctx context.Context, requestID string, decision InteractionDecision) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	path, ok := s.core.state.Fold.interactionPath(requestID)
	s.core.mu.Unlock()
	if !ok {
		return Rejected(RejectionUnknownRequest, fmt.Sprintf("no interaction request `%s` is waiting", requestID))
	}
	if err := s.driver.RespondInteraction(ctx, requestID, decision); err != nil {
		return err
	}
	d := decision
	s.core.Emit(path, EventKind{
		Type:                EventInteractionResolved,
		RequestID:           requestID,
		InteractionDecision: &d,
	})
	return nil
}

func (s *CoreSession) SetConfig(ctx context.Context, model *string, effort *string, permissionMode *PermissionMode) error {
	s.core.mu.Lock()
	if err := s.core.state.Lifecycle.Rejection(); err != nil {
		s.core.mu.Unlock()
		return err
	}
	s.core.mu.Unlock()
	return s.driver.SetConfig(ctx, model, effort, permissionMode)
}

func (s *CoreSession) Dispose(ctx context.Context) {
	s.core.mu.Lock()
	first := s.core.state.Lifecycle.MarkDisposed()
	s.core.mu.Unlock()
	if !first {
		return
	}
	s.driver.Dispose(ctx)
	s.core.Finish(nil)
	s.core.WaitTasks(2 * time.Second)
}

func (s *CoreSession) SignalDispose() {
	s.core.mu.Lock()
	first := s.core.state.Lifecycle.MarkDisposed()
	s.core.mu.Unlock()
	if !first {
		return
	}
	s.driver.SignalDispose()
	s.core.Finish(nil)
}

// RenderText formats prompt ContentBlocks into a single string.
func RenderText(content []ContentBlock) string {
	var b strings.Builder
	for _, block := range content {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		switch block.Kind {
		case ContentText:
			b.WriteString(block.Text)
		case ContentFile:
			if block.Lines != nil {
				fmt.Fprintf(&b, "@%s:%d-%d", block.Path, block.Lines.From, block.Lines.To)
			} else {
				fmt.Fprintf(&b, "@%s", block.Path)
			}
		case ContentImage:
			fmt.Fprintf(&b, "[image: %s]", block.Path)
		}
	}
	return b.String()
}

// AbsolutePath resolves path relative to cwd when not already absolute.
func AbsolutePath(cwd, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(cwd, path)
}

// FileAsText renders a file attachment (and optional 1-based inclusive line range) as text.
func FileAsText(cwd, path string, lines *LineRange) (string, error) {
	full := AbsolutePath(cwd, path)
	if lines == nil {
		return fmt.Sprintf("File: %s", full), nil
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", Rejected(RejectionUnsupported, fmt.Sprintf("cannot read %s: %v", full, err))
	}
	allLines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	// Match Rust str::lines() trailing newline behavior.
	if len(allLines) > 0 && allLines[len(allLines)-1] == "" && bytes.HasSuffix(data, []byte("\n")) {
		allLines = allLines[:len(allLines)-1]
	}
	skip := 0
	if lines.From > 0 {
		skip = int(lines.From - 1)
	}
	take := 1
	if lines.To >= lines.From {
		take = int(lines.To-lines.From) + 1
	}
	var excerpt []string
	if skip < len(allLines) {
		end := skip + take
		if end > len(allLines) {
			end = len(allLines)
		}
		excerpt = allLines[skip:end]
	}
	return fmt.Sprintf("File: %s (lines %d-%d)\n```\n%s\n```", full, lines.From, lines.To, strings.Join(excerpt, "\n")), nil
}

// DetectImageMime sniffs supported image MIME types from magic bytes, falling back to extension.
func DetectImageMime(data []byte, path string) (string, bool) {
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png", true
	}
	if bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) {
		return "image/jpeg", true
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return "image/gif", true
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case "png":
		return "image/png", true
	case "jpg", "jpeg":
		return "image/jpeg", true
	case "gif":
		return "image/gif", true
	case "webp":
		return "image/webp", true
	default:
		return "", false
	}
}

// ReadImageBytes loads an image from disk and detects its MIME type.
func ReadImageBytes(cwd, path string, unsupportedMsg func(full string) string) (string, []byte, error) {
	full := AbsolutePath(cwd, path)
	data, err := os.ReadFile(full)
	if err != nil {
		return "", nil, Rejected(RejectionUnsupported, fmt.Sprintf("cannot read %s: %v", full, err))
	}
	mime, ok := DetectImageMime(data, full)
	if !ok {
		return "", nil, Rejected(RejectionUnsupported, unsupportedMsg(full))
	}
	return mime, data, nil
}

// CheckCwd validates that cwd is non-empty and exists as a directory.
func CheckCwd(cwd string) error {
	if cwd == "" {
		return UnsupportedError("cwd", "a working directory is required")
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return UnsupportedError("cwd", fmt.Sprintf("%s is not a directory", cwd))
	}
	return nil
}
