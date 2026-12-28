package store

import (
	"context"
	"database/sql"
	"math"

	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

// defaultOutboxLeaseMs is the default crash-recovery lease duration for claimed outbox rows (5 minutes).
const defaultOutboxLeaseMs int64 = 5 * 60 * 1000

func decodeOutboxRow(r sqlitegen.Outbox) OutboxItem {
	return OutboxItem{
		ID:             r.ID,
		Topic:          r.Topic,
		IdempotencyKey: r.IdempotencyKey,
		PayloadJSON:    r.PayloadJson,
		ExtID:          optStringPtr(r.ExtID),
		Status:         r.Status,
		Attempts:       r.Attempts,
		AvailableAt:    r.AvailableAt,
		LockedUntil:    optInt64Ptr(r.LockedUntil),
		LastError:      optStringPtr(r.LastError),
		CreatedAt:      r.CreatedAt,
		SettledAt:      optInt64Ptr(r.SettledAt),
	}
}

func decodeOutboxRows(rows []sqlitegen.Outbox) []OutboxItem {
	if len(rows) == 0 {
		return nil
	}
	out := make([]OutboxItem, len(rows))
	for i, r := range rows {
		out[i] = decodeOutboxRow(r)
	}
	return out
}

func newOutboxRepo(d *Database) *OutboxRepo {
	return &OutboxRepo{db: d}
}

func enqueueOutboxExec(ctx context.Context, exec db.Executor, topic, idempotencyKey, payloadJSON string, availableAt, nowMS int64) (string, error) {
	id := xid.Prefixed("ob")
	if idempotencyKey == "" {
		idempotencyKey = id
	}
	if availableAt == 0 {
		availableAt = nowMS
	}
	err := sqliteQ(exec).OutboxInsertDoNothing(ctx, sqlitegen.OutboxInsertDoNothingParams{
		ID:             id,
		Topic:          topic,
		IdempotencyKey: idempotencyKey,
		PayloadJson:    payloadJSON,
		AvailableAt:    availableAt,
		CreatedAt:      nowMS,
	})
	if err != nil {
		return "", wrapErr("outbox.enqueue", err)
	}
	return id, nil
}

// Enqueue inserts an outbox row idempotently by idempotencyKey.
func (s *OutboxRepo) Enqueue(ctx context.Context, topic, idempotencyKey, payloadJSON string, availableAt, nowMS int64) (OutboxItem, bool, error) {
	var (
		item     OutboxItem
		inserted bool
	)
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		wantID, err := enqueueOutboxExec(ctx, tx.raw, topic, idempotencyKey, payloadJSON, availableAt, nowMS)
		if err != nil {
			return err
		}
		got, err := sqliteQ(tx.raw).OutboxGetByIdempotencyKey(ctx, idempotencyKey)
		if err != nil {
			return wrapErr("outbox.enqueue.fetch", err)
		}
		item = decodeOutboxRow(got)
		inserted = got.ID == wantID
		return nil
	})
	return item, inserted, err
}

// EnqueueInTx inserts an outbox row inside an existing write transaction.
func (s *OutboxRepo) EnqueueInTx(ctx context.Context, tx *Tx, topic, idempotencyKey, payloadJSON string, availableAt, nowMS int64) (bool, error) {
	wantID, err := enqueueOutboxExec(ctx, tx.raw, topic, idempotencyKey, payloadJSON, availableAt, nowMS)
	if err != nil {
		return false, err
	}
	got, err := sqliteQ(tx.raw).OutboxGetByIdempotencyKey(ctx, idempotencyKey)
	if err != nil {
		return false, wrapErr("outbox.enqueue_in_tx.fetch", err)
	}
	return got.ID == wantID, nil
}

func (s *OutboxRepo) RecoverProcessingByTopic(ctx context.Context, topic string) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		cnt, err := sqliteQ(tx.raw).OutboxRecoverProcessingByTopic(ctx, topic)
		n = cnt
		return wrapErr("outbox.recover_processing_by_topic", err)
	})
	return n, err
}

func (s *OutboxRepo) ReclaimExpiredLeases(ctx context.Context, nowMS int64) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		cnt, err := sqliteQ(tx.raw).OutboxReclaimExpiredLeases(ctx, sql.NullInt64{Int64: nowMS, Valid: true})
		n = cnt
		return wrapErr("outbox.reclaim_expired_leases", err)
	})
	return n, err
}

