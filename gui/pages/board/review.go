package board

import (
	"context"
	"errors"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// A verdict belongs to the issue that was inspected, even if the user moves
// on while the server is deciding. Never turn a failed review into a move.
type reviewSubmission struct {
	draft *myui.Signal[string]
	busy  bool
	err   string
}

func (pg *Page) AcceptReviewIssue(s *shell.Shell, iss protocol.Issue) {
	pg.submitReview(s, iss, true, "")
}

func (pg *Page) RequestChangesOnIssue(s *shell.Shell, iss protocol.Issue, reason string) {
	pg.submitReview(s, iss, false, reason)
}

func (pg *Page) submitReview(s *shell.Shell, iss protocol.Issue, pass bool, reason string) {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return
	}
	ex := pg.ensureExtra()
	if !bizboard.AllowsReview(iss.Stage, pass) {
		s.NotifyError(locales.ServerIssueReviewChanged(), nil)
		return
	}
	pg.extraMu.Lock()
	prev := ex.reviews[iss.Id]
	if prev != nil && prev.busy {
		pg.extraMu.Unlock()
		return
	}
	req := protocol.IssueReviewInput{Id: iss.Id, Pass: pass}
	submission := &reviewSubmission{}
	if !pass {
		words := strings.TrimSpace(reason)
		if prev != nil && prev.draft != nil {
			submission.draft = prev.draft
		} else {
			submission.draft = myui.NewSignal(words)
		}
		if words == "" {
			ex.reviews[iss.Id] = submission
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
			return
		}
		req.Findings = &[]string{words}
	}
	submission.busy = true
	ex.reviews[iss.Id] = submission
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
	shell.CallRPCAsync[protocol.Issue](s, "issue-review", 10*time.Second, protocol.EndpointIssueReview, req, func(result protocol.Issue, err error) {
		selected := pg.SelectedIssue() == iss.Id || pg.FullPageIssue() == iss.Id
		pg.extraMu.Lock()
		if err != nil || !bizboard.ReviewConfirmed(req, result) {
			msg := locales.BoardResultUnknown()
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				msg = locales.BoardReviewFailed() + " · " + err.Error()
			}
			submission.busy = false
			submission.err = msg
			pg.extraMu.Unlock()
			if !selected {
				s.NotifyError(msg, nil)
			}
			ex.bumpModalMeta(s)
			return
		}
		delete(ex.reviews, iss.Id)
		delete(ex.timelineByIssue, iss.Id)
		delete(ex.commentsLoaded, iss.Id)
		pg.extraMu.Unlock()
		// issue.review already records findings and posts the comment.
		msg := locales.BoardIssueAccepted()
		if !pass {
			msg = locales.BoardChangesRequested()
		}
		s.NotifyInfo(msg, iss.Title)
		pg.ensureBoardCommentsLoaded(s, iss.Id)
		pg.ensureBoardIssueDetailsLoaded(s, iss.Id)
		ex.bumpModalMeta(s)
	})
}
