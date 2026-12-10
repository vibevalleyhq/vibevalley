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

func pgConnectorForget(ctx context.Context, exec db.Executor, cid string, dropArg sqlitegen.ConnectorDropActiveOutboxParams) error {
	q := postgresQ(exec)
	if err := q.ConnectorDeleteInboundByConnector(ctx, cid); err != nil {
		return wrapErr("connector.forget.inbound", err)
	}
	_, err := q.ConnectorDropActiveOutbox(ctx, postgresgen.ConnectorDropActiveOutboxParams(dropArg))
	return wrapErr("connector.forget.outbox", err)
}

func pgConnectorGetAccount(ctx context.Context, exec db.Executor, cid string) (sqlitegen.ConnectorAccount, error) {
	pgRow, err := postgresQ(exec).ConnectorGetAccount(ctx, cid)
	return sqlitegen.ConnectorAccount(pgRow), err
}

func pgConnectorUpsertAccount(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorUpsertAccountParams) error {
	return postgresQ(exec).ConnectorUpsertAccount(ctx, postgresgen.ConnectorUpsertAccountParams(arg))
}

func pgConnectorDeleteAccount(ctx context.Context, exec db.Executor, cid string) error {
	return postgresQ(exec).ConnectorDeleteAccount(ctx, cid)
}

func pgConnectorSetPausedUntil(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorSetPausedUntilParams) error {
	return postgresQ(exec).ConnectorSetPausedUntil(ctx, postgresgen.ConnectorSetPausedUntilParams(arg))
}

func pgConnectorMarkPaired(ctx context.Context, exec db.Executor, acctArg sqlitegen.ConnectorMarkPairedAccountParams, inArg sqlitegen.ConnectorMarkPairedInboundParams) error {
	q := postgresQ(exec)
	if err := q.ConnectorMarkPairedAccount(ctx, postgresgen.ConnectorMarkPairedAccountParams(acctArg)); err != nil {
		return wrapErr("connector.paired.account", err)
	}
	return wrapErr("connector.paired.inbound", q.ConnectorMarkPairedInbound(ctx, postgresgen.ConnectorMarkPairedInboundParams(inArg)))
}

func pgConnectorMarkReplied(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorMarkRepliedParams) error {
	return postgresQ(exec).ConnectorMarkReplied(ctx, postgresgen.ConnectorMarkRepliedParams(arg))
}

func pgConnectorSetChannel(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorSetChannelParams) error {
	return postgresQ(exec).ConnectorSetChannel(ctx, postgresgen.ConnectorSetChannelParams(arg))
}

func pgConnectorCountAccountsInChannel(ctx context.Context, exec db.Executor, chNS sql.NullString) (int64, error) {
	return postgresQ(exec).ConnectorCountAccountsInChannel(ctx, chNS)
}

func pgConnectorAccountExists(ctx context.Context, exec db.Executor, cid string) (int64, error) {
	return postgresQ(exec).ConnectorAccountExists(ctx, cid)
}

func pgConnectorInsertInboundIgnore(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorInsertInboundIgnoreParams) error {
	return postgresQ(exec).ConnectorInsertInboundIgnore(ctx, postgresgen.ConnectorInsertInboundIgnoreParams(arg))
}

func pgConnectorSetCursor(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorSetCursorParams) error {
	return postgresQ(exec).ConnectorSetCursor(ctx, postgresgen.ConnectorSetCursorParams(arg))
}

func pgConnectorListPendingInbound(ctx context.Context, exec db.Executor, cid string) ([]sqlitegen.ConnectorListPendingInboundRow, error) {
	pgRows, err := postgresQ(exec).ConnectorListPendingInbound(ctx, cid)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.ConnectorListPendingInboundRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.ConnectorListPendingInboundRow(r)
	}
	return rows, nil
}

func pgConnectorMarkInboundDelivered(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorMarkInboundDeliveredParams) error {
	return postgresQ(exec).ConnectorMarkInboundDelivered(ctx, postgresgen.ConnectorMarkInboundDeliveredParams(arg))
}

func pgConnectorCountActiveOutgoingByMessage(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorCountActiveOutgoingByMessageParams) (int64, error) {
	return postgresQ(exec).ConnectorCountActiveOutgoingByMessage(ctx, postgresgen.ConnectorCountActiveOutgoingByMessageParams(arg))
}

func pgConnectorInsertOutbox(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorInsertOutboxParams) error {
	return postgresQ(exec).ConnectorInsertOutbox(ctx, postgresgen.ConnectorInsertOutboxParams(arg))
}

func pgConnectorListPendingOutgoing(ctx context.Context, exec db.Executor, cid string) ([]sqlitegen.ConnectorListPendingOutgoingRow, error) {
	pgRows, err := postgresQ(exec).ConnectorListPendingOutgoing(ctx, cid)
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.ConnectorListPendingOutgoingRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.ConnectorListPendingOutgoingRow(r)
	}
	return rows, nil
}

func pgConnectorListPendingOutgoingDue(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorListPendingOutgoingDueParams) ([]sqlitegen.ConnectorListPendingOutgoingRow, error) {
	pgRows, err := postgresQ(exec).ConnectorListPendingOutgoingDue(ctx, postgresgen.ConnectorListPendingOutgoingDueParams(arg))
	if err != nil {
		return nil, err
	}
	rows := make([]sqlitegen.ConnectorListPendingOutgoingRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.ConnectorListPendingOutgoingRow(r)
	}
	return rows, nil
}

