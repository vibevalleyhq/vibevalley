package domains

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/db"
)

// IssueService manages board issues, comments, reviews, splits, triage, and BoardSlice projections
// persisted directly through storesql.IssueService (the real `issue`, `issue_comment`, `issue_activity` tables).
type IssueService struct {
	mu              sync.Mutex
	store           *Store
	repos           *RepoService
	channels        *ChannelService
	notes           *NoteService
	nextNum         atomic.Int64
	triage          map[string]protocol.BacklogTriageSuggestion
	dismissedTriage map[string]bool
	onDone          func(ctx context.Context, iss protocol.Issue)
}

// OpenIssue initializes IssueService from storesql.IssueService and publishes BoardSlice.
func OpenIssue(ctx context.Context, store *Store) *IssueService {
	svc := &IssueService{
		store:           store,
		triage:          make(map[string]protocol.BacklogTriageSuggestion),
		dismissedTriage: make(map[string]bool),
	}
	maxN, _ := store.SQL.Issue.MaxNumber(ctx)
	svc.nextNum.Store(maxN)
	svc.PublishBoard(ctx)
	return svc
}

// SetRepoService injects RepoService for repo health projections and git diff inspection.
func (s *IssueService) SetRepoService(r *RepoService) {
	s.mu.Lock()
	s.repos = r
	s.mu.Unlock()
}

// SetChannelService injects ChannelService for BoardSummary channel attention counts.
func (s *IssueService) SetChannelService(c *ChannelService) {
	s.mu.Lock()
	s.channels = c
	s.mu.Unlock()
}

// SetNoteService injects NoteService for linking body notes with issues.
func (s *IssueService) SetNoteService(n *NoteService) {
	s.mu.Lock()
	s.notes = n
	s.mu.Unlock()
}

// SetOnDone registers a callback when an issue moves to Done (e.g. for game coin rewards).
func (s *IssueService) SetOnDone(fn func(ctx context.Context, iss protocol.Issue)) {
	s.mu.Lock()
	s.onDone = fn
	s.mu.Unlock()
}

// List returns issues filtered by IssueFilter, newest first.
func (s *IssueService) List(ctx context.Context, filter protocol.IssueFilter) []protocol.Issue {
	includeClosed := filter.Closed != nil && *filter.Closed
	var (
		all []protocol.Issue
		err error
	)
	if includeClosed {
		all, err = s.store.SQL.Issue.All(ctx)
	} else {
		all, err = s.store.SQL.Issue.ListOpen(ctx)
	}
	if err != nil {
		return []protocol.Issue{}
	}
	query := ""
	if filter.Text != nil {
		query = strings.ToLower(strings.TrimSpace(*filter.Text))
	}
	out := make([]protocol.Issue, 0, len(all))
	for _, iss := range slices.Backward(all) {

		if !includeClosed && filter.Status == nil && (iss.Status == protocol.IssueStatusDone || iss.Status == protocol.IssueStatusCanceled) {
			continue
		}
		if filter.Status != nil && iss.Status != *filter.Status {
			continue
		}
		if filter.Repo != nil && (iss.Repo == nil || *iss.Repo != *filter.Repo) {
			continue
		}
		if filter.Tag != nil && !containsString(iss.Tags, *filter.Tag) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(iss.Title), query) && !strings.Contains(strings.ToLower(iss.Description), query) {
			continue
		}
		out = append(out, iss)
		if filter.Limit != nil && int64(len(out)) >= *filter.Limit {
			break
		}
	}
	return out
}

// Get loads a single issue by id (or numeric ref) from storesql.IssueService.
func (s *IssueService) Get(ctx context.Context, id string) (protocol.Issue, *protocol.ApiError) {
	iss, err := s.store.SQL.Issue.GetByRef(ctx, id)
	if err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if iss == nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeIssueNotFound, "issue not found")
	}
	return *iss, nil
}

