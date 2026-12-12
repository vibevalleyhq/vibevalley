package board

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func reviewTarget(iss protocol.Issue) protocol.Issue {
	iss.Status = protocol.IssueStatusInReview
	iss.Stage = protocol.IssueStage{State: protocol.IssueStageKindReviewing, Acts: []protocol.IssueAction{
		protocol.IssueActionMove(protocol.IssueActComplete, protocol.IssueStatusDone, protocol.ActWordsNone),
		protocol.IssueActionMove(protocol.IssueActReject, protocol.IssueStatusTodo, protocol.ActWordsRequired),
	}}
	return iss
}

func TestReviewRequiresConfirmedVerdict(t *testing.T) {
	for _, tc := range []struct {
		name      string
		fail      error
		confirmed bool
	}{
		{"denied", errors.New("denied"), false}, {"timeout", context.DeadlineExceeded, false}, {"wrong issue", nil, false}, {"confirmed", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pg, s, tr := newTestBoardHarness(t)
			iss := reviewTarget(s.Bridge.Board().Issues[0])
			pg.SetSelectedIssue(iss.Id)
			ex := pg.ensureExtra()
			pg.RequestChangesOnIssue(s, iss, "")
			ex.reviews[iss.Id].draft.Set("please fix")
			tr.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
				if op != protocol.EndpointIssueReview.Op() {
					return bridge.CallReply{}, nil
				}
				var req protocol.IssueReviewInput
				if err := json.Unmarshal(raw, &req); err != nil || req.Id != iss.Id || req.Pass || req.Findings == nil || !slices.Equal(*req.Findings, []string{"please fix"}) {
					t.Errorf("review payload %s", raw)
				}
				res := iss
				res.Status = protocol.IssueStatusInProgress
				if !tc.confirmed {
					res.Id = "some-other-issue"
				}
				payload, _ := json.Marshal(res)
				return bridge.CallReply{Payload: payload}, tc.fail
			}
			pg.RequestChangesOnIssue(s, iss, "please fix")
			ops := tr.CallOps()
			if !slices.Contains(ops, protocol.EndpointIssueReview.Op()) || slices.Contains(ops, protocol.EndpointIssueStatusUpdate.Op()) || slices.Contains(ops, protocol.EndpointIssueCommentCreate.Op()) {
				t.Fatalf("unexpected calls %v", ops)
			}
			if tc.confirmed {
				if ex.reviews[iss.Id] != nil {
					t.Fatal("confirmed response did not finish")
				}
			} else if r := ex.reviews[iss.Id]; r == nil || r.err == "" || r.busy || r.draft == nil || r.draft.Peek() != "please fix" {
				t.Fatal("unconfirmed verdict lost draft or error")
			}
		})
	}
}
