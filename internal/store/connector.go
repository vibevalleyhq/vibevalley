package store

import (
	"context"
	"database/sql"
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// DefaultConnectorOutboxLeaseMs is the default crash-recovery lease duration for claimed connector_outbox rows.
const DefaultConnectorOutboxLeaseMs = DefaultOutboxLeaseMs

// ConnectorService provides dual-backend persistence for external chat connectors:
// accounts (`connector_account`), inbound messages (`connector_inbound`), and outgoing queue (`connector_outbox`).
type ConnectorService struct {
	db *Database
}

func newConnectorService(d *Database) *ConnectorService {
	return &ConnectorService{db: d}
}

func forgetConnectorImpl(ctx context.Context, exec db.Executor, id protocol.ConnectorID, retired string) error {
	cid := string(id)
	dropArg := sqlitegen.ConnectorDropActiveOutboxParams{
		Error:     sql.NullString{String: retired, Valid: true},
		Connector: cid,
	}
	if isPostgres(exec) {
		return pgConnectorForget(ctx, exec, cid, dropArg)
	}
	q := sqliteQ(exec)
	if err := q.ConnectorDeleteInboundByConnector(ctx, cid); err != nil {
		return wrapErr("connector.forget.inbound", err)
	}
	_, err := q.ConnectorDropActiveOutbox(ctx, dropArg)
	return wrapErr("connector.forget.outbox", err)
}

func (s *ConnectorService) Account(ctx context.Context, id protocol.ConnectorID) (*ConnectorAccountRow, error) {
	exec := s.db.reader()
	var (
		row sqlitegen.ConnectorAccount
		err error
	)
	if isPostgres(exec) {
		row, err = pgConnectorGetAccount(ctx, exec, string(id))
	} else {
		row, err = sqliteQ(exec).ConnectorGetAccount(ctx, string(id))
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("connector.account", err)
	}
	var ch *string
	if row.ChannelID.Valid && row.ChannelID.String != "" {
		v := row.ChannelID.String
		ch = &v
	}
	return &ConnectorAccountRow{
		Secrets:      row.Secrets,
		User:         row.UserID.String,
		PairCode:     row.PairCode.String,
		Cursor:       row.Cursor,
		ReplyContext: row.ReplyContext.String,
		LastInbound:  row.LastInbound.Int64,
		PausedUntil:  row.PausedUntil.Int64,
		ConnectedAt:  row.ConnectedAt,
		Channel:      ch,
	}, nil
}

// Connect replaces or inserts an account and retires its queued work before reopening the bridge.
func (s *ConnectorService) Connect(ctx context.Context, id protocol.ConnectorID, secrets, user string, pairCode *string, at int64, retired string) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		arg := sqlitegen.ConnectorUpsertAccountParams{
			Connector:   string(id),
			Secrets:     secrets,
			UserID:      nullString(nonemptyPtr(user)),
			PairCode:    nullString(pairCode),
			ConnectedAt: at,
		}
		var upsertErr error
		if isPostgres(tx) {
			upsertErr = pgConnectorUpsertAccount(ctx, tx, arg)
		} else {
			upsertErr = sqliteQ(tx).ConnectorUpsertAccount(ctx, arg)
		}
		if upsertErr != nil {
			return struct{}{}, wrapErr("connector.connect.upsert", upsertErr)
		}
		if err := forgetConnectorImpl(ctx, tx, id, retired); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	return err
}

func (s *ConnectorService) Disconnect(ctx context.Context, id protocol.ConnectorID, retired string) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		var delErr error
		if isPostgres(tx) {
			delErr = pgConnectorDeleteAccount(ctx, tx, string(id))
		} else {
			delErr = sqliteQ(tx).ConnectorDeleteAccount(ctx, string(id))
		}
		if delErr != nil {
			return struct{}{}, wrapErr("connector.disconnect.delete", delErr)
		}
		if err := forgetConnectorImpl(ctx, tx, id, retired); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	return err
}

