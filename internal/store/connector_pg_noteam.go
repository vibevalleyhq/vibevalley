//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgConnectorForget(context.Context, db.Executor, string, sqlitegen.ConnectorDropActiveOutboxParams) error {
	return wrapErr("connector.forget", db.ErrTeamNotEnabled)
}

func pgConnectorGetAccount(context.Context, db.Executor, string) (sqlitegen.ConnectorAccount, error) {
	return sqlitegen.ConnectorAccount{}, wrapErr("connector.account", db.ErrTeamNotEnabled)
}

func pgConnectorUpsertAccount(context.Context, db.Executor, sqlitegen.ConnectorUpsertAccountParams) error {
	return wrapErr("connector.connect.upsert", db.ErrTeamNotEnabled)
}

func pgConnectorDeleteAccount(context.Context, db.Executor, string) error {
	return wrapErr("connector.disconnect.delete", db.ErrTeamNotEnabled)
}

func pgConnectorSetPausedUntil(context.Context, db.Executor, sqlitegen.ConnectorSetPausedUntilParams) error {
	return wrapErr("connector.pause", db.ErrTeamNotEnabled)
}

func pgConnectorMarkPaired(context.Context, db.Executor, sqlitegen.ConnectorMarkPairedAccountParams, sqlitegen.ConnectorMarkPairedInboundParams) error {
	return wrapErr("connector.paired", db.ErrTeamNotEnabled)
}

func pgConnectorMarkReplied(context.Context, db.Executor, sqlitegen.ConnectorMarkRepliedParams) error {
	return wrapErr("connector.replied", db.ErrTeamNotEnabled)
}

func pgConnectorSetChannel(context.Context, db.Executor, sqlitegen.ConnectorSetChannelParams) error {
	return wrapErr("connector.set_channel", db.ErrTeamNotEnabled)
}

func pgConnectorCountAccountsInChannel(context.Context, db.Executor, sql.NullString) (int64, error) {
	return 0, wrapErr("connector.accounts_in", db.ErrTeamNotEnabled)
}

func pgConnectorAccountExists(context.Context, db.Executor, string) (int64, error) {
	return 0, wrapErr("connector.accept.exists", db.ErrTeamNotEnabled)
}

func pgConnectorInsertInboundIgnore(context.Context, db.Executor, sqlitegen.ConnectorInsertInboundIgnoreParams) error {
	return wrapErr("connector.accept.insert", db.ErrTeamNotEnabled)
}

func pgConnectorSetCursor(context.Context, db.Executor, sqlitegen.ConnectorSetCursorParams) error {
	return wrapErr("connector.accept.cursor", db.ErrTeamNotEnabled)
}

func pgConnectorListPendingInbound(context.Context, db.Executor, string) ([]sqlitegen.ConnectorListPendingInboundRow, error) {
	return nil, wrapErr("connector.pending_inbound", db.ErrTeamNotEnabled)
}

func pgConnectorMarkInboundDelivered(context.Context, db.Executor, sqlitegen.ConnectorMarkInboundDeliveredParams) error {
	return wrapErr("connector.delivered", db.ErrTeamNotEnabled)
}

func pgConnectorCountActiveOutgoingByMessage(context.Context, db.Executor, sqlitegen.ConnectorCountActiveOutgoingByMessageParams) (int64, error) {
	return 0, wrapErr("connector.enqueue.exists", db.ErrTeamNotEnabled)
}

func pgConnectorInsertOutbox(context.Context, db.Executor, sqlitegen.ConnectorInsertOutboxParams) error {
	return wrapErr("connector.enqueue.insert", db.ErrTeamNotEnabled)
}

func pgConnectorListPendingOutgoing(context.Context, db.Executor, string) ([]sqlitegen.ConnectorListPendingOutgoingRow, error) {
	return nil, wrapErr("connector.pending_outgoing", db.ErrTeamNotEnabled)
}

