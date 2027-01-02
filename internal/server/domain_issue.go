package server

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

// issueDeps declares the explicit, immutable dependencies of the Issue service.
type issueDeps struct {
	IssueRepo         *store.IssueRepo
	LinkRepo          *store.EntityLinkRepo
	SessionRepo       *store.SessionRepo
	OutboxRepo        *store.OutboxRepo
	SessionsForIssues func(ctx context.Context, hintIDs, issueIDs []string) ([]protocol.Session, error)
	Clock             kitcore.Clock
	WorkRoot          string
	ListRepos         func(ctx context.Context) []protocol.RepoSummary
	OnDone            func(ctx context.Context, issueID string)
	OnIssueAssigned   func()
	OnIssueComment    func(ctx context.Context, iss protocol.Issue, author protocol.ActorRef, commentID, body string)
	CreateBodyNote    func(ctx context.Context, title, markdown string) (string, error)
	AttachBodyNote    func(ctx context.Context, noteID, issueID string) error
	DeleteBodyNote    func(ctx context.Context, noteID string) error
	SyncBodyNote      func(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error)
	NextSeq           func(ctx context.Context) int64
}

// issueService manages board issues, comments, reviews, splits, and triage
// persisted directly through store.IssueRepo.
type issueService struct {
	mu                sync.Mutex
	issueRepo         *store.IssueRepo
	linkRepo          *store.EntityLinkRepo
	sessionRepo       *store.SessionRepo
	outboxRepo        *store.OutboxRepo
	sessionsForIssues func(ctx context.Context, hintIDs, issueIDs []string) ([]protocol.Session, error)
	clock             kitcore.Clock
	workRoot          string
	listRepos         func(ctx context.Context) []protocol.RepoSummary
	onDone            func(ctx context.Context, issueID string)
	onIssueAssigned   func()
	onIssueComment    func(ctx context.Context, iss protocol.Issue, author protocol.ActorRef, commentID, body string)
	createBodyNote    func(ctx context.Context, title, markdown string) (string, error)
	attachBodyNote    func(ctx context.Context, noteID, issueID string) error
	deleteBodyNote    func(ctx context.Context, noteID string) error
	syncBodyNote      func(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error)
	nextSeqFn         func(ctx context.Context) int64
	nextNum           atomic.Int64
	triage            map[string]protocol.BacklogTriageSuggestion
	dismissedTriage   map[string]bool
}

// openIssueService initializes issueService from store.IssueRepo with explicit immutable dependencies.
func openIssueService(ctx context.Context, deps issueDeps) *issueService {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	svc := &issueService{
		issueRepo:         deps.IssueRepo,
		linkRepo:          deps.LinkRepo,
		sessionRepo:       deps.SessionRepo,
		outboxRepo:        deps.OutboxRepo,
		sessionsForIssues: deps.SessionsForIssues,
		clock:             clk,
		workRoot:          deps.WorkRoot,
		listRepos:         deps.ListRepos,
		onDone:            deps.OnDone,
		onIssueAssigned:   deps.OnIssueAssigned,
		onIssueComment:    deps.OnIssueComment,
		createBodyNote:    deps.CreateBodyNote,
		attachBodyNote:    deps.AttachBodyNote,
		deleteBodyNote:    deps.DeleteBodyNote,
		syncBodyNote:      deps.SyncBodyNote,
		nextSeqFn:         deps.NextSeq,
		triage:            make(map[string]protocol.BacklogTriageSuggestion),
		dismissedTriage:   make(map[string]bool),
	}
	maxN, _ := deps.IssueRepo.MaxNumber(ctx)
	svc.nextNum.Store(maxN)
	return svc
}

func (s *issueService) enqueueBotAssignmentIfNeeded(ctx context.Context, was, now protocol.Issue, ts int64) {
	if s.outboxRepo == nil || now.Status.IsClosed() || now.Owner == nil || now.Owner.Kind != protocol.ActorRefKindBot {
		return
	}
	ownerChanged := was.Owner == nil || was.Owner.Kind != protocol.ActorRefKindBot || was.Owner.Id != now.Owner.Id
	enteredActive := (now.Status == protocol.IssueStatusTodo || now.Status == protocol.IssueStatusInProgress) && was.Status != now.Status
	if !ownerChanged && !enteredActive {
		return
	}
	payload := fmt.Sprintf(`{"issueId":%q,"botId":%q,"status":%q}`, now.Id, now.Owner.Id, now.Status)
	key := fmt.Sprintf("issue.assigned:%s:%s:%s:%d", now.Id, now.Owner.Id, now.Status, ts)
	if _, inserted, err := s.outboxRepo.Enqueue(ctx, issueAssignedOutboxTopic, key, payload, ts, ts); err == nil && inserted && s.onIssueAssigned != nil {
		s.onIssueAssigned()
	}
}

func (s *issueService) nowMS() int64 {
	return s.clock.Now().UnixMilli()
}

