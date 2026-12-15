// Package issue implements the isolated board issue, comment, review, split, triage, and git-diff service.
// It explicitly depends only on store.IssueService, store.SessionService, db.Pool, WorkRoot, and callbacks.
package issue

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
)

// Deps declares the explicit, immutable dependencies of the Issue service.
type Deps struct {
	IssueRepo         *store.IssueService
	LinkRepo          *store.EntityLinkService
	SessionRepo       *store.SessionService
	Pool              *db.SqlPool
	SessionsForIssues func(ctx context.Context, hintIDs, issueIDs []string) ([]protocol.Session, error)
	Clock             kitcore.Clock
	WorkRoot          string
	ListRepos         func(ctx context.Context) []protocol.RepoSummary
	OnDone            func(ctx context.Context, issueID string)
	SyncBodyNote      func(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error)
	NextSeq           func(ctx context.Context) int64
	SyncSlices        feed.SyncFunc
}

// Service manages board issues, comments, reviews, splits, and triage
// persisted directly through store.IssueService.
type Service struct {
	mu                sync.Mutex
	issueRepo         *store.IssueService
	linkRepo          *store.EntityLinkService
	sessionRepo       *store.SessionService
	pool              *db.SqlPool
	sessionsForIssues func(ctx context.Context, hintIDs, issueIDs []string) ([]protocol.Session, error)
	clock             kitcore.Clock
	workRoot          string
	listRepos         func(ctx context.Context) []protocol.RepoSummary
	onDone            func(ctx context.Context, issueID string)
	syncBodyNote      func(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error)
	nextSeqFn         func(ctx context.Context) int64
	syncSlices        feed.SyncFunc
	nextNum           atomic.Int64
	triage            map[string]protocol.BacklogTriageSuggestion
	dismissedTriage   map[string]bool
}

// Open initializes Issue Service from store.IssueService with explicit immutable dependencies.
func Open(ctx context.Context, deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	svc := &Service{
		issueRepo:         deps.IssueRepo,
		linkRepo:          deps.LinkRepo,
		sessionRepo:       deps.SessionRepo,
		pool:              deps.Pool,
		sessionsForIssues: deps.SessionsForIssues,
		clock:             clk,
		workRoot:          deps.WorkRoot,
		listRepos:         deps.ListRepos,
		onDone:            deps.OnDone,
		syncBodyNote:      deps.SyncBodyNote,
		nextSeqFn:         deps.NextSeq,
		syncSlices:        deps.SyncSlices,
		triage:            make(map[string]protocol.BacklogTriageSuggestion),
		dismissedTriage:   make(map[string]bool),
	}
	maxN, _ := deps.IssueRepo.MaxNumber(ctx)
	svc.nextNum.Store(maxN)
	return svc
}

// SetSyncBodyNote wires the Note-backed body synchronization callback after NoteService is opened.
func (s *Service) SetSyncBodyNote(fn func(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error)) {
	s.mu.Lock()
	s.syncBodyNote = fn
	s.mu.Unlock()
}

func (s *Service) getSyncBodyNote() func(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncBodyNote
}

func (s *Service) nowMS() int64 {
	return s.clock.Now().UnixMilli()
}

func (s *Service) nextSeq(ctx context.Context) int64 {
	if s.nextSeqFn != nil {
		return s.nextSeqFn(ctx)
	}
	return 0
}

func (s *Service) notifySlices(ctx context.Context, mask protocol.SliceMask) {
	s.syncSlices.Sync(ctx, mask)
}

// List returns issues filtered by IssueFilter, newest first.
func (s *Service) List(ctx context.Context, filter protocol.IssueFilter) []protocol.Issue {
	includeClosed := (filter.Closed != nil && *filter.Closed) ||
		(filter.Status != nil && (*filter.Status == protocol.IssueStatusDone || *filter.Status == protocol.IssueStatusCanceled))
	var all []protocol.Issue
	var err error
	if includeClosed {
		all, err = s.issueRepo.All(ctx)
	} else {
		all, err = s.issueRepo.ListOpen(ctx)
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

// Get loads a single issue by id (or numeric ref) from store.IssueService.
func (s *Service) Get(ctx context.Context, id string) (protocol.Issue, *protocol.ApiError) {
	iss, err := s.issueRepo.GetByRef(ctx, id)
	if err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if iss == nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeIssueNotFound, "issue not found")
	}
	return *iss, nil
}

