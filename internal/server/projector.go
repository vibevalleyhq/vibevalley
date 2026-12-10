package server

import (
	"context"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	svcchannel "vibevalley.dev/vibevalley/internal/server/svc/channel"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
	svccron "vibevalley.dev/vibevalley/internal/server/svc/cron"
	svcgame "vibevalley.dev/vibevalley/internal/server/svc/game"
	svcissue "vibevalley.dev/vibevalley/internal/server/svc/issue"
	svcmedia "vibevalley.dev/vibevalley/internal/server/svc/media"
	svcproject "vibevalley.dev/vibevalley/internal/server/svc/project"
	svcrepo "vibevalley.dev/vibevalley/internal/server/svc/repo"
	svcuser "vibevalley.dev/vibevalley/internal/server/svc/user"
	svcvoice "vibevalley.dev/vibevalley/internal/server/svc/voice"
)

type projectorDeps struct {
	store     *serverEnv
	issues    *svcissue.Service
	repos     *svcrepo.Service
	projects  *svcproject.Service
	channels  *svcchannel.Service
	users     *svcuser.Service
	connector *svcconnector.Service
	voice     *svcvoice.Service
	crons     *svccron.Service
	media     *svcmedia.Service
	agents    *svcagent.Service
	game      *svcgame.Service
}

// Projector is the L4 single-source-of-truth read-model projector for all 6 StateFeed slices.
// L3 domain services remain horizontally isolated and never hold cross-domain references solely
// to project slices; they invoke store.SyncSlices(ctx, mask), which dispatches synchronously
// into Projector.Flush.
type Projector struct {
	d projectorDeps
}

func newProjector(d projectorDeps) *Projector {
	return &Projector{d: d}
}

// Flush synchronously projects and publishes every slice bit set in mask.
// When both Board and Sessions are requested together, issues and sessions are loaded once
// via core.PrepareSharedContextOwned to avoid duplicate SQLite reads.
func (p *Projector) Flush(ctx context.Context, mask protocol.SliceMask) {
	if p == nil || p.d.store == nil || p.d.store.SQL == nil || p.d.store.Feed == nil || mask.IsEmpty() {
		return
	}

	wantBoard := mask&protocol.SliceMaskBoard != 0 && p.d.issues != nil
	wantSessions := mask&protocol.SliceMaskSessions != 0 && p.d.agents != nil
	if wantBoard || wantSessions {
		rawSessions, _ := p.d.store.SQL.Session.All(ctx)
		if wantBoard {
			rawIssues, _ := p.d.store.SQL.Issue.ListBoardWindow(ctx, 200, nil)
			shared := core.PrepareSharedContextOwned(rawIssues, rawSessions, nil)

			var channels []protocol.Channel
			if p.d.channels != nil {
				channels = p.d.channels.List(ctx)
			}
			now := p.d.store.NowMS()
			slice := core.ProjectBoardSharedOwned(
				&shared,
				channels,
				nil,
				p.repoHealthInputs(ctx),
				&now,
				p.d.store.NextSliceSeq(),
			)
			p.d.store.Feed.PublishBoard(slice)
			rawSessions = shared.OverlaidSessions
		}

		if wantSessions {
			views := make([]protocol.SessionView, 0, len(rawSessions))
			for _, s := range rawSessions {
				views = append(views, svcagent.SessionToView(s))
			}
			var projects []protocol.Project
			if p.d.projects != nil {
				projects = p.d.projects.List(ctx)
			}
			p.d.store.Feed.PublishSessions(protocol.SessionsSlice{
				Seq:      p.d.store.NextSliceSeq(),
				Sessions: views,
				Machines: p.d.agents.MachineList(ctx),
				Projects: projects,
			})
		}
	}

	if mask&protocol.SliceMaskCollab != 0 && p.d.channels != nil {
		slice := p.BuildCollabSliceForActor(ctx, actor.SoloOwner(), p.d.store.NextSliceSeq())
		p.d.store.Feed.PublishCollab(slice)
	}

	if mask&protocol.SliceMaskInbox != 0 && p.d.channels != nil {
		slice := p.BuildInboxSliceForActor(ctx, actor.SoloOwner(), p.d.store.NextSliceSeq())
		p.d.store.Feed.PublishInbox(slice)
	}

	if mask&protocol.SliceMaskOps != 0 && (p.d.crons != nil || p.d.media != nil) {
		p.publishOps(ctx)
	}

	if mask&protocol.SliceMaskFarm != 0 && p.d.game != nil {
		p.d.game.PublishFarm(ctx)
	}
}

// BuildCollabSliceForActor projects a CollabSlice tailored to actor's visible channels,
// unread cursors, live connector statuses, and active team user directory.
func (p *Projector) BuildCollabSliceForActor(ctx context.Context, caller actor.Context, seq int64) protocol.CollabSlice {
	var channels []protocol.Channel
	if p.d.channels != nil {
		channels = p.d.channels.ListForActor(ctx, caller)
	}
	var unreadTotal int64
	unreadUnder := map[string]int64{}
	for _, ch := range channels {
		if ch.Unread != nil && *ch.Unread > 0 {
			unreadTotal += *ch.Unread
			unreadUnder[ch.Id] = *ch.Unread
		}
	}
	var conns []protocol.ConnectorStatus
	if p.d.connector != nil {
		conns = p.d.connector.Statuses(ctx)
	}
	var users []protocol.UserSummary
	if p.d.users != nil && p.d.users.IsTeamMode() {
		users = p.d.users.ListActiveSummaries(ctx)
	}
	return protocol.CollabSlice{
		Seq:  seq,
		Chat: &protocol.Chat{Channels: channels},
		ChannelSummary: protocol.ChannelSummary{
			UnreadTotal: unreadTotal,
			UnreadUnder: unreadUnder,
		},
		Connectors: conns,
		Users:      users,
	}
}

// BuildInboxSliceForActor projects an InboxSlice including live voice call state.
func (p *Projector) BuildInboxSliceForActor(_ context.Context, _ actor.Context, seq int64) protocol.InboxSlice {
	call := protocol.CallStateIdle
	reason := ""
	if p.d.voice != nil {
		call, reason = p.d.voice.State()
	}
	return protocol.InboxSlice{
		Seq:        seq,
		Items:      []protocol.InboxItem{},
		Call:       call,
		CallReason: reason,
	}
}

func (p *Projector) publishOps(ctx context.Context) {
	var views []protocol.CronView
	if p.d.crons != nil {
		items := p.d.crons.List(ctx)
		views = make([]protocol.CronView, 0, len(items))
		now := p.d.store.NowMS()
		for _, it := range items {
			views = append(views, svccron.View(it, now))
		}
	} else {
		views = []protocol.CronView{}
	}
	var jobs *[]protocol.MediaJob
	var summary protocol.MediaSummary
	if p.d.media != nil {
		j, s := p.d.media.OpsSnapshot(ctx)
		jobs = &j
		summary = s
	}
	p.d.store.Feed.PublishOps(protocol.OpsSlice{
		Seq:          p.d.store.NextSliceSeq(),
		Crons:        views,
		Media:        jobs,
		MediaSummary: summary,
	})
}

func (p *Projector) repoHealthInputs(ctx context.Context) []core.RepoHealthInput {
	if p.d.repos == nil {
		return nil
	}
	list := p.d.repos.List(ctx)
	out := make([]core.RepoHealthInput, 0, len(list))
	for _, item := range list {
		out = append(out, core.RepoHealthInput{Name: item.Name, LastCommitAt: item.Last})
	}
	return out
}
