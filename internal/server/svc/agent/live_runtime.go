package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const streamFlushInterval = 2500 * time.Millisecond

// LiveAttachment carries a local file or image attachment forwarded to a live OAR turn.
type LiveAttachment struct {
	Path     string
	MimeType string
}

// LiveSessionOpen carries resolved workspace options for opening a live OAR session.
type LiveSessionOpen struct {
	SessionID             string
	MachineID             string
	RuntimeID             string
	Cwd                   string
	Model                 *string
	Effort                *string
	PermissionMode        protocol.SessionPermissionMode
	UserQuestions         *bool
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
	OnResumeID           func(resumeID *string)
	OnSessionTitle       func(title string)
	OnThinkingDelta      func(delta string)
	OnTextDelta          func(delta string)
	OnToolCallStart      func(callID, name string, input json.RawMessage)
	OnToolCallEnd        func(callID, name string, ok bool, output string)
	OnPermissionRequest  func(req protocol.SessionPermissionRequest)
	OnInteractionRequest func(req protocol.SessionInteractionRequest)
	OnPlanProposed       func(requestID, plan string)
	OnContextCompacted   func(summary string)
	OnSubagentActivity   func(act sessionmodel.SubagentActivity)
	OnUsage              func(tokens protocol.EventTokens)
	OnError              func(message string)
	OnTurnFinished       func(outcome protocol.Outcome, reason string)
}

