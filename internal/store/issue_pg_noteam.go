//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgIssueListNoteSeqByIDs(_ context.Context, _ db.Executor, _ []string, _ map[string]int64) error {
	return wrapErr("issue.ensure_body_notes.select", db.ErrTeamNotEnabled)
}

func pgIssueInsertBodyNote(_ context.Context, _ db.Executor, _ sqlitegen.IssueInsertBodyNoteParams) error {
	return wrapErr("issue.ensure_body_notes.insert", db.ErrTeamNotEnabled)
}

func pgIssueUpdateUntouchedBodyNote(_ context.Context, _ db.Executor, _ sqlitegen.IssueUpdateUntouchedBodyNoteParams) error {
	return wrapErr("issue.ensure_body_notes.update", db.ErrTeamNotEnabled)
}

func pgIssueGetByID(_ context.Context, _ db.Executor, _ string) (issueSQLRow, error) {
	return issueSQLRow{}, wrapErr("issue.get", db.ErrTeamNotEnabled)
}

func pgIssueGetByNumber(_ context.Context, _ db.Executor, _ int64) (issueSQLRow, error) {
	return issueSQLRow{}, wrapErr("issue.find_by_number", db.ErrTeamNotEnabled)
}

func pgIssueUpsert(_ context.Context, _ db.Executor, _ sqlitegen.IssueUpsertParams) error {
	return wrapErr("issue.put", db.ErrTeamNotEnabled)
}

func pgIssueUpdateChecked(_ context.Context, _ db.Executor, _ sqlitegen.IssueUpdateCheckedParams) (int64, error) {
	return 0, wrapErr("issue cas update", db.ErrTeamNotEnabled)
}

func pgIssueListOpen(_ context.Context, _ db.Executor, errOp string) ([]issueWithRev, error) {
	return nil, wrapErr(errOp, db.ErrTeamNotEnabled)
}

func pgIssueListClosedTopLevel(_ context.Context, _ db.Executor, _ int) ([]issueWithRev, error) {
	return nil, wrapErr("issue.board_window.closed", db.ErrTeamNotEnabled)
}

func pgIssueListClosedByParents(_ context.Context, _ db.Executor, _ []string) ([]issueWithRev, error) {
	return nil, wrapErr("issue.board_window.descendants", db.ErrTeamNotEnabled)
}

func pgIssueListByIDs(_ context.Context, _ db.Executor, _ []string) ([]issueWithRev, error) {
	return nil, wrapErr("issue.board_window.include", db.ErrTeamNotEnabled)
}

func pgIssueListAll(_ context.Context, _ db.Executor) ([]issueWithRev, error) {
	return nil, wrapErr("issue.all", db.ErrTeamNotEnabled)
}

func pgIssueListByParents(_ context.Context, _ db.Executor, _ []string) ([]issueWithRev, error) {
	return nil, wrapErr("issue.list_descendants", db.ErrTeamNotEnabled)
}

func pgIssueResolveIDOrNumber(_ context.Context, _ db.Executor, _ string, _ int64) (string, error) {
	return "", wrapErr("issue.resolve_id_or_number", db.ErrTeamNotEnabled)
}

func pgIssueResolveID(_ context.Context, _ db.Executor, _ string) (string, error) {
	return "", wrapErr("issue.resolve_id_or_number", db.ErrTeamNotEnabled)
}

func pgIssueFindByBodyNoteID(_ context.Context, _ db.Executor, _ string) (issueSQLRow, error) {
	return issueSQLRow{}, wrapErr("issue.find_by_body_note_id", db.ErrTeamNotEnabled)
}

func pgIssueFindByAcceptanceNoteID(_ context.Context, _ db.Executor, _ sql.NullString) (issueSQLRow, error) {
	return issueSQLRow{}, wrapErr("issue.find_by_acceptance_note_id", db.ErrTeamNotEnabled)
}

func pgIssueSetAcceptanceProgress(_ context.Context, _ db.Executor, _ sqlitegen.IssueSetAcceptanceProgressParams) (int64, error) {
	return 0, wrapErr("issue.set_acceptance_progress", db.ErrTeamNotEnabled)
}

func pgIssueCountReferencingBodyNote(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("issue.count_referencing_body_note", db.ErrTeamNotEnabled)
}

func pgIssueDelete(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("delete issue", db.ErrTeamNotEnabled)
}

func pgIssueGetAutoReview(_ context.Context, _ db.Executor, _ string) (sql.NullString, error) {
	return sql.NullString{}, wrapErr("issue.get_auto_review", db.ErrTeamNotEnabled)
}

func pgIssueSetAutoReview(_ context.Context, _ db.Executor, _ sqlitegen.IssueSetAutoReviewParams) error {
	return wrapErr("update issue.auto_review", db.ErrTeamNotEnabled)
}

func pgIssueMaxNumber(_ context.Context, _ db.Executor) (int64, error) {
	return 0, wrapErr("issue.max_number", db.ErrTeamNotEnabled)
}

func pgDatabaseTableCount(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("db.table_count", db.ErrTeamNotEnabled)
}

func pgIssueMaxSeqCounterValue(_ context.Context, _ db.Executor) (int64, error) {
	return 0, wrapErr("db.max_seq_value", db.ErrTeamNotEnabled)
}
