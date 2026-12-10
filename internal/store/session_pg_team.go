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

func pgSessionsToSQLite(rows []postgresgen.Session) []sqlitegen.Session {
	if len(rows) == 0 {
		return nil
	}
	out := make([]sqlitegen.Session, len(rows))
	for i, r := range rows {
		out[i] = sqlitegen.Session(r)
	}
	return out
}

func pgSessionLatestSubagentsOne(ctx context.Context, exec db.Executor, id string) (sql.NullString, error) {
	return postgresQ(exec).SessionLatestSubagentsOne(ctx, id)
}

func pgSessionLatestSubagentsBatch(ctx context.Context, exec db.Executor, ids []string) ([]sqlitegen.SessionLatestSubagentsBatchRow, error) {
	pgRows, err := postgresQ(exec).SessionLatestSubagentsBatch(ctx, json.RawMessage(mustJSONStringSlice(ids)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionLatestSubagentsBatchRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionLatestSubagentsBatchRow(r)
	}
	return rows, nil
}

func pgSessionGetByDeparted(ctx context.Context, exec db.Executor, p sqlitegen.SessionGetByDepartedParams) (sqlitegen.Session, error) {
	r, err := postgresQ(exec).SessionGetByDeparted(ctx, postgresgen.SessionGetByDepartedParams(p))
	return sqlitegen.Session(r), err
}

func pgSessionUpsert(ctx context.Context, exec db.Executor, p sqlitegen.SessionUpsertParams, withOwner bool) error {
	if withOwner {
		return postgresQ(exec).SessionUpsertWithOwner(ctx, postgresgen.SessionUpsertWithOwnerParams(p))
	}
	return postgresQ(exec).SessionUpsert(ctx, postgresgen.SessionUpsertParams(p))
}

func pgSessionSetOwner(ctx context.Context, exec db.Executor, p sqlitegen.SessionSetOwnerParams) error {
	return postgresQ(exec).SessionSetOwner(ctx, postgresgen.SessionSetOwnerParams(p))
}

func pgSessionGetManyByDeparted(ctx context.Context, exec db.Executor, departed bool, ids []string) ([]sqlitegen.Session, error) {
	rows, err := postgresQ(exec).SessionGetManyByDeparted(ctx, postgresgen.SessionGetManyByDepartedParams{
		Departed: departed, IdsJson: json.RawMessage(mustJSONStringSlice(ids)),
	})
	if err != nil {
		return nil, err
	}
	return pgSessionsToSQLite(rows), nil
}

func pgSessionGetOwner(ctx context.Context, exec db.Executor, sessionID string) (sqlitegen.SessionGetOwnerRow, error) {
	r, err := postgresQ(exec).SessionGetOwner(ctx, sessionID)
	return sqlitegen.SessionGetOwnerRow(r), err
}

func pgSessionListIssueOwnedIDs(ctx context.Context, exec db.Executor) ([]sqlitegen.SessionListIssueOwnedIDsRow, error) {
	pgRows, err := postgresQ(exec).SessionListIssueOwnedIDs(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListIssueOwnedIDsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListIssueOwnedIDsRow(r)
	}
	return rows, nil
}

func pgSessionIDsForIssueOwners(ctx context.Context, exec db.Executor, issueIDs []string) ([]string, error) {
	return postgresQ(exec).SessionIDsForIssueOwners(ctx, json.RawMessage(mustJSONStringSlice(issueIDs)))
}

func pgSessionListByOwner(ctx context.Context, exec db.Executor, p sqlitegen.SessionListByOwnerParams) ([]sqlitegen.Session, error) {
	rows, err := postgresQ(exec).SessionListByOwner(ctx, postgresgen.SessionListByOwnerParams(p))
	if err != nil {
		return nil, err
	}
	return pgSessionsToSQLite(rows), nil
}

func pgSessionPutSubagents(ctx context.Context, exec db.Executor, p sqlitegen.SessionPutSubagentsParams) error {
	return postgresQ(exec).SessionPutSubagents(ctx, postgresgen.SessionPutSubagentsParams(p))
}

func pgSessionGetConfig(ctx context.Context, exec db.Executor, id string) (sqlitegen.SessionGetConfigRow, error) {
	r, err := postgresQ(exec).SessionGetConfig(ctx, id)
	return sqlitegen.SessionGetConfigRow(r), err
}

func pgSessionListConfigs(ctx context.Context, exec db.Executor) ([]sqlitegen.SessionListConfigsRow, error) {
	pgRows, err := postgresQ(exec).SessionListConfigs(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListConfigsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListConfigsRow(r)
	}
	return rows, nil
}

func pgSessionPutConfig(ctx context.Context, exec db.Executor, p sqlitegen.SessionPutConfigParams) error {
	return postgresQ(exec).SessionPutConfig(ctx, postgresgen.SessionPutConfigParams(p))
}

func pgSessionListExtras(ctx context.Context, exec db.Executor) ([]sqlitegen.SessionListExtrasRow, error) {
	pgRows, err := postgresQ(exec).SessionListExtras(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListExtrasRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListExtrasRow(r)
	}
	return rows, nil
}

func pgSessionPutExtra(ctx context.Context, exec db.Executor, p sqlitegen.SessionPutExtraParams) error {
	return postgresQ(exec).SessionPutExtra(ctx, postgresgen.SessionPutExtraParams(p))
}

func pgSessionRemoveExtra(ctx context.Context, exec db.Executor, sessionID string) error {
	return postgresQ(exec).SessionRemoveExtra(ctx, sessionID)
}

func pgSessionClearRun(ctx context.Context, exec db.Executor, p sqlitegen.SessionClearRunParams) error {
	return postgresQ(exec).SessionClearRun(ctx, postgresgen.SessionClearRunParams(p))
}

func pgSessionHasActiveRun(ctx context.Context, exec db.Executor, p sqlitegen.SessionHasActiveRunParams) error {
	_, err := postgresQ(exec).SessionHasActiveRun(ctx, postgresgen.SessionHasActiveRunParams(p))
	return err
}

func pgSessionGetRun(ctx context.Context, exec db.Executor, id string) (sqlitegen.SessionRun, error) {
	r, err := postgresQ(exec).SessionGetRun(ctx, id)
	return sqlitegen.SessionRun(r), err
}

func pgSessionListRunsForSessions(ctx context.Context, exec db.Executor, sessionIDs []string) ([]sqlitegen.SessionRun, error) {
	pgRows, err := postgresQ(exec).SessionListRunsForSessions(ctx, json.RawMessage(mustJSONStringSlice(sessionIDs)))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionRun, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionRun(r)
	}
	return rows, nil
}

