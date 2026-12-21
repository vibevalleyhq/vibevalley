package store

import (
	"context"
	"database/sql"
	"fmt"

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
