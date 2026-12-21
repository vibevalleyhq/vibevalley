package store

import (
	"context"
	"database/sql"
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

func issueEncodeOptJSON[T any](v *T) (sql.NullString, error) {
	if v == nil {
		return sql.NullString{}, nil
	}
	s, err := db.EncodeJSON(*v)
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: s, Valid: true}, nil
}

func previewForMarkdown(description string) protocol.NotePreview {
	prev := markdown.ExtractPreview(description, 140)
	var heading *string
	if prev.Heading != "" {
		h := prev.Heading
		heading = &h
	}
	return protocol.NotePreview{
		Tag: protocol.NotePreviewTagDoc,
		Doc: &protocol.NotePreviewDoc{
			Heading:    heading,
			Excerpt:    prev.Excerpt,
			BlockCount: uint32(prev.BlockCount),
			SlideCount: 0,
			Outline:    []protocol.NotePreviewOutlineItem{},
		},
	}
}

func ensureIssueBodyNotesImpl(ctx context.Context, exec db.Executor, issues []*protocol.Issue) error {
	if len(issues) == 0 {
		return nil
	}
	unique := make(map[string]*protocol.Issue, len(issues))
	noteIDs := make([]string, 0, len(issues))
	for _, iss := range issues {
		if iss.BodyNoteId == "" {
			iss.BodyNoteId = "issue-" + iss.Id
		}
		if _, ok := unique[iss.BodyNoteId]; !ok {
			unique[iss.BodyNoteId] = iss
			noteIDs = append(noteIDs, iss.BodyNoteId)
		}
	}
	q := sqliteQ(exec)
	existingSeq := make(map[string]int64, len(noteIDs))
	for start := 0; start < len(noteIDs); start += MaxSQLBindParams {
		chunk := noteIDs[start:min(start+MaxSQLBindParams, len(noteIDs))]
		rows, err := q.IssueListNoteSeqByIDs(ctx, chunk)
		if err != nil {
			return wrapErr("issue.ensure_body_notes.select", err)
		}
		for _, r := range rows {
			existingSeq[r.ID] = r.Seq
		}
	}

	emptyTouched := mustJSONStringSlice(nil)
	for _, noteID := range noteIDs {
		iss := unique[noteID]
		seq, exists := existingSeq[noteID]
		if !exists {
			previewJSON, err := db.EncodeJSON(previewForMarkdown(iss.Description))
			if err != nil {
				return wrapErr("issue.ensure_body_notes.preview", err)
			}
			if err := q.IssueInsertBodyNote(ctx, sqlitegen.IssueInsertBodyNoteParams{
				ID:                noteID,
				Title:             iss.Title,
				NoteType:          string(protocol.NoteTypeDoc),
				PreviewJson:       sql.NullString{String: previewJSON, Valid: true},
				HumanTouchedPaths: emptyTouched,
				CreatedAt:         iss.CreatedAt,
				UpdatedAt:         iss.CreatedAt,
			}); err != nil {
				return wrapErr("issue.ensure_body_notes.insert", err)
			}
		} else if seq == 0 {
			previewJSON, err := db.EncodeJSON(previewForMarkdown(iss.Description))
			if err != nil {
				return wrapErr("issue.ensure_body_notes.preview", err)
			}
			if err := q.IssueUpdateUntouchedBodyNote(ctx, sqlitegen.IssueUpdateUntouchedBodyNoteParams{
				Title:       iss.Title,
				PreviewJson: sql.NullString{String: previewJSON, Valid: true},
				ID:          noteID,
			}); err != nil {
				return wrapErr("issue.ensure_body_notes.update", err)
			}
		}
	}
	return nil
}

