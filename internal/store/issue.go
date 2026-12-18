package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
	"vibevalley.dev/vibevalley/pkg/markdown"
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

// IssueService provides SQLite persistence for board issues (`issue`, `issue_comment`, `issue_activity`).
type IssueService struct {
	db *Database
}

func newIssueService(d *Database) *IssueService {
	return &IssueService{db: d}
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
			if p.Doc.Excerpt != "" {
				return p.Doc.Excerpt
			}
			if p.Doc.Heading != nil {
				return *p.Doc.Heading
			}
		}
	case protocol.NotePreviewTagMedia:
		if p.Media != nil && p.Media.Caption != nil {
			return *p.Media.Caption
		}
	}
	return ""
}

type issueWithRev struct {
	issue protocol.Issue
	rev   int64
}

// issueRow unifies the distinct sqlitegen.Issue*Row structs produced by queries that LEFT JOIN note.
type issueRow struct {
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

func decodeIssueRow(r issueRow) (issueWithRev, error) {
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

func decodeIssueRows[T any](rows []T, conv func(T) issueRow) ([]issueWithRev, error) {
	out := make([]issueWithRev, 0, len(rows))
	for _, r := range rows {
		dec, err := decodeIssueRow(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, dec)
	}
	return out, nil
}

func getIssueWithRevisionImpl(ctx context.Context, exec db.Executor, id string) (*protocol.Issue, int64, error) {
	r, err := sqliteQ(exec).IssueGetByID(ctx, id)
	if db.IsNotFound(err) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, wrapErr("issue.get", err)
	}
	dec, err := decodeIssueRow(issueRow(r))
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
	r, err := sqliteQ(exec).IssueGetByNumber(ctx, number)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.find_by_number", err)
	}
	dec, err := decodeIssueRow(issueRow(r))
	if err != nil {
		return nil, err
	}
	items := []protocol.Issue{dec.issue}
	if err := hydrateIssueLinks(ctx, exec, items); err != nil {
		return nil, err
	}
	return &items[0], nil
}

func listOpenIssuesRawImpl(ctx context.Context, exec db.Executor, errOp string) ([]issueWithRev, error) {
	rows, err := sqliteQ(exec).IssueListOpen(ctx)
	if err != nil {
		return nil, wrapErr(errOp, err)
	}
	return decodeIssueRows(rows, func(r sqlitegen.IssueListOpenRow) issueRow { return issueRow(r) })
}

