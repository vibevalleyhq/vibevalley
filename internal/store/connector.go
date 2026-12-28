package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func newConnectorRepo(d *Database) *ConnectorRepo {
	return &ConnectorRepo{db: d}
}

func connectorTopic(id protocol.ConnectorID) string {
	return "connector." + string(id)
}

type connectorOutboxPayload struct {
	Connector string  `json:"connector"`
	MessageID string  `json:"messageId"`
	Body      string  `json:"body"`
	Meta      *string `json:"meta,omitempty"`
}

func encodeConnectorPayload(cid, messageID, body string, meta *string) (string, error) {
	return db.EncodeJSON(connectorOutboxPayload{
		Connector: cid,
		MessageID: messageID,
		Body:      body,
		Meta:      meta,
	})
}

func decodeConnectorPayload(raw string) connectorOutboxPayload {
	var p connectorOutboxPayload
	_ = json.Unmarshal([]byte(raw), &p)
	return p
}

func forgetConnectorImpl(ctx context.Context, exec db.Executor, id protocol.ConnectorID, retired string, nowMS int64) error {
	cid := string(id)
	q := sqliteQ(exec)
	if err := q.ConnectorDeleteInboundByConnector(ctx, cid); err != nil {
		return wrapErr("connector.forget.inbound", err)
	}
	_, err := q.OutboxFailActiveByTopic(ctx, sqlitegen.OutboxFailActiveByTopicParams{
		LastError: sql.NullString{String: retired, Valid: true},
		SettledAt: sql.NullInt64{Int64: nowMS, Valid: true},
		Topic:     connectorTopic(id),
	})
	return wrapErr("connector.forget.outbox", err)
}

func (s *ConnectorRepo) Account(ctx context.Context, id protocol.ConnectorID) (*ConnectorAccountRow, error) {
	row, err := sqliteQ(s.db.reader()).ConnectorGetAccount(ctx, string(id))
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
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *Tx) error {
		arg := sqlitegen.ConnectorUpsertAccountParams{
			Connector:   string(id),
			Secrets:     secrets,
			UserID:      nullString(nonemptyPtr(user)),
			PairCode:    nullString(pairCode),
			ConnectedAt: at,
		}
		if err := sqliteQ(tx.raw).ConnectorUpsertAccount(ctx, arg); err != nil {
			return wrapErr("connector.connect.upsert", err)
		}
		return forgetConnectorImpl(ctx, tx.raw, id, retired, at)
	})
}

func (s *ConnectorRepo) Disconnect(ctx context.Context, id protocol.ConnectorID, retired string) error {
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *Tx) error {
		if err := sqliteQ(tx.raw).ConnectorDeleteAccount(ctx, string(id)); err != nil {
			return wrapErr("connector.disconnect.delete", err)
		}
		return forgetConnectorImpl(ctx, tx.raw, id, retired, 0)
	})
}

func (s *ConnectorRepo) Pause(ctx context.Context, id protocol.ConnectorID, until *int64) error {
	arg := sqlitegen.ConnectorSetPausedUntilParams{PausedUntil: nullInt64(until), Connector: string(id)}
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *Tx) error {
		return wrapErr("connector.pause", sqliteQ(tx.raw).ConnectorSetPausedUntil(ctx, arg))
	})
}

func (s *ConnectorRepo) Replied(ctx context.Context, id protocol.ConnectorID, reply string, at int64) error {
	arg := sqlitegen.ConnectorMarkRepliedParams{
		ReplyContext: nullString(nonemptyPtr(reply)),
		LastInbound:  sql.NullInt64{Int64: at, Valid: true},
		Connector:    string(id),
	}
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *Tx) error {
		return wrapErr("connector.replied", sqliteQ(tx.raw).ConnectorMarkReplied(ctx, arg))
	})
}

func (s *ConnectorRepo) SetChannel(ctx context.Context, id protocol.ConnectorID, channel *string) error {
	arg := sqlitegen.ConnectorSetChannelParams{ChannelID: nullString(channel), Connector: string(id)}
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *Tx) error {
		return wrapErr("connector.set_channel", sqliteQ(tx.raw).ConnectorSetChannel(ctx, arg))
	})
}

