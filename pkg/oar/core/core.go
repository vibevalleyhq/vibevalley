package core

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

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
	synthetic      bool
	sessionIDMu    sync.Mutex
	sessionID      string
	mu             sync.Mutex
	state          CoreState
	afterTurnMu    sync.Mutex
	afterTurn      func(StopReason)
	nextFrameToken atomic.Uint64
	tasks          *kitcore.TaskGroup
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

func (c *SessionCore) MarkSynthetic() { c.synthetic = true }

func (c *SessionCore) external() bool {
	if c.synthetic {
		return false
	}
	switch c.runtimeID {
	case "claude", "codex", "antigravity", "pi", "dsh", "qwen", "qoder", "kimi", "grok", "opencode", "codebuddy", "minimax-code":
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

func fanout[T any](subs *[]chan T, item func() T, sessionID string, seq uint64, kind string) {
	kept := (*subs)[:0]
	for _, ch := range *subs {
		select {
		case ch <- item():
			kept = append(kept, ch)
		default:
			slog.Warn("oar subscriber buffer full; evicting slow subscriber",
				"session_id", sessionID, "seq", seq, "kind", kind)
			close(ch)
		}
	}
	*subs = kept
}

func fanoutEvents(subs *[]chan Event, ev Event, sessionID string) {
	fanout(subs, func() Event { return ev }, sessionID, ev.Seq, "event")
}

func fanoutRecords(subs *[]chan VoyageRecord, rec VoyageRecord, sessionID string) {
	fanout(subs, rec.Clone, sessionID, rec.Seq, "record")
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
		c.state.Recording.pushRetainedRecord(rec)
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
		applyExternalBillingLocked(c, &kind)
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
	if len(agentPath) == 0 {
		enrichRootFailureLocked(c, &kind)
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
		decorateRootEnvelopeLocked(c, &ev, &envelope)
	}
	applyProcessExitEnvelopeLocked(c, &ev, &envelope)
	if c.external() {
		envelope.Events = filterUsageEnvelopeEvents(envelope.Events)
	}
	recordEnvelopeLocked(c, frameToken, &ev, envelope)

	if len(ev.AgentPath) == 0 && ev.Kind.Type == EventTurnFinished {
		c.state.Trace.ClearTurn()
	}
	fanoutEvents(&c.state.Subscribers, ev, sid)
	if ev.Kind.Type == EventSessionEnded {
		closeEndedSessionLocked(c)
	}
	c.pushRetainedEventLocked(ev)
	return sid, observed
}

func applyExternalBillingLocked(c *SessionCore, kind *EventKind) {
	switch kind.Type {
	case EventTurnStarted:
		c.state.Billing.RootUsageSeen = false
		c.state.Billing.Meter.TurnLocal = nil
	case EventTurnFinished:
		total := currentRootTokenTotalsLocked(c)
		delta := computeTurnTokenDeltaLocked(c, total)
		if delta != nil {
			kind.Usage = delta.NativeWithContext(c.state.Billing.Meter.LastContextPair)
		} else if kind.Usage.InputTokens != nil || kind.Usage.OutputTokens != nil {
			if ctx := c.state.Billing.Meter.LastContextPair; ctx != nil {
				if kind.Usage.ContextUsedTokens == nil && ctx[0] > 0 {
					v := ctx[0]
					kind.Usage.ContextUsedTokens = &v
				}
				if kind.Usage.ContextWindowTokens == nil && ctx[1] > 0 {
					v := ctx[1]
					kind.Usage.ContextWindowTokens = &v
				}
			}
		} else {
			kind.Usage = contextOnlyUsage(c.state.Billing.Meter.LastContextPair)
		}
		c.state.Billing.PreviousTurn = total
	}
}

func currentRootTokenTotalsLocked(c *SessionCore) *TokenTotals {
	if !c.state.Billing.RootUsageSeen || c.state.Billing.Meter.Totals == nil {
		return nil
	}
	cp := *c.state.Billing.Meter.Totals
	return &cp
}

func computeTurnTokenDeltaLocked(c *SessionCore, total *TokenTotals) *TokenTotals {
	if total == nil {
		return nil
	}
	if c.state.Billing.Meter.TurnLocal != nil {
		cp := *c.state.Billing.Meter.TurnLocal
		return &cp
	}
	if c.state.Billing.PreviousTurn == nil {
		return nil
	}
	base := *c.state.Billing.PreviousTurn
	if base.isZero() {
		cp := *total
		return &cp
	}
	if total.InputTokens >= base.InputTokens && total.OutputTokens >= base.OutputTokens {
		d := total.Subtract(base)
		return &d
	}
	return nil
}

func contextOnlyUsage(pair *[2]uint64) Usage {
	var u Usage
	if pair != nil && pair[0] > 0 && pair[1] > 0 {
		used, win := pair[0], pair[1]
		u.ContextUsedTokens = &used
		u.ContextWindowTokens = &win
	}
	return u
}

func enrichRootFailureLocked(c *SessionCore, kind *EventKind) {
	if kind.Type == EventError && kind.Failure == nil && strings.TrimSpace(kind.Message) != "" {
		fd := ParseFailure(kind.Message)
		kind.Failure = &fd
	}
	if kind.Type == EventTurnFinished && kind.Reason == StopError && kind.Failure == nil {
		reason := "runtime failed"
		if c.state.Lifecycle.LastError != nil && strings.TrimSpace(*c.state.Lifecycle.LastError) != "" {
			reason = *c.state.Lifecycle.LastError
		}
		fd := ParseFailure(reason)
		kind.Failure = &fd
	}
}

func decorateRootEnvelopeLocked(c *SessionCore, ev *Event, envelope *VoyageRecord) {
	switch ev.Kind.Type {
	case EventError:
		msg := ev.Kind.Message
		c.state.Lifecycle.LastError = &msg
	case EventTurnStarted:
		envelope.FrameType = turnStartFrameType(c.runtimeID)
		attachTraceInputID(c.state.Trace.InputID, envelope)
		c.state.Lifecycle.LastError = nil
	case EventTurnFinished:
		if ev.Kind.Reason == StopError {
			decorateTurnErrorOutcomeLocked(c, ev, envelope)
		}
	}
}

func turnStartFrameType(runtimeID string) string {
	switch runtimeID {
	case "claude", "qwen", "qoder":
		return "user_prompt"
	case "codex":
		return "turn/start"
	default:
		return "session/prompt"
	}
}

func attachTraceInputID(inputID string, envelope *VoyageRecord) {
	if inputID == "" || len(envelope.Events) == 0 {
		return
	}
	if evObj := decodeJSONObj(envelope.Events[0]); evObj != nil {
		evObj["requestId"] = mustJSON(inputID)
		envelope.Events[0] = mustJSON(evObj)
	}
}

func decorateTurnErrorOutcomeLocked(c *SessionCore, ev *Event, envelope *VoyageRecord) {
	for i, rawEv := range envelope.Events {
		evObj := decodeJSONObj(rawEv)
		k, ok := getStringField(evObj, "kind")
		if !ok || k != "turn_ended" {
			continue
		}
		outObj := decodeJSONObj(evObj["outcome"])
		if outObj == nil {
			outObj = jsonObj{}
		}
		reason := "runtime failed"
		if c.state.Lifecycle.LastError != nil {
			reason = *c.state.Lifecycle.LastError
		}
		fd := ParseFailure(reason)
		if ev.Kind.Failure != nil {
			fd = *ev.Kind.Failure
		}
		outObj["reason"] = mustJSON(reason)
		outObj["failure"] = mustJSON(string(fd.Class))
		outObj["failureDetail"] = mustJSON(fd)
		evObj["outcome"] = mustJSON(outObj)
		envelope.Events[i] = mustJSON(evObj)
		return
	}
}

func applyProcessExitEnvelopeLocked(c *SessionCore, ev *Event, envelope *VoyageRecord) {
	if ev.Kind.Type != EventSessionEnded || c.state.Lifecycle.ProcessExit == nil {
		return
	}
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

func filterUsageEnvelopeEvents(events []json.RawMessage) []json.RawMessage {
	filtered := events[:0]
	for _, e := range events {
		if !isUsageEvent(e) {
			filtered = append(filtered, e)
		}
	}
	return filtered
}

func recordEnvelopeLocked(c *SessionCore, frameToken uint64, ev *Event, envelope VoyageRecord) {
	if frameToken == 0 {
		c.recordLocked(envelope)
		return
	}
	frame, ok := c.state.Recording.Frames[frameToken]
	if ok && slices.Equal(frame.AgentPath, ev.AgentPath) {
		frame.Events = append(frame.Events, envelope.Events...)
		frame.NativeEvents = append(frame.NativeEvents, envelope.NativeEvents...)
		if ev.Kind.Type == EventTurnFinished || ev.Kind.Type == EventSessionEnded {
			c.flushFrameLocked(frameToken)
		}
		return
	}
	if ok && len(frame.NativeEvents) > 0 {
		c.flushFrameLocked(frameToken)
	}
	c.recordLocked(envelope)
}

func closeEndedSessionLocked(c *SessionCore) {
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
			hook(kind.Reason)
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

// Session is the narrow operational lifecycle handle for one coding-agent conversation.
type Session interface {
	ID() string
	RuntimeID() string
	Status() SessionStatus
	Events() <-chan Event
	EventsWithHistory() <-chan Event
	Wait(ctx context.Context) error
	Prompt(ctx context.Context, content []ContentBlock) error
	PromptWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error
	Steer(ctx context.Context, content []ContentBlock) error
	Abort(ctx context.Context) error
	RespondPermission(ctx context.Context, requestID string, decision PermissionDecision) error
	RespondInteraction(ctx context.Context, requestID string, decision InteractionDecision) error
	SetConfig(ctx context.Context, model *string, effort *string, permissionMode *PermissionMode) error
	Dispose(ctx context.Context)
	SignalDispose()
}

// SessionInspector exposes optional inspection, control, and queuing capabilities
// implemented by *CoreSession (and test/runtime wrappers) beyond the core Session contract.
type SessionInspector interface {
	Control(ctx context.Context, action ControlAction, arg, inputID, spanID string) (ControlOutcome, error)
	ControlWith(ctx context.Context, action ControlAction, arg, inputID, spanID string, opts TurnOptions) (ControlOutcome, error)
	Queue(ctx context.Context, content []ContentBlock) error
	QueueWith(ctx context.Context, content []ContentBlock, opts TurnOptions) error
	AnswerQuestion(ctx context.Context, requestID string, answer UserQuestionAnswer) error
	Usage() *TokenTotals
	Records() []VoyageRecord
	SubscribeRecords(after *uint64) <-chan VoyageRecord
	ResumeID() *string
	ProcessGroupID() *uint32
	ReadSubagent(ctx context.Context, threadID string, turnID *string) (SubagentSnapshot, error)
	SwarmSnapshot() *SwarmSnapshot
	ReadChildTranscript(conversationID string, limit int) []ChildTranscriptStep
	SessionTitle() *string
}

// InspectSession extracts the SessionInspector view from a Session handle.
func InspectSession(sess Session) (SessionInspector, bool) {
	if sess == nil {
		return nil, false
	}
	insp, ok := sess.(SessionInspector)
	return insp, ok
}

// Runtime is one agent backend (Claude Code, Codex, ACP, SDK, scripted, ...).
type Runtime interface {
	ID() string
	DisplayName() string
	Capabilities() Capabilities
	RefusedOptions() []RefusableOption
	Installation(ctx context.Context) Installation
	ProbesStartAgent() bool
	ListModels(ctx context.Context) ([]ModelInfo, error)
	Open(ctx context.Context, opts SessionOptions) (Session, error)
	AccountUsage(ctx context.Context) (AccountUsage, error)
}

// FindRuntime finds a runtime by exact ID or with/without an "acp:" prefix.
func FindRuntime(runtimes []Runtime, id string) Runtime {
	for _, r := range runtimes {
		if r.ID() == id {
			return r
		}
	}
	for _, r := range runtimes {
		if strings.TrimPrefix(r.ID(), "acp:") == id && strings.HasPrefix(r.ID(), "acp:") {
			return r
		}
		if strings.HasPrefix(id, "acp:") && strings.TrimPrefix(id, "acp:") == r.ID() {
			return r
		}
	}
	return nil
}

type (
	FailureClass  = sessionmodel.FailureClass
	FailureDetail = sessionmodel.FailureDetail
	FailureAction = sessionmodel.FailureAction
	FailureAdvice = sessionmodel.FailureAdvice
)

const (
	FailureAuth             = sessionmodel.FailureAuth
	FailureBilling          = sessionmodel.FailureBilling
	FailureQuota            = sessionmodel.FailureQuota
	FailureRateLimit        = sessionmodel.FailureRateLimit
	FailureOverloaded       = sessionmodel.FailureOverloaded
	FailureContextLength    = sessionmodel.FailureContextLength
	FailureModelUnavailable = sessionmodel.FailureModelUnavailable
	FailureTimeout          = sessionmodel.FailureTimeout
	FailureCancelled        = sessionmodel.FailureCancelled
	FailureNetwork          = sessionmodel.FailureNetwork
	FailureRuntimeExited    = sessionmodel.FailureRuntimeExited
	FailureUnknown          = sessionmodel.FailureUnknown

	AdviceRetryBackoff     = sessionmodel.AdviceRetryBackoff
	AdviceWaitUntilReset   = sessionmodel.AdviceWaitUntilReset
	AdviceReauthenticate   = sessionmodel.AdviceReauthenticate
	AdviceTopUpBilling     = sessionmodel.AdviceTopUpBilling
	AdviceCompactOrRecycle = sessionmodel.AdviceCompactOrRecycle
	AdviceSwitchModel      = sessionmodel.AdviceSwitchModel
	AdviceSwitchRuntime    = sessionmodel.AdviceSwitchRuntime
	AdviceAbort            = sessionmodel.AdviceAbort
)

// ParseFailure extracts a structured FailureDetail from raw error prose or JSON text.
func ParseFailure(reason string) FailureDetail {
	return sessionmodel.ParseFailure(reason)
}

// AdviceForFailure maps a structured FailureDetail to an orchestrator recovery policy.
func AdviceForFailure(detail FailureDetail) FailureAdvice {
	return sessionmodel.AdviceForFailure(detail)
}

// AbortGrace is the grace period before an unresponsive aborted subprocess is killed.
const AbortGrace = 10 * time.Second

// StrOf extracts a string property from a JSON object raw message.
func StrOf(raw json.RawMessage, key string) (string, bool) {
	return getStringField(decodeJSONObj(raw), key)
}

// FormatExitMessage formats a subprocess exit code and optional stderr tail.
func FormatExitMessage(label string, code *int, stderr string) string {
	var msg string
	if code != nil {
		msg = fmt.Sprintf("%s exited with status %d", label, *code)
	} else {
		msg = label + " exited"
	}
	AppendStderr(&msg, stderr)
	return msg
}

// AppendStderr appends trimmed stderr to msg if non-empty.
func AppendStderr(msg *string, stderr string) {
	trimmed := strings.TrimSpace(stderr)
	if trimmed != "" {
		*msg += ": " + trimmed
	}
}

// ParseStdoutJSON validates and returns one NDJSON line, logging malformed non-empty lines.
func ParseStdoutJSON(runtime, line string) (json.RawMessage, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil, false
	}
	raw := json.RawMessage(trimmed)
	if !json.Valid(raw) {
		slog.Warn("dropped malformed JSON stdout line", "runtime", runtime, "line_len", len(line))
		return nil, false
	}
	return raw, true
}

// RatioFromPercent converts [0.0, 100.0] to [0.0, 1.0] rounded to 6 decimal places.
func RatioFromPercent(percent float64) float64 {
	return math.Round(percent/100.0*1e6) / 1e6
}

// OpenSessionCore opens the optional voyage record file and initializes SessionCore.
func OpenSessionCore(runtimeID, sessionID string, opts *SessionOptions, model *string) (*SessionCore, error) {
	rf, err := OpenRecordFile(opts.RecordTo)
	if err != nil {
		return nil, err
	}
	recorder := StartRecorder(rf, runtimeID, sessionID, opts.Cwd, model)
	sc := NewSessionCore(runtimeID, sessionID, recorder)
	sc.SetSessionTraceID(opts.TraceID)
	return sc, nil
}

// ChildProcess wraps a LineChild, AbortWatchdog, and exit message latch.
type ChildProcess struct {
	mu       sync.Mutex
	child    *LineChild
	watchdog *AbortWatchdog
	exitMsg  *string
}

func NewChildProcess() *ChildProcess {
	return &ChildProcess{
		watchdog: NewAbortWatchdog(),
	}
}

func (p *ChildProcess) Attach(child *LineChild) {
	p.mu.Lock()
	if p.child == nil {
		p.child = child
	}
	p.mu.Unlock()
}

func (p *ChildProcess) PID() *uint32 {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return nil
	}
	pid := ch.PID()
	if pid == 0 {
		return nil
	}
	return &pid
}

func (p *ChildProcess) Require(label string) (*LineChild, error) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return nil, IoError(label + " is not running")
	}
	return ch, nil
}