// Create inserts a new issue into storesql.IssueService and publishes BoardSlice.
func (s *IssueService) Create(ctx context.Context, req protocol.IssueRequest) (protocol.AppliedIssue, *protocol.ApiError) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "issue title is required")
	}
	now := s.store.NowMS()
	id := NewID("iss")
	num := s.nextNum.Add(1)
	desc := ""
	if req.Description != nil {
		desc = *req.Description
	}
	prio := protocol.PriorityMedium
	if req.Priority != nil {
		prio = *req.Priority
	}
	deliver := protocol.DeliverableChange
	if req.Deliver != nil {
		deliver = *req.Deliver
	}
	bodyNote := ""
	if req.BodyNoteId != nil {
		bodyNote = *req.BodyNoteId
	}
	autoPR := req.AutoSubmitPr != nil && *req.AutoSubmitPr
	iss := protocol.Issue{
		Id:            id,
		Number:        num,
		Title:         title,
		Description:   desc,
		Mandate:       protocol.IssueMandate{Strength: protocol.MandateStrengthExplicit, MaxBotReviewRounds: 2, AutoSubmitPr: autoPR},
		Repo:          req.Repo,
		MachineId:     req.MachineId,
		AssignedAgent: req.Agent,
		Priority:      prio,
		CreatedAt:     now,
		Parent:        req.Parent,
		Status:        protocol.IssueStatusBacklog,
		Deliver:       deliver,
		Stage:         protocol.IssueStage{State: protocol.IssueStageKindDraft, Since: &now},
		StartAt:       req.StartAt,
		DueAt:         req.DueAt,
		Owner:         req.Owner,
		BodyNoteId:    bodyNote,
		Constraints:   req.Constraints,
	}
	if req.BlockedBy != nil {
		iss.BlockedBy = *req.BlockedBy
	}
	if req.Tags != nil {
		iss.Tags = *req.Tags
	}
	if req.Relations != nil {
		iss.Relations = *req.Relations
	}
	if err := s.store.SQL.Issue.Put(ctx, &iss); err != nil {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	seq := s.store.NextSeq(ctx)
	s.PublishBoard(ctx)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// Update patches an existing issue in storesql.IssueService.
func (s *IssueService) Update(ctx context.Context, req protocol.IssueUpdateInput) (protocol.AppliedIssue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.AppliedIssue{}, apiErr
	}
	was := iss
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "title cannot be empty")
		}
		iss.Title = t
	}
	if req.Description != nil {
		iss.Description = *req.Description
	}
	if req.Repo != nil {
		iss.Repo = req.Repo
	}
	if req.Agent != nil {
		iss.AssignedAgent = req.Agent
	}
	if req.MachineId != nil {
		iss.MachineId = req.MachineId
	}
	if req.Priority != nil {
		iss.Priority = *req.Priority
	}
	if req.Deliver != nil {
		iss.Deliver = *req.Deliver
	}
	if req.Parent != nil {
		iss.Parent = req.Parent
	}
	if req.BlockedBy != nil {
		iss.BlockedBy = *req.BlockedBy
	}
	if req.Tags != nil {
		iss.Tags = *req.Tags
	}
	if req.StartAt != nil {
		iss.StartAt = req.StartAt
	}
	if req.DueAt != nil {
		iss.DueAt = req.DueAt
	}
	if req.Owner != nil {
		iss.Owner = req.Owner
	}
	if req.Relations != nil {
		iss.Relations = *req.Relations
	}
	if req.DeliveryReceipt != nil {
		iss.DeliveryReceipt = req.DeliveryReceipt
	}
	if req.Before != nil {
		if err := s.placeIssueInLane(ctx, &iss, strings.TrimSpace(*req.Before)); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if err := s.store.SQL.Issue.Put(ctx, &iss); err != nil {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.recordActivities(ctx, was, iss)
	seq := s.store.NextSeq(ctx)
	s.PublishBoard(ctx)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// UpdateStatus transitions an issue between board lanes.
func (s *IssueService) UpdateStatus(ctx context.Context, req protocol.IssueStatusUpdateInput) (protocol.AppliedIssue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.AppliedIssue{}, apiErr
	}
	was := iss
	if _, ok := protocol.ParseIssueStatus(string(req.Status)); !ok {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid issue status")
	}
	prev := iss.Status
	now := s.store.NowMS()
	iss.Status = req.Status
	if req.Agent != nil {
		iss.AssignedAgent = req.Agent
	}
	if req.DeliveryReceipt != nil {
		iss.DeliveryReceipt = req.DeliveryReceipt
	}
	if req.Edit != nil {
		if req.Edit.Title != nil {
			if t := strings.TrimSpace(*req.Edit.Title); t != "" {
				iss.Title = t
			}
		}
		if req.Edit.Description != nil {
			iss.Description = *req.Edit.Description
		}
		if req.Edit.Repo != nil {
			iss.Repo = req.Edit.Repo
		}
		if req.Edit.Agent != nil {
			iss.AssignedAgent = req.Edit.Agent
		}
		if req.Edit.MachineId != nil {
			iss.MachineId = req.Edit.MachineId
		}
		if req.Edit.Priority != nil {
			iss.Priority = *req.Edit.Priority
		}
		if req.Edit.Deliver != nil {
			iss.Deliver = *req.Edit.Deliver
		}
		if req.Edit.Parent != nil {
			iss.Parent = req.Edit.Parent
		}
		if req.Edit.BlockedBy != nil {
			iss.BlockedBy = *req.Edit.BlockedBy
		}
		if req.Edit.Tags != nil {
			iss.Tags = *req.Edit.Tags
		}
		if req.Edit.StartAt != nil {
			iss.StartAt = req.Edit.StartAt
		}
		if req.Edit.DueAt != nil {
			iss.DueAt = req.Edit.DueAt
		}
		if req.Edit.Owner != nil {
			iss.Owner = req.Edit.Owner
		}
		if req.Edit.Relations != nil {
			iss.Relations = *req.Edit.Relations
		}
		if req.Edit.DeliveryReceipt != nil {
			iss.DeliveryReceipt = req.Edit.DeliveryReceipt
		}
	}
	iss.Stage = protocol.IssueStage{State: stageForStatus(req.Status), Since: &now}
	if req.Status == protocol.IssueStatusTodo && iss.QueuedAt == nil {
		iss.QueuedAt = &now
	}
	switch req.Status {
	case protocol.IssueStatusDone:
		iss.ClosedAt = &now
		if iss.Delivered == nil {
			dlv := protocol.LandingNone
			iss.Delivered = &dlv
		}
		iss.Canceled = nil
	case protocol.IssueStatusCanceled:
		iss.ClosedAt = &now
		iss.Delivered = nil
		if iss.Canceled == nil {
			cnc := protocol.IssueCanceledDismissed
			iss.Canceled = &cnc
		}
	default:
		iss.ClosedAt = nil
		iss.Delivered = nil
		iss.Canceled = nil
	}
	if req.Edit != nil && req.Edit.Before != nil {
		if err := s.placeIssueInLane(ctx, &iss, strings.TrimSpace(*req.Edit.Before)); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	} else if prev != req.Status && iss.Rank == nil {
		if err := s.placeIssueInLane(ctx, &iss, ""); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if err := s.store.SQL.Issue.Put(ctx, &iss); err != nil {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.recordActivities(ctx, was, iss)
	seq := s.store.NextSeq(ctx)
	if prev != protocol.IssueStatusDone && iss.Status == protocol.IssueStatusDone {
		s.mu.Lock()
		cb := s.onDone
		s.mu.Unlock()
		if cb != nil {
			cb(ctx, iss)
		}
	}
	s.PublishBoard(ctx)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// placeIssueInLane assigns target.Rank so core.IssueOrder places target immediately
// before beforeID within target.Status (or at the end of the lane if beforeID is empty).
// All sibling rank updates are persisted atomically in a single SQLite/PG write transaction.
func (s *IssueService) placeIssueInLane(ctx context.Context, target *protocol.Issue, beforeID string) error {
	all, err := s.store.SQL.Issue.ListBoardWindow(ctx, 500, nil)
	if err != nil {
		return err
	}
	siblings := make([]protocol.Issue, 0, len(all))
	for _, iss := range all {
		if iss.Status == target.Status && iss.Id != target.Id {
			siblings = append(siblings, iss)
		}
	}
	slices.SortFunc(siblings, core.IssueOrder)

	const step int64 = 1000
	if len(siblings) == 0 {
		r := step
		target.Rank = &r
		return nil
	}

	dirtyIdx := make(map[int]bool)

	// Normalize any missing or non-monotonic sibling ranks so midpoint math is always valid.
	var prev int64
	for i := range siblings {
		if siblings[i].Rank == nil || (i > 0 && *siblings[i].Rank <= prev) {
			r := int64(i+1) * step
			if i > 0 && r <= prev {
				r = prev + step
			}
			siblings[i].Rank = &r
			dirtyIdx[i] = true
		}
		prev = *siblings[i].Rank
	}

	commitDirty := func() error {
		if len(dirtyIdx) == 0 {
			return nil
		}
		_, _, txErr := db.RunTx(ctx, s.store.SQL.Pool(), func(tx *db.Tx) (struct{}, error) {
			for i := range siblings {
				if !dirtyIdx[i] {
					continue
				}
				if err := s.store.SQL.Issue.PutInTx(ctx, tx, &siblings[i]); err != nil {
					return struct{}{}, err
				}
			}
			return struct{}{}, nil
		})
		return txErr
	}

	if beforeID == "" {
		r := *siblings[len(siblings)-1].Rank + step
		target.Rank = &r
		return commitDirty()
	}

	idx := -1
	for i := range siblings {
		if siblings[i].Id == beforeID {
			idx = i
			break
		}
	}
	if idx < 0 {
		r := *siblings[len(siblings)-1].Rank + step
		target.Rank = &r
		return commitDirty()
	}
	if idx == 0 {
		r := *siblings[0].Rank - step
		target.Rank = &r
		return commitDirty()
	}
	lo := *siblings[idx-1].Rank
	hi := *siblings[idx].Rank
	if hi-lo > 1 {
		r := lo + (hi-lo)/2
		target.Rank = &r
		return commitDirty()
	}

	// Dense collision: renumber lane cleanly leaving a full step slot before idx in one transaction.
	var slot int64 = 1
	for i := range siblings {
		if i == idx {
			r := slot * step
			target.Rank = &r
			slot++
		}
		r := slot * step
		siblings[i].Rank = &r
		dirtyIdx[i] = true
		slot++
	}
	return commitDirty()
}

// PreviewStatusUpdate returns a dry-run preview of a status transition.
func (s *IssueService) PreviewStatusUpdate(ctx context.Context, req protocol.IssueStatusUpdateInput) (protocol.Preview, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Move issue #%d (%s) from %s to %s", iss.Number, iss.Title, iss.Status, req.Status)},
	}, nil
}

// Delete removes an issue from storesql.IssueService and publishes BoardSlice.
func (s *IssueService) Delete(ctx context.Context, id string) *protocol.ApiError {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return apiErr
	}
	if err := s.store.SQL.Issue.Remove(ctx, iss.Id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.PublishBoard(ctx)
	return nil
}

// PreviewDelete describes what deleting an issue would remove.
func (s *IssueService) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete issue #%d %q", iss.Number, iss.Title)}}, nil
}

// Review records a review verdict (pass or findings) on an issue.
func (s *IssueService) Review(ctx context.Context, req protocol.IssueReviewInput) (protocol.Issue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Issue{}, apiErr
	}
	was := iss
	now := s.store.NowMS()
	iss.ReviewedAt = &now
	var cleanFindings []string
	if req.Findings != nil {
		for _, text := range *req.Findings {
			trimmed := strings.TrimSpace(text)
			if trimmed == "" {
				continue
			}
			cleanFindings = append(cleanFindings, trimmed)
			iss.Findings = append(iss.Findings, protocol.Finding{
				Id:   NewID("fnd"),
				Text: trimmed,
				At:   now,
			})
		}
	}
	if req.Pass {
		iss.Status = protocol.IssueStatusDone
		iss.ClosedAt = &now
		if iss.Delivered == nil {
			dlv := protocol.LandingNone
			iss.Delivered = &dlv
		}
		iss.Canceled = nil
		iss.Stage = protocol.IssueStage{State: protocol.IssueStageKindDone, Since: &now}
	} else {
		iss.Status = protocol.IssueStatusInProgress
		iss.ClosedAt = nil
		iss.Delivered = nil
		iss.Canceled = nil
		iss.Stage = protocol.IssueStage{State: protocol.IssueStageKindWorking, Since: &now}
	}
	if err := s.store.SQL.Issue.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if len(cleanFindings) > 0 && iss.Status != protocol.IssueStatusDone && iss.Status != protocol.IssueStatusCanceled {
		_, _, _ = s.store.SQL.Issue.CreateComment(ctx, storesql.NewIssueComment{
			ID:        NewID("icm"),
			IssueID:   iss.Id,
			Author:    protocol.ActorRefSelfUser(),
			Body:      "Review findings:\n- " + strings.Join(cleanFindings, "\n- "),
			CreatedAt: now,
		})
	}
	s.recordActivities(ctx, was, iss)
	if was.Status != protocol.IssueStatusDone && iss.Status == protocol.IssueStatusDone {
		s.mu.Lock()
		cb := s.onDone
		s.mu.Unlock()
		if cb != nil {
			cb(ctx, iss)
		}
	}
	s.PublishBoard(ctx)
	return iss, nil
}

// Split creates child issues linked to the parent issue.
func (s *IssueService) Split(ctx context.Context, req protocol.IssueSplitInput) (string, *protocol.ApiError) {
	parent, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return "", apiErr
	}
	for _, task := range req.Tasks {
		pid := parent.Id
		title := strings.TrimSpace(task.Id)
		if task.Title != nil && strings.TrimSpace(*task.Title) != "" {
			title = strings.TrimSpace(*task.Title)
		}
		if title == "" {
			title = strings.TrimSpace(task.Brief)
		}
		if title == "" {
			return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "split task title is required")
		}
		brief := strings.TrimSpace(task.Brief)
		if _, err := s.Create(ctx, protocol.IssueRequest{
			Title:       title,
			Description: &brief,
			Repo:        parent.Repo,
			Parent:      &pid,
		}); err != nil {
			return "", err
		}
	}
	return parent.Id, nil
}

