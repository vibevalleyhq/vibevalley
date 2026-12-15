package agent

import (
	"context"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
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
			a.notifySessionEvent(sessionID)
		},
		func(sessionID, reportText string) {
			if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(reportText) == "" {
				return
			}
			ctx := context.Background()
			if a.sessionRepo != nil {
				if sess, err := a.sessionRepo.Get(ctx, sessionID); err != nil || sess == nil || sess.Phase.Tag == protocol.PhaseKindClosed {
					return
				}
			}
			_ = a.SessionSend(ctx, protocol.SessionSendInput{
				Id:   sessionID,
				Text: reportText,
			})
			a.notifySessionEvent(sessionID)
		},
	)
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
	return live.CallCrewMcpTool(ctx, sid, fallbackCwd, toolName, args)
}

func (a *Service) liveCrewSnapshot(sessionID string) *protocol.SessionCrewSnapshot {
	a.mu.Lock()
	live := a.liveRuntime
	a.mu.Unlock()
	if live == nil || strings.TrimSpace(sessionID) == "" {
		return nil
	}
	return live.CrewSnapshot(sessionID)
}

// SessionCrew returns the live heterogeneous OAR Crew roster for req.Id.
func (a *Service) SessionCrew(ctx context.Context, req protocol.SessionCrewInput) (protocol.SessionCrewSnapshot, *protocol.ApiError) {
	if _, apiErr := a.SessionGet(ctx, req.Id); apiErr != nil {
		return protocol.SessionCrewSnapshot{}, apiErr
	}
	if snap := a.liveCrewSnapshot(req.Id); snap != nil {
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
	mode := ""
	if req.Mode != nil {
		mode = strings.TrimSpace(*req.Mode)
	}
	res, err := live.CrewSend(ctx, req.Id, req.MemberId, req.Message, mode)
	if err != nil {
		return protocol.SessionCrewSendResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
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
	a.notifySessionEvent(req.Id)
	return res, nil
}
