package agent

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func copyOptString(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

func sameOptString(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func (m *managedLiveSession) stopTitleWatchLocked() {
	if m.titleWatchStop != nil {
		m.titleWatchStop()
		m.titleWatchStop = nil
	}
}

func (m *managedLiveSession) syncMetadata() {
	if m == nil || m.sess == nil {
		return
	}
	resumeID := copyOptString(m.sess.ResumeID())
	title := ""
	if raw := m.sess.SessionTitle(); raw != nil {
		title = strings.TrimSpace(*raw)
	}

	var (
		fireResume bool
		onResume   func(*string)
		fireTitle  bool
		onTitle    func(string)
	)
	m.mu.Lock()
	if !m.resumeSynced || !sameOptString(m.lastResumeID, resumeID) {
		m.resumeSynced = true
		m.lastResumeID = resumeID
		if m.onResumeID != nil {
			fireResume = true
			onResume = m.onResumeID
		}
	}
	if title != "" && title != m.lastTitle {
		m.lastTitle = title
		if m.onTitle != nil {
			fireTitle = true
			onTitle = m.onTitle
		}
	}
	m.mu.Unlock()

	if fireResume {
		onResume(resumeID)
	}
	if fireTitle {
		onTitle(title)
	}
}

func shouldFallbackFromResumeError(err error) bool {
	var agentErr *oarcore.AgentError
	if !errors.As(err, &agentErr) {
		return false
	}
	return agentErr.Kind == oarcore.ErrRejected || agentErr.Kind == oarcore.ErrUnsupported
}

func isUnsupportedAgentError(err error) bool {
	var agentErr *oarcore.AgentError
	return errors.As(err, &agentErr) && agentErr.Kind == oarcore.ErrUnsupported
}

func (b *Bridge) resolveSessionEnvAndPromptFallback(
	normRT string,
	rt oarcore.Runtime,
	req LiveSessionOpen,
	resuming bool,
	appendSysChanged bool,
) (envVars []oarcore.EnvVar, appendSys *string, inlineSysPrefix string) {
	envMap := make(map[string]string, len(req.Env)+1)
	maps.Copy(envMap, req.Env)
	if normRT == "dsh" && strings.TrimSpace(envMap["DEEPSEEK_API_KEY"]) == "" {
		if k := b.deepSeekAPIKey(); k != "" {
			envMap["DEEPSEEK_API_KEY"] = k
		}
	}
	appendSys = req.AppendSystemPrompt
	if appendSys != nil && strings.TrimSpace(*appendSys) != "" && slices.Contains(rt.RefusedOptions(), oarcore.OptAppendSystemPrompt) {
		if !resuming || appendSysChanged {
			inlineSysPrefix = strings.TrimSpace(*appendSys)
		}
		appendSys = nil
	}
	return toOAREnv(envMap), appendSys, inlineSysPrefix
}

func (m *managedLiveSession) takePendingSystemPrefix() string {
	m.mu.Lock()
	prefix := m.pendingSystemPrefix
	m.pendingSystemPrefix = ""
	m.mu.Unlock()
	return prefix
}

func (m *managedLiveSession) takePendingHandoff() string {
	m.mu.Lock()
	handoff := m.pendingHandoff
	m.pendingHandoff = ""
	m.mu.Unlock()
	return handoff
}

func convertEventTokens(u oarcore.Usage) (protocol.EventTokens, bool) {
	if u.InputTokens == nil && u.OutputTokens == nil && u.CacheReadTokens == nil && u.CostUSD == nil {
		return protocol.EventTokens{}, false
	}
	var tok protocol.EventTokens
	if u.InputTokens != nil {
		tok.Input = int64(*u.InputTokens)
	}
	if u.CacheReadTokens != nil {
		tok.CacheRead = int64(*u.CacheReadTokens)
	}
	if u.OutputTokens != nil {
		tok.Output = int64(*u.OutputTokens)
	}
	if u.CacheWriteTokens != nil {
		v := int64(*u.CacheWriteTokens)
		tok.CacheWrite = &v
	}
	if u.ReasoningTokens != nil {
		v := int64(*u.ReasoningTokens)
		tok.Reasoning = &v
	}
	if u.ContextUsedTokens != nil {
		v := int64(*u.ContextUsedTokens)
		tok.ContextUsed = &v
	}
	if u.ContextWindowTokens != nil {
		v := int64(*u.ContextWindowTokens)
		tok.ContextWindow = &v
	}
	if u.CostUSD != nil {
		v := int64(*u.CostUSD * 1_000_000)
		tok.CostMicros = &v
	}
	return tok, true
}

func (m *managedLiveSession) hasActiveTurn() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active != nil
}

func (m *managedLiveSession) cachedResumeID() *string {
	if m == nil {
		return nil
	}
	m.syncMetadata()
	m.mu.Lock()
	defer m.mu.Unlock()
	return copyOptString(m.lastResumeID)
}

func (m *managedLiveSession) recordAppliedConfig(model, effort *string, mode *protocol.SessionPermissionMode) {
	m.mu.Lock()
	if model != nil {
		m.appliedModel = copyOptString(model)
	}
	if effort != nil {
		m.appliedEffort = copyOptString(effort)
	}
	if mode != nil && *mode != "" {
		m.appliedPerm = *mode
	}
	m.mu.Unlock()
}

func needsBypassSpawnRecycle(runtimeID string, prev, next protocol.SessionPermissionMode) bool {
	normRT := NormalizeRuntimeAlias(runtimeID)
	if normRT != "antigravity" && normRT != "dsh" {
		return false
	}
	if prev == "" || next == "" {
		return false
	}
	return (prev == protocol.SessionPermissionModeBypass) != (next == protocol.SessionPermissionModeBypass)
}

// reconcileConfig ensures a reused live session matches req's model, effort, and permissionMode.
// Returns false when the session is idle and must be reopened to apply launch-only configuration.
func (m *managedLiveSession) reconcileConfig(ctx context.Context, req LiveSessionOpen, wantQuestions bool) bool {
	if m == nil || m.sess == nil {
		return false
	}
	wantModel := copyOptString(req.Model)
	wantEffort := copyOptString(req.Effort)
	wantPerm := req.PermissionMode
	wantAppendSys := copyOptString(req.AppendSystemPrompt)

	m.mu.Lock()
	needModel := wantModel != nil && !sameOptString(m.appliedModel, wantModel)
	needEffort := wantEffort != nil && !sameOptString(m.appliedEffort, wantEffort)
	needPerm := wantPerm != "" && m.appliedPerm != wantPerm
	needQuestions := m.appliedQuestions != wantQuestions
	needAppendSys := !sameOptString(m.appliedAppendSys, wantAppendSys)
	needMcp := m.appliedMcpJSON != canonicalMcpServersJSON(req.McpServers)
	busy := m.active != nil
	prevPerm := m.appliedPerm
	m.mu.Unlock()

	if (needQuestions || needAppendSys || needMcp) && !busy {
		return false
	}
	if needPerm && !busy && needsBypassSpawnRecycle(m.runtimeID, prevPerm, wantPerm) {
		return false
	}
	if !needModel && !needEffort && !needPerm {
		return true
	}
	var (
		modelArg  *string
		effortArg *string
		permArg   *oarcore.PermissionMode
		modePtr   *protocol.SessionPermissionMode
	)
	if needModel {
		modelArg = wantModel
	}
	if needEffort {
		effortArg = wantEffort
	}
	if needPerm {
		pm := toOARPermissionMode(wantPerm)
		permArg = &pm
		modePtr = &wantPerm
	}
	if err := m.sess.SetConfig(ctx, modelArg, effortArg, permArg); err != nil {
		if isUnsupportedAgentError(err) && !busy {
			return false
		}
		return true
	}
	m.recordAppliedConfig(modelArg, effortArg, modePtr)
	return true
}

// EvictIdleSession recycles an idle live primary OAR session process without tearing down
// session-scoped OAR Crew workers. If a turn is actively running, eviction is a no-op.
func (b *Bridge) EvictIdleSession(sessionID string) {
	if b == nil {
		return
	}
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms != nil {
		b.evictIdleSession(ms)
	}
}

func (b *Bridge) evictIdleSession(ms *managedLiveSession) {
	if b == nil || ms == nil {
		return
	}
	ms.mu.Lock()
	if ms.active != nil {
		ms.mu.Unlock()
		return
	}
	ms.disposed = true
	ms.stopTitleWatchLocked()
	ms.mu.Unlock()

	b.liveMu.Lock()
	removed := b.liveSessions[ms.sessionID] == ms
	if removed {
		delete(b.liveSessions, ms.sessionID)
	}
	b.liveMu.Unlock()
	if removed {
		b.clearRuntimeConv(ms.sessionID)
		b.notifySessionClosed(ms.sessionID)
	}

	if ms.sess != nil {
		b.tasks.Go("oar-session-recycle-"+ms.sessionID, func(_ context.Context) {
			closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			ms.sess.Dispose(closeCtx)
		})
	}
}

// SetConfig forwards model/effort/permissionMode/userQuestions updates to the live OAR session.
func (b *Bridge) SetConfig(ctx context.Context, sessionID string, model, effort *string, mode *protocol.SessionPermissionMode, userQuestions *bool) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil || ms.isDead() {
		return nil
	}
	ms.mu.Lock()
	curQuestions := ms.appliedQuestions
	curPerm := ms.appliedPerm
	ms.mu.Unlock()

	questionsChanged := userQuestions != nil && *userQuestions != curQuestions
	if questionsChanged {
		// The next turn reconciles persisted launch options. Never mark them
		// applied to an active process that still has its original options.
		if !ms.hasActiveTurn() {
			b.evictIdleSession(ms)
		}
		return nil
	}
	if mode != nil && !ms.hasActiveTurn() && needsBypassSpawnRecycle(ms.runtimeID, curPerm, *mode) {
		b.evictIdleSession(ms)
		return nil
	}
	var pm *oarcore.PermissionMode
	if mode != nil {
		v := toOARPermissionMode(*mode)
		pm = &v
	}
	if model == nil && effort == nil && pm == nil {
		ms.recordAppliedConfig(model, effort, mode)
		return nil
	}
	if err := ms.sess.SetConfig(ctx, model, effort, pm); err != nil {
		if isUnsupportedAgentError(err) && !ms.hasActiveTurn() {
			b.evictIdleSession(ms)
			return nil
		}
		return err
	}
	ms.recordAppliedConfig(model, effort, mode)
	return nil
}