// Accept stores a batch of inbound messages and advances cursor atomically only if the account still exists.
func (s *ConnectorRepo) Accept(ctx context.Context, id protocol.ConnectorID, messages []ConnectorInboundRow, cursor string, at int64) (bool, error) {
	var accepted bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		cid := string(id)
		cnt, err := sqliteQ(tx.raw).ConnectorAccountExists(ctx, cid)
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
			if err := sqliteQ(tx.raw).ConnectorInsertInboundIgnore(ctx, arg); err != nil {
				return wrapErr("connector.accept.insert", err)
			}
		}
		if cursor != "" {
			arg := sqlitegen.ConnectorSetCursorParams{Cursor: cursor, Connector: cid}
			if err := sqliteQ(tx.raw).ConnectorSetCursor(ctx, arg); err != nil {
				return wrapErr("connector.accept.cursor", err)
			}
		}
		accepted = true
		return nil
	})
	return accepted, err
}

func (s *ConnectorRepo) PendingInbound(ctx context.Context, id protocol.ConnectorID) ([]ConnectorInboundRow, error) {
	rows, err := sqliteQ(s.db.reader()).ConnectorListPendingInbound(ctx, string(id))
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
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		return wrapErr("connector.delivered", sqliteQ(tx.raw).ConnectorMarkInboundDelivered(ctx, arg))
	})
}

