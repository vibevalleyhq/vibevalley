package board

import "vibevalley.dev/vibevalley/internal/protocol"

// AllowsReview gates the two issue.review operations on the projected stage.
func AllowsReview(stage protocol.IssueStage, pass bool) bool {
	if stage.State != protocol.IssueStageKindReviewing {
		return false
	}
	if pass {
		return StageHasAct(stage, protocol.IssueActComplete) || StageHasAct(stage, protocol.IssueActAcknowledge)
	}
	return StageHasAct(stage, protocol.IssueActReject)
}

// ReviewConfirmed requires a response for the requested issue and verdict.
func ReviewConfirmed(req protocol.IssueReviewInput, result protocol.Issue) bool {
	want := protocol.IssueStatusDone
	if !req.Pass {
		want = protocol.IssueStatusInProgress
	}
	return result.Id == req.Id && result.Status == want
}