func (b *Bridge) schedulePostTurnTitleWatch(ms *managedLiveSession) {
	if ms == nil || b.tasks == nil {
		return
	}
	ms.mu.Lock()
	if ms.disposed || ms.onTitle == nil || ms.lastTitle != "" {
		ms.mu.Unlock()
		return
	}
	ms.stopTitleWatchLocked()
	watchCtx, cancel := context.WithCancel(context.Background())
	ms.titleWatchStop = cancel
	ms.mu.Unlock()

	b.tasks.Go("oar-session-title-"+ms.sessionID, func(taskCtx context.Context) {
		defer cancel()
		delays := []time.Duration{
			500 * time.Millisecond,
			1500 * time.Millisecond,
			2500 * time.Millisecond,
			4000 * time.Millisecond,
		}
		for _, d := range delays {
			timer := time.NewTimer(d)
			select {
			case <-taskCtx.Done():
				timer.Stop()
				return
			case <-watchCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if ms.isDead() {
				return
			}
			ms.syncMetadata()
			ms.mu.Lock()
			gotTitle := ms.lastTitle != ""
			ms.mu.Unlock()
			if gotTitle {
				return
			}
		}
	})
}

// RespondPermission forwards a user permission decision to the live OAR session.
func (b *Bridge) RespondPermission(ctx context.Context, sessionID, requestID string, decision protocol.SessionPermissionDecision, message *string) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return nil
	}
	ruleKey := ms.getPendingPermRule(requestID)
	if err := oarcore.RespondPermissionWithFallback(ctx, ms.sess.RespondPermission, requestID, toOARPermissionDecision(decision, message)); err != nil {
		return err
	}
	ms.deletePendingPermRule(requestID)
	if decision == protocol.SessionPermissionDecisionAllowAlways && ruleKey != "" {
		b.persistSessionAllowedRule(sessionID, ruleKey)
		for _, otherID := range ms.takeMatchingPendingPermReqs(ruleKey, requestID) {
			_ = oarcore.RespondPermissionWithFallback(ctx, ms.sess.RespondPermission, otherID, oarcore.AllowAlways())
		}
	}
	return nil
}

