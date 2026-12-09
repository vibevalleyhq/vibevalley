package storesql

import (
	"context"
	"database/sql"
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// DefaultConnectorOutboxLeaseMs is the default crash-recovery lease duration for claimed connector_outbox rows.
const DefaultConnectorOutboxLeaseMs = DefaultOutboxLeaseMs

const (
	connectorStatePending    = "pending"
	connectorStateProcessing = "processing"
	connectorStateSent       = "sent"
	connectorStateDropped    = "dropped"
)

// ConnectorService provides dual-backend persistence for external chat connectors:
// accounts (`connector_account`), inbound messages (`connector_inbound`), and outgoing queue (`connector_outbox`).
type ConnectorService struct {
	db *Database
}

func newConnectorService(d *Database) *ConnectorService {
	return &ConnectorService{db: d}
}

func withExpiredConnectorLease(q *db.Query, at int64) *db.Query {
	return q.WhereAny(func(sub *db.Query) {
		sub.WhereNull("locked_until").WhereLte("locked_until", db.IntVal(at))
	})
}

func withConnectorOutboxClaimable(q *db.Query, at int64) *db.Query {
	return q.WhereAny(func(sub *db.Query) {
		sub.WhereEq("state", db.TextVal(connectorStatePending)).
			WhereAll(func(inner *db.Query) {
				withExpiredConnectorLease(inner.WhereEq("state", db.TextVal(connectorStateProcessing)), at)
			})
	})
}

func forgetConnectorImpl(ctx context.Context, exec db.Executor, id protocol.ConnectorID, retired string) error {
	if _, err := db.From(tblConnectorInbound).WhereEq("connector", db.TextVal(string(id))).Delete(ctx, exec); err != nil {
		return wrapErr("connector.forget.inbound", err)
	}
	setter := db.NewSetter().
		Set("state", db.TextVal(connectorStateDropped)).
		Set("error", db.TextVal(retired)).
		Set("locked_until", db.NullVal())
	_, err := db.ExecUpdate(
		ctx, exec,
		db.From(tblConnectorOutbox).
			WhereEq("connector", db.TextVal(string(id))).
			WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing}),
		setter,
	)
	return wrapErr("connector.forget.outbox", err)
}

func (s *ConnectorService) Account(ctx context.Context, id protocol.ConnectorID) (*ConnectorAccountRow, error) {
	rows, err := db.From(tblConnectorAccount).WhereEq("connector", db.TextVal(string(id))).Limit(1).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("connector.account", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("connector.account.rows", rows.Err())
	}
	var (
		connector    string
		secrets      string
		userID       sql.NullString
		pairCode     sql.NullString
		cursor       string
		replyContext sql.NullString
		lastInbound  sql.NullInt64
		pausedUntil  sql.NullInt64
		connectedAt  int64
		channelID    sql.NullString
	)
	if err := rows.Scan(
		&connector, &secrets, &userID, &pairCode, &cursor,
		&replyContext, &lastInbound, &pausedUntil, &connectedAt, &channelID,
	); err != nil {
		return nil, wrapErr("connector.account.scan", err)
	}
	var ch *string
	if channelID.Valid && channelID.String != "" {
		v := channelID.String
		ch = &v
	}
	return &ConnectorAccountRow{
		Secrets:      secrets,
		User:         userID.String,
		PairCode:     pairCode.String,
		Cursor:       cursor,
		ReplyContext: replyContext.String,
		LastInbound:  lastInbound.Int64,
		PausedUntil:  pausedUntil.Int64,
		ConnectedAt:  connectedAt,
		Channel:      ch,
	}, nil
}

