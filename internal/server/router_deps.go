package server

import (
	"vibevalley.dev/vibevalley/internal/server/domains"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	svcchannel "vibevalley.dev/vibevalley/internal/server/svc/channel"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
	svccron "vibevalley.dev/vibevalley/internal/server/svc/cron"
	svcgame "vibevalley.dev/vibevalley/internal/server/svc/game"
	svcmedia "vibevalley.dev/vibevalley/internal/server/svc/media"
	svcproject "vibevalley.dev/vibevalley/internal/server/svc/project"
	svcrepo "vibevalley.dev/vibevalley/internal/server/svc/repo"
	svcsetting "vibevalley.dev/vibevalley/internal/server/svc/setting"
	svcuser "vibevalley.dev/vibevalley/internal/server/svc/user"
	svcvoice "vibevalley.dev/vibevalley/internal/server/svc/voice"
)

type routerDeps struct {
	store     *domains.Store
	meta      *gateway.GatewayMeta
	setting   *svcsetting.Service
	provider  *svcsetting.ProviderService
	repo      *svcrepo.Service
	project   *svcproject.Service
	issue     *domains.IssueService
	channel   *svcchannel.Service
	connector *svcconnector.Service
	cron      *svccron.Service
	voice     *svcvoice.Service
	game      *svcgame.Service
	debug     *DebugService
	agent     *domains.AgentService
	note      *domains.NoteService
	media     *svcmedia.Service
	user      *svcuser.Service
	remote    *gateway.RemoteManager
	projector *Projector
	orch      *Orchestration
}
