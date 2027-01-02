package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/agent/pool"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func (a *Service) SessionList(ctx context.Context, req protocol.SessionListInput) []protocol.Session {
	all, err := a.sessionRepo.All(ctx)
	if err != nil {
		return []protocol.Session{}
	}
	out := make([]protocol.Session, 0, len(all))
	for _, s := range all {
		if req.Profile != nil && (s.Profile == nil || *s.Profile != *req.Profile) {
			continue
		}
		if req.Controller != nil && s.Controller != *req.Controller {
			continue
		}
		out = append(out, s)
		if req.Limit != nil && *req.Limit > 0 && int64(len(out)) >= *req.Limit {
			break
		}
	}
	return out
}

// SessionGet returns a single session by id.
func (a *Service) SessionGet(ctx context.Context, id string) (protocol.Session, *protocol.ApiError) {
	s, err := a.sessionRepo.Get(ctx, id)
	if err != nil {
		return protocol.Session{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.Session{}, protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	return *s, nil
}

// SessionStop transitions a running session to resting and updates StateFeed.
func (a *Service) SessionStop(ctx context.Context, id string) *protocol.ApiError {
	s, err := a.sessionRepo.Get(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	if rt := a.runtimePort(); rt != nil {
		_ = rt.StopSession(ctx, id)
	}
	s.Phase = protocol.NewPhaseResting()
	s.PendingAction = nil
	s.PendingRequestId = nil
	if err := a.sessionRepo.Put(ctx, s, false); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if a.inboxRepo != nil {
		_ = a.inboxRepo.SettleBySubjectAndKinds(ctx, store.InboxRecipientUser, "self", store.InboxSubjectSession, id, []store.InboxEntryKind{store.InboxEntryApproval, store.InboxEntryQuestion}, store.InboxStatusCancelled, a.nowMS())
	}
	return nil
}

// SessionEventList returns paginated persisted events for a session.
func (a *Service) SessionEventList(ctx context.Context, req protocol.SessionEventListInput) (protocol.SessionEventPage, *protocol.ApiError) {
	if apiErr := a.ensureSessionExists(ctx, req.Id); apiErr != nil {
		return protocol.SessionEventPage{}, apiErr
	}
	runID := ""
	if req.Run != nil {
		runID = *req.Run
	}
	limit := 200
	if req.Limit != nil && *req.Limit > 0 {
		limit = int(*req.Limit)
	}
	var events []protocol.SessionEvent
	var hasMore bool
	var err error
	switch {
	case req.AfterSeq != nil:
		events, err = a.sessionRepo.ListEventsAfter(ctx, req.Id, runID, *req.AfterSeq, limit)
	case req.BeforeSeq != nil:
		events, err = a.sessionRepo.ListEventsBefore(ctx, req.Id, runID, *req.BeforeSeq, limit+1)
		if err == nil && len(events) > limit {
			hasMore = true
			events = events[len(events)-limit:]
		}
	case req.RecentRuns != nil && *req.RecentRuns > 0:
		events, hasMore, err = a.sessionRepo.ListEventsRecentRuns(ctx, req.Id, nil, int(*req.RecentRuns), limit)
	default:
		events, err = a.sessionRepo.ListEventsTail(ctx, req.Id, runID, limit+1)
		if err == nil && len(events) > limit {
			hasMore = true
			events = events[len(events)-limit:]
		}
	}
	if err != nil {
		return protocol.SessionEventPage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	events = a.overlayLiveStreamEvents(req, events, limit)
	page := protocol.SessionEventPage{
		Events:  protocol.NonNilSlice(events),
		HasMore: hasMore,
		Crew:    a.resolveCrewSnapshot(ctx, req.Id),
	}
	if len(events) > 0 {
		oldest := events[0].Seq
		newest := events[len(events)-1].Seq
		page.OldestSeq = &oldest
		page.NewestSeq = &newest
	}
	return page, nil
}

// SessionOpenWorkspace opens or resumes a user workspace session persisted in store.SessionRepo.
func (a *Service) SessionOpenWorkspace(ctx context.Context, req protocol.SessionOpenWorkspaceInput) (protocol.SessionWorkspace, *protocol.ApiError) {
	rt := NormalizeRuntimeAlias(req.Runtime)
	if rt == "" {
		rt = "antigravity"
	}
	permMode := protocol.SessionPermissionModeBypass
	if req.PermissionMode != nil && *req.PermissionMode != "" {
		permMode = *req.PermissionMode
	}
	hostQuestions := true
	if req.UserQuestions != nil {
		hostQuestions = *req.UserQuestions
	}
	if req.SessionId != nil && strings.TrimSpace(*req.SessionId) != "" {
		existing, err := a.sessionRepo.Get(ctx, strings.TrimSpace(*req.SessionId))
		if err != nil {
			return protocol.SessionWorkspace{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if existing != nil {
			return a.buildWorkspaceSnapshot(ctx, *existing), nil
		}
	}
	// Always mint VibeValley's own internal session ID ("sess_...") for new sessions;
	// external runtime conversation/thread IDs stay isolated in SessionExtra.AgentSession.
	id := xid.Prefixed("sess")
	name := rt
	if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
		name = strings.TrimSpace(*req.Title)
	}
	role := protocol.AgentRoleWorker
	mode := protocol.SessionModeInteractive
	subj, bindings, primaryRepo := buildWorkspaceSessionSubject(req)
	machine := protocol.LocalMachineId
	if req.MachineId != nil && strings.TrimSpace(*req.MachineId) != "" {
		machine = strings.TrimSpace(*req.MachineId)
	}
	sess := protocol.Session{
		Id:         id,
		Controller: protocol.SessionControllerUser,
		Role:       &role,
		Subject:    &subj,
		Mode:       &mode,
		Name:       name,
		Profile:    req.Profile,
		Runtime:    rt,
		Cwd:        req.Cwd,
		Policy:     protocol.ExecutionPolicyDirectCwd(primaryRepo, permMode),
		Bindings:   bindings,
		HiredAt:    a.nowMS(),
		Machine:    &machine,
		Phase:      protocol.NewPhaseResting(),
	}
	if err := a.sessionRepo.Put(ctx, &sess, false); err != nil {
		return protocol.SessionWorkspace{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := a.sessionRepo.PutConfig(ctx, id, store.SessionConfig{
		UserQuestions:  &hostQuestions,
		Title:          req.Title,
		Model:          req.Model,
		Effort:         req.Effort,
		PermissionMode: &permMode,
	}); err != nil {
		return protocol.SessionWorkspace{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.SessionWorkspace{
		Id:             id,
		Session:        sess,
		Title:          req.Title,
		Model:          req.Model,
		Effort:         req.Effort,
		PermissionMode: permMode,
		UserQuestions:  &hostQuestions,
	}, nil
}

// SessionCloseWorkspace closes an open workspace session.
func (a *Service) SessionCloseWorkspace(ctx context.Context, id string) *protocol.ApiError {
	s, err := a.sessionRepo.Get(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	if rt := a.runtimePort(); rt != nil {
		_ = rt.CloseSession(ctx, id)
	}
	s.Phase = protocol.NewPhaseClosed(a.nowMS(), protocol.SessionCloseCompleted)
	s.PendingAction = nil
	s.PendingRequestId = nil
	if err := a.sessionRepo.Put(ctx, s, true); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if a.inboxRepo != nil {
		_ = a.inboxRepo.SettleBySubjectAndKinds(ctx, store.InboxRecipientUser, "self", store.InboxSubjectSession, id, []store.InboxEntryKind{store.InboxEntryApproval, store.InboxEntryQuestion}, store.InboxStatusCancelled, a.nowMS())
	}
	return nil
}

// SessionArchiveSet archives (on=true) or restores (on=false) a conversation session without deleting its history.
func (a *Service) SessionArchiveSet(ctx context.Context, req protocol.OnSet) *protocol.ApiError {
	id := strings.TrimSpace(req.Id)
	if id == "" {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "session id required")
	}
	s, err := a.sessionRepo.Get(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	var archivedAt *int64
	if req.On {
		if rt := a.runtimePort(); rt != nil && !rt.IsFake() {
			_ = rt.CloseSession(ctx, id)
		}
		now := a.nowMS()
		archivedAt = &now
	}
	if err := a.sessionRepo.SetArchived(ctx, id, archivedAt); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// SessionSend appends a user message event and dispatches a turn through the configured RuntimePort.
func (a *Service) SessionSend(ctx context.Context, req protocol.SessionSendInput) *protocol.ApiError {
	hasAttachments := req.Attachments != nil && len(*req.Attachments) > 0
	if strings.TrimSpace(req.Text) == "" && !hasAttachments {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
	}
	rt := a.runtimePort()
	active := rt != nil && rt.HasActiveTurn(req.Id)
	cfg, _ := a.sessionRepo.Config(ctx, req.Id)
	hasExplicitTitle := cfg != nil && cfg.Title != nil && strings.TrimSpace(*cfg.Title) != ""
	var sendKey string
	if req.SendKey != nil {
		sendKey = strings.TrimSpace(*req.SendKey)
	}
	runID := xid.Prefixed("run")
	var nextSeq int64
	s, err := a.sessionRepo.AppendTurn(ctx, req.Id, sendKey, func(s *protocol.Session, seq int64) ([]protocol.SessionEvent, error) {
		// A retry of the current turn succeeds even while the runtime is busy.
		if active {
			return nil, protocol.NewApiError(protocol.BizCodeSessionRefused, `runtimebridge: session "`+req.Id+`" already has active turn`)
		}
		nextSeq = seq
		now := a.nowMS()
		userEv := protocol.NewSessionEvent(seq, 1, now, protocol.SessionEventTypeUserMessage, req.Text)
		userEv.Run, userEv.Attachments = &runID, req.Attachments
		batch := []protocol.SessionEvent{userEv}
		if s.Controller == protocol.SessionControllerUser && !hasExplicitTitle && isDefaultSessionName(s.Name, s.Runtime) {
			if derived := deriveSessionTitleFromPrompt(req.Text); derived != "" {
				s.Name = derived
			}
		}
		s.Runs++
		s.Archived = nil
		s.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
		return batch, nil
	})
	if err != nil {
		if apiErr, ok := err.(*protocol.ApiError); ok {
			return apiErr
		}
		if store.IsNotFound(err) {
			return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
		}
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return nil
	}

	if rt != nil {
		a.startTurn(ctx, rt, s, cfg, runID, nextSeq, req)
	}
	return nil
}

func (a *Service) prepareTurnExecution(
	ctx context.Context,
	s *protocol.Session,
	cfg *store.SessionConfig,
	prof *protocol.Agent,
	runID string,
	startSeq int64,
	prompt string,
	attachmentIDs []string,
	forceQuestions *bool,
	appendSys *string,
	includeMCPURL bool,
) (LiveTurnRequest, *sessionStreamWriter) {
	openReq := a.buildLiveSessionOpen(
		ctx, s, cfg, prof, startSeq,
		forceQuestions, appendSys, includeMCPURL,
	)
	writer := newSessionStreamWriter(a, s.Id, runID)
	liveAtts := a.resolveLiveAttachments(ctx, attachmentIDs)
	return LiveTurnRequest{
		Open:        openReq,
		RunID:       runID,
		Prompt:      prompt,
		Attachments: liveAtts,
	}, writer
}

func (a *Service) startTurn(
	ctx context.Context,
	rt RuntimePort,
	s *protocol.Session,
	cfg *store.SessionConfig,
	runID string,
	startSeq int64,
	req protocol.SessionSendInput,
) {
	a.mu.Lock()
	var prof *protocol.Agent
	if s.Profile != nil && strings.TrimSpace(*s.Profile) != "" {
		if p, ok := a.getAgentLocked(strings.TrimSpace(*s.Profile)); ok {
			prof = p
		}
	}
	a.mu.Unlock()
	appendSys := sessionInstructions(prof, req.InteractiveUI, a.interactivePrompt)
	var attIDs []string
	if req.Attachments != nil && len(*req.Attachments) > 0 {
		attIDs = *req.Attachments
	}
	turnReq, writer := a.prepareTurnExecution(ctx, s, cfg, prof, runID, startSeq, req.Text, attIDs, nil, appendSys, false)
	if rt.IsFake() || a.tasks == nil {
		_ = rt.SendTurn(ctx, turnReq, writer.sink())
		return
	}
	a.tasks.Go("session-turn-"+s.Id+"-"+runID, func(taskCtx context.Context) {
		_ = rt.SendTurn(taskCtx, turnReq, writer.sink())
	})
}

func (a *Service) settlePermissionResolution(
	ctx context.Context,
	sessionID string,
	requestID string,
	decision protocol.SessionPermissionDecision,
	message *string,
	runID string,
) *protocol.ApiError {
	a.resolveMu.Lock()
	defer a.resolveMu.Unlock()
	permMeta := protocol.SessionPermissionRequest{RequestId: requestID}
	alreadyResolved := false
	if tail, tailErr := a.sessionRepo.ListEventsTail(ctx, sessionID, "", 120); tailErr == nil {
		for _, tev := range slices.Backward(tail) {
			if tev.Type == protocol.SessionEventTypePermissionResolved && tev.Permission != nil && tev.Permission.RequestId == requestID {
				alreadyResolved = true
			}
			if tev.Type == protocol.SessionEventTypePermissionRequest && tev.Permission != nil && tev.Permission.RequestId == requestID {
				permMeta.Tool = tev.Permission.Tool
				permMeta.Summary = tev.Permission.Summary
				permMeta.Input = tev.Permission.Input
			}
		}
	}
	if !alreadyResolved {
		approved := decision != protocol.SessionPermissionDecisionDeny
		ev := protocol.NewSessionEvent(0, 1, a.nowMS(), protocol.SessionEventTypePermissionResolved, string(decision))
		if runID != "" {
			r := runID
			ev.Run = &r
		}
		ev.Ok = &approved
		metaCopy := permMeta
		ev.Permission = &metaCopy
		ev.Input = core.OptString(requestID)
		if message != nil && strings.TrimSpace(*message) != "" {
			msg := strings.TrimSpace(*message)
			ev.Output = &msg
		}
		if _, err := a.sessionRepo.AppendEvents(ctx, sessionID, []protocol.SessionEvent{ev}); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		a.notifySessionEvent(sessionID)
	}
	if cur, gErr := a.sessionRepo.Get(ctx, sessionID); gErr == nil && cur != nil && cur.PendingAction != nil && *cur.PendingAction == protocol.SessionPendingActionApproval && (cur.PendingRequestId == nil || *cur.PendingRequestId == requestID) {
		_ = a.sessionRepo.SetPendingAction(ctx, sessionID, nil, nil)
	}
	if a.inboxRepo != nil {
		resText := string(decision)
		_ = a.inboxRepo.SettleByIdempotencyKey(ctx, "perm:"+sessionID+":"+requestID, store.InboxStatusDone, &resText, a.nowMS())
	}
	return nil
}

func (a *Service) persistSessionAllowedRule(ctx context.Context, sessionID, ruleKey string) {
	trimmed := strings.TrimSpace(ruleKey)
	if a == nil || a.sessionRepo == nil || sessionID == "" || trimmed == "" {
		return
	}
	s, err := a.sessionRepo.Get(ctx, sessionID)
	if err != nil || s == nil || slices.Contains(s.Policy.AllowedRules, trimmed) {
		return
	}
	s.Policy.AllowedRules = append(s.Policy.AllowedRules, trimmed)
	_ = a.sessionRepo.Put(ctx, s, false)
}

// SessionRespondPermission records a permission resolution event on a session.
func (a *Service) SessionRespondPermission(ctx context.Context, req protocol.SessionRespondPermissionInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	// A runtime can reject an unsupported decision while keeping the request
	// pending. Do not record it as resolved or remove its approval card.
	if rt := a.runtimePort(); rt != nil {
		if err := rt.RespondPermission(ctx, req.Id, req.RequestId, req.Decision, req.Message); err != nil {
			return protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
	}
	if apiErr := a.settlePermissionResolution(ctx, req.Id, req.RequestId, req.Decision, req.Message, ""); apiErr != nil {
		return apiErr
	}
	if req.Decision == protocol.SessionPermissionDecisionAllowAlways {
		var tool, summary string
		var input json.RawMessage
		if tail, tailErr := a.sessionRepo.ListEventsTail(ctx, req.Id, "", 120); tailErr == nil {
			for _, tev := range slices.Backward(tail) {
				if tev.Type == protocol.SessionEventTypePermissionRequest && tev.Permission != nil && tev.Permission.RequestId == req.RequestId {
					tool = tev.Permission.Tool
					summary = tev.Permission.Summary
					if tev.Permission.Input != nil {
						input = json.RawMessage(*tev.Permission.Input)
					}
					break
				}
			}
		}
		if ruleKey := oarcore.PermissionRuleKey(tool, summary, input); ruleKey != "" {
			a.persistSessionAllowedRule(ctx, req.Id, ruleKey)
			for _, ap := range a.pendingPermissionApprovals(ctx, req.Id) {
				if ap.ToolCallId == req.RequestId {
					continue
				}
				if oarcore.PermissionRuleKey(ap.ToolName, ap.Reason, json.RawMessage(ap.ArgumentsJson)) != ruleKey {
					continue
				}
				_ = a.settlePermissionResolution(ctx, req.Id, ap.ToolCallId, req.Decision, nil, "")
			}
		}
	}
	return nil
}

func (a *Service) isPendingInteractionSecret(ctx context.Context, sessionID, requestID string) bool {
	tail, tailErr := a.sessionRepo.ListEventsTail(ctx, sessionID, "", 60)
	if tailErr != nil {
		return true
	}
	for _, tev := range slices.Backward(tail) {
		if tev.Type != protocol.SessionEventTypeInteractionRequest || tev.Interaction == nil || tev.Interaction.RequestId != requestID {
			continue
		}
		for _, qi := range tev.Interaction.Questions {
			if qi.Secret {
				return true
			}
		}
		return false
	}
	return true
}

func summarizeInteractionChoice(answers map[string]protocol.SessionQuestionItemAnswer, hasSecret bool) *string {
	var parts []string
	for _, ans := range answers {
		if len(ans.Selected) > 0 {
			parts = append(parts, strings.Join(ans.Selected, ", "))
		} else if trimmed := strings.TrimSpace(ans.Text); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) == 0 {
		return nil
	}
	if hasSecret {
		redacted := "[REDACTED]"
		return &redacted
	}
	joined := strings.Join(parts, " · ")
	return &joined
}

func (a *Service) clearSessionPendingQuestion(ctx context.Context, sessionID, requestID string, choice *string) {
	if cur, gErr := a.sessionRepo.Get(ctx, sessionID); gErr == nil && cur != nil &&
		cur.PendingAction != nil && *cur.PendingAction == protocol.SessionPendingActionQuestion &&
		(cur.PendingRequestId == nil || *cur.PendingRequestId == requestID) {
		_ = a.sessionRepo.SetPendingAction(ctx, sessionID, nil, nil)
	}
	if a.inboxRepo != nil {
		_ = a.inboxRepo.SettleByIdempotencyKey(ctx, "ask:"+sessionID+":"+requestID, store.InboxStatusDone, choice, a.nowMS())
	}
}

func (a *Service) settleInteractionResolution(
	ctx context.Context,
	sessionID string,
	requestID string,
	accepted bool,
	choice *string,
	runID string,
) *protocol.ApiError {
	a.resolveMu.Lock()
	defer a.resolveMu.Unlock()
	alreadyResolved := false
	if tail, tailErr := a.sessionRepo.ListEventsTail(ctx, sessionID, "", 120); tailErr == nil {
		for _, tev := range slices.Backward(tail) {
			if tev.Type == protocol.SessionEventTypeInteractionResolved && tev.InteractionResolution != nil && tev.InteractionResolution.RequestId == requestID {
				alreadyResolved = true
				break
			}
		}
	}
	if !alreadyResolved {
		ev := protocol.NewSessionEvent(0, 1, a.nowMS(), protocol.SessionEventTypeInteractionResolved, requestID)
		if runID != "" {
			r := runID
			ev.Run = &r
		}
		ev.Ok = &accepted
		ev.InteractionResolution = &protocol.SessionInteractionResolution{
			RequestId: requestID,
			Accepted:  accepted,
			Choice:    choice,
		}
		if _, err := a.sessionRepo.AppendEvents(ctx, sessionID, []protocol.SessionEvent{ev}); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		a.notifySessionEvent(sessionID)
	}
	a.clearSessionPendingQuestion(ctx, sessionID, requestID, choice)
	return nil
}

// SessionRespondInteraction records an interaction resolution event on a session.
func (a *Service) SessionRespondInteraction(ctx context.Context, req protocol.SessionRespondInteractionInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	accepted := req.Cancelled == nil || !*req.Cancelled
	requestID := strings.TrimSpace(req.RequestId)
	if requestID == "" || requestID == "ask" {
		if resolved := a.latestPendingInteractionRequestID(ctx, req.Id); resolved != "" {
			requestID = resolved
		}
	}
	// If the request is outside the event window or unreadable, never store the answer in plaintext.
	choice := summarizeInteractionChoice(req.Answers, a.isPendingInteractionSecret(ctx, req.Id, requestID))
	if rt := a.runtimePort(); rt != nil && rt.HasActiveTurn(req.Id) {
		if err := rt.RespondInteraction(ctx, req.Id, requestID, !accepted, req.Answers); err != nil {
			return protocol.NewApiError(protocol.BizCodeSessionRefused, err.Error())
		}
	}
	return a.settleInteractionResolution(ctx, req.Id, requestID, accepted, choice, "")
}

// SessionChildTranscript returns child conversation steps for a session.
func (a *Service) SessionChildTranscript(ctx context.Context, req protocol.SessionChildTranscriptInput) (protocol.SessionChildTranscript, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionChildTranscript{}, apiErr
	}
	steps := []protocol.SessionChildStep{}
	if rt := a.runtimePort(); rt != nil {
		limit := 50
		if req.Limit != nil && *req.Limit > 0 {
			limit = int(*req.Limit)
		}
		if liveSteps := rt.ReadChildTranscript(req.Id, req.ConversationId, limit); len(liveSteps) > 0 {
			steps = liveSteps
		}
	}
	return protocol.SessionChildTranscript{
		ConversationId: req.ConversationId,
		Steps:          steps,
	}, nil
}

// SessionCompact appends a context/compacted marker event to a session.
func (a *Service) SessionCompact(ctx context.Context, id string) (protocol.SessionCompactResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, id); apiErr != nil {
		return protocol.SessionCompactResult{}, apiErr
	}
	summary := "compacted session history"
	if rt := a.runtimePort(); rt != nil {
		if liveSummary, cerr := rt.CompactSession(ctx, id); cerr == nil && strings.TrimSpace(liveSummary) != "" {
			summary = liveSummary
		}
	}
	ev := protocol.NewSessionEvent(0, 1, a.nowMS(), protocol.SessionEventTypeContextCompacted, summary)
	if _, err := a.sessionRepo.AppendEvents(ctx, id, []protocol.SessionEvent{ev}); err != nil {
		return protocol.SessionCompactResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySessionEvent(id)
	return protocol.SessionCompactResult{
		Id:        id,
		Compacted: true,
		Summary:   &summary,
	}, nil
}

// SessionEvalCreate persists a session evaluation fixture to `<home>/evals/<id>.json`.
func (a *Service) SessionEvalCreate(ctx context.Context, req protocol.SessionEvalRequest) (protocol.SessionEval, *protocol.ApiError) {
	_ = ctx
	id := xid.Prefixed("eval")
	if req.Id != nil && strings.TrimSpace(*req.Id) != "" {
		id = strings.TrimSpace(*req.Id)
	}
	if !safeAgentFileID(id) {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid eval id")
	}
	if err := os.MkdirAll(a.evalsDir(), 0o755); err != nil {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	path := filepath.Join(a.evalsDir(), id+".json")
	payload, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := core.WriteAtomic(path, append(payload, '\n')); err != nil {
		return protocol.SessionEval{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.SessionEval{Id: id, File: path}, nil
}

// MachineList delegates to the canonical MachineService via RuntimePort.
func (a *Service) MachineList(ctx context.Context) []protocol.Machine {
	_ = ctx
	if rt := a.runtimePort(); rt != nil {
		if machines := rt.ProtocolMachines(); len(machines) > 0 {
			return machines
		}
	}
	plat := pool.CurrentPlatform()
	st := protocol.MachineStatusOnline
	return []protocol.Machine{{
		Id:       protocol.LocalMachineId,
		Name:     "Local",
		Here:     true,
		Online:   true,
		JoinedAt: a.startedAt,
		Platform: &plat,
		Status:   &st,
		Runtimes: append([]string(nil), loadRuntimePresets("zh").RuntimeIDs...),
	}}
}