// LiveRuntime holds typed runtime bridge callbacks wired by internal/server from
// runtimebridge.Bridge (or lightweight closures in unit tests), avoiding circular imports
// between svc/agent and runtimebridge without a 25-method single-implementation interface.
type LiveRuntime struct {
	NormalizeRuntimeID  func(id string) string
	ProbeRuntime        func(ctx context.Context, id string, settings protocol.RuntimeSettings, includeModels bool) (protocol.RuntimeInfo, bool)
	ProbeAllRuntimes    func(ctx context.Context, settings map[string]protocol.RuntimeSettings) map[string]protocol.RuntimeInfo
	OpenSession         func(ctx context.Context, req LiveSessionOpen) error
	HasActiveTurn       func(sessionID string) bool
	SendTurn            func(ctx context.Context, req LiveTurnRequest, sink LiveTurnSink) error
	SteerSession        func(ctx context.Context, sessionID, text string) (bool, error)
	StopSession         func(ctx context.Context, sessionID string) error
	CloseSession        func(ctx context.Context, sessionID string) error
	RespondPermission   func(ctx context.Context, sessionID, requestID string, decision protocol.SessionPermissionDecision, message *string) error
	RespondInteraction  func(ctx context.Context, sessionID, requestID string, cancelled bool, answers map[string]protocol.SessionQuestionItemAnswer) error
	SetConfig           func(ctx context.Context, sessionID string, model, effort *string, mode *protocol.SessionPermissionMode, userQuestions *bool) error
	CompactSession      func(ctx context.Context, sessionID string) (string, error)
	ReadChildTranscript func(sessionID, conversationID string, limit int) []protocol.SessionChildStep
	InstallRuntime      func(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeInstallResult
	UpgradeRuntime      func(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeUpgradeResult
	AuthLoginRuntime    func(ctx context.Context, req protocol.RuntimeAuthLoginInput, settings protocol.RuntimeSettings, onSettled func(normID string, loggedIn bool)) protocol.RuntimeAuthLoginResult
	AuthLogoutRuntime   func(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeAuthLogoutResult
	SetCrewHooks        func(onCrewChange func(sessionID string), onIdleReport func(sessionID string, reports []sessionmodel.SubagentReport))
	CrewMcpToolDefs     func() []oarmcp.ToolDef
	CallCrewMcpTool     func(ctx context.Context, sessionID, fallbackCwd, toolName string, args json.RawMessage) (oarmcp.ToolCallResult, *oarmcp.RpcError)
	CrewSnapshot        func(sessionID string) *protocol.SessionCrewSnapshot
	CrewSend            func(ctx context.Context, sessionID, memberID, message string, mode *sessionmodel.CrewDeliveryMode) (protocol.SessionCrewSendResult, error)
	CrewStop            func(ctx context.Context, sessionID, memberID string, closeMember bool) (protocol.SessionCrewStopResult, error)
	ExecMachine         func(ctx context.Context, machineID string, req protocol.MachineExecInput) (protocol.MachineExecResult, *protocol.ApiError)
	BumpCredentialGen   func() uint64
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
	case "pi", "pi-agent", "pi-coding-agent":
		return "pi"
	case "dsh", "deepseek", "deepseek-harness":
		return "dsh"
	default:
		return strings.TrimPrefix(trimmed, "acp:")
	}
}

type sessionStreamWriter struct {
	agent     *Service
	sessionID string
	runID     string

	flushMu        sync.Mutex // serializes SQLite upserts so coalesced flushes never reorder events
	onBatchWritten func()     // optional test hook counting UpsertEventsBatch writes
	onPermNotify   func(protocol.SessionPermissionRequest)

	mu                sync.Mutex
	nextSeq           int64
	thinkingSeq       int64
	thinkingRev       int64
	thinkingBuf       strings.Builder
	thinkingDirty     bool
	textSeq           int64
	textRev           int64
	textBuf           strings.Builder
	textDirty         bool
	flushTimer        *time.Timer
	flushScheduled    bool
	toolSeqByCall     map[string]int64
	lastWorkingTextAt time.Time
	finished          bool
	lastError         string
}

func newSessionStreamWriter(a *Service, sessionID, runID string, startSeq int64) *sessionStreamWriter {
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
		OnResumeID:           w.onResumeID,
		OnSessionTitle:       w.onSessionTitle,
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

func (w *sessionStreamWriter) onResumeID(resumeID *string) {
	ctx := context.Background()
	var normalized *string
	if resumeID != nil {
		if trimmed := strings.TrimSpace(*resumeID); trimmed != "" {
			normalized = &trimmed
		}
	}
	extra, err := w.agent.sessionRepo.RuntimeRef(ctx, w.sessionID)
	if err != nil {
		slog.Warn("agent.session.read_extra_failed", "session_id", w.sessionID, "err", err)
		return
	}
	var prev *string
	var run *string
	if extra != nil {
		prev = extra.AgentSession
		run = extra.Run
	}
	if optStringEqual(prev, normalized) {
		return
	}
	if err := w.agent.sessionRepo.SaveRuntimeRef(ctx, w.sessionID, store.SessionRuntimeRef{
		AgentSession: normalized,
		Run:          run,
	}); err != nil {
		slog.Warn("agent.session.put_extra_failed", "session_id", w.sessionID, "err", err)
	}
}

func (w *sessionStreamWriter) onSessionTitle(title string) {
	w.agent.updateSessionTitleFromRuntime(context.Background(), w.sessionID, title)
}

func optStringEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (w *sessionStreamWriter) upsert(ev protocol.SessionEvent) {
	w.upsertBatch([]protocol.SessionEvent{ev})
}

func (w *sessionStreamWriter) upsertBatch(events []protocol.SessionEvent) {
	if len(events) == 0 {
		return
	}
	ctx := context.Background()
	if err := w.agent.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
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
	now := w.agent.nowMS()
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
	_ = markDirty
}

func (w *sessionStreamWriter) setWorkingAction(action protocol.SessionAction, summary string) {
	ctx := context.Background()
	s, err := w.agent.sessionRepo.Get(ctx, w.sessionID)
	if err != nil || s == nil {
		return
	}
	if s.Phase.Tag == protocol.PhaseKindClosed {
		return
	}
	since := w.agent.nowMS()
	if s.Phase.Tag == protocol.PhaseKindWorking && s.Phase.Working != nil && s.Phase.Working.Since > 0 {
		since = s.Phase.Working.Since
	}
	s.Phase = protocol.NewPhaseWorking(since, action, summary)
	_ = w.agent.sessionRepo.Put(ctx, s, false)
	if w.agent.feed != nil {
		w.agent.feed.MarkDirty(protocol.SliceMaskSessions)
	} else {
		w.agent.notifySlices(ctx, protocol.SliceMaskSessions)
	}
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
	liveEv := protocol.NewSessionEvent(w.thinkingSeq, w.thinkingRev, w.agent.nowMS(), protocol.SessionEventTypeAssistantThinking, w.thinkingBuf.String())
	run := w.runID
	liveEv.Run = &run
	w.scheduleFlushLocked()
	w.mu.Unlock()

	w.agent.updateLiveStreamEvent(w.sessionID, liveEv)
	if isFirst {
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
	nowWall := time.Now()
	updateWorking := w.textRev == 1 || nowWall.Sub(w.lastWorkingTextAt) >= 1200*time.Millisecond
	var preview string
	if updateWorking {
		w.lastWorkingTextAt = nowWall
		preview = liveWorkingPreview(w.textBuf.String(), 96)
	}
	liveEv := protocol.NewSessionEvent(w.textSeq, w.textRev, w.agent.nowMS(), protocol.SessionEventTypeAssistantMessage, w.textBuf.String())
	run := w.runID
	liveEv.Run = &run
	w.scheduleFlushLocked()
	w.mu.Unlock()

	w.agent.updateLiveStreamEvent(w.sessionID, liveEv)
	if updateWorking {
		if preview == "" {
			preview = "responding"
		}
		w.setWorkingAction(protocol.SessionActionSpeakingText, preview)
	}
}

// OAR uses PascalCase action names. The same wire action drives both the
// persisted tool call and the live session's current activity.
func liveToolAction(name string, input json.RawMessage) protocol.ToolAction {
	switch oarcore.ClassifyToolAction(name, input) {
	case oarcore.ToolActionRunCommand:
		return protocol.ToolActionRunCommand
	case oarcore.ToolActionReadFile:
		return protocol.ToolActionReadFile
	case oarcore.ToolActionEditFile:
		return protocol.ToolActionEditFile
	case oarcore.ToolActionSearch:
		return protocol.ToolActionSearch
	case oarcore.ToolActionWeb:
		return protocol.ToolActionWeb
	case oarcore.ToolActionMcp:
		return protocol.ToolActionMcp
	case oarcore.ToolActionWait:
		return protocol.ToolActionWait
	default:
		return protocol.ToolActionOther
	}
}

func (w *sessionStreamWriter) onToolCallStart(callID, name string, input json.RawMessage) {
	action := liveToolAction(name, input)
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
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeToolCall, name)
	ev.Action = &action
	run := w.runID
	ev.Run = &run
	toolName := name
	ev.Tool = &toolName
	inStr := ""
	if len(input) > 0 {
		inStr = string(input)
		ev.Input = &inStr
	}
	ev.ToolMeta = sessionmodel.ExtractToolMeta(name, string(action), "", inStr, "", nil)
	w.mu.Unlock()

	w.upsertBatch(append(pending, ev))
	w.agent.clearLiveStream(w.sessionID)
	w.flushMu.Unlock()
	w.agent.notifySessionEvent(w.sessionID)
	w.setWorkingAction(action.SessionAction(), liveToolWorkingLabel(name, ev.ToolMeta))
}

func (w *sessionStreamWriter) onToolCallEnd(callID, name string, ok bool, output string) {
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	callSeq, hasCall := w.toolSeqByCall[callID]
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeToolResult, name)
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
	w.agent.notifySessionEvent(w.sessionID)
	w.agent.notifySlices(context.Background(), protocol.SliceMaskSessions)
}

func (w *sessionStreamWriter) onSubagentActivity(act sessionmodel.SubagentActivity) {
	cp := act
	summary := cp.Summary()
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeSubagentActivity, summary)
	run := w.runID
	ev.Run = &run
	ev.SubagentActivity = &cp
	if cp.ThreadID != "" {
		tid := cp.ThreadID
		ev.ThreadId = &tid
	}
	w.mu.Unlock()
	w.upsert(ev)
	w.agent.notifySessionEvent(w.sessionID)
	w.agent.notifySlices(context.Background(), protocol.SliceMaskSessions)
}

func (w *sessionStreamWriter) onPermissionRequest(req protocol.SessionPermissionRequest) {
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypePermissionRequest, req.Summary)
	run := w.runID
	ev.Run = &run
	cp := req
	ev.Permission = &cp
	w.mu.Unlock()

	w.upsert(ev)
	w.agent.notifySessionEvent(w.sessionID)
	w.setWorkingAction(protocol.SessionActionWait, req.Summary)
	if w.onPermNotify != nil {
		w.onPermNotify(req)
	}
}

