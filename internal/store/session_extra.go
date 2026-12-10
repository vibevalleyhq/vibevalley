package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func extraImpl(ctx context.Context, exec db.Executor, sessionID string) (*SessionExtra, error) {
	var (
		agentSess, run sql.NullString
		err            error
	)
	if isPostgres(exec) {
		agentSess, run, err = pgSessionGetExtra(ctx, exec, sessionID)
	} else {
		row, e := sqliteQ(exec).SessionGetExtra(ctx, sessionID)
		agentSess, run, err = row.AgentSession, row.Run, e
	}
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
func (s *SessionService) Extra(ctx context.Context, sessionID string) (*SessionExtra, error) {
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

func (s *SessionService) EnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source MailboxSource, sourceMessageID *string, payload string, at int64) (MailboxEntry, error) {
	p := sqlitegen.SessionInsertMailboxDoNothingParams{
		RecipientID: sessionID, IdempotencyKey: idempotencyKey, Source: string(source),
		SourceMessageID: nullString(sourceMessageID), Wakes: source != MailboxSourcePassiveContext,
		Payload: payload, CreatedAt: at, UpdatedAt: at,
	}
	exec := s.db.writer()
	var (
		r   sqlitegen.SessionInbox
		err error
	)
	if isPostgres(exec) {
		r, err = pgSessionEnqueueMailbox(ctx, exec, p, idempotencyKey)
	} else {
		q := sqliteQ(exec)
		if err := q.SessionInsertMailboxDoNothing(ctx, p); err != nil {
			return MailboxEntry{}, wrapErr("session.enqueue_mailbox", err)
		}
		r, err = q.SessionGetMailboxByIdempotencyKey(ctx, idempotencyKey)
	}
	if db.IsNotFound(err) {
		return MailboxEntry{}, errNotFound(fmt.Sprintf("inbox entry %s missing", idempotencyKey))
	}
	if err != nil {
		return MailboxEntry{}, wrapErr("session.enqueue_mailbox.fetch", err)
	}
	return decodeMailboxRow(r)
}

func (s *SessionService) WithdrawMailbox(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	p := sqlitegen.SessionWithdrawMailboxParams{UpdatedAt: at, IdempotencyKey: idempotencyKey}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgSessionWithdrawMailbox(ctx, exec, p)
	} else {
		n, err = sqliteQ(exec).SessionWithdrawMailbox(ctx, p)
	}
	return n > 0, wrapErr("session.withdraw_mailbox", err)
}

func (s *SessionService) WithdrawMailboxByMessage(ctx context.Context, messageID string, at int64) (int64, error) {
	p := sqlitegen.SessionWithdrawMailboxByMessageParams{UpdatedAt: at, SourceMessageID: sql.NullString{String: messageID, Valid: true}}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgSessionWithdrawMailboxByMessage(ctx, exec, p)
	} else {
		n, err = sqliteQ(exec).SessionWithdrawMailboxByMessage(ctx, p)
	}
	return n, wrapErr("session.withdraw_mailbox_by_message", err)
}

func (s *SessionService) ClaimMailboxByKey(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	p := sqlitegen.SessionClaimMailboxByKeyParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, IdempotencyKey: idempotencyKey,
	}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgSessionClaimMailboxByKey(ctx, exec, p)
	} else {
		n, err = sqliteQ(exec).SessionClaimMailboxByKey(ctx, p)
	}
	return n > 0, wrapErr("session.claim_mailbox_by_key", err)
}

func (s *SessionService) ClaimNextMailbox(ctx context.Context, sessionID string, at int64) (*MailboxEntry, error) {
	p := sqlitegen.SessionClaimNextMailboxParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, RecipientID: sessionID,
	}
	exec := s.db.writer()
	var (
		r   sqlitegen.SessionInbox
		err error
	)
	if isPostgres(exec) {
		r, err = pgSessionClaimNextMailbox(ctx, exec, p)
	} else {
		r, err = sqliteQ(exec).SessionClaimNextMailbox(ctx, p)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.claim_next_mailbox", err)
	}
	entry, err := decodeMailboxRow(r)
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

func (s *SessionService) SettleMailbox(ctx context.Context, id int64, ok bool, result *string, at int64) error {
	status := MailboxStatusFailed
	if ok {
		status = MailboxStatusDone
	}
	p := sqlitegen.SessionSettleMailboxParams{Status: string(status), Result: nullString(result), UpdatedAt: at, ID: id}
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgSessionSettleMailbox(ctx, exec, p)
	} else {
		err = sqliteQ(exec).SessionSettleMailbox(ctx, p)
	}
	return wrapErr("session.settle_mailbox", err)
}

