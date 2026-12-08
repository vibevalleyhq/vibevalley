package domains

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
)

const streamFlushInterval = 150 * time.Millisecond

// LiveAttachment carries a local file or image attachment forwarded to a live OAR turn.
type LiveAttachment struct {
	Path     string
	MimeType string
}

// LiveSessionOpen carries resolved workspace options for opening a live OAR session.
type LiveSessionOpen struct {
	SessionID             string
	RuntimeID             string
	Cwd                   string
	Model                 *string
	Effort                *string
	PermissionMode        protocol.SessionPermissionMode
	BinPath               *string
	Env                   map[string]string
	Resume                *string
	AppendSystemPrompt    *string
	AdditionalDirectories []string
}

// LiveTurnRequest executes one user prompt turn on a persistent live OAR session.
type LiveTurnRequest struct {
	Open        LiveSessionOpen
	RunID       string
	Prompt      string
	Attachments []LiveAttachment
}

// LiveTurnSink receives incremental streaming events from a live OAR session turn.
type LiveTurnSink struct {
	OnThinkingDelta      func(delta string)
	OnTextDelta          func(delta string)
	OnToolCallStart      func(callID, name string, input json.RawMessage)
	OnToolCallEnd        func(callID, name string, ok bool, output string)
	OnPermissionRequest  func(req protocol.SessionPermissionRequest)
	OnInteractionRequest func(req protocol.SessionInteractionRequest)
	OnPlanProposed       func(requestID, plan string)
	OnContextCompacted   func(summary string)
	OnSubagentActivity   func(threadID, agentName, status, detail string)
	OnUsage              func(tokens protocol.EventTokens)
	OnError              func(message string)
	OnTurnFinished       func(outcome protocol.Outcome, reason string)
}

// LiveRuntimePort decouples AgentService (internal/server/domains) from runtimebridge
// (internal/server/runtimebridge), avoiding circular imports while wiring real OAR
// runtimes (agy / antigravity ACP v2, claude, codex, opencode, vivian, etc.).
type LiveRuntimePort interface {
	NormalizeRuntimeID(id string) string
	ProbeRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings, includeModels bool) (protocol.RuntimeInfo, bool)
	ProbeAllRuntimes(ctx context.Context, settings map[string]protocol.RuntimeSettings) map[string]protocol.RuntimeInfo
	OpenSession(ctx context.Context, req LiveSessionOpen) error
	SendTurn(ctx context.Context, req LiveTurnRequest, sink LiveTurnSink) error
	StopSession(ctx context.Context, sessionID string) error
	CloseSession(ctx context.Context, sessionID string) error
	RespondPermission(ctx context.Context, sessionID, requestID string, decision protocol.SessionPermissionDecision, message *string) error
	RespondInteraction(ctx context.Context, sessionID, requestID string, optionID *string, optionIDs []string, text *string, cancelled bool) error
	SetConfig(ctx context.Context, sessionID string, model, effort *string, mode *protocol.SessionPermissionMode) error
	CompactSession(ctx context.Context, sessionID string) (string, error)
	ReadChildTranscript(sessionID, conversationID string, limit int) []protocol.SessionChildStep
}

// NormalizeRuntimeAlias canonicalizes CLI aliases such as "agy" and "acp:antigravity"
// to VibeValley's wire runtime ID ("antigravity").
func NormalizeRuntimeAlias(id string) string {
	trimmed := strings.TrimSpace(id)
	lower := strings.ToLower(trimmed)
	lower = strings.TrimPrefix(lower, "acp:")
	switch lower {
	case "agy", "antigravity":
		return "antigravity"
	default:
		return strings.TrimPrefix(trimmed, "acp:")
	}
}