func (w *sessionStreamWriter) onInteractionRequest(req protocol.SessionInteractionRequest) {
	summary := "awaiting user input"
	if len(req.Questions) > 0 && strings.TrimSpace(req.Questions[0].Question) != "" {
		summary = strings.TrimSpace(req.Questions[0].Question)
	}
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeInteractionRequest, summary)
	run := w.runID
	ev.Run = &run
	cp := req
	ev.Interaction = &cp
	w.mu.Unlock()

	w.upsert(ev)
	w.agent.notifySessionEvent(w.sessionID)
	w.setWorkingAction(protocol.SessionActionWait, summary)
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
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeContextCompacted, summary)
	run := w.runID
	ev.Run = &run
	w.mu.Unlock()

	w.upsert(ev)
	w.agent.notifySessionEvent(w.sessionID)
	w.agent.notifySlices(context.Background(), protocol.SliceMaskSessions)
}

func (w *sessionStreamWriter) onUsage(tokens protocol.EventTokens) {
	w.mu.Lock()
	w.nextSeq++
	seq := w.nextSeq
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeLlmUsage, "")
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
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeRunError, msg)
	run := w.runID
	ev.Run = &run
	w.mu.Unlock()

	w.upsert(ev)
	w.agent.notifySessionEvent(w.sessionID)
	w.agent.notifySlices(context.Background(), protocol.SliceMaskSessions)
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
	ev := protocol.NewSessionEvent(seq, 1, w.agent.nowMS(), protocol.SessionEventTypeRunEnd, string(outcome))
	run := w.runID
	ev.Run = &run
	outVal := outcome
	ev.Outcome = &outVal
	w.mu.Unlock()

	w.upsertBatch(append(pending, ev))
	w.agent.clearLiveStream(w.sessionID)
	w.flushMu.Unlock()

	ctx := context.Background()
	s, err := w.agent.sessionRepo.Get(ctx, w.sessionID)
	if err == nil && s != nil && s.Phase.Tag != protocol.PhaseKindClosed {
		s.Phase = protocol.NewPhaseResting()
		s.LastRun = &protocol.LastRun{
			Outcome: outcome,
			Summary: summary,
			At:      w.agent.nowMS(),
		}
		_ = w.agent.sessionRepo.Put(ctx, s, false)
	}
	w.agent.notifySessionEvent(w.sessionID)
	w.agent.notifySlices(ctx, protocol.SliceMaskSessions)
}

