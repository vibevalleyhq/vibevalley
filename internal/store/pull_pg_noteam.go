//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

func pgPullUpsert(_ context.Context, _ db.Executor, _ string, _ UpsertPullInput) (pullRow, error) {
	return pullRow{}, wrapErr("pull.upsert", db.ErrTeamNotEnabled)
}

func pgPullSetState(_ context.Context, _ db.Executor, _ protocol.PullRequestState, _ int64, _ string) (pullRow, error) {
	return pullRow{}, wrapErr("pull.set_state", db.ErrTeamNotEnabled)
}

func pgPullObserveChecks(_ context.Context, _ db.Executor, _ string, _, _ int64, _ string) (pullRow, error) {
	return pullRow{}, wrapErr("pull.observe_checks", db.ErrTeamNotEnabled)
}

func pgPullFind(_ context.Context, _ db.Executor, _ string, _ int64) (pullRow, error) {
	return pullRow{}, wrapErr("pull.find", db.ErrTeamNotEnabled)
}

func pgPullListOpen(_ context.Context, _ db.Executor) ([]pullRow, error) {
	return nil, wrapErr("pull.open", db.ErrTeamNotEnabled)
}

func pgPullListByIssue(_ context.Context, _ db.Executor, _ sql.NullString) ([]pullRow, error) {
	return nil, wrapErr("pull.for_issue", db.ErrTeamNotEnabled)
}

func pgPullListByIssueIDs(_ context.Context, _ db.Executor, _ []string) ([]PullRecord, error) {
	return nil, wrapErr("pull.by_issue_map", db.ErrTeamNotEnabled)
}

func pgPullList(_ context.Context, _ db.Executor) ([]pullRow, error) {
	return nil, wrapErr("pull.list", db.ErrTeamNotEnabled)
}

func pgPullGetKnownEvents(_ context.Context, _ db.Executor, _ string) (string, error) {
	return "", wrapErr("pull.known_events", db.ErrTeamNotEnabled)
}

func pgPullSetKnownEvents(_ context.Context, _ db.Executor, _, _ string) error {
	return wrapErr("pull.keep_event.update", db.ErrTeamNotEnabled)
}