// SetBodyNote links a documentation note ID to an issue as its BodyNoteId.
func (s *IssueService) SetBodyNote(ctx context.Context, id, noteID string) (protocol.Issue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Issue{}, apiErr
	}
	iss.BodyNoteId = strings.TrimSpace(noteID)
	if err := s.store.SQL.Issue.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.PublishBoard(ctx)
	return iss, nil
}

// Refine updates a backlog issue's refined fields.
func (s *IssueService) Refine(ctx context.Context, req protocol.IssueRefineInput) (protocol.Issue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Issue{}, apiErr
	}
	if req.Text != nil && strings.TrimSpace(*req.Text) != "" {
		iss.Description = strings.TrimSpace(*req.Text)
	}
	if err := s.store.SQL.Issue.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.PublishBoard(ctx)
	return iss, nil
}

// CommentList lists standalone comments on an issue via storesql.IssueService.
func (s *IssueService) CommentList(ctx context.Context, issueID string) ([]protocol.IssueComment, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, issueID)
	if apiErr != nil {
		return nil, apiErr
	}
	items, err := s.store.SQL.Issue.ListComments(ctx, iss.Id, nil, nil)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return items, nil
}

// CommentCreate attaches a comment to an open issue via storesql.IssueService.
func (s *IssueService) CommentCreate(ctx context.Context, req protocol.IssueCommentCreateInput) (protocol.Applied, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Applied{}, apiErr
	}
	if iss.Status == protocol.IssueStatusDone || iss.Status == protocol.IssueStatusCanceled {
		return protocol.Applied{}, protocol.NewApiError(protocol.BizCodeIssueRefused, "cannot comment on closed issue")
	}
	if strings.TrimSpace(req.Text) == "" {
		return protocol.Applied{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "comment text is required")
	}
	_, _, err := s.store.SQL.Issue.CreateComment(ctx, storesql.NewIssueComment{
		ID:        NewID("icm"),
		IssueID:   iss.Id,
		Author:    protocol.ActorRefSelfUser(),
		Body:      strings.TrimSpace(req.Text),
		SendKey:   req.SendKey,
		CreatedAt: s.store.NowMS(),
	})
	if err != nil {
		return protocol.Applied{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	seq := s.store.NextSeq(ctx)
	return protocol.Applied{Seq: seq}, nil
}

// CommentDelete removes a comment from an issue.
func (s *IssueService) CommentDelete(ctx context.Context, issueID, commentID string) *protocol.ApiError {
	deleted, err := s.store.SQL.Issue.DeleteComment(ctx, issueID, commentID)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !deleted {
		return protocol.NewApiError(protocol.BizCodeNotFound, "comment not found")
	}
	return nil
}

// HistoryList returns joined issues and session history.
func (s *IssueService) HistoryList(ctx context.Context) []protocol.IssueHistory {
	issues, _ := s.store.SQL.Issue.All(ctx)
	out := make([]protocol.IssueHistory, 0, len(issues))
	for _, iss := range issues {
		out = append(out, protocol.IssueHistory{Issue: iss})
	}
	return out
}

// Timeline returns milestones and token spend for an issue built via core.MilestonesOf.
func (s *IssueService) Timeline(ctx context.Context, id string) (protocol.IssueTimeline, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.IssueTimeline{}, apiErr
	}
	acts, _ := s.store.SQL.Issue.ListActivities(ctx, iss.Id)
	runs, sessions := s.runsAndSessionsForIssue(ctx, iss)
	sessNames := make(map[string]string, len(sessions))
	for _, sess := range sessions {
		if strings.TrimSpace(sess.Name) != "" {
			sessNames[sess.Id] = sess.Name
		} else {
			sessNames[sess.Id] = sess.Runtime
		}
	}
	allIssues, _ := s.store.SQL.Issue.All(ctx)
	issueLabels := make(map[string]string, len(allIssues))
	for _, other := range allIssues {
		issueLabels[other.Id] = fmt.Sprintf("#%d %s", other.Number, other.Title)
	}
	tl := core.MilestonesOf(
		iss,
		runs,
		acts,
		func(sid string) *string {
			if name, ok := sessNames[sid]; ok && name != "" {
				cp := name
				return &cp
			}
			return nil
		},
		nil,
		func(refID string) string {
			if lbl, ok := issueLabels[refID]; ok {
				return lbl
			}
			return refID
		},
	)
	var totalTokens int64
	for _, r := range runs {
		if r.Spent != nil {
			totalTokens += r.Spent.Tokens
		}
	}
	if totalTokens > 0 {
		tl.Spent = &protocol.Spent{Tokens: totalTokens}
	}
	return tl, nil
}

