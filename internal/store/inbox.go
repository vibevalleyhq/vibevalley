package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

func newInboxRepo(d *Database) *InboxRepo {
	return &InboxRepo{db: d}
}

func decodeInboxRow(r sqlitegen.Inbox) InboxRow {
	return InboxRow{
		ID:             r.ID,
		IdempotencyKey: r.IdempotencyKey,
		RecipientKind:  InboxRecipientKind(r.RecipientKind),
		RecipientID:    r.RecipientID,
		Kind:           InboxEntryKind(r.Kind),
		SubjectKind:    InboxSubjectKind(r.SubjectKind),
		SubjectID:      r.SubjectID,
		TriggerID:      optStringPtr(r.TriggerID),
		SenderKind:     protocol.ActorKind(r.SenderKind),
		SenderID:       r.SenderID,
		SenderName:     r.SenderName,
		Title:          r.Title,
		Body:           r.Body,
		PayloadJSON:    r.PayloadJson,
		Status:         InboxStatus(r.Status),
		Attempts:       r.Attempts,
		AvailableAt:    r.AvailableAt,
		LockedUntil:    optInt64Ptr(r.LockedUntil),
		Result:         optStringPtr(r.Result),
		CreatedAt:      r.CreatedAt,
		SettledAt:      optInt64Ptr(r.SettledAt),
	}
}

func decodeInboxRows(rows []sqlitegen.Inbox) []InboxRow {
	if len(rows) == 0 {
		return nil
	}
	out := make([]InboxRow, len(rows))
	for i, r := range rows {
		out[i] = decodeInboxRow(r)
	}
	return out
}

func enqueueInboxExec(ctx context.Context, exec db.Executor, item NewInboxItem) (string, error) {
	id := item.ID
	if id == "" {
		id = xid.Prefixed("inb")
	}
	payload := item.PayloadJSON
	if payload == "" {
		payload = "{}"
	}
	avail := item.AvailableAt
	if avail == 0 {
		avail = item.CreatedAt
	}
	senderKind := item.SenderKind
	if senderKind == "" {
		senderKind = protocol.ActorKindSystem
	}
	err := sqliteQ(exec).InboxInsertDoNothing(ctx, sqlitegen.InboxInsertDoNothingParams{
		ID:             id,
		IdempotencyKey: item.IdempotencyKey,
		RecipientKind:  string(item.RecipientKind),
		RecipientID:    item.RecipientID,
		Kind:           string(item.Kind),
		SubjectKind:    string(item.SubjectKind),
		SubjectID:      item.SubjectID,
		TriggerID:      nullString(item.TriggerID),
		SenderKind:     string(senderKind),
		SenderID:       item.SenderID,
		SenderName:     item.SenderName,
		Title:          item.Title,
		Body:           item.Body,
		PayloadJson:    payload,
		AvailableAt:    avail,
		CreatedAt:      item.CreatedAt,
	})
	if err != nil {
		return "", wrapErr("inbox.enqueue", err)
	}
	return id, nil
}

// Enqueue inserts an inbox item idempotently by IdempotencyKey, returning (row, inserted, err).
func (s *InboxRepo) Enqueue(ctx context.Context, item NewInboxItem) (InboxRow, bool, error) {
	var (
		row      InboxRow
		inserted bool
	)
	var mask protocol.SliceMask
	if item.RecipientKind == InboxRecipientUser {
		mask = protocol.SliceMaskInbox
	}
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		wantID, err := enqueueInboxExec(ctx, tx.raw, item)
		if err != nil {
			return err
		}
		got, err := sqliteQ(tx.raw).InboxGetByIdempotencyKey(ctx, item.IdempotencyKey)
		if err != nil {
			return wrapErr("inbox.enqueue.fetch", err)
		}
		row = decodeInboxRow(got)
		inserted = got.ID == wantID
		if inserted && mask != 0 {
			s.db.markTxDirty(tx, mask)
		}
		return nil
	})
	return row, inserted, err
}