func (s *issueService) nextSeq(ctx context.Context) int64 {
	if s.nextSeqFn != nil {
		return s.nextSeqFn(ctx)
	}
	return 0
}

// List returns issues filtered by IssueFilter in SQL, newest first.
func (s *issueService) List(ctx context.Context, filter protocol.IssueFilter) []protocol.Issue {
	items, err := s.issueRepo.ListFiltered(ctx, filter)
	if err != nil || items == nil {
		return []protocol.Issue{}
	}
	return items
}

// Get loads a single issue by id (or numeric ref) from store.IssueRepo.
func (s *issueService) Get(ctx context.Context, id string) (protocol.Issue, *protocol.ApiError) {
	iss, err := s.issueRepo.GetByRef(ctx, id)
	if err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if iss == nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeIssueNotFound, "issue not found")
	}
	return *iss, nil
}

func resolveIssueOwner(owner *protocol.ActorRef, agent *string) *protocol.ActorRef {
	if owner != nil {
		return owner
	}
	if agent != nil {
		if agID := strings.TrimSpace(*agent); agID != "" {
			ref := protocol.ActorRefBot(agID)
			return &ref
		}
	}
	return nil
}

func applyStatusEditPatch(iss *protocol.Issue, edit *protocol.IssueUpdate) (editDesc *string, editRelations bool) {
	if edit == nil {
		return nil, false
	}
	if edit.Title != nil {
		if t := strings.TrimSpace(*edit.Title); t != "" {
			iss.Title = t
		}
	}
	if edit.Description != nil {
		iss.Description = *edit.Description
		editDesc = edit.Description
	}
	if edit.Repo != nil {
		iss.Repo = edit.Repo
	}
	if edit.MachineId != nil {
		iss.MachineId = edit.MachineId
	}
	if edit.Priority != nil {
		iss.Priority = *edit.Priority
	}
	if edit.Deliver != nil {
		iss.Deliver = *edit.Deliver
	}
	if edit.Parent != nil {
		iss.Parent = edit.Parent
	}
	if edit.BlockedBy != nil {
		iss.BlockedBy = *edit.BlockedBy
	}
	if edit.Tags != nil {
		iss.Tags = *edit.Tags
	}
	if edit.StartAt != nil {
		iss.StartAt = edit.StartAt
	}
	if edit.DueAt != nil {
		iss.DueAt = edit.DueAt
	}
	if edit.Owner != nil {
		iss.Owner = edit.Owner
	}
	if edit.Relations != nil {
		iss.Relations = *edit.Relations
		editRelations = true
	}
	if edit.DeliveryReceipt != nil {
		iss.DeliveryReceipt = edit.DeliveryReceipt
	}
	return editDesc, editRelations
}

