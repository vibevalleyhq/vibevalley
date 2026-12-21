package agent

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
)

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
