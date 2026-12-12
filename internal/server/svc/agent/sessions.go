package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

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
	permMode := protocol.SessionPermissionModeAsk
	if req.PermissionMode != nil && *req.PermissionMode != "" {
		permMode = *req.PermissionMode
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
			}
			if cfg != nil {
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
	id := core.PrefixedID("sess")
	if req.SessionId != nil && strings.TrimSpace(*req.SessionId) != "" {
		id = strings.TrimSpace(*req.SessionId)
	}
	name := rt
	if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
		name = strings.TrimSpace(*req.Title)
	}
	role := protocol.AgentRoleWorker
	mode := protocol.SessionModeInteractive
	subj, bindings, primaryRepo := buildWorkspaceSessionSubject(req)
	machine := protocol.LocalMachineId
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
	_ = a.sessionRepo.PutConfig(ctx, id, store.SessionConfig{
		Title:          req.Title,
		Model:          req.Model,
		Effort:         req.Effort,
		PermissionMode: &permMode,
	})
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return protocol.SessionWorkspace{
		Id:             id,
		Session:        sess,
		Title:          req.Title,
		Model:          req.Model,
		Effort:         req.Effort,
		PermissionMode: permMode,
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

// SessionSend appends a user message event and, when fakeRuntime is configured, records a deterministic assistant turn.
func (a *Service) SessionSend(ctx context.Context, req protocol.SessionSendInput) *protocol.ApiError {
	hasAttachments := req.Attachments != nil && len(*req.Attachments) > 0
	if strings.TrimSpace(req.Text) == "" && !hasAttachments {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
	}
	s, err := a.sessionRepo.Get(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if s == nil {
		return protocol.NewApiError(protocol.BizCodeSessionNotFound, "session not found")
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	rtID := NormalizeRuntimeAlias(s.Runtime)
	rtSettings := a.runtimeSettings[rtID]
	a.mu.Unlock()
	if live != nil && fake == nil && live.HasActiveTurn(req.Id) {
		return protocol.NewApiError(protocol.BizCodeSessionRefused, `runtimebridge: session "`+req.Id+`" already has active turn`)
	}
	maxSeq, err := a.sessionRepo.MaxEventSeq(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	now := a.nowMS()
	runID := core.PrefixedID("run")
	nextSeq := maxSeq + 1
	userEv := protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypeUserMessage, req.Text)
	userEv.Run = &runID
	userEv.Attachments = req.Attachments
	userEv.SendKey = req.SendKey
	batch := []protocol.SessionEvent{userEv}

	replyText := ""
	if a.fakeRuntime != nil {
		replyText = a.fakeRuntime.NextReply()
		nextSeq++
		assistEv := protocol.NewSessionEvent(nextSeq, 1, now+1, protocol.SessionEventTypeAssistantMessage, replyText)
		assistEv.Run = &runID
		nextSeq++
		endEv := protocol.NewSessionEvent(nextSeq, 1, now+2, protocol.SessionEventTypeRunEnd, string(protocol.OutcomeCompleted))
		endEv.Run = &runID
		batch = append(batch, assistEv, endEv)
	}
	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: req.Id,
		Events:    batch,
	}}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	cfg, _ := a.sessionRepo.Config(ctx, req.Id)
	hasExplicitTitle := cfg != nil && cfg.Title != nil && strings.TrimSpace(*cfg.Title) != ""
	if s.Controller == protocol.SessionControllerUser && !hasExplicitTitle && isDefaultSessionName(s.Name, s.Runtime) {
		if derived := deriveSessionTitleFromPrompt(req.Text); derived != "" {
			s.Name = derived
		}
	}
	s.Runs++
	if replyText != "" {
		s.Phase = protocol.NewPhaseResting()
		s.LastRun = &protocol.LastRun{
			Outcome: protocol.OutcomeCompleted,
			Summary: replyText,
			At:      now,
		}
	} else {
		s.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
	}
	if err := a.sessionRepo.Put(ctx, s, false); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)

	if live != nil && fake == nil {
		extra, _ := a.sessionRepo.Extra(ctx, req.Id)
		var resumeID *string
		if extra != nil && extra.AgentSession != nil && strings.TrimSpace(*extra.AgentSession) != "" {
			rid := strings.TrimSpace(*extra.AgentSession)
			resumeID = &rid
		}
		cwd := ""
		if s.Cwd != nil {
			cwd = *s.Cwd
		}
		var binPath *string
		if strings.TrimSpace(rtSettings.BinPath) != "" {
			bp := strings.TrimSpace(rtSettings.BinPath)
			binPath = &bp
		}
		openReq := LiveSessionOpen{
			SessionID:      req.Id,
			RuntimeID:      rtID,
			Cwd:            cwd,
			PermissionMode: protocol.SessionPermissionModeAsk,
			BinPath:        binPath,
			Env:            rtSettings.Env,
			Resume:         resumeID,
		}
		if cfg != nil {
			openReq.Model = cfg.Model
			openReq.Effort = cfg.Effort
			if cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
				openReq.PermissionMode = *cfg.PermissionMode
			}
		}
		if openReq.Model == nil && strings.TrimSpace(rtSettings.DefaultModel) != "" {
			dm := strings.TrimSpace(rtSettings.DefaultModel)
			openReq.Model = &dm
		}
		if openReq.Effort == nil && strings.TrimSpace(rtSettings.DefaultEffort) != "" {
			de := strings.TrimSpace(rtSettings.DefaultEffort)
			openReq.Effort = &de
		}
		writer := newSessionStreamWriter(a, req.Id, runID, nextSeq)
		var liveAtts []LiveAttachment
		if hasAttachments {
			liveAtts = a.resolveLiveAttachments(ctx, *req.Attachments)
		}
		turnReq := LiveTurnRequest{
			Open:        openReq,
			RunID:       runID,
			Prompt:      req.Text,
			Attachments: liveAtts,
		}
		a.tasks.Go("session-turn-"+req.Id+"-"+runID, func(taskCtx context.Context) {
			_ = live.SendTurn(taskCtx, turnReq, writer.sink())
		})
	}
	return nil
}

