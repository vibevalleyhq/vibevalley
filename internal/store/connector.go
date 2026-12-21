package store

import (
	"context"
	"database/sql"
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// DefaultConnectorOutboxLeaseMs is the default crash-recovery lease duration for claimed connector_outbox rows.
const DefaultConnectorOutboxLeaseMs = DefaultOutboxLeaseMs

// ConnectorRepo provides dual-backend persistence for external chat connectors:
// accounts (`connector_account`), inbound messages (`connector_inbound`), and outgoing queue (`connector_outbox`).
type ConnectorRepo struct {
	db *Database
}

func newConnectorRepo(d *Database) *ConnectorRepo {
	return &ConnectorRepo{db: d}
}

func forgetConnectorImpl(ctx context.Context, exec db.Executor, id protocol.ConnectorID, retired string) error {
	cid := string(id)
	dropArg := sqlitegen.ConnectorDropActiveOutboxParams{
		Error:     sql.NullString{String: retired, Valid: true},
		Connector: cid,
	}
	q := sqliteQ(exec)
	if err := q.ConnectorDeleteInboundByConnector(ctx, cid); err != nil {
		return wrapErr("connector.forget.inbound", err)
	}
	_, err := q.ConnectorDropActiveOutbox(ctx, dropArg)
	return wrapErr("connector.forget.outbox", err)
}

func (s *ConnectorRepo) Account(ctx context.Context, id protocol.ConnectorID) (*ConnectorAccountRow, error) {
	exec := s.db.reader()
	var (
		row sqlitegen.ConnectorAccount
		err error
	)
	row, err = sqliteQ(exec).ConnectorGetAccount(ctx, string(id))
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

var connectorDirtyStamps = []protocol.DomainStampKind{protocol.StampConnectors}

const connectorDirtyMask = protocol.SliceMaskOps | protocol.SliceMaskCollab

// Connect replaces or inserts an account and retires its queued work before reopening the bridge.
func (s *ConnectorRepo) Connect(ctx context.Context, id protocol.ConnectorID, secrets, user string, pairCode *string, at int64, retired string) error {
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *db.Tx) error {
		arg := sqlitegen.ConnectorUpsertAccountParams{
			Connector:   string(id),
			Secrets:     secrets,
			UserID:      nullString(nonemptyPtr(user)),
			PairCode:    nullString(pairCode),
			ConnectedAt: at,
		}
		if err := sqliteQ(tx).ConnectorUpsertAccount(ctx, arg); err != nil {
			return wrapErr("connector.connect.upsert", err)
		}
		return forgetConnectorImpl(ctx, tx, id, retired)
	})
}

func (s *ConnectorRepo) Disconnect(ctx context.Context, id protocol.ConnectorID, retired string) error {
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *db.Tx) error {
		if err := sqliteQ(tx).ConnectorDeleteAccount(ctx, string(id)); err != nil {
			return wrapErr("connector.disconnect.delete", err)
		}
		return forgetConnectorImpl(ctx, tx, id, retired)
	})
}

func (s *ConnectorRepo) Pause(ctx context.Context, id protocol.ConnectorID, until *int64) error {
	arg := sqlitegen.ConnectorSetPausedUntilParams{PausedUntil: nullInt64(until), Connector: string(id)}
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *db.Tx) error {
		return wrapErr("connector.pause", sqliteQ(tx).ConnectorSetPausedUntil(ctx, arg))
	})
}

func (s *ConnectorRepo) Paired(ctx context.Context, id protocol.ConnectorID, from, extID, reply string, at int64) error {
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *db.Tx) error {
		acctArg := sqlitegen.ConnectorMarkPairedAccountParams{
			UserID:       sql.NullString{String: from, Valid: true},
			ReplyContext: nullString(nonemptyPtr(reply)),
			LastInbound:  sql.NullInt64{Int64: at, Valid: true},
			Connector:    string(id),
		}
		inArg := sqlitegen.ConnectorMarkPairedInboundParams{Connector: string(id), ExtID: extID}
		q := sqliteQ(tx)
		if err := q.ConnectorMarkPairedAccount(ctx, acctArg); err != nil {
			return wrapErr("connector.paired.account", err)
		}
		return wrapErr("connector.paired.inbound", q.ConnectorMarkPairedInbound(ctx, inArg))
	})
}

func (s *ConnectorRepo) Replied(ctx context.Context, id protocol.ConnectorID, reply string, at int64) error {
	arg := sqlitegen.ConnectorMarkRepliedParams{
		ReplyContext: nullString(nonemptyPtr(reply)),
		LastInbound:  sql.NullInt64{Int64: at, Valid: true},
		Connector:    string(id),
	}
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *db.Tx) error {
		return wrapErr("connector.replied", sqliteQ(tx).ConnectorMarkReplied(ctx, arg))
	})
}