func (s *ConnectorService) Pause(ctx context.Context, id protocol.ConnectorID, until *int64) error {
	exec := s.db.writer()
	arg := sqlitegen.ConnectorSetPausedUntilParams{PausedUntil: nullInt64(until), Connector: string(id)}
	var err error
	if isPostgres(exec) {
		err = pgConnectorSetPausedUntil(ctx, exec, arg)
	} else {
		err = sqliteQ(exec).ConnectorSetPausedUntil(ctx, arg)
	}
	return wrapErr("connector.pause", err)
}

func (s *ConnectorService) Paired(ctx context.Context, id protocol.ConnectorID, from, extID, reply string, at int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		acctArg := sqlitegen.ConnectorMarkPairedAccountParams{
			UserID:       sql.NullString{String: from, Valid: true},
			ReplyContext: nullString(nonemptyPtr(reply)),
			LastInbound:  sql.NullInt64{Int64: at, Valid: true},
			Connector:    string(id),
		}
		inArg := sqlitegen.ConnectorMarkPairedInboundParams{Connector: string(id), ExtID: extID}
		if isPostgres(tx) {
			return struct{}{}, pgConnectorMarkPaired(ctx, tx, acctArg, inArg)
		}
		q := sqliteQ(tx)
		if err := q.ConnectorMarkPairedAccount(ctx, acctArg); err != nil {
			return struct{}{}, wrapErr("connector.paired.account", err)
		}
		return struct{}{}, wrapErr("connector.paired.inbound", q.ConnectorMarkPairedInbound(ctx, inArg))
	})
	return err
}

func (s *ConnectorService) Replied(ctx context.Context, id protocol.ConnectorID, reply string, at int64) error {
	exec := s.db.writer()
	arg := sqlitegen.ConnectorMarkRepliedParams{
		ReplyContext: nullString(nonemptyPtr(reply)),
		LastInbound:  sql.NullInt64{Int64: at, Valid: true},
		Connector:    string(id),
	}
	var err error
	if isPostgres(exec) {
		err = pgConnectorMarkReplied(ctx, exec, arg)
	} else {
		err = sqliteQ(exec).ConnectorMarkReplied(ctx, arg)
	}
	return wrapErr("connector.replied", err)
}

func (s *ConnectorService) SetChannel(ctx context.Context, id protocol.ConnectorID, channel *string) error {
	exec := s.db.writer()
	arg := sqlitegen.ConnectorSetChannelParams{ChannelID: nullString(channel), Connector: string(id)}
	var err error
	if isPostgres(exec) {
		err = pgConnectorSetChannel(ctx, exec, arg)
	} else {
		err = sqliteQ(exec).ConnectorSetChannel(ctx, arg)
	}
	return wrapErr("connector.set_channel", err)
}

func (s *ConnectorService) AccountsIn(ctx context.Context, channel string) (int64, error) {
	exec := s.db.reader()
	chNS := sql.NullString{String: channel, Valid: true}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgConnectorCountAccountsInChannel(ctx, exec, chNS)
	} else {
		n, err = sqliteQ(exec).ConnectorCountAccountsInChannel(ctx, chNS)
	}
	return n, wrapErr("connector.accounts_in", err)
}

// Accept stores a batch of inbound messages and advances cursor atomically only if the account still exists.
func (s *ConnectorService) Accept(ctx context.Context, id protocol.ConnectorID, messages []ConnectorInboundRow, cursor string, at int64) (bool, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		cid := string(id)
		var (
			cnt int64
			err error
		)
		if isPostgres(tx) {
			cnt, err = pgConnectorAccountExists(ctx, tx, cid)
		} else {
			cnt, err = sqliteQ(tx).ConnectorAccountExists(ctx, cid)
		}
		if err != nil {
			return false, wrapErr("connector.accept.exists", err)
		}
		if cnt == 0 {
			return false, nil
		}
		for _, m := range messages {
			arg := sqlitegen.ConnectorInsertInboundIgnoreParams{
				Connector: cid, ExtID: m.ID, FromID: m.From,
				Body: m.Text, Reply: m.Reply, Quoted: m.Quoted, CreatedAt: at,
			}
			if isPostgres(tx) {
				err = pgConnectorInsertInboundIgnore(ctx, tx, arg)
			} else {
				err = sqliteQ(tx).ConnectorInsertInboundIgnore(ctx, arg)
			}
			if err != nil {
				return false, wrapErr("connector.accept.insert", err)
			}
		}
		if cursor != "" {
			arg := sqlitegen.ConnectorSetCursorParams{Cursor: cursor, Connector: cid}
			if isPostgres(tx) {
				err = pgConnectorSetCursor(ctx, tx, arg)
			} else {
				err = sqliteQ(tx).ConnectorSetCursor(ctx, arg)
			}
			if err != nil {
				return false, wrapErr("connector.accept.cursor", err)
			}
		}
		return true, nil
	})
	return res, err
}