type sessionStreamWriter struct {
	agent     *AgentService
	sessionID string
	runID     string

	flushMu        sync.Mutex // serializes SQLite upserts so coalesced flushes never reorder events
	onBatchWritten func()     // optional test hook counting UpsertEventsBatch writes

	mu             sync.Mutex
	nextSeq        int64
	thinkingSeq    int64
	thinkingRev    int64
	thinkingBuf    strings.Builder
	thinkingDirty  bool
	textSeq        int64
	textRev        int64
	textBuf        strings.Builder
	textDirty      bool
	flushTimer     *time.Timer
	flushScheduled bool
	toolSeqByCall  map[string]int64
	finished       bool
	lastError      string
}

func newSessionStreamWriter(a *AgentService, sessionID, runID string, startSeq int64) *sessionStreamWriter {
	return &sessionStreamWriter{
		agent:         a,
		sessionID:     sessionID,
		runID:         runID,
		nextSeq:       startSeq,
		toolSeqByCall: make(map[string]int64),
	}
}

func (w *sessionStreamWriter) sink() LiveTurnSink {
	return LiveTurnSink{
		OnThinkingDelta:      w.onThinkingDelta,
		OnTextDelta:          w.onTextDelta,
		OnToolCallStart:      w.onToolCallStart,
		OnToolCallEnd:        w.onToolCallEnd,
		OnPermissionRequest:  w.onPermissionRequest,
		OnInteractionRequest: w.onInteractionRequest,
		OnPlanProposed:       w.onPlanProposed,
		OnContextCompacted:   w.onContextCompacted,
		OnSubagentActivity:   w.onSubagentActivity,
		OnUsage:              w.onUsage,
		OnError:              w.onError,
		OnTurnFinished:       w.onTurnFinished,
	}
}

func (w *sessionStreamWriter) upsert(ev protocol.SessionEvent) {
	w.upsertBatch([]protocol.SessionEvent{ev})
}

func (w *sessionStreamWriter) upsertBatch(events []protocol.SessionEvent) {
	if len(events) == 0 {
		return
	}
	ctx := context.Background()
	if err := w.agent.store.SQL.Session.UpsertEventsBatch(ctx, []storesql.SessionEventBatch{{
		SessionID: w.sessionID,
		Events:    events,
	}}); err != nil {
		slog.Warn("agent.session.upsert_event_failed", "session_id", w.sessionID, "count", len(events), "err", err)
	} else if w.onBatchWritten != nil {
		w.onBatchWritten()
	}
}

func (w *sessionStreamWriter) takeDirtyStreamEventsLocked() []protocol.SessionEvent {
	var events []protocol.SessionEvent
	now := w.agent.store.NowMS()
	if w.thinkingDirty && w.thinkingSeq > 0 {
		ev := protocol.NewSessionEvent(w.thinkingSeq, w.thinkingRev, now, protocol.SessionEventTypeAssistantThinking, w.thinkingBuf.String())
		run := w.runID
		ev.Run = &run
		events = append(events, ev)
		w.thinkingDirty = false
	}
	if w.textDirty && w.textSeq > 0 {
		ev := protocol.NewSessionEvent(w.textSeq, w.textRev, now, protocol.SessionEventTypeAssistantMessage, w.textBuf.String())
		run := w.runID
		ev.Run = &run
		events = append(events, ev)
		w.textDirty = false
	}
	return events
}

func (w *sessionStreamWriter) scheduleFlushLocked() {
	if w.flushScheduled || w.finished {
		return
	}
	w.flushScheduled = true
	w.flushTimer = time.AfterFunc(streamFlushInterval, func() {
		w.flushPending(true)
	})
}

func (w *sessionStreamWriter) flushPending(markDirty bool) {
	w.flushMu.Lock()
	defer w.flushMu.Unlock()

	w.mu.Lock()
	w.flushScheduled = false
	if w.flushTimer != nil {
		w.flushTimer.Stop()
		w.flushTimer = nil
	}
	events := w.takeDirtyStreamEventsLocked()
	w.mu.Unlock()

	if len(events) == 0 {
		return
	}
	w.upsertBatch(events)
	if markDirty && w.agent.store.Feed != nil {
		w.agent.store.Feed.MarkDirty(protocol.SliceMaskSessions)
	}
}