func listBoardWindowImpl(ctx context.Context, exec db.Executor, keepClosed int, includeIDs []string) ([]protocol.Issue, error) {
	byID := make(map[string]protocol.Issue)
	q := sqliteQ(exec)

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
		rows, err := q.IssueListClosedTopLevel(ctx, int64(keepClosed))
		if err != nil {
			return nil, wrapErr("issue.board_window.closed", err)
		}
		closedRaw, err := decodeIssueRows(rows, func(r sqlitegen.IssueListClosedTopLevelRow) issueRow { return issueRow(r) })
		if err != nil {
			return nil, err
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
			chunk := frontier[start:min(start+MaxSQLBindParams, len(frontier))]
			rows, err := q.IssueListClosedByParents(ctx, issueNullStrings(chunk))
			if err != nil {
				return nil, wrapErr("issue.board_window.descendants", err)
			}
			descRaw, err := decodeIssueRows(rows, func(r sqlitegen.IssueListClosedByParentsRow) issueRow { return issueRow(r) })
			if err != nil {
				return nil, err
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
		chunk := missing[start:min(start+MaxSQLBindParams, len(missing))]
		rows, err := q.IssueListByIDs(ctx, chunk)
		if err != nil {
			return nil, wrapErr("issue.board_window.include", err)
		}
		incRaw, err := decodeIssueRows(rows, func(r sqlitegen.IssueListByIDsRow) issueRow { return issueRow(r) })
		if err != nil {
			return nil, err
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
	rows, err := sqliteQ(exec).IssueListAll(ctx)
	if err != nil {
		return nil, wrapErr("issue.all", err)
	}
	raw, err := decodeIssueRows(rows, func(r sqlitegen.IssueListAllRow) issueRow { return issueRow(r) })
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
	q := sqliteQ(exec)
	var out []protocol.Issue
	visited := map[string]struct{}{rootID: {}}
	frontier := []string{rootID}
	for len(frontier) > 0 {
		var next []string
		for start := 0; start < len(frontier); start += MaxSQLBindParams {
			chunk := frontier[start:min(start+MaxSQLBindParams, len(frontier))]
			rows, err := q.IssueListByParents(ctx, issueNullStrings(chunk))
			if err != nil {
				return nil, wrapErr("issue.list_descendants", err)
			}
			raw, err := decodeIssueRows(rows, func(r sqlitegen.IssueListByParentsRow) issueRow { return issueRow(r) })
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
	q := sqliteQ(s.db.reader())
	numStr := strings.TrimPrefix(trimmed, "#")
	var (
		id  string
		err error
	)
	if num, parseErr := strconv.ParseInt(numStr, 10, 64); parseErr == nil {
		id, err = q.IssueResolveIDOrNumber(ctx, sqlitegen.IssueResolveIDOrNumberParams{
			ID:     trimmed,
			Number: num,
		})
	} else {
		id, err = q.IssueResolveID(ctx, trimmed)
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
	r, err := sqliteQ(tx).IssueFindByBodyNoteID(ctx, noteID)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.find_by_body_note_id", err)
	}
	dec, err := decodeIssueRow(issueRow(r))
	if err != nil {
		return nil, err
	}
	return &dec.issue, nil
}

func (s *IssueService) FindByAcceptanceNoteID(ctx context.Context, noteID string) (*protocol.Issue, error) {
	r, err := sqliteQ(s.db.reader()).IssueFindByAcceptanceNoteID(ctx, sql.NullString{String: noteID, Valid: true})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.find_by_acceptance_note_id", err)
	}
	dec, err := decodeIssueRow(issueRow(r))
	if err != nil {
		return nil, err
	}
	return &dec.issue, nil
}

func (s *IssueService) CountReferencingBodyNote(ctx context.Context, noteID string) (int64, error) {
	n, err := sqliteQ(s.db.reader()).IssueCountReferencingBodyNote(ctx, noteID)
	return n, wrapErr("issue.count_referencing_body_note", err)
}

// CountByEffectiveStatus returns exact DB row counts grouped by effective issue status
// (delivered -> done, canceled/closed_at -> canceled, else status) plus total count.
func (s *IssueService) CountByEffectiveStatus(ctx context.Context) (map[protocol.IssueStatus]int64, int64, error) {
	rows, err := sqliteQ(s.db.reader()).IssueCountByEffectiveStatus(ctx)
	if err != nil {
		return nil, 0, wrapErr("issue.count_by_effective_status", err)
	}
	byStatus := make(map[protocol.IssueStatus]int64, len(rows))
	var total int64
	for _, r := range rows {
		st, ok := protocol.ParseIssueStatus(r.EffectiveStatus)
		if !ok {
			st = protocol.IssueStatusBacklog
		}
		byStatus[st] += r.Cnt
		total += r.Cnt
	}
	return byStatus, total, nil
}

// RepairDriftedStatus reconciles persisted status columns on closed rows whose
// delivered/canceled/closed_at metadata drifted from status.
func (s *IssueService) RepairDriftedStatus(ctx context.Context) (int64, error) {
	n, err := sqliteQ(s.db.writer()).IssueRepairDriftedStatus(ctx)
	return n, wrapErr("issue.repair_drifted_status", err)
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

func (s *IssueService) SetAcceptanceProgressInTx(ctx context.Context, tx *db.Tx, noteID string, progress protocol.AcceptanceProgress) (bool, error) {
	raw, err := db.EncodeJSON(progress)
	if err != nil {
		return false, wrapErr("issue.set_acceptance_progress.encode", err)
	}
	n, err := sqliteQ(tx).IssueSetAcceptanceProgress(ctx, sqlitegen.IssueSetAcceptanceProgressParams{
		Acceptance:       sql.NullString{String: raw, Valid: true},
		AcceptanceNoteID: sql.NullString{String: noteID, Valid: true},
	})
	if err == nil && n > 0 {
		s.db.markTxDirty(tx, protocol.SliceMaskBoard)
	}
	return n > 0, wrapErr("issue.set_acceptance_progress", err)
}

func (s *IssueService) Put(ctx context.Context, iss *protocol.Issue) error {
	if err := putIssueImpl(ctx, s.db.writer(), iss); err != nil {
		return err
	}
	s.db.notifyDirty(protocol.SliceMaskBoard)
	return nil
}

func (s *IssueService) PutInTx(ctx context.Context, tx *db.Tx, iss *protocol.Issue) error {
	if err := putIssueImpl(ctx, tx, iss); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskBoard)
	return nil
}

func (s *IssueService) PutChecked(ctx context.Context, iss *protocol.Issue, expectedRevision int64) (int64, error) {
	rev, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		return s.PutCheckedInTx(ctx, tx, iss, expectedRevision)
	})
	return rev, err
}

func (s *IssueService) PutCheckedInTx(ctx context.Context, tx *db.Tx, iss *protocol.Issue, expectedRevision int64) (int64, error) {
	rev, err := putIssueCheckedImpl(ctx, tx, iss, expectedRevision)
	if err != nil {
		return 0, err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskBoard)
	return rev, nil
}

func (s *IssueService) PutBatch(ctx context.Context, issues []protocol.Issue) error {
	if len(issues) == 0 {
		return nil
	}
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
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
			return struct{}{}, err
		}
		q := sqliteQ(tx)
		for _, item := range deduped {
			params, err := issueBuildUpsertParams(item)
			if err != nil {
				return struct{}{}, wrapErr("issue.put_batch", err)
			}
			if err := q.IssueUpsert(ctx, params); err != nil {
				return struct{}{}, wrapErr("issue.put_batch", err)
			}
		}
		s.db.markTxDirty(tx, protocol.SliceMaskBoard)
		return struct{}{}, nil
	})
	return err
}