func (s *SessionService) ListMailbox(ctx context.Context, sessionID string) ([]MailboxEntry, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.SessionInbox
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionListMailbox(ctx, exec, sessionID)
	} else {
		rows, err = sqliteQ(exec).SessionListMailbox(ctx, sessionID)
	}
	if err != nil {
		return nil, wrapErr("session.list_mailbox", err)
	}
	return decodeMailboxRows(rows)
}

func (s *SessionService) DrainPassiveContext(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	p := sqlitegen.SessionDrainPassiveContextParams{UpdatedAt: at, RecipientID: sessionID}
	exec := s.db.writer()
	var (
		rows []sqlitegen.SessionInbox
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionDrainPassiveContext(ctx, exec, p)
	} else {
		rows, err = sqliteQ(exec).SessionDrainPassiveContext(ctx, p)
	}
	if err != nil {
		return nil, wrapErr("session.drain_passive_context", err)
	}
	items, err := decodeMailboxRows(rows)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

func (s *SessionService) HasPendingIssueComments(ctx context.Context, sessionID string) (bool, error) {
	exec := s.db.reader()
	var err error
	if isPostgres(exec) {
		err = pgSessionHasPendingIssueComments(ctx, exec, sessionID)
	} else {
		_, err = sqliteQ(exec).SessionHasPendingIssueComments(ctx, sessionID)
	}
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.has_pending_issue_comments", err)
	}
	return true, nil
}

func (s *SessionService) ClaimPendingIssueComments(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	p := sqlitegen.SessionClaimPendingIssueCommentsParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, RecipientID: sessionID,
	}
	exec := s.db.writer()
	var (
		rows []sqlitegen.SessionInbox
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionClaimPendingIssueComments(ctx, exec, p)
	} else {
		rows, err = sqliteQ(exec).SessionClaimPendingIssueComments(ctx, p)
	}
	if err != nil {
		return nil, wrapErr("session.claim_pending_issue_comments", err)
	}
	items, err := decodeMailboxRows(rows)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

func (s *SessionService) RequeueClaimedMailboxes(ctx context.Context, ids []int64, at int64) error {
	if len(ids) == 0 {
		return nil
	}
	exec := s.db.writer()
	pg := isPostgres(exec)
	chunkSize := MaxSQLBindParams - 4
	for start := 0; start < len(ids); start += chunkSize {
		chunk := ids[start:min(start+chunkSize, len(ids))]
		var err error
		if pg {
			err = pgSessionRequeueClaimedMailboxes(ctx, exec, at, chunk)
		} else {
			err = sqliteQ(exec).SessionRequeueClaimedMailboxes(ctx, sqlitegen.SessionRequeueClaimedMailboxesParams{
				At: at, Ids: chunk,
			})
		}
		if err != nil {
			return wrapErr("session.requeue_claimed_mailboxes", err)
		}
	}
	return nil
}

func (s *SessionService) RecoverClaimedMailboxes(ctx context.Context, at int64) (int64, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgSessionRecoverClaimedMailboxes(ctx, exec, at)
	} else {
		n, err = sqliteQ(exec).SessionRecoverClaimedMailboxes(ctx, at)
	}
	return n, wrapErr("session.recover_claimed_mailboxes", err)
}

func (s *SessionService) PruneSettledInboxBatch(ctx context.Context, beforeMs, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		pg := isPostgres(tx)
		var (
			ids []int64
			err error
		)
		if pg {
			ids, err = pgSessionListPrunableSettledInboxIDs(ctx, tx, beforeMs, limit)
		} else {
			ids, err = sqliteQ(tx).SessionListPrunableSettledInboxIDs(ctx, sqlitegen.SessionListPrunableSettledInboxIDsParams{
				UpdatedAt: beforeMs, Limit: limit,
			})
		}
		if err != nil {
			return 0, wrapErr("session.prune_settled_inbox.select", err)
		}
		if len(ids) == 0 {
			return 0, nil
		}
		var total int64
		for start := 0; start < len(ids); start += defaultInChunkSize {
			chunk := ids[start:min(start+defaultInChunkSize, len(ids))]
			var n int64
			if pg {
				n, err = pgSessionDeleteInboxByIDs(ctx, tx, chunk)
			} else {
				n, err = sqliteQ(tx).SessionDeleteInboxByIDs(ctx, chunk)
			}
			if err != nil {
				return total, wrapErr("session.prune_settled_inbox.delete", err)
			}
			total += n
		}
		return total, nil
	})
	return res, err
}