func pgConnectorNextPendingOutgoingAt(ctx context.Context, exec db.Executor, cid string) (int64, error) {
	return postgresQ(exec).ConnectorNextPendingOutgoingAt(ctx, cid)
}

func pgConnectorCountPendingOutbox(ctx context.Context, exec db.Executor, cid string) (int64, error) {
	return postgresQ(exec).ConnectorCountPendingOutbox(ctx, cid)
}

func pgConnectorClaimOutgoing(ctx context.Context, exec db.Executor, lu sql.NullInt64, rowSeqs []int64, atVal sql.NullInt64) (int64, error) {
	return postgresQ(exec).ConnectorClaimOutgoing(ctx, postgresgen.ConnectorClaimOutgoingParams{
		LockedUntil: lu, SeqsJson: json.RawMessage(mustJSONInt64Slice(rowSeqs)), At: atVal,
	})
}

func pgConnectorReclaimExpiredOutbox(ctx context.Context, exec db.Executor, atVal sql.NullInt64) (int64, error) {
	return postgresQ(exec).ConnectorReclaimExpiredOutbox(ctx, atVal)
}

func pgConnectorRecoverProcessingOutbox(ctx context.Context, exec db.Executor) (int64, error) {
	return postgresQ(exec).ConnectorRecoverProcessingOutbox(ctx)
}

func pgConnectorWithdrawOutgoing(ctx context.Context, exec db.Executor, message string) error {
	return postgresQ(exec).ConnectorWithdrawOutgoing(ctx, message)
}

func pgConnectorWithdrawOutgoingByPrefix(ctx context.Context, exec db.Executor, cid, prefix string) (int64, error) {
	return postgresQ(exec).ConnectorWithdrawOutgoingByPrefix(ctx, postgresgen.ConnectorWithdrawOutgoingByPrefixParams{
		Connector:  cid,
		LikeEscape: []byte(db.EscapeLike(prefix) + "%"),
	})
}

func pgConnectorMarkOutboxSent(ctx context.Context, exec db.Executor, sentAt sql.NullInt64, extNS sql.NullString, rowSeqs []int64) error {
	return postgresQ(exec).ConnectorMarkOutboxSent(ctx, postgresgen.ConnectorMarkOutboxSentParams{
		SentAt: sentAt, ExtID: extNS, SeqsJson: json.RawMessage(mustJSONInt64Slice(rowSeqs)),
	})
}

func pgConnectorMarkOutboxNotSent(ctx context.Context, exec db.Executor, errNS sql.NullString, rowSeqs []int64) error {
	return postgresQ(exec).ConnectorMarkOutboxNotSent(ctx, postgresgen.ConnectorMarkOutboxNotSentParams{
		Error: errNS, SeqsJson: json.RawMessage(mustJSONInt64Slice(rowSeqs)),
	})
}

func pgConnectorFindOutboxMessageByExt(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorFindOutboxMessageByExtParams) (string, error) {
	return postgresQ(exec).ConnectorFindOutboxMessageByExt(ctx, postgresgen.ConnectorFindOutboxMessageByExtParams(arg))
}

func pgConnectorFindInboundMessageByExt(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorFindInboundMessageByExtParams) (sql.NullString, error) {
	return postgresQ(exec).ConnectorFindInboundMessageByExt(ctx, postgresgen.ConnectorFindInboundMessageByExtParams(arg))
}

func pgConnectorPrune(ctx context.Context, exec db.Executor, before int64) error {
	q := postgresQ(exec)
	if err := q.ConnectorPruneInbound(ctx, before); err != nil {
		return wrapErr("connector.prune.inbound", err)
	}
	return wrapErr("connector.prune.outbox", q.ConnectorPruneOutbox(ctx, before))
}

func pgConnectorDropActiveOutbox(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorDropActiveOutboxParams) (int64, error) {
	return postgresQ(exec).ConnectorDropActiveOutbox(ctx, postgresgen.ConnectorDropActiveOutboxParams(arg))
}

func pgConnectorListLatestActiveOutboxSeqs(ctx context.Context, exec db.Executor, cid string, keepLatest int64) ([]int64, error) {
	return postgresQ(exec).ConnectorListLatestActiveOutboxSeqs(ctx, postgresgen.ConnectorListLatestActiveOutboxSeqsParams{
		Connector: cid, Limit: int32(keepLatest),
	})
}

func pgConnectorDropActiveOutboxBeforeSeq(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorDropActiveOutboxBeforeSeqParams) (int64, error) {
	return postgresQ(exec).ConnectorDropActiveOutboxBeforeSeq(ctx, postgresgen.ConnectorDropActiveOutboxBeforeSeqParams(arg))
}

func pgConnectorDropStaleActiveOutbox(ctx context.Context, exec db.Executor, arg sqlitegen.ConnectorDropStaleActiveOutboxParams) (int64, error) {
	return postgresQ(exec).ConnectorDropStaleActiveOutbox(ctx, postgresgen.ConnectorDropStaleActiveOutboxParams(arg))
}