func (a *Service) reconcileSessionsOnBoot(ctx context.Context) {
	if a.sessionRepo == nil {
		return
	}
	sessions, err := a.sessionRepo.All(ctx)
	if err != nil {
		return
	}
	configs, _ := a.sessionRepo.Configs(ctx)
	for i := range sessions {
		s := sessions[i]
		changed := false
		// Any session still marked Working when the server boots has no live runtime process.
		if s.Phase.Tag == protocol.PhaseKindWorking {
			s.Phase = protocol.NewPhaseResting()
			changed = true
		}
		// Backfill default-named user workspace sessions from their first user message.
		cfg := configs[s.Id]
		hasExplicitTitle := cfg.Title != nil && strings.TrimSpace(*cfg.Title) != ""
		if s.Controller == protocol.SessionControllerUser && !hasExplicitTitle && isDefaultSessionName(s.Name, s.Runtime) {
			if evs, evErr := a.sessionRepo.ListEventsAfter(ctx, s.Id, "", 0, 20); evErr == nil {
				for _, ev := range evs {
					if ev.Type == protocol.SessionEventTypeUserMessage {
						if derived := deriveSessionTitleFromPrompt(ev.Text); derived != "" {
							s.Name = derived
							changed = true
							break
						}
					}
				}
			}
		}
		if changed {
			_ = a.sessionRepo.Put(ctx, &s, false)
		}
	}
}