func (w *sessionStreamWriter) setWorkingAction(action protocol.SessionAction, summary string) {
	ctx := context.Background()
	s, err := w.agent.store.SQL.Session.Get(ctx, w.sessionID)
	if err != nil || s == nil {
		return
	}
	if s.Phase.Tag == protocol.PhaseKindClosed {
		return
	}
	s.Phase = protocol.NewPhaseWorking(w.agent.store.NowMS(), action, summary)
	_ = w.agent.store.SQL.Session.Put(ctx, s, false)
	w.agent.PublishSessions(ctx)
}

func (w *sessionStreamWriter) onThinkingDelta(delta string) {
	if delta == "" {
		return
	}
	w.mu.Lock()
	if w.finished {
		w.mu.Unlock()
		return
	}
	if w.thinkingSeq == 0 {
		w.nextSeq++
		w.thinkingSeq = w.nextSeq
		w.thinkingRev = 1
	} else {
		w.thinkingRev++
	}
	w.thinkingBuf.WriteString(delta)
	w.thinkingDirty = true
	isFirst := w.thinkingRev == 1
	if !isFirst {
		w.scheduleFlushLocked()
	}
	w.mu.Unlock()

	if isFirst {
		w.flushPending(false)
		w.setWorkingAction(protocol.SessionActionThinking, "thinking")
	}
}

func (w *sessionStreamWriter) onTextDelta(delta string) {
	if delta == "" {
		return
	}
	w.mu.Lock()
	if w.finished {
		w.mu.Unlock()
		return
	}
	if w.textSeq == 0 {
		w.nextSeq++
		w.textSeq = w.nextSeq
		w.textRev = 1
	} else {
		w.textRev++
	}
	w.textBuf.WriteString(delta)
	w.textDirty = true
	isFirst := w.textRev == 1
	if !isFirst {
		w.scheduleFlushLocked()
	}
	w.mu.Unlock()

	if isFirst {
		w.flushPending(false)
		w.setWorkingAction(protocol.SessionActionSpeakingText, "responding")
	}
}

func (w *sessionStreamWriter) onToolCallStart(callID, name string, input json.RawMessage) {
	w.flushMu.Lock()
	w.mu.Lock()
	pending := w.takeDirtyStreamEventsLocked()
	// Reset text/thinking streams so subsequent prose after a tool call opens a new block.
	w.thinkingSeq = 0
	w.thinkingRev = 0
	w.thinkingBuf.Reset()
	w.textSeq = 0
	w.textRev = 0
	w.textBuf.Reset()

	w.nextSeq++
	seq := w.nextSeq
	if callID != "" {
		w.toolSeqByCall[callID] = seq
	}
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeToolCall, name)
	run := w.runID
	ev.Run = &run
	toolName := name
	ev.Tool = &toolName
	if len(input) > 0 {
		inStr := string(input)
		ev.Input = &inStr
	}
	w.mu.Unlock()

	w.upsertBatch(append(pending, ev))
	w.flushMu.Unlock()
	w.setWorkingAction(protocol.SessionActionRunCommand, name)
}

func (w *sessionStreamWriter) onToolCallEnd(callID, name string, ok bool, output string) {
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	callSeq, hasCall := w.toolSeqByCall[callID]
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeToolResult, name)
	run := w.runID
	ev.Run = &run
	if hasCall {
		c := callSeq
		ev.Call = &c
	}
	if name != "" {
		t := name
		ev.Tool = &t
	}
	okVal := ok
	ev.Ok = &okVal
	if output != "" {
		out := output
		ev.Output = &out
	}
	w.mu.Unlock()

	w.upsert(ev)
	w.agent.PublishSessions(context.Background())
}