// RespondInteraction forwards structured user question answers to the live OAR session via AnswerQuestion.
func (b *Bridge) RespondInteraction(ctx context.Context, sessionID, requestID string, cancelled bool, answers map[string]protocol.SessionQuestionItemAnswer) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return nil
	}
	if cancelled {
		return ms.sess.AnswerQuestion(ctx, requestID, oarcore.UserQuestionAnswer{Declined: true})
	}
	cleaned := sessionmodel.CleanQuestionAnswers(answers)
	if len(cleaned) == 0 {
		return ms.sess.AnswerQuestion(ctx, requestID, oarcore.UserQuestionAnswer{Declined: true})
	}
	return ms.sess.AnswerQuestion(ctx, requestID, oarcore.UserQuestionAnswer{Answers: cleaned})
}

// CompactSession requests context compaction on the live OAR session.
func (b *Bridge) CompactSession(ctx context.Context, sessionID string) (string, error) {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return "compacted session history", nil
	}
	res, err := ms.sess.Control(ctx, oarcore.ActionCompact, "", "", "")
	if err != nil {
		return "", err
	}
	if res.Reason != "" {
		return res.Reason, nil
	}
	return "compacted session history", nil
}

// ReadChildTranscript reads OAR Crew or Antigravity subagent child steps from the live session.
func (b *Bridge) ReadChildTranscript(sessionID, conversationID string, limit int) []protocol.SessionChildStep {
	if limit <= 0 {
		limit = 50
	}
	raw := b.readCrewChildSteps(sessionID, conversationID, limit)
	if len(raw) == 0 {
		b.liveMu.Lock()
		ms := b.liveSessions[sessionID]
		b.liveMu.Unlock()
		if ms == nil || ms.sess == nil {
			return []protocol.SessionChildStep{}
		}
		raw = ms.sess.ReadChildTranscript(conversationID, limit)
	}
	out := make([]protocol.SessionChildStep, 0, len(raw))
	for _, st := range raw {
		calls := make([]protocol.SessionChildToolCall, 0, len(st.ToolCalls))
		for _, tc := range st.ToolCalls {
			calls = append(calls, protocol.SessionChildToolCall{
				Name: tc.Name,
				Args: tc.Summary,
			})
		}
		var inTok, cacheTok, outTok *int64
		if st.InputTokens != nil {
			v := int64(*st.InputTokens)
			inTok = &v
		}
		if st.CacheReadTokens != nil {
			v := int64(*st.CacheReadTokens)
			cacheTok = &v
		}
		if st.OutputTokens != nil {
			v := int64(*st.OutputTokens)
			outTok = &v
		}
		var normStatus *sessionmodel.ChildStepStatus
		if st.Status != nil {
			normStatus = sessionmodel.NormalizeChildStepStatus(*st.Status)
		}
		out = append(out, protocol.SessionChildStep{
			StepIndex:       int64(st.StepIndex),
			Source:          sessionmodel.NormalizeChildStepSource(st.Source),
			Kind:            sessionmodel.NormalizeChildStepKind(st.Kind),
			Status:          normStatus,
			CreatedAt:       st.CreatedAt,
			Model:           st.Model,
			Thinking:        st.Thinking,
			Content:         st.Content,
			Error:           st.Error,
			ToolCalls:       calls,
			InputTokens:     inTok,
			CacheReadTokens: cacheTok,
			OutputTokens:    outTok,
		})
	}
	return out
}