func isDefaultSessionName(name, runtimeID string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return true
	}
	normRT := NormalizeRuntimeAlias(runtimeID)
	if strings.EqualFold(trimmed, strings.TrimSpace(runtimeID)) || (normRT != "" && strings.EqualFold(trimmed, normRT)) {
		return true
	}
	return strings.EqualFold(trimmed, "antigravity") || strings.EqualFold(trimmed, "agy")
}

func normalizeSessionTitle(raw string) string {
	for line := range strings.SplitSeq(raw, "\n") {
		collapsed := strings.Join(strings.Fields(strings.TrimSpace(line)), " ")
		if collapsed == "" {
			continue
		}
		const maxRunes = 48
		runes := []rune(collapsed)
		if len(runes) > maxRunes {
			return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
		}
		return collapsed
	}
	return ""
}

func deriveSessionTitleFromPrompt(prompt string) string {
	return normalizeSessionTitle(prompt)
}

func (a *Service) updateSessionTitleFromRuntime(ctx context.Context, sessionID, rawTitle string) {
	clean := normalizeSessionTitle(rawTitle)
	if clean == "" || a.sessionRepo == nil {
		return
	}
	s, err := a.sessionRepo.Get(ctx, sessionID)
	if err != nil || s == nil || s.Phase.Tag == protocol.PhaseKindClosed {
		return
	}
	cfg, _ := a.sessionRepo.Config(ctx, sessionID)
	nextCfg := store.SessionConfig{}
	if cfg != nil {
		nextCfg = *cfg
	}
	titleChanged := nextCfg.Title == nil || *nextCfg.Title != clean
	nameChanged := s.Name != clean
	if !titleChanged && !nameChanged {
		return
	}
	if titleChanged {
		tCopy := clean
		nextCfg.Title = &tCopy
		_ = a.sessionRepo.PutConfig(ctx, sessionID, nextCfg)
	}
	if nameChanged {
		s.Name = clean
		_ = a.sessionRepo.Put(ctx, s, false)
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
}

func (a *Service) resolveLiveAttachments(ctx context.Context, ids []string) []LiveAttachment {
	if len(ids) == 0 || a.storageRepo == nil || a.storage == nil {
		return nil
	}
	cacheDir := filepath.Join(os.TempDir(), "vibevalley-turn-attachments")
	if a.home != "" {
		cacheDir = filepath.Join(a.home, "turn-attachments")
	}
	_ = os.MkdirAll(cacheDir, 0o755)
	out := make([]LiveAttachment, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		att, err := a.storageRepo.FindAttachment(ctx, id)
		if err != nil || att == nil {
			continue
		}
		data, _, ok, err := a.storage.Get(ctx, storage.AttachmentKey(id))
		if err != nil || !ok || len(data) == 0 {
			continue
		}
		ext := filepath.Ext(att.Name)
		dst := filepath.Join(cacheDir, id+ext)
		if _, statErr := os.Stat(dst); statErr != nil {
			if writeErr := os.WriteFile(dst, data, 0o600); writeErr != nil {
				continue
			}
		}
		out = append(out, LiveAttachment{Path: dst, MimeType: att.Type})
	}
	return out
}

// liveStreamRegistry holds in-flight assistant thinking/text streaming events in memory
// so high-frequency token deltas are visible immediately via SessionEventList and push-wake
// notifications without amplifying SQLite WAL writes every 150ms. Durable SQLite writes
// happen on block/tool/permission/turn boundaries and periodic safety checkpoints.
type liveStreamRegistry struct {
	mu       sync.RWMutex
	sessions map[string]*liveSessionStream
}

type liveSessionStream struct {
	thinking *protocol.SessionEvent
	text     *protocol.SessionEvent
}

func (a *Service) updateLiveStreamEvent(sessionID string, ev protocol.SessionEvent) {
	if a == nil || sessionID == "" {
		return
	}
	cp := ev
	a.liveStreams.mu.Lock()
	if a.liveStreams.sessions == nil {
		a.liveStreams.sessions = make(map[string]*liveSessionStream)
	}
	entry := a.liveStreams.sessions[sessionID]
	if entry == nil {
		entry = &liveSessionStream{}
		a.liveStreams.sessions[sessionID] = entry
	}
	switch ev.Type {
	case protocol.SessionEventTypeAssistantThinking:
		entry.thinking = &cp
	case protocol.SessionEventTypeAssistantMessage:
		entry.text = &cp
	}
	a.liveStreams.mu.Unlock()

	a.notifySessionEvent(sessionID)
}

func (a *Service) clearLiveStream(sessionID string) {
	if a == nil || sessionID == "" {
		return
	}
	a.liveStreams.mu.Lock()
	delete(a.liveStreams.sessions, sessionID)
	a.liveStreams.mu.Unlock()
}

func (a *Service) notifySessionEvent(sessionID string) {
	if a == nil || a.feed == nil || sessionID == "" {
		return
	}
	a.feed.NotifySessionEvent(sessionID)
}

func (a *Service) overlayLiveStreamEvents(req protocol.SessionEventListInput, persisted []protocol.SessionEvent, limit int) []protocol.SessionEvent {
	if a == nil || req.BeforeSeq != nil {
		return persisted
	}
	a.liveStreams.mu.RLock()
	entry := a.liveStreams.sessions[req.Id]
	if entry == nil || (entry.thinking == nil && entry.text == nil) {
		a.liveStreams.mu.RUnlock()
		return persisted
	}
	var live [2]protocol.SessionEvent
	n := 0
	if entry.thinking != nil {
		live[n] = *entry.thinking
		n++
	}
	if entry.text != nil {
		live[n] = *entry.text
		n++
	}
	a.liveStreams.mu.RUnlock()

	runFilter := ""
	if req.Run != nil {
		runFilter = *req.Run
	}

	out := persisted
	cloned := false
	ensureCloned := func() {
		if !cloned {
			out = append([]protocol.SessionEvent(nil), persisted...)
			cloned = true
		}
	}

	for i := range n {
		ev := live[i]
		if runFilter != "" && (ev.Run == nil || *ev.Run != runFilter) {
			continue
		}
		if req.AfterSeq != nil && ev.Seq <= *req.AfterSeq {
			continue
		}
		replaced := false
		for j := len(out) - 1; j >= 0; j-- {
			if out[j].Seq == ev.Seq {
				if ev.Revision >= out[j].Revision {
					ensureCloned()
					out[j] = ev
				}
				replaced = true
				break
			}
			if out[j].Seq < ev.Seq {
				break
			}
		}
		if !replaced {
			ensureCloned()
			out = append(out, ev)
		}
	}

	if !cloned {
		return persisted
	}
	slices.SortFunc(out, func(a, b protocol.SessionEvent) int {
		if a.Seq < b.Seq {
			return -1
		}
		if a.Seq > b.Seq {
			return 1
		}
		return 0
	})
	if req.AfterSeq == nil && limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}
