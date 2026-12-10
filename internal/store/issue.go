package store

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// IssueAutoReviewState holds per-issue auto-reviewer bookkeeping stored in `issue.auto_review`.
type IssueAutoReviewState struct {
	Rounds          int64   `json:"rounds"`
	LastSessionID   *string `json:"lastSessionId,omitempty"`
	LastSessionRuns int64   `json:"lastSessionRuns"`
}

type storedDeliveryEvidence struct {
	Reviews      []protocol.CodeReview         `json:"reviews"`
	Check        *protocol.ProjectCheckReceipt `json:"check,omitempty"`
	MergedCommit *string                       `json:"mergedCommit,omitempty"`
	Receipt      *protocol.DeliveryReceipt     `json:"receipt,omitempty"`
}

// NewIssueComment is the insert payload for a standalone `issue_comment` row.
type NewIssueComment struct {
	ID          string
	IssueID     string
	Author      protocol.ActorRef
	Body        string
	Mentions    []protocol.ActorRef
	Attachments []protocol.Attachment
	SendKey     *string
	CreatedAt   int64
}

// BoardProjectionSnapshot holds a consistent read-transaction snapshot of active sessions and board issues.
type BoardProjectionSnapshot struct {
	Sessions []protocol.Session
	Issues   []protocol.Issue
}

// IssueService provides dual-backend persistence for board issues (`issue`, `issue_comment`, `issue_activity`).
type IssueService struct {
	db *Database
}

func newIssueService(d *Database) *IssueService {
	return &IssueService{db: d}
}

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

func issueNullStrings(items []string) []sql.NullString {
	out := make([]sql.NullString, len(items))
	for i, s := range items {
		out[i] = sql.NullString{String: s, Valid: true}
	}
	return out
}

func summaryFromNotePreview(p *protocol.NotePreview) string {
	if p == nil {
		return ""
	}
	switch p.Tag {
	case protocol.NotePreviewTagDoc:
		if p.Doc != nil {
			return p.Doc.Excerpt
		}
	case protocol.NotePreviewTagMedia:
		if p.Media != nil && p.Media.Caption != nil {
			return *p.Media.Caption
		}
	}
	return ""
}

func previewForMarkdown(description string) protocol.NotePreview {
	trimmed := strings.TrimSpace(description)
	var heading *string
	var lines []string
	for rawLine := range strings.SplitSeq(trimmed, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if heading == nil && strings.HasPrefix(line, "#") {
			h := strings.TrimSpace(strings.TrimLeft(line, "#"))
			if h != "" {
				heading = &h
				continue
			}
		}
		lines = append(lines, line)
	}
	excerpt := strings.Join(lines, " ")
	if excerpt == "" && heading != nil {
		excerpt = *heading
	}
	blockCount := uint32(len(lines))
	if heading != nil {
		blockCount++
	}
	return protocol.NotePreview{
		Tag: protocol.NotePreviewTagDoc,
		Doc: &protocol.NotePreviewDoc{
			Heading:    heading,
			Excerpt:    excerpt,
			BlockCount: blockCount,
			SlideCount: 0,
			Outline:    []protocol.NotePreviewOutlineItem{},
		},
	}
}

type issueWithRev struct {
	issue protocol.Issue
	rev   int64
}

type issueSQLRow struct {
	ID               string
	Number           int64
	Title            string
	Repo             sql.NullString
	MachineID        sql.NullString
	Priority         string
	Status           string
	Rank             sql.NullInt64
	Deliver          string
	Parent           sql.NullString
	CreatedAt        int64
	QueuedAt         sql.NullInt64
	ClosedAt         sql.NullInt64
	ReviewedAt       sql.NullInt64
	Canceled         sql.NullString
	Delivered        sql.NullString
	Mandate          string
	Constraints      sql.NullString
	Conflict         sql.NullString
	LastRun          sql.NullString
	Answer           sql.NullString
	DeliveryEvidence sql.NullString
	BlockedBy        string
	Findings         string
	Questions        string
	Assignments      string
	Attachments      string
	TagsJson         string
	StartAt          sql.NullInt64
	DueAt            sql.NullInt64
	Owner            sql.NullString
	BodyNoteID       string
	AutoReview       sql.NullString
	Refining         sql.NullString
	AcceptanceNoteID sql.NullString
	Acceptance       sql.NullString
	Revision         int64
	NotePreview      sql.NullString
}

