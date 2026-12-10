//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgSessionLatestSubagentsOne(_ context.Context, _ db.Executor, _ string) (sql.NullString, error) {
	return sql.NullString{}, wrapErr("session.latest_subagents.one", db.ErrTeamNotEnabled)
}

func pgSessionLatestSubagentsBatch(_ context.Context, _ db.Executor, _ []string) ([]sqlitegen.SessionLatestSubagentsBatchRow, error) {
	return nil, wrapErr("session.latest_subagents.batch", db.ErrTeamNotEnabled)
}

func pgSessionGetByDeparted(_ context.Context, _ db.Executor, _ sqlitegen.SessionGetByDepartedParams) (sqlitegen.Session, error) {
	return sqlitegen.Session{}, wrapErr("session.find", db.ErrTeamNotEnabled)
}

func pgSessionUpsert(_ context.Context, _ db.Executor, _ sqlitegen.SessionUpsertParams, _ bool) error {
	return wrapErr("session.put", db.ErrTeamNotEnabled)
}

func pgSessionSetOwner(_ context.Context, _ db.Executor, _ sqlitegen.SessionSetOwnerParams) error {
	return wrapErr("session.set_owner", db.ErrTeamNotEnabled)
}

func pgSessionGetManyByDeparted(_ context.Context, _ db.Executor, _ bool, _ []string) ([]sqlitegen.Session, error) {
	return nil, wrapErr("session.get_many", db.ErrTeamNotEnabled)
}

func pgSessionGetOwner(_ context.Context, _ db.Executor, _ string) (sqlitegen.SessionGetOwnerRow, error) {
	return sqlitegen.SessionGetOwnerRow{}, wrapErr("session.owner_of", db.ErrTeamNotEnabled)
}

func pgSessionListIssueOwnedIDs(_ context.Context, _ db.Executor) ([]sqlitegen.SessionListIssueOwnedIDsRow, error) {
	return nil, wrapErr("session.list_issue_owned_session_ids", db.ErrTeamNotEnabled)
}

func pgSessionIDsForIssueOwners(_ context.Context, _ db.Executor, _ []string) ([]string, error) {
	return nil, wrapErr("session.ids_for_issue_owners", db.ErrTeamNotEnabled)
}

func pgSessionListByOwner(_ context.Context, _ db.Executor, _ sqlitegen.SessionListByOwnerParams) ([]sqlitegen.Session, error) {
	return nil, wrapErr("session.list_by_owner", db.ErrTeamNotEnabled)
}

func pgSessionPutSubagents(_ context.Context, _ db.Executor, _ sqlitegen.SessionPutSubagentsParams) error {
	return wrapErr("session.put_subagents", db.ErrTeamNotEnabled)
}

func pgSessionGetConfig(_ context.Context, _ db.Executor, _ string) (sqlitegen.SessionGetConfigRow, error) {
	return sqlitegen.SessionGetConfigRow{}, wrapErr("session.config", db.ErrTeamNotEnabled)
}

func pgSessionListConfigs(_ context.Context, _ db.Executor) ([]sqlitegen.SessionListConfigsRow, error) {
	return nil, wrapErr("session.configs", db.ErrTeamNotEnabled)
}

func pgSessionPutConfig(_ context.Context, _ db.Executor, _ sqlitegen.SessionPutConfigParams) error {
	return wrapErr("session.put_config", db.ErrTeamNotEnabled)
}

func pgSessionListExtras(_ context.Context, _ db.Executor) ([]sqlitegen.SessionListExtrasRow, error) {
	return nil, wrapErr("session.extras", db.ErrTeamNotEnabled)
}

func pgSessionPutExtra(_ context.Context, _ db.Executor, _ sqlitegen.SessionPutExtraParams) error {
	return wrapErr("session.put_extra", db.ErrTeamNotEnabled)
}

func pgSessionRemoveExtra(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("session.remove_extra", db.ErrTeamNotEnabled)
}

func pgSessionClearRun(_ context.Context, _ db.Executor, _ sqlitegen.SessionClearRunParams) error {
	return wrapErr("session.clear_run", db.ErrTeamNotEnabled)
}

func pgSessionHasActiveRun(_ context.Context, _ db.Executor, _ sqlitegen.SessionHasActiveRunParams) error {
	return wrapErr("session.active_run", db.ErrTeamNotEnabled)
}

func pgSessionGetRun(_ context.Context, _ db.Executor, _ string) (sqlitegen.SessionRun, error) {
	return sqlitegen.SessionRun{}, wrapErr("session.run", db.ErrTeamNotEnabled)
}

func pgSessionListRunsForSessions(_ context.Context, _ db.Executor, _ []string) ([]sqlitegen.SessionRun, error) {
	return nil, wrapErr("session.runs_for_sessions", db.ErrTeamNotEnabled)
}

func pgSessionUpsertRun(_ context.Context, _ db.Executor, _ sqlitegen.SessionUpsertRunParams) error {
	return wrapErr("session.put_run", db.ErrTeamNotEnabled)
}

func pgSessionSetRunPgid(_ context.Context, _ db.Executor, _ sqlitegen.SessionSetRunPgidParams) error {
	return wrapErr("update session_run.pgid", db.ErrTeamNotEnabled)
}

func pgSessionListActiveRunPgids(_ context.Context, _ db.Executor) ([]sqlitegen.SessionListActiveRunPgidsRow, error) {
	return nil, wrapErr("session.active_run_pgids", db.ErrTeamNotEnabled)
}

func pgSessionExists(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("session.exists", db.ErrTeamNotEnabled)
}

func pgSessionListActive(_ context.Context, _ db.Executor) ([]sqlitegen.Session, error) {
	return nil, wrapErr("session.all", db.ErrTeamNotEnabled)
}