// Diff returns local git commit, changed-file, and working-tree diff summary for an issue's repo.
func (s *IssueService) Diff(ctx context.Context, id string) (protocol.Changes, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Changes{}, apiErr
	}
	repo := ""
	if iss.Repo != nil {
		repo = *iss.Repo
	}
	out := protocol.Changes{
		Repo:        repo,
		Base:        "main",
		Commits:     []protocol.Commit{},
		Files:       []protocol.ChangedFile{},
		Uncommitted: []protocol.UncommittedItem{},
		Conflicts:   []string{},
	}
	repoDir := s.resolveRepoDir(ctx, repo)
	if repoDir == "" {
		return out, nil
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil {
		return out, nil
	}
	s.populateGitChanges(ctx, repoDir, &out)
	return out, nil
}

// Retro computes deterministic issue analytics via internal/core.IssueRetro.
func (s *IssueService) Retro(ctx context.Context, window protocol.RetroWindow) protocol.IssueRetroReport {
	if window == "" {
		window = protocol.RetroWindowDays7
	}
	issues, _ := s.store.SQL.Issue.All(ctx)
	return core.IssueRetro(issues, window, s.store.NowMS())
}

// Digest builds the morning digest across open issues, repo health, and triage items via core.BuildMorningDigest.
func (s *IssueService) Digest(ctx context.Context) protocol.MorningDigest {
	now := s.store.NowMS()
	issues, _ := s.store.SQL.Issue.All(ctx)
	sessions, _ := s.store.SQL.Session.All(ctx)
	sessIDs := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		sessIDs = append(sessIDs, sess.Id)
	}
	runs, _ := s.store.SQL.Session.RunsForSessions(ctx, sessIDs)
	s.mu.Lock()
	dismissed := make(map[string]bool, len(s.dismissedTriage))
	maps.Copy(dismissed, s.dismissedTriage)
	s.mu.Unlock()
	return core.BuildMorningDigest(core.MorningDigestInput{
		Repos:        s.repoHealthInputs(ctx),
		Issues:       issues,
		Sessions:     sessions,
		Runs:         runs,
		WindowStart:  protocol.Millis(now - 24*3600*1000),
		WindowEnd:    protocol.Millis(now),
		CustomTriage: s.TriageList(ctx),
		DismissedIds: dismissed,
	})
}