// SessionRespondPermission records a permission resolution event on a session.
func (a *Service) SessionRespondPermission(ctx context.Context, req protocol.SessionRespondPermissionInput) *protocol.ApiError {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return apiErr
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
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.RespondPermission(ctx, req.Id, req.RequestId, req.Decision, req.Message)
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
	var optionIDs []string
	if req.OptionIds != nil {
		for _, id := range *req.OptionIds {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				optionIDs = append(optionIDs, trimmed)
			}
		}
	}
	choice := req.OptionId
	if (choice == nil || strings.TrimSpace(*choice) == "") && len(optionIDs) > 0 {
		joined := strings.Join(optionIDs, ", ")
		choice = &joined
	}
	if (choice == nil || strings.TrimSpace(*choice) == "") && req.Text != nil && strings.TrimSpace(*req.Text) != "" {
		trimmed := strings.TrimSpace(*req.Text)
		choice = &trimmed
	}
	ev := protocol.NewSessionEvent(maxSeq+1, 1, a.nowMS(), protocol.SessionEventTypeInteractionResolved, req.RequestId)
	ev.Ok = &accepted
	ev.InteractionResolution = &protocol.SessionInteractionResolution{
		RequestId: req.RequestId,
		Accepted:  accepted,
		Choice:    choice,
	}
	if err := a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: req.Id,
		Events:    []protocol.SessionEvent{ev},
	}}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.RespondInteraction(ctx, req.Id, req.RequestId, req.OptionId, optionIDs, req.Text, !accepted)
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
	if err := a.sessionRepo.PutConfig(ctx, req.Id, next); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
		_ = live.SetConfig(ctx, req.Id, req.Model, req.Effort, req.PermissionMode)
	}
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
	fake := a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil {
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

// SessionRunCode executes a deterministic script request against a session and returns the output envelope.
func (a *Service) SessionRunCode(ctx context.Context, req protocol.SessionRunCodeInput) (protocol.SessionRunCodeResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionRunCodeResult{}, apiErr
	}
	if strings.TrimSpace(req.Script) == "" {
		return protocol.SessionRunCodeResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "script is required")
	}
	return protocol.SessionRunCodeResult{
		Id:            req.Id,
		TaskId:        core.PrefixedID("task"),
		OutputJson:    `{"ok":true}`,
		ExecutedSteps: 1,
		VirtualNowMs:  a.nowMS(),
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

// SessionApprovalList lists pending tool approvals, optionally filtered by session id.
func (a *Service) SessionApprovalList(ctx context.Context, req protocol.SessionApprovalListInput) []protocol.SessionApproval {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]protocol.SessionApproval, 0, len(a.approvals))
	for _, ap := range a.approvals {
		if req.Id != nil && *req.Id != "" && ap.Id != *req.Id {
			continue
		}
		out = append(out, ap)
	}
	return out
}

