//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgSessionGetExtra(_ context.Context, _ db.Executor, _ string) (sql.NullString, sql.NullString, error) {
	return sql.NullString{}, sql.NullString{}, wrapErr("session.extra", db.ErrTeamNotEnabled)
}

func pgSessionEnqueueMailbox(_ context.Context, _ db.Executor, _ sqlitegen.SessionInsertMailboxDoNothingParams, _ string) (sqlitegen.SessionInbox, error) {
	return sqlitegen.SessionInbox{}, wrapErr("session.enqueue_mailbox", db.ErrTeamNotEnabled)
}

func pgSessionWithdrawMailbox(_ context.Context, _ db.Executor, _ sqlitegen.SessionWithdrawMailboxParams) (int64, error) {
	return 0, wrapErr("session.withdraw_mailbox", db.ErrTeamNotEnabled)
}

func pgSessionWithdrawMailboxByMessage(_ context.Context, _ db.Executor, _ sqlitegen.SessionWithdrawMailboxByMessageParams) (int64, error) {
	return 0, wrapErr("session.withdraw_mailbox_by_message", db.ErrTeamNotEnabled)
}

func pgSessionClaimMailboxByKey(_ context.Context, _ db.Executor, _ sqlitegen.SessionClaimMailboxByKeyParams) (int64, error) {
	return 0, wrapErr("session.claim_mailbox_by_key", db.ErrTeamNotEnabled)
}

func pgSessionClaimNextMailbox(_ context.Context, _ db.Executor, _ sqlitegen.SessionClaimNextMailboxParams) (sqlitegen.SessionInbox, error) {
	return sqlitegen.SessionInbox{}, wrapErr("session.claim_next_mailbox", db.ErrTeamNotEnabled)
}

func pgSessionSettleMailbox(_ context.Context, _ db.Executor, _ sqlitegen.SessionSettleMailboxParams) error {
	return wrapErr("session.settle_mailbox", db.ErrTeamNotEnabled)
}

func pgSessionListMailbox(_ context.Context, _ db.Executor, _ string) ([]sqlitegen.SessionInbox, error) {
	return nil, wrapErr("session.list_mailbox", db.ErrTeamNotEnabled)
}

func pgSessionDrainPassiveContext(_ context.Context, _ db.Executor, _ sqlitegen.SessionDrainPassiveContextParams) ([]sqlitegen.SessionInbox, error) {
	return nil, wrapErr("session.drain_passive_context", db.ErrTeamNotEnabled)
}

func pgSessionHasPendingIssueComments(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("session.has_pending_issue_comments", db.ErrTeamNotEnabled)
}

func pgSessionClaimPendingIssueComments(_ context.Context, _ db.Executor, _ sqlitegen.SessionClaimPendingIssueCommentsParams) ([]sqlitegen.SessionInbox, error) {
	return nil, wrapErr("session.claim_pending_issue_comments", db.ErrTeamNotEnabled)
}

func pgSessionRequeueClaimedMailboxes(_ context.Context, _ db.Executor, _ int64, _ []int64) error {
	return wrapErr("session.requeue_claimed_mailboxes", db.ErrTeamNotEnabled)
}

func pgSessionRecoverClaimedMailboxes(_ context.Context, _ db.Executor, _ int64) (int64, error) {
	return 0, wrapErr("session.recover_claimed_mailboxes", db.ErrTeamNotEnabled)
}

func pgSessionListPrunableSettledInboxIDs(_ context.Context, _ db.Executor, _, _ int64) ([]int64, error) {
	return nil, wrapErr("session.prune_settled_inbox.select", db.ErrTeamNotEnabled)
}

func pgSessionDeleteInboxByIDs(_ context.Context, _ db.Executor, _ []int64) (int64, error) {
	return 0, wrapErr("session.prune_settled_inbox.delete", db.ErrTeamNotEnabled)
}
