package core

import "vibevalley.dev/vibevalley/internal/protocol"

// GoesByPullRequest reports whether the issue's work lands as a pull request:
// either a PR is currently open, or its repository goes by pull requests.
func GoesByPullRequest(issue protocol.Issue, usesPullRequests bool) bool {
	if issue.PullRequest != nil && issue.PullRequest.State == protocol.PullRequestStateOpen {
		return true
	}
	return usesPullRequests
}

// FinishesWithPullRequest reports whether a followed pull request's completion finishes its issue:
// an open issue delivering by merging (an issue delivering the PR itself is already done,
// and a closed one only tracks state).
func FinishesWithPullRequest(issue protocol.Issue) bool {
	return issue.Deliver != protocol.DeliverablePullRequest && issue.ClosedAt == nil
}