func decodeIssueSQLRow(r issueSQLRow) (issueWithRev, error) {
	priority, err := parseEnum("issue.priority", r.Priority, protocol.ParsePriority)
	if err != nil {
		return issueWithRev{}, err
	}
	status, err := parseEnum("issue.status", r.Status, protocol.ParseIssueStatus)
	if err != nil {
		return issueWithRev{}, err
	}
	deliver, err := parseEnum("issue.deliver", r.Deliver, protocol.ParseDeliverable)
	if err != nil {
		return issueWithRev{}, err
	}
	var canceled *protocol.IssueCanceled
	if r.Canceled.Valid {
		v, err := parseEnum("issue.canceled", r.Canceled.String, protocol.ParseIssueCanceled)
		if err != nil {
			return issueWithRev{}, err
		}
		canceled = &v
	}
	var delivered *protocol.Landing
	if r.Delivered.Valid {
		v, err := parseEnum("issue.delivered", r.Delivered.String, protocol.ParseLanding)
		if err != nil {
			return issueWithRev{}, err
		}
		delivered = &v
	}

	mandate, err := db.DecodeJSON[protocol.IssueMandate](r.Mandate)
	if err != nil {
		return issueWithRev{}, errCustom("corrupt issue.mandate JSON: " + err.Error())
	}
	blockedBy, err := db.DecodeJSON[[]protocol.IssueId](r.BlockedBy)
	if err != nil {
		return issueWithRev{}, errCustom("corrupt issue.blocked_by JSON: " + err.Error())
	}
	findings, err := db.DecodeJSON[[]protocol.Finding](r.Findings)
	if err != nil {
		return issueWithRev{}, errCustom("corrupt issue.findings JSON: " + err.Error())
	}
	questions, err := db.DecodeJSON[[]protocol.Question](r.Questions)
	if err != nil {
		return issueWithRev{}, errCustom("corrupt issue.questions JSON: " + err.Error())
	}
	assignments, err := db.DecodeJSON[[]protocol.Assignment](r.Assignments)
	if err != nil {
		return issueWithRev{}, errCustom("corrupt issue.assignments JSON: " + err.Error())
	}
	attachments, err := db.DecodeJSON[[]protocol.Attachment](r.Attachments)
	if err != nil {
		return issueWithRev{}, errCustom("corrupt issue.attachments JSON: " + err.Error())
	}
	tags, err := db.DecodeJSON[[]string](r.TagsJson)
	if err != nil {
		return issueWithRev{}, errCustom("corrupt issue.tags_json: " + err.Error())
	}

	item := protocol.Issue{
		Id:               r.ID,
		Number:           r.Number,
		Title:            r.Title,
		Repo:             optStringPtr(r.Repo),
		MachineId:        optStringPtr(r.MachineID),
		Priority:         priority,
		Status:           status,
		Rank:             optInt64Ptr(r.Rank),
		Deliver:          deliver,
		Parent:           optStringPtr(r.Parent),
		CreatedAt:        r.CreatedAt,
		QueuedAt:         optInt64Ptr(r.QueuedAt),
		ClosedAt:         optInt64Ptr(r.ClosedAt),
		ReviewedAt:       optInt64Ptr(r.ReviewedAt),
		Canceled:         canceled,
		Delivered:        delivered,
		Mandate:          mandate,
		BlockedBy:        blockedBy,
		Findings:         findings,
		Questions:        questions,
		Assignments:      assignments,
		Attachments:      attachments,
		Tags:             tags,
		BodyNoteId:       r.BodyNoteID,
		AcceptanceNoteId: optStringPtr(r.AcceptanceNoteID),
		Stage:            protocol.IssueStageDraft(r.CreatedAt),
	}
	if r.StartAt.Valid {
		v := protocol.JsNumber(float64(r.StartAt.Int64))
		item.StartAt = &v
	}
	if r.DueAt.Valid {
		v := protocol.JsNumber(float64(r.DueAt.Int64))
		item.DueAt = &v
	}
	if r.Owner.Valid {
		v, err := db.DecodeJSON[protocol.ActorRef](r.Owner.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.owner JSON: " + err.Error())
		}
		item.Owner = &v
	}
	if r.Constraints.Valid {
		v, err := db.DecodeJSON[protocol.IssueConstraints](r.Constraints.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.constraints JSON: " + err.Error())
		}
		item.Constraints = &v
	}
	if r.Conflict.Valid {
		v, err := db.DecodeJSON[protocol.Conflict](r.Conflict.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.conflict JSON: " + err.Error())
		}
		item.Conflict = &v
	}
	if r.LastRun.Valid {
		v, err := db.DecodeJSON[protocol.IssueLastRun](r.LastRun.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.last_run JSON: " + err.Error())
		}
		item.LastRun = &v
	}
	if r.Answer.Valid {
		v, err := db.DecodeJSON[protocol.IssueAnswer](r.Answer.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.answer JSON: " + err.Error())
		}
		item.Answer = &v
	}
	if r.Refining.Valid {
		v, err := db.DecodeJSON[protocol.IssueRefining](r.Refining.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.refining JSON: " + err.Error())
		}
		item.Refining = &v
	}
	if r.Acceptance.Valid {
		v, err := db.DecodeJSON[protocol.AcceptanceProgress](r.Acceptance.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.acceptance JSON: " + err.Error())
		}
		item.Acceptance = &v
	}
	if r.DeliveryEvidence.Valid {
		stored, err := db.DecodeJSON[storedDeliveryEvidence](r.DeliveryEvidence.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt issue.delivery_evidence JSON: " + err.Error())
		}
		item.DeliveryReceipt = stored.Receipt
		if len(stored.Reviews) > 0 || stored.Check != nil || stored.MergedCommit != nil {
			item.DeliveryEvidence = &protocol.DeliveryEvidence{
				Reviews:      stored.Reviews,
				Check:        stored.Check,
				MergedCommit: stored.MergedCommit,
			}
		}
	}
	if r.NotePreview.Valid {
		p, err := db.DecodeJSON[protocol.NotePreview](r.NotePreview.String)
		if err != nil {
			return issueWithRev{}, errCustom("corrupt note.preview_json: " + err.Error())
		}
		item.Description = summaryFromNotePreview(&p)
	}
	return issueWithRev{issue: item, rev: r.Revision}, nil
}