func claimOutboxRows(ctx context.Context, s *OutboxRepo, due []sqlitegen.Outbox, nowMS int64) ([]OutboxItem, error) {
	if len(due) == 0 {
		return nil, nil
	}
	ids := make([]string, len(due))
	for i, r := range due {
		ids[i] = r.ID
	}
	lockedUntil := nowMS + defaultOutboxLeaseMs
	if nowMS > math.MaxInt64-defaultOutboxLeaseMs {
		lockedUntil = math.MaxInt64
	}
	var claimed []OutboxItem
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		n, err := sqliteQ(tx.raw).OutboxClaimByIDs(ctx, sqlitegen.OutboxClaimByIDsParams{
			LockedUntil: sql.NullInt64{Int64: lockedUntil, Valid: true},
			Ids:         ids,
			NowMs:       sql.NullInt64{Int64: nowMS, Valid: true},
		})
		if err != nil {
			return wrapErr("outbox.claim", err)
		}
		if n == 0 {
			return nil
		}
		claimed = make([]OutboxItem, len(due))
		for i, r := range due {
			it := decodeOutboxRow(r)
			it.Status = "processing"
			it.Attempts++
			it.LockedUntil = &lockedUntil
			claimed[i] = it
		}
		return nil
	})
	return claimed, err
}

func (s *OutboxRepo) ClaimPending(ctx context.Context, nowMS int64, limit int) ([]OutboxItem, error) {
	if limit <= 0 {
		limit = 32
	}
	due, err := sqliteQ(s.db.reader()).OutboxListDue(ctx, sqlitegen.OutboxListDueParams{
		AvailableAt: nowMS,
		Limit:       int64(limit),
	})
	if err != nil {
		return nil, wrapErr("outbox.claim_pending", err)
	}
	return claimOutboxRows(ctx, s, due, nowMS)
}

func (s *OutboxRepo) ClaimPendingByTopic(ctx context.Context, topic string, nowMS int64, limit int) ([]OutboxItem, error) {
	if limit <= 0 {
		limit = 32
	}
	due, err := sqliteQ(s.db.reader()).OutboxListDueByTopic(ctx, sqlitegen.OutboxListDueByTopicParams{
		Topic:       topic,
		AvailableAt: nowMS,
		Limit:       int64(limit),
	})
	if err != nil {
		return nil, wrapErr("outbox.claim_pending_by_topic", err)
	}
	return claimOutboxRows(ctx, s, due, nowMS)
}

func (s *OutboxRepo) Complete(ctx context.Context, id string, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		return wrapErr("outbox.complete", sqliteQ(tx.raw).OutboxComplete(ctx, sqlitegen.OutboxCompleteParams{
			SettledAt: sql.NullInt64{Int64: nowMS, Valid: true},
			ID:        id,
		}))
	})
}

func (s *OutboxRepo) CompleteWithExtID(ctx context.Context, id, extID string, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		return wrapErr("outbox.complete_ext", sqliteQ(tx.raw).OutboxComplete(ctx, sqlitegen.OutboxCompleteParams{
			ExtID:     nullString(nonemptyPtr(extID)),
			SettledAt: sql.NullInt64{Int64: nowMS, Valid: true},
			ID:        id,
		}))
	})
}

func (s *OutboxRepo) Reschedule(ctx context.Context, id string, availableAt int64, errMsg string) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		return wrapErr("outbox.reschedule", sqliteQ(tx.raw).OutboxReschedule(ctx, sqlitegen.OutboxRescheduleParams{
			AvailableAt: availableAt,
			LastError:   nullString(nonemptyPtr(errMsg)),
			ID:          id,
		}))
	})
}

func (s *OutboxRepo) Fail(ctx context.Context, id, errMsg string, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		return wrapErr("outbox.fail", sqliteQ(tx.raw).OutboxFail(ctx, sqlitegen.OutboxFailParams{
			LastError: nullString(nonemptyPtr(errMsg)),
			SettledAt: sql.NullInt64{Int64: nowMS, Valid: true},
			ID:        id,
		}))
	})
}

func (s *OutboxRepo) PruneSettledBatch(ctx context.Context, beforeMS, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	var total int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		ids, err := q.OutboxListPrunableSettledIDs(ctx, sqlitegen.OutboxListPrunableSettledIDsParams{
			SettledAt: sql.NullInt64{Int64: beforeMS, Valid: true},
			Limit:     limit,
		})
		if err != nil {
			return wrapErr("outbox.prune.select", err)
		}
		for start := 0; start < len(ids); start += defaultInChunkSize {
			chunk := ids[start:min(start+defaultInChunkSize, len(ids))]
			n, err := q.OutboxDeleteByIDs(ctx, chunk)
			if err != nil {
				return wrapErr("outbox.prune.delete", err)
			}
			total += n
		}
		return nil
	})
	return total, err
}

func (s *OutboxRepo) CountPendingByTopic(ctx context.Context, topic string) (int64, error) {
	n, err := sqliteQ(s.db.reader()).OutboxCountPendingByTopic(ctx, topic)
	return n, wrapErr("outbox.count_pending_by_topic", err)
}

func (s *OutboxRepo) List(ctx context.Context) ([]OutboxItem, error) {
	rows, err := sqliteQ(s.db.reader()).OutboxListAll(ctx)
	if err != nil {
		return nil, wrapErr("outbox.list", err)
	}
	return decodeOutboxRows(rows), nil
}
