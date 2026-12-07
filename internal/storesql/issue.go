package storesql

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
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

var issueUpsertCols = []string{
	"number", "title", "repo", "machine_id", "priority", "status", "rank", "deliver", "parent",
	"created_at", "queued_at", "closed_at", "reviewed_at", "canceled", "delivered",
	"mandate", "constraints", "conflict", "last_run", "answer", "delivery_evidence",
	"blocked_by", "findings", "questions", "assignments", "attachments", "tags_json",
	"start_at", "due_at", "owner", "body_note_id", "refining", "acceptance_note_id", "acceptance",
}

func issueWithNoteSelectFrom() string {
	var b strings.Builder
	b.WriteString("SELECT ")
	for _, col := range tblIssue.Columns {
		b.WriteString(`i."`)
		b.WriteString(col)
		b.WriteString(`", `)
	}
	b.WriteString(`n."preview_json" AS "__note_preview" FROM "issue" AS i LEFT JOIN "note" AS n ON n."id" = i."body_note_id"`)
	return b.String()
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
	for _, rawLine := range strings.Split(trimmed, "\n") {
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

func scanIssuesWithNote(rows *sql.Rows) ([]issueWithRev, error) {
	defer rows.Close()
	var out []issueWithRev
	for rows.Next() {
		var (
			id                 string
			number             int64
			title              string
			repo, machineID    sql.NullString
			priorityStr        string
			statusStr          string
			rank               sql.NullInt64
			deliverStr         string
			parent             sql.NullString
			createdAt          int64
			queuedAt, closedAt sql.NullInt64
			reviewedAt         sql.NullInt64
			canceledStr        sql.NullString
			deliveredStr       sql.NullString
			mandateJSON        string
			constraintsJSON    sql.NullString
			conflictJSON       sql.NullString
			lastRunJSON        sql.NullString
			answerJSON         sql.NullString
			deliveryEvJSON     sql.NullString
			blockedByJSON      string
			findingsJSON       string
			questionsJSON      string
			assignmentsJSON    string
			attachmentsJSON    string
			tagsJSON           string
			startAt, dueAt     sql.NullInt64
			ownerJSON          sql.NullString
			bodyNoteID         string
			autoReviewJSON     sql.NullString
			refiningJSON       sql.NullString
			acceptanceNoteID   sql.NullString
			acceptanceJSON     sql.NullString
			revision           int64
			notePreviewJSON    sql.NullString
		)
		if err := rows.Scan(
			&id, &number, &title, &repo, &machineID, &priorityStr, &statusStr, &rank, &deliverStr, &parent,
			&createdAt, &queuedAt, &closedAt, &reviewedAt, &canceledStr, &deliveredStr,
			&mandateJSON, &constraintsJSON, &conflictJSON, &lastRunJSON, &answerJSON, &deliveryEvJSON,
			&blockedByJSON, &findingsJSON, &questionsJSON, &assignmentsJSON, &attachmentsJSON, &tagsJSON,
			&startAt, &dueAt, &ownerJSON, &bodyNoteID, &autoReviewJSON, &refiningJSON,
			&acceptanceNoteID, &acceptanceJSON, &revision, &notePreviewJSON,
		); err != nil {
			return nil, wrapErr("issue.scan", err)
		}

		priority, err := parseEnum("issue.priority", priorityStr, protocol.ParsePriority)
		if err != nil {
			return nil, err
		}
		status, err := parseEnum("issue.status", statusStr, protocol.ParseIssueStatus)
		if err != nil {
			return nil, err
		}
		deliver, err := parseEnum("issue.deliver", deliverStr, protocol.ParseDeliverable)
		if err != nil {
			return nil, err
		}
		var canceled *protocol.IssueCanceled
		if canceledStr.Valid {
			v, err := parseEnum("issue.canceled", canceledStr.String, protocol.ParseIssueCanceled)
			if err != nil {
				return nil, err
			}
			canceled = &v
		}
		var delivered *protocol.Landing
		if deliveredStr.Valid {
			v, err := parseEnum("issue.delivered", deliveredStr.String, protocol.ParseLanding)
			if err != nil {
				return nil, err
			}
			delivered = &v
		}

		mandate, err := db.DecodeJSON[protocol.IssueMandate](mandateJSON)
		if err != nil {
			return nil, errCustom("corrupt issue.mandate JSON: " + err.Error())
		}
		blockedBy, err := db.DecodeJSON[[]protocol.IssueId](blockedByJSON)
		if err != nil {
			return nil, errCustom("corrupt issue.blocked_by JSON: " + err.Error())
		}
		findings, err := db.DecodeJSON[[]protocol.Finding](findingsJSON)
		if err != nil {
			return nil, errCustom("corrupt issue.findings JSON: " + err.Error())
		}
		questions, err := db.DecodeJSON[[]protocol.Question](questionsJSON)
		if err != nil {
			return nil, errCustom("corrupt issue.questions JSON: " + err.Error())
		}
		assignments, err := db.DecodeJSON[[]protocol.Assignment](assignmentsJSON)
		if err != nil {
			return nil, errCustom("corrupt issue.assignments JSON: " + err.Error())
		}
		attachments, err := db.DecodeJSON[[]protocol.Attachment](attachmentsJSON)
		if err != nil {
			return nil, errCustom("corrupt issue.attachments JSON: " + err.Error())
		}
		tags, err := db.DecodeJSON[[]string](tagsJSON)
		if err != nil {
			return nil, errCustom("corrupt issue.tags_json: " + err.Error())
		}

		item := protocol.Issue{
			Id:               id,
			Number:           number,
			Title:            title,
			Repo:             optStringPtr(repo),
			MachineId:        optStringPtr(machineID),
			Priority:         priority,
			Status:           status,
			Rank:             optInt64Ptr(rank),
			Deliver:          deliver,
			Parent:           optStringPtr(parent),
			CreatedAt:        createdAt,
			QueuedAt:         optInt64Ptr(queuedAt),
			ClosedAt:         optInt64Ptr(closedAt),
			ReviewedAt:       optInt64Ptr(reviewedAt),
			Canceled:         canceled,
			Delivered:        delivered,
			Mandate:          mandate,
			BlockedBy:        blockedBy,
			Findings:         findings,
			Questions:        questions,
			Assignments:      assignments,
			Attachments:      attachments,
			Tags:             tags,
			BodyNoteId:       bodyNoteID,
			AcceptanceNoteId: optStringPtr(acceptanceNoteID),
			Stage:            protocol.IssueStageDraft(createdAt),
		}
		if startAt.Valid {
			v := protocol.JsNumber(float64(startAt.Int64))
			item.StartAt = &v
		}
		if dueAt.Valid {
			v := protocol.JsNumber(float64(dueAt.Int64))
			item.DueAt = &v
		}
		if ownerJSON.Valid {
			v, err := db.DecodeJSON[protocol.ActorRef](ownerJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.owner JSON: " + err.Error())
			}
			item.Owner = &v
		}
		if constraintsJSON.Valid {
			v, err := db.DecodeJSON[protocol.IssueConstraints](constraintsJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.constraints JSON: " + err.Error())
			}
			item.Constraints = &v
		}
		if conflictJSON.Valid {
			v, err := db.DecodeJSON[protocol.Conflict](conflictJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.conflict JSON: " + err.Error())
			}
			item.Conflict = &v
		}
		if lastRunJSON.Valid {
			v, err := db.DecodeJSON[protocol.IssueLastRun](lastRunJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.last_run JSON: " + err.Error())
			}
			item.LastRun = &v
		}
		if answerJSON.Valid {
			v, err := db.DecodeJSON[protocol.IssueAnswer](answerJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.answer JSON: " + err.Error())
			}
			item.Answer = &v
		}
		if refiningJSON.Valid {
			v, err := db.DecodeJSON[protocol.IssueRefining](refiningJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.refining JSON: " + err.Error())
			}
			item.Refining = &v
		}
		if acceptanceJSON.Valid {
			v, err := db.DecodeJSON[protocol.AcceptanceProgress](acceptanceJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.acceptance JSON: " + err.Error())
			}
			item.Acceptance = &v
		}
		if deliveryEvJSON.Valid {
			stored, err := db.DecodeJSON[storedDeliveryEvidence](deliveryEvJSON.String)
			if err != nil {
				return nil, errCustom("corrupt issue.delivery_evidence JSON: " + err.Error())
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
		if notePreviewJSON.Valid {
			p, err := db.DecodeJSON[protocol.NotePreview](notePreviewJSON.String)
			if err != nil {
				return nil, errCustom("corrupt note.preview_json: " + err.Error())
			}
			item.Description = summaryFromNotePreview(&p)
		}
		out = append(out, issueWithRev{issue: item, rev: revision})
	}
	return out, wrapErr("issue.rows", rows.Err())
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
		end := start + MaxSQLBindParams
		if end > len(noteIDs) {
			end = len(noteIDs)
		}
		chunk := noteIDs[start:end]
		vals := make([]db.Val, len(chunk))
		for i, id := range chunk {
			vals[i] = db.TextVal(id)
		}
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT "id", "seq" FROM "note" WHERE "id" IN (`).BindList(vals).SQL(`)`)
		rows, err := rq.QueryRows(ctx, exec)
		if err != nil {
			return wrapErr("issue.ensure_body_notes.select", err)
		}
		for rows.Next() {
			var id string
			var seq int64
			if err := rows.Scan(&id, &seq); err != nil {
				rows.Close()
				return wrapErr("issue.ensure_body_notes.scan", err)
			}
			existingSeq[id] = seq
		}
		rows.Close()
	}

	emptyTouched, err := db.JSONVal([]string{})
	if err != nil {
		return wrapErr("issue.ensure_body_notes.touched", err)
	}
	for _, noteID := range noteIDs {
		iss := unique[noteID]
		seq, exists := existingSeq[noteID]
		if !exists {
			preview := previewForMarkdown(iss.Description)
			pVal, err := db.JSONVal(preview)
			if err != nil {
				return wrapErr("issue.ensure_body_notes.preview", err)
			}
			setter := db.NewSetter().
				Set("id", db.TextVal(noteID)).
				Set("title", db.TextVal(iss.Title)).
				Set("note_type", db.TextVal(string(protocol.NoteTypeDoc))).
				Set("parent_id", db.NullVal()).
				Set("sort_order", db.IntVal(0)).
				Set("in_tree", db.BoolVal(false)).
				Set("preview_json", pVal).
				Set("by_id", db.TextVal("user:self")).
				Set("by_name", db.TextVal("User")).
				Set("version", db.IntVal(0)).
				Set("seq", db.IntVal(0)).
				Set("human_touched_paths", emptyTouched).
				Set("created_at", db.IntVal(iss.CreatedAt)).
				Set("updated_at", db.IntVal(iss.CreatedAt))
			if _, err := db.ExecInsert(ctx, exec, tblNote, setter); err != nil {
				return wrapErr("issue.ensure_body_notes.insert", err)
			}
		} else if seq == 0 {
			preview := previewForMarkdown(iss.Description)
			pVal, err := db.JSONVal(preview)
			if err != nil {
				return wrapErr("issue.ensure_body_notes.preview", err)
			}
			setter := db.NewSetter().Set("title", db.TextVal(iss.Title)).Set("preview_json", pVal)
			if _, err := db.ExecUpdate(ctx, exec, db.From(tblNote).WhereEq("id", db.TextVal(noteID)).WhereEq("seq", db.IntVal(0)), setter); err != nil {
				return wrapErr("issue.ensure_body_notes.update", err)
			}
		}
	}
	return nil
}

func issueUpdateSetter(s *db.RowSetter, t *protocol.Issue) *db.RowSetter {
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

	mandateVal, e1 := db.JSONVal(t.Mandate)
	constraintsVal, e2 := db.OptJSONVal(t.Constraints)
	conflictVal, e3 := db.OptJSONVal(t.Conflict)
	lastRunVal, e4 := db.OptJSONVal(t.LastRun)
	answerVal, e5 := db.OptJSONVal(t.Answer)
	delivEvVal, e6 := db.OptJSONVal(storedEv)
	blockedByVal, e7 := db.JSONVal(protocol.NonNilSlice(t.BlockedBy))
	findingsVal, e8 := db.JSONVal(protocol.NonNilSlice(t.Findings))
	questionsVal, e9 := db.JSONVal(protocol.NonNilSlice(t.Questions))
	assignmentsVal, e10 := db.JSONVal(protocol.NonNilSlice(t.Assignments))
	attachmentsVal, e11 := db.JSONVal(protocol.NonNilSlice(t.Attachments))
	tagsVal, e12 := db.JSONVal(protocol.NonNilSlice(t.Tags))
	ownerVal, e13 := db.OptJSONVal(t.Owner)
	refiningVal, e14 := db.OptJSONVal(t.Refining)
	acceptanceVal, e15 := db.OptJSONVal(t.Acceptance)

	return s.
		Set("number", db.IntVal(t.Number)).
		Set("title", db.TextVal(t.Title)).
		Set("repo", db.OptTextVal(t.Repo)).
		Set("machine_id", db.OptTextVal(t.MachineId)).
		Set("priority", db.TextVal(string(t.Priority))).
		Set("status", db.TextVal(string(t.Status))).
		Set("rank", db.OptIntVal(t.Rank)).
		Set("deliver", db.TextVal(string(t.Deliver))).
		Set("parent", db.OptTextVal(t.Parent)).
		Set("created_at", db.IntVal(t.CreatedAt)).
		Set("queued_at", db.OptIntVal(t.QueuedAt)).
		Set("closed_at", db.OptIntVal(t.ClosedAt)).
		Set("reviewed_at", db.OptIntVal(t.ReviewedAt)).
		Set("canceled", db.OptTextVal(canceledStr)).
		Set("delivered", db.OptTextVal(deliveredStr)).
		SetErr("mandate", mandateVal, e1).
		SetErr("constraints", constraintsVal, e2).
		SetErr("conflict", conflictVal, e3).
		SetErr("last_run", lastRunVal, e4).
		SetErr("answer", answerVal, e5).
		SetErr("delivery_evidence", delivEvVal, e6).
		SetErr("blocked_by", blockedByVal, e7).
		SetErr("findings", findingsVal, e8).
		SetErr("questions", questionsVal, e9).
		SetErr("assignments", assignmentsVal, e10).
		SetErr("attachments", attachmentsVal, e11).
		SetErr("tags_json", tagsVal, e12).
		Set("start_at", db.OptIntVal(startAt)).
		Set("due_at", db.OptIntVal(dueAt)).
		SetErr("owner", ownerVal, e13).
		Set("body_note_id", db.TextVal(t.BodyNoteId)).
		SetErr("refining", refiningVal, e14).
		Set("acceptance_note_id", db.OptTextVal(t.AcceptanceNoteId)).
		SetErr("acceptance", acceptanceVal, e15)
}

func issueInsertSetter(t *protocol.Issue) *db.RowSetter {
	return issueUpdateSetter(db.NewSetter().Set("id", db.TextVal(t.Id)), t).Set("revision", db.IntVal(1))
}

func issueUpsertSpec() *db.UpsertSpec {
	return db.NewUpsertSpec().UpdateCols(issueUpsertCols...).Increment("revision", 1)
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
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(issueWithNoteSelectFrom()).SQL(` WHERE i."id" = `).Bind(db.TextVal(id)).SQL(` LIMIT 1`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, 0, wrapErr("issue.get", err)
	}
	raw, err := scanIssuesWithNote(rows)
	if err != nil || len(raw) == 0 {
		return nil, 0, err
	}
	items := []protocol.Issue{raw[0].issue}
	if err := hydrateIssueLinks(ctx, exec, items); err != nil {
		return nil, 0, err
	}
	return &items[0], raw[0].rev, nil
}

func findIssueByNumberImpl(ctx context.Context, exec db.Executor, number int64) (*protocol.Issue, error) {
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(issueWithNoteSelectFrom()).SQL(` WHERE i."number" = `).Bind(db.IntVal(number)).SQL(` LIMIT 1`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("issue.find_by_number", err)
	}
	raw, err := scanIssuesWithNote(rows)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	items := []protocol.Issue{raw[0].issue}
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
	if _, err := db.ExecUpsert(ctx, exec, tblIssue, []string{"id"}, issueInsertSetter(&cp), issueUpsertSpec()); err != nil {
		return wrapErr("issue.put", err)
	}
	return syncIssueSessionOwnersImpl(ctx, exec, &cp)
}

func putIssueCheckedImpl(ctx context.Context, exec db.Executor, t *protocol.Issue, expectedRev int64) (int64, error) {
	cp := *t
	if err := ensureIssueBodyNotesImpl(ctx, exec, []*protocol.Issue{&cp}); err != nil {
		return 0, err
	}
	nextRev, err := execCASUpdate(ctx, exec, "issue", tblIssue, "id", "revision", cp.Id, expectedRev, issueUpdateSetter(db.NewSetter(), &cp))
	if err != nil {
		return 0, err
	}
	if err := syncIssueSessionOwnersImpl(ctx, exec, &cp); err != nil {
		return 0, err
	}
	return nextRev, nil
}

func listBoardWindowImpl(ctx context.Context, exec db.Executor, keepClosed int, includeIDs []string) ([]protocol.Issue, error) {
	selectFrom := issueWithNoteSelectFrom()
	byID := make(map[string]protocol.Issue)

	// 1. All non-closed issues.
	rq1 := db.NewRawQuery(exec.Backend())
	rq1.SQL(selectFrom).SQL(` WHERE i."closed_at" IS NULL ORDER BY i."number" ASC`)
	rows1, err := rq1.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("issue.board_window.open", err)
	}
	openRaw, err := scanIssuesWithNote(rows1)
	if err != nil {
		return nil, err
	}
	for _, r := range openRaw {
		byID[r.issue.Id] = r.issue
	}

	// 2. Latest keepClosed closed top-level issues.
	if keepClosed > 0 {
		rq2 := db.NewRawQuery(exec.Backend())
		rq2.SQL(selectFrom).SQL(fmt.Sprintf(` WHERE i."parent" IS NULL AND i."closed_at" IS NOT NULL ORDER BY i."closed_at" DESC, i."number" DESC LIMIT %d`, keepClosed))
		rows2, err := rq2.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("issue.board_window.closed", err)
		}
		closedRaw, err := scanIssuesWithNote(rows2)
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
			end := start + MaxSQLBindParams
			if end > len(frontier) {
				end = len(frontier)
			}
			chunk := frontier[start:end]
			vals := make([]db.Val, len(chunk))
			for i, id := range chunk {
				vals[i] = db.TextVal(id)
			}
			rq3 := db.NewRawQuery(exec.Backend())
			rq3.SQL(selectFrom).SQL(` WHERE i."parent" IN (`).BindList(vals).SQL(`) AND i."closed_at" IS NOT NULL`)
			rows3, err := rq3.QueryRows(ctx, exec)
			if err != nil {
				return nil, wrapErr("issue.board_window.descendants", err)
			}
			descRaw, err := scanIssuesWithNote(rows3)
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
		end := start + MaxSQLBindParams
		if end > len(missing) {
			end = len(missing)
		}
		chunk := missing[start:end]
		vals := make([]db.Val, len(chunk))
		for i, id := range chunk {
			vals[i] = db.TextVal(id)
		}
		rq4 := db.NewRawQuery(exec.Backend())
		rq4.SQL(selectFrom).SQL(` WHERE i."id" IN (`).BindList(vals).SQL(`)`)
		rows4, err := rq4.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("issue.board_window.include", err)
		}
		incRaw, err := scanIssuesWithNote(rows4)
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
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(issueWithNoteSelectFrom()).SQL(` ORDER BY i."number" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("issue.all", err)
	}
	raw, err := scanIssuesWithNote(rows)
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
	selectFrom := issueWithNoteSelectFrom()
	var out []protocol.Issue
	visited := map[string]struct{}{rootID: {}}
	frontier := []string{rootID}
	for len(frontier) > 0 {
		var next []string
		for start := 0; start < len(frontier); start += MaxSQLBindParams {
			end := start + MaxSQLBindParams
			if end > len(frontier) {
				end = len(frontier)
			}
			chunk := frontier[start:end]
			vals := make([]db.Val, len(chunk))
			for i, id := range chunk {
				vals[i] = db.TextVal(id)
			}
			rq := db.NewRawQuery(exec.Backend())
			rq.SQL(selectFrom).SQL(` WHERE i."parent" IN (`).BindList(vals).SQL(`) ORDER BY i."number" ASC`)
			rows, err := rq.QueryRows(ctx, exec)
			if err != nil {
				return nil, wrapErr("issue.list_descendants", err)
			}
			raw, err := scanIssuesWithNote(rows)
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
	numStr := strings.TrimPrefix(trimmed, "#")
	q := db.From(tblIssue)
	if num, err := strconv.ParseInt(numStr, 10, 64); err == nil {
		q.WhereAny(func(sub *db.Query) {
			sub.WhereEq("id", db.TextVal(trimmed)).WhereEq("number", db.IntVal(num))
		})
	} else {
		q.WhereEq("id", db.TextVal(trimmed))
	}
	rows, err := q.Limit(1).QueryRows(ctx, s.db.reader(), "id")
	if err != nil {
		return nil, wrapErr("issue.resolve_id_or_number", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("issue.resolve_id_or_number.rows", rows.Err())
	}
	var id string
	if err := rows.Scan(&id); err != nil {
		return nil, wrapErr("issue.resolve_id_or_number.scan", err)
	}
	return &id, nil
}

func (s *IssueService) FindByBodyNoteIDInTx(ctx context.Context, tx *db.Tx, noteID string) (*protocol.Issue, error) {
	rq := db.NewRawQuery(tx.Backend())
	rq.SQL(issueWithNoteSelectFrom()).SQL(` WHERE i."body_note_id" = `).Bind(db.TextVal(noteID)).SQL(` LIMIT 1`)
	rows, err := rq.QueryRows(ctx, tx)
	if err != nil {
		return nil, wrapErr("issue.find_by_body_note_id", err)
	}
	raw, err := scanIssuesWithNote(rows)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	iss := raw[0].issue
	return &iss, nil
}

func (s *IssueService) FindByAcceptanceNoteID(ctx context.Context, noteID string) (*protocol.Issue, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(issueWithNoteSelectFrom()).SQL(` WHERE i."acceptance_note_id" = `).Bind(db.TextVal(noteID)).SQL(` LIMIT 1`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("issue.find_by_acceptance_note_id", err)
	}
	raw, err := scanIssuesWithNote(rows)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	iss := raw[0].issue
	return &iss, nil
}

func (s *IssueService) SetAcceptanceProgressInTx(ctx context.Context, tx *db.Tx, noteID string, progress protocol.AcceptanceProgress) (bool, error) {
	val, err := db.JSONVal(progress)
	if err != nil {
		return false, wrapErr("issue.set_acceptance_progress.encode", err)
	}
	n, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblIssue).WhereEq("acceptance_note_id", db.TextVal(noteID)),
		db.NewSetter().Set("acceptance", val),
	)
	return n > 0, wrapErr("issue.set_acceptance_progress", err)
}

func (s *IssueService) CountReferencingBodyNote(ctx context.Context, noteID string) (int64, error) {
	n, err := db.From(tblIssue).WhereEq("body_note_id", db.TextVal(noteID)).Count(ctx, s.db.reader())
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
		_, err := db.ExecInsertAllOnConflict(ctx, tx, tblIssue, []string{"id"}, deduped, func(s *db.RowSetter, item *protocol.Issue) {
			issueUpdateSetter(s.Set("id", db.TextVal(item.Id)), item).Set("revision", db.IntVal(1))
		}, issueUpsertSpec(), true)
		return struct{}{}, wrapErr("issue.put_batch", err)
	})
	return err
}

func (s *IssueService) Remove(ctx context.Context, id string) error {
	return deleteByID(ctx, s.db.writer(), tblIssue, "id", id)
}

func (s *IssueService) GetAutoReview(ctx context.Context, issueID string) (*IssueAutoReviewState, error) {
	rows, err := db.From(tblIssue).WhereEq("id", db.TextVal(issueID)).Limit(1).QueryRows(ctx, s.db.reader(), "auto_review")
	if err != nil {
		return nil, wrapErr("issue.get_auto_review", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("issue.get_auto_review.rows", rows.Err())
	}
	var raw sql.NullString
	if err := rows.Scan(&raw); err != nil {
		return nil, wrapErr("issue.get_auto_review.scan", err)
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
	val, err := db.OptJSONVal(state)
	if err != nil {
		return wrapErr("issue.set_auto_review.encode", err)
	}
	return updateColByID(ctx, s.db.writer(), tblIssue, "id", issueID, "auto_review", val)
}

// --- Comments ---

func scanIssueComments(rows *sql.Rows) ([]protocol.IssueComment, error) {
	defer rows.Close()
	var out []protocol.IssueComment
	for rows.Next() {
		var (
			id, issueID, authorJSON, body string
			mentionsJSON, attachmentsJSON string
			sendKey                       sql.NullString
			createdAt                     int64
			updatedAt                     sql.NullInt64
		)
		if err := rows.Scan(
			&id, &issueID, &authorJSON, &body, &mentionsJSON, &attachmentsJSON,
			&sendKey, &createdAt, &updatedAt,
		); err != nil {
			return nil, wrapErr("issue_comment.scan", err)
		}
		author, err := db.DecodeJSON[protocol.ActorRef](authorJSON)
		if err != nil {
			return nil, errCustom("corrupt issue_comment.author JSON: " + err.Error())
		}
		mentions, err := db.DecodeJSON[[]protocol.ActorRef](mentionsJSON)
		if err != nil {
			return nil, errCustom("corrupt issue_comment.mentions JSON: " + err.Error())
		}
		attachments, err := db.DecodeJSON[[]protocol.Attachment](attachmentsJSON)
		if err != nil {
			return nil, errCustom("corrupt issue_comment.attachments JSON: " + err.Error())
		}
		out = append(out, protocol.IssueComment{
			Id:          id,
			IssueId:     issueID,
			Author:      author,
			Body:        body,
			Mentions:    mentions,
			Attachments: attachments,
			SendKey:     optStringPtr(sendKey),
			CreatedAt:   createdAt,
			UpdatedAt:   optInt64Ptr(updatedAt),
		})
	}
	return out, wrapErr("issue_comment.rows", rows.Err())
}

func (s *IssueService) ListComments(ctx context.Context, issueID string, limit *int, before *int64) ([]protocol.IssueComment, error) {
	q := db.From(tblIssueComment).WhereEq("issue_id", db.TextVal(issueID))
	if before != nil {
		q.WhereLt("created_at", db.IntVal(*before))
	}
	if limit != nil {
		rows, err := q.OrderDesc("created_at").OrderDesc("id").Limit(*limit).QueryRows(ctx, s.db.reader())
		if err != nil {
			return nil, wrapErr("issue.list_comments", err)
		}
		items, err := scanIssueComments(rows)
		if err != nil {
			return nil, err
		}
		for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
			items[i], items[j] = items[j], items[i]
		}
		return items, nil
	}
	rows, err := q.OrderAsc("created_at").OrderAsc("id").QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("issue.list_comments", err)
	}
	return scanIssueComments(rows)
}

func (s *IssueService) GetComment(ctx context.Context, issueID, commentID string) (*protocol.IssueComment, error) {
	rows, err := db.From(tblIssueComment).
		WhereEq("id", db.TextVal(commentID)).
		WhereEq("issue_id", db.TextVal(issueID)).
		Limit(1).
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("issue.get_comment", err)
	}
	items, err := scanIssueComments(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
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
		rows, err := db.From(tblIssueComment).
			WhereEq("issue_id", db.TextVal(input.IssueID)).
			WhereEq("send_key", db.TextVal(*sendKey)).
			Limit(1).
			QueryRows(ctx, tx)
		if err != nil {
			return protocol.IssueComment{}, false, wrapErr("issue.create_comment.dedup", err)
		}
		existing, err := scanIssueComments(rows)
		if err != nil {
			return protocol.IssueComment{}, false, err
		}
		if len(existing) > 0 {
			return existing[0], false, nil
		}
	}
	mentions := protocol.NonNilSlice(input.Mentions)
	attachments := protocol.NonNilSlice(input.Attachments)
	authorVal, e1 := db.JSONVal(input.Author)
	mentionsVal, e2 := db.JSONVal(mentions)
	attachmentsVal, e3 := db.JSONVal(attachments)
	setter := db.NewSetter().
		Set("id", db.TextVal(input.ID)).
		Set("issue_id", db.TextVal(input.IssueID)).
		SetErr("author", authorVal, e1).
		Set("body", db.TextVal(input.Body)).
		SetErr("mentions", mentionsVal, e2).
		SetErr("attachments", attachmentsVal, e3).
		Set("send_key", db.OptTextVal(sendKey)).
		Set("created_at", db.IntVal(input.CreatedAt)).
		Set("updated_at", db.NullVal())
	if _, err := db.ExecInsert(ctx, tx, tblIssueComment, setter); err != nil {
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
	n, err := db.From(tblIssueComment).
		WhereEq("id", db.TextVal(commentID)).
		WhereEq("issue_id", db.TextVal(issueID)).
		Delete(ctx, s.db.writer())
	return n > 0, wrapErr("issue.delete_comment", err)
}

func (s *IssueService) DeleteCommentsForIssue(ctx context.Context, issueID string) (int64, error) {
	n, err := db.From(tblIssueComment).WhereEq("issue_id", db.TextVal(issueID)).Delete(ctx, s.db.writer())
	return n, wrapErr("issue.delete_comments_for_issue", err)
}

func (s *IssueService) CountComments(ctx context.Context, issueID string) (int64, error) {
	n, err := db.From(tblIssueComment).WhereEq("issue_id", db.TextVal(issueID)).Count(ctx, s.db.reader())
	return n, wrapErr("issue.count_comments", err)
}

// --- Activities ---

func (s *IssueService) ListActivities(ctx context.Context, issueID string) ([]protocol.IssueActivityRecord, error) {
	rows, err := db.From(tblIssueActivity).
		WhereEq("issue_id", db.TextVal(issueID)).
		OrderAsc("created_at").
		OrderAsc("id").
		QueryRows(ctx, s.db.reader(), "id", "issue_id", "actor", "payload", "created_at")
	if err != nil {
		return nil, wrapErr("issue.list_activities", err)
	}
	defer rows.Close()
	var out []protocol.IssueActivityRecord
	for rows.Next() {
		var id, iid, actorJSON, payloadJSON string
		var createdAt int64
		if err := rows.Scan(&id, &iid, &actorJSON, &payloadJSON, &createdAt); err != nil {
			return nil, wrapErr("issue.list_activities.scan", err)
		}
		actor, err := db.DecodeJSON[protocol.ActorRef](actorJSON)
		if err != nil {
			return nil, errCustom("corrupt issue_activity.actor JSON: " + err.Error())
		}
		payload, err := db.DecodeJSON[protocol.IssueActivityPayload](payloadJSON)
		if err != nil {
			return nil, errCustom("corrupt issue_activity.payload JSON: " + err.Error())
		}
		out = append(out, protocol.IssueActivityRecord{
			Id:        id,
			IssueId:   iid,
			Actor:     actor,
			Payload:   payload,
			CreatedAt: createdAt,
		})
	}
	return out, wrapErr("issue.list_activities.rows", rows.Err())
}

func (s *IssueService) AppendActivities(ctx context.Context, records []protocol.IssueActivityRecord) error {
	if len(records) == 0 {
		return nil
	}
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		for _, rec := range records {
			actorVal, e1 := db.JSONVal(rec.Actor)
			payloadVal, e2 := db.JSONVal(rec.Payload)
			setter := db.NewSetter().
				Set("id", db.TextVal(rec.Id)).
				Set("issue_id", db.TextVal(rec.IssueId)).
				Set("kind", db.TextVal(string(rec.Payload.MilestoneKind()))).
				SetErr("actor", actorVal, e1).
				SetErr("payload", payloadVal, e2).
				Set("created_at", db.IntVal(rec.CreatedAt))
			if _, err := db.ExecInsert(ctx, tx, tblIssueActivity, setter); err != nil {
				return struct{}{}, wrapErr("issue.append_activities", err)
			}
		}
		return struct{}{}, nil
	})
	return err
}

func (s *IssueService) DeleteActivitiesForIssue(ctx context.Context, issueID string) (int64, error) {
	n, err := db.From(tblIssueActivity).WhereEq("issue_id", db.TextVal(issueID)).Delete(ctx, s.db.writer())
	return n, wrapErr("issue.delete_activities_for_issue", err)
}