func issueBuildUpsertParams(t *protocol.Issue) (sqlitegen.IssueUpsertParams, error) {
	var storedEv *storedDeliveryEvidence
	if t.DeliveryEvidence != nil || t.DeliveryReceipt != nil {
		ev := storedDeliveryEvidence{Receipt: t.DeliveryReceipt}
		if t.DeliveryEvidence != nil {
			ev.Reviews = t.DeliveryEvidence.Reviews
			ev.Check = t.DeliveryEvidence.Check
			ev.MergedCommit = t.DeliveryEvidence.MergedCommit
		}
		if ev.Reviews == nil {
			ev.Reviews = []protocol.CodeReview{}
		}
		storedEv = &ev
	}
	var canceledStr, deliveredStr *string
	if t.Canceled != nil {
		v := string(*t.Canceled)
		canceledStr = &v
	}
	if t.Delivered != nil {
		v := string(*t.Delivered)
		deliveredStr = &v
	}
	var startAt, dueAt *int64
	if t.StartAt != nil {
		v := int64(math.Round(float64(*t.StartAt)))
		startAt = &v
	}
	if t.DueAt != nil {
		v := int64(math.Round(float64(*t.DueAt)))
		dueAt = &v
	}

	var firstErr error
	enc := func(v any) string {
		if firstErr != nil {
			return ""
		}
		s, err := db.EncodeJSON(v)
		if err != nil {
			firstErr = err
		}
		return s
	}
	encOpt := func(s sql.NullString, err error) sql.NullString {
		if err != nil && firstErr == nil {
			firstErr = err
		}
		return s
	}

	mandateJSON := enc(t.Mandate)
	constraintsJSON := encOpt(issueEncodeOptJSON(t.Constraints))
	conflictJSON := encOpt(issueEncodeOptJSON(t.Conflict))
	lastRunJSON := encOpt(issueEncodeOptJSON(t.LastRun))
	answerJSON := encOpt(issueEncodeOptJSON(t.Answer))
	delivEvJSON := encOpt(issueEncodeOptJSON(storedEv))
	blockedByJSON := enc(protocol.NonNilSlice(t.BlockedBy))
	findingsJSON := enc(protocol.NonNilSlice(t.Findings))
	questionsJSON := enc(protocol.NonNilSlice(t.Questions))
	assignmentsJSON := enc(protocol.NonNilSlice(t.Assignments))
	attachmentsJSON := enc(protocol.NonNilSlice(t.Attachments))
	tagsJSON := enc(protocol.NonNilSlice(t.Tags))
	ownerJSON := encOpt(issueEncodeOptJSON(t.Owner))
	refiningJSON := encOpt(issueEncodeOptJSON(t.Refining))
	acceptanceJSON := encOpt(issueEncodeOptJSON(t.Acceptance))
	if firstErr != nil {
		return sqlitegen.IssueUpsertParams{}, firstErr
	}

	effectiveStatus := t.Status
	if t.Delivered != nil {
		effectiveStatus = protocol.IssueStatusDone
	} else if t.Canceled != nil || t.ClosedAt != nil {
		effectiveStatus = protocol.IssueStatusCanceled
	}

	return sqlitegen.IssueUpsertParams{
		ID:               t.Id,
		Number:           t.Number,
		Title:            t.Title,
		Repo:             nullString(t.Repo),
		MachineID:        nullString(t.MachineId),
		Priority:         string(t.Priority),
		Status:           string(effectiveStatus),
		Rank:             nullInt64(t.Rank),
		Deliver:          string(t.Deliver),
		Parent:           nullString(t.Parent),
		CreatedAt:        t.CreatedAt,
		QueuedAt:         nullInt64(t.QueuedAt),
		ClosedAt:         nullInt64(t.ClosedAt),
		ReviewedAt:       nullInt64(t.ReviewedAt),
		Canceled:         nullString(canceledStr),
		Delivered:        nullString(deliveredStr),
		Mandate:          mandateJSON,
		Constraints:      constraintsJSON,
		Conflict:         conflictJSON,
		LastRun:          lastRunJSON,
		Answer:           answerJSON,
		DeliveryEvidence: delivEvJSON,
		BlockedBy:        blockedByJSON,
		Findings:         findingsJSON,
		Questions:        questionsJSON,
		Assignments:      assignmentsJSON,
		Attachments:      attachmentsJSON,
		TagsJson:         tagsJSON,
		StartAt:          nullInt64(startAt),
		DueAt:            nullInt64(dueAt),
		Owner:            ownerJSON,
		BodyNoteID:       t.BodyNoteId,
		Refining:         refiningJSON,
		AcceptanceNoteID: nullString(t.AcceptanceNoteId),
		Acceptance:       acceptanceJSON,
	}, nil
}