// TriageList returns pending backlog triage suggestions.
func (s *IssueService) TriageList(_ context.Context) []protocol.BacklogTriageSuggestion {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]protocol.BacklogTriageSuggestion, 0, len(s.triage))
	for _, item := range s.triage {
		out = append(out, item)
	}
	return out
}

// TriageSuggest creates a non-destructive triage suggestion for a backlog issue.
func (s *IssueService) TriageSuggest(ctx context.Context, req protocol.BacklogTriageSuggestInput) (protocol.BacklogTriageSuggestion, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.IssueId)
	if apiErr != nil {
		return protocol.BacklogTriageSuggestion{}, apiErr
	}
	summary := req.Reason
	if req.Summary != nil && strings.TrimSpace(*req.Summary) != "" {
		summary = strings.TrimSpace(*req.Summary)
	}
	item := protocol.BacklogTriageSuggestion{
		Id:          NewID("trg"),
		IssueId:     iss.Id,
		IssueNumber: iss.Number,
		IssueTitle:  iss.Title,
		Reason:      req.Reason,
		Summary:     summary,
		Source:      protocol.ActorKindUser,
		Patch:       req.Patch,
		CreatedAt:   s.store.NowMS(),
	}
	s.mu.Lock()
	s.triage[item.Id] = item
	s.mu.Unlock()
	return item, nil
}

