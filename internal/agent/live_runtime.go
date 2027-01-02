package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const streamFlushInterval = 2500 * time.Millisecond

// NormalizeRuntimeAlias canonicalizes CLI aliases such as "agy" and "acp:antigravity"
// to VibeValley's wire runtime ID ("antigravity").
func normalizeRuntimeAliasImpl(id string) string {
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
	onBatchWritten func()     // optional test hook counting CommitStreamEvents/AppendEvents writes
	onPermNotify   func(protocol.SessionPermissionRequest)

	mu                sync.Mutex
	thinkingSeq       int64
	thinkingAlloc     bool
	thinkingRev       int64
	thinkingBuf       strings.Builder
	thinkingDirty     bool
	textSeq           int64
	textAlloc         bool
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

func newSessionStreamWriter(a *Service, sessionID, runID string) *sessionStreamWriter {
	return &sessionStreamWriter{
		agent:         a,
		sessionID:     sessionID,
		runID:         runID,
		thinkingSeq:   -1,
		textSeq:       -1,
		toolSeqByCall: make(map[string]int64),
	}
}

func (w *sessionStreamWriter) sink() LiveTurnSink {
	return LiveTurnSink{
		OnResumeID:            w.onResumeID,
		OnSessionTitle:        w.onSessionTitle,
		OnThinkingDelta:       w.onThinkingDelta,
		OnTextDelta:           w.onTextDelta,
		OnToolCallStart:       w.onToolCallStart,
		OnToolCallEnd:         w.onToolCallEnd,
		OnPermissionRequest:   w.onPermissionRequest,
		OnPermissionResolved:  w.onPermissionResolved,
		OnInteractionRequest:  w.onInteractionRequest,
		OnInteractionResolved: w.onInteractionResolved,
		OnPlanProposed:        w.onPlanProposed,
		OnContextCompacted:    w.onContextCompacted,
		OnSubagentActivity:    w.onSubagentActivity,
		OnUsage:               w.onUsage,
		OnError:               w.onError,
		OnTurnFinished:        w.onTurnFinished,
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
	extra, err := w.agent.sessionRepo.Extra(ctx, w.sessionID)
	if err != nil {
		slog.Warn("agent.session.read_extra_failed", "session_id", w.sessionID, "err", err)
		return
	}
	var prev *string
	if extra != nil {
		prev = extra.AgentSession
	}
	if optStringEqual(prev, normalized) {
		return
	}
	if err := w.agent.sessionRepo.PutExtra(ctx, w.sessionID, store.SessionExtra{
		AgentSession: normalized,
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

func (w *sessionStreamWriter) commitStreamWrites(writes []store.StreamEventWrite, thinkIdx, textIdx int) []protocol.SessionEvent {
	if len(writes) == 0 {
		return nil
	}
	committed, err := w.agent.sessionRepo.CommitStreamEvents(context.Background(), w.sessionID, writes)
	if err != nil {
		slog.Warn("agent.session.commit_stream_failed", "session_id", w.sessionID, "count", len(writes), "err", err)
		return nil
	}
	if w.onBatchWritten != nil {
		w.onBatchWritten()
	}
	if thinkIdx >= 0 || textIdx >= 0 {
		w.mu.Lock()
		if thinkIdx >= 0 && thinkIdx < len(committed) && w.thinkingRev > 0 && !w.thinkingAlloc {
			w.thinkingSeq = committed[thinkIdx].Seq
			w.thinkingAlloc = true
		}
		if textIdx >= 0 && textIdx < len(committed) && w.textRev > 0 && !w.textAlloc {
			w.textSeq = committed[textIdx].Seq
			w.textAlloc = true
		}
		w.mu.Unlock()
	}
	return committed
}

func (w *sessionStreamWriter) appendDiscrete(ev protocol.SessionEvent) []protocol.SessionEvent {
	run := w.runID
	ev.Run = &run
	committed, err := w.agent.sessionRepo.AppendEvents(context.Background(), w.sessionID, []protocol.SessionEvent{ev})
	if err != nil {
		slog.Warn("agent.session.append_event_failed", "session_id", w.sessionID, "type", ev.Type, "err", err)
		return nil
	}
	if w.onBatchWritten != nil {
		w.onBatchWritten()
	}
	return committed
}

func (w *sessionStreamWriter) takeDirtyStreamWritesLocked() (writes []store.StreamEventWrite, thinkIdx, textIdx int) {
	thinkIdx, textIdx = -1, -1
	now := w.agent.nowMS()
	if w.thinkingDirty && w.thinkingRev > 0 {
		ev := protocol.NewSessionEvent(w.thinkingSeq, w.thinkingRev, now, protocol.SessionEventTypeAssistantThinking, w.thinkingBuf.String())
		run := w.runID
		ev.Run = &run
		if !w.thinkingAlloc {
			ev.Seq = 0
		}
		thinkIdx = len(writes)
		writes = append(writes, store.StreamEventWrite{Event: ev, AllocateSeq: !w.thinkingAlloc})
		w.thinkingDirty = false
	}
	if w.textDirty && w.textRev > 0 {
		ev := protocol.NewSessionEvent(w.textSeq, w.textRev, now, protocol.SessionEventTypeAssistantMessage, w.textBuf.String())
		run := w.runID
		ev.Run = &run
		if !w.textAlloc {
			ev.Seq = 0
		}
		textIdx = len(writes)
		writes = append(writes, store.StreamEventWrite{Event: ev, AllocateSeq: !w.textAlloc})
		w.textDirty = false
	}
	return writes, thinkIdx, textIdx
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
	writes, thinkIdx, textIdx := w.takeDirtyStreamWritesLocked()
	w.mu.Unlock()

	if len(writes) == 0 {
		return
	}
	w.commitStreamWrites(writes, thinkIdx, textIdx)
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
	if w.thinkingRev == 0 {
		w.thinkingSeq = -1
		w.thinkingAlloc = false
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
	if w.textRev == 0 {
		w.textSeq = -1
		w.textAlloc = false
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
	writes, _, _ := w.takeDirtyStreamWritesLocked()
	// Reset text/thinking streams so subsequent prose after a tool call opens a new block.
	w.thinkingSeq = -1
	w.thinkingAlloc = false
	w.thinkingRev = 0
	w.thinkingBuf.Reset()
	w.textSeq = -1
	w.textAlloc = false
	w.textRev = 0
	w.textBuf.Reset()

	ev := protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeToolCall, name)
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
	writes = append(writes, store.StreamEventWrite{Event: ev, AllocateSeq: true})
	w.mu.Unlock()

	committed := w.commitStreamWrites(writes, -1, -1)
	if callID != "" && len(committed) > 0 {
		w.mu.Lock()
		w.toolSeqByCall[callID] = committed[len(committed)-1].Seq
		w.mu.Unlock()
	}
	w.agent.clearLiveStream(w.sessionID)
	w.flushMu.Unlock()
	w.agent.notifySessionEvent(w.sessionID)
	w.setWorkingAction(action.SessionAction(), liveToolWorkingLabel(name, ev.ToolMeta))
}

func (w *sessionStreamWriter) onToolCallEnd(callID, name string, ok bool, output string) {
	w.mu.Lock()
	callSeq, hasCall := w.toolSeqByCall[callID]
	w.mu.Unlock()
	ev := protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeToolResult, name)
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
	w.appendDiscrete(ev)
	w.agent.notifySessionEvent(w.sessionID)
}

func (w *sessionStreamWriter) onSubagentActivity(act sessionmodel.SubagentActivity) {
	cp := act
	summary := cp.Summary()
	ev := protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeSubagentActivity, summary)
	ev.SubagentActivity = &cp
	if cp.ThreadID != "" {
		tid := cp.ThreadID
		ev.ThreadId = &tid
	}
	w.appendDiscrete(ev)
	w.agent.notifySessionEvent(w.sessionID)
}

func (w *sessionStreamWriter) onPermissionRequest(req protocol.SessionPermissionRequest) {
	ev := protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypePermissionRequest, req.Summary)
	cp := req
	ev.Permission = &cp
	w.appendDiscrete(ev)
	w.agent.notifySessionEvent(w.sessionID)
	w.setWorkingAction(protocol.SessionActionWait, req.Summary)
	if w.agent.sessionRepo != nil && req.RequestId != "" {
		action := protocol.SessionPendingActionApproval
		rid := req.RequestId
		_ = w.agent.sessionRepo.SetPendingAction(context.Background(), w.sessionID, &action, &rid)
	}
	if w.agent.inboxRepo != nil && req.RequestId != "" {
		rid := req.RequestId
		_, _, _ = w.agent.inboxRepo.Enqueue(context.Background(), store.NewInboxItem{
			IdempotencyKey: "perm:" + w.sessionID + ":" + rid,
			RecipientKind:  store.InboxRecipientUser,
			RecipientID:    "self",
			Kind:           store.InboxEntryApproval,
			SubjectKind:    store.InboxSubjectSession,
			SubjectID:      w.sessionID,
			TriggerID:      &rid,
			SenderKind:     protocol.ActorKindBot,
			SenderID:       w.sessionID,
			Title:          req.Tool,
			Body:           req.Summary,
			CreatedAt:      w.agent.nowMS(),
		})
	}
	if w.onPermNotify != nil {
		w.onPermNotify(req)
	}
}

func (w *sessionStreamWriter) onPermissionResolved(requestID string, decision protocol.SessionPermissionDecision, message *string) {
	_ = w.agent.settlePermissionResolution(context.Background(), w.sessionID, requestID, decision, message, w.runID)
}

func (w *sessionStreamWriter) onInteractionRequest(req protocol.SessionInteractionRequest) {
	summary := "awaiting user input"
	if len(req.Questions) > 0 && strings.TrimSpace(req.Questions[0].Question) != "" {
		summary = strings.TrimSpace(req.Questions[0].Question)
	}
	ev := protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeInteractionRequest, summary)
	cp := req
	ev.Interaction = &cp
	w.appendDiscrete(ev)
	w.agent.notifySessionEvent(w.sessionID)
	w.setWorkingAction(protocol.SessionActionWait, summary)
	if w.agent.sessionRepo != nil && req.RequestId != "" {
		action := protocol.SessionPendingActionQuestion
		rid := req.RequestId
		_ = w.agent.sessionRepo.SetPendingAction(context.Background(), w.sessionID, &action, &rid)
	}
	if w.agent.inboxRepo != nil && req.RequestId != "" {
		rid := req.RequestId
		_, _, _ = w.agent.inboxRepo.Enqueue(context.Background(), store.NewInboxItem{
			IdempotencyKey: "ask:" + w.sessionID + ":" + rid,
			RecipientKind:  store.InboxRecipientUser,
			RecipientID:    "self",
			Kind:           store.InboxEntryQuestion,
			SubjectKind:    store.InboxSubjectSession,
			SubjectID:      w.sessionID,
			TriggerID:      &rid,
			SenderKind:     protocol.ActorKindBot,
			SenderID:       w.sessionID,
			Title:          "Question",
			Body:           summary,
			CreatedAt:      w.agent.nowMS(),
		})
	}
}

func (w *sessionStreamWriter) onInteractionResolved(requestID string, accepted bool, choice *string) {
	_ = w.agent.settleInteractionResolution(context.Background(), w.sessionID, requestID, accepted, choice, w.runID)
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
	w.appendDiscrete(protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeContextCompacted, summary))
	w.agent.notifySessionEvent(w.sessionID)
}

func (w *sessionStreamWriter) onUsage(tokens protocol.EventTokens) {
	ev := protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeLlmUsage, "")
	tokCopy := tokens
	ev.Tokens = &tokCopy
	w.appendDiscrete(ev)
}

