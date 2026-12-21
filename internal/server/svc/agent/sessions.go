package agent

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	agentprofile "vibevalley.dev/vibevalley/internal/agent/profile"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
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
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.StopSession(ctx, id)
	}
	s.Phase = protocol.NewPhaseResting()
	if err := a.sessionRepo.Put(ctx, s, false); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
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

// SessionOpenWorkspace opens or resumes a user workspace session persisted in store.SessionService.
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
			cfg, _ := a.sessionRepo.Config(ctx, existing.Id)
			ws := protocol.SessionWorkspace{
				Id:             existing.Id,
				Session:        *existing,
				PermissionMode: permMode,
				UserQuestions:  &hostQuestions,
			}
			if cfg != nil {
				if cfg.UserQuestions != nil {
					ws.UserQuestions = cfg.UserQuestions
				}
				ws.Title = cfg.Title
				ws.Model = cfg.Model
				ws.Effort = cfg.Effort
				if cfg.PermissionMode != nil {
					ws.PermissionMode = *cfg.PermissionMode
				}
			}
			if (ws.Title == nil || strings.TrimSpace(*ws.Title) == "") && !isDefaultSessionName(existing.Name, existing.Runtime) {
				tCopy := existing.Name
				ws.Title = &tCopy
			}
			return ws, nil
		}
	}
	// Always mint VibeValley's own internal session ID ("sess_...") for new sessions;
	// external runtime conversation/thread IDs stay isolated in SessionRuntimeRef.AgentSession.
	id := core.PrefixedID("sess")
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
	a.notifySlices(ctx, protocol.SliceMaskSessions)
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
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.CloseSession(ctx, id)
	}
	s.Phase = protocol.NewPhaseClosed(a.nowMS(), protocol.SessionCloseCompleted)
	if err := a.sessionRepo.Put(ctx, s, true); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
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
		a.mu.Lock()
		live, fake := a.liveRuntime, a.fakeRuntime
		a.mu.Unlock()
		if live != nil && fake == nil {
			_ = live.CloseSession(ctx, id)
		}
		now := a.nowMS()
		archivedAt = &now
	}
	if err := a.sessionRepo.SetArchived(ctx, id, archivedAt); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return nil
}

