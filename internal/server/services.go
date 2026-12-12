package server

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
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
	"vibevalley.dev/vibevalley/internal/store"
)

// serverServices is the single immutable L4 assembly of all 13 isolated L3 services.
// It is shared across L4 fan-in components (App, Projector, Orchestration, Router) and
// is NEVER passed down into L3 services or smuggled through context.Context.
type serverServices struct {
	setting   *svcsetting.Service
	provider  *svcsetting.ProviderService
	repo      *svcrepo.Service
	project   *svcproject.Service
	user      *svcuser.Service
	game      *svcgame.Service
	issue     *svcissue.Service
	channel   *svcchannel.Service
	connector *svcconnector.Service
	cron      *svccron.Service
	voice     *svcvoice.Service
	note      *svcnote.Service
	media     *svcmedia.Service
	agent     *svcagent.Service
	computer  *computerTakeoverTracker
}

func remoteMachinesProvider(rtBridge *runtimebridge.Bridge) func() []protocol.Machine {
	return func() []protocol.Machine {
		infos := rtBridge.MachineList()
		out := make([]protocol.Machine, 0, len(infos))
		for _, info := range infos {
			if info.Here || info.Id == protocol.LocalMachineId {
				continue
			}
			plat := info.Platform
			st := info.Status
			rts := make([]string, 0, len(info.Runtimes))
			for _, rt := range info.Runtimes {
				if rt.Available {
					rts = append(rts, rt.Id)
				}
			}
			out = append(out, protocol.Machine{
				Id:       info.Id,
				Name:     info.Name,
				Here:     false,
				Online:   info.Status == protocol.MachineStatusOnline,
				JoinedAt: info.JoinedAt,
				Platform: &plat,
				Status:   &st,
				Runtimes: rts,
			})
		}
		return out
	}
}

func buildDebugSources(ctx context.Context, sqlSvc *store.Service, agentSvc *svcagent.Service) DebugSources {
	return DebugSources{
		Counts: func(c context.Context) debugproto.DebugStateCounts {
			cnt := func(tbl string) uint32 {
				n, _ := sqlSvc.Database.TableCount(c, tbl)
				return n
			}
			return debugproto.DebugStateCounts{
				Issues:    cnt("issue"),
				Sessions:  cnt("session"),
				Channels:  cnt("channel"),
				Agents:    cnt("agent"),
				Repos:     cnt("repo"),
				Notes:     cnt("note"),
				MediaJobs: cnt("media_job"),
			}
		},
		Runtimes: func() []debugproto.DebugRuntimeSummary {
			rts := agentSvc.RuntimeList(ctx)
			out := make([]debugproto.DebugRuntimeSummary, 0, len(rts))
			for _, rt := range rts {
				installed := rt.Installation.Status == protocol.InstallationStatusAvailable
				var ver *string
				if rt.Installation.Available != nil {
					ver = rt.Installation.Available.Version
				}
				out = append(out, debugproto.DebugRuntimeSummary{
					Id:        rt.Id,
					Name:      rt.Id,
					Installed: installed,
					Ready:     installed,
					Version:   ver,
				})
			}
			return out
		},
		Sessions: func() []debugproto.DebugGraphSession {
			ss := agentSvc.SessionList(ctx, protocol.SessionListInput{})
			out := make([]debugproto.DebugGraphSession, 0, len(ss))
			for _, s := range ss {
				out = append(out, debugproto.DebugGraphSession{
					SessionId: s.Id,
					Title:     s.Name,
					Runtime:   s.Runtime,
					Status:    string(s.Phase.Tag),
					Cwd:       s.Cwd,
					Kind:      debugproto.DebugTrajectoryKindIssueSession,
				})
			}
			return out
		},
	}
}
