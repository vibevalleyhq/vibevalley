package agent

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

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