// SessionSend appends a user message event and, when fakeRuntime is configured, records a deterministic assistant turn.
func (a *Service) SessionSend(ctx context.Context, req protocol.SessionSendInput) *protocol.ApiError {
	hasAttachments := req.Attachments != nil && len(*req.Attachments) > 0
	if strings.TrimSpace(req.Text) == "" && !hasAttachments {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	active := live != nil && fake == nil && live.HasActiveTurn(req.Id)
	cfg, _ := a.sessionRepo.Config(ctx, req.Id)
	hasExplicitTitle := cfg != nil && cfg.Title != nil && strings.TrimSpace(*cfg.Title) != ""
	var sendKey string
	if req.SendKey != nil {
		sendKey = strings.TrimSpace(*req.SendKey)
	}
	runID := core.PrefixedID("run")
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
		if fake != nil {
			reply := fake.NextReply()
			assistEv := protocol.NewSessionEvent(seq+1, 1, now+1, protocol.SessionEventTypeAssistantMessage, reply)
			endEv := protocol.NewSessionEvent(seq+2, 1, now+2, protocol.SessionEventTypeRunEnd, string(protocol.OutcomeCompleted))
			assistEv.Run, endEv.Run = &runID, &runID
			batch = append(batch, assistEv, endEv)
			if reply != "" {
				s.Phase = protocol.NewPhaseResting()
				s.LastRun = &protocol.LastRun{Outcome: protocol.OutcomeCompleted, Summary: reply, At: now}
			}
		}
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
	a.notifySlices(ctx, protocol.SliceMaskSessions)

	if live != nil && fake == nil {
		a.startLiveTurn(ctx, live, s, cfg, runID, nextSeq, req.Text, req.Attachments)
	}
	return nil
}

func (a *Service) startLiveTurn(
	ctx context.Context,
	live *LiveRuntime,
	s *protocol.Session,
	cfg *store.SessionConfig,
	runID string,
	startSeq int64,
	prompt string,
	attachments *[]string,
) {
	rtID := NormalizeRuntimeAlias(s.Runtime)
	a.mu.Lock()
	rtSettings := a.runtimeSettings[rtID]
	var prof *protocol.Agent
	if s.Profile != nil && strings.TrimSpace(*s.Profile) != "" {
		if p, ok := a.getAgentLocked(strings.TrimSpace(*s.Profile)); ok {
			prof = p
		}
	}
	a.mu.Unlock()
	extra, _ := a.sessionRepo.RuntimeRef(ctx, s.Id)
	var resumeID *string
	if extra != nil && extra.AgentSession != nil && strings.TrimSpace(*extra.AgentSession) != "" {
		rid := strings.TrimSpace(*extra.AgentSession)
		resumeID = &rid
	}
	cwd := ""
	if s.Cwd != nil {
		cwd = *s.Cwd
	}
	if cwd == "" && prof != nil && strings.TrimSpace(prof.Workdir) != "" {
		cwd = strings.TrimSpace(prof.Workdir)
	}
	var binPath *string
	if strings.TrimSpace(rtSettings.BinPath) != "" {
		bp := strings.TrimSpace(rtSettings.BinPath)
		binPath = &bp
	}
	envVars := make(map[string]string, len(rtSettings.Env))
	maps.Copy(envVars, rtSettings.Env)
	if prof != nil {
		maps.Copy(envVars, prof.Env)
	}
	var appendSys *string
	if prof != nil {
		if p := strings.TrimSpace(prof.Persona); p != "" {
			appendSys = &p
		}
	}
	machineID := protocol.LocalMachineId
	if s.Machine != nil && strings.TrimSpace(*s.Machine) != "" {
		machineID = strings.TrimSpace(*s.Machine)
	}
	openReq := LiveSessionOpen{
		SessionID:          s.Id,
		MachineID:          machineID,
		RuntimeID:          rtID,
		Cwd:                cwd,
		PermissionMode:     protocol.SessionPermissionModeBypass,
		BinPath:            binPath,
		Env:                envVars,
		Resume:             resumeID,
		AppendSystemPrompt: appendSys,
	}
	if cfg != nil {
		openReq.UserQuestions = cfg.UserQuestions
		openReq.Model = cfg.Model
		openReq.Effort = cfg.Effort
		if cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
			openReq.PermissionMode = *cfg.PermissionMode
		}
	}
	if openReq.Model == nil && prof != nil && strings.TrimSpace(prof.Model) != "" {
		m := strings.TrimSpace(prof.Model)
		openReq.Model = &m
	}
	if openReq.Effort == nil && prof != nil && strings.TrimSpace(prof.Effort) != "" {
		e := strings.TrimSpace(prof.Effort)
		openReq.Effort = &e
	}
	if openReq.Model == nil && strings.TrimSpace(rtSettings.DefaultModel) != "" {
		dm := strings.TrimSpace(rtSettings.DefaultModel)
		openReq.Model = &dm
	}
	if openReq.Effort == nil && strings.TrimSpace(rtSettings.DefaultEffort) != "" {
		de := strings.TrimSpace(rtSettings.DefaultEffort)
		openReq.Effort = &de
	}
	writer := newSessionStreamWriter(a, s.Id, runID, startSeq)
	var liveAtts []LiveAttachment
	if attachments != nil && len(*attachments) > 0 {
		liveAtts = a.resolveLiveAttachments(ctx, *attachments)
	}
	turnReq := LiveTurnRequest{
		Open:        openReq,
		RunID:       runID,
		Prompt:      prompt,
		Attachments: liveAtts,
	}
	a.tasks.Go("session-turn-"+s.Id+"-"+runID, func(taskCtx context.Context) {
		_ = live.SendTurn(taskCtx, turnReq, writer.sink())
	})
}