func decodeIssueSQLRows[T any](rows []T, conv func(T) issueSQLRow) ([]issueWithRev, error) {
	out := make([]issueWithRev, 0, len(rows))
	for _, r := range rows {
		dec, err := decodeIssueSQLRow(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, dec)
	}
	return out, nil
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
	existingSeq := make(map[string]int64, len(noteIDs))
	for start := 0; start < len(noteIDs); start += MaxSQLBindParams {
		end := min(start+MaxSQLBindParams, len(noteIDs))
		chunk := noteIDs[start:end]
		if isPostgres(exec) {
			if err := pgIssueListNoteSeqByIDs(ctx, exec, chunk, existingSeq); err != nil {
				return err
			}
		} else {
			rows, err := sqliteQ(exec).IssueListNoteSeqByIDs(ctx, chunk)
			if err != nil {
				return wrapErr("issue.ensure_body_notes.select", err)
			}
			for _, r := range rows {
				existingSeq[r.ID] = r.Seq
			}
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
			p := sqlitegen.IssueInsertBodyNoteParams{
				ID:                noteID,
				Title:             iss.Title,
				NoteType:          string(protocol.NoteTypeDoc),
				PreviewJson:       sql.NullString{String: previewJSON, Valid: true},
				HumanTouchedPaths: emptyTouched,
				CreatedAt:         iss.CreatedAt,
				UpdatedAt:         iss.CreatedAt,
			}
			var execErr error
			if isPostgres(exec) {
				execErr = pgIssueInsertBodyNote(ctx, exec, p)
			} else {
				execErr = sqliteQ(exec).IssueInsertBodyNote(ctx, p)
			}
			if execErr != nil {
				return wrapErr("issue.ensure_body_notes.insert", execErr)
			}
		} else if seq == 0 {
			previewJSON, err := db.EncodeJSON(previewForMarkdown(iss.Description))
			if err != nil {
				return wrapErr("issue.ensure_body_notes.preview", err)
			}
			p := sqlitegen.IssueUpdateUntouchedBodyNoteParams{
				Title:       iss.Title,
				PreviewJson: sql.NullString{String: previewJSON, Valid: true},
				ID:          noteID,
			}
			var execErr error
			if isPostgres(exec) {
				execErr = pgIssueUpdateUntouchedBodyNote(ctx, exec, p)
			} else {
				execErr = sqliteQ(exec).IssueUpdateUntouchedBodyNote(ctx, p)
			}
			if execErr != nil {
				return wrapErr("issue.ensure_body_notes.update", execErr)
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

	return sqlitegen.IssueUpsertParams{
		ID:               t.Id,
		Number:           t.Number,
		Title:            t.Title,
		Repo:             nullString(t.Repo),
		MachineID:        nullString(t.MachineId),
		Priority:         string(t.Priority),
		Status:           string(t.Status),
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

func getIssueWithRevisionImpl(ctx context.Context, exec db.Executor, id string) (*protocol.Issue, int64, error) {
	var (
		row issueSQLRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgIssueGetByID(ctx, exec, id)
	} else {
		r, e := sqliteQ(exec).IssueGetByID(ctx, id)
		row, err = issueSQLRow(r), e
	}
	if db.IsNotFound(err) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, wrapErr("issue.get", err)
	}
	dec, err := decodeIssueSQLRow(row)
	if err != nil {
		return nil, 0, err
	}
	items := []protocol.Issue{dec.issue}
	if err := hydrateIssueLinks(ctx, exec, items); err != nil {
		return nil, 0, err
	}
	return &items[0], dec.rev, nil
}

func findIssueByNumberImpl(ctx context.Context, exec db.Executor, number int64) (*protocol.Issue, error) {
	var (
		row issueSQLRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgIssueGetByNumber(ctx, exec, number)
	} else {
		r, e := sqliteQ(exec).IssueGetByNumber(ctx, number)
		row, err = issueSQLRow(r), e
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.find_by_number", err)
	}
	dec, err := decodeIssueSQLRow(row)
	if err != nil {
		return nil, err
	}
	items := []protocol.Issue{dec.issue}
	if err := hydrateIssueLinks(ctx, exec, items); err != nil {
		return nil, err
	}
	return &items[0], nil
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
	if isPostgres(exec) {
		err = pgIssueUpsert(ctx, exec, params)
	} else {
		err = sqliteQ(exec).IssueUpsert(ctx, params)
	}
	if err != nil {
		return wrapErr("issue.put", err)
	}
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
	var nextRev int64
	if isPostgres(exec) {
		nextRev, err = pgIssueUpdateChecked(ctx, exec, params)
	} else {
		nextRev, err = sqliteQ(exec).IssueUpdateChecked(ctx, params)
	}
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
	return nextRev, nil
}

func listOpenIssuesRawImpl(ctx context.Context, exec db.Executor, errOp string) ([]issueWithRev, error) {
	if isPostgres(exec) {
		return pgIssueListOpen(ctx, exec, errOp)
	}
	rows, err := sqliteQ(exec).IssueListOpen(ctx)
	if err != nil {
		return nil, wrapErr(errOp, err)
	}
	return decodeIssueSQLRows(rows, func(r sqlitegen.IssueListOpenRow) issueSQLRow { return issueSQLRow(r) })
}

func listBoardWindowImpl(ctx context.Context, exec db.Executor, keepClosed int, includeIDs []string) ([]protocol.Issue, error) {
	byID := make(map[string]protocol.Issue)

	// 1. All non-closed issues.
	openRaw, err := listOpenIssuesRawImpl(ctx, exec, "issue.board_window.open")
	if err != nil {
		return nil, err
	}
	for _, r := range openRaw {
		byID[r.issue.Id] = r.issue
	}

	// 2. Latest keepClosed closed top-level issues.
	if keepClosed > 0 {
		var closedRaw []issueWithRev
		if isPostgres(exec) {
			var err error
			closedRaw, err = pgIssueListClosedTopLevel(ctx, exec, keepClosed)
			if err != nil {
				return nil, err
			}
		} else {
			rows, err := sqliteQ(exec).IssueListClosedTopLevel(ctx, int64(keepClosed))
			if err != nil {
				return nil, wrapErr("issue.board_window.closed", err)
			}
			closedRaw, err = decodeIssueSQLRows(rows, func(r sqlitegen.IssueListClosedTopLevelRow) issueSQLRow { return issueSQLRow(r) })
			if err != nil {
				return nil, err
			}
		}
		for _, r := range closedRaw {
			byID[r.issue.Id] = r.issue
		}
	}

	// 3. Closed descendants of retained issues.
	frontier := make([]string, 0, len(byID))
	expanded := make(map[string]struct{}, len(byID))
	for id := range byID {
		frontier = append(frontier, id)
		expanded[id] = struct{}{}
	}
	for len(frontier) > 0 {
		var next []string
		for start := 0; start < len(frontier); start += MaxSQLBindParams {
			end := min(start+MaxSQLBindParams, len(frontier))
			chunk := frontier[start:end]
			var descRaw []issueWithRev
			if isPostgres(exec) {
				var err error
				descRaw, err = pgIssueListClosedByParents(ctx, exec, chunk)
				if err != nil {
					return nil, err
				}
			} else {
				rows, err := sqliteQ(exec).IssueListClosedByParents(ctx, issueNullStrings(chunk))
				if err != nil {
					return nil, wrapErr("issue.board_window.descendants", err)
				}
				descRaw, err = decodeIssueSQLRows(rows, func(r sqlitegen.IssueListClosedByParentsRow) issueSQLRow { return issueSQLRow(r) })
				if err != nil {
					return nil, err
				}
			}
			for _, r := range descRaw {
				if _, seen := expanded[r.issue.Id]; !seen {
					expanded[r.issue.Id] = struct{}{}
					next = append(next, r.issue.Id)
				}
				if _, ok := byID[r.issue.Id]; !ok {
					byID[r.issue.Id] = r.issue
				}
			}
		}
		frontier = next
	}

	// 4. Explicit includeIDs.
	var missing []string
	for _, id := range includeIDs {
		if _, ok := byID[id]; !ok {
			missing = append(missing, id)
		}
	}
	for start := 0; start < len(missing); start += MaxSQLBindParams {
		end := min(start+MaxSQLBindParams, len(missing))
		chunk := missing[start:end]
		var incRaw []issueWithRev
		if isPostgres(exec) {
			var err error
			incRaw, err = pgIssueListByIDs(ctx, exec, chunk)
			if err != nil {
				return nil, err
			}
		} else {
			rows, err := sqliteQ(exec).IssueListByIDs(ctx, chunk)
			if err != nil {
				return nil, wrapErr("issue.board_window.include", err)
			}
			incRaw, err = decodeIssueSQLRows(rows, func(r sqlitegen.IssueListByIDsRow) issueSQLRow { return issueSQLRow(r) })
			if err != nil {
				return nil, err
			}
		}
		for _, r := range incRaw {
			byID[r.issue.Id] = r.issue
		}
	}

	out := make([]protocol.Issue, 0, len(byID))
	for _, iss := range byID {
		out = append(out, iss)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	if err := hydrateIssueLinks(ctx, exec, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *IssueService) All(ctx context.Context) ([]protocol.Issue, error) {
	exec := s.db.reader()
	var (
		raw []issueWithRev
		err error
	)
	if isPostgres(exec) {
		raw, err = pgIssueListAll(ctx, exec)
	} else {
		rows, e := sqliteQ(exec).IssueListAll(ctx)
		if e != nil {
			return nil, wrapErr("issue.all", e)
		}
		raw, err = decodeIssueSQLRows(rows, func(r sqlitegen.IssueListAllRow) issueSQLRow { return issueSQLRow(r) })
	}
	if err != nil {
		return nil, err
	}
	items := make([]protocol.Issue, len(raw))
	for i, r := range raw {
		items[i] = r.issue
	}
	if err := hydrateIssueLinks(ctx, exec, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *IssueService) Get(ctx context.Context, id string) (*protocol.Issue, error) {
	iss, _, err := getIssueWithRevisionImpl(ctx, s.db.reader(), id)
	return iss, err
}

func (s *IssueService) GetInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Issue, error) {
	iss, _, err := getIssueWithRevisionImpl(ctx, tx, id)
	return iss, err
}

func (s *IssueService) GetWithRevision(ctx context.Context, id string) (*protocol.Issue, int64, error) {
	return getIssueWithRevisionImpl(ctx, s.db.reader(), id)
}

func (s *IssueService) GetWithRevisionInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Issue, int64, error) {
	return getIssueWithRevisionImpl(ctx, tx, id)
}

func (s *IssueService) GetByRef(ctx context.Context, ref string) (*protocol.Issue, error) {
	trimmed := strings.TrimSpace(ref)
	stripped := strings.TrimPrefix(trimmed, "#")
	if stripped == "" {
		return nil, nil
	}
	looksNumeric := strings.HasPrefix(trimmed, "#")
	if !looksNumeric {
		looksNumeric = true
		for i := 0; i < len(stripped); i++ {
			if stripped[i] < '0' || stripped[i] > '9' {
				looksNumeric = false
				break
			}
		}
	}
	if looksNumeric {
		if num, err := strconv.ParseInt(stripped, 10, 64); err == nil {
			if item, err := findIssueByNumberImpl(ctx, s.db.reader(), num); err != nil || item != nil {
				return item, err
			}
			iss, _, err := getIssueWithRevisionImpl(ctx, s.db.reader(), stripped)
			return iss, err
		}
	}
	if found, _, err := getIssueWithRevisionImpl(ctx, s.db.reader(), stripped); err != nil || found != nil {
		return found, err
	}
	if num, err := strconv.ParseInt(stripped, 10, 64); err == nil {
		return findIssueByNumberImpl(ctx, s.db.reader(), num)
	}
	return nil, nil
}

func (s *IssueService) ListDescendants(ctx context.Context, rootID string) ([]protocol.Issue, error) {
	exec := s.db.reader()
	var out []protocol.Issue
	visited := map[string]struct{}{rootID: {}}
	frontier := []string{rootID}
	for len(frontier) > 0 {
		var next []string
		for start := 0; start < len(frontier); start += MaxSQLBindParams {
			end := min(start+MaxSQLBindParams, len(frontier))
			chunk := frontier[start:end]
			var (
				raw []issueWithRev
				err error
			)
			if isPostgres(exec) {
				raw, err = pgIssueListByParents(ctx, exec, chunk)
			} else {
				rows, e := sqliteQ(exec).IssueListByParents(ctx, issueNullStrings(chunk))
				if e != nil {
					return nil, wrapErr("issue.list_descendants", e)
				}
				raw, err = decodeIssueSQLRows(rows, func(r sqlitegen.IssueListByParentsRow) issueSQLRow { return issueSQLRow(r) })
			}
			if err != nil {
				return nil, err
			}
			for _, r := range raw {
				if _, seen := visited[r.issue.Id]; !seen {
					visited[r.issue.Id] = struct{}{}
					next = append(next, r.issue.Id)
					out = append(out, r.issue)
				}
			}
		}
		frontier = next
	}
	if err := hydrateIssueLinks(ctx, exec, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *IssueService) ListBoardWindow(ctx context.Context, keepClosed int, includeIDs []string) ([]protocol.Issue, error) {
	return listBoardWindowImpl(ctx, s.db.reader(), keepClosed, includeIDs)
}

// BoardProjectionSnapshot reads active sessions and the board issue window inside one consistent read transaction.
func (s *IssueService) BoardProjectionSnapshot(ctx context.Context, sessions *SessionService, keepClosed int) (BoardProjectionSnapshot, error) {
	tx, err := s.db.BeginReadTx(ctx)
	if err != nil {
		return BoardProjectionSnapshot{}, err
	}
	defer func() { _ = tx.Rollback() }()

	sessList, err := sessions.AllInTx(ctx, tx)
	if err != nil {
		return BoardProjectionSnapshot{}, err
	}
	issList, err := listBoardWindowImpl(ctx, tx, keepClosed, nil)
	if err != nil {
		return BoardProjectionSnapshot{}, err
	}
	return BoardProjectionSnapshot{Sessions: sessList, Issues: issList}, nil
}

func (s *IssueService) ResolveIDOrNumber(ctx context.Context, rawRef string) (*string, error) {
	trimmed := strings.TrimSpace(rawRef)
	if trimmed == "" {
		return nil, nil
	}
	exec := s.db.reader()
	numStr := strings.TrimPrefix(trimmed, "#")
	var (
		id  string
		err error
	)
	if num, parseErr := strconv.ParseInt(numStr, 10, 64); parseErr == nil {
		if isPostgres(exec) {
			id, err = pgIssueResolveIDOrNumber(ctx, exec, trimmed, num)
		} else {
			id, err = sqliteQ(exec).IssueResolveIDOrNumber(ctx, sqlitegen.IssueResolveIDOrNumberParams{
				ID:     trimmed,
				Number: num,
			})
		}
	} else {
		if isPostgres(exec) {
			id, err = pgIssueResolveID(ctx, exec, trimmed)
		} else {
			id, err = sqliteQ(exec).IssueResolveID(ctx, trimmed)
		}
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.resolve_id_or_number", err)
	}
	return &id, nil
}

func (s *IssueService) FindByBodyNoteIDInTx(ctx context.Context, tx *db.Tx, noteID string) (*protocol.Issue, error) {
	var (
		row issueSQLRow
		err error
	)
	if isPostgres(tx) {
		row, err = pgIssueFindByBodyNoteID(ctx, tx, noteID)
	} else {
		r, e := sqliteQ(tx).IssueFindByBodyNoteID(ctx, noteID)
		row, err = issueSQLRow(r), e
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.find_by_body_note_id", err)
	}
	dec, err := decodeIssueSQLRow(row)
	if err != nil {
		return nil, err
	}
	return &dec.issue, nil
}

func (s *IssueService) FindByAcceptanceNoteID(ctx context.Context, noteID string) (*protocol.Issue, error) {
	exec := s.db.reader()
	arg := sql.NullString{String: noteID, Valid: true}
	var (
		row issueSQLRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgIssueFindByAcceptanceNoteID(ctx, exec, arg)
	} else {
		r, e := sqliteQ(exec).IssueFindByAcceptanceNoteID(ctx, arg)
		row, err = issueSQLRow(r), e
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.find_by_acceptance_note_id", err)
	}
	dec, err := decodeIssueSQLRow(row)
	if err != nil {
		return nil, err
	}
	return &dec.issue, nil
}

func (s *IssueService) SetAcceptanceProgressInTx(ctx context.Context, tx *db.Tx, noteID string, progress protocol.AcceptanceProgress) (bool, error) {
	raw, err := db.EncodeJSON(progress)
	if err != nil {
		return false, wrapErr("issue.set_acceptance_progress.encode", err)
	}
	p := sqlitegen.IssueSetAcceptanceProgressParams{
		Acceptance:       sql.NullString{String: raw, Valid: true},
		AcceptanceNoteID: sql.NullString{String: noteID, Valid: true},
	}
	var n int64
	if isPostgres(tx) {
		n, err = pgIssueSetAcceptanceProgress(ctx, tx, p)
	} else {
		n, err = sqliteQ(tx).IssueSetAcceptanceProgress(ctx, p)
	}
	return n > 0, wrapErr("issue.set_acceptance_progress", err)
}

func (s *IssueService) CountReferencingBodyNote(ctx context.Context, noteID string) (int64, error) {
	exec := s.db.reader()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgIssueCountReferencingBodyNote(ctx, exec, noteID)
	} else {
		n, err = sqliteQ(exec).IssueCountReferencingBodyNote(ctx, noteID)
	}
	return n, wrapErr("issue.count_referencing_body_note", err)
}

func (s *IssueService) Put(ctx context.Context, iss *protocol.Issue) error {
	return putIssueImpl(ctx, s.db.writer(), iss)
}

func (s *IssueService) PutInTx(ctx context.Context, tx *db.Tx, iss *protocol.Issue) error {
	return putIssueImpl(ctx, tx, iss)
}

func (s *IssueService) PutChecked(ctx context.Context, iss *protocol.Issue, expectedRevision int64) (int64, error) {
	rev, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		return putIssueCheckedImpl(ctx, tx, iss, expectedRevision)
	})
	return rev, err
}

func (s *IssueService) PutCheckedInTx(ctx context.Context, tx *db.Tx, iss *protocol.Issue, expectedRevision int64) (int64, error) {
	return putIssueCheckedImpl(ctx, tx, iss, expectedRevision)
}

func (s *IssueService) PutBatch(ctx context.Context, issues []protocol.Issue) error {
	if len(issues) == 0 {
		return nil
	}
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		// Deduplicate by id (last-write-wins) so PostgreSQL never sees duplicate conflict keys in one statement.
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
			return struct{}{}, err
		}
		pg := isPostgres(tx)
		for _, item := range deduped {
			params, err := issueBuildUpsertParams(item)
			if err != nil {
				return struct{}{}, wrapErr("issue.put_batch", err)
			}
			if pg {
				err = pgIssueUpsert(ctx, tx, params)
			} else {
				err = sqliteQ(tx).IssueUpsert(ctx, params)
			}
			if err != nil {
				return struct{}{}, wrapErr("issue.put_batch", err)
			}
		}
		return struct{}{}, nil
	})
	return err
}