func (s *ConnectorRepo) SetChannel(ctx context.Context, id protocol.ConnectorID, channel *string) error {
	arg := sqlitegen.ConnectorSetChannelParams{ChannelID: nullString(channel), Connector: string(id)}
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *db.Tx) error {
		return wrapErr("connector.set_channel", sqliteQ(tx).ConnectorSetChannel(ctx, arg))
	})
}

func (s *ConnectorRepo) AccountsIn(ctx context.Context, channel string) (int64, error) {
	exec := s.db.reader()
	chNS := sql.NullString{String: channel, Valid: true}
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).ConnectorCountAccountsInChannel(ctx, chNS)
	return n, wrapErr("connector.accounts_in", err)
}

// Accept stores a batch of inbound messages and advances cursor atomically only if the account still exists.
func (s *ConnectorRepo) Accept(ctx context.Context, id protocol.ConnectorID, messages []ConnectorInboundRow, cursor string, at int64) (bool, error) {
	var accepted bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cid := string(id)
		cnt, err := sqliteQ(tx).ConnectorAccountExists(ctx, cid)
		if err != nil {
			return wrapErr("connector.accept.exists", err)
		}
		if cnt == 0 {
			return nil
		}
		for _, m := range messages {
			arg := sqlitegen.ConnectorInsertInboundIgnoreParams{
				Connector: cid, ExtID: m.ID, FromID: m.From,
				Body: m.Text, Reply: m.Reply, Quoted: m.Quoted, CreatedAt: at,
			}
			if err := sqliteQ(tx).ConnectorInsertInboundIgnore(ctx, arg); err != nil {
				return wrapErr("connector.accept.insert", err)
			}
		}
		if cursor != "" {
			arg := sqlitegen.ConnectorSetCursorParams{Cursor: cursor, Connector: cid}
			if err := sqliteQ(tx).ConnectorSetCursor(ctx, arg); err != nil {
				return wrapErr("connector.accept.cursor", err)
			}
		}
		accepted = true
		return nil
	})
	return accepted, err
}

func (s *ConnectorRepo) PendingInbound(ctx context.Context, id protocol.ConnectorID) ([]ConnectorInboundRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.ConnectorListPendingInboundRow
		err  error
	)
	rows, err = sqliteQ(exec).ConnectorListPendingInbound(ctx, string(id))
	if err != nil {
		return nil, wrapErr("connector.pending_inbound", err)
	}
	var out []ConnectorInboundRow
	for _, r := range rows {
		out = append(out, ConnectorInboundRow{ID: r.ExtID, From: r.FromID, Text: r.Body, Reply: r.Reply, Quoted: r.Quoted})
	}
	return out, nil
}

func (s *ConnectorRepo) Delivered(ctx context.Context, id protocol.ConnectorID, ext string, message *string) error {
	arg := sqlitegen.ConnectorMarkInboundDeliveredParams{MessageID: nullString(message), Connector: string(id), ExtID: ext}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("connector.delivered", sqliteQ(tx).ConnectorMarkInboundDelivered(ctx, arg))
	})
}

func (s *ConnectorRepo) enqueueOutgoing(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, meta *string, at, availableAt int64, onlyIfAbsent bool) (bool, error) {
	if len(pieces) == 0 {
		return false, nil
	}
	var enqueued bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cid := string(id)
		if onlyIfAbsent {
			arg := sqlitegen.ConnectorCountActiveOutgoingByMessageParams{Connector: cid, MessageID: message}
			cnt, err := sqliteQ(tx).ConnectorCountActiveOutgoingByMessage(ctx, arg)
			if err != nil {
				return wrapErr("connector.enqueue.exists", err)
			}
			if cnt > 0 {
				return nil
			}
		}
		metaNS := nullString(meta)
		for _, piece := range pieces {
			arg := sqlitegen.ConnectorInsertOutboxParams{
				Connector: cid, MessageID: message, Body: piece,
				Meta: metaNS, CreatedAt: at, AvailableAt: availableAt,
			}
			if err := sqliteQ(tx).ConnectorInsertOutbox(ctx, arg); err != nil {
				return wrapErr("connector.enqueue.insert", err)
			}
		}
		enqueued = true
		return nil
	})
	return enqueued, err
}

func (s *ConnectorRepo) AddOutgoing(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, at int64) error {
	_, err := s.enqueueOutgoing(ctx, id, message, pieces, nil, at, at, false)
	return err
}

func (s *ConnectorRepo) AddOutgoingOnce(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, at int64) (bool, error) {
	return s.enqueueOutgoing(ctx, id, message, pieces, nil, at, at, true)
}