func (s *ConnectorService) PendingInbound(ctx context.Context, id protocol.ConnectorID) ([]ConnectorInboundRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.ConnectorListPendingInboundRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgConnectorListPendingInbound(ctx, exec, string(id))
	} else {
		rows, err = sqliteQ(exec).ConnectorListPendingInbound(ctx, string(id))
	}
	if err != nil {
		return nil, wrapErr("connector.pending_inbound", err)
	}
	var out []ConnectorInboundRow
	for _, r := range rows {
		out = append(out, ConnectorInboundRow{ID: r.ExtID, From: r.FromID, Text: r.Body, Reply: r.Reply, Quoted: r.Quoted})
	}
	return out, nil
}

func (s *ConnectorService) Delivered(ctx context.Context, id protocol.ConnectorID, ext string, message *string) error {
	exec := s.db.writer()
	arg := sqlitegen.ConnectorMarkInboundDeliveredParams{MessageID: nullString(message), Connector: string(id), ExtID: ext}
	var err error
	if isPostgres(exec) {
		err = pgConnectorMarkInboundDelivered(ctx, exec, arg)
	} else {
		err = sqliteQ(exec).ConnectorMarkInboundDelivered(ctx, arg)
	}
	return wrapErr("connector.delivered", err)
}

func (s *ConnectorService) enqueueOutgoing(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, meta *string, at, availableAt int64, onlyIfAbsent bool) (bool, error) {
	if len(pieces) == 0 {
		return false, nil
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		cid := string(id)
		if onlyIfAbsent {
			arg := sqlitegen.ConnectorCountActiveOutgoingByMessageParams{Connector: cid, MessageID: message}
			var (
				cnt int64
				err error
			)
			if isPostgres(tx) {
				cnt, err = pgConnectorCountActiveOutgoingByMessage(ctx, tx, arg)
			} else {
				cnt, err = sqliteQ(tx).ConnectorCountActiveOutgoingByMessage(ctx, arg)
			}
			if err != nil {
				return false, wrapErr("connector.enqueue.exists", err)
			}
			if cnt > 0 {
				return false, nil
			}
		}
		metaNS := nullString(meta)
		for _, piece := range pieces {
			arg := sqlitegen.ConnectorInsertOutboxParams{
				Connector: cid, MessageID: message, Body: piece,
				Meta: metaNS, CreatedAt: at, AvailableAt: availableAt,
			}
			var err error
			if isPostgres(tx) {
				err = pgConnectorInsertOutbox(ctx, tx, arg)
			} else {
				err = sqliteQ(tx).ConnectorInsertOutbox(ctx, arg)
			}
			if err != nil {
				return false, wrapErr("connector.enqueue.insert", err)
			}
		}
		return true, nil
	})
	return res, err
}

func (s *ConnectorService) AddOutgoing(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, at int64) error {
	_, err := s.enqueueOutgoing(ctx, id, message, pieces, nil, at, at, false)
	return err
}

func (s *ConnectorService) AddOutgoingOnce(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, at int64) (bool, error) {
	return s.enqueueOutgoing(ctx, id, message, pieces, nil, at, at, true)
}

func (s *ConnectorService) AddOutgoingOnceAt(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, meta *string, at, availableAt int64) (bool, error) {
	return s.enqueueOutgoing(ctx, id, message, pieces, meta, at, availableAt, true)
}

