package agent

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func derefTrim(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func normalizeSessionMachine(m *string) string {
	if v := derefTrim(m); v != "" {
		return v
	}
	return protocol.LocalMachineId
}

func cleanOptConfigPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func (a *Service) runtimeDisplayLabel(id string) string {
	norm := NormalizeRuntimeAlias(id)
	if label := strings.TrimSpace(runtimeLabel(norm, "zh")); label != "" {
		return label
	}
	if norm != "" {
		return norm
	}
	return id
}

func (a *Service) validateTargetRuntimeAndMachine(ctx context.Context, runtimeID, machineID string) *protocol.ApiError {
	normRT := NormalizeRuntimeAlias(runtimeID)
	if normRT == "" {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	if machineID == "" || machineID == protocol.LocalMachineId {
		return nil
	}
	for _, m := range a.MachineList(ctx) {
		if m.Id != machineID {
			continue
		}
		if !m.Online {
			return protocol.NewApiError(protocol.BizCodeRuntimeRefused, fmt.Sprintf("machine %q is offline", machineID))
		}
		if len(m.Runtimes) > 0 {
			found := slices.ContainsFunc(m.Runtimes, func(r string) bool {
				return strings.EqualFold(NormalizeRuntimeAlias(r), normRT)
			})
			if !found {
				return protocol.NewApiError(protocol.BizCodeRuntimeRefused, fmt.Sprintf("runtime %q is not available on machine %q", normRT, machineID))
			}
		}
		return nil
	}
	return protocol.NewApiError(protocol.BizCodeInvalidInput, fmt.Sprintf("machine %q is not registered", machineID))
}

func (a *Service) buildWorkspaceSnapshot(ctx context.Context, s protocol.Session) protocol.SessionWorkspace {
	cfg, _ := a.sessionRepo.Config(ctx, s.Id)
	permMode := s.Policy.PermissionMode
	if permMode == "" {
		permMode = protocol.SessionPermissionModeBypass
	}
	hostQuestions := true
	ws := protocol.SessionWorkspace{
		Id:             s.Id,
		Session:        s,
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
		if cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
			ws.PermissionMode = *cfg.PermissionMode
		}
	}
	if (ws.Title == nil || strings.TrimSpace(*ws.Title) == "") && !isDefaultSessionName(s.Name, s.Runtime) {
		tCopy := s.Name
		ws.Title = &tCopy
	}
	return ws
}

// SessionSetConfigWorkspace updates session runtime, machine, model, effort, permissionMode,
// and userQuestions, returning the updated canonical SessionWorkspace.
func (a *Service) SessionSetConfigWorkspace(ctx context.Context, req protocol.SessionSetConfigInput) (protocol.SessionWorkspace, *protocol.ApiError) {
	if err := a.SessionSetConfig(ctx, req); err != nil {
		return protocol.SessionWorkspace{}, err
	}
	s, err := a.SessionGet(ctx, req.Id)
	if err != nil {
		return protocol.SessionWorkspace{}, err
	}
	return a.buildWorkspaceSnapshot(ctx, s), nil
}

// SessionSetConfig updates session runtime, machine, model, effort, permission mode, and userQuestions in SQL.
// When `runtime` or `machineId` changes on an idle session, the previous native process and resumption pointer
// are retired cleanly so the next turn opens a fresh epoch seeded with a canonical `<session_handoff>` prelude.
func (a *Service) SessionSetConfig(ctx context.Context, req protocol.SessionSetConfigInput) *protocol.ApiError {
	s, apiErr := a.SessionGet(ctx, req.Id)
	if apiErr != nil {
		return apiErr
	}
	cfg, err := a.sessionRepo.Config(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}

	curRT := NormalizeRuntimeAlias(s.Runtime)
	if curRT == "" {
		curRT = "antigravity"
	}
	nextRT := curRT
	if req.Runtime != nil {
		cand := NormalizeRuntimeAlias(*req.Runtime)
		if cand == "" {
			return protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime cannot be empty")
		}
		nextRT = cand
	}

	curMachine := protocol.LocalMachineId
	if s.Machine != nil && strings.TrimSpace(*s.Machine) != "" {
		curMachine = strings.TrimSpace(*s.Machine)
	}
	nextMachine := curMachine
	if req.MachineId != nil {
		cand := strings.TrimSpace(*req.MachineId)
		if cand == "" {
			cand = protocol.LocalMachineId
		}
		nextMachine = cand
	}

	runtimeChanged := !strings.EqualFold(curRT, nextRT)
	machineChanged := curMachine != nextMachine
	epochChanged := runtimeChanged || machineChanged

	rt := a.runtimePort()

	if epochChanged {
		if (rt != nil && rt.HasActiveTurn(req.Id)) || s.Phase.Tag == protocol.PhaseKindWorking {
			return protocol.NewApiError(protocol.BizCodeSessionRefused, "cannot switch runtime or machine while a turn is running")
		}
		if vErr := a.validateTargetRuntimeAndMachine(ctx, nextRT, nextMachine); vErr != nil {
			return vErr
		}
	}

	next := store.SessionConfig{}
	if cfg != nil {
		next = *cfg
	}
	if runtimeChanged {
		// Prevent stale model/effort IDs from the previous runtime from leaking into the incoming runtime
		// unless the caller explicitly supplied new values in this request.
		next.Model = nil
		next.Effort = nil
	}
	if req.Model != nil {
		next.Model = cleanOptConfigPtr(req.Model)
	}
	if req.Effort != nil {
		next.Effort = cleanOptConfigPtr(req.Effort)
	}
	if req.PermissionMode != nil {
		next.PermissionMode = req.PermissionMode
	}
	if req.UserQuestions != nil {
		next.UserQuestions = req.UserQuestions
	}

	if !epochChanged && rt != nil {
		if err := rt.SetConfig(ctx, req.Id, req.Model, req.Effort, req.PermissionMode, req.UserQuestions); err != nil {
			return protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
	}

	sessionMutated := false
	if req.PermissionMode != nil && *req.PermissionMode != "" && s.Policy.PermissionMode != *req.PermissionMode {
		s.Policy.PermissionMode = *req.PermissionMode
		sessionMutated = true
	}
	if runtimeChanged {
		hasExplicitTitle := next.Title != nil && strings.TrimSpace(*next.Title) != ""
		if !hasExplicitTitle && isDefaultSessionName(s.Name, curRT) {
			s.Name = nextRT
		}
		s.Runtime = nextRT
		// If the session was bound to a runtime-specific profile that does not match nextRT, detach it
		// so profile model/persona overrides for the old runtime do not leak into the new runtime.
		if s.Profile != nil && strings.TrimSpace(*s.Profile) != "" {
			a.mu.Lock()
			prof, ok := a.getAgentLocked(strings.TrimSpace(*s.Profile))
			a.mu.Unlock()
			if ok && prof != nil && prof.Runtime != "" && !strings.EqualFold(NormalizeRuntimeAlias(prof.Runtime), nextRT) {
				s.Profile = nil
			}
		}
		sessionMutated = true
	}
	if machineChanged {
		mCopy := nextMachine
		s.Machine = &mCopy
		sessionMutated = true
	}

	if epochChanged {
		if apiErr := a.commitEpochSwitch(ctx, &s, next, curRT, nextRT, curMachine, nextMachine); apiErr != nil {
			return apiErr
		}
		return nil
	}
	if sessionMutated {
		if err := a.sessionRepo.Put(ctx, &s, false); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if err := a.sessionRepo.PutConfig(ctx, req.Id, next); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// commitEpochSwitch is the single runtime/machine lease transition kernel:
// it evicts the idle runtime process, clears the replaceable `agent_session` lease,
// persists updated session & config rows, and appends switch/cleanup events so the
// next turn automatically seeds `<session_handoff>` from `session_event`.
func (a *Service) commitEpochSwitch(
	ctx context.Context,
	s *protocol.Session,
	nextCfg store.SessionConfig,
	prevRT, nextRT, prevMachine, nextMachine string,
) *protocol.ApiError {
	if rt := a.runtimePort(); rt != nil {
		rt.EvictIdleSession(s.Id)
	}
	if err := a.sessionRepo.RemoveExtra(ctx, s.Id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := a.sessionRepo.Put(ctx, s, false); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := a.sessionRepo.PutConfig(ctx, s.Id, nextCfg); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	a.appendEpochSwitchEvents(ctx, s.Id, prevRT, nextRT, prevMachine, nextMachine, s.Runs > 0)
	return nil
}

func (a *Service) rebindBotSessionIdle(
	ctx context.Context,
	s *protocol.Session,
	ag protocol.Agent,
	repoName, cwd, machineID string,
	syncRepo bool,
) bool {
	if s == nil || a.sessionRepo == nil || s.Phase.Tag == protocol.PhaseKindClosed {
		return false
	}
	rt := a.runtimePort()
	if (rt != nil && rt.HasActiveTurn(s.Id)) || s.Phase.Tag == protocol.PhaseKindWorking {
		return false
	}
	curRT := NormalizeRuntimeAlias(s.Runtime)
	targetRT := NormalizeRuntimeAlias(ag.Runtime)
	if targetRT == "" {
		targetRT = curRT
	}
	if targetRT == "" {
		targetRT = a.defaultChannelRuntime()
	}
	curMachine := normalizeSessionMachine(s.Machine)
	targetMachine := cmp.Or(strings.TrimSpace(machineID), curMachine, protocol.LocalMachineId)

	cfg, _ := a.sessionRepo.Config(ctx, s.Id)
	nextCfg := store.SessionConfig{}
	if cfg != nil {
		nextCfg = *cfg
	}
	targetModel := cleanOptConfigPtr(&ag.Model)
	targetEffort := cleanOptConfigPtr(&ag.Effort)

	runtimeChanged := !strings.EqualFold(curRT, targetRT)
	machineChanged := curMachine != targetMachine
	epochChanged := runtimeChanged || machineChanged

	sessionDirty := false
	cfgDirty := false
	if runtimeChanged {
		s.Runtime = targetRT
		sessionDirty = true
	}
	if machineChanged {
		mCopy := targetMachine
		s.Machine = &mCopy
		sessionDirty = true
	}
	if trimmedCwd := strings.TrimSpace(cwd); trimmedCwd != "" && (s.Cwd == nil || *s.Cwd != trimmedCwd) {
		cCopy := trimmedCwd
		s.Cwd = &cCopy
		sessionDirty = true
	}
	if syncRepo && updateSessionChannelRepo(s, strings.TrimSpace(repoName)) {
		sessionDirty = true
	}
	if !optStringEqual(nextCfg.Model, targetModel) {
		nextCfg.Model = targetModel
		cfgDirty = true
	}
	if !optStringEqual(nextCfg.Effort, targetEffort) {
		nextCfg.Effort = targetEffort
		cfgDirty = true
	}

	if epochChanged {
		if err := a.commitEpochSwitch(ctx, s, nextCfg, curRT, targetRT, curMachine, targetMachine); err != nil {
			return false
		}
		return true
	}
	if sessionDirty {
		_ = a.sessionRepo.Put(ctx, s, false)
	}
	if cfgDirty {
		_ = a.sessionRepo.PutConfig(ctx, s.Id, nextCfg)
	}
	return sessionDirty || cfgDirty
}

func updateSessionChannelRepo(s *protocol.Session, wantRepo string) bool {
	if sessionPolicyRepo(s) == wantRepo {
		return false
	}
	var primaryRepo *string
	bindings := make([]protocol.ContextRef, 0, 2)
	if s.Subject != nil && s.Subject.Kind == protocol.SessionSubjectKindChannel && s.Subject.Id != "" {
		bindings = append(bindings, protocol.ContextRefChannel(s.Subject.Id))
	}
	if wantRepo != "" {
		rCopy := wantRepo
		primaryRepo = &rCopy
		bindings = append(bindings, protocol.ContextRefRepository(rCopy))
	}
	s.Policy.Repo = primaryRepo
	s.Bindings = bindings
	return true
}

func (a *Service) findExistingBotSession(ctx context.Context, spec BotSessionSpec, repoName, machineID string) *protocol.Session {
	if a.sessionRepo == nil {
		return nil
	}
	isUsable := func(s *protocol.Session) bool {
		return s != nil &&
			s.Phase.Tag != protocol.PhaseKindClosed &&
			s.Archived == nil &&
			s.Profile != nil && strings.EqualFold(strings.TrimSpace(*s.Profile), spec.Agent.Id) &&
			s.Subject != nil && s.Subject.Kind == spec.Subject.Kind && s.Subject.Id == spec.Subject.Id
	}
	if existingID := strings.TrimSpace(spec.ExistingSessionID); existingID != "" {
		if existing, err := a.sessionRepo.Get(ctx, existingID); err == nil && isUsable(existing) {
			return existing
		}
	}
	switch spec.Subject.Kind {
	case protocol.SessionSubjectKindChannel:
		if cid := a.FindChannelSession(ctx, spec.Subject.Id, spec.Agent.Id, repoName, machineID); cid != "" {
			if existing, err := a.sessionRepo.Get(ctx, cid); err == nil && isUsable(existing) {
				return existing
			}
		}
	case protocol.SessionSubjectKindIssue:
		if list, err := a.sessionRepo.ListByOwner(ctx, "issue", spec.Subject.Id); err == nil {
			for i := range list {
				if isUsable(&list[i]) {
					return &list[i]
				}
			}
		}
		if existing, err := a.sessionRepo.Get(ctx, fmt.Sprintf("sess_iss_%s_%s", spec.Subject.Id, spec.Agent.Id)); err == nil && isUsable(existing) {
			return existing
		}
	}
	return nil
}

// EnsureBotSession opens, reuses, or rebinds in place the canonical VibeValley Session
// (`owner_type` = "channel" or "issue") bound to spec.Agent, preserving `sess_*` identity
// and retiring stale external `agent_session` leases whenever runtime or machine changes.
func (a *Service) EnsureBotSession(ctx context.Context, spec BotSessionSpec) (string, *protocol.ApiError) {
	if spec.Subject.Kind != protocol.SessionSubjectKindChannel && spec.Subject.Kind != protocol.SessionSubjectKindIssue {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "bot session subject must be channel or issue")
	}
	spec.Subject.Id = strings.TrimSpace(spec.Subject.Id)
	spec.Agent.Id = strings.TrimSpace(spec.Agent.Id)
	if spec.Subject.Id == "" || spec.Agent.Id == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "bot session subject id and agent id are required")
	}
	rt := NormalizeRuntimeAlias(spec.Agent.Runtime)
	if rt == "" {
		rt = a.defaultChannelRuntime()
	}
	repoName := strings.TrimSpace(spec.RepoName)
	cwd := cmp.Or(strings.TrimSpace(spec.Cwd), strings.TrimSpace(spec.Agent.Workdir))
	machineID := cmp.Or(strings.TrimSpace(spec.MachineID), derefTrim(spec.Agent.MachineId), protocol.LocalMachineId)

	if existing := a.findExistingBotSession(ctx, spec, repoName, machineID); existing != nil {
		spec.Agent.Runtime = rt
		a.rebindBotSessionIdle(ctx, existing, spec.Agent, repoName, cwd, machineID, spec.Subject.Kind == protocol.SessionSubjectKindChannel)
		return existing.Id, nil
	}

	role := spec.Agent.Role
	if role == "" {
		role = protocol.AgentRoleWorker
	}
	var id string
	var controller protocol.SessionController
	var mode protocol.SessionMode
	var bindings []protocol.ContextRef
	var permMode protocol.SessionPermissionMode
	if spec.Subject.Kind == protocol.SessionSubjectKindChannel {
		id = xid.Prefixed("sess")
		controller = protocol.SessionControllerChannel
		mode = protocol.SessionModeInteractive
		bindings = []protocol.ContextRef{protocol.ContextRefChannel(spec.Subject.Id)}
		if repoName != "" {
			bindings = append(bindings, protocol.ContextRefRepository(repoName))
		}
		permMode = cmp.Or(spec.PermissionMode, defaultChannelPermissionMode(repoName, cwd))
	} else {
		id = fmt.Sprintf("sess_iss_%s_%s", spec.Subject.Id, spec.Agent.Id)
		controller = protocol.SessionControllerIssueBoard
		mode = protocol.SessionModeExecute
		bindings = []protocol.ContextRef{}
		permMode = cmp.Or(spec.PermissionMode, protocol.SessionPermissionModeAcceptEdits)
	}
	var primaryRepo *string
	if repoName != "" {
		rCopy := repoName
		primaryRepo = &rCopy
	}
	var cwdPtr *string
	if cwd != "" {
		cCopy := cwd
		cwdPtr = &cCopy
	}
	title := cmp.Or(strings.TrimSpace(spec.Title), strings.TrimSpace(spec.Agent.Name), spec.Agent.Id)
	profileID := spec.Agent.Id
	machine := machineID
	subj := spec.Subject
	sess := protocol.Session{
		Id:         id,
		Controller: controller,
		Role:       &role,
		Subject:    &subj,
		Mode:       &mode,
		Name:       title,
		Profile:    &profileID,
		Runtime:    rt,
		Cwd:        cwdPtr,
		Policy:     protocol.ExecutionPolicyDirectCwd(primaryRepo, permMode),
		Bindings:   bindings,
		HiredAt:    a.nowMS(),
		Machine:    &machine,
		Phase:      protocol.NewPhaseResting(),
	}
	if err := a.sessionRepo.Put(ctx, &sess, false); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_ = a.sessionRepo.PutConfig(ctx, id, store.SessionConfig{
		Title:          &title,
		Model:          cleanOptConfigPtr(&spec.Agent.Model),
		Effort:         cleanOptConfigPtr(&spec.Agent.Effort),
		PermissionMode: &permMode,
	})
	return id, nil
}

func (a *Service) syncBotBoundSessions(ctx context.Context, ag protocol.Agent) {
	if a.sessionRepo == nil {
		return
	}
	sessions, err := a.sessionRepo.All(ctx)
	if err != nil {
		return
	}
	for i := range sessions {
		s := &sessions[i]
		if s.Phase.Tag == protocol.PhaseKindClosed || s.Profile == nil || !strings.EqualFold(strings.TrimSpace(*s.Profile), ag.Id) {
			continue
		}
		if s.Subject == nil || (s.Subject.Kind != protocol.SessionSubjectKindChannel && s.Subject.Kind != protocol.SessionSubjectKindIssue) {
			continue
		}
		a.rebindBotSessionIdle(ctx, s, ag, sessionPolicyRepo(s), "", normalizeSessionMachine(s.Machine), false)
	}
}

func (a *Service) detachDeletedBotSessions(ctx context.Context, botID string) {
	if a.sessionRepo == nil {
		return
	}
	sessions, err := a.sessionRepo.All(ctx)
	if err != nil {
		return
	}
	for i := range sessions {
		s := &sessions[i]
		if s.Profile == nil || !strings.EqualFold(strings.TrimSpace(*s.Profile), botID) {
			continue
		}
		s.Profile = nil
		_ = a.sessionRepo.Put(ctx, s, false)
	}
}

func (a *Service) buildLiveSessionOpen(
	ctx context.Context,
	s *protocol.Session,
	cfg *store.SessionConfig,
	prof *protocol.Agent,
	startSeq int64,
	defaultPerm protocol.SessionPermissionMode,
	forceQuestions *bool,
	appendSys *string,
	includeMCPURL bool,
) LiveSessionOpen {
	rtID := NormalizeRuntimeAlias(s.Runtime)
	a.mu.Lock()
	rtSettings := a.runtimeSettings[rtID]
	mcpURLFn := a.mcpURL
	a.mu.Unlock()

	var resumeID *string
	if extra, err := a.sessionRepo.Extra(ctx, s.Id); err == nil && extra != nil && extra.AgentSession != nil {
		if rid := strings.TrimSpace(*extra.AgentSession); rid != "" {
			resumeID = &rid
		}
	}
	cwd := derefTrim(s.Cwd)
	if cwd == "" && prof != nil {
		cwd = strings.TrimSpace(prof.Workdir)
	}
	var binPath *string
	if bp := strings.TrimSpace(rtSettings.BinPath); bp != "" {
		binPath = &bp
	}
	envVars := make(map[string]string, len(rtSettings.Env)+1)
	maps.Copy(envVars, rtSettings.Env)
	if prof != nil {
		maps.Copy(envVars, prof.Env)
	}
	if includeMCPURL && mcpURLFn != nil {
		if u := strings.TrimSpace(mcpURLFn()); u != "" {
			envVars["VIBEVALLEY_MCP_URL"] = u
		}
	}
	sessID := s.Id
	openReq := LiveSessionOpen{
		SessionID:          sessID,
		MachineID:          normalizeSessionMachine(s.Machine),
		RuntimeID:          rtID,
		Cwd:                cwd,
		PermissionMode:     defaultPerm,
		UserQuestions:      forceQuestions,
		BinPath:            binPath,
		Env:                envVars,
		Resume:             resumeID,
		AppendSystemPrompt: appendSys,
	}
	if startSeq > 1 {
		openReq.HandoffContext = func() string {
			return a.buildSessionHandoffForTurn(context.Background(), sessID, rtID, startSeq)
		}
	}
	if cfg != nil && forceQuestions == nil {
		openReq.UserQuestions = cfg.UserQuestions
	}
	if prof != nil && len(prof.McpServers) > 0 {
		openReq.McpServers = slices.Clone(prof.McpServers)
	}
	applyLiveModelAndEffortDefaults(&openReq, cfg, prof, rtSettings)
	return openReq
}

func firstNonEmptyOpt(values ...string) *string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return &trimmed
		}
	}
	return nil
}

