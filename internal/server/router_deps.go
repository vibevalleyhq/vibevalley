package server

import (
	"vibevalley.dev/vibevalley/internal/server/gateway"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	svcchannel "vibevalley.dev/vibevalley/internal/server/svc/channel"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
	svccron "vibevalley.dev/vibevalley/internal/server/svc/cron"
	svcgame "vibevalley.dev/vibevalley/internal/server/svc/game"
	svcissue "vibevalley.dev/vibevalley/internal/server/svc/issue"
	svcmedia "vibevalley.dev/vibevalley/internal/server/svc/media"
	svcnote "vibevalley.dev/vibevalley/internal/server/svc/note"
	svcproject "vibevalley.dev/vibevalley/internal/server/svc/project"
	svcrepo "vibevalley.dev/vibevalley/internal/server/svc/repo"
	svcsetting "vibevalley.dev/vibevalley/internal/server/svc/setting"
	svcuser "vibevalley.dev/vibevalley/internal/server/svc/user"
	svcvoice "vibevalley.dev/vibevalley/internal/server/svc/voice"
)

type routerDeps struct {
	store     *serverEnv
	meta      *gateway.GatewayMeta
	setting   *svcsetting.Service
	provider  *svcsetting.ProviderService
	repo      *svcrepo.Service
	project   *svcproject.Service
	issue     *svcissue.Service
	channel   *svcchannel.Service
	connector *svcconnector.Service
	cron      *svccron.Service
	voice     *svcvoice.Service
	game      *svcgame.Service
	debug     *DebugService
	agent     *svcagent.Service
	note      *svcnote.Service
	media     *svcmedia.Service
	user      *svcuser.Service
	remote    *gateway.RemoteManager
	projector *Projector
	orch      *Orchestration
}
