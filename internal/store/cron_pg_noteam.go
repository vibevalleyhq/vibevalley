//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func pgCronGet(_ context.Context, _ db.Executor, _ string) (*cronRow, error) {
	return nil, wrapErr("cron.get", db.ErrTeamNotEnabled)
}

func pgCronUpsert(_ context.Context, _ db.Executor, _ *protocol.Cron, _ *string, _ string) error {
	return wrapErr("cron.upsert", db.ErrTeamNotEnabled)
}

func pgCronInsert(_ context.Context, _ db.Executor, _ *protocol.Cron, _ *string, _ string) error {
	return wrapErr("cron.insert_checked", db.ErrTeamNotEnabled)
}

func pgCronUpdateCAS(_ context.Context, _ db.Executor, _ *protocol.Cron, _ *string, _ string, _ int64) (int64, error) {
	return 0, wrapErr("cron cas update", db.ErrTeamNotEnabled)
}

func pgCronList(_ context.Context, _ db.Executor) ([]cronRow, error) {
	return nil, wrapErr("cron.list", db.ErrTeamNotEnabled)
}

func pgCronIssueOfCron(_ context.Context, _ db.Executor, _ string) (sql.NullString, error) {
	return sql.NullString{}, wrapErr("cron.issue_of_cron", db.ErrTeamNotEnabled)
}

func pgCronOfIssue(_ context.Context, _ db.Executor, _ sql.NullString) (string, error) {
	return "", wrapErr("cron.cron_of_issue", db.ErrTeamNotEnabled)
}

func pgCronByIssueMap(_ context.Context, _ db.Executor) (map[string]string, error) {
	return nil, wrapErr("cron.by_issue_map", db.ErrTeamNotEnabled)
}

func pgCronClearIssueOther(_ context.Context, _ db.Executor, _ *string, _ string) error {
	return wrapErr("cron.set_issue.clear", db.ErrTeamNotEnabled)
}

func pgCronSetIssue(_ context.Context, _ db.Executor, _ *string, _ string) error {
	return wrapErr("update cron.issue_id", db.ErrTeamNotEnabled)
}

func pgCronDelete(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("delete cron", db.ErrTeamNotEnabled)
}