func (s *IssueService) Remove(ctx context.Context, id string) error {
	if err := wrapErr("delete issue", sqliteQ(s.db.writer()).IssueDelete(ctx, id)); err != nil {
		return err
	}
	s.db.notifyDirty(protocol.SliceMaskBoard)
	return nil
}

func (s *IssueService) GetAutoReview(ctx context.Context, issueID string) (*IssueAutoReviewState, error) {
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

func (s *IssueService) SetAutoReview(ctx context.Context, issueID string, state *IssueAutoReviewState) error {
	raw, err := issueEncodeOptJSON(state)
	if err != nil {
		return wrapErr("issue.set_auto_review.encode", err)
	}
	err = sqliteQ(s.db.writer()).IssueSetAutoReview(ctx, sqlitegen.IssueSetAutoReviewParams{
		AutoReview: raw,
		ID:         issueID,
	})
	if err != nil {
		return wrapErr("update issue.auto_review", err)
	}
	s.db.notifyDirty(protocol.SliceMaskBoard)
	return nil
}

// --- Comments ---

func decodeIssueCommentRow(c sqlitegen.IssueComment) (protocol.IssueComment, error) {
	author, err := db.DecodeJSON[protocol.ActorRef](c.Author)
	if err != nil {
		return protocol.IssueComment{}, errCustom("corrupt issue_comment.author JSON: " + err.Error())
	}
	mentions, err := db.DecodeJSON[[]protocol.ActorRef](c.Mentions)
	if err != nil {
		return protocol.IssueComment{}, errCustom("corrupt issue_comment.mentions JSON: " + err.Error())
	}
	attachments, err := db.DecodeJSON[[]protocol.Attachment](c.Attachments)
	if err != nil {
		return protocol.IssueComment{}, errCustom("corrupt issue_comment.attachments JSON: " + err.Error())
	}
	return protocol.IssueComment{
		Id:          c.ID,
		IssueId:     c.IssueID,
		Author:      author,
		Body:        c.Body,
		Mentions:    mentions,
		Attachments: attachments,
		SendKey:     optStringPtr(c.SendKey),
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   optInt64Ptr(c.UpdatedAt),
	}, nil
}

func decodeIssueCommentRows[T any](rows []T, conv func(T) sqlitegen.IssueComment) ([]protocol.IssueComment, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]protocol.IssueComment, 0, len(rows))
	for _, r := range rows {
		c, err := decodeIssueCommentRow(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *IssueService) ListComments(ctx context.Context, issueID string, limit *int, before *int64) ([]protocol.IssueComment, error) {
	exec := s.db.reader()
	hasBefore := before != nil
	var beforeTs int64
	if before != nil {
		beforeTs = *before
	}
	var hasBeforeInt int64
	if hasBefore {
		hasBeforeInt = 1
	}

	var (
		items []protocol.IssueComment
		err   error
	)
	if limit != nil {
		rows, e := sqliteQ(exec).IssueListCommentsLimited(ctx, sqlitegen.IssueListCommentsLimitedParams{
			IssueID:   issueID,
			HasBefore: hasBeforeInt,
			BeforeTs:  beforeTs,
			LimitN:    int64(*limit),
		})
		if e != nil {
			return nil, wrapErr("issue.list_comments", e)
		}
		items, err = decodeIssueCommentRows(rows, func(r sqlitegen.IssueComment) sqlitegen.IssueComment { return r })
		if err != nil {
			return nil, err
		}
		for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
			items[i], items[j] = items[j], items[i]
		}
		return items, nil
	}

	rows, e := sqliteQ(exec).IssueListCommentsAll(ctx, sqlitegen.IssueListCommentsAllParams{
		IssueID:   issueID,
		HasBefore: hasBeforeInt,
		BeforeTs:  beforeTs,
	})
	if e != nil {
		return nil, wrapErr("issue.list_comments", e)
	}
	return decodeIssueCommentRows(rows, func(r sqlitegen.IssueComment) sqlitegen.IssueComment { return r })
}