// EnqueueInTx inserts an inbox item inside an existing write transaction.
func (s *InboxRepo) EnqueueInTx(ctx context.Context, tx *Tx, item NewInboxItem) (bool, error) {
	wantID, err := enqueueInboxExec(ctx, tx.raw, item)
	if err != nil {
		return false, err
	}
	got, err := sqliteQ(tx.raw).InboxGetByIdempotencyKey(ctx, item.IdempotencyKey)
	if err != nil {
		return false, wrapErr("inbox.enqueue_in_tx.fetch", err)
	}
	inserted := got.ID == wantID
	if inserted && item.RecipientKind == InboxRecipientUser {
		s.db.markTxDirty(tx, protocol.SliceMaskInbox)
	}
	return inserted, nil
}

// ClaimBotLaneBatch atomically locks the head pending row for (botID, subjectKind, subjectID)
// with status='working' (enforcing inbox_one_working_bot_lane) and collects up to limit-1
// additional due pending rows in the same lane for burst coalescing.
func (s *InboxRepo) ClaimBotLaneBatch(ctx context.Context, botID, subjectKind, subjectID string, nowMS, leaseMS int64, limit int) ([]InboxRow, error) {
	if limit <= 0 {
		limit = 16
	}
	if leaseMS < 0 {
		leaseMS = 0
	}
	var batch []InboxRow
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		head, err := q.InboxClaimBotHead(ctx, sqlitegen.InboxClaimBotHeadParams{
			LockedUntil: sql.NullInt64{Int64: nowMS + leaseMS, Valid: true},
			RecipientID: botID,
			SubjectKind: subjectKind,
			SubjectID:   subjectID,
			NowMs:       nowMS,
		})
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return wrapErr("inbox.claim_bot_head", err)
		}
		batch = append(batch, decodeInboxRow(head))
		if limit > 1 {
			extra, err := q.InboxListPendingDueInLane(ctx, sqlitegen.InboxListPendingDueInLaneParams{
				RecipientID: botID,
				SubjectKind: subjectKind,
				SubjectID:   subjectID,
				NowMs:       nowMS,
				LimitN:      int64(limit - 1),
			})
			if err != nil {
				return wrapErr("inbox.list_pending_due_in_lane", err)
			}
			for _, r := range extra {
				batch = append(batch, decodeInboxRow(r))
			}
		}
		return nil
	})
	return batch, err
}

// ListPendingBotLanes returns distinct (botID, subjectKind, subjectID) lanes with due pending items.
func (s *InboxRepo) ListPendingBotLanes(ctx context.Context, nowMS int64) ([]InboxBotLane, error) {
	rows, err := sqliteQ(s.db.reader()).InboxListPendingBotLanes(ctx, nowMS)
	if err != nil {
		return nil, wrapErr("inbox.list_pending_bot_lanes", err)
	}
	out := make([]InboxBotLane, len(rows))
	for i, r := range rows {
		out[i] = InboxBotLane{
			BotID:       r.RecipientID,
			SubjectKind: InboxSubjectKind(r.SubjectKind),
			SubjectID:   r.SubjectID,
		}
	}
	return out, nil
}

// RecoverExpiredBotLeases requeues expired working bot items below maxAttempts and fails those at or above maxAttempts.
func (s *InboxRepo) RecoverExpiredBotLeases(ctx context.Context, nowMS, maxAttempts, retryBackoffMS int64) (requeued, failed int64, err error) {
	err = s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		f, e := q.InboxFailExpiredLeases(ctx, sqlitegen.InboxFailExpiredLeasesParams{
			NowMs:       sql.NullInt64{Int64: nowMS, Valid: true},
			MaxAttempts: maxAttempts,
		})
		if e != nil {
			return wrapErr("inbox.fail_expired_leases", e)
		}
		r, e := q.InboxRecoverExpiredToPending(ctx, sqlitegen.InboxRecoverExpiredToPendingParams{
			NextAvailableAt: nowMS + retryBackoffMS,
			MaxAttempts:     maxAttempts,
			NowMs:           sql.NullInt64{Int64: nowMS, Valid: true},
		})
		if e != nil {
			return wrapErr("inbox.recover_expired_leases", e)
		}
		failed = f
		requeued = r
		return nil
	})
	return requeued, failed, err
}