// TriageConfirm applies a pending triage suggestion to its issue.
func (s *IssueService) TriageConfirm(ctx context.Context, id string) (protocol.AppliedIssue, *protocol.ApiError) {
	s.mu.Lock()
	item, ok := s.triage[id]
	if ok {
		delete(s.triage, id)
	}
	s.mu.Unlock()
	if !ok {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeNotFound, "triage suggestion not found")
	}
	return s.Update(ctx, protocol.IssueUpdateInput{
		Id:        item.IssueId,
		Priority:  item.Patch.Priority,
		Repo:      item.Patch.Repo,
		Agent:     item.Patch.Agent,
		Tags:      item.Patch.Tags,
		Relations: item.Patch.Relations,
		DueAt:     item.Patch.DueAt,
	})
}

// TriageDismiss deletes a pending triage suggestion.
func (s *IssueService) TriageDismiss(_ context.Context, id string) *protocol.ApiError {
	s.mu.Lock()
	_, ok := s.triage[id]
	if ok {
		delete(s.triage, id)
	}
	s.dismissedTriage[id] = true
	s.mu.Unlock()
	if !ok {
		return protocol.NewApiError(protocol.BizCodeNotFound, "triage suggestion not found")
	}
	return nil
}

// PublishBoard computes BoardSlice via core.ProjectBoard (using bounded BoardWindow)
// and publishes it to StateFeed.
func (s *IssueService) PublishBoard(ctx context.Context) {
	issues, _ := s.store.SQL.Issue.ListBoardWindow(ctx, 200, nil)
	sessions, _ := s.store.SQL.Session.All(ctx)
	var channels []protocol.Channel
	s.mu.Lock()
	chSvc := s.channels
	s.mu.Unlock()
	if chSvc != nil {
		channels = chSvc.List(ctx)
	}
	now := s.store.NowMS()
	slice := core.ProjectBoard(&core.BoardInput{
		Issues:      issues,
		Sessions:    sessions,
		Channels:    channels,
		Repos:       s.repoHealthInputs(ctx),
		EvaluatedAt: &now,
	}, nil, s.store.NextSliceSeq())
	s.store.Feed.PublishBoard(slice)
}