func (s *IssueService) GetComment(ctx context.Context, issueID, commentID string) (*protocol.IssueComment, error) {
	exec := s.db.reader()
	var (
		row sqlitegen.IssueComment
		err error
	)
	row, err = sqliteQ(exec).IssueGetComment(ctx, sqlitegen.IssueGetCommentParams{
		ID:      commentID,
		IssueID: issueID,
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("issue.get_comment", err)
	}
	c, err := decodeIssueCommentRow(row)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *IssueService) CreateCommentInTx(ctx context.Context, tx *db.Tx, input NewIssueComment) (protocol.IssueComment, bool, error) {
	var sendKey *string
	if input.SendKey != nil {
		t := strings.TrimSpace(*input.SendKey)
		if t != "" {
			sendKey = &t
		}
	}
	if sendKey != nil {
		var (
			row sqlitegen.IssueComment
			err error
		)
		sk := sql.NullString{String: *sendKey, Valid: true}
		row, err = sqliteQ(tx).IssueGetCommentBySendKey(ctx, sqlitegen.IssueGetCommentBySendKeyParams{
			IssueID: input.IssueID,
			SendKey: sk,
		})
		if err == nil {
			existing, decErr := decodeIssueCommentRow(row)
			if decErr != nil {
				return protocol.IssueComment{}, false, decErr
			}
			return existing, false, nil
		}
		if !db.IsNotFound(err) {
			return protocol.IssueComment{}, false, wrapErr("issue.create_comment.dedup", err)
		}
	}
	mentions := protocol.NonNilSlice(input.Mentions)
	attachments := protocol.NonNilSlice(input.Attachments)
	authorJSON, err := db.EncodeJSON(input.Author)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	mentionsJSON, err := db.EncodeJSON(mentions)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	attachmentsJSON, err := db.EncodeJSON(attachments)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	p := sqlitegen.IssueInsertCommentParams{
		ID:          input.ID,
		IssueID:     input.IssueID,
		Author:      authorJSON,
		Body:        input.Body,
		Mentions:    mentionsJSON,
		Attachments: attachmentsJSON,
		SendKey:     nullString(sendKey),
		CreatedAt:   input.CreatedAt,
	}
	err = sqliteQ(tx).IssueInsertComment(ctx, p)
	if err != nil {
		return protocol.IssueComment{}, false, wrapErr("issue.create_comment.insert", err)
	}
	return protocol.IssueComment{
		Id:          input.ID,
		IssueId:     input.IssueID,
		Author:      input.Author,
		Body:        input.Body,
		Mentions:    mentions,
		Attachments: attachments,
		SendKey:     sendKey,
		CreatedAt:   input.CreatedAt,
	}, true, nil
}

func (s *IssueService) CreateComment(ctx context.Context, input NewIssueComment) (protocol.IssueComment, bool, error) {
	type res struct {
		comment  protocol.IssueComment
		inserted bool
	}
	r, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (res, error) {
		c, ins, err := s.CreateCommentInTx(ctx, tx, input)
		return res{comment: c, inserted: ins}, err
	})
	return r.comment, r.inserted, err
}

