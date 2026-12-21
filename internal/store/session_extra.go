package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

func extraImpl(ctx context.Context, exec db.Executor, sessionID string) (*SessionExtra, error) {
	var (
		agentSess, run sql.NullString
		err            error
	)
	row, e := sqliteQ(exec).SessionGetExtra(ctx, sessionID)
	agentSess, run, err = row.AgentSession, row.Run, e
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.extra", err)
	}
	if !agentSess.Valid && !run.Valid {
		return &SessionExtra{}, nil
	}
	return &SessionExtra{AgentSession: optStringPtr(agentSess), Run: optStringPtr(run)}, nil
}

// Extra returns the persisted agent_session and run pointers for a single session.
func (s *SessionRepo) Extra(ctx context.Context, sessionID string) (*SessionExtra, error) {
	return extraImpl(ctx, s.db.reader(), sessionID)
}

// --- Unified session_inbox mailbox operations ---

func decodeMailboxRow(r sqlitegen.SessionInbox) (MailboxEntry, error) {
	source, err := parseEnum("session_inbox.source", r.Source, ParseMailboxSource)
	if err != nil {
		return MailboxEntry{}, err
	}
	status, err := parseEnum("session_inbox.status", r.Status, ParseMailboxStatus)
	if err != nil {
		return MailboxEntry{}, err
	}
	return MailboxEntry{
		ID: r.ID, SessionID: r.RecipientID, IdempotencyKey: r.IdempotencyKey,
		Source: source, SourceMessageID: optStringPtr(r.SourceMessageID),
		Payload: r.Payload, Status: status, CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt, Result: optStringPtr(r.Result),
	}, nil
}

func decodeMailboxRows(rows []sqlitegen.SessionInbox) ([]MailboxEntry, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]MailboxEntry, 0, len(rows))
	for _, r := range rows {
		m, err := decodeMailboxRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *SessionRepo) EnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source MailboxSource, sourceMessageID *string, payload string, at int64) (MailboxEntry, error) {
	p := sqlitegen.SessionInsertMailboxDoNothingParams{
		RecipientID: sessionID, IdempotencyKey: idempotencyKey, Source: string(source),
		SourceMessageID: nullString(sourceMessageID), Wakes: source != MailboxSourcePassiveContext,
		Payload: payload, CreatedAt: at, UpdatedAt: at,
	}
	var entry MailboxEntry
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		q := sqliteQ(tx)
		if err := q.SessionInsertMailboxDoNothing(ctx, p); err != nil {
			return wrapErr("session.enqueue_mailbox", err)
		}
		r, err := q.SessionGetMailboxByIdempotencyKey(ctx, idempotencyKey)
		if db.IsNotFound(err) {
			return errNotFound(fmt.Sprintf("inbox entry %s missing", idempotencyKey))
		}
		if err != nil {
			return wrapErr("session.enqueue_mailbox.fetch", err)
		}
		decoded, err := decodeMailboxRow(r)
		if err != nil {
			return err
		}
		entry = decoded
		return nil
	})
	return entry, err
}

func (s *SessionRepo) WithdrawMailbox(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	p := sqlitegen.SessionWithdrawMailboxParams{UpdatedAt: at, IdempotencyKey: idempotencyKey}
	var withdrew bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).SessionWithdrawMailbox(ctx, p)
		if err != nil {
			return wrapErr("session.withdraw_mailbox", err)
		}
		withdrew = n > 0
		return nil
	})
	return withdrew, err
}

func (s *SessionRepo) WithdrawMailboxByMessage(ctx context.Context, messageID string, at int64) (int64, error) {
	p := sqlitegen.SessionWithdrawMailboxByMessageParams{UpdatedAt: at, SourceMessageID: sql.NullString{String: messageID, Valid: true}}
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).SessionWithdrawMailboxByMessage(ctx, p)
		if err != nil {
			return wrapErr("session.withdraw_mailbox_by_message", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *SessionRepo) ClaimMailboxByKey(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	p := sqlitegen.SessionClaimMailboxByKeyParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, IdempotencyKey: idempotencyKey,
	}
	var claimed bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).SessionClaimMailboxByKey(ctx, p)
		if err != nil {
			return wrapErr("session.claim_mailbox_by_key", err)
		}
		claimed = n > 0
		return nil
	})
	return claimed, err
}

