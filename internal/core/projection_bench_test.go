package core

import (
	"fmt"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func makeBenchProjectionData(numIssues, numSessions int) ([]protocol.Issue, []protocol.Session) {
	issues := make([]protocol.Issue, numIssues)
	statuses := []protocol.IssueStatus{
		protocol.IssueStatusBacklog,
		protocol.IssueStatusTodo,
		protocol.IssueStatusInProgress,
		protocol.IssueStatusInReview,
		protocol.IssueStatusDone,
	}
	for i := range numIssues {
		repo := fmt.Sprintf("repo-%d", i%6)
		issues[i] = protocol.Issue{
			Id:        protocol.IssueId(fmt.Sprintf("iss_%d", i+1)),
			Number:    int64(i + 1),
			Title:     fmt.Sprintf("Benchmark issue #%d", i+1),
			Status:    statuses[i%len(statuses)],
			Repo:      &repo,
			CreatedAt: int64(1_700_000_000_000 + i*1000),
		}
	}
	sessions := make([]protocol.Session, numSessions)
	for i := range numSessions {
		profile := fmt.Sprintf("agent-%d", i%5)
		sessions[i] = protocol.Session{
			Id:      protocol.SessionId(fmt.Sprintf("sess_%d", i+1)),
			Name:    fmt.Sprintf("Worker %d", i+1),
			Profile: &profile,
			Runtime: "claude",
			HiredAt: int64(1_700_000_000_000 + i*500),
			Runs:    int64(i%5 + 1),
		}
	}
	return issues, sessions
}

func BenchmarkPrepareSharedContext(b *testing.B) {
	issues, sessions := makeBenchProjectionData(200, 40)
	b.ReportAllocs()
	for b.Loop() {
		_ = PrepareSharedContext(issues, sessions, nil)
	}
}

func BenchmarkProjectBoardShared(b *testing.B) {
	issues, sessions := makeBenchProjectionData(200, 40)
	shared := PrepareSharedContext(issues, sessions, nil)
	b.ReportAllocs()
	for b.Loop() {
		_ = ProjectBoardShared(&shared, nil, nil, nil, nil, 100)
	}
}

func BenchmarkProjectSessionsShared(b *testing.B) {
	issues, sessions := makeBenchProjectionData(200, 40)
	shared := PrepareSharedContext(issues, sessions, nil)
	b.ReportAllocs()
	for b.Loop() {
		_ = ProjectSessionsShared(&shared, issues, nil, nil, nil, 100)
	}
}

func BenchmarkProjectInboxShared(b *testing.B) {
	issues, sessions := makeBenchProjectionData(200, 40)
	shared := PrepareSharedContext(issues, sessions, nil)
	in := DefaultInboxInput()
	b.ReportAllocs()
	for b.Loop() {
		_ = ProjectInboxShared(&shared, nil, nil, nil, in.Call, in.CallReason, 100)
	}
}