// Connect replaces or inserts an account and retires its queued work before reopening the bridge.
func (s *ConnectorService) Connect(ctx context.Context, id protocol.ConnectorID, secrets, user string, pairCode *string, at int64, retired string) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		setter := db.NewSetter().
			Set("connector", db.TextVal(string(id))).
			Set("secrets", db.TextVal(secrets)).
			Set("user_id", db.OptTextVal(nonemptyPtr(user))).
			Set("pair_code", db.OptTextVal(pairCode)).
			Set("cursor", db.TextVal("")).
			Set("reply_context", db.NullVal()).
			Set("last_inbound", db.NullVal()).
			Set("paused_until", db.NullVal()).
			Set("connected_at", db.IntVal(at)).
			Set("channel_id", db.NullVal())
		spec := db.NewUpsertSpec().
			UpdateCols("secrets", "user_id", "pair_code", "connected_at").
			SetVal("cursor", db.TextVal("")).
			SetVal("reply_context", db.NullVal()).
			SetVal("last_inbound", db.NullVal()).
			SetVal("paused_until", db.NullVal())
		if _, err := db.ExecUpsert(ctx, tx, tblConnectorAccount, []string{"connector"}, setter, spec); err != nil {
			return struct{}{}, wrapErr("connector.connect.upsert", err)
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
		if _, err := db.From(tblConnectorAccount).WhereEq("connector", db.TextVal(string(id))).Delete(ctx, tx); err != nil {
			return struct{}{}, wrapErr("connector.disconnect.delete", err)
		}
		if err := forgetConnectorImpl(ctx, tx, id, retired); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	return err
}

func (s *ConnectorService) Pause(ctx context.Context, id protocol.ConnectorID, until *int64) error {
	return updateColByID(ctx, s.db.writer(), tblConnectorAccount, "connector", string(id), "paused_until", db.OptIntVal(until))
}

func (s *ConnectorService) Paired(ctx context.Context, id protocol.ConnectorID, from, extID, reply string, at int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		acctSetter := db.NewSetter().
			Set("user_id", db.TextVal(from)).
			Set("pair_code", db.NullVal()).
			Set("reply_context", db.OptTextVal(nonemptyPtr(reply))).
			Set("last_inbound", db.IntVal(at))
		if _, err := db.ExecUpdate(ctx, tx, db.From(tblConnectorAccount).WhereEq("connector", db.TextVal(string(id))), acctSetter); err != nil {
			return struct{}{}, wrapErr("connector.paired.account", err)
		}
		inSetter := db.NewSetter().Set("delivered", db.BoolVal(true)).Set("body", db.TextVal(""))
		if _, err := db.ExecUpdate(
			ctx, tx,
			db.From(tblConnectorInbound).WhereEq("connector", db.TextVal(string(id))).WhereEq("ext_id", db.TextVal(extID)),
			inSetter,
		); err != nil {
			return struct{}{}, wrapErr("connector.paired.inbound", err)
		}
		return struct{}{}, nil
	})
	return err
}

func (s *ConnectorService) Replied(ctx context.Context, id protocol.ConnectorID, reply string, at int64) error {
	setter := db.NewSetter().
		Set("reply_context", db.OptTextVal(nonemptyPtr(reply))).
		Set("last_inbound", db.IntVal(at))
	_, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblConnectorAccount).WhereEq("connector", db.TextVal(string(id))), setter)
	return wrapErr("connector.replied", err)
}

func (s *ConnectorService) SetChannel(ctx context.Context, id protocol.ConnectorID, channel *string) error {
	return updateColByID(ctx, s.db.writer(), tblConnectorAccount, "connector", string(id), "channel_id", db.OptTextVal(channel))
}

func (s *ConnectorService) AccountsIn(ctx context.Context, channel string) (int64, error) {
	n, err := db.From(tblConnectorAccount).WhereEq("channel_id", db.TextVal(channel)).Count(ctx, s.db.reader())
	return n, wrapErr("connector.accounts_in", err)
}