func (s *ConnectorRepo) AddOutgoingOnceAt(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, meta *string, at, availableAt int64) (bool, error) {
	return s.enqueueOutgoing(ctx, id, message, pieces, meta, at, availableAt, true)
}

func mapOutgoingRows(rows []sqlitegen.ConnectorListPendingOutgoingRow) []ConnectorOutgoingRow {
	var out []ConnectorOutgoingRow
	for _, r := range rows {
		out = append(out, ConnectorOutgoingRow{Seq: r.Seq, Message: r.MessageID, Body: r.Body, Meta: optStringPtr(r.Meta)})
	}
	return out
}

func (s *ConnectorRepo) PendingOutgoing(ctx context.Context, id protocol.ConnectorID) ([]ConnectorOutgoingRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.ConnectorListPendingOutgoingRow
		err  error
	)
	rows, err = sqliteQ(exec).ConnectorListPendingOutgoing(ctx, string(id))
	if err != nil {
		return nil, wrapErr("connector.pending_outgoing", err)
	}
	return mapOutgoingRows(rows), nil
}

func (s *ConnectorRepo) PendingOutgoingDue(ctx context.Context, id protocol.ConnectorID, nowMs int64) ([]ConnectorOutgoingRow, error) {
	exec := s.db.reader()
	arg := sqlitegen.ConnectorListPendingOutgoingDueParams{Connector: string(id), AvailableAt: nowMs}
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

func (s *ConnectorRepo) NextPendingOutgoingAt(ctx context.Context, id protocol.ConnectorID) (*int64, error) {
	exec := s.db.reader()
	var (
		v   int64
		err error
	)
	v, err = sqliteQ(exec).ConnectorNextPendingOutgoingAt(ctx, string(id))
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("connector.next_pending_outgoing_at", err)
	}
	return &v, nil
}

func (s *ConnectorRepo) CountPending(ctx context.Context, id protocol.ConnectorID) (int64, error) {
	exec := s.db.reader()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).ConnectorCountPendingOutbox(ctx, string(id))
	return n, wrapErr("connector.count_pending", err)
}

func (s *ConnectorRepo) ClaimOutgoing(ctx context.Context, rowSeqs []int64, at, leaseMs int64) (bool, error) {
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
	lu := sql.NullInt64{Int64: lockedUntil, Valid: true}
	atVal := sql.NullInt64{Int64: at, Valid: true}
	var claimed bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).ConnectorClaimOutgoing(ctx, sqlitegen.ConnectorClaimOutgoingParams{
			LockedUntil: lu, Seqs: rowSeqs, At: atVal,
		})
		if err != nil {
			return wrapErr("connector.claim_outgoing", err)
		}
		claimed = n > 0
		return nil
	})
	return claimed, err
}

func (s *ConnectorRepo) ReclaimExpiredOutbox(ctx context.Context, at int64) (int64, error) {
	atVal := sql.NullInt64{Int64: at, Valid: true}
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).ConnectorReclaimExpiredOutbox(ctx, atVal)
		if err != nil {
			return wrapErr("connector.reclaim_expired_outbox", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *ConnectorRepo) RecoverProcessingOutbox(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).ConnectorRecoverProcessingOutbox(ctx)
		if err != nil {
			return wrapErr("connector.recover_processing_outbox", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *ConnectorRepo) Withdraw(ctx context.Context, message string) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("connector.withdraw", sqliteQ(tx).ConnectorWithdrawOutgoing(ctx, message))
	})
}

func (s *ConnectorRepo) WithdrawByPrefix(ctx context.Context, id protocol.ConnectorID, prefix string) (int64, error) {
	if prefix == "" {
		return 0, nil
	}
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).ConnectorWithdrawOutgoingByPrefix(ctx, sqlitegen.ConnectorWithdrawOutgoingByPrefixParams{
			Connector: string(id),
			LENGTH:    prefix,
			MessageID: prefix,
		})
		if err != nil {
			return wrapErr("connector.withdraw_by_prefix", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *ConnectorRepo) Sent(ctx context.Context, rowSeqs []int64, at int64, ext string) error {
	if len(rowSeqs) == 0 {
		return nil
	}
	sentAt := sql.NullInt64{Int64: at, Valid: true}
	extNS := nullString(nonemptyPtr(ext))
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *db.Tx) error {
		err := sqliteQ(tx).ConnectorMarkOutboxSent(ctx, sqlitegen.ConnectorMarkOutboxSentParams{
			SentAt: sentAt, ExtID: extNS, Seqs: rowSeqs,
		})
		return wrapErr("connector.sent", err)
	})
}

