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

func makeRealisticBenchBoardData(numIssues, numSessions int) ([]protocol.Issue, []protocol.Session, []RepoHealthInput) {
	issues, sessions := makeBenchProjectionData(numIssues, numSessions)
	repoNames := []string{"vibevalley", "mygo", "island", "docs"}
	for i := range issues {
		repo := repoNames[i%len(repoNames)]
		issues[i].Repo = &repo
		issues[i].Title = fmt.Sprintf("Optimize %s pipeline streaming latency stage %d batch %d", repo, i%17, i+1)
		issues[i].Tags = []string{"perf", repo, fmt.Sprintf("area-%d", i%8)}
		if i%3 == 0 {
			issues[i].Status = protocol.IssueStatusBacklog
		} else if i%5 == 0 {
			issues[i].Status = protocol.IssueStatusInProgress
		}
		if i >= 3 && i%3 == 0 {
			issues[i].BlockedBy = []protocol.IssueId{issues[i-1].Id, issues[i-2].Id}
		}
	}
	now := int64(1_700_100_000_000)
	repos := make([]RepoHealthInput, len(repoNames))
	for i, name := range repoNames {
		ts := now - int64(i)*3_600_000
		repos[i] = RepoHealthInput{Name: name, LastCommitAt: &ts}
	}
	return issues, sessions, repos
}

func BenchmarkProjectBoardRealistic600Issues(b *testing.B) {
	issues, sessions, repos := makeRealisticBenchBoardData(600, 60)
	evalMs := int64(1_700_100_000_000)
	b.ReportAllocs()
	for b.Loop() {
		shared := PrepareSharedContext(issues, sessions, nil)
		_ = ProjectBoardShared(&shared, nil, nil, repos, &evalMs, 100)
		_ = SuggestBacklogTriage(shared.DerivedIssues, repos, evalMs, nil)
	}
}