// Create inserts a new issue into store.IssueService and publishes BoardSlice.
func (s *Service) Create(ctx context.Context, req protocol.IssueRequest) (protocol.AppliedIssue, *protocol.ApiError) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "issue title is required")
	}
	now := s.nowMS()
	id := kitcore.PrefixedID("iss")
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
		Id:          id,
		Number:      num,
		Title:       title,
		Description: desc,
		Mandate:     protocol.IssueMandate{Strength: protocol.MandateStrengthExplicit, MaxBotReviewRounds: 2, AutoSubmitPr: autoPR},
		Repo:        req.Repo,
		MachineId:   req.MachineId,
		Priority:    prio,
		CreatedAt:   now,
		Parent:      req.Parent,
		Status:      protocol.IssueStatusBacklog,
		Deliver:     deliver,
		Stage:       protocol.IssueStage{State: protocol.IssueStageKindDraft, Since: &now},
		StartAt:     req.StartAt,
		DueAt:       req.DueAt,
		Owner:       req.Owner,
		BodyNoteId:  bodyNote,
		Constraints: req.Constraints,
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
	if err := s.issueRepo.Put(ctx, &iss); err != nil {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if req.Relations != nil && s.linkRepo != nil {
		if err := s.linkRepo.ReplaceIssueRelations(ctx, iss.Id, iss.Relations, actor.From(ctx).ParticipantString(), now); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if req.BodyNoteId == nil {
		if syncBody := s.getSyncBodyNote(); syncBody != nil {
			if noteID, err := syncBody(ctx, iss.Id, iss.Title, iss.BodyNoteId, desc); err == nil && noteID != "" {
				iss.BodyNoteId = noteID
				_ = s.issueRepo.Put(ctx, &iss)
			}
		}
	}
	seq := s.nextSeq(ctx)
	s.notifySlices(ctx, protocol.SliceMaskBoard)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// Update patches an existing issue in store.IssueService.
func (s *Service) Update(ctx context.Context, req protocol.IssueUpdateInput) (protocol.AppliedIssue, *protocol.ApiError) {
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
	if req.Description != nil {
		if syncBody := s.getSyncBodyNote(); syncBody != nil {
			if noteID, err := syncBody(ctx, iss.Id, iss.Title, iss.BodyNoteId, *req.Description); err != nil {
				return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
			} else if noteID != "" {
				iss.BodyNoteId = noteID
			}
		}
	}
	if err := s.issueRepo.Put(ctx, &iss); err != nil {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if req.Relations != nil && s.linkRepo != nil {
		if err := s.linkRepo.ReplaceIssueRelations(ctx, iss.Id, iss.Relations, actor.From(ctx).ParticipantString(), s.nowMS()); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	s.recordActivities(ctx, was, iss)
	seq := s.nextSeq(ctx)
	s.notifySlices(ctx, protocol.SliceMaskBoard)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// UpdateStatus transitions an issue between board lanes.
func (s *Service) UpdateStatus(ctx context.Context, req protocol.IssueStatusUpdateInput) (protocol.AppliedIssue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.AppliedIssue{}, apiErr
	}
	was := iss
	if _, ok := protocol.ParseIssueStatus(string(req.Status)); !ok {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid issue status")
	}
	prev := iss.Status
	now := s.nowMS()
	iss.Status = req.Status
	if req.DeliveryReceipt != nil {
		iss.DeliveryReceipt = req.DeliveryReceipt
	}
	var editDesc *string
	var editRelations bool
	if req.Edit != nil {
		if req.Edit.Title != nil {
			if t := strings.TrimSpace(*req.Edit.Title); t != "" {
				iss.Title = t
			}
		}
		if req.Edit.Description != nil {
			iss.Description = *req.Edit.Description
			editDesc = req.Edit.Description
		}
		if req.Edit.Repo != nil {
			iss.Repo = req.Edit.Repo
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
			editRelations = true
		}
		if req.Edit.DeliveryReceipt != nil {
			iss.DeliveryReceipt = req.Edit.DeliveryReceipt
		}
	}
	iss.Stage = protocol.IssueStage{State: stageForStatus(req.Status), Since: &now}
	if req.Status == protocol.IssueStatusTodo && (prev != req.Status || iss.QueuedAt == nil) {
		iss.QueuedAt = &now
	} else if req.Status == protocol.IssueStatusBacklog {
		iss.QueuedAt = nil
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
	if editDesc != nil {
		if syncBody := s.getSyncBodyNote(); syncBody != nil {
			if noteID, err := syncBody(ctx, iss.Id, iss.Title, iss.BodyNoteId, *editDesc); err != nil {
				return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
			} else if noteID != "" {
				iss.BodyNoteId = noteID
			}
		}
	}
	if err := s.issueRepo.Put(ctx, &iss); err != nil {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if editRelations && s.linkRepo != nil {
		if err := s.linkRepo.ReplaceIssueRelations(ctx, iss.Id, iss.Relations, actor.From(ctx).ParticipantString(), s.nowMS()); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	s.recordActivities(ctx, was, iss)
	seq := s.nextSeq(ctx)
	if prev != protocol.IssueStatusDone && iss.Status == protocol.IssueStatusDone {
		s.mu.Lock()
		cb := s.onDone
		s.mu.Unlock()
		if cb != nil {
			cb(ctx, iss.Id)
		}
	}
	s.notifySlices(ctx, protocol.SliceMaskBoard)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// placeIssueInLane assigns target.Rank so core.IssueOrder places target immediately
// before beforeID within target.Status (or at the end of the lane if beforeID is empty).
// All sibling rank updates are persisted atomically in a single SQLite/PG write transaction.
func (s *Service) placeIssueInLane(ctx context.Context, target *protocol.Issue, beforeID string) error {
	all, err := s.issueRepo.ListBoardWindow(ctx, 500, nil)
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
		_, _, txErr := db.RunTx(ctx, s.pool, func(tx *db.Tx) (struct{}, error) {
			for i := range siblings {
				if !dirtyIdx[i] {
					continue
				}
				if err := s.issueRepo.PutInTx(ctx, tx, &siblings[i]); err != nil {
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
func (s *Service) PreviewStatusUpdate(ctx context.Context, req protocol.IssueStatusUpdateInput) (protocol.Preview, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Move issue #%d (%s) from %s to %s", iss.Number, iss.Title, iss.Status, req.Status)},
	}, nil
}

// Delete removes an issue from store.IssueService and publishes BoardSlice.
func (s *Service) Delete(ctx context.Context, id string) *protocol.ApiError {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return apiErr
	}
	if err := s.issueRepo.Remove(ctx, iss.Id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.notifySlices(ctx, protocol.SliceMaskBoard)
	return nil
}

// PreviewDelete describes what deleting an issue would remove.
func (s *Service) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete issue #%d %q", iss.Number, iss.Title)}}, nil
}

// Review records a review verdict (pass or findings) on an issue.
func (s *Service) Review(ctx context.Context, req protocol.IssueReviewInput) (protocol.Issue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Issue{}, apiErr
	}
	was := iss
	now := s.nowMS()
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
				Id:   kitcore.PrefixedID("fnd"),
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
	if err := s.issueRepo.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if len(cleanFindings) > 0 && iss.Status != protocol.IssueStatusDone && iss.Status != protocol.IssueStatusCanceled {
		_, _, _ = s.issueRepo.CreateComment(ctx, store.NewIssueComment{
			ID:        kitcore.PrefixedID("icm"),
			IssueID:   iss.Id,
			Author:    actor.From(ctx).ActorRef(),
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
			cb(ctx, iss.Id)
		}
	}
	s.notifySlices(ctx, protocol.SliceMaskBoard)
	return iss, nil
}

// SetBodyNote links a documentation note ID to an issue as its BodyNoteId.
func (s *Service) SetBodyNote(ctx context.Context, id, noteID string) (protocol.Issue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Issue{}, apiErr
	}
	iss.BodyNoteId = strings.TrimSpace(noteID)
	if err := s.issueRepo.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	s.notifySlices(ctx, protocol.SliceMaskBoard)
	return iss, nil
}

// CommentList lists standalone comments on an issue via store.IssueService.