func issueBuildUpdateCheckedParams(t *protocol.Issue, expectedRev int64) (sqlitegen.IssueUpdateCheckedParams, error) {
	u, err := issueBuildUpsertParams(t)
	if err != nil {
		return sqlitegen.IssueUpdateCheckedParams{}, err
	}
	return sqlitegen.IssueUpdateCheckedParams{
		Number:           u.Number,
		Title:            u.Title,
		Repo:             u.Repo,
		MachineID:        u.MachineID,
		Priority:         u.Priority,
		Status:           u.Status,
		Rank:             u.Rank,
		Deliver:          u.Deliver,
		Parent:           u.Parent,
		CreatedAt:        u.CreatedAt,
		QueuedAt:         u.QueuedAt,
		ClosedAt:         u.ClosedAt,
		ReviewedAt:       u.ReviewedAt,
		Canceled:         u.Canceled,
		Delivered:        u.Delivered,
		Mandate:          u.Mandate,
		Constraints:      u.Constraints,
		Conflict:         u.Conflict,
		LastRun:          u.LastRun,
		Answer:           u.Answer,
		DeliveryEvidence: u.DeliveryEvidence,
		BlockedBy:        u.BlockedBy,
		Findings:         u.Findings,
		Questions:        u.Questions,
		Assignments:      u.Assignments,
		Attachments:      u.Attachments,
		TagsJson:         u.TagsJson,
		StartAt:          u.StartAt,
		DueAt:            u.DueAt,
		Owner:            u.Owner,
		BodyNoteID:       u.BodyNoteID,
		Refining:         u.Refining,
		AcceptanceNoteID: u.AcceptanceNoteID,
		Acceptance:       u.Acceptance,
		ID:               u.ID,
		Revision:         expectedRev,
	}, nil
}

func syncIssueSessionOwnersImpl(ctx context.Context, exec db.Executor, t *protocol.Issue) error {
	var sessionIDs []string
	for _, a := range t.Assignments {
		for _, e := range a.Executions {
			if e.Kind == protocol.ExecutionKindWorker {
				sessionIDs = append(sessionIDs, e.Session)
			}
		}
	}
	if t.Refining != nil {
		sessionIDs = append(sessionIDs, t.Refining.Session)
	}
	for _, sid := range sessionIDs {
		if err := setSessionOwnerImpl(ctx, exec, sid, "issue", t.Id); err != nil {
			return err
		}
	}
	return nil
}

func putIssueImpl(ctx context.Context, exec db.Executor, t *protocol.Issue) error {
	cp := *t
	if err := ensureIssueBodyNotesImpl(ctx, exec, []*protocol.Issue{&cp}); err != nil {
		return err
	}
	params, err := issueBuildUpsertParams(&cp)
	if err != nil {
		return wrapErr("issue.put", err)
	}
	if err := sqliteQ(exec).IssueUpsert(ctx, params); err != nil {
		return wrapErr("issue.put", err)
	}
	t.BodyNoteId = cp.BodyNoteId
	return syncIssueSessionOwnersImpl(ctx, exec, &cp)
}

func putIssueCheckedImpl(ctx context.Context, exec db.Executor, t *protocol.Issue, expectedRev int64) (int64, error) {
	cp := *t
	if err := ensureIssueBodyNotesImpl(ctx, exec, []*protocol.Issue{&cp}); err != nil {
		return 0, err
	}
	params, err := issueBuildUpdateCheckedParams(&cp, expectedRev)
	if err != nil {
		return 0, wrapErr("issue cas update", err)
	}
	nextRev, err := sqliteQ(exec).IssueUpdateChecked(ctx, params)
	if db.IsNotFound(err) {
		return 0, wrapErr("issue cas update", &db.RevisionConflictError{
			Table:    "issue",
			ID:       cp.Id,
			Expected: expectedRev,
		})
	}
	if err != nil {
		return 0, wrapErr("issue cas update", err)
	}
	if err := syncIssueSessionOwnersImpl(ctx, exec, &cp); err != nil {
		return 0, err
	}
	t.BodyNoteId = cp.BodyNoteId
	return nextRev, nil
}

var issueDirtyStamps = []protocol.DomainStampKind{protocol.StampIssues}

// WriteTx executes fn inside a tracked write transaction on the shared database pool.
func (s *IssueRepo) WriteTx(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *db.Tx) error) error {
	return s.db.WriteTx(ctx, mask, stamps, fn)
}