func (p *ChildProcess) Status() (int, string, bool) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return 0, "", false
	}
	return ch.Status()
}

func (p *ChildProcess) StderrText() string {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch == nil {
		return ""
	}
	return ch.StderrText()
}

func (p *ChildProcess) OnTurnFinished() {
	p.watchdog.OnTurnFinished()
}

func (p *ChildProcess) ArmAbort(sc *SessionCore) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		p.watchdog.Arm(AbortGrace, sc, ch)
	}
}

func (p *ChildProcess) RecordExit(message string) {
	p.mu.Lock()
	msg := message
	p.exitMsg = &msg
	p.mu.Unlock()
}

func (p *ChildProcess) ExitMessage() (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.exitMsg == nil {
		return "", false
	}
	return *p.exitMsg, true
}

func (p *ChildProcess) FinishExit(sc *SessionCore, message string) {
	if sc != nil {
		code, sig, ok := p.Status()
		sc.ObserveExit(code, sig, ok)
		p.watchdog.FinishOnExit(sc, message)
	} else {
		p.watchdog.Wake()
	}
}

func (p *ChildProcess) KillChild(ctx context.Context) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		ch.Kill(ctx)
	}
}

func (p *ChildProcess) Dispose(ctx context.Context, sc *SessionCore) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		ch.Kill(ctx)
		if sc != nil {
			code, sig, ok := ch.Status()
			sc.ObserveExit(code, sig, ok)
		}
	}
	p.watchdog.Wake()
}