// SessionRespondPermission records a permission resolution event on a session.
func (a *Service) SessionRespondPermission(ctx context.Context, req protocol.SessionRespondPermissionInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	// A runtime can reject an unsupported decision while keeping the request
	// pending. Do not record it as resolved or remove its approval card.
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		if err := live.RespondPermission(ctx, req.Id, req.RequestId, req.Decision, req.Message); err != nil {
			return protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
	}
	maxSeq, err := a.sessionRepo.MaxEventSeq(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	approved := req.Decision != protocol.SessionPermissionDecisionDeny
	permMeta := protocol.SessionPermissionRequest{RequestId: req.RequestId}
	if tail, tailErr := a.sessionRepo.ListEventsTail(ctx, req.Id, "", 80); tailErr == nil {
		for _, tev := range slices.Backward(tail) {
			if tev.Type == protocol.SessionEventTypePermissionRequest && tev.Permission != nil && tev.Permission.RequestId == req.RequestId {
				permMeta.Tool = tev.Permission.Tool
				permMeta.Summary = tev.Permission.Summary
				break
			}
		}
	}
	ev := protocol.NewSessionEvent(maxSeq+1, 1, a.nowMS(), protocol.SessionEventTypePermissionResolved, string(req.Decision))
	ev.Ok = &approved
	ev.Permission = &permMeta
	ev.Input = core.OptString(req.RequestId)
	if req.Message != nil && strings.TrimSpace(*req.Message) != "" {
		msg := strings.TrimSpace(*req.Message)
		ev.Output = &msg
	}
	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: req.Id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return nil
}

// SessionRespondInteraction records an interaction resolution event on a session.
func (a *Service) SessionRespondInteraction(ctx context.Context, req protocol.SessionRespondInteractionInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	maxSeq, err := a.sessionRepo.MaxEventSeq(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	accepted := req.Cancelled == nil || !*req.Cancelled
	requestID := strings.TrimSpace(req.RequestId)
	if requestID == "" || requestID == "ask" {
		if resolved := a.latestPendingInteractionRequestID(ctx, req.Id); resolved != "" {
			requestID = resolved
		}
	}
	// If the request is outside the event window or unreadable, never store the answer in plaintext.
	hasSecret := true
	if tail, tailErr := a.sessionRepo.ListEventsTail(ctx, req.Id, "", 60); tailErr == nil {
		for _, tev := range slices.Backward(tail) {
			if tev.Type == protocol.SessionEventTypeInteractionRequest && tev.Interaction != nil && tev.Interaction.RequestId == requestID {
				hasSecret = false
				for _, qi := range tev.Interaction.Questions {
					if qi.Secret {
						hasSecret = true
						break
					}
				}
				break
			}
		}
	}
	var choice *string
	if len(req.Answers) > 0 {
		var parts []string
		for _, ans := range req.Answers {
			if len(ans.Selected) > 0 {
				parts = append(parts, strings.Join(ans.Selected, ", "))
			} else if strings.TrimSpace(ans.Text) != "" {
				parts = append(parts, strings.TrimSpace(ans.Text))
			}
		}
		if len(parts) > 0 {
			joined := strings.Join(parts, " · ")
			choice = &joined
		}
	}
	if hasSecret && choice != nil && *choice != "" {
		redacted := "[REDACTED]"
		choice = &redacted
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil && live.HasActiveTurn(req.Id) {
		if err := live.RespondInteraction(ctx, req.Id, requestID, !accepted, req.Answers); err != nil {
			return protocol.NewApiError(protocol.BizCodeSessionRefused, err.Error())
		}
	}
	ev := protocol.NewSessionEvent(maxSeq+1, 1, a.nowMS(), protocol.SessionEventTypeInteractionResolved, requestID)
	ev.Ok = &accepted
	ev.InteractionResolution = &protocol.SessionInteractionResolution{
		RequestId: requestID,
		Accepted:  accepted,
		Choice:    choice,
	}
	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: req.Id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return nil
}

// SessionSetConfig updates session model, effort, and permission mode in SQL.
func (a *Service) SessionSetConfig(ctx context.Context, req protocol.SessionSetConfigInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	cfg, err := a.sessionRepo.Config(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	next := store.SessionConfig{}
	if cfg != nil {
		next = *cfg
	}
	if req.Model != nil {
		next.Model = req.Model
	}
	if req.Effort != nil {
		next.Effort = req.Effort
	}
	if req.PermissionMode != nil {
		next.PermissionMode = req.PermissionMode
	}
	if req.UserQuestions != nil {
		next.UserQuestions = req.UserQuestions
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		if err := live.SetConfig(ctx, req.Id, req.Model, req.Effort, req.PermissionMode, req.UserQuestions); err != nil {
			return protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
	}
	if err := a.sessionRepo.PutConfig(ctx, req.Id, next); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return nil
}

// SessionChildTranscript returns child conversation steps for a session.
func (a *Service) SessionChildTranscript(ctx context.Context, req protocol.SessionChildTranscriptInput) (protocol.SessionChildTranscript, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionChildTranscript{}, apiErr
	}
	steps := []protocol.SessionChildStep{}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live != nil {
		limit := 50
		if req.Limit != nil && *req.Limit > 0 {
			limit = int(*req.Limit)
		}
		if liveSteps := live.ReadChildTranscript(req.Id, req.ConversationId, limit); len(liveSteps) > 0 {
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
	maxSeq, err := a.sessionRepo.MaxEventSeq(ctx, id)
	if err != nil {
		return protocol.SessionCompactResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	summary := "compacted session history"
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		if liveSummary, cerr := live.CompactSession(ctx, id); cerr == nil && strings.TrimSpace(liveSummary) != "" {
			summary = liveSummary
		}
	}
	ev := protocol.NewSessionEvent(maxSeq+1, 1, a.nowMS(), protocol.SessionEventTypeContextCompacted, summary)
	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		return protocol.SessionCompactResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return protocol.SessionCompactResult{
		Id:        id,
		Compacted: true,
		Summary:   &summary,
	}, nil
}

// SessionEvalCreate persists a session evaluation fixture to `<home>/evals/<id>.json`.
func (a *Service) SessionEvalCreate(ctx context.Context, req protocol.SessionEvalRequest) (protocol.SessionEval, *protocol.ApiError) {
	_ = ctx
	id := core.PrefixedID("eval")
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

// MachineList returns the local execution machine and any connected remote machines.
func (a *Service) MachineList(ctx context.Context) []protocol.Machine {
	_ = ctx
	plat := protocol.MachinePlatformOther
	switch runtime.GOOS {
	case "darwin":
		plat = protocol.MachinePlatformMacos
	case "linux":
		plat = protocol.MachinePlatformLinux
	}
	st := protocol.MachineStatusOnline
	host := cachedLocalHost()
	a.mu.Lock()
	rts := slices.Clone(agentprofile.LoadRuntimePresets("zh").RuntimeIDs)
	remoteFn := a.remoteMachines
	a.mu.Unlock()
	out := []protocol.Machine{{
		Id:       protocol.LocalMachineId,
		Name:     host,
		Here:     true,
		Online:   true,
		JoinedAt: a.startedAt,
		Platform: &plat,
		Status:   &st,
		Runtimes: rts,
	}}
	if remoteFn != nil {
		out = append(out, remoteFn()...)
	}
	return out
}

var cachedLocalHost = sync.OnceValue(func() string {
	host, _ := os.Hostname()
	if strings.TrimSpace(host) == "" {
		return "local"
	}
	return host
})

func (a *Service) ensureSessionExists(ctx context.Context, id string) *protocol.ApiError {
	exists, err := a.sessionRepo.Exists(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !exists {
		return protocol.NewApiError(protocol.BizCodeNotFound, "session not found")
	}
	return nil
}

func buildWorkspaceSessionSubject(req protocol.SessionOpenWorkspaceInput) (protocol.SessionSubject, []protocol.ContextRef, *string) {
	var repositories []string
	addRepo := func(raw string) {
		v := strings.TrimSpace(raw)
		if v == "" || slices.Contains(repositories, v) {
			return
		}
		repositories = append(repositories, v)
	}
	for _, r := range req.Repositories {
		addRepo(r)
	}
	if req.Repository != nil {
		addRepo(*req.Repository)
	}
	if req.Repo != nil {
		addRepo(*req.Repo)
	}
	var primaryRepo *string
	if len(repositories) > 0 {
		r0 := repositories[0]
		primaryRepo = &r0
	}

	var subj protocol.SessionSubject
	bindings := make([]protocol.ContextRef, 0, len(repositories)+1)
	if req.ProjectId != nil && strings.TrimSpace(*req.ProjectId) != "" {
		pid := strings.TrimSpace(*req.ProjectId)
		subj = protocol.SessionSubjectProject(pid)
		bindings = append(bindings, protocol.ContextRefProject(pid))
	} else {
		repoName := ""
		if primaryRepo != nil {
			repoName = *primaryRepo
		}
		subj = protocol.SessionSubjectWorkspace(repoName)
	}
	for _, r := range repositories {
		bindings = append(bindings, protocol.ContextRefRepository(r))
	}
	return subj, bindings, primaryRepo
}

func (a *Service) latestPendingInteractionRequestID(ctx context.Context, sessionID string) string {
	events, err := a.sessionRepo.ListEventsTail(ctx, sessionID, "", 200)
	if err != nil {
		return ""
	}
	resolved := make(map[string]bool)
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeInteractionResolved && ev.InteractionResolution != nil {
			resolved[ev.InteractionResolution.RequestId] = true
		}
	}
	var latest string
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeInteractionRequest && ev.Interaction != nil {
			rid := strings.TrimSpace(ev.Interaction.RequestId)
			if rid != "" && !resolved[rid] {
				latest = rid
			}
		}
	}
	return latest
}

func (a *Service) pendingPermissionApprovals(ctx context.Context, filterSessionID string) []protocol.SessionApproval {
	var sessionIDs []string
	if filterSessionID != "" {
		sessionIDs = []string{filterSessionID}
	} else {
		all, err := a.sessionRepo.All(ctx)
		if err != nil {
			return nil
		}
		for _, s := range all {
			if s.Phase.Tag == protocol.PhaseKindWorking || s.Phase.Tag == protocol.PhaseKindResting {
				sessionIDs = append(sessionIDs, s.Id)
			}
		}
	}
	out := make([]protocol.SessionApproval, 0)
	for _, sid := range sessionIDs {
		events, err := a.sessionRepo.ListEventsTail(ctx, sid, "", 200)
		if err != nil {
			continue
		}
		responded := make(map[string]bool)
		for _, ev := range events {
			if ev.Type == protocol.SessionEventTypePermissionResolved && ev.Permission != nil {
				responded[ev.Permission.RequestId] = true
			}
		}
		for _, ev := range events {
			if ev.Type != protocol.SessionEventTypePermissionRequest || ev.Permission == nil {
				continue
			}
			rid := strings.TrimSpace(ev.Permission.RequestId)
			if rid == "" || responded[rid] {
				continue
			}
			args := "{}"
			if ev.Permission.Input != nil && strings.TrimSpace(*ev.Permission.Input) != "" {
				args = *ev.Permission.Input
			}
			out = append(out, protocol.SessionApproval{
				Id:            sid,
				TaskId:        sid,
				ToolCallId:    rid,
				ToolName:      ev.Permission.Tool,
				ArgumentsJson: args,
				Reason:        ev.Permission.Summary,
				RequestedAtMs: ev.Time,
			})
		}
	}
	return out
}

// SessionApprovalList lists pending tool approvals strictly derived from live session permission events.
func (a *Service) SessionApprovalList(ctx context.Context, req protocol.SessionApprovalListInput) []protocol.SessionApproval {
	filterID := ""
	if req.Id != nil {
		filterID = strings.TrimSpace(*req.Id)
	}
	return a.pendingPermissionApprovals(ctx, filterID)
}

// SessionApprovalResolve resolves a pending tool approval by delegating directly to SessionRespondPermission.
func (a *Service) SessionApprovalResolve(ctx context.Context, req protocol.SessionApprovalResolveInput) *protocol.ApiError {
	for _, ap := range a.pendingPermissionApprovals(ctx, req.Id) {
		if ap.ToolCallId == req.ToolCallId {
			decision := protocol.SessionPermissionDecisionDeny
			if req.Approved {
				decision = protocol.SessionPermissionDecisionAllowOnce
			}
			return a.SessionRespondPermission(ctx, protocol.SessionRespondPermissionInput{
				Id:        req.Id,
				RequestId: req.ToolCallId,
				Decision:  decision,
				Message:   req.Reason,
			})
		}
	}
	return protocol.NewApiError(protocol.BizCodeNotFound, "approval request not found")
}
