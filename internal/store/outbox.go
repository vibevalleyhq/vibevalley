package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
)

// DefaultOutboxLeaseMs is the default crash-recovery lease duration for claimed outbox_item rows (5 minutes).
const DefaultOutboxLeaseMs int64 = 5 * 60 * 1000

// OutboxItem represents a single persisted row in outbox_item.
type OutboxItem struct {
	ID          int64
	Topic       string
	PayloadJSON string
	Status      string
	Attempts    int64
	AvailableAt int64
	CreatedAt   int64
	LastError   *string
	LockedUntil *int64
}

func outboxItemsFromDB(rows []db.OutboxItem) []OutboxItem {
	if len(rows) == 0 {
		return nil
	}
	out := make([]OutboxItem, len(rows))
	for i, r := range rows {
		out[i] = OutboxItem{
			ID:          r.ID,
			Topic:       r.Topic,
			PayloadJSON: r.PayloadJSON,
			Status:      r.Status,
			Attempts:    r.Attempts,
			AvailableAt: r.AvailableAt,
			CreatedAt:   r.CreatedAt,
			LastError:   r.LastError,
			LockedUntil: r.LockedUntil,
		}
	}
	return out
}

// OutboxRepo provides dual-backend persistence for transactional outbox rows (`outbox_item`).
type OutboxRepo struct {
	db *Database
}

func newOutboxRepo(d *Database) *OutboxRepo {
	return &OutboxRepo{db: d}
}

func (s *OutboxRepo) Enqueue(ctx context.Context, topic, payloadJSON string, nowMs int64) (int64, error) {
	id, err := s.db.outbox.EnqueueAt(ctx, topic, payloadJSON, nowMs, nowMs)
	return id, wrapErr("outbox.enqueue", err)
}

func (s *OutboxRepo) RecoverProcessingByTopic(ctx context.Context, topic string, nowMs int64) (int64, error) {
	n, err := s.db.outbox.RecoverProcessingByTopic(ctx, topic, nowMs)
	return n, wrapErr("outbox.recover_processing_by_topic", err)
}

func (s *OutboxRepo) ReclaimExpiredLeases(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.ReclaimExpiredLeases(ctx, nowMs)
	return n, wrapErr("outbox.reclaim_expired_leases", err)
}

func (s *OutboxRepo) ClaimPending(ctx context.Context, nowMs int64, limit int) ([]OutboxItem, error) {
	lease := DefaultOutboxLeaseMs
	items, err := s.db.outbox.ClaimWithLease(ctx, nowMs, limit, &lease)
	return outboxItemsFromDB(items), wrapErr("outbox.claim_pending", err)
}

func (s *OutboxRepo) ClaimPendingByTopic(ctx context.Context, topic string, nowMs int64, limit int) ([]OutboxItem, error) {
	lease := DefaultOutboxLeaseMs
	items, err := s.db.outbox.ClaimWithLeaseByTopic(ctx, topic, nowMs, limit, &lease)
	return outboxItemsFromDB(items), wrapErr("outbox.claim_pending_by_topic", err)
}

func (s *OutboxRepo) Complete(ctx context.Context, id int64) error {
	return wrapErr("outbox.complete", s.db.outbox.Complete(ctx, id))
}

func (s *OutboxRepo) Reschedule(ctx context.Context, id, availableAt int64, errMsg string) error {
	return wrapErr("outbox.reschedule", s.db.outbox.Reschedule(ctx, id, availableAt, errMsg))
}

func (s *OutboxRepo) Fail(ctx context.Context, id int64, errMsg string) error {
	return wrapErr("outbox.fail", s.db.outbox.Fail(ctx, id, errMsg))
}

func (s *OutboxRepo) PruneDoneBatch(ctx context.Context, beforeMs int64, limit int) (int64, error) {
	n, err := s.db.outbox.PruneDoneBatch(ctx, beforeMs, limit)
	return n, wrapErr("outbox.prune_done_batch", err)
}

func (s *OutboxRepo) List(ctx context.Context) ([]OutboxItem, error) {
	items, err := s.db.outbox.ListAll(ctx)
	return outboxItemsFromDB(items), wrapErr("outbox.list", err)
}
