package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
)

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
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.presets.RuntimePresets {
		if p.Id == norm && strings.TrimSpace(p.Label) != "" {
			return strings.TrimSpace(p.Label)
		}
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

	a.mu.Lock()
	live := a.liveRuntime
	fake := a.fakeRuntime
	a.mu.Unlock()

	if epochChanged {
		if (live != nil && fake == nil && live.HasActiveTurn(req.Id)) || s.Phase.Tag == protocol.PhaseKindWorking {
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

	if !epochChanged && live != nil && fake == nil {
		if err := live.SetConfig(ctx, req.Id, req.Model, req.Effort, req.PermissionMode, req.UserQuestions); err != nil {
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
		if live != nil && fake == nil {
			live.EvictIdleSession(req.Id)
		}
		if err := a.sessionRepo.RemoveExtra(ctx, req.Id); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if sessionMutated {
		if err := a.sessionRepo.Put(ctx, &s, false); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if err := a.sessionRepo.PutConfig(ctx, req.Id, next); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if epochChanged {
		a.appendEpochSwitchEvents(ctx, s.Id, curRT, nextRT, curMachine, nextMachine, s.Runs > 0)
	}
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	return nil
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
	return BuildSessionHandoff(targetRuntime, events, beforeSeq, defaultSessionHandoffMaxBytes)
}
