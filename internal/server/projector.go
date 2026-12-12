package server

import (
	"context"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	svccron "vibevalley.dev/vibevalley/internal/server/svc/cron"
)

// Projector is the L4 single-source-of-truth read-model projector for all 6 StateFeed slices.
// All 13 L3 services remain horizontally isolated and invoke SyncSlices(ctx, mask), which
// dispatches synchronously into Projector.Flush.
type Projector struct {
	env  *serverEnv
	svcs *serverServices
}

func newProjector(env *serverEnv, svcs *serverServices) *Projector {
	return &Projector{env: env, svcs: svcs}
}

// Flush synchronously projects and publishes every slice bit set in mask.
// When both Board and Sessions are requested together, issues and sessions are loaded once
// via core.PrepareSharedContextOwned to avoid duplicate SQLite reads.
func (p *Projector) Flush(ctx context.Context, mask protocol.SliceMask) {
	if p == nil || p.env == nil || p.env.SQL == nil || p.env.Feed == nil || p.svcs == nil || mask.IsEmpty() {
		return
	}

	wantBoard := mask&protocol.SliceMaskBoard != 0 && p.svcs.issue != nil
	wantSessions := mask&protocol.SliceMaskSessions != 0 && p.svcs.agent != nil
	if wantBoard || wantSessions {
		rawSessions, _ := p.env.SQL.Session.All(ctx)
		if wantBoard {
			rawIssues, _ := p.env.SQL.Issue.ListBoardWindow(ctx, core.BoardKeepClosedIssues, nil)
			dbCounts, _, countErr := p.env.SQL.Issue.CountByEffectiveStatus(ctx)
			shared := core.PrepareSharedContextOwned(rawIssues, rawSessions, nil)

			var channels []protocol.Channel
			if p.svcs.channel != nil {
				channels = p.svcs.channel.List(ctx)
			}
			now := p.env.NowMS()
			slice := core.ProjectBoardSharedOwned(
				&shared,
				channels,
				nil,
				p.repoHealthInputs(ctx),
				&now,
				p.env.NextSliceSeq(),
			)
			if countErr == nil {
				slice.TotalByStatus, slice.TotalIssues = mergeBoardStatusTotals(slice.Issues, dbCounts)
			}
			p.env.Feed.PublishBoard(slice)
			rawSessions = shared.OverlaidSessions
		}

		if wantSessions {
			views := make([]protocol.SessionView, 0, len(rawSessions))
			for _, s := range rawSessions {
				views = append(views, svcagent.SessionToView(s))
			}
			var projects []protocol.Project
			if p.svcs.project != nil {
				projects = p.svcs.project.List(ctx)
			}
			p.env.Feed.PublishSessions(protocol.SessionsSlice{
				Seq:      p.env.NextSliceSeq(),
				Sessions: views,
				Machines: p.svcs.agent.MachineList(ctx),
				Projects: projects,
			})
		}
	}

	if mask&protocol.SliceMaskCollab != 0 && p.svcs.channel != nil {
		slice := p.BuildCollabSliceForActor(ctx, actor.SoloOwner(), p.env.NextSliceSeq())
		p.env.Feed.PublishCollab(slice)
	}

	if mask&protocol.SliceMaskInbox != 0 && p.svcs.channel != nil {
		slice := p.BuildInboxSliceForActor(ctx, actor.SoloOwner(), p.env.NextSliceSeq())
		p.env.Feed.PublishInbox(slice)
	}

	if mask&protocol.SliceMaskOps != 0 && (p.svcs.cron != nil || p.svcs.media != nil) {
		p.publishOps(ctx)
	}

	if mask&protocol.SliceMaskFarm != 0 && p.svcs.game != nil {
		frame := p.svcs.game.SnapshotFrame()
		frame.Seq = p.env.NextSliceSeq()
		p.env.Feed.PublishFarm(frame)
	}
}

// BuildCollabSliceForActor projects a CollabSlice tailored to caller's visible channels,
// unread cursors, live connector statuses, and active team user directory.
func (p *Projector) BuildCollabSliceForActor(ctx context.Context, caller actor.Context, seq int64) protocol.CollabSlice {
	var channels []protocol.Channel
	if p.svcs.channel != nil {
		channels = p.svcs.channel.ListForActor(ctx, caller)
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
	if p.svcs.connector != nil {
		conns = p.svcs.connector.Statuses(ctx)
	}
	var users []protocol.UserSummary
	if p.svcs.user != nil && p.svcs.user.IsTeamMode() {
		users = p.svcs.user.ListActiveSummaries(ctx)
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

// BuildInboxSliceForActor projects an InboxSlice including live voice call and desktop takeover state.
func (p *Projector) BuildInboxSliceForActor(_ context.Context, _ actor.Context, seq int64) protocol.InboxSlice {
	call := protocol.CallStateIdle
	reason := ""
	if p.svcs.voice != nil {
		call, reason = p.svcs.voice.State()
	}
	var takeover *protocol.ComputerTakeoverStatus
	if p.svcs.computer != nil {
		takeover = p.svcs.computer.Status()
	}
	return protocol.InboxSlice{
		Seq:              seq,
		Items:            []protocol.InboxItem{},
		Call:             call,
		CallReason:       reason,
		ComputerTakeover: takeover,
	}
}

func (p *Projector) publishOps(ctx context.Context) {
	var views []protocol.CronView
	if p.svcs.cron != nil {
		items := p.svcs.cron.List(ctx)
		views = make([]protocol.CronView, 0, len(items))
		now := p.env.NowMS()
		for _, it := range items {
			views = append(views, svccron.View(it, now))
		}
	} else {
		views = []protocol.CronView{}
	}
	var jobs *[]protocol.MediaJob
	var summary protocol.MediaSummary
	if p.svcs.media != nil {
		j, s := p.svcs.media.OpsSnapshot(ctx)
		jobs = &j
		summary = s
	}
	p.env.Feed.PublishOps(protocol.OpsSlice{
		Seq:          p.env.NextSliceSeq(),
		Crons:        views,
		Media:        jobs,
		MediaSummary: summary,
	})
}

func (p *Projector) repoHealthInputs(ctx context.Context) []core.RepoHealthInput {
	if p.svcs.repo == nil {
		return nil
	}
	list := p.svcs.repo.List(ctx)
	out := make([]core.RepoHealthInput, 0, len(list))
	for _, item := range list {
		out = append(out, core.RepoHealthInput{Name: item.Name, LastCommitAt: item.Last})
	}
	return out
}

// mergeBoardStatusTotals combines exact live-derived open issue counts (all open issues are in sliceIssues)
// with full-DB closed counts (done/canceled) so status totals stay accurate even when closed issues exceed
// core.BoardKeepClosedIssues.
func mergeBoardStatusTotals(sliceIssues []protocol.Issue, dbCounts map[protocol.IssueStatus]int64) (map[protocol.IssueStatus]int64, int64) {
	totals := make(map[protocol.IssueStatus]int64, len(protocol.AllIssueStatuses))
	for _, iss := range sliceIssues {
		totals[iss.Status]++
	}
	for _, closedSt := range []protocol.IssueStatus{protocol.IssueStatusDone, protocol.IssueStatusCanceled} {
		if dbCounts[closedSt] > totals[closedSt] {
			totals[closedSt] = dbCounts[closedSt]
		}
	}
	var sum int64
	for _, n := range totals {
		sum += n
	}
	return totals, sum
}
