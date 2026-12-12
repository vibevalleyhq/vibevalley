package core

import (
	"vibevalley.dev/vibevalley/internal/protocol"
)

// SharedProjectionContext holds overlaid sessions and derived issues reused across
// Board and Sessions projections within a single StateFeed flush batch.
type SharedProjectionContext struct {
	OverlaidSessions []protocol.Session
	DerivedIssues    []protocol.Issue
}

// PrepareSharedContext builds a SharedProjectionContext once for a flush batch without mutating inputs.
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