func (w *sessionStreamWriter) onSubagentActivity(threadID, agentName, status, detail string) {
	label := strings.TrimSpace(agentName)
	if label == "" {
		label = strings.TrimSpace(threadID)
	}
	if label == "" {
		label = "subagent"
	}
	text := label + ": " + status
	if d := strings.TrimSpace(detail); d != "" {
		text += " — " + d
	}
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeHookNotice, text)
	run := w.runID
	ev.Run = &run
	w.mu.Unlock()
	w.upsert(ev)
	w.agent.PublishSessions(context.Background())
}

func (w *sessionStreamWriter) onPermissionRequest(req protocol.SessionPermissionRequest) {
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypePermissionRequest, req.Summary)
	run := w.runID
	ev.Run = &run
	cp := req
	ev.Permission = &cp
	w.mu.Unlock()

	w.upsert(ev)
	w.setWorkingAction(protocol.SessionActionWait, req.Summary)
}

func (w *sessionStreamWriter) onInteractionRequest(req protocol.SessionInteractionRequest) {
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeInteractionRequest, req.Question)
	run := w.runID
	ev.Run = &run
	cp := req
	ev.Interaction = &cp
	w.mu.Unlock()

	w.upsert(ev)
	w.setWorkingAction(protocol.SessionActionWait, req.Question)
}

func (w *sessionStreamWriter) onPlanProposed(requestID, plan string) {
	p := plan
	w.onPermissionRequest(protocol.SessionPermissionRequest{
		RequestId: requestID,
		Tool:      "plan",
		Summary:   "Proposed plan awaiting approval",
		Plan:      &p,
	})
}

func (w *sessionStreamWriter) onContextCompacted(summary string) {
	if strings.TrimSpace(summary) == "" {
		summary = "compacted session history"
	}
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeContextCompacted, summary)
	run := w.runID
	ev.Run = &run
	w.mu.Unlock()

	w.upsert(ev)
	w.agent.PublishSessions(context.Background())
}

func (w *sessionStreamWriter) onUsage(tokens protocol.EventTokens) {
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeLlmUsage, "")
	run := w.runID
	ev.Run = &run
	tokCopy := tokens
	ev.Tokens = &tokCopy
	w.mu.Unlock()

	w.upsert(ev)
}

func (w *sessionStreamWriter) onError(message string) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "runtime error"
	}
	w.mu.Lock()
	w.lastError = msg
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeRunError, msg)
	run := w.runID
	ev.Run = &run
	w.mu.Unlock()

	w.upsert(ev)
	w.agent.PublishSessions(context.Background())
}

func (w *sessionStreamWriter) onTurnFinished(outcome protocol.Outcome, reason string) {
	w.flushMu.Lock()
	w.mu.Lock()
	if w.finished {
		w.mu.Unlock()
		w.flushMu.Unlock()
		return
	}
	w.finished = true
	w.flushScheduled = false
	if w.flushTimer != nil {
		w.flushTimer.Stop()
		w.flushTimer = nil
	}
	pending := w.takeDirtyStreamEventsLocked()
	w.nextSeq++
	seq := w.nextSeq
	summary := strings.TrimSpace(w.textBuf.String())
	if summary == "" && w.lastError != "" {
		summary = w.lastError
	}
	if summary == "" {
		summary = reason
	}
	ev := protocol.NewSessionEvent(seq, 1, w.agent.store.NowMS(), protocol.SessionEventTypeRunEnd, string(outcome))
	run := w.runID
	ev.Run = &run
	outVal := outcome
	ev.Outcome = &outVal
	w.mu.Unlock()

	w.upsertBatch(append(pending, ev))
	w.flushMu.Unlock()

	ctx := context.Background()
	s, err := w.agent.store.SQL.Session.Get(ctx, w.sessionID)
	if err == nil && s != nil && s.Phase.Tag != protocol.PhaseKindClosed {
		s.Phase = protocol.NewPhaseResting()
		s.LastRun = &protocol.LastRun{
			Outcome: outcome,
			Summary: summary,
			At:      w.agent.store.NowMS(),
		}
		_ = w.agent.store.SQL.Session.Put(ctx, s, false)
	}
	w.agent.PublishSessions(ctx)
}