func pgConnectorListPendingOutgoingDue(context.Context, db.Executor, sqlitegen.ConnectorListPendingOutgoingDueParams) ([]sqlitegen.ConnectorListPendingOutgoingRow, error) {
	return nil, wrapErr("connector.pending_outgoing_due", db.ErrTeamNotEnabled)
}

func pgConnectorNextPendingOutgoingAt(context.Context, db.Executor, string) (int64, error) {
	return 0, wrapErr("connector.next_pending_outgoing_at", db.ErrTeamNotEnabled)
}

func pgConnectorCountPendingOutbox(context.Context, db.Executor, string) (int64, error) {
	return 0, wrapErr("connector.count_pending", db.ErrTeamNotEnabled)
}

func pgConnectorClaimOutgoing(context.Context, db.Executor, sql.NullInt64, []int64, sql.NullInt64) (int64, error) {
	return 0, wrapErr("connector.claim_outgoing", db.ErrTeamNotEnabled)
}

func pgConnectorReclaimExpiredOutbox(context.Context, db.Executor, sql.NullInt64) (int64, error) {
	return 0, wrapErr("connector.reclaim_expired_outbox", db.ErrTeamNotEnabled)
}

func pgConnectorRecoverProcessingOutbox(context.Context, db.Executor) (int64, error) {
	return 0, wrapErr("connector.recover_processing_outbox", db.ErrTeamNotEnabled)
}

func pgConnectorWithdrawOutgoing(context.Context, db.Executor, string) error {
	return wrapErr("connector.withdraw", db.ErrTeamNotEnabled)
}

func pgConnectorWithdrawOutgoingByPrefix(context.Context, db.Executor, string, string) (int64, error) {
	return 0, wrapErr("connector.withdraw_by_prefix", db.ErrTeamNotEnabled)
}

func pgConnectorMarkOutboxSent(context.Context, db.Executor, sql.NullInt64, sql.NullString, []int64) error {
	return wrapErr("connector.sent", db.ErrTeamNotEnabled)
}

func pgConnectorMarkOutboxNotSent(context.Context, db.Executor, sql.NullString, []int64) error {
	return wrapErr("connector.not_sent", db.ErrTeamNotEnabled)
}

func pgConnectorFindOutboxMessageByExt(context.Context, db.Executor, sqlitegen.ConnectorFindOutboxMessageByExtParams) (string, error) {
	return "", wrapErr("connector.message_of_ext.outbox", db.ErrTeamNotEnabled)
}

func pgConnectorFindInboundMessageByExt(context.Context, db.Executor, sqlitegen.ConnectorFindInboundMessageByExtParams) (sql.NullString, error) {
	return sql.NullString{}, wrapErr("connector.message_of_ext.inbound", db.ErrTeamNotEnabled)
}

func pgConnectorPrune(context.Context, db.Executor, int64) error {
	return wrapErr("connector.prune", db.ErrTeamNotEnabled)
}

func pgConnectorDropActiveOutbox(context.Context, db.Executor, sqlitegen.ConnectorDropActiveOutboxParams) (int64, error) {
	return 0, wrapErr("connector.drop_pending_outgoing", db.ErrTeamNotEnabled)
}

func pgConnectorListLatestActiveOutboxSeqs(context.Context, db.Executor, string, int64) ([]int64, error) {
	return nil, wrapErr("connector.drop_pending_outgoing.select", db.ErrTeamNotEnabled)
}

func pgConnectorDropActiveOutboxBeforeSeq(context.Context, db.Executor, sqlitegen.ConnectorDropActiveOutboxBeforeSeqParams) (int64, error) {
	return 0, wrapErr("connector.drop_pending_outgoing.excess", db.ErrTeamNotEnabled)
}

func pgConnectorDropStaleActiveOutbox(context.Context, db.Executor, sqlitegen.ConnectorDropStaleActiveOutboxParams) (int64, error) {
	return 0, wrapErr("connector.drop_stale_pending_outgoing", db.ErrTeamNotEnabled)
}
