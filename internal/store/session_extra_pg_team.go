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

func pgSessionGetExtra(ctx context.Context, exec db.Executor, sessionID string) (agentSess, run sql.NullString, err error) {
	row, e := postgresQ(exec).SessionGetExtra(ctx, sessionID)
	return row.AgentSession, row.Run, e
}

func pgInboxToSQLite(rows []postgresgen.SessionInbox) []sqlitegen.SessionInbox {
	if len(rows) == 0 {
		return nil
	}
	out := make([]sqlitegen.SessionInbox, len(rows))
	for i, r := range rows {
		out[i] = sqlitegen.SessionInbox(r)
	}
	return out
}

func pgSessionEnqueueMailbox(ctx context.Context, exec db.Executor, p sqlitegen.SessionInsertMailboxDoNothingParams, idempotencyKey string) (sqlitegen.SessionInbox, error) {
	q := postgresQ(exec)
	if err := q.SessionInsertMailboxDoNothing(ctx, postgresgen.SessionInsertMailboxDoNothingParams(p)); err != nil {
		return sqlitegen.SessionInbox{}, wrapErr("session.enqueue_mailbox", err)
	}
	r, err := q.SessionGetMailboxByIdempotencyKey(ctx, idempotencyKey)
	return sqlitegen.SessionInbox(r), err
}

func pgSessionWithdrawMailbox(ctx context.Context, exec db.Executor, p sqlitegen.SessionWithdrawMailboxParams) (int64, error) {
	return postgresQ(exec).SessionWithdrawMailbox(ctx, postgresgen.SessionWithdrawMailboxParams(p))
}

func pgSessionWithdrawMailboxByMessage(ctx context.Context, exec db.Executor, p sqlitegen.SessionWithdrawMailboxByMessageParams) (int64, error) {
	return postgresQ(exec).SessionWithdrawMailboxByMessage(ctx, postgresgen.SessionWithdrawMailboxByMessageParams(p))
}

func pgSessionClaimMailboxByKey(ctx context.Context, exec db.Executor, p sqlitegen.SessionClaimMailboxByKeyParams) (int64, error) {
	return postgresQ(exec).SessionClaimMailboxByKey(ctx, postgresgen.SessionClaimMailboxByKeyParams(p))
}

func pgSessionClaimNextMailbox(ctx context.Context, exec db.Executor, p sqlitegen.SessionClaimNextMailboxParams) (sqlitegen.SessionInbox, error) {
	r, err := postgresQ(exec).SessionClaimNextMailbox(ctx, postgresgen.SessionClaimNextMailboxParams(p))
	return sqlitegen.SessionInbox(r), err
}

func pgSessionSettleMailbox(ctx context.Context, exec db.Executor, p sqlitegen.SessionSettleMailboxParams) error {
	return postgresQ(exec).SessionSettleMailbox(ctx, postgresgen.SessionSettleMailboxParams(p))
}

func pgSessionListMailbox(ctx context.Context, exec db.Executor, sessionID string) ([]sqlitegen.SessionInbox, error) {
	rows, err := postgresQ(exec).SessionListMailbox(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return pgInboxToSQLite(rows), nil
}

func pgSessionDrainPassiveContext(ctx context.Context, exec db.Executor, p sqlitegen.SessionDrainPassiveContextParams) ([]sqlitegen.SessionInbox, error) {
	rows, err := postgresQ(exec).SessionDrainPassiveContext(ctx, postgresgen.SessionDrainPassiveContextParams(p))
	if err != nil {
		return nil, err
	}
	return pgInboxToSQLite(rows), nil
}

func pgSessionHasPendingIssueComments(ctx context.Context, exec db.Executor, sessionID string) error {
	_, err := postgresQ(exec).SessionHasPendingIssueComments(ctx, sessionID)
	return err
}

func pgSessionClaimPendingIssueComments(ctx context.Context, exec db.Executor, p sqlitegen.SessionClaimPendingIssueCommentsParams) ([]sqlitegen.SessionInbox, error) {
	rows, err := postgresQ(exec).SessionClaimPendingIssueComments(ctx, postgresgen.SessionClaimPendingIssueCommentsParams(p))
	if err != nil {
		return nil, err
	}
	return pgInboxToSQLite(rows), nil
}

func pgSessionRequeueClaimedMailboxes(ctx context.Context, exec db.Executor, at int64, ids []int64) error {
	return postgresQ(exec).SessionRequeueClaimedMailboxes(ctx, postgresgen.SessionRequeueClaimedMailboxesParams{
		At: at, IdsJson: json.RawMessage(mustJSONInt64Slice(ids)),
	})
}

func pgSessionRecoverClaimedMailboxes(ctx context.Context, exec db.Executor, at int64) (int64, error) {
	return postgresQ(exec).SessionRecoverClaimedMailboxes(ctx, at)
}

func pgSessionListPrunableSettledInboxIDs(ctx context.Context, exec db.Executor, beforeMs, limit int64) ([]int64, error) {
	return postgresQ(exec).SessionListPrunableSettledInboxIDs(ctx, postgresgen.SessionListPrunableSettledInboxIDsParams{
		UpdatedAt: beforeMs, Limit: clampInt64ToInt32(limit),
	})
}

func pgSessionDeleteInboxByIDs(ctx context.Context, exec db.Executor, ids []int64) (int64, error) {
	return postgresQ(exec).SessionDeleteInboxByIDs(ctx, json.RawMessage(mustJSONInt64Slice(ids)))
}