func (w *sessionStreamWriter) onError(message string) {
	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "runtime error"
	}
	w.mu.Lock()
	w.lastError = msg
	w.mu.Unlock()
	w.appendDiscrete(protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeRunError, msg))
	w.agent.notifySessionEvent(w.sessionID)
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
	writes, _, _ := w.takeDirtyStreamWritesLocked()
	summary := strings.TrimSpace(w.textBuf.String())
	if summary == "" && w.lastError != "" {
		summary = w.lastError
	}
	if summary == "" {
		summary = reason
	}
	ev := protocol.NewSessionEvent(0, 1, w.agent.nowMS(), protocol.SessionEventTypeRunEnd, string(outcome))
	run := w.runID
	ev.Run = &run
	outVal := outcome
	ev.Outcome = &outVal
	writes = append(writes, store.StreamEventWrite{Event: ev, AllocateSeq: true})
	w.mu.Unlock()

	w.commitStreamWrites(writes, -1, -1)
	w.agent.clearLiveStream(w.sessionID)
	w.flushMu.Unlock()
	w.agent.notifySessionEvent(w.sessionID)

	ctx := context.Background()
	now := w.agent.nowMS()
	s, err := w.agent.sessionRepo.Get(ctx, w.sessionID)
	if err == nil && s != nil && s.Phase.Tag != protocol.PhaseKindClosed {
		s.Phase = protocol.NewPhaseResting()
		s.PendingAction = nil
		s.PendingRequestId = nil
		s.LastRun = &protocol.LastRun{
			Outcome: outcome,
			Summary: summary,
			At:      now,
		}
		_ = w.agent.sessionRepo.Put(ctx, s, false)
	}
	if w.agent.inboxRepo != nil {
		_ = w.agent.inboxRepo.SettleBySubjectAndKinds(ctx, store.InboxRecipientUser, "self", store.InboxSubjectSession, w.sessionID, []store.InboxEntryKind{store.InboxEntryApproval, store.InboxEntryQuestion}, store.InboxStatusCancelled, now)
	}
}