func pgSessionUpsertRun(ctx context.Context, exec db.Executor, p sqlitegen.SessionUpsertRunParams) error {
	return postgresQ(exec).SessionUpsertRun(ctx, postgresgen.SessionUpsertRunParams(p))
}

func pgSessionSetRunPgid(ctx context.Context, exec db.Executor, p sqlitegen.SessionSetRunPgidParams) error {
	return postgresQ(exec).SessionSetRunPgid(ctx, postgresgen.SessionSetRunPgidParams(p))
}

func pgSessionListActiveRunPgids(ctx context.Context, exec db.Executor) ([]sqlitegen.SessionListActiveRunPgidsRow, error) {
	pgRows, err := postgresQ(exec).SessionListActiveRunPgids(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.SessionListActiveRunPgidsRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.SessionListActiveRunPgidsRow(r)
	}
	return rows, nil
}

func pgSessionExists(ctx context.Context, exec db.Executor, id string) error {
	_, err := postgresQ(exec).SessionExists(ctx, id)
	return err
}

func pgSessionListActive(ctx context.Context, exec db.Executor) ([]sqlitegen.Session, error) {
	rows, err := postgresQ(exec).SessionListActive(ctx)
	if err != nil {
		return nil, err
	}
	return pgSessionsToSQLite(rows), nil
}