func applyLiveModelAndEffortDefaults(openReq *LiveSessionOpen, cfg *store.SessionConfig, prof *protocol.Agent, rtSettings protocol.RuntimeSettings) {
	if cfg != nil {
		openReq.Model = cfg.Model
		openReq.Effort = cfg.Effort
		if cfg.PermissionMode != nil && *cfg.PermissionMode != "" {
			openReq.PermissionMode = *cfg.PermissionMode
		}
	}
	var profModel, profEffort string
	if prof != nil {
		profModel, profEffort = prof.Model, prof.Effort
	}
	if openReq.Model == nil {
		openReq.Model = firstNonEmptyOpt(profModel, rtSettings.DefaultModel)
	}
	if openReq.Effort == nil {
		openReq.Effort = firstNonEmptyOpt(profEffort, rtSettings.DefaultEffort)
	}
}

// appendEpochSwitchEvents closes out any dangling permission/question cards from the retired
// runtime process and records a timeline notice when switching an already-started conversation.
func (a *Service) appendEpochSwitchEvents(
	ctx context.Context,
	sessionID, prevRT, nextRT, prevMachine, nextMachine string,
	hasHistory bool,
) {
	tail, err := a.sessionRepo.ListEventsTail(ctx, sessionID, "", 200)
	if err != nil {
		return
	}
	maxSeq, err := a.sessionRepo.MaxEventSeq(ctx, sessionID)
	if err != nil {
		return
	}
	if maxSeq == 0 && !hasHistory {
		return
	}

	resolvedPerm := make(map[string]bool)
	resolvedAsk := make(map[string]bool)
	for _, ev := range tail {
		switch ev.Type {
		case protocol.SessionEventTypePermissionResolved:
			if ev.Permission != nil && ev.Permission.RequestId != "" {
				resolvedPerm[ev.Permission.RequestId] = true
			}
		case protocol.SessionEventTypeInteractionResolved:
			if ev.InteractionResolution != nil && ev.InteractionResolution.RequestId != "" {
				resolvedAsk[ev.InteractionResolution.RequestId] = true
			}
		}
	}

	now := a.nowMS()
	nextSeq := maxSeq + 1
	var batch []protocol.SessionEvent

	denied := false
	cancelReason := "runtime switched"
	for _, ev := range tail {
		if ev.Type == protocol.SessionEventTypePermissionRequest && ev.Permission != nil {
			rid := strings.TrimSpace(ev.Permission.RequestId)
			if rid == "" || resolvedPerm[rid] {
				continue
			}
			resolvedPerm[rid] = true
			resEv := protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypePermissionResolved, string(protocol.SessionPermissionDecisionDeny))
			resEv.Ok = &denied
			permCopy := protocol.SessionPermissionRequest{
				RequestId: rid,
				Tool:      ev.Permission.Tool,
				Summary:   ev.Permission.Summary,
			}
			resEv.Permission = &permCopy
			resEv.Input = core.OptString(rid)
			resEv.Output = &cancelReason
			batch = append(batch, resEv)
			nextSeq++
		} else if ev.Type == protocol.SessionEventTypeInteractionRequest && ev.Interaction != nil {
			rid := strings.TrimSpace(ev.Interaction.RequestId)
			if rid == "" || resolvedAsk[rid] {
				continue
			}
			resolvedAsk[rid] = true
			resEv := protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypeInteractionResolved, rid)
			resEv.Ok = &denied
			resEv.InteractionResolution = &protocol.SessionInteractionResolution{
				RequestId: rid,
				Accepted:  false,
			}
			batch = append(batch, resEv)
			nextSeq++
		}
	}

	if maxSeq > 0 || hasHistory {
		notice := a.formatEpochSwitchNotice(prevRT, nextRT, prevMachine, nextMachine)
		if notice != "" {
			batch = append(batch, protocol.NewSessionEvent(nextSeq, 1, now, protocol.SessionEventTypeHookNotice, notice))
		}
	}
	if len(batch) > 0 {
		_ = a.sessionRepo.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
			SessionID: sessionID,
			Events:    batch,
		}})
	}
}

