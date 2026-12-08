package domains

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
)

// IssueService manages board issues, comments, reviews, splits, triage, and BoardSlice projections
// persisted directly through storesql.IssueService (the real `issue`, `issue_comment`, `issue_activity` tables).
type IssueService struct {
	mu      sync.Mutex
	store   *Store
	nextNum atomic.Int64
	triage  map[string]protocol.BacklogTriageSuggestion
	onDone  func(ctx context.Context, iss protocol.Issue)
}

// OpenIssue initializes IssueService from storesql.IssueService and publishes BoardSlice.
func OpenIssue(ctx context.Context, store *Store) *IssueService {
	svc := &IssueService{
		store:  store,
		triage: make(map[string]protocol.BacklogTriageSuggestion),
	}
	issues, _ := store.SQL.Issue.All(ctx)
	var maxN int64
	for _, iss := range issues {
		if iss.Number > maxN {
			maxN = iss.Number
		}
	}
	svc.nextNum.Store(maxN)
	svc.PublishBoard(ctx)
	return svc
}

// SetOnDone registers a callback when an issue moves to Done (e.g. for game coin rewards).
func (s *IssueService) SetOnDone(fn func(ctx context.Context, iss protocol.Issue)) {
	s.mu.Lock()
	s.onDone = fn
	s.mu.Unlock()
}

// List returns issues filtered by IssueFilter, newest first.
func (s *IssueService) List(ctx context.Context, filter protocol.IssueFilter) []protocol.Issue {
	all, err := s.store.SQL.Issue.All(ctx)
	if err != nil {
		return []protocol.Issue{}
	}
	includeClosed := filter.Closed != nil && *filter.Closed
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
	if req.Status == protocol.IssueStatusDone || req.Status == protocol.IssueStatusCanceled {
		iss.ClosedAt = &now
	} else {
		iss.ClosedAt = nil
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
func (s *IssueService) placeIssueInLane(ctx context.Context, target *protocol.Issue, beforeID string) error {
	all, err := s.store.SQL.Issue.All(ctx)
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

	// Normalize any missing or non-monotonic sibling ranks so midpoint math is always valid.
	var prev int64
	for i := range siblings {
		if siblings[i].Rank == nil || (i > 0 && *siblings[i].Rank <= prev) {
			r := int64(i+1) * step
			if i > 0 && r <= prev {
				r = prev + step
			}
			siblings[i].Rank = &r
			if err := s.store.SQL.Issue.Put(ctx, &siblings[i]); err != nil {
				return err
			}
		}
		prev = *siblings[i].Rank
	}

	if beforeID == "" {
		r := *siblings[len(siblings)-1].Rank + step
		target.Rank = &r
		return nil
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
		return nil
	}
	if idx == 0 {
		r := *siblings[0].Rank - step
		target.Rank = &r
		return nil
	}
	lo := *siblings[idx-1].Rank
	hi := *siblings[idx].Rank
	if hi-lo > 1 {
		r := lo + (hi-lo)/2
		target.Rank = &r
		return nil
	}

	// Dense collision: renumber lane cleanly leaving a full step slot before idx.
	var slot int64 = 1
	for i := range siblings {
		if i == idx {
			r := slot * step
			target.Rank = &r
			slot++
		}
		r := slot * step
		siblings[i].Rank = &r
		if err := s.store.SQL.Issue.Put(ctx, &siblings[i]); err != nil {
			return err
		}
		slot++
	}
	return nil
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
	now := s.store.NowMS()
	iss.ReviewedAt = &now
	if req.Findings != nil {
		for _, text := range *req.Findings {
			iss.Findings = append(iss.Findings, protocol.Finding{
				Id:   NewID("fnd"),
				Text: text,
				At:   now,
			})
		}
	}
	if req.Pass {
		iss.Status = protocol.IssueStatusInReview
	} else {
		iss.Status = protocol.IssueStatusInProgress
	}
	if err := s.store.SQL.Issue.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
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
		title := task.Id
		if task.Title != nil && strings.TrimSpace(*task.Title) != "" {
			title = strings.TrimSpace(*task.Title)
		}
		brief := task.Brief
		_, _ = s.Create(ctx, protocol.IssueRequest{
			Title:       title,
			Description: &brief,
			Repo:        parent.Repo,
			Parent:      &pid,
		})
	}
	return parent.Id, nil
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

// Timeline returns milestones for an issue.
func (s *IssueService) Timeline(ctx context.Context, id string) (protocol.IssueTimeline, *protocol.ApiError) {
	if _, apiErr := s.Get(ctx, id); apiErr != nil {
		return protocol.IssueTimeline{}, apiErr
	}
	return protocol.IssueTimeline{}, nil
}

// Diff returns change summary for an issue.
func (s *IssueService) Diff(ctx context.Context, id string) (protocol.Changes, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Changes{}, apiErr
	}
	repo := ""
	if iss.Repo != nil {
		repo = *iss.Repo
	}
	return protocol.Changes{Repo: repo, Base: "main"}, nil
}

// Retro computes deterministic issue analytics via internal/core.IssueRetro.
func (s *IssueService) Retro(ctx context.Context, window protocol.RetroWindow) protocol.IssueRetroReport {
	if window == "" {
		window = protocol.RetroWindowDays7
	}
	issues, _ := s.store.SQL.Issue.All(ctx)
	return core.IssueRetro(issues, window, s.store.NowMS())
}

// Digest builds the morning digest across open issues and triage items.
func (s *IssueService) Digest(ctx context.Context) protocol.MorningDigest {
	now := s.store.NowMS()
	return protocol.MorningDigest{
		GeneratedAt: now,
		WindowStart: now - 24*3600*1000,
		WindowEnd:   now,
		Triage:      s.TriageList(ctx),
	}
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
	s.mu.Unlock()
	if !ok {
		return protocol.NewApiError(protocol.BizCodeNotFound, "triage suggestion not found")
	}
	return nil
}

// PublishBoard computes BoardSummary from storesql.IssueService and publishes BoardSlice to StateFeed.
func (s *IssueService) PublishBoard(ctx context.Context) {
	issues, _ := s.store.SQL.Issue.All(ctx)
	var counts protocol.BoardLaneCounts
	tagSet := map[string]bool{}
	for _, iss := range issues {
		switch iss.Status {
		case protocol.IssueStatusBacklog:
			counts.Backlog++
		case protocol.IssueStatusTodo:
			counts.Todo++
		case protocol.IssueStatusInProgress:
			counts.InProgress++
		case protocol.IssueStatusInReview:
			counts.InReview++
		case protocol.IssueStatusDone:
			counts.Done++
		case protocol.IssueStatusCanceled:
			counts.Canceled++
		}
		for _, t := range iss.Tags {
			tagSet[t] = true
		}
	}
	tags := make([]string, 0, len(tagSet))
	for t := range tagSet {
		tags = append(tags, t)
	}
	s.store.Feed.PublishBoard(protocol.BoardSlice{
		Seq:    s.store.NextSeq(ctx),
		Issues: issues,
		BoardSummary: protocol.BoardSummary{
			LaneCounts: counts,
			MaxRunning: 4,
			ByIssue:    map[string]protocol.BoardIssueSummary{},
			Tags:       tags,
		},
	})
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
