package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
)

// DefaultOutboxLeaseMs is the default crash-recovery lease duration for claimed outbox_item rows (5 minutes).
const DefaultOutboxLeaseMs int64 = 5 * 60 * 1000

// OutboxItem aliases kit/db.OutboxItem for callers using store.
type OutboxItem = db.OutboxItem

// Outbox status constants matching kit/db.
const (
	OutboxStatusPending    = db.OutboxStatusPending
	OutboxStatusProcessing = db.OutboxStatusProcessing
	OutboxStatusDone       = db.OutboxStatusDone
	OutboxStatusFailed     = db.OutboxStatusFailed
)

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

func (s *OutboxRepo) EnqueueAt(ctx context.Context, topic, payloadJSON string, createdAt, availableAt int64) (int64, error) {
	id, err := s.db.outbox.EnqueueAt(ctx, topic, payloadJSON, createdAt, availableAt)
	return id, wrapErr("outbox.enqueue_at", err)
}

func (s *OutboxRepo) EnqueueInTx(ctx context.Context, tx *db.Tx, topic, payloadJSON string, nowMs int64) (int64, error) {
	id, err := s.db.outbox.EnqueueInTx(ctx, tx, topic, payloadJSON, nowMs, nowMs)
	return id, wrapErr("outbox.enqueue_in_tx", err)
}

func (s *OutboxRepo) RecoverProcessing(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.RecoverProcessing(ctx, nowMs)
	return n, wrapErr("outbox.recover_processing", err)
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
	return items, wrapErr("outbox.claim_pending", err)
}

func (s *OutboxRepo) ClaimPendingByTopic(ctx context.Context, topic string, nowMs int64, limit int) ([]OutboxItem, error) {
	lease := DefaultOutboxLeaseMs
	items, err := s.db.outbox.ClaimWithLeaseByTopic(ctx, topic, nowMs, limit, &lease)
	return items, wrapErr("outbox.claim_pending_by_topic", err)
}

func (s *OutboxRepo) NextPendingAt(ctx context.Context) (*int64, error) {
	v, err := s.db.outbox.NextPendingAt(ctx)
	return v, wrapErr("outbox.next_pending_at", err)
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

func (s *OutboxRepo) ListFailed(ctx context.Context, limit int) ([]OutboxItem, error) {
	items, err := s.db.outbox.ListFailed(ctx, limit)
	return items, wrapErr("outbox.list_failed", err)
}

func (s *OutboxRepo) CountFailed(ctx context.Context) (int64, error) {
	n, err := s.db.outbox.CountFailed(ctx)
	return n, wrapErr("outbox.count_failed", err)
}

func (s *OutboxRepo) ReplayFailed(ctx context.Context, id, nowMs int64) (bool, error) {
	ok, err := s.db.outbox.ReplayFailed(ctx, id, nowMs)
	return ok, wrapErr("outbox.replay_failed", err)
}

func (s *OutboxRepo) ReplayAllFailed(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.ReplayAllFailed(ctx, nowMs)
	return n, wrapErr("outbox.replay_all_failed", err)
}

func (s *OutboxRepo) PruneDoneBatch(ctx context.Context, beforeMs int64, limit int) (int64, error) {
	n, err := s.db.outbox.PruneDoneBatch(ctx, beforeMs, limit)
	return n, wrapErr("outbox.prune_done_batch", err)
}

func (s *OutboxRepo) List(ctx context.Context) ([]OutboxItem, error) {
	items, err := s.db.outbox.ListAll(ctx)
	return items, wrapErr("outbox.list", err)
}
