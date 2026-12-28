package server

import (
	"context"
	"maps"
	"slices"
	"sync"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

// Projector is the L4 single-source-of-truth read-model projector for all 6 StateFeed slices.
// Store WriteTx commit hooks and non-SQL mutations mark dirty slice bits on StateFeed, which
// are flushed synchronously at the RPC boundary (or debounced for background events) via Flush.
type Projector struct {
	env    *serverEnv
	svcs   *serverServices
	farmMu sync.Mutex
}

func newProjector(env *serverEnv, svcs *serverServices) *Projector {
	return &Projector{env: env, svcs: svcs}
}

// Flush publishes the requested slices and derives the farm from the latest
// board and sessions whenever either changes.
func (p *Projector) Flush(ctx context.Context, mask protocol.SliceMask) {
	if p == nil || p.env == nil || p.env.SQL == nil || p.env.Feed == nil || p.svcs == nil || mask.IsEmpty() {
		return
	}

	wantBoard := mask&protocol.SliceMaskBoard != 0 && p.svcs.issue != nil
	wantSessions := mask&protocol.SliceMaskSessions != 0 && p.svcs.agent != nil
	if wantBoard || wantSessions {
		p.publishBoardAndSessions(ctx, wantBoard, wantSessions)
	}

	if mask&(protocol.SliceMaskCollab|protocol.SliceMaskInbox) != 0 && p.svcs.channel != nil {
		// Reserve sequence numbers before reading either slice. A slower
		// projection must not publish old messages over a newer flush.
		var collabSeq, inboxSeq int64
		if mask&protocol.SliceMaskCollab != 0 {
			collabSeq = p.env.NextSliceSeq()
		}
		if mask&protocol.SliceMaskInbox != 0 {
			inboxSeq = p.env.NextSliceSeq()
		}
		chat := p.svcs.channel.ChatForActor(ctx, SoloOwnerActor())
		if mask&protocol.SliceMaskCollab != 0 {
			p.env.Feed.PublishCollab(p.collabSlice(ctx, chat, collabSeq))
		}
		if mask&protocol.SliceMaskInbox != 0 {
			p.env.Feed.PublishInbox(p.inboxSlice(ctx, SoloOwnerActor(), chat, inboxSeq))
		}
	}

	if mask&protocol.SliceMaskOps != 0 {
		p.publishOps(ctx)
	}

	ledgerChanged := mask&protocol.SliceMaskFarm != 0
	if p.svcs.game != nil && (wantBoard || wantSessions || ledgerChanged) {
		p.publishFarm(ledgerChanged)
	}
}

// Reserve sequences before reading. A slower flush must never overwrite a
// newer snapshot and a failed read must not look like an empty workspace.
func (p *Projector) publishBoardAndSessions(ctx context.Context, board, sessions bool) {
	var boardSeq, sessionsSeq int64
	if board {
		boardSeq = p.env.NextSliceSeq()
	}
	if sessions {
		sessionsSeq = p.env.NextSliceSeq()
	}
	var rows []protocol.Session
	if board {
		work, err := p.env.SQL.Issue.BoardProjectionSnapshot(ctx, p.env.SQL.Session, core.BoardKeepClosedIssues)
		if err != nil {
			return
		}
		dbCounts, _, countErr := p.env.SQL.Issue.CountByEffectiveStatus(ctx)
		shared := core.PrepareSharedContext(work.Issues, work.Sessions)
		var channels []protocol.Channel
		if p.svcs.channel != nil {
			channels = p.svcs.channel.List(ctx)
		}
		now := p.env.NowMS()
		slice := core.ProjectBoard(&shared, channels, nil, p.repoHealthInputs(ctx), &now, boardSeq)
		if countErr == nil {
			slice.TotalByStatus, slice.TotalIssues = mergeBoardStatusTotals(slice.Issues, dbCounts)
		}
		p.env.Feed.PublishBoard(slice)
		rows = shared.Sessions
	} else {
		var err error
		rows, err = p.env.SQL.Session.All(ctx)
		if err != nil {
			return
		}
	}
	if sessions {
		var projects []protocol.Project
		if p.svcs.project != nil {
			projects = p.svcs.project.List(ctx)
		}
		p.env.Feed.PublishSessions(protocol.SessionsSlice{
			Seq:      sessionsSeq,
			Sessions: core.ProjectSessionViews(rows),
			Machines: p.svcs.agent.MachineList(ctx),
			Projects: projects,
		})
	}
}

func (p *Projector) publishFarm(ledgerChanged bool) {
	// Serialize the read/compare/publish step only. Concurrent board,
	// session and shop flushes must compose the latest immutable inputs.
	p.farmMu.Lock()
	defer p.farmMu.Unlock()

	f := p.env.Feed
	var scene protocol.FarmView
	game.ProjectFarm(&scene, &f.Board().Load().Data, &f.Sessions().Load().Data)
	if !ledgerChanged {
		prev := &f.Farm().Load().Data.View
		if prev.OpenIssues == scene.OpenIssues && slices.Equal(prev.Workers, scene.Workers) &&
			maps.EqualFunc(prev.Plots, scene.Plots, equalPlot) {
			return
		}
	}
	frame := p.svcs.game.SnapshotFrame()
	frame.Seq = p.env.NextSliceSeq()
	frame.View.OpenIssues = scene.OpenIssues
	frame.View.Plots, frame.View.Workers = scene.Plots, scene.Workers
	f.PublishFarm(frame)
}

func equalPlot(a, b protocol.PlotView) bool {
	if a.Badge != nil && b.Badge != nil && *a.Badge == *b.Badge {
		a.Badge = b.Badge
	}
	return a == b
}

// BuildCollabSliceForActor projects a CollabSlice tailored to caller's visible channels,
// unread cursors, live connector statuses, and active team user directory.
func (p *Projector) BuildCollabSliceForActor(ctx context.Context, caller ActorContext, seq int64) protocol.CollabSlice {
	return p.collabSlice(ctx, p.svcs.channel.ChatForActor(ctx, caller), seq)
}

func (p *Projector) collabSlice(ctx context.Context, chat *protocol.Chat, seq int64) protocol.CollabSlice {
	var conns []protocol.ConnectorStatus
	if p.svcs.connector != nil {
		conns = p.svcs.connector.Statuses(ctx)
	}
	var users []protocol.UserSummary
	if p.svcs.user != nil && p.svcs.user.IsTeamMode() {
		users = p.svcs.user.ListActiveSummaries(ctx)
	}
	return protocol.CollabSlice{
		Seq:            seq,
		Chat:           chat,
		ChannelSummary: core.ChannelSummaryOf(chat),
		Connectors:     conns,
		Users:          users,
	}
}

// BuildInboxSliceForActor projects an InboxSlice from issues, sessions, crons,
// user inbox rows, live voice call, and desktop takeover state.
func (p *Projector) BuildInboxSliceForActor(ctx context.Context, caller ActorContext, seq int64) protocol.InboxSlice {
	return p.inboxSlice(ctx, caller, p.svcs.channel.ChatForActor(ctx, caller), seq)
}

func (p *Projector) inboxSlice(ctx context.Context, caller ActorContext, chat *protocol.Chat, seq int64) protocol.InboxSlice {
	call := protocol.CallStateIdle
	reason := ""
	var voiceCall *protocol.VoiceCallStatus
	if p.svcs.voice != nil {
		call, reason = p.svcs.voice.State()
		voiceCall = p.svcs.voice.InboxVoiceCall()
	}
	var takeover *protocol.ComputerTakeoverStatus
	if p.svcs.computer != nil {
		takeover = p.svcs.computer.Status()
	}
	var issues []protocol.Issue
	var sessions []protocol.Session
	var crons []protocol.Cron
	var runtimeItems []protocol.InboxItem
	if p.env != nil && p.env.SQL != nil {
		if p.env.SQL.Issue != nil {
			issues, _ = p.env.SQL.Issue.All(ctx)
		}
		if p.env.SQL.Session != nil {
			sessions, _ = p.env.SQL.Session.All(ctx)
		}
		if p.svcs.cron != nil {
			crons = p.svcs.cron.List(ctx)
		}
		if p.env.SQL.Inbox != nil && caller.UserID != "" {
			mentionIDs := make(map[string]bool, len(chat.UserMentions))
			for _, um := range chat.UserMentions {
				mentionIDs[um.Message.Id] = true
			}
			if rows, err := p.env.SQL.Inbox.ListActiveForUser(ctx, caller.UserID, 100); err == nil {
				runtimeItems = inboxRowsToItems(rows, mentionIDs)
			}
		}
	}
	return protocol.InboxSlice{
		Seq:              seq,
		Items:            core.InboxItems(issues, sessions, crons, chat.UserMentions, runtimeItems),
		Call:             call,
		CallReason:       reason,
		VoiceCall:        voiceCall,
		ComputerTakeover: takeover,
	}
}

func inboxRowsToItems(rows []store.InboxRow, _ map[string]bool) []protocol.InboxItem {
	out := make([]protocol.InboxItem, 0, len(rows))
	for _, r := range rows {
		// Channel mentions are projected strictly from ACL-filtered chat.UserMentions.
		if r.Kind == store.InboxEntryMention && r.SubjectKind == store.InboxSubjectChannel {
			continue
		}
		kind := protocol.InboxKindReview
		switch r.Kind {
		case store.InboxEntryApproval:
			kind = protocol.InboxKindAsk
		case store.InboxEntryQuestion:
			kind = protocol.InboxKindAsk
		case store.InboxEntryMention:
			kind = protocol.InboxKindMention
		case store.InboxEntryAlert:
			kind = protocol.InboxKindFix
		case store.InboxEntrySuggestion:
			kind = protocol.InboxKindReview
		}
		var target protocol.InboxTarget
		switch r.SubjectKind {
		case store.InboxSubjectChannel:
			target = protocol.NewInboxTargetChat(r.SubjectID)
		case store.InboxSubjectIssue:
			target = protocol.NewInboxTargetIssue(r.SubjectID)
		default:
			target = protocol.NewInboxTargetSession(r.SubjectID)
		}
		who := r.SenderName
		if who == "" {
			who = r.SenderID
		}
		var from protocol.InboxFrom
		switch r.SenderKind {
		case protocol.ActorKindUser:
			from = protocol.NewInboxFromUser(protocol.InboxFromUser{Id: r.SenderID, Name: who})
		case protocol.ActorKindBot:
			from = protocol.NewInboxFromBot(protocol.InboxFromBot{Id: r.SenderID, Name: who})
		default:
			from = protocol.InboxFrom{Kind: protocol.InboxFromKindRuntime, Runtime: &protocol.InboxFromRuntime{}}
		}
		out = append(out, protocol.InboxItem{
			Id:     r.ID,
			Kind:   kind,
			From:   from,
			Who:    who,
			Text:   r.Body,
			At:     r.CreatedAt,
			Target: target,
			Words: protocol.InboxWords{
				Label: string(r.Kind),
				Title: r.Title,
				Body:  r.Body,
			},
		})
	}
	return out
}

func (p *Projector) publishOps(ctx context.Context) {
	opsSeq := p.env.NextSliceSeq()
	var views []protocol.CronView
	if p.svcs.cron != nil {
		items := p.svcs.cron.List(ctx)
		views = make([]protocol.CronView, 0, len(items))
		now := p.env.NowMS()
		for _, it := range items {
			views = append(views, core.CronViewOf(it, now))
		}
	} else {
		views = []protocol.CronView{}
	}
	var jobs *[]protocol.MediaJob
	var summary protocol.MediaSummary
	if p.svcs.media != nil {
		j := p.svcs.media.JobList(ctx)
		jobs = &j
		summary = core.ProjectOpsMediaSummary(j)
	}
	var chatProviderReady bool
	if p.svcs.provider != nil {
		chatProviderReady = p.svcs.provider.Get().Chat.Ready
	}
	p.env.Feed.PublishOps(protocol.OpsSlice{
		Seq:               opsSeq,
		Crons:             views,
		Media:             jobs,
		MediaSummary:      summary,
		ChatProviderReady: chatProviderReady,
		Stamps:            p.env.Feed.Stamps(),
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