func (s *IssueService) recordActivities(ctx context.Context, was, now protocol.Issue) {
	acts := core.DiffIssueActivities(was, now, protocol.ActorRefSelfUser(), s.store.NowMS(), func() string {
		return NewID("act")
	})
	if len(acts) == 0 {
		return
	}
	_ = s.store.SQL.Issue.AppendActivities(ctx, acts)
}

func (s *IssueService) runsAndSessionsForIssue(ctx context.Context, iss protocol.Issue) ([]protocol.Run, []protocol.Session) {
	hint := make([]string, 0, len(iss.Sessions))
	for _, sid := range iss.Sessions {
		if trimmed := strings.TrimSpace(string(sid)); trimmed != "" {
			hint = append(hint, trimmed)
		}
	}
	sessions, err := s.store.SQL.SessionsForIssues(ctx, hint, []string{iss.Id})
	if err != nil || len(sessions) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(sessions))
	for _, sess := range sessions {
		ids = append(ids, sess.Id)
	}
	runs, _ := s.store.SQL.Session.RunsForSessions(ctx, ids)
	return runs, sessions
}

func (s *IssueService) repoHealthInputs(ctx context.Context) []core.RepoHealthInput {
	s.mu.Lock()
	r := s.repos
	s.mu.Unlock()
	if r == nil {
		return nil
	}
	list := r.List(ctx)
	out := make([]core.RepoHealthInput, 0, len(list))
	for _, item := range list {
		out = append(out, core.RepoHealthInput{Name: item.Name, LastCommitAt: item.Last})
	}
	return out
}

func (s *IssueService) resolveRepoDir(ctx context.Context, repoName string) string {
	name := strings.TrimSpace(repoName)
	if name == "" {
		return ""
	}
	s.mu.Lock()
	r := s.repos
	s.mu.Unlock()
	if r != nil {
		for _, item := range r.List(ctx) {
			if item.Name == name || item.Path == name {
				return item.Path
			}
		}
	}
	if !isValidRepoName(name) {
		return ""
	}
	rooted, err := kitcore.NewRootedPath(filepath.Join(s.store.WorkRoot, "repos"))
	if err != nil {
		return ""
	}
	candidate, err := rooted.Join(name)
	if err != nil || candidate == rooted.Root() {
		return ""
	}
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return ""
}