// Accept stores a batch of inbound messages and advances cursor atomically only if the account still exists.
func (s *ConnectorService) Accept(ctx context.Context, id protocol.ConnectorID, messages []ConnectorInboundRow, cursor string, at int64) (bool, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		exists, err := db.From(tblConnectorAccount).WhereEq("connector", db.TextVal(string(id))).Exists(ctx, tx)
		if err != nil {
			return false, wrapErr("connector.accept.exists", err)
		}
		if !exists {
			return false, nil
		}
		if len(messages) > 0 {
			_, err := db.ExecInsertAllOnConflict(
				ctx, tx, tblConnectorInbound,
				[]string{"connector", "ext_id"},
				messages,
				func(s *db.RowSetter, m ConnectorInboundRow) {
					s.Set("connector", db.TextVal(string(id))).
						Set("ext_id", db.TextVal(m.ID)).
						Set("from_id", db.TextVal(m.From)).
						Set("body", db.TextVal(m.Text)).
						Set("reply", db.TextVal(m.Reply)).
						Set("quoted", db.TextVal(m.Quoted)).
						Set("message_id", db.NullVal()).
						Set("created_at", db.IntVal(at)).
						Set("delivered", db.BoolVal(false))
				},
				db.NewUpsertSpec(),
				true,
			)
			if err != nil {
				return false, wrapErr("connector.accept.insert", err)
			}
		}
		if cursor != "" {
			if _, err := db.ExecUpdate(
				ctx, tx,
				db.From(tblConnectorAccount).WhereEq("connector", db.TextVal(string(id))),
				db.NewSetter().Set("cursor", db.TextVal(cursor)),
			); err != nil {
				return false, wrapErr("connector.accept.cursor", err)
			}
		}
		return true, nil
	})
	return res, err
}