// Create inserts a new issue into store.IssueRepo and publishes BoardSlice.
func (s *issueService) Create(ctx context.Context, req protocol.IssueRequest) (protocol.AppliedIssue, *protocol.ApiError) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "issue title is required")
	}
	now := s.nowMS()
	id := xid.Prefixed("iss")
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
	createdNoteID := ""
	if req.BodyNoteId != nil && strings.TrimSpace(*req.BodyNoteId) != "" {
		bodyNote = strings.TrimSpace(*req.BodyNoteId)
	} else {
		if s.createBodyNote == nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, "body note creator unavailable")
		}
		noteID, err := s.createBodyNote(ctx, title, desc)
		if err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		noteID = strings.TrimSpace(noteID)
		if noteID == "" {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, "created body note ID is empty")
		}
		createdNoteID = noteID
		bodyNote = noteID
	}
	owner := resolveIssueOwner(req.Owner, req.Agent)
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
		Owner:       owner,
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
		if createdNoteID != "" && s.deleteBodyNote != nil {
			if delErr := s.deleteBodyNote(ctx, createdNoteID); delErr != nil {
				slog.Warn("failed to compensate body note after issue insert error", "noteId", createdNoteID, "issueId", iss.Id, "err", delErr)
			}
		}
		return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if req.Relations != nil && s.linkRepo != nil {
		if err := s.linkRepo.ReplaceIssueRelations(ctx, iss.Id, iss.Relations, ActorFrom(ctx).ParticipantString(), now); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if createdNoteID != "" && s.attachBodyNote != nil {
		if err := s.attachBodyNote(ctx, createdNoteID, iss.Id); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	s.enqueueBotAssignmentIfNeeded(ctx, protocol.Issue{}, iss, now)
	seq := s.nextSeq(ctx)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// Update patches an existing issue in store.IssueRepo.
func (s *issueService) Update(ctx context.Context, req protocol.IssueUpdateInput) (protocol.AppliedIssue, *protocol.ApiError) {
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
	if owner := resolveIssueOwner(req.Owner, req.Agent); owner != nil {
		iss.Owner = owner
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
		if syncBody := s.syncBodyNote; syncBody != nil {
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
		if err := s.linkRepo.ReplaceIssueRelations(ctx, iss.Id, iss.Relations, ActorFrom(ctx).ParticipantString(), s.nowMS()); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	s.recordActivities(ctx, was, iss)
	s.enqueueBotAssignmentIfNeeded(ctx, was, iss, s.nowMS())
	seq := s.nextSeq(ctx)
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// UpdateStatus transitions an issue between board lanes.
func (s *issueService) UpdateStatus(ctx context.Context, req protocol.IssueStatusUpdateInput) (protocol.AppliedIssue, *protocol.ApiError) {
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
	editDesc, editRelations := applyStatusEditPatch(&iss, req.Edit)
	iss.Stage = protocol.IssueStage{State: stageForStatus(req.Status), Since: &now}
	if req.Status == protocol.IssueStatusTodo && (prev != req.Status || iss.QueuedAt == nil) {
		iss.QueuedAt = &now
	} else if req.Status == protocol.IssueStatusBacklog {
		iss.QueuedAt = nil
	}
	if req.Edit == nil || req.Edit.Owner == nil {
		if owner := resolveIssueOwner(nil, req.Agent); owner != nil {
			iss.Owner = owner
		}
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
		if syncBody := s.syncBodyNote; syncBody != nil {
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
		if err := s.linkRepo.ReplaceIssueRelations(ctx, iss.Id, iss.Relations, ActorFrom(ctx).ParticipantString(), s.nowMS()); err != nil {
			return protocol.AppliedIssue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	s.recordActivities(ctx, was, iss)
	s.enqueueBotAssignmentIfNeeded(ctx, was, iss, now)
	seq := s.nextSeq(ctx)
	if prev != protocol.IssueStatusDone && iss.Status == protocol.IssueStatusDone {
		s.mu.Lock()
		cb := s.onDone
		s.mu.Unlock()
		if cb != nil {
			cb(ctx, iss.Id)
		}
	}
	return protocol.AppliedIssue{Issue: iss, Seq: seq}, nil
}

// placeIssueInLane assigns target.Rank so core.IssueOrder places target immediately
// before beforeID within target.Status (or at the end of the lane if beforeID is empty).
// All sibling rank updates are persisted atomically in a single SQLite/PG write transaction.
func (s *issueService) placeIssueInLane(ctx context.Context, target *protocol.Issue, beforeID string) error {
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
		return s.issueRepo.WriteTx(ctx, 0, nil, func(tx *store.Tx) error {
			for i := range siblings {
				if !dirtyIdx[i] {
					continue
				}
				if err := s.issueRepo.PutInTx(ctx, tx, &siblings[i]); err != nil {
					return err
				}
			}
			return nil
		})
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
func (s *issueService) PreviewStatusUpdate(ctx context.Context, req protocol.IssueStatusUpdateInput) (protocol.Preview, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Move issue #%d (%s) from %s to %s", iss.Number, iss.Title, iss.Status, req.Status)},
	}, nil
}

// Delete removes an issue from store.IssueRepo and publishes BoardSlice.
func (s *issueService) Delete(ctx context.Context, id string) *protocol.ApiError {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return apiErr
	}
	if err := s.issueRepo.Remove(ctx, iss.Id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// PreviewDelete describes what deleting an issue would remove.
func (s *issueService) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete issue #%d %q", iss.Number, iss.Title)}}, nil
}

// Review records a review verdict (pass or findings) on an issue.
func (s *issueService) Review(ctx context.Context, req protocol.IssueReviewInput) (protocol.Issue, *protocol.ApiError) {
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
				Id:   xid.Prefixed("fnd"),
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
			ID:        xid.Prefixed("icm"),
			IssueID:   iss.Id,
			Author:    ActorFrom(ctx).ActorRef(),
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
	return iss, nil
}

// SetBodyNote links a documentation note ID to an issue as its BodyNoteId.
func (s *issueService) SetBodyNote(ctx context.Context, id, noteID string) (protocol.Issue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Issue{}, apiErr
	}
	trimmed := strings.TrimSpace(noteID)
	if trimmed == "" {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "body note ID cannot be empty")
	}
	iss.BodyNoteId = trimmed
	if err := s.issueRepo.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return iss, nil
}

// SetAcceptanceNote links an Acceptance Base note ID and refreshes cached progress on the issue.
func (s *issueService) SetAcceptanceNote(ctx context.Context, id, noteID string, progress *protocol.AcceptanceProgress) (protocol.Issue, *protocol.ApiError) {
	iss, apiErr := s.Get(ctx, id)
	if apiErr != nil {
		return protocol.Issue{}, apiErr
	}
	trimmed := strings.TrimSpace(noteID)
	if trimmed != "" {
		iss.AcceptanceNoteId = &trimmed
	}
	if progress != nil {
		p := *progress
		iss.Acceptance = &p
	}
	if err := s.issueRepo.Put(ctx, &iss); err != nil {
		return protocol.Issue{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return iss, nil
}

// CommentList lists standalone comments on an issue via store.IssueRepo.