func (s *IssueService) populateGitChanges(ctx context.Context, repoDir string, out *protocol.Changes) {
	if br := gitOutputLine(ctx, repoDir, "rev-parse", "--abbrev-ref", "HEAD"); br != "" && br != "HEAD" {
		out.Branch = &br
	}
	if base := resolveGitBaseBranch(ctx, repoDir); base != "" {
		out.Base = base
	}
	logOut := gitOutput(ctx, repoDir, "log", "-n", "20", "--format=%H\t%s\t%ct")
	for line := range strings.SplitSeq(strings.TrimSpace(logOut), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		sec, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		out.Commits = append(out.Commits, protocol.Commit{
			Hash:    strings.TrimSpace(parts[0]),
			Subject: parts[1],
			At:      sec * 1000,
		})
	}
	var diffNumstat string
	diffRef := "HEAD"
	if out.Branch != nil && *out.Branch != out.Base {
		if _, err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--verify", out.Base).CombinedOutput(); err == nil {
			diffRef = out.Base + "...HEAD"
			diffNumstat = gitOutput(ctx, repoDir, "diff", "--numstat", diffRef)
		}
	}
	if diffNumstat == "" {
		diffRef = "HEAD"
		diffNumstat = gitOutput(ctx, repoDir, "diff", "--numstat", "HEAD")
	}
	var patchesByPath map[string]string
	if strings.TrimSpace(diffNumstat) != "" {
		patchesByPath = splitGitDiffByFile(gitOutput(ctx, repoDir, "diff", "-U3", diffRef), 8192)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(diffNumstat), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		added, _ := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		removed, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		path := strings.TrimSpace(parts[2])
		var patchPtr *string
		if p := patchesByPath[path]; p != "" {
			patchPtr = &p
		}
		out.Files = append(out.Files, protocol.ChangedFile{
			Path:    path,
			Status:  "modified",
			Added:   added,
			Removed: removed,
			Patch:   patchPtr,
		})
	}
	porcelain := gitOutput(ctx, repoDir, "status", "--porcelain")
	for line := range strings.SplitSeq(strings.TrimRight(porcelain, "\r\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		code := strings.TrimSpace(line[:2])
		path := strings.TrimSpace(line[3:])
		if code == "" || path == "" {
			continue
		}
		out.Uncommitted = append(out.Uncommitted, protocol.UncommittedItem{Path: path, Status: code})
	}
}

func splitGitDiffByFile(rawDiff string, maxPatchBytes int) map[string]string {
	out := make(map[string]string)
	if rawDiff == "" {
		return out
	}
	const prefix = "diff --git "
	flush := func(section string) {
		if section == "" {
			return
		}
		path := parseGitDiffSectionPath(section)
		if path == "" {
			return
		}
		if maxPatchBytes > 0 && len(section) > maxPatchBytes {
			section = section[:maxPatchBytes] + "\n..."
		}
		out[path] = section
	}
	start := -1
	offset := 0
	for line := range strings.SplitSeq(rawDiff, "\n") {
		if strings.HasPrefix(line, prefix) {
			if start >= 0 {
				flush(rawDiff[start:offset])
			}
			start = offset
		}
		offset += len(line) + 1
	}
	if start >= 0 && start < len(rawDiff) {
		flush(rawDiff[start:])
	}
	return out
}

func parseGitDiffSectionPath(section string) string {
	var fallback string
	for line := range strings.SplitSeq(section, "\n") {
		if after, ok := strings.CutPrefix(line, "+++ b/"); ok {
			return strings.TrimSpace(after)
		}
		if after, ok := strings.CutPrefix(line, "--- a/"); ok && fallback == "" {
			fallback = strings.TrimSpace(after)
		}
		if strings.HasPrefix(line, "@@") {
			break
		}
	}
	if fallback != "" {
		return fallback
	}
	firstLine, _, _ := strings.Cut(section, "\n")
	if rest, ok := strings.CutPrefix(firstLine, "diff --git "); ok {
		if _, bPart, found := strings.Cut(rest, " b/"); found {
			return strings.TrimSpace(bPart)
		}
	}
	return ""
}

func resolveGitBaseBranch(ctx context.Context, repoDir string) string {
	for _, candidate := range []string{"main", "master"} {
		if err := exec.CommandContext(ctx, "git", "-C", repoDir, "rev-parse", "--verify", candidate).Run(); err == nil {
			return candidate
		}
	}
	return ""
}

func gitOutputLine(ctx context.Context, repoDir string, args ...string) string {
	return strings.TrimSpace(gitOutput(ctx, repoDir, args...))
}

func gitOutput(ctx context.Context, repoDir string, args ...string) string {
	full := append([]string{"-C", repoDir}, args...)
	out, err := exec.CommandContext(ctx, "git", full...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func stageForStatus(st protocol.IssueStatus) protocol.IssueStageKind {
	switch st {
	case protocol.IssueStatusBacklog:
		return protocol.IssueStageKindDraft
	case protocol.IssueStatusTodo:
		return protocol.IssueStageKindQueued
	case protocol.IssueStatusInProgress:
		return protocol.IssueStageKindWorking
	case protocol.IssueStatusInReview:
		return protocol.IssueStageKindReviewing
	case protocol.IssueStatusDone:
		return protocol.IssueStageKindDone
	case protocol.IssueStatusCanceled:
		return protocol.IssueStageKindCanceled
	default:
		return protocol.IssueStageKindDraft
	}
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func containsString(list []string, target string) bool {
	return slices.Contains(list, target)
}