func mapOutgoingRows(rows []sqlitegen.ConnectorListPendingOutgoingRow) []ConnectorOutgoingRow {
	var out []ConnectorOutgoingRow
	for _, r := range rows {
		out = append(out, ConnectorOutgoingRow{Seq: r.Seq, Message: r.MessageID, Body: r.Body, Meta: optStringPtr(r.Meta)})
	}
	return out
}

func (s *ConnectorService) PendingOutgoing(ctx context.Context, id protocol.ConnectorID) ([]ConnectorOutgoingRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.ConnectorListPendingOutgoingRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgConnectorListPendingOutgoing(ctx, exec, string(id))
	} else {
		rows, err = sqliteQ(exec).ConnectorListPendingOutgoing(ctx, string(id))
	}
	if err != nil {
		return nil, wrapErr("connector.pending_outgoing", err)
	}
	return mapOutgoingRows(rows), nil
}

func (s *ConnectorService) PendingOutgoingDue(ctx context.Context, id protocol.ConnectorID, nowMs int64) ([]ConnectorOutgoingRow, error) {
	exec := s.db.reader()
	arg := sqlitegen.ConnectorListPendingOutgoingDueParams{Connector: string(id), AvailableAt: nowMs}
	if isPostgres(exec) {
		rows, err := pgConnectorListPendingOutgoingDue(ctx, exec, arg)
		if err != nil {
			return nil, wrapErr("connector.pending_outgoing_due", err)
		}
		return mapOutgoingRows(rows), nil
	}
	dueRows, err := sqliteQ(exec).ConnectorListPendingOutgoingDue(ctx, arg)
	if err != nil {
		return nil, wrapErr("connector.pending_outgoing_due", err)
	}
	rows := make([]sqlitegen.ConnectorListPendingOutgoingRow, len(dueRows))
	for i, r := range dueRows {
		rows[i] = sqlitegen.ConnectorListPendingOutgoingRow(r)
	}
	return mapOutgoingRows(rows), nil
}

func (s *ConnectorService) NextPendingOutgoingAt(ctx context.Context, id protocol.ConnectorID) (*int64, error) {
	exec := s.db.reader()
	var (
		v   int64
		err error
	)
	if isPostgres(exec) {
		v, err = pgConnectorNextPendingOutgoingAt(ctx, exec, string(id))
	} else {
		v, err = sqliteQ(exec).ConnectorNextPendingOutgoingAt(ctx, string(id))
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("connector.next_pending_outgoing_at", err)
	}
	return &v, nil
}

func (s *ConnectorService) CountPending(ctx context.Context, id protocol.ConnectorID) (int64, error) {
	exec := s.db.reader()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgConnectorCountPendingOutbox(ctx, exec, string(id))
	} else {
		n, err = sqliteQ(exec).ConnectorCountPendingOutbox(ctx, string(id))
	}
	return n, wrapErr("connector.count_pending", err)
}

func (s *ConnectorService) ClaimOutgoing(ctx context.Context, rowSeqs []int64, at, leaseMs int64) (bool, error) {
	if len(rowSeqs) == 0 {
		return false, nil
	}
	if leaseMs < 0 {
		leaseMs = 0
	}
	var lockedUntil int64
	if at > math.MaxInt64-leaseMs {
		lockedUntil = math.MaxInt64
	} else {
		lockedUntil = at + leaseMs
	}
	exec := s.db.writer()
	lu := sql.NullInt64{Int64: lockedUntil, Valid: true}
	atVal := sql.NullInt64{Int64: at, Valid: true}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgConnectorClaimOutgoing(ctx, exec, lu, rowSeqs, atVal)
	} else {
		n, err = sqliteQ(exec).ConnectorClaimOutgoing(ctx, sqlitegen.ConnectorClaimOutgoingParams{
			LockedUntil: lu, Seqs: rowSeqs, At: atVal,
		})
	}
	return n > 0, wrapErr("connector.claim_outgoing", err)
}

