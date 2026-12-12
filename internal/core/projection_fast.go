package core

import (
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// SharedProjectionContext holds overlaid sessions and derived issues reused across
// Board, Sessions, Inbox, and Farm projections within a single StateFeed flush batch.
type SharedProjectionContext struct {
	OverlaidSessions []protocol.Session
	DerivedIssues    []protocol.Issue
}

// PrepareSharedContext builds a SharedProjectionContext once for a flush batch.
func PrepareSharedContext(rawIssues []protocol.Issue, rawSessions []protocol.Session, live *LiveSnapshot) SharedProjectionContext {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	if live != nil {
		liveSessions = live.Sessions
	}
	overlaid := OverlaySessions(rawSessions, liveSessions)
	derived := DeriveIssues(rawIssues, overlaid)
	return SharedProjectionContext{
		OverlaidSessions: overlaid,
		DerivedIssues:    derived,
	}
}

// PrepareSharedContextOwned builds a SharedProjectionContext taking ownership of freshly-loaded
// rawIssues and rawSessions slices. It mutates rawIssues in place (retain + sort + derive statuses)
// and only clones sessions that have an active LiveSessionOverlay, avoiding 2x-3x redundant deep
// cloning across multi-slice StateFeed flushes.
func PrepareSharedContextOwned(rawIssues []protocol.Issue, rawSessions []protocol.Session, live *LiveSnapshot) SharedProjectionContext {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	if live != nil {
		liveSessions = live.Sessions
	}
	sessions := rawSessions
	if len(liveSessions) > 0 {
		for i := range sessions {
			if ov, ok := liveSessions[sessions[i].Id]; ok {
				sessions[i] = overlaySession(sessions[i], ov)
			}
		}
	}
	retainRecentClosedAndSort(&rawIssues)
	applyIssueStatuses(rawIssues, sessions)
	return SharedProjectionContext{
		OverlaidSessions: sessions,
		DerivedIssues:    rawIssues,
	}
}

// ProjectBoardShared projects BoardSlice reusing a batch-shared SharedProjectionContext.
func ProjectBoardShared(
	shared *SharedProjectionContext,
	channels []protocol.Channel,
	commits *protocol.CommitCount,
	repos []RepoHealthInput,
	evaluatedAt *int64,
	seq int64,
) protocol.BoardSlice {
	summary := BoardSummaryOf(shared.DerivedIssues, shared.OverlaidSessions, channels, evaluatedAt)
	repoHealth := []protocol.RepoHealth{}
	if len(repos) > 0 {
		var evalMs int64
		if evaluatedAt != nil {
			evalMs = *evaluatedAt
		}
		repoHealth = AssessReposHealth(repos, shared.DerivedIssues, nil, evalMs)
	}
	issues := make([]protocol.Issue, len(shared.DerivedIssues))
	for i := range shared.DerivedIssues {
		issues[i] = cloneIssue(shared.DerivedIssues[i])
	}
	var commitsCp *protocol.CommitCount
	if commits != nil {
		cp := cloneCommitCount(*commits)
		commitsCp = &cp
	}
	return protocol.BoardSlice{
		Seq:          seq,
		Issues:       issues,
		BoardSummary: summary,
		Commits:      commitsCp,
		RepoHealth:   repoHealth,
	}
}

// ProjectBoardSharedOwned projects BoardSlice taking ownership of shared.DerivedIssues
// without performing a second deep-clone pass over every issue.
func ProjectBoardSharedOwned(
	shared *SharedProjectionContext,
	channels []protocol.Channel,
	commits *protocol.CommitCount,
	repos []RepoHealthInput,
	evaluatedAt *int64,
	seq int64,
) protocol.BoardSlice {
	summary := BoardSummaryOf(shared.DerivedIssues, shared.OverlaidSessions, channels, evaluatedAt)
	repoHealth := []protocol.RepoHealth{}
	if len(repos) > 0 {
		var evalMs int64
		if evaluatedAt != nil {
			evalMs = *evaluatedAt
		}
		repoHealth = AssessReposHealth(repos, shared.DerivedIssues, nil, evalMs)
	}
	issues := shared.DerivedIssues
	if issues == nil {
		issues = []protocol.Issue{}
	}
	var commitsCp *protocol.CommitCount
	if commits != nil {
		cp := cloneCommitCount(*commits)
		commitsCp = &cp
	}
	return protocol.BoardSlice{
		Seq:          seq,
		Issues:       issues,
		BoardSummary: summary,
		Commits:      commitsCp,
		RepoHealth:   repoHealth,
	}
}

// ProjectSessionsShared projects SessionsSlice reusing a batch-shared SharedProjectionContext,
// applying DB-folded telemetry only where the live overlay did not override it.
func ProjectSessionsShared(
	shared *SharedProjectionContext,
	rawIssues []protocol.Issue,
	live *LiveSnapshot,
	telemetry map[string]protocol.SessionTelemetry,
	machines []protocol.Machine,
	seq int64,
) protocol.SessionsSlice {
	sIssues := sessionIssuesMap(rawIssues)
	issuesByNumber := make(map[int64]*protocol.Issue, len(rawIssues))
	for i := range rawIssues {
		issuesByNumber[rawIssues[i].Number] = &rawIssues[i]
	}
	views := make([]protocol.SessionView, len(shared.OverlaidSessions))
	for i := range shared.OverlaidSessions {
		h := shared.OverlaidSessions[i]
		iss := sIssues[h.Id]
		if iss == nil {
			iss = inferredUserSessionIssue(h, issuesByNumber)
		}
		liveHasTel := false
		if live != nil {
			if ov, ok := live.Sessions[h.Id]; ok && ov.Telemetry != nil {
				liveHasTel = true
			}
		}
		if !liveHasTel && telemetry != nil {
			if tel, ok := telemetry[h.Id]; ok {
				delete(telemetry, h.Id)
				withTel := cloneSession(h)
				cp := tel
				withTel.Telemetry = &cp
				views[i] = SessionViewOf(withTel, iss)
				continue
			}
		}
		views[i] = SessionViewOf(h, iss)
	}
	machCp := make([]protocol.Machine, len(machines))
	for i := range machines {
		machCp[i] = cloneMachine(machines[i])
	}
	return protocol.SessionsSlice{
		Seq:      seq,
		Sessions: views,
		Machines: machCp,
	}
}

// ProjectInboxShared projects InboxSlice reusing a batch-shared SharedProjectionContext.
func ProjectInboxShared(
	shared *SharedProjectionContext,
	crons []protocol.Cron,
	userMentions []protocol.UserMention,
	runtimeInboxItems []protocol.InboxItem,
	call protocol.CallState,
	callReason string,
	seq int64,
) protocol.InboxSlice {
	if call == "" {
		call = protocol.CallStateIdle
	}
	items := InboxItems(shared.DerivedIssues, shared.OverlaidSessions, crons, userMentions, runtimeInboxItems)
	return protocol.InboxSlice{
		Seq:        seq,
		Items:      items,
		Call:       call,
		CallReason: callReason,
	}
}

// ProjectFarmShared projects FarmFrame reusing a batch-shared SharedProjectionContext.
func ProjectFarmShared(
	shared *SharedProjectionContext,
	live *LiveSnapshot,
	progress *protocol.Progress,
	commits *protocol.CommitCount,
	seq int64,
) protocol.FarmFrame {
	var plays *map[string]protocol.SessionPlay
	var effects []protocol.GameEffect
	if live != nil {
		if live.Plays != nil {
			p := live.Plays
			plays = &p
		}
		effects = make([]protocol.GameEffect, len(live.Effects))
		copy(effects, live.Effects)
	} else {
		effects = []protocol.GameEffect{}
	}
	view := game.FarmViewOf(shared.DerivedIssues, shared.OverlaidSessions, plays, commits, progress)
	var progCp *protocol.Progress
	if progress != nil {
		cp := game.CloneProgress(*progress)
		progCp = &cp
	}
	return protocol.FarmFrame{
		Seq:      seq,
		View:     view,
		Progress: progCp,
		Effects:  effects,
	}
}