func (p *ChildProcess) SignalDispose(sc *SessionCore) {
	p.mu.Lock()
	ch := p.child
	p.mu.Unlock()
	if ch != nil {
		ch.SignalKill()
		if sc != nil {
			code, sig, ok := ch.Status()
			sc.ObserveExit(code, sig, ok)
		}
	}
	p.watchdog.Wake()
}

// PendingTable stores correlated pending permission or interaction requests.
type PendingTable[V any] struct {
	mu      sync.Mutex
	entries map[string]V
}

func NewPendingTable[V any]() *PendingTable[V] {
	return &PendingTable[V]{entries: make(map[string]V)}
}

func (t *PendingTable[V]) Insert(requestID string, entry V) {
	t.mu.Lock()
	t.entries[requestID] = entry
	t.mu.Unlock()
}

func (t *PendingTable[V]) Remove(requestID string) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.entries[requestID]
	if ok {
		delete(t.entries, requestID)
	}
	return v, ok
}

func (t *PendingTable[V]) Take(requestID, runtimeLabel string) (V, error) {
	v, ok := t.Remove(requestID)
	if !ok {
		var zero V
		return zero, Rejected(RejectionUnknownRequest, fmt.Sprintf("%s no longer waits on `%s`", runtimeLabel, requestID))
	}
	return v, nil
}

func (t *PendingTable[V]) WithLock(fn func(entries map[string]V) error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return fn(t.entries)
}

func (t *PendingTable[V]) Clear() {
	t.mu.Lock()
	clear(t.entries)
	t.mu.Unlock()
}

func (t *PendingTable[V]) DrainAll() map[string]V {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.entries
	t.entries = make(map[string]V)
	return out
}

func (t *PendingTable[V]) WithdrawPermission(requestID string, sc *SessionCore, agentPath func(V) []string, reason string) {
	if entry, ok := t.Remove(requestID); ok {
		msg := reason
		dec := Deny(&msg)
		sc.Emit(agentPath(entry), EventKind{
			Type:               EventPermissionResolved,
			RequestID:          requestID,
			PermissionDecision: &dec,
		})
	}
}