// SettleBatch transitions pending/working inbox rows to a terminal status.
func (s *InboxRepo) SettleBatch(ctx context.Context, ids []string, status InboxStatus, result *string, nowMS int64) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		n, err := sqliteQ(tx.raw).InboxSettleByIDs(ctx, sqlitegen.InboxSettleByIDsParams{
			Status:    string(status),
			Result:    nullString(result),
			SettledAt: sql.NullInt64{Int64: nowMS, Valid: true},
			Ids:       ids,
		})
		if err != nil {
			return wrapErr("inbox.settle_batch", err)
		}
		if n > 0 {
			s.db.markTxDirty(tx, protocol.SliceMaskInbox)
		}
		return nil
	})
}

// SettleByIdempotencyKey transitions one pending/working row identified by idempotencyKey.
func (s *InboxRepo) SettleByIdempotencyKey(ctx context.Context, key string, status InboxStatus, result *string, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		n, err := sqliteQ(tx.raw).InboxSettleByIdempotencyKey(ctx, sqlitegen.InboxSettleByIdempotencyKeyParams{
			Status:         string(status),
			Result:         nullString(result),
			SettledAt:      sql.NullInt64{Int64: nowMS, Valid: true},
			IdempotencyKey: key,
		})
		if err != nil {
			return wrapErr("inbox.settle_by_key", err)
		}
		if n > 0 {
			s.db.markTxDirty(tx, protocol.SliceMaskInbox)
		}
		return nil
	})
}

// SettleBySubjectAndKinds settles matching pending/working rows for a recipient+subject+kind set.
func (s *InboxRepo) SettleBySubjectAndKinds(ctx context.Context, recipientKind InboxRecipientKind, recipientID string, subjectKind InboxSubjectKind, subjectID string, kinds []InboxEntryKind, status InboxStatus, nowMS int64) error {
	if len(kinds) == 0 {
		return nil
	}
	kindStrs := make([]string, len(kinds))
	for i, k := range kinds {
		kindStrs[i] = string(k)
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		n, err := sqliteQ(tx.raw).InboxSettleBySubjectAndKinds(ctx, sqlitegen.InboxSettleBySubjectAndKindsParams{
			Status:        string(status),
			SettledAt:     sql.NullInt64{Int64: nowMS, Valid: true},
			RecipientKind: string(recipientKind),
			RecipientID:   recipientID,
			SubjectKind:   string(subjectKind),
			SubjectID:     subjectID,
			Kinds:         kindStrs,
		})
		if err != nil {
			return wrapErr("inbox.settle_by_subject_kinds", err)
		}
		if n > 0 && recipientKind == InboxRecipientUser {
			s.db.markTxDirty(tx, protocol.SliceMaskInbox)
		}
		return nil
	})
}

// SettleUserSubjectInTx settles matching pending user inbox rows inside an existing write transaction.
func (s *InboxRepo) SettleUserSubjectInTx(ctx context.Context, tx *Tx, userID string, subjectKind InboxSubjectKind, subjectID string, kinds []InboxEntryKind, status InboxStatus, nowMS int64) error {
	if len(kinds) == 0 {
		return nil
	}
	kindStrs := make([]string, len(kinds))
	for i, k := range kinds {
		kindStrs[i] = string(k)
	}
	n, err := sqliteQ(tx.raw).InboxSettleBySubjectAndKinds(ctx, sqlitegen.InboxSettleBySubjectAndKindsParams{
		Status:        string(status),
		SettledAt:     sql.NullInt64{Int64: nowMS, Valid: true},
		RecipientKind: string(InboxRecipientUser),
		RecipientID:   userID,
		SubjectKind:   string(subjectKind),
		SubjectID:     subjectID,
		Kinds:         kindStrs,
	})
	if err != nil {
		return wrapErr("inbox.settle_user_subject_in_tx", err)
	}
	if n > 0 {
		s.db.markTxDirty(tx, protocol.SliceMaskInbox)
	}
	return nil
}