func (s *ConnectorService) PendingInbound(ctx context.Context, id protocol.ConnectorID) ([]ConnectorInboundRow, error) {
	rows, err := db.From(tblConnectorInbound).
		WhereEq("connector", db.TextVal(string(id))).
		WhereEq("delivered", db.BoolVal(false)).
		OrderAsc("seq").
		QueryRows(ctx, s.db.reader(), "ext_id", "from_id", "body", "reply", "quoted")
	if err != nil {
		return nil, wrapErr("connector.pending_inbound", err)
	}
	defer rows.Close()
	var out []ConnectorInboundRow
	for rows.Next() {
		var r ConnectorInboundRow
		if err := rows.Scan(&r.ID, &r.From, &r.Text, &r.Reply, &r.Quoted); err != nil {
			return nil, wrapErr("connector.pending_inbound.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("connector.pending_inbound.rows", rows.Err())
}

func (s *ConnectorService) Delivered(ctx context.Context, id protocol.ConnectorID, ext string, message *string) error {
	setter := db.NewSetter().
		Set("delivered", db.BoolVal(true)).
		Set("body", db.TextVal("")).
		Set("message_id", db.OptTextVal(message))
	_, err := db.ExecUpdate(
		ctx, s.db.writer(),
		db.From(tblConnectorInbound).WhereEq("connector", db.TextVal(string(id))).WhereEq("ext_id", db.TextVal(ext)),
		setter,
	)
	return wrapErr("connector.delivered", err)
}

func (s *ConnectorService) enqueueOutgoing(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, meta *string, at, availableAt int64, onlyIfAbsent bool) (bool, error) {
	if len(pieces) == 0 {
		return false, nil
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		if onlyIfAbsent {
			exists, err := db.From(tblConnectorOutbox).
				WhereEq("connector", db.TextVal(string(id))).
				WhereEq("message_id", db.TextVal(message)).
				WhereNe("state", db.TextVal(connectorStateDropped)).
				Exists(ctx, tx)
			if err != nil {
				return false, wrapErr("connector.enqueue.exists", err)
			}
			if exists {
				return false, nil
			}
		}
		_, err := db.ExecInsertAll(ctx, tx, tblConnectorOutbox, pieces, func(s *db.RowSetter, piece string) {
			s.Set("connector", db.TextVal(string(id))).
				Set("message_id", db.TextVal(message)).
				Set("body", db.TextVal(piece)).
				Set("meta", db.OptTextVal(meta)).
				Set("state", db.TextVal(connectorStatePending)).
				Set("ext_id", db.NullVal()).
				Set("error", db.NullVal()).
				Set("created_at", db.IntVal(at)).
				Set("available_at", db.IntVal(availableAt)).
				Set("sent_at", db.NullVal()).
				Set("locked_until", db.NullVal())
		})
		if err != nil {
			return false, wrapErr("connector.enqueue.insert", err)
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

func scanConnectorOutgoing(rows *sql.Rows) ([]ConnectorOutgoingRow, error) {
	defer rows.Close()
	var out []ConnectorOutgoingRow
	for rows.Next() {
		var (
			seq     int64
			message string
			body    string
			meta    sql.NullString
		)
		if err := rows.Scan(&seq, &message, &body, &meta); err != nil {
			return nil, wrapErr("connector.outgoing.scan", err)
		}
		out = append(out, ConnectorOutgoingRow{
			Seq:     seq,
			Message: message,
			Body:    body,
			Meta:    optStringPtr(meta),
		})
	}
	return out, wrapErr("connector.outgoing.rows", rows.Err())
}

func (s *ConnectorService) PendingOutgoing(ctx context.Context, id protocol.ConnectorID) ([]ConnectorOutgoingRow, error) {
	rows, err := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereEq("state", db.TextVal(connectorStatePending)).
		OrderAsc("seq").
		QueryRows(ctx, s.db.reader(), "seq", "message_id", "body", "meta")
	if err != nil {
		return nil, wrapErr("connector.pending_outgoing", err)
	}
	return scanConnectorOutgoing(rows)
}

func (s *ConnectorService) PendingOutgoingDue(ctx context.Context, id protocol.ConnectorID, nowMs int64) ([]ConnectorOutgoingRow, error) {
	rows, err := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereEq("state", db.TextVal(connectorStatePending)).
		WhereLte("available_at", db.IntVal(nowMs)).
		OrderAsc("seq").
		QueryRows(ctx, s.db.reader(), "seq", "message_id", "body", "meta")
	if err != nil {
		return nil, wrapErr("connector.pending_outgoing_due", err)
	}
	return scanConnectorOutgoing(rows)
}

func (s *ConnectorService) NextPendingOutgoingAt(ctx context.Context, id protocol.ConnectorID) (*int64, error) {
	rows, err := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereEq("state", db.TextVal(connectorStatePending)).
		OrderAsc("available_at").
		OrderAsc("seq").
		Limit(1).
		QueryRows(ctx, s.db.reader(), "available_at")
	if err != nil {
		return nil, wrapErr("connector.next_pending_outgoing_at", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("connector.next_pending_outgoing_at.rows", rows.Err())
	}
	var v int64
	if err := rows.Scan(&v); err != nil {
		return nil, wrapErr("connector.next_pending_outgoing_at.scan", err)
	}
	return &v, nil
}

func (s *ConnectorService) CountPending(ctx context.Context, id protocol.ConnectorID) (int64, error) {
	n, err := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing}).
		Count(ctx, s.db.reader())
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
	q := withConnectorOutboxClaimable(db.From(tblConnectorOutbox).WhereInInts("seq", rowSeqs), at)
	setter := db.NewSetter().
		Set("state", db.TextVal(connectorStateProcessing)).
		Set("locked_until", db.IntVal(lockedUntil))
	n, err := db.ExecUpdate(ctx, s.db.writer(), q, setter)
	return n > 0, wrapErr("connector.claim_outgoing", err)
}

func (s *ConnectorService) ReclaimExpiredOutbox(ctx context.Context, at int64) (int64, error) {
	q := withExpiredConnectorLease(db.From(tblConnectorOutbox).WhereEq("state", db.TextVal(connectorStateProcessing)), at)
	setter := db.NewSetter().Set("state", db.TextVal(connectorStatePending)).Set("locked_until", db.NullVal())
	n, err := db.ExecUpdate(ctx, s.db.writer(), q, setter)
	return n, wrapErr("connector.reclaim_expired_outbox", err)
}

func (s *ConnectorService) RecoverProcessingOutbox(ctx context.Context) (int64, error) {
	q := db.From(tblConnectorOutbox).WhereEq("state", db.TextVal(connectorStateProcessing))
	setter := db.NewSetter().Set("state", db.TextVal(connectorStatePending)).Set("locked_until", db.NullVal())
	n, err := db.ExecUpdate(ctx, s.db.writer(), q, setter)
	return n, wrapErr("connector.recover_processing_outbox", err)
}

func (s *ConnectorService) Withdraw(ctx context.Context, message string) error {
	setter := db.NewSetter().
		Set("state", db.TextVal(connectorStateDropped)).
		Set("error", db.TextVal("withdrawn")).
		Set("locked_until", db.NullVal())
	_, err := db.ExecUpdate(
		ctx, s.db.writer(),
		db.From(tblConnectorOutbox).WhereEq("message_id", db.TextVal(message)).WhereEq("state", db.TextVal(connectorStatePending)),
		setter,
	)
	return wrapErr("connector.withdraw", err)
}

func (s *ConnectorService) WithdrawByPrefix(ctx context.Context, id protocol.ConnectorID, prefix string) (int64, error) {
	if prefix == "" {
		return 0, nil
	}
	exec := s.db.writer()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`UPDATE "connector_outbox" SET "state" = 'dropped', "error" = 'withdrawn', "locked_until" = NULL WHERE "connector" = `).
		Bind(db.TextVal(string(id))).
		SQL(` AND "state" = 'pending' AND "message_id" LIKE `).
		Bind(db.TextVal(db.EscapeLike(prefix) + "%")).
		SQL(` ESCAPE '\'`)
	n, err := rq.Exec(ctx, exec)
	return n, wrapErr("connector.withdraw_by_prefix", err)
}

func (s *ConnectorService) Sent(ctx context.Context, rowSeqs []int64, at int64, ext string) error {
	if len(rowSeqs) == 0 {
		return nil
	}
	setter := db.NewSetter().
		Set("state", db.TextVal(connectorStateSent)).
		Set("sent_at", db.IntVal(at)).
		Set("ext_id", db.OptTextVal(nonemptyPtr(ext))).
		Set("error", db.NullVal()).
		Set("locked_until", db.NullVal())
	_, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblConnectorOutbox).WhereInInts("seq", rowSeqs), setter)
	return wrapErr("connector.sent", err)
}

func (s *ConnectorService) NotSent(ctx context.Context, rowSeqs []int64, errMsg string) error {
	if len(rowSeqs) == 0 {
		return nil
	}
	setter := db.NewSetter().
		Set("state", db.TextVal(connectorStatePending)).
		Set("locked_until", db.NullVal()).
		Set("error", db.OptTextVal(nonemptyPtr(errMsg)))
	_, err := db.ExecUpdate(
		ctx, s.db.writer(),
		db.From(tblConnectorOutbox).
			WhereInInts("seq", rowSeqs).
			WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing}),
		setter,
	)
	return wrapErr("connector.not_sent", err)
}