func (s *ConnectorRepo) enqueueOutgoing(ctx context.Context, id protocol.ConnectorID, message string, pieces []string, meta *string, at, availableAt int64, onlyIfAbsent bool) (bool, error) {
	if len(pieces) == 0 {
		return false, nil
	}
	cid := string(id)
	topic := connectorTopic(id)
	keyPrefix := fmt.Sprintf("connector:%s:%s:", cid, message)
	var enqueued bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		if onlyIfAbsent {
			cnt, err := q.OutboxCountActiveByTopicKeyPrefix(ctx, sqlitegen.OutboxCountActiveByTopicKeyPrefixParams{
				Topic:          topic,
				IdempotencyKey: keyPrefix + "%",
			})
			if err != nil {
				return wrapErr("connector.enqueue.exists", err)
			}
			if cnt > 0 {
				return nil
			}
		}
		for i, piece := range pieces {
			payloadJSON, err := encodeConnectorPayload(cid, message, piece, meta)
			if err != nil {
				return wrapErr("connector.enqueue.encode", err)
			}
			key := fmt.Sprintf("%s%d", keyPrefix, i)
			if !onlyIfAbsent {
				key = fmt.Sprintf("%s%s:%d", keyPrefix, xid.Prefixed("p"), i)
			}
			if _, err := enqueueOutboxExec(ctx, tx.raw, topic, key, payloadJSON, availableAt, at); err != nil {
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

func mapOutboxRowsToConnector(rows []sqlitegen.Outbox) []ConnectorOutgoingRow {
	if len(rows) == 0 {
		return nil
	}
	out := make([]ConnectorOutgoingRow, 0, len(rows))
	for _, r := range rows {
		p := decodeConnectorPayload(r.PayloadJson)
		out = append(out, ConnectorOutgoingRow{
			ID:      r.ID,
			Message: p.MessageID,
			Body:    p.Body,
			Meta:    p.Meta,
		})
	}
	return out
}

func (s *ConnectorRepo) PendingOutgoing(ctx context.Context, id protocol.ConnectorID) ([]ConnectorOutgoingRow, error) {
	rows, err := sqliteQ(s.db.reader()).OutboxListDueByTopic(ctx, sqlitegen.OutboxListDueByTopicParams{
		Topic:       connectorTopic(id),
		AvailableAt: math.MaxInt64,
		Limit:       1000,
	})
	if err != nil {
		return nil, wrapErr("connector.pending_outgoing", err)
	}
	return mapOutboxRowsToConnector(rows), nil
}

func (s *ConnectorRepo) PendingOutgoingDue(ctx context.Context, id protocol.ConnectorID, nowMs int64) ([]ConnectorOutgoingRow, error) {
	rows, err := sqliteQ(s.db.reader()).OutboxListDueByTopic(ctx, sqlitegen.OutboxListDueByTopicParams{
		Topic:       connectorTopic(id),
		AvailableAt: nowMs,
		Limit:       500,
	})
	if err != nil {
		return nil, wrapErr("connector.pending_outgoing_due", err)
	}
	return mapOutboxRowsToConnector(rows), nil
}

func (s *ConnectorRepo) NextPendingOutgoingAt(ctx context.Context, id protocol.ConnectorID) (*int64, error) {
	v, err := sqliteQ(s.db.reader()).OutboxNextPendingAtByTopic(ctx, connectorTopic(id))
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("connector.next_pending_outgoing_at", err)
	}
	return &v, nil
}

func (s *ConnectorRepo) CountPending(ctx context.Context, id protocol.ConnectorID) (int64, error) {
	n, err := sqliteQ(s.db.reader()).OutboxCountPendingByTopic(ctx, connectorTopic(id))
	return n, wrapErr("connector.count_pending", err)
}

func (s *ConnectorRepo) ClaimOutgoing(ctx context.Context, rowIDs []string, at, leaseMs int64) (bool, error) {
	if len(rowIDs) == 0 {
		return false, nil
	}
	if leaseMs < 0 {
		leaseMs = 0
	}
	lockedUntil := at + leaseMs
	if at > math.MaxInt64-leaseMs {
		lockedUntil = math.MaxInt64
	}
	var claimed bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		n, err := sqliteQ(tx.raw).OutboxClaimByIDs(ctx, sqlitegen.OutboxClaimByIDsParams{
			LockedUntil: sql.NullInt64{Int64: lockedUntil, Valid: true},
			Ids:         rowIDs,
			NowMs:       sql.NullInt64{Int64: at, Valid: true},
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
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		cnt, err := sqliteQ(tx.raw).OutboxReclaimExpiredLeases(ctx, sql.NullInt64{Int64: at, Valid: true})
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
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		cnt, err := sqliteQ(tx.raw).OutboxRecoverAllProcessing(ctx)
		if err != nil {
			return wrapErr("connector.recover_processing_outbox", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *ConnectorRepo) Sent(ctx context.Context, rowIDs []string, at int64, ext string) error {
	if len(rowIDs) == 0 {
		return nil
	}
	return s.db.WriteTx(ctx, connectorDirtyMask, connectorDirtyStamps, func(tx *Tx) error {
		err := sqliteQ(tx.raw).OutboxCompleteByIDs(ctx, sqlitegen.OutboxCompleteByIDsParams{
			ExtID:     nullString(nonemptyPtr(ext)),
			SettledAt: sql.NullInt64{Int64: at, Valid: true},
			Ids:       rowIDs,
		})
		return wrapErr("connector.sent", err)
	})
}

func (s *ConnectorRepo) NotSent(ctx context.Context, rowIDs []string, errMsg string) error {
	if len(rowIDs) == 0 {
		return nil
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		err := sqliteQ(tx.raw).OutboxRescheduleByIDs(ctx, sqlitegen.OutboxRescheduleByIDsParams{
			LastError: nullString(nonemptyPtr(errMsg)),
			Ids:       rowIDs,
		})
		return wrapErr("connector.not_sent", err)
	})
}

func (s *ConnectorRepo) MessageOfExt(ctx context.Context, id protocol.ConnectorID, ext string) (*string, error) {
	exec := s.db.reader()
	payloadRaw, err := sqliteQ(exec).OutboxFindByExtID(ctx, sqlitegen.OutboxFindByExtIDParams{
		Topic: connectorTopic(id),
		ExtID: sql.NullString{String: ext, Valid: true},
	})
	if err == nil {
		p := decodeConnectorPayload(payloadRaw)
		if p.MessageID != "" {
			return &p.MessageID, nil
		}
	} else if !db.IsNotFound(err) {
		return nil, wrapErr("connector.message_of_ext.outbox", err)
	}

	ns, err := sqliteQ(exec).ConnectorFindInboundMessageByExt(ctx, sqlitegen.ConnectorFindInboundMessageByExtParams{
		Connector: string(id),
		ExtID:     ext,
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("connector.message_of_ext.inbound", err)
	}
	return optStringPtr(ns), nil
}

func (s *ConnectorRepo) Prune(ctx context.Context, before int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		if err := q.ConnectorPruneInbound(ctx, before); err != nil {
			return wrapErr("connector.prune.inbound", err)
		}
		ids, err := q.OutboxListPrunableSettledIDs(ctx, sqlitegen.OutboxListPrunableSettledIDsParams{
			SettledAt: sql.NullInt64{Int64: before, Valid: true},
			Limit:     500,
		})
		if err != nil {
			return wrapErr("connector.prune.outbox_select", err)
		}
		if len(ids) > 0 {
			if _, err := q.OutboxDeleteByIDs(ctx, ids); err != nil {
				return wrapErr("connector.prune.outbox_delete", err)
			}
		}
		return nil
	})
}

// DropPendingOutgoing marks undelivered (pending/processing) outbox rows for a connector as failed.
// When keepLatest <= 0, all pending rows are dropped; otherwise the newest keepLatest rows are preserved.
func (s *ConnectorRepo) DropPendingOutgoing(ctx context.Context, id protocol.ConnectorID, keepLatest int64, reason string) (int64, error) {
	if reason == "" {
		reason = "cleared"
	}
	topic := connectorTopic(id)
	errNS := sql.NullString{String: reason, Valid: true}
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		if keepLatest <= 0 {
			cnt, err := q.OutboxFailActiveByTopic(ctx, sqlitegen.OutboxFailActiveByTopicParams{
				LastError: errNS,
				SettledAt: sql.NullInt64{Int64: 0, Valid: true},
				Topic:     topic,
			})
			if err != nil {
				return wrapErr("connector.drop_pending_outgoing", err)
			}
			n = cnt
		} else {
			latest, err := q.OutboxListLatestActiveIDsByTopic(ctx, sqlitegen.OutboxListLatestActiveIDsByTopicParams{
				Topic: topic,
				Limit: keepLatest,
			})
			if err != nil {
				return wrapErr("connector.drop_pending_outgoing.select", err)
			}
			if int64(len(latest)) < keepLatest || len(latest) == 0 {
				return nil
			}
			keepSet := make(map[string]struct{}, len(latest))
			for _, row := range latest {
				keepSet[row.ID] = struct{}{}
			}
			all, err := q.OutboxListActiveIDsOlderThan(ctx, sqlitegen.OutboxListActiveIDsOlderThanParams{
				Topic:     topic,
				CreatedAt: math.MaxInt64,
			})
			if err != nil {
				return wrapErr("connector.drop_pending_outgoing.list", err)
			}
			var dropIDs []string
			for _, oid := range all {
				if _, keep := keepSet[oid]; !keep {
					dropIDs = append(dropIDs, oid)
				}
			}
			if len(dropIDs) == 0 {
				return nil
			}
			cnt, err := q.OutboxFailByIDs(ctx, sqlitegen.OutboxFailByIDsParams{
				LastError: errNS,
				SettledAt: sql.NullInt64{Int64: 0, Valid: true},
				Ids:       dropIDs,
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

// DropStalePendingOutgoing marks pending/processing outbox rows older than olderThanMs as failed.
func (s *ConnectorRepo) DropStalePendingOutgoing(ctx context.Context, id protocol.ConnectorID, olderThanMs int64, reason string) (int64, error) {
	if olderThanMs <= 0 {
		return 0, nil
	}
	if reason == "" {
		reason = "expired"
	}
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		ids, err := q.OutboxListActiveIDsOlderThan(ctx, sqlitegen.OutboxListActiveIDsOlderThanParams{
			Topic:     connectorTopic(id),
			CreatedAt: olderThanMs,
		})
		if err != nil {
			return wrapErr("connector.drop_stale_pending_outgoing.select", err)
		}
		if len(ids) == 0 {
			return nil
		}
		cnt, err := q.OutboxFailByIDs(ctx, sqlitegen.OutboxFailByIDsParams{
			LastError: sql.NullString{String: reason, Valid: true},
			SettledAt: sql.NullInt64{Int64: olderThanMs, Valid: true},
			Ids:       ids,
		})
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