// RescheduleBotBatch releases working/pending bot rows back to pending at nextAvailableAt.
func (s *InboxRepo) RescheduleBotBatch(ctx context.Context, ids []string, nextAvailableAt int64, lastErr string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		_, err := sqliteQ(tx.raw).InboxRescheduleBotBatch(ctx, sqlitegen.InboxRescheduleBotBatchParams{
			AvailableAt: nextAvailableAt,
			LastError:   nullString(nonemptyPtr(lastErr)),
			Ids:         ids,
		})
		return wrapErr("inbox.reschedule_bot_batch", err)
	})
}

// CancelPendingByTriggerInTx cancels pending inbox items triggered by triggerID atomically inside tx.
func (s *InboxRepo) CancelPendingByTriggerInTx(ctx context.Context, tx *Tx, triggerID string, nowMS int64) error {
	n, err := sqliteQ(tx.raw).InboxCancelPendingByTrigger(ctx, sqlitegen.InboxCancelPendingByTriggerParams{
		SettledAt: sql.NullInt64{Int64: nowMS, Valid: true},
		TriggerID: sql.NullString{String: triggerID, Valid: true},
	})
	if err != nil {
		return wrapErr("inbox.cancel_by_trigger", err)
	}
	if n > 0 {
		s.db.markTxDirty(tx, protocol.SliceMaskInbox)
	}
	return nil
}

// CancelByChannel cancels pending bot inbox items for a channel (or a specific bot in that channel).
func (s *InboxRepo) CancelByChannel(ctx context.Context, channelID, botID string, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		if botID != "" {
			_, err := q.InboxCancelPendingBySubjectAndBot(ctx, sqlitegen.InboxCancelPendingBySubjectAndBotParams{
				SettledAt:   sql.NullInt64{Int64: nowMS, Valid: true},
				RecipientID: botID,
				SubjectKind: string(InboxSubjectChannel),
				SubjectID:   channelID,
			})
			return wrapErr("inbox.cancel_by_channel_bot", err)
		}
		_, err := q.InboxCancelPendingBySubject(ctx, sqlitegen.InboxCancelPendingBySubjectParams{
			SettledAt:   sql.NullInt64{Int64: nowMS, Valid: true},
			SubjectKind: string(InboxSubjectChannel),
			SubjectID:   channelID,
		})
		return wrapErr("inbox.cancel_by_channel", err)
	})
}

// ListActiveForUser returns pending user inbox items ordered newest first.
func (s *InboxRepo) ListActiveForUser(ctx context.Context, userID string, limit int) ([]InboxRow, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := sqliteQ(s.db.reader()).InboxListActiveForUser(ctx, sqlitegen.InboxListActiveForUserParams{
		RecipientID: userID,
		Limit:       int64(limit),
	})
	if err != nil {
		return nil, wrapErr("inbox.list_active_for_user", err)
	}
	return decodeInboxRows(rows), nil
}

// PruneSettledBatch removes terminal inbox rows settled strictly before beforeMS.
func (s *InboxRepo) PruneSettledBatch(ctx context.Context, beforeMS, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	var total int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		ids, err := q.InboxListPrunableSettledIDs(ctx, sqlitegen.InboxListPrunableSettledIDsParams{
			SettledAt: sql.NullInt64{Int64: beforeMS, Valid: true},
			Limit:     limit,
		})
		if err != nil {
			return wrapErr("inbox.prune.select", err)
		}
		for start := 0; start < len(ids); start += defaultInChunkSize {
			chunk := ids[start:min(start+defaultInChunkSize, len(ids))]
			n, err := q.InboxDeleteByIDs(ctx, chunk)
			if err != nil {
				return wrapErr("inbox.prune.delete", err)
			}
			total += n
		}
		return nil
	})
	return total, err
}