func (s *SessionRepo) ClaimNextMailbox(ctx context.Context, sessionID string, at int64) (*MailboxEntry, error) {
	p := sqlitegen.SessionClaimNextMailboxParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, RecipientID: sessionID,
	}
	var entry *MailboxEntry
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		r, err := sqliteQ(tx).SessionClaimNextMailbox(ctx, p)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return wrapErr("session.claim_next_mailbox", err)
		}
		decoded, err := decodeMailboxRow(r)
		if err != nil {
			return err
		}
		entry = &decoded
		return nil
	})
	return entry, err
}

func (s *SessionRepo) SettleMailbox(ctx context.Context, id int64, ok bool, result *string, at int64) error {
	status := MailboxStatusFailed
	if ok {
		status = MailboxStatusDone
	}
	p := sqlitegen.SessionSettleMailboxParams{Status: string(status), Result: nullString(result), UpdatedAt: at, ID: id}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("session.settle_mailbox", sqliteQ(tx).SessionSettleMailbox(ctx, p))
	})
}

func (s *SessionRepo) ListMailbox(ctx context.Context, sessionID string) ([]MailboxEntry, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).SessionListMailbox(ctx, sessionID)
	if err != nil {
		return nil, wrapErr("session.list_mailbox", err)
	}
	return decodeMailboxRows(rows)
}

func (s *SessionRepo) DrainPassiveContext(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	p := sqlitegen.SessionDrainPassiveContextParams{UpdatedAt: at, RecipientID: sessionID}
	var items []MailboxEntry
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		rows, err := sqliteQ(tx).SessionDrainPassiveContext(ctx, p)
		if err != nil {
			return wrapErr("session.drain_passive_context", err)
		}
		decoded, err := decodeMailboxRows(rows)
		if err != nil {
			return err
		}
		sort.Slice(decoded, func(i, j int) bool { return decoded[i].ID < decoded[j].ID })
		items = decoded
		return nil
	})
	return items, err
}

func (s *SessionRepo) HasPendingIssueComments(ctx context.Context, sessionID string) (bool, error) {
	exec := s.db.reader()
	_, err := sqliteQ(exec).SessionHasPendingIssueComments(ctx, sessionID)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.has_pending_issue_comments", err)
	}
	return true, nil
}

func (s *SessionRepo) ClaimPendingIssueComments(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	p := sqlitegen.SessionClaimPendingIssueCommentsParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, RecipientID: sessionID,
	}
	var items []MailboxEntry
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		rows, err := sqliteQ(tx).SessionClaimPendingIssueComments(ctx, p)
		if err != nil {
			return wrapErr("session.claim_pending_issue_comments", err)
		}
		decoded, err := decodeMailboxRows(rows)
		if err != nil {
			return err
		}
		sort.Slice(decoded, func(i, j int) bool { return decoded[i].ID < decoded[j].ID })
		items = decoded
		return nil
	})
	return items, err
}

func (s *SessionRepo) RequeueClaimedMailboxes(ctx context.Context, ids []int64, at int64) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		chunkSize := MaxSQLBindParams - 4
		for start := 0; start < len(ids); start += chunkSize {
			chunk := ids[start:min(start+chunkSize, len(ids))]
			if err := sqliteQ(tx).SessionRequeueClaimedMailboxes(ctx, sqlitegen.SessionRequeueClaimedMailboxesParams{
				At: at, Ids: chunk,
			}); err != nil {
				return wrapErr("session.requeue_claimed_mailboxes", err)
			}
		}
		return nil
	})
}

func (s *SessionRepo) RecoverClaimedMailboxes(ctx context.Context, at int64) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).SessionRecoverClaimedMailboxes(ctx, at)
		if err != nil {
			return wrapErr("session.recover_claimed_mailboxes", err)
		}
		n = cnt
		return nil
	})
	return n, err
}

func (s *SessionRepo) PruneSettledInboxBatch(ctx context.Context, beforeMs, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	var total int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		ids, err := sqliteQ(tx).SessionListPrunableSettledInboxIDs(ctx, sqlitegen.SessionListPrunableSettledInboxIDsParams{
			UpdatedAt: beforeMs, Limit: limit,
		})
		if err != nil {
			return wrapErr("session.prune_settled_inbox.select", err)
		}
		if len(ids) == 0 {
			return nil
		}
		for start := 0; start < len(ids); start += defaultInChunkSize {
			chunk := ids[start:min(start+defaultInChunkSize, len(ids))]
			n, err := sqliteQ(tx).SessionDeleteInboxByIDs(ctx, chunk)
			if err != nil {
				return wrapErr("session.prune_settled_inbox.delete", err)
			}
			total += n
		}
		return nil
	})
	return total, err
}
