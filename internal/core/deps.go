package core

import "vibevalley.dev/vibevalley/internal/protocol"

func BlockedIssues(issue protocol.Issue, issues []protocol.Issue) []protocol.IssueId {
	settled := make(map[string]bool)
	for _, t := range issues {
		if t.Status.IsClosed() {
			settled[t.Id] = true
		}
	}
	out := make([]protocol.IssueId, 0)
	for _, id := range issue.BlockedBy {
		if !settled[id] {
			out = append(out, id)
		}
	}
	return out
}