func (s *ConnectorService) ReclaimExpiredOutbox(ctx context.Context, at int64) (int64, error) {
	exec := s.db.writer()
	atVal := sql.NullInt64{Int64: at, Valid: true}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgConnectorReclaimExpiredOutbox(ctx, exec, atVal)
	} else {
		n, err = sqliteQ(exec).ConnectorReclaimExpiredOutbox(ctx, atVal)
	}
	return n, wrapErr("connector.reclaim_expired_outbox", err)
}

func (s *ConnectorService) RecoverProcessingOutbox(ctx context.Context) (int64, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgConnectorRecoverProcessingOutbox(ctx, exec)
	} else {
		n, err = sqliteQ(exec).ConnectorRecoverProcessingOutbox(ctx)
	}
	return n, wrapErr("connector.recover_processing_outbox", err)
}

func (s *ConnectorService) Withdraw(ctx context.Context, message string) error {
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgConnectorWithdrawOutgoing(ctx, exec, message)
	} else {
		err = sqliteQ(exec).ConnectorWithdrawOutgoing(ctx, message)
	}
	return wrapErr("connector.withdraw", err)
}

func (s *ConnectorService) WithdrawByPrefix(ctx context.Context, id protocol.ConnectorID, prefix string) (int64, error) {
	if prefix == "" {
		return 0, nil
	}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgConnectorWithdrawOutgoingByPrefix(ctx, exec, string(id), prefix)
	} else {
		n, err = sqliteQ(exec).ConnectorWithdrawOutgoingByPrefix(ctx, sqlitegen.ConnectorWithdrawOutgoingByPrefixParams{
			Connector: string(id),
			LENGTH:    prefix,
			MessageID: prefix,
		})
	}
	return n, wrapErr("connector.withdraw_by_prefix", err)
}

func (s *ConnectorService) Sent(ctx context.Context, rowSeqs []int64, at int64, ext string) error {
	if len(rowSeqs) == 0 {
		return nil
	}
	exec := s.db.writer()
	sentAt := sql.NullInt64{Int64: at, Valid: true}
	extNS := nullString(nonemptyPtr(ext))
	var err error
	if isPostgres(exec) {
		err = pgConnectorMarkOutboxSent(ctx, exec, sentAt, extNS, rowSeqs)
	} else {
		err = sqliteQ(exec).ConnectorMarkOutboxSent(ctx, sqlitegen.ConnectorMarkOutboxSentParams{
			SentAt: sentAt, ExtID: extNS, Seqs: rowSeqs,
		})
	}
	return wrapErr("connector.sent", err)
}

func (s *ConnectorService) NotSent(ctx context.Context, rowSeqs []int64, errMsg string) error {
	if len(rowSeqs) == 0 {
		return nil
	}
	exec := s.db.writer()
	errNS := nullString(nonemptyPtr(errMsg))
	var err error
	if isPostgres(exec) {
		err = pgConnectorMarkOutboxNotSent(ctx, exec, errNS, rowSeqs)
	} else {
		err = sqliteQ(exec).ConnectorMarkOutboxNotSent(ctx, sqlitegen.ConnectorMarkOutboxNotSentParams{
			Error: errNS, Seqs: rowSeqs,
		})
	}
	return wrapErr("connector.not_sent", err)
}

func (s *ConnectorService) MessageOfExt(ctx context.Context, id protocol.ConnectorID, ext string) (*string, error) {
	exec := s.db.reader()
	outArg := sqlitegen.ConnectorFindOutboxMessageByExtParams{
		Connector: string(id),
		ExtID:     sql.NullString{String: ext, Valid: true},
	}
	var (
		msgID string
		err   error
	)
	if isPostgres(exec) {
		msgID, err = pgConnectorFindOutboxMessageByExt(ctx, exec, outArg)
	} else {
		msgID, err = sqliteQ(exec).ConnectorFindOutboxMessageByExt(ctx, outArg)
	}
	if err == nil {
		return &msgID, nil
	}
	if !db.IsNotFound(err) {
		return nil, wrapErr("connector.message_of_ext.outbox", err)
	}

	inArg := sqlitegen.ConnectorFindInboundMessageByExtParams{Connector: string(id), ExtID: ext}
	var ns sql.NullString
	if isPostgres(exec) {
		ns, err = pgConnectorFindInboundMessageByExt(ctx, exec, inArg)
	} else {
		ns, err = sqliteQ(exec).ConnectorFindInboundMessageByExt(ctx, inArg)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("connector.message_of_ext.inbound", err)
	}
	return optStringPtr(ns), nil
}