func (s *IssueService) DeleteComment(ctx context.Context, issueID, commentID string) (bool, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).IssueDeleteComment(ctx, sqlitegen.IssueDeleteCommentParams{
		ID:      commentID,
		IssueID: issueID,
	})
	return n > 0, wrapErr("issue.delete_comment", err)
}

func (s *IssueService) DeleteCommentsForIssue(ctx context.Context, issueID string) (int64, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).IssueDeleteCommentsForIssue(ctx, issueID)
	return n, wrapErr("issue.delete_comments_for_issue", err)
}

func (s *IssueService) CountComments(ctx context.Context, issueID string) (int64, error) {
	exec := s.db.reader()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).IssueCountComments(ctx, issueID)
	return n, wrapErr("issue.count_comments", err)
}

// --- Activities ---

type storedActivityMeta struct {
	SessionId *string `json:"sessionId,omitempty"`
}

func (s *IssueService) ListActivities(ctx context.Context, issueID string) ([]protocol.IssueActivityRecord, error) {
	exec := s.db.reader()
	var rows []sqlitegen.IssueListActivitiesRow
	var err error
	rows, err = sqliteQ(exec).IssueListActivities(ctx, issueID)
	if err != nil {
		return nil, wrapErr("issue.list_activities", err)
	}
	var out []protocol.IssueActivityRecord
	for _, r := range rows {
		actor, err := db.DecodeJSON[protocol.ActorRef](r.Actor)
		if err != nil {
			return nil, errCustom("corrupt issue_activity.actor JSON: " + err.Error())
		}
		payload, err := db.DecodeJSON[protocol.IssueActivityPayload](r.Payload)
		if err != nil {
			return nil, errCustom("corrupt issue_activity.payload JSON: " + err.Error())
		}
		meta, _ := db.DecodeJSON[storedActivityMeta](r.Payload)
		out = append(out, protocol.IssueActivityRecord{
			Id:        r.ID,
			IssueId:   r.IssueID,
			Actor:     actor,
			Payload:   payload,
			SessionId: meta.SessionId,
			CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

func (s *IssueService) AppendActivities(ctx context.Context, records []protocol.IssueActivityRecord) error {
	if len(records) == 0 {
		return nil
	}
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		for _, rec := range records {
			actorJSON, err := db.EncodeJSON(rec.Actor)
			if err != nil {
				return struct{}{}, wrapErr("issue.append_activities", err)
			}
			payloadJSON, err := db.EncodeJSON(rec.Payload)
			if err != nil {
				return struct{}{}, wrapErr("issue.append_activities", err)
			}
			if rec.SessionId != nil && strings.TrimSpace(*rec.SessionId) != "" {
				sidJSON, err := json.Marshal(strings.TrimSpace(*rec.SessionId))
				if err != nil {
					return struct{}{}, wrapErr("issue.append_activities", err)
				}
				if strings.HasSuffix(payloadJSON, "}") {
					payloadJSON = payloadJSON[:len(payloadJSON)-1] + `,"sessionId":` + string(sidJSON) + "}"
				}
			}
			p := sqlitegen.IssueInsertActivityParams{
				ID:        rec.Id,
				IssueID:   rec.IssueId,
				Kind:      string(rec.Payload.MilestoneKind()),
				Actor:     actorJSON,
				Payload:   payloadJSON,
				CreatedAt: rec.CreatedAt,
			}
			err = sqliteQ(tx).IssueInsertActivity(ctx, p)
			if err != nil {
				return struct{}{}, wrapErr("issue.append_activities", err)
			}
		}
		return struct{}{}, nil
	})
	return err
}

func (s *IssueService) DeleteActivitiesForIssue(ctx context.Context, issueID string) (int64, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).IssueDeleteActivitiesForIssue(ctx, issueID)
	return n, wrapErr("issue.delete_activities_for_issue", err)
}

// MaxNumber returns COALESCE(MAX(number), 0) from the issue table in O(1) via the UNIQUE(number) index.
func (s *IssueService) MaxNumber(ctx context.Context) (int64, error) {
	exec := s.db.reader()
	var (
		maxN int64
		err  error
	)
	maxN, err = sqliteQ(exec).IssueMaxNumber(ctx)
	if err != nil {
		return 0, wrapErr("issue.max_number", err)
	}
	return maxN, nil
}

// ListOpen returns all non-closed issues (closed_at IS NULL) ordered by number ASC,
// leveraging the issue_open_number partial index without loading historical closed issues.
func (s *IssueService) ListOpen(ctx context.Context) ([]protocol.Issue, error) {
	exec := s.db.reader()
	raw, err := listOpenIssuesRawImpl(ctx, exec, "issue.list_open")
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Issue, len(raw))
	for i := range raw {
		out[i] = raw[i].issue
	}
	if err := hydrateIssueLinks(ctx, exec, out); err != nil {
		return nil, err
	}
	return out, nil
}

// TableCount returns SELECT COUNT(*) for an allowlisted table name without decoding row structs.
func (d *Database) TableCount(ctx context.Context, table string) (uint32, error) {
	exec := d.reader()
	var (
		n   int64
		err error
	)
	q := sqliteQ(exec)
	switch table {
	case "issue":
		n, err = q.IssueCountTableIssue(ctx)
	case "session":
		n, err = q.IssueCountTableSession(ctx)
	case "channel":
		n, err = q.IssueCountTableChannel(ctx)
	case "note":
		n, err = q.IssueCountTableNote(ctx)
	case "media_job":
		n, err = q.IssueCountTableMediaJob(ctx)
	default:
		return 0, fmt.Errorf("storesql: unsupported count table %q", table)
	}
	if err != nil {
		return 0, wrapErr("db.table_count", err)
	}
	if n < 0 {
		n = 0
	}
	return uint32(n), nil
}

// MaxSeqValue returns the current persisted maximum value in seq_counter for seeding atomic slice seqs.
func (d *Database) MaxSeqValue(ctx context.Context) int64 {
	exec := d.reader()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).IssueMaxSeqCounterValue(ctx)
	if err != nil {
		return 0
	}
	return n
}