// SessionApprovalResolve resolves and removes a pending tool approval.
func (a *Service) SessionApprovalResolve(ctx context.Context, req protocol.SessionApprovalResolveInput) *protocol.ApiError {
	_ = ctx
	a.mu.Lock()
	defer a.mu.Unlock()
	next := make([]protocol.SessionApproval, 0, len(a.approvals))
	found := false
	for _, ap := range a.approvals {
		if ap.Id == req.Id && ap.TaskId == req.TaskId && ap.ToolCallId == req.ToolCallId {
			found = true
			continue
		}
		next = append(next, ap)
	}
	if !found {
		return protocol.NewApiError(protocol.BizCodeNotFound, "approval request not found")
	}
	a.approvals = next
	return nil
}

// EnqueueApproval adds a pending tool approval (used by runtime orchestration & tests).
func (a *Service) EnqueueApproval(ap protocol.SessionApproval) {
	a.mu.Lock()
	a.approvals = append(a.approvals, ap)
	a.mu.Unlock()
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
	rts := append([]string(nil), a.presets.RuntimeIDs...)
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

// SessionToView projects a persisted protocol.Session into a SessionsSlice SessionView.
func SessionToView(s protocol.Session) protocol.SessionView {
	pv := protocol.PhaseView{Tag: s.Phase.Tag}
	switch s.Phase.Tag {
	case protocol.PhaseKindWorking:
		if s.Phase.Working != nil {
			pv.Working = &protocol.PhaseWorkingView{
				Since:      s.Phase.Working.Since,
				QuietSince: s.Phase.Working.QuietSince,
				Retry:      s.Phase.Working.Retry,
				Doing: protocol.DoingView{
					Action:     s.Phase.Working.Doing.Action,
					Label:      s.Phase.Working.Doing.Label,
					ActionText: string(s.Phase.Working.Doing.Action),
				},
			}
		}
	case protocol.PhaseKindDone:
		pv.Done = &protocol.PhaseDone{}
	case protocol.PhaseKindFailed:
		pv.Failed = &protocol.PhaseFailed{}
	case protocol.PhaseKindClosed:
		pv.Closed = s.Phase.Closed
	default:
		pv.Tag = protocol.PhaseKindResting
		pv.Resting = &protocol.PhaseResting{}
	}
	v := protocol.SessionView{
		Id:              s.Id,
		Controller:      s.Controller,
		Role:            s.Role,
		Subject:         s.Subject,
		Mode:            s.Mode,
		Name:            s.Name,
		Profile:         s.Profile,
		Runtime:         s.Runtime,
		Brief:           s.Brief,
		Cwd:             s.Cwd,
		Policy:          s.Policy,
		Bindings:        protocol.NonNilSlice(s.Bindings),
		HiredAt:         s.HiredAt,
		Runs:            s.Runs,
		LastRun:         s.LastRun,
		Spent:           s.Spent,
		Subagents:       s.Subagents,
		ToolConnections: s.ToolConnections,
		Telemetry:       s.Telemetry,
		Machine:         s.Machine,
		Phase:           pv,
		PhaseText:       string(pv.Tag),
		FreeUser:        s.Controller == protocol.SessionControllerUser,
	}
	populateSessionProjectView(&v, s)
	if s.Subject != nil {
		switch s.Subject.Kind {
		case protocol.SessionSubjectKindIssue:
			id := s.Subject.Id
			v.Issue = &id
		case protocol.SessionSubjectKindChannel:
			id := s.Subject.Id
			v.Channel = &id
		case protocol.SessionSubjectKindWorkspace:
			if r := s.Subject.Repo; r != "" && v.Repo == nil {
				v.Repo = &r
			}
		case protocol.SessionSubjectKindProject:
			if id := s.Subject.Id; id != "" {
				v.ProjectId = &id
			}
		case protocol.SessionSubjectKindOrchestrator:
			v.Orchestrator = true
		}
	}
	return v
}