func (s *ConnectorService) Prune(ctx context.Context, before int64) error {
	exec := s.db.writer()
	if isPostgres(exec) {
		return pgConnectorPrune(ctx, exec, before)
	}
	q := sqliteQ(exec)
	if err := q.ConnectorPruneInbound(ctx, before); err != nil {
		return wrapErr("connector.prune.inbound", err)
	}
	return wrapErr("connector.prune.outbox", q.ConnectorPruneOutbox(ctx, before))
}

// DropPendingOutgoing marks undelivered (pending/processing) outbox rows for a connector as dropped.
// When keepLatest <= 0, all pending rows are dropped; otherwise the newest keepLatest rows are preserved.
func (s *ConnectorService) DropPendingOutgoing(ctx context.Context, id protocol.ConnectorID, keepLatest int64, reason string) (int64, error) {
	if reason == "" {
		reason = "cleared"
	}
	cid := string(id)
	errNS := sql.NullString{String: reason, Valid: true}
	if keepLatest <= 0 {
		exec := s.db.writer()
		arg := sqlitegen.ConnectorDropActiveOutboxParams{Error: errNS, Connector: cid}
		var (
			n   int64
			err error
		)
		if isPostgres(exec) {
			n, err = pgConnectorDropActiveOutbox(ctx, exec, arg)
		} else {
			n, err = sqliteQ(exec).ConnectorDropActiveOutbox(ctx, arg)
		}
		return n, wrapErr("connector.drop_pending_outgoing", err)
	}
	reader := s.db.reader()
	var (
		seqs []int64
		err  error
	)
	if isPostgres(reader) {
		seqs, err = pgConnectorListLatestActiveOutboxSeqs(ctx, reader, cid, keepLatest)
	} else {
		seqs, err = sqliteQ(reader).ConnectorListLatestActiveOutboxSeqs(ctx, sqlitegen.ConnectorListLatestActiveOutboxSeqsParams{
			Connector: cid, Limit: keepLatest,
		})
	}
	if err != nil {
		return 0, wrapErr("connector.drop_pending_outgoing.select", err)
	}
	if int64(len(seqs)) < keepLatest || len(seqs) == 0 {
		return 0, nil
	}
	minKeptSq := seqs[len(seqs)-1]
	if minKeptSq <= 0 {
		return 0, nil
	}
	writer := s.db.writer()
	arg := sqlitegen.ConnectorDropActiveOutboxBeforeSeqParams{Error: errNS, Connector: cid, Seq: minKeptSq}
	var n int64
	if isPostgres(writer) {
		n, err = pgConnectorDropActiveOutboxBeforeSeq(ctx, writer, arg)
	} else {
		n, err = sqliteQ(writer).ConnectorDropActiveOutboxBeforeSeq(ctx, arg)
	}
	return n, wrapErr("connector.drop_pending_outgoing.excess", err)
}

// DropStalePendingOutgoing marks pending/processing outbox rows older than olderThanMs as dropped.
func (s *ConnectorService) DropStalePendingOutgoing(ctx context.Context, id protocol.ConnectorID, olderThanMs int64, reason string) (int64, error) {
	if olderThanMs <= 0 {
		return 0, nil
	}
	if reason == "" {
		reason = "expired"
	}
	exec := s.db.writer()
	arg := sqlitegen.ConnectorDropStaleActiveOutboxParams{
		Error: sql.NullString{String: reason, Valid: true}, Connector: string(id), CreatedAt: olderThanMs,
	}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgConnectorDropStaleActiveOutbox(ctx, exec, arg)
	} else {
		n, err = sqliteQ(exec).ConnectorDropStaleActiveOutbox(ctx, arg)
	}
	return n, wrapErr("connector.drop_stale_pending_outgoing", err)
}
