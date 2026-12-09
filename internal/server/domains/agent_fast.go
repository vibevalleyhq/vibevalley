package domains

import (
	"context"
	"os"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

var cachedLocalHost = sync.OnceValue(func() string {
	host, _ := os.Hostname()
	if strings.TrimSpace(host) == "" {
		return "local"
	}
	return host
})

func (a *AgentService) ensureSessionExists(ctx context.Context, id string) *protocol.ApiError {
	exists, err := a.store.SQL.Session.Exists(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !exists {
		return protocol.NewApiError(protocol.BizCodeNotFound, "session not found")
	}
	return nil
}
