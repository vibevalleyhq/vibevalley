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

// OutboxService provides dual-backend persistence for transactional outbox rows (`outbox_item`).
type OutboxService struct {
	db *Database
}

func newOutboxService(d *Database) *OutboxService {
	return &OutboxService{db: d}
}

func (s *OutboxService) Enqueue(ctx context.Context, topic, payloadJSON string, nowMs int64) (int64, error) {
	id, err := s.db.outbox.EnqueueAt(ctx, topic, payloadJSON, nowMs, nowMs)
	return id, wrapErr("outbox.enqueue", err)
}

func (s *OutboxService) EnqueueAt(ctx context.Context, topic, payloadJSON string, createdAt, availableAt int64) (int64, error) {
	id, err := s.db.outbox.EnqueueAt(ctx, topic, payloadJSON, createdAt, availableAt)
	return id, wrapErr("outbox.enqueue_at", err)
}

func (s *OutboxService) EnqueueInTx(ctx context.Context, tx *db.Tx, topic, payloadJSON string, nowMs int64) (int64, error) {
	id, err := s.db.outbox.EnqueueInTx(ctx, tx, topic, payloadJSON, nowMs, nowMs)
	return id, wrapErr("outbox.enqueue_in_tx", err)
}

func (s *OutboxService) RecoverProcessing(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.RecoverProcessing(ctx, nowMs)
	return n, wrapErr("outbox.recover_processing", err)
}

func (s *OutboxService) RecoverProcessingByTopic(ctx context.Context, topic string, nowMs int64) (int64, error) {
	n, err := s.db.outbox.RecoverProcessingByTopic(ctx, topic, nowMs)
	return n, wrapErr("outbox.recover_processing_by_topic", err)
}

func (s *OutboxService) ReclaimExpiredLeases(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.ReclaimExpiredLeases(ctx, nowMs)
	return n, wrapErr("outbox.reclaim_expired_leases", err)
}

func (s *OutboxService) ClaimPending(ctx context.Context, nowMs int64, limit int) ([]OutboxItem, error) {
	lease := DefaultOutboxLeaseMs
	items, err := s.db.outbox.ClaimWithLease(ctx, nowMs, limit, &lease)
	return items, wrapErr("outbox.claim_pending", err)
}

func (s *OutboxService) ClaimPendingByTopic(ctx context.Context, topic string, nowMs int64, limit int) ([]OutboxItem, error) {
	lease := DefaultOutboxLeaseMs
	items, err := s.db.outbox.ClaimWithLeaseByTopic(ctx, topic, nowMs, limit, &lease)
	return items, wrapErr("outbox.claim_pending_by_topic", err)
}

func (s *OutboxService) NextPendingAt(ctx context.Context) (*int64, error) {
	v, err := s.db.outbox.NextPendingAt(ctx)
	return v, wrapErr("outbox.next_pending_at", err)
}

func (s *OutboxService) Complete(ctx context.Context, id int64) error {
	return wrapErr("outbox.complete", s.db.outbox.Complete(ctx, id))
}

func (s *OutboxService) Reschedule(ctx context.Context, id, availableAt int64, errMsg string) error {
	return wrapErr("outbox.reschedule", s.db.outbox.Reschedule(ctx, id, availableAt, errMsg))
}

func (s *OutboxService) Fail(ctx context.Context, id int64, errMsg string) error {
	return wrapErr("outbox.fail", s.db.outbox.Fail(ctx, id, errMsg))
}

func (s *OutboxService) ListFailed(ctx context.Context, limit int) ([]OutboxItem, error) {
	items, err := s.db.outbox.ListFailed(ctx, limit)
	return items, wrapErr("outbox.list_failed", err)
}

func (s *OutboxService) CountFailed(ctx context.Context) (int64, error) {
	n, err := s.db.outbox.CountFailed(ctx)
	return n, wrapErr("outbox.count_failed", err)
}

func (s *OutboxService) ReplayFailed(ctx context.Context, id, nowMs int64) (bool, error) {
	ok, err := s.db.outbox.ReplayFailed(ctx, id, nowMs)
	return ok, wrapErr("outbox.replay_failed", err)
}

func (s *OutboxService) ReplayAllFailed(ctx context.Context, nowMs int64) (int64, error) {
	n, err := s.db.outbox.ReplayAllFailed(ctx, nowMs)
	return n, wrapErr("outbox.replay_all_failed", err)
}

func (s *OutboxService) PruneDoneBatch(ctx context.Context, beforeMs int64, limit int) (int64, error) {
	n, err := s.db.outbox.PruneDoneBatch(ctx, beforeMs, limit)
	return n, wrapErr("outbox.prune_done_batch", err)
}

func (s *OutboxService) List(ctx context.Context) ([]OutboxItem, error) {
	items, err := s.db.outbox.ListAll(ctx)
	return items, wrapErr("outbox.list", err)
}