func (a *Service) reconcileSessionsOnBoot(ctx context.Context) {
	if a.sessionRepo == nil {
		return
	}
	sessions, err := a.sessionRepo.All(ctx)
	if err != nil {
		return
	}
	now := a.nowMS()
	configs, _ := a.sessionRepo.Configs(ctx)
	for i := range sessions {
		s := sessions[i]
		changed := false
		// Any session still marked Working or waiting on an approval/question when the server boots has no live runtime process.
		if s.Phase.Tag == protocol.PhaseKindWorking || s.PendingAction != nil {
			s.Phase = protocol.NewPhaseResting()
			s.PendingAction = nil
			s.PendingRequestId = nil
			changed = true
			if a.inboxRepo != nil {
				_ = a.inboxRepo.SettleBySubjectAndKinds(ctx, store.InboxRecipientUser, "self", store.InboxSubjectSession, s.Id, []store.InboxEntryKind{store.InboxEntryApproval, store.InboxEntryQuestion}, store.InboxStatusCancelled, now)
			}
		}
		// Backfill default-named user workspace sessions from their first user message.
		cfg := configs[s.Id]
		hasExplicitTitle := cfg.Title != nil && strings.TrimSpace(*cfg.Title) != ""
		if s.Controller == protocol.SessionControllerUser && !hasExplicitTitle && isDefaultSessionName(s.Name, s.Runtime) {
			if derived := a.deriveFirstPromptTitle(ctx, s.Id); derived != "" {
				s.Name = derived
				changed = true
			}
		}
		if changed {
			_ = a.sessionRepo.Put(ctx, &s, false)
		}
	}
}

func (a *Service) deriveFirstPromptTitle(ctx context.Context, id protocol.SessionId) string {
	evs, err := a.sessionRepo.ListEventsAfter(ctx, id, "", 0, 20)
	if err != nil {
		return ""
	}
	for _, ev := range evs {
		if ev.Type != protocol.SessionEventTypeUserMessage {
			continue
		}
		if derived := deriveSessionTitleFromPrompt(ev.Text); derived != "" {
			return derived
		}
	}
	return ""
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
}

func (a *Service) resolveLiveAttachments(ctx context.Context, ids []string) []LiveAttachment {
	if len(ids) == 0 || a.storageRepo == nil || a.readAttachment == nil {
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
		data, ok, err := a.readAttachment(ctx, id)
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
