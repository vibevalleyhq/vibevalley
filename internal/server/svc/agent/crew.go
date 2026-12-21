package agent

import (
	"context"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
	oarmcp "vibevalley.dev/vibevalley/pkg/oar/mcp"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func (a *Service) bindCrewHooks() {
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return
	}
	live.SetCrewHooks(
		func(sessionID string) {
			a.persistLiveCrewSnapshot(context.Background(), sessionID)
			a.notifySessionEvent(sessionID)
		},
		func(sessionID string, reports []sessionmodel.SubagentReport) {
			a.deliverIdleSubagentReports(context.Background(), sessionID, reports)
		},
	)
}

func (a *Service) persistLiveCrewSnapshot(ctx context.Context, sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || a.sessionRepo == nil {
		return
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return
	}
	if snap := live.CrewSnapshot(sid); snap != nil {
		_ = a.sessionRepo.PutCrew(ctx, sid, snap)
	}
}

func (a *Service) deliverIdleSubagentReports(ctx context.Context, sessionID string, reports []sessionmodel.SubagentReport) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || len(reports) == 0 || a.sessionRepo == nil {
		return
	}
	a.mu.Lock()
	live, fake := a.liveRuntime, a.fakeRuntime
	a.mu.Unlock()
	if live != nil && fake == nil && live.HasActiveTurn(sid) {
		return
	}
	cfg, _ := a.sessionRepo.Config(ctx, sid)
	runID := core.PrefixedID("run")
	var lastSeq int64
	prompts := make([]string, 0, len(reports))
	for _, rep := range reports {
		prompts = append(prompts, rep.FormatWakeupPrompt())
	}
	wakeupPrompt := strings.Join(prompts, "\n\n")

	s, err := a.sessionRepo.AppendTurn(ctx, sid, "", func(s *protocol.Session, seq int64) ([]protocol.SessionEvent, error) {
		if s.Phase.Tag == protocol.PhaseKindClosed {
			return nil, protocol.NewApiError(protocol.BizCodeSessionRefused, "session is closed")
		}
		now := a.nowMS()
		batch := make([]protocol.SessionEvent, 0, len(reports)+2)
		for i, rep := range reports {
			cp := rep
			evSeq := seq + int64(i)
			lastSeq = evSeq
			ev := protocol.NewSessionEvent(evSeq, 1, now+int64(i), protocol.SessionEventTypeSubagentReport, cp.Body)
			ev.Run = &runID
			ev.SubagentReport = &cp
			batch = append(batch, ev)
		}
		s.Runs++
		s.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
		if fake != nil {
			reply := fake.NextReply()
			assistEv := protocol.NewSessionEvent(lastSeq+1, 1, now+int64(len(reports)), protocol.SessionEventTypeAssistantMessage, reply)
			endEv := protocol.NewSessionEvent(lastSeq+2, 1, now+int64(len(reports))+1, protocol.SessionEventTypeRunEnd, string(protocol.OutcomeCompleted))
			assistEv.Run, endEv.Run = &runID, &runID
			batch = append(batch, assistEv, endEv)
			if reply != "" {
				s.Phase = protocol.NewPhaseResting()
				s.LastRun = &protocol.LastRun{Outcome: protocol.OutcomeCompleted, Summary: reply, At: now}
			}
		}
		return batch, nil
	})
	if err != nil || s == nil {
		return
	}
	a.notifySessionEvent(sid)
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	if live != nil && fake == nil {
		a.startLiveTurn(ctx, live, s, cfg, runID, lastSeq, protocol.SessionSendInput{Text: wakeupPrompt})
	}
}

// CrewMcpToolDefs returns the 8 canonical upstream `oar mcp` Crew delegation tool schemas.
func (a *Service) CrewMcpToolDefs() []oarmcp.ToolDef {
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return nil
	}
	return live.CrewMcpToolDefs()
}

// CallCrewMcpTool invokes one of the 8 `oar mcp` Crew delegation tools bound to sessionID.
func (a *Service) CallCrewMcpTool(
	ctx context.Context,
	sessionID string,
	toolName string,
	args json.RawMessage,
) (oarmcp.ToolCallResult, *oarmcp.RpcError) {
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return oarmcp.ErrorToolResult("live runtime bridge unavailable"), nil
	}
	var fallbackCwd string
	sid := strings.TrimSpace(sessionID)
	if sid != "" && a.sessionRepo != nil {
		if sess, err := a.sessionRepo.Get(ctx, sid); err == nil && sess != nil && sess.Cwd != nil {
			fallbackCwd = strings.TrimSpace(*sess.Cwd)
		}
	}
	res, rpcErr := live.CallCrewMcpTool(ctx, sid, fallbackCwd, toolName, args)
	a.persistLiveCrewSnapshot(ctx, sid)
	return res, rpcErr
}

func (a *Service) resolveCrewSnapshot(ctx context.Context, sessionID string) *protocol.SessionCrewSnapshot {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return nil
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live != nil {
		if snap := live.CrewSnapshot(sid); snap != nil {
			return snap
		}
	}
	if a.sessionRepo != nil {
		if persisted, err := a.sessionRepo.GetCrew(ctx, sid); err == nil && persisted != nil && len(persisted.Members) > 0 {
			return persisted
		}
	}
	return nil
}

// SessionCrew returns the live or persisted heterogeneous OAR Crew roster for req.Id.
func (a *Service) SessionCrew(ctx context.Context, req protocol.SessionCrewInput) (protocol.SessionCrewSnapshot, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionCrewSnapshot{}, apiErr
	}
	if snap := a.resolveCrewSnapshot(ctx, req.Id); snap != nil {
		return *snap, nil
	}
	return protocol.SessionCrewSnapshot{
		MaxConcurrent: 4,
		Members:       []sessionmodel.CrewMemberItem{},
	}, nil
}

// SessionCrewSend steers or sends a follow-up message to a spawned Crew subagent on req.Id.
func (a *Service) SessionCrewSend(ctx context.Context, req protocol.SessionCrewSendInput) (protocol.SessionCrewSendResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionCrewSendResult{}, apiErr
	}
	if strings.TrimSpace(req.MemberId) == "" || strings.TrimSpace(req.Message) == "" {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "memberId and message are required")
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "live runtime bridge unavailable")
	}
	res, err := live.CrewSend(ctx, req.Id, req.MemberId, req.Message, req.Mode)
	if err != nil {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	a.persistLiveCrewSnapshot(ctx, req.Id)
	a.notifySessionEvent(req.Id)
	return res, nil
}

// SessionCrewStop interrupts or closes a spawned Crew subagent on req.Id.
func (a *Service) SessionCrewStop(ctx context.Context, req protocol.SessionCrewStopInput) (protocol.SessionCrewStopResult, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionCrewStopResult{}, apiErr
	}
	if strings.TrimSpace(req.MemberId) == "" {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "memberId is required")
	}
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "live runtime bridge unavailable")
	}
	closeMember := req.Close != nil && *req.Close
	res, err := live.CrewStop(ctx, req.Id, req.MemberId, closeMember)
	if err != nil {
		return protocol.SessionCrewStopResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	a.persistLiveCrewSnapshot(ctx, req.Id)
	a.notifySessionEvent(req.Id)
	return res, nil
}