func (a *Service) formatEpochSwitchNotice(prevRT, nextRT, prevMachine, nextMachine string) string {
	rtChanged := !strings.EqualFold(prevRT, nextRT)
	mChanged := prevMachine != nextMachine
	prevLabel := a.runtimeDisplayLabel(prevRT)
	nextLabel := a.runtimeDisplayLabel(nextRT)
	switch {
	case rtChanged && mChanged:
		return fmt.Sprintf("Switched runtime: %s (%s) → %s (%s) · context handoff ready", prevLabel, prevMachine, nextLabel, nextMachine)
	case rtChanged:
		return fmt.Sprintf("Switched runtime: %s → %s · context handoff ready", prevLabel, nextLabel)
	case mChanged:
		return fmt.Sprintf("Switched machine: %s → %s (%s) · context handoff ready", prevMachine, nextMachine, nextLabel)
	default:
		return ""
	}
}

// buildSessionHandoffForTurn loads persisted session events prior to startSeq and renders
// a bounded `<session_handoff>` prelude when starting a fresh native process mid-conversation.
func (a *Service) buildSessionHandoffForTurn(ctx context.Context, sessionID, targetRuntime string, beforeSeq int64) string {
	if beforeSeq <= 1 {
		return ""
	}
	events, err := a.sessionRepo.ListEventsBefore(ctx, sessionID, "", beforeSeq, 400)
	if err != nil || len(events) == 0 {
		return ""
	}
	return buildSessionHandoff(targetRuntime, events, beforeSeq, defaultSessionHandoffMaxBytes)
}