func (s *IssueRepo) SetAcceptanceProgressInTx(ctx context.Context, tx *db.Tx, noteID string, progress protocol.AcceptanceProgress) (bool, error) {
	raw, err := db.EncodeJSON(progress)
	if err != nil {
		return false, wrapErr("issue.set_acceptance_progress.encode", err)
	}
	n, err := sqliteQ(tx).IssueSetAcceptanceProgress(ctx, sqlitegen.IssueSetAcceptanceProgressParams{
		Acceptance:       sql.NullString{String: raw, Valid: true},
		AcceptanceNoteID: sql.NullString{String: noteID, Valid: true},
	})
	if err == nil && n > 0 {
		s.db.markTxDirty(tx, protocol.SliceMaskBoard, protocol.StampIssues)
	}
	return n > 0, wrapErr("issue.set_acceptance_progress", err)
}

func (s *IssueRepo) Put(ctx context.Context, iss *protocol.Issue) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskBoard, issueDirtyStamps, func(tx *db.Tx) error {
		return putIssueImpl(ctx, tx, iss)
	})
}

func (s *IssueRepo) PutInTx(ctx context.Context, tx *db.Tx, iss *protocol.Issue) error {
	if err := putIssueImpl(ctx, tx, iss); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskBoard, protocol.StampIssues)
	return nil
}

func (s *IssueRepo) PutChecked(ctx context.Context, iss *protocol.Issue, expectedRevision int64) (int64, error) {
	var rev int64
	err := s.db.WriteTx(ctx, protocol.SliceMaskBoard, issueDirtyStamps, func(tx *db.Tx) error {
		r, err := putIssueCheckedImpl(ctx, tx, iss, expectedRevision)
		if err != nil {
			return err
		}
		rev = r
		return nil
	})
	return rev, err
}

func (s *IssueRepo) PutCheckedInTx(ctx context.Context, tx *db.Tx, iss *protocol.Issue, expectedRevision int64) (int64, error) {
	rev, err := putIssueCheckedImpl(ctx, tx, iss, expectedRevision)
	if err != nil {
		return 0, err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskBoard, protocol.StampIssues)
	return rev, nil
}

func (s *IssueRepo) PutBatch(ctx context.Context, issues []protocol.Issue) error {
	if len(issues) == 0 {
		return nil
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskBoard, issueDirtyStamps, func(tx *db.Tx) error {
		// Deduplicate by id (last-write-wins) so each issue is upserted once per batch.
		indexByID := make(map[string]int, len(issues))
		deduped := make([]*protocol.Issue, 0, len(issues))
		for i := range issues {
			cp := issues[i]
			if idx, ok := indexByID[cp.Id]; ok {
				deduped[idx] = &cp
			} else {
				indexByID[cp.Id] = len(deduped)
				deduped = append(deduped, &cp)
			}
		}
		if err := ensureIssueBodyNotesImpl(ctx, tx, deduped); err != nil {
			return err
		}
		q := sqliteQ(tx)
		for _, item := range deduped {
			params, err := issueBuildUpsertParams(item)
			if err != nil {
				return wrapErr("issue.put_batch", err)
			}
			if err := q.IssueUpsert(ctx, params); err != nil {
				return wrapErr("issue.put_batch", err)
			}
		}
		return nil
	})
}

func (s *IssueRepo) Remove(ctx context.Context, id string) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskBoard, issueDirtyStamps, func(tx *db.Tx) error {
		return wrapErr("delete issue", sqliteQ(tx).IssueDelete(ctx, id))
	})
}

func (s *IssueRepo) GetAutoReview(ctx context.Context, issueID string) (*IssueAutoReviewState, error) {
	raw, err := sqliteQ(s.db.reader()).IssueGetAutoReview(ctx, issueID)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.get_auto_review", err)
	}
	if !raw.Valid {
		return nil, nil
	}
	st, err := db.DecodeJSON[IssueAutoReviewState](raw.String)
	if err != nil {
		return nil, errCustom("corrupt issue.auto_review JSON: " + err.Error())
	}
	return &st, nil
}

func (s *IssueRepo) SetAutoReview(ctx context.Context, issueID string, state *IssueAutoReviewState) error {
	raw, err := issueEncodeOptJSON(state)
	if err != nil {
		return wrapErr("issue.set_auto_review.encode", err)
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskBoard, issueDirtyStamps, func(tx *db.Tx) error {
		err := sqliteQ(tx).IssueSetAutoReview(ctx, sqlitegen.IssueSetAutoReviewParams{
			AutoReview: raw,
			ID:         issueID,
		})
		return wrapErr("update issue.auto_review", err)
	})
}