func (s *ConnectorService) MessageOfExt(ctx context.Context, id protocol.ConnectorID, ext string) (*string, error) {
	rows, err := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereEq("ext_id", db.TextVal(ext)).
		Limit(1).
		QueryRows(ctx, s.db.reader(), "message_id")
	if err != nil {
		return nil, wrapErr("connector.message_of_ext.outbox", err)
	}
	defer rows.Close()
	if rows.Next() {
		var msgID string
		if err := rows.Scan(&msgID); err != nil {
			return nil, wrapErr("connector.message_of_ext.outbox.scan", err)
		}
		return &msgID, nil
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("connector.message_of_ext.outbox.rows", err)
	}

	rows2, err := db.From(tblConnectorInbound).
		WhereEq("connector", db.TextVal(string(id))).
		WhereEq("ext_id", db.TextVal(ext)).
		WhereNotNull("message_id").
		Limit(1).
		QueryRows(ctx, s.db.reader(), "message_id")
	if err != nil {
		return nil, wrapErr("connector.message_of_ext.inbound", err)
	}
	defer rows2.Close()
	if !rows2.Next() {
		return nil, wrapErr("connector.message_of_ext.inbound.rows", rows2.Err())
	}
	var ns sql.NullString
	if err := rows2.Scan(&ns); err != nil {
		return nil, wrapErr("connector.message_of_ext.inbound.scan", err)
	}
	return optStringPtr(ns), nil
}

