//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgIssueListNoteSeqByIDs(ctx context.Context, exec db.Executor, chunk []string, dst map[string]int64) error {
	rows, err := postgresQ(exec).IssueListNoteSeqByIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return wrapErr("issue.ensure_body_notes.select", err)
	}
	for _, r := range rows {
		dst[r.ID] = r.Seq
	}
	return nil
}

func pgIssueInsertBodyNote(ctx context.Context, exec db.Executor, p sqlitegen.IssueInsertBodyNoteParams) error {
	return postgresQ(exec).IssueInsertBodyNote(ctx, postgresgen.IssueInsertBodyNoteParams(p))
}

func pgIssueUpdateUntouchedBodyNote(ctx context.Context, exec db.Executor, p sqlitegen.IssueUpdateUntouchedBodyNoteParams) error {
	return postgresQ(exec).IssueUpdateUntouchedBodyNote(ctx, postgresgen.IssueUpdateUntouchedBodyNoteParams(p))
}

func pgIssueGetByID(ctx context.Context, exec db.Executor, id string) (issueSQLRow, error) {
	r, err := postgresQ(exec).IssueGetByID(ctx, id)
	return issueSQLRow(r), err
}

func pgIssueGetByNumber(ctx context.Context, exec db.Executor, number int64) (issueSQLRow, error) {
	r, err := postgresQ(exec).IssueGetByNumber(ctx, number)
	return issueSQLRow(r), err
}

func pgIssueUpsert(ctx context.Context, exec db.Executor, p sqlitegen.IssueUpsertParams) error {
	return postgresQ(exec).IssueUpsert(ctx, postgresgen.IssueUpsertParams(p))
}

func pgIssueUpdateChecked(ctx context.Context, exec db.Executor, p sqlitegen.IssueUpdateCheckedParams) (int64, error) {
	return postgresQ(exec).IssueUpdateChecked(ctx, postgresgen.IssueUpdateCheckedParams(p))
}

func pgIssueListOpen(ctx context.Context, exec db.Executor, errOp string) ([]issueWithRev, error) {
	rows, err := postgresQ(exec).IssueListOpen(ctx)
	if err != nil {
		return nil, wrapErr(errOp, err)
	}
	return decodeIssueSQLRows(rows, func(r postgresgen.IssueListOpenRow) issueSQLRow { return issueSQLRow(r) })
}

func pgIssueListClosedTopLevel(ctx context.Context, exec db.Executor, keepClosed int) ([]issueWithRev, error) {
	rows, err := postgresQ(exec).IssueListClosedTopLevel(ctx, int32(keepClosed))
	if err != nil {
		return nil, wrapErr("issue.board_window.closed", err)
	}
	return decodeIssueSQLRows(rows, func(r postgresgen.IssueListClosedTopLevelRow) issueSQLRow { return issueSQLRow(r) })
}

func pgIssueListClosedByParents(ctx context.Context, exec db.Executor, chunk []string) ([]issueWithRev, error) {
	rows, err := postgresQ(exec).IssueListClosedByParents(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return nil, wrapErr("issue.board_window.descendants", err)
	}
	return decodeIssueSQLRows(rows, func(r postgresgen.IssueListClosedByParentsRow) issueSQLRow { return issueSQLRow(r) })
}

func pgIssueListByIDs(ctx context.Context, exec db.Executor, chunk []string) ([]issueWithRev, error) {
	rows, err := postgresQ(exec).IssueListByIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return nil, wrapErr("issue.board_window.include", err)
	}
	return decodeIssueSQLRows(rows, func(r postgresgen.IssueListByIDsRow) issueSQLRow { return issueSQLRow(r) })
}

func pgIssueListAll(ctx context.Context, exec db.Executor) ([]issueWithRev, error) {
	rows, err := postgresQ(exec).IssueListAll(ctx)
	if err != nil {
		return nil, wrapErr("issue.all", err)
	}
	return decodeIssueSQLRows(rows, func(r postgresgen.IssueListAllRow) issueSQLRow { return issueSQLRow(r) })
}

func pgIssueListByParents(ctx context.Context, exec db.Executor, chunk []string) ([]issueWithRev, error) {
	rows, err := postgresQ(exec).IssueListByParents(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return nil, wrapErr("issue.list_descendants", err)
	}
	return decodeIssueSQLRows(rows, func(r postgresgen.IssueListByParentsRow) issueSQLRow { return issueSQLRow(r) })
}

func pgIssueResolveIDOrNumber(ctx context.Context, exec db.Executor, id string, number int64) (string, error) {
	return postgresQ(exec).IssueResolveIDOrNumber(ctx, postgresgen.IssueResolveIDOrNumberParams{
		ID:     id,
		Number: number,
	})
}

func pgIssueResolveID(ctx context.Context, exec db.Executor, id string) (string, error) {
	return postgresQ(exec).IssueResolveID(ctx, id)
}

func pgIssueFindByBodyNoteID(ctx context.Context, exec db.Executor, noteID string) (issueSQLRow, error) {
	r, err := postgresQ(exec).IssueFindByBodyNoteID(ctx, noteID)
	return issueSQLRow(r), err
}

func pgIssueFindByAcceptanceNoteID(ctx context.Context, exec db.Executor, arg sql.NullString) (issueSQLRow, error) {
	r, err := postgresQ(exec).IssueFindByAcceptanceNoteID(ctx, arg)
	return issueSQLRow(r), err
}

func pgIssueSetAcceptanceProgress(ctx context.Context, exec db.Executor, p sqlitegen.IssueSetAcceptanceProgressParams) (int64, error) {
	return postgresQ(exec).IssueSetAcceptanceProgress(ctx, postgresgen.IssueSetAcceptanceProgressParams(p))
}

func pgIssueCountReferencingBodyNote(ctx context.Context, exec db.Executor, noteID string) (int64, error) {
	return postgresQ(exec).IssueCountReferencingBodyNote(ctx, noteID)
}

func pgIssueDelete(ctx context.Context, exec db.Executor, id string) error {
	return postgresQ(exec).IssueDelete(ctx, id)
}

func pgIssueGetAutoReview(ctx context.Context, exec db.Executor, issueID string) (sql.NullString, error) {
	return postgresQ(exec).IssueGetAutoReview(ctx, issueID)
}

func pgIssueSetAutoReview(ctx context.Context, exec db.Executor, p sqlitegen.IssueSetAutoReviewParams) error {
	return postgresQ(exec).IssueSetAutoReview(ctx, postgresgen.IssueSetAutoReviewParams(p))
}

func pgIssueMaxNumber(ctx context.Context, exec db.Executor) (int64, error) {
	return postgresQ(exec).IssueMaxNumber(ctx)
}

func pgDatabaseTableCount(ctx context.Context, exec db.Executor, table string) (int64, error) {
	q := postgresQ(exec)
	switch table {
	case "issue":
		return q.IssueCountTableIssue(ctx)
	case "session":
		return q.IssueCountTableSession(ctx)
	case "channel":
		return q.IssueCountTableChannel(ctx)
	case "note":
		return q.IssueCountTableNote(ctx)
	case "media_job":
		return q.IssueCountTableMediaJob(ctx)
	default:
		return 0, errCustom("store: unsupported count table " + table)
	}
}

func pgIssueMaxSeqCounterValue(ctx context.Context, exec db.Executor) (int64, error) {
	return postgresQ(exec).IssueMaxSeqCounterValue(ctx)
}