func (s *ConnectorRepo) NotSent(ctx context.Context, rowSeqs []int64, errMsg string) error {
	if len(rowSeqs) == 0 {
		return nil
	}
	errNS := nullString(nonemptyPtr(errMsg))
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).ConnectorMarkOutboxNotSent(ctx, sqlitegen.ConnectorMarkOutboxNotSentParams{
			Error: errNS, Seqs: rowSeqs,
		})
		return wrapErr("connector.not_sent", err)
	})
}

func (s *ConnectorRepo) MessageOfExt(ctx context.Context, id protocol.ConnectorID, ext string) (*string, error) {
	exec := s.db.reader()
	outArg := sqlitegen.ConnectorFindOutboxMessageByExtParams{
		Connector: string(id),
		ExtID:     sql.NullString{String: ext, Valid: true},
	}
	var (
		msgID string
		err   error
	)
	msgID, err = sqliteQ(exec).ConnectorFindOutboxMessageByExt(ctx, outArg)
	if err == nil {
		return &msgID, nil
	}
	if !db.IsNotFound(err) {
		return nil, wrapErr("connector.message_of_ext.outbox", err)
	}

	inArg := sqlitegen.ConnectorFindInboundMessageByExtParams{Connector: string(id), ExtID: ext}
	var ns sql.NullString
	ns, err = sqliteQ(exec).ConnectorFindInboundMessageByExt(ctx, inArg)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("connector.message_of_ext.inbound", err)
	}
	return optStringPtr(ns), nil
}

func (s *ConnectorRepo) Prune(ctx context.Context, before int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		q := sqliteQ(tx)
		if err := q.ConnectorPruneInbound(ctx, before); err != nil {
			return wrapErr("connector.prune.inbound", err)
		}
		return wrapErr("connector.prune.outbox", q.ConnectorPruneOutbox(ctx, before))
	})
}

// DropPendingOutgoing marks undelivered (pending/processing) outbox rows for a connector as dropped.
// When keepLatest <= 0, all pending rows are dropped; otherwise the newest keepLatest rows are preserved.
func (s *ConnectorRepo) DropPendingOutgoing(ctx context.Context, id protocol.ConnectorID, keepLatest int64, reason string) (int64, error) {
	if reason == "" {
		reason = "cleared"
	}
	cid := string(id)
	errNS := sql.NullString{String: reason, Valid: true}
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		if keepLatest <= 0 {
			cnt, err := sqliteQ(tx).ConnectorDropActiveOutbox(ctx, sqlitegen.ConnectorDropActiveOutboxParams{
				Error: errNS, Connector: cid,
			})
			if err != nil {
				return wrapErr("connector.drop_pending_outgoing", err)
			}
			n = cnt
		} else {
			seqs, err := sqliteQ(tx).ConnectorListLatestActiveOutboxSeqs(ctx, sqlitegen.ConnectorListLatestActiveOutboxSeqsParams{
				Connector: cid, Limit: keepLatest,
			})
			if err != nil {
				return wrapErr("connector.drop_pending_outgoing.select", err)
			}
			if int64(len(seqs)) < keepLatest || len(seqs) == 0 {
				return nil
			}
			minKeptSq := seqs[len(seqs)-1]
			if minKeptSq <= 0 {
				return nil
			}
			cnt, err := sqliteQ(tx).ConnectorDropActiveOutboxBeforeSeq(ctx, sqlitegen.ConnectorDropActiveOutboxBeforeSeqParams{
				Error: errNS, Connector: cid, Seq: minKeptSq,
			})
			if err != nil {
				return wrapErr("connector.drop_pending_outgoing.excess", err)
			}
			n = cnt
		}
		if n > 0 {
			s.db.markTxDirty(tx, connectorDirtyMask, connectorDirtyStamps...)
		}
		return nil
	})
	return n, err
}

// DropStalePendingOutgoing marks pending/processing outbox rows older than olderThanMs as dropped.
func (s *ConnectorRepo) DropStalePendingOutgoing(ctx context.Context, id protocol.ConnectorID, olderThanMs int64, reason string) (int64, error) {
	if olderThanMs <= 0 {
		return 0, nil
	}
	if reason == "" {
		reason = "expired"
	}
	arg := sqlitegen.ConnectorDropStaleActiveOutboxParams{
		Error: sql.NullString{String: reason, Valid: true}, Connector: string(id), CreatedAt: olderThanMs,
	}
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).ConnectorDropStaleActiveOutbox(ctx, arg)
		if err != nil {
			return wrapErr("connector.drop_stale_pending_outgoing", err)
		}
		n = cnt
		if cnt > 0 {
			s.db.markTxDirty(tx, connectorDirtyMask, connectorDirtyStamps...)
		}
		return nil
	})
	return n, err
}