func (s *ConnectorService) Prune(ctx context.Context, before int64) error {
	if _, err := db.From(tblConnectorInbound).
		WhereEq("delivered", db.BoolVal(true)).
		WhereLt("created_at", db.IntVal(before)).
		Delete(ctx, s.db.writer()); err != nil {
		return wrapErr("connector.prune.inbound", err)
	}
	_, err := db.From(tblConnectorOutbox).
		WhereNot(func(sub *db.Query) {
			sub.WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing})
		}).
		WhereLt("created_at", db.IntVal(before)).
		Delete(ctx, s.db.writer())
	return wrapErr("connector.prune.outbox", err)
}

// DropPendingOutgoing marks undelivered (pending/processing) outbox rows for a connector as dropped.
// When keepLatest <= 0, all pending rows are dropped; otherwise the newest keepLatest rows are preserved.
func (s *ConnectorService) DropPendingOutgoing(ctx context.Context, id protocol.ConnectorID, keepLatest int64, reason string) (int64, error) {
	if reason == "" {
		reason = "cleared"
	}
	setter := db.NewSetter().
		Set("state", db.TextVal(connectorStateDropped)).
		Set("error", db.TextVal(reason)).
		Set("locked_until", db.NullVal())
	if keepLatest <= 0 {
		q := db.From(tblConnectorOutbox).
			WhereEq("connector", db.TextVal(string(id))).
			WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing})
		n, err := db.ExecUpdate(ctx, s.db.writer(), q, setter)
		return n, wrapErr("connector.drop_pending_outgoing", err)
	}
	rows, err := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing}).
		OrderDesc("seq").
		Limit(int(keepLatest)).
		QueryRows(ctx, s.db.reader(), "seq")
	if err != nil {
		return 0, wrapErr("connector.drop_pending_outgoing.select", err)
	}
	defer rows.Close()
	var (
		count     int64
		minKeptSq int64
	)
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			return 0, wrapErr("connector.drop_pending_outgoing.scan", err)
		}
		count++
		minKeptSq = seq
	}
	if err := rows.Err(); err != nil {
		return 0, wrapErr("connector.drop_pending_outgoing.rows", err)
	}
	if count < keepLatest || minKeptSq <= 0 {
		return 0, nil
	}
	q := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing}).
		WhereLt("seq", db.IntVal(minKeptSq))
	n, err := db.ExecUpdate(ctx, s.db.writer(), q, setter)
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
	setter := db.NewSetter().
		Set("state", db.TextVal(connectorStateDropped)).
		Set("error", db.TextVal(reason)).
		Set("locked_until", db.NullVal())
	q := db.From(tblConnectorOutbox).
		WhereEq("connector", db.TextVal(string(id))).
		WhereInStrings("state", []string{connectorStatePending, connectorStateProcessing}).
		WhereLt("created_at", db.IntVal(olderThanMs))
	n, err := db.ExecUpdate(ctx, s.db.writer(), q, setter)
	return n, wrapErr("connector.drop_stale_pending_outgoing", err)
}