func (s *IssueService) Remove(ctx context.Context, id string) error {
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgIssueDelete(ctx, exec, id)
	} else {
		err = sqliteQ(exec).IssueDelete(ctx, id)
	}
	return wrapErr("delete issue", err)
}

func (s *IssueService) GetAutoReview(ctx context.Context, issueID string) (*IssueAutoReviewState, error) {
	exec := s.db.reader()
	var (
		raw sql.NullString
		err error
	)
	if isPostgres(exec) {
		raw, err = pgIssueGetAutoReview(ctx, exec, issueID)
	} else {
		raw, err = sqliteQ(exec).IssueGetAutoReview(ctx, issueID)
	}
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

func (s *IssueService) SetAutoReview(ctx context.Context, issueID string, state *IssueAutoReviewState) error {
	raw, err := issueEncodeOptJSON(state)
	if err != nil {
		return wrapErr("issue.set_auto_review.encode", err)
	}
	exec := s.db.writer()
	p := sqlitegen.IssueSetAutoReviewParams{
		AutoReview: raw,
		ID:         issueID,
	}
	if isPostgres(exec) {
		err = pgIssueSetAutoReview(ctx, exec, p)
	} else {
		err = sqliteQ(exec).IssueSetAutoReview(ctx, p)
	}
	return wrapErr("update issue.auto_review", err)
}
