package server

import (
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

type routerDeps struct {
	*serverServices
	store     *serverEnv
	meta      *gateway.GatewayMeta
	debug     *DebugService
	remote    *gateway.RemoteManager
	projector *Projector
	orch      *Orchestration
}
