package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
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

// IssueRepo provides SQLite persistence for board issues (`issue`, `issue_comment`, `issue_activity`).
type IssueRepo struct {
	db *Database
}

func newIssueRepo(d *Database) *IssueRepo {
	return &IssueRepo{db: d}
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

func (s *IssueRepo) All(ctx context.Context) ([]protocol.Issue, error) {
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

// ListFiltered queries issues matching filter directly in SQL (closed exclusion, status,
// repo, tag token, case-insensitive title/description match, ORDER BY created_at DESC, id DESC, LIMIT).
func (s *IssueRepo) ListFiltered(ctx context.Context, filter protocol.IssueFilter) ([]protocol.Issue, error) {
	includeClosed := (filter.Closed != nil && *filter.Closed) ||
		(filter.Status != nil && (*filter.Status == protocol.IssueStatusDone || *filter.Status == protocol.IssueStatusCanceled))
	params := sqlitegen.IssueListFilteredParams{
		IncludeClosed: int64(0),
		HasStatus:     int64(0),
		HasRepo:       int64(0),
		HasTag:        int64(0),
		HasText:       int64(0),
		LimitN:        -1,
	}
	if includeClosed {
		params.IncludeClosed = int64(1)
	}
	if filter.Status != nil {
		params.HasStatus = int64(1)
		params.Status = string(*filter.Status)
	}
	if filter.Repo != nil {
		params.HasRepo = int64(1)
		params.Repo = sql.NullString{String: *filter.Repo, Valid: true}
	}
	if filter.Tag != nil {
		tok, err := json.Marshal(*filter.Tag)
		if err != nil {
			return nil, wrapErr("issue.list_filtered.encode_tag", err)
		}
		params.HasTag = int64(1)
		params.TagToken = string(tok)
	}
	if filter.Text != nil {
		if q := strings.ToLower(strings.TrimSpace(*filter.Text)); q != "" {
			params.HasText = int64(1)
			params.TextLower = q
		}
	}
	if filter.Limit != nil && filter.Tag == nil {
		params.LimitN = max(*filter.Limit, 0)
	}

	exec := s.db.reader()
	rows, err := sqliteQ(exec).IssueListFiltered(ctx, params)
	if err != nil {
		return nil, wrapErr("issue.list_filtered", err)
	}
	raw, err := decodeIssueRows(rows, func(r sqlitegen.IssueListFilteredRow) issueRow { return issueRow(r) })
	if err != nil {
		return nil, err
	}
	items := make([]protocol.Issue, 0, len(raw))
	for _, r := range raw {
		if filter.Tag != nil && !slices.Contains(r.issue.Tags, *filter.Tag) {
			continue
		}
		items = append(items, r.issue)
		if filter.Limit != nil && int64(len(items)) >= max(*filter.Limit, 0) {
			break
		}
	}
	if err := hydrateIssueLinks(ctx, exec, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *IssueRepo) Get(ctx context.Context, id string) (*protocol.Issue, error) {
	iss, _, err := getIssueWithRevisionImpl(ctx, s.db.reader(), id)
	return iss, err
}

func (s *IssueRepo) GetInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Issue, error) {
	iss, _, err := getIssueWithRevisionImpl(ctx, tx, id)
	return iss, err
}

func (s *IssueRepo) GetWithRevision(ctx context.Context, id string) (*protocol.Issue, int64, error) {
	return getIssueWithRevisionImpl(ctx, s.db.reader(), id)
}

func (s *IssueRepo) GetWithRevisionInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Issue, int64, error) {
	return getIssueWithRevisionImpl(ctx, tx, id)
}

func (s *IssueRepo) GetByRef(ctx context.Context, ref string) (*protocol.Issue, error) {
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

func (s *IssueRepo) ListDescendants(ctx context.Context, rootID string) ([]protocol.Issue, error) {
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

func (s *IssueRepo) ListBoardWindow(ctx context.Context, keepClosed int, includeIDs []string) ([]protocol.Issue, error) {
	return listBoardWindowImpl(ctx, s.db.reader(), keepClosed, includeIDs)
}

// BoardProjectionSnapshot reads active sessions and the board issue window inside one consistent read transaction.
func (s *IssueRepo) BoardProjectionSnapshot(ctx context.Context, sessions *SessionRepo, keepClosed int) (BoardProjectionSnapshot, error) {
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

func (s *IssueRepo) ResolveIDOrNumber(ctx context.Context, rawRef string) (*string, error) {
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

func (s *IssueRepo) FindByBodyNoteIDInTx(ctx context.Context, tx *db.Tx, noteID string) (*protocol.Issue, error) {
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

func (s *IssueRepo) FindByAcceptanceNoteID(ctx context.Context, noteID string) (*protocol.Issue, error) {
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

func (s *IssueRepo) CountReferencingBodyNote(ctx context.Context, noteID string) (int64, error) {
	n, err := sqliteQ(s.db.reader()).IssueCountReferencingBodyNote(ctx, noteID)
	return n, wrapErr("issue.count_referencing_body_note", err)
}

// CountByEffectiveStatus returns exact DB row counts grouped by effective issue status
// (delivered -> done, canceled/closed_at -> canceled, else status) plus total count.
func (s *IssueRepo) CountByEffectiveStatus(ctx context.Context) (map[protocol.IssueStatus]int64, int64, error) {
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
func (s *IssueRepo) RepairDriftedStatus(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).IssueRepairDriftedStatus(ctx)
		if err != nil {
			return wrapErr("issue.repair_drifted_status", err)
		}
		n = cnt
		return nil
	})
	return n, err
}
