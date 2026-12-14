package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/pkg/db"
)

func (tx *Tx) withSavepoint(fn func() error) error {
	tx.spCounter++
	sp := fmt.Sprintf("durable_sp_%d", tx.spCounter)
	if _, err := tx.exec.ExecContext(tx.ctx, "SAVEPOINT "+sp); err != nil {
		return wrapSQLErr(err)
	}
	if err := fn(); err != nil {
		_, _ = tx.exec.ExecContext(tx.ctx, "ROLLBACK TO SAVEPOINT "+sp)
		_, _ = tx.exec.ExecContext(tx.ctx, "RELEASE SAVEPOINT "+sp)
		return err
	}
	if _, err := tx.exec.ExecContext(tx.ctx, "RELEASE SAVEPOINT "+sp); err != nil {
		return wrapSQLErr(err)
	}
	return nil
}

// Row scanners

func scanDocument(scan func(...any) error) (Document, error) {
	var d Document
	var stateStr string
	if err := scan(&d.ScopeKind, &d.ScopeID, &d.DocKind, &d.Rev, &stateStr, &d.UpdatedAtMS); err != nil {
		return Document{}, err
	}
	d.State = json.RawMessage(stateStr)
	return d, nil
}

func scanConversation(scan func(...any) error) (Conversation, error) {
	var c Conversation
	var metaStr string
	if err := scan(
		&c.ID, &c.OwnerTaskID, &c.ParentID, &c.ForkEntrySeq, &c.HeadSeq, &c.NextSeq,
		&c.ProviderAffinity, &metaStr, &c.CreatedAtMS, &c.UpdatedAtMS,
	); err != nil {
		return Conversation{}, err
	}
	c.Metadata = json.RawMessage(metaStr)
	return c, nil
}

func scanEntry(scan func(...any) error) (Entry, error) {
	var e Entry
	var payloadStr string
	if err := scan(&e.ConversationID, &e.Seq, &e.Kind, &payloadStr, &e.CreatedAtMS); err != nil {
		return Entry{}, err
	}
	e.Payload = json.RawMessage(payloadStr)
	return e, nil
}

func scanSubmission(scan func(...any) error) (Submission, error) {
	var s Submission
	var statusStr, payloadStr, resultStr string
	if err := scan(
		&s.ID, &s.ConversationID, &s.RequestID, &s.Kind, &statusStr,
		&payloadStr, &s.NotifyTaskID, &resultStr, &s.CreatedAtMS, &s.UpdatedAtMS,
	); err != nil {
		return Submission{}, err
	}
	st, err := ParseSubmissionStatus(statusStr)
	if err != nil {
		return Submission{}, err
	}
	s.Status = st
	s.Payload = json.RawMessage(payloadStr)
	s.Result = json.RawMessage(resultStr)
	return s, nil
}

func scanTask(scan func(...any) error) (Task, error) {
	var t Task
	var statusStr, cpStr, waitModeStr, waitIDsStr, memoStr, resultStr string
	var restartCount, restartLimit int64
	if err := scan(
		&t.ID, &t.ConversationID, &t.OwnerTaskID, &t.DedupKey, &t.Kind, &t.IsModelTask,
		&statusStr, &t.TerminalReason, &restartCount, &restartLimit, &t.PhaseName,
		&cpStr, &t.WakeUntilMS, &waitModeStr, &waitIDsStr, &t.WaitSignalName,
		&memoStr, &resultStr, &t.ErrorText, &t.CreatedAtMS, &t.UpdatedAtMS,
	); err != nil {
		return Task{}, err
	}
	st, err := ParseTaskStatus(statusStr)
	if err != nil {
		return Task{}, err
	}
	t.Status = st
	t.RestartCount = uint32(max(restartCount, 0))
	t.RestartLimit = uint32(max(restartLimit, 0))
	t.Checkpoint = json.RawMessage(cpStr)
	t.Memo = json.RawMessage(memoStr)
	t.Result = json.RawMessage(resultStr)
	if waitModeStr != "" {
		wm, err := ParseWaitMode(waitModeStr)
		if err != nil {
			return Task{}, err
		}
		t.WaitMode = &wm
	}
	if strings.TrimSpace(waitIDsStr) != "" {
		if err := json.Unmarshal([]byte(waitIDsStr), &t.WaitTaskIDs); err != nil {
			return Task{}, WrapError(ErrJSON, "decode wait_task_ids_json", err)
		}
	}
	if t.WaitTaskIDs == nil {
		t.WaitTaskIDs = []string{}
	}
	return t, nil
}

func scanSequencedSignal(scan func(...any) error) (sequencedSignal, error) {
	var ss sequencedSignal
	var insertSeq int64
	var payloadStr string
	if err := scan(
		&ss.signal.ID, &insertSeq, &ss.signal.TaskID, &ss.signal.SignalName,
		&ss.signal.SignalKey, &payloadStr, &ss.signal.Consumed,
		&ss.signal.ConsumedAtMS, &ss.signal.CreatedAtMS,
	); err != nil {
		return sequencedSignal{}, err
	}
	ss.insertSeq = uint64(max(insertSeq, 0))
	ss.signal.Payload = json.RawMessage(payloadStr)
	return ss, nil
}

func queryOptRow[T any](ctx context.Context, exec db.Executor, query string, scan func(func(...any) error) (T, error), args ...any) (*T, error) {
	v, err := scan(exec.QueryRowContext(ctx, query, args...).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapSQLErr(err)
	}
	return &v, nil
}

func execSQLQuery[T any](
	ctx context.Context,
	exec db.Executor,
	schema *entityQuerySchema,
	spec QuerySpec,
	scan func(func(...any) error) (T, error),
	lookup func(T, string) FilterValue,
) (CursorPage[T], error) {
	prepared, err := prepareQuery(schema, spec)
	if err != nil {
		return CursorPage[T]{}, err
	}
	built, postFilter, err := buildSQLQuery(schema, prepared, exec.Backend())
	if err != nil {
		return CursorPage[T]{}, err
	}
	rows, err := exec.QueryVal(ctx, built.sql, built.params...)
	if err != nil {
		return CursorPage[T]{}, wrapSQLErr(err)
	}
	defer rows.Close()
	var items []T
	for rows.Next() {
		item, err := scan(rows.Scan)
		if err != nil {
			return CursorPage[T]{}, wrapSQLErr(err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return CursorPage[T]{}, wrapSQLErr(err)
	}
	return paginateRows(items, prepared, lookup, postFilter), nil
}

// Static SQL statements

const (
	sqlGetDocument    = `SELECT scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms FROM durable_document WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ? LIMIT 1`
	sqlUpsertDocument = `INSERT INTO durable_document (scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms) VALUES (?, ?, ?, 1, ?, ?) ON CONFLICT (scope_kind, scope_id, doc_kind) DO UPDATE SET rev = durable_document.rev + 1, state_json = EXCLUDED.state_json, updated_at_ms = EXCLUDED.updated_at_ms RETURNING rev`
	sqlDeleteDocument = `DELETE FROM durable_document WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ?`

	sqlGetConversation        = `SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq, provider_affinity, metadata_json, created_at_ms, updated_at_ms FROM durable_conversation WHERE id = ? LIMIT 1`
	sqlListAllConversations   = `SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq, provider_affinity, metadata_json, created_at_ms, updated_at_ms FROM durable_conversation`
	sqlInsertConversation     = `INSERT INTO durable_conversation (id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq, provider_affinity, metadata_json, created_at_ms, updated_at_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	sqlAdvanceConversationSeq = `UPDATE durable_conversation SET next_seq = next_seq + 1, updated_at_ms = ? WHERE id = ? RETURNING next_seq`
	sqlSetConversationHead    = `UPDATE durable_conversation SET head_seq = ? WHERE id = ?`
	sqlResetConversationHead  = `UPDATE durable_conversation SET head_seq = next_seq WHERE id = ?`

	sqlInsertEntry = `INSERT INTO durable_entry (conversation_id, seq, kind, payload_json, created_at_ms) VALUES (?, ?, ?, ?, ?)`

	sqlGetSubmission          = `SELECT id, conversation_id, request_id, kind, status, payload_json, notify_task_id, result_json, created_at_ms, updated_at_ms FROM durable_submission WHERE id = ? LIMIT 1`
	sqlGetSubmissionByRequest = `SELECT id, conversation_id, request_id, kind, status, payload_json, notify_task_id, result_json, created_at_ms, updated_at_ms FROM durable_submission WHERE conversation_id = ? AND request_id = ? LIMIT 1`
	sqlInsertSubmission       = `INSERT INTO durable_submission (id, conversation_id, request_id, kind, status, payload_json, notify_task_id, result_json, created_at_ms, updated_at_ms) VALUES (?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?)`
	sqlSetSubmissionStatus    = `UPDATE durable_submission SET status = ?, updated_at_ms = ? WHERE id = ?`
	sqlSettleSubmission       = `UPDATE durable_submission SET status = ?, result_json = ?, updated_at_ms = ? WHERE id = ?`

	sqlGetTask        = `SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task, status, terminal_reason, restart_count, restart_limit, phase_name, checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json, wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms FROM durable_task WHERE id = ? LIMIT 1`
	sqlGetTaskByDedup = `SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task, status, terminal_reason, restart_count, restart_limit, phase_name, checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json, wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms FROM durable_task WHERE owner_task_id = ? AND dedup_key = ? AND dedup_key <> '' LIMIT 1`
	sqlInsertTask     = `INSERT INTO durable_task (id, conversation_id, owner_task_id, dedup_key, kind, is_model_task, status, terminal_reason, restart_count, restart_limit, phase_name, checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json, wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	sqlUpdateTask     = `UPDATE durable_task SET status = ?, terminal_reason = ?, restart_count = ?, restart_limit = ?, phase_name = ?, checkpoint_json = ?, wake_until_ms = ?, wait_mode = ?, wait_task_ids_json = ?, wait_signal_name = ?, memo_json = ?, result_json = ?, error_text = ?, updated_at_ms = ? WHERE id = ?`

	sqlGetSignalByKey      = `SELECT id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms FROM durable_signal WHERE task_id = ? AND signal_name = ? AND signal_key = ? LIMIT 1`
	sqlInsertSignalAutoSeq = `INSERT INTO durable_signal (id, task_id, signal_name, signal_key, payload_json, insert_seq, consumed, consumed_at_ms, created_at_ms) VALUES (?, ?, ?, ?, ?, (SELECT COALESCE(MAX(insert_seq), 0) + 1 FROM durable_signal), FALSE, 0, ?) RETURNING id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms`
	sqlConsumeFirstSignal  = `UPDATE durable_signal SET consumed = TRUE, consumed_at_ms = ? WHERE id IN (SELECT s.id FROM durable_signal s WHERE s.task_id = ? AND s.signal_name = ? AND s.consumed = FALSE ORDER BY s.insert_seq ASC LIMIT 1) RETURNING id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms`
)

// Read methods directly on *Read

func (r *Read) Document(scope, id, kind string) (*Document, error) {
	return queryOptRow(r.ctx, r.exec, sqlGetDocument, scanDocument, scope, id, kind)
}
func (r *Read) DocumentsByKind(scope, kind string) ([]Document, error) {
	p, err := r.QueryDocuments(specDocumentsByKind(scope, kind))
	return p.Items, err
}
func (r *Read) DocumentsByScope(scope, id string) ([]Document, error) {
	p, err := r.QueryDocuments(specDocumentsByScope(scope, id))
	return p.Items, err
}
func (r *Read) QueryDocuments(spec QuerySpec) (CursorPage[Document], error) {
	return execSQLQuery(r.ctx, r.exec, &documentSchema, spec, scanDocument, documentField)
}
func (r *Read) QueryConversations(spec QuerySpec) (CursorPage[Conversation], error) {
	return execSQLQuery(r.ctx, r.exec, &conversationSchema, spec, scanConversation, conversationField)
}
func (r *Read) QueryEntries(spec QuerySpec) (CursorPage[Entry], error) {
	return execSQLQuery(r.ctx, r.exec, &entrySchema, spec, scanEntry, entryField)
}
func (r *Read) QuerySubmissions(spec QuerySpec) (CursorPage[Submission], error) {
	return execSQLQuery(r.ctx, r.exec, &submissionSchema, spec, scanSubmission, submissionField)
}
func (r *Read) QueryTasks(spec QuerySpec) (CursorPage[Task], error) {
	return execSQLQuery(r.ctx, r.exec, &taskSchema, spec, scanTask, taskField)
}
func (r *Read) QuerySignals(spec QuerySpec) (CursorPage[Signal], error) {
	p, err := execSQLQuery(r.ctx, r.exec, &signalSchema, spec, scanSequencedSignal, signalField)
	if err != nil {
		return CursorPage[Signal]{}, err
	}
	return mapCursorPage(p, func(ss sequencedSignal) Signal { return ss.signal }), nil
}

func (r *Read) getConversationOpt(id string) (*Conversation, error) {
	return queryOptRow(r.ctx, r.exec, sqlGetConversation, scanConversation, id)
}
func (r *Read) entriesWithin(conv string, firstSeq, lastSeq int64) ([]Entry, error) {
	if lastSeq < firstSeq {
		return []Entry{}, nil
	}
	p, err := r.QueryEntries(specEntriesWithin(conv, firstSeq, lastSeq))
	return p.Items, err
}
func (r *Read) getSubmissionOpt(id string) (*Submission, error) {
	return queryOptRow(r.ctx, r.exec, sqlGetSubmission, scanSubmission, id)
}
func (r *Read) getTaskOpt(id string) (*Task, error) {
	return queryOptRow(r.ctx, r.exec, sqlGetTask, scanTask, id)
}
func (r *Read) signalByKey(taskID, name, key string) (*Signal, error) {
	if key == "" {
		return nil, nil
	}
	ss, err := queryOptRow(r.ctx, r.exec, sqlGetSignalByKey, scanSequencedSignal, taskID, name, key)
	if err != nil || ss == nil {
		return nil, err
	}
	return &ss.signal, nil
}

// Low-level SQL write methods on *Tx (guarded by savepoint so caught constraint errors don't abort outer tx)

func (tx *Tx) execSP(query string, args ...any) error {
	return tx.withSavepoint(func() error {
		_, err := tx.exec.ExecContext(tx.ctx, query, args...)
		return wrapSQLErr(err)
	})
}

func (tx *Tx) putDocumentSQL(scope, id, kind string, state json.RawMessage, nowMS int64) (int64, error) {
	var rev int64
	err := tx.withSavepoint(func() error {
		return wrapSQLErr(tx.exec.QueryRowContext(tx.ctx, sqlUpsertDocument, scope, id, kind, string(state), nowMS).Scan(&rev))
	})
	return rev, err
}

func (tx *Tx) deleteDocumentSQL(scope, id, kind string) error {
	return tx.execSP(sqlDeleteDocument, scope, id, kind)
}

func (tx *Tx) insertConversationSQL(c Conversation) error {
	meta, err := normalizeJSON(c.Metadata, "{}")
	if err != nil {
		return err
	}
	return tx.execSP(sqlInsertConversation,
		c.ID, c.OwnerTaskID, c.ParentID, c.ForkEntrySeq, c.HeadSeq, c.NextSeq,
		c.ProviderAffinity, string(meta), c.CreatedAtMS, c.UpdatedAtMS,
	)
}

func (tx *Tx) advanceSequenceSQL(conv string, nowMS int64) (int64, bool, error) {
	var nextSeq int64
	var found bool
	err := tx.withSavepoint(func() error {
		err := tx.exec.QueryRowContext(tx.ctx, sqlAdvanceConversationSeq, nowMS, conv).Scan(&nextSeq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return wrapSQLErr(err)
		}
		found = true
		return nil
	})
	return nextSeq, found, err
}

func (tx *Tx) insertEntrySQL(e Entry) error {
	payload, err := normalizeJSON(e.Payload, "null")
	if err != nil {
		return err
	}
	return tx.execSP(sqlInsertEntry, e.ConversationID, e.Seq, e.Kind, string(payload), e.CreatedAtMS)
}

func (tx *Tx) insertSubmissionSQL(s Submission) error {
	payload, err := normalizeJSON(s.Payload, "null")
	if err != nil {
		return err
	}
	result, err := normalizeJSON(s.Result, "{}")
	if err != nil {
		return err
	}
	return tx.execSP(sqlInsertSubmission,
		s.ID, s.ConversationID, s.RequestID, s.Kind, string(payload),
		s.NotifyTaskID, string(result), s.CreatedAtMS, s.CreatedAtMS,
	)
}

func encodeTaskWritePayload(t Task) (cp, memo, res, waitIDsJSON, waitMode string, err error) {
	cpRaw, err := normalizeJSON(t.Checkpoint, "{}")
	if err != nil {
		return "", "", "", "", "", err
	}
	memoRaw, err := normalizeJSON(t.Memo, "{}")
	if err != nil {
		return "", "", "", "", "", err
	}
	resRaw, err := normalizeJSON(t.Result, "{}")
	if err != nil {
		return "", "", "", "", "", err
	}
	waitIDs := t.WaitTaskIDs
	if waitIDs == nil {
		waitIDs = []string{}
	}
	wBytes, err := json.Marshal(waitIDs)
	if err != nil {
		return "", "", "", "", "", WrapError(ErrJSON, "encode wait_task_ids_json", err)
	}
	if t.WaitMode != nil {
		waitMode = string(*t.WaitMode)
	}
	return string(cpRaw), string(memoRaw), string(resRaw), string(wBytes), waitMode, nil
}

func (tx *Tx) insertTaskSQL(t Task) error {
	cp, memo, res, waitIDsJSON, waitMode, err := encodeTaskWritePayload(t)
	if err != nil {
		return err
	}
	return tx.execSP(sqlInsertTask,
		t.ID, t.ConversationID, t.OwnerTaskID, t.DedupKey, t.Kind, t.IsModelTask,
		string(t.Status), t.TerminalReason, int64(t.RestartCount), int64(t.RestartLimit),
		t.PhaseName, cp, t.WakeUntilMS, waitMode, waitIDsJSON, t.WaitSignalName,
		memo, res, t.ErrorText, t.CreatedAtMS, t.UpdatedAtMS,
	)
}

func (tx *Tx) updateTaskSQL(t Task, nowMS int64) (bool, error) {
	cp, memo, res, waitIDsJSON, waitMode, err := encodeTaskWritePayload(t)
	if err != nil {
		return false, err
	}
	var affected int64
	err = tx.withSavepoint(func() error {
		n, err := execRowsAffected(tx.ctx, tx.exec, sqlUpdateTask,
			string(t.Status), t.TerminalReason, int64(t.RestartCount), int64(t.RestartLimit),
			t.PhaseName, cp, t.WakeUntilMS, waitMode, waitIDsJSON, t.WaitSignalName,
			memo, res, t.ErrorText, nowMS, t.ID,
		)
		affected = n
		return wrapSQLErr(err)
	})
	return affected > 0, err
}

func (tx *Tx) insertSignalSQL(sig Signal) (Signal, error) {
	payload, err := normalizeJSON(sig.Payload, "{}")
	if err != nil {
		return Signal{}, err
	}
	var saved Signal
	err = tx.withSavepoint(func() error {
		ss, err := scanSequencedSignal(tx.exec.QueryRowContext(
			tx.ctx, sqlInsertSignalAutoSeq,
			sig.ID, sig.TaskID, sig.SignalName, sig.SignalKey, string(payload), sig.CreatedAtMS,
		).Scan)
		if err != nil {
			return wrapSQLErr(err)
		}
		saved = ss.signal
		return nil
	})
	return saved, err
}

func (tx *Tx) consumeFirstSignalSQL(taskID, name string, nowMS int64) (*Signal, error) {
	var consumed *Signal
	err := tx.withSavepoint(func() error {
		ss, err := scanSequencedSignal(tx.exec.QueryRowContext(tx.ctx, sqlConsumeFirstSignal, nowMS, taskID, name).Scan)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return wrapSQLErr(err)
		}
		sig := ss.signal
		consumed = &sig
		return nil
	})
	return consumed, err
}

// Prune helpers

const maxPruneInParams = 500

func inPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}

func execRowsAffected(ctx context.Context, exec db.Executor, query string, args ...any) (int64, error) {
	res, err := exec.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func queryCol[T any](ctx context.Context, exec db.Executor, query string, args ...any) ([]T, error) {
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		var v T
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func deleteByIDs[T any](ctx context.Context, exec db.Executor, prefixSQL string, ids []T, prefixArgs ...any) (uint64, error) {
	var total uint64
	for start := 0; start < len(ids); start += maxPruneInParams {
		chunk := ids[start:min(start+maxPruneInParams, len(ids))]
		args := make([]any, 0, len(prefixArgs)+len(chunk))
		args = append(args, prefixArgs...)
		for _, id := range chunk {
			args = append(args, id)
		}
		deleted, err := execRowsAffected(ctx, exec, prefixSQL+inPlaceholders(len(chunk))+")", args...)
		if err != nil {
			return total, wrapSQLErr(err)
		}
		total += uint64(deleted)
	}
	return total, nil
}

func pruneExpiredBatchSQL(ctx context.Context, exec db.Executor, beforeMS int64, limit uint64) (PruneReport, error) {
	lim := int(min(limit, uint64(int(^uint(0)>>1))))
	var report PruneReport

	// 1. Consumed signals older than beforeMS.
	expiredSignals, err := queryCol[string](ctx, exec,
		`SELECT id FROM durable_signal WHERE consumed = TRUE AND ((consumed_at_ms > 0 AND consumed_at_ms < ?) OR (consumed_at_ms = 0 AND created_at_ms < ?)) ORDER BY insert_seq ASC LIMIT ?`,
		beforeMS, beforeMS, int64(lim))
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	if report.Signals, err = deleteByIDs(ctx, exec, `DELETE FROM durable_signal WHERE id IN (`, expiredSignals); err != nil {
		return PruneReport{}, err
	}

	// 2. Settled submissions older than beforeMS.
	expiredSubs, err := queryCol[string](ctx, exec,
		`SELECT id FROM durable_submission WHERE status IN ('done', 'unanswered') AND updated_at_ms < ? ORDER BY updated_at_ms ASC LIMIT ?`,
		beforeMS, int64(lim))
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	if report.Submissions, err = deleteByIDs(ctx, exec, `DELETE FROM durable_submission WHERE id IN (`, expiredSubs); err != nil {
		return PruneReport{}, err
	}

	// 3. Terminal tasks older than beforeMS not owning any still-active task.
	activeOwnerList, err := queryCol[string](ctx, exec, `SELECT owner_task_id FROM durable_task WHERE status <> 'terminal' AND owner_task_id <> ''`)
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	activeOwners := toStringSet(activeOwnerList)
	candidateTasks, err := queryCol[string](ctx, exec,
		`SELECT id FROM durable_task WHERE status = 'terminal' AND updated_at_ms < ? ORDER BY updated_at_ms ASC LIMIT ?`,
		beforeMS, int64(max(lim+len(activeOwners), lim)))
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	var prunableTasks []string
	for _, id := range candidateTasks {
		if _, protected := activeOwners[id]; !protected {
			prunableTasks = append(prunableTasks, id)
			if len(prunableTasks) >= lim {
				break
			}
		}
	}
	if report.Tasks, err = deleteByIDs(ctx, exec, `DELETE FROM durable_task WHERE id IN (`, prunableTasks); err != nil {
		return PruneReport{}, err
	}

	// 4. Compacted entries (seq < head_seq) older than beforeMS not referenced by any child fork.
	rows, err := exec.QueryContext(ctx, sqlListAllConversations)
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	var convs []Conversation
	for rows.Next() {
		c, err := scanConversation(rows.Scan)
		if err != nil {
			rows.Close()
			return PruneReport{}, err
		}
		convs = append(convs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}

	minChildFork := make(map[string]int64)
	parentHasChildren := make(map[string]struct{})
	for _, c := range convs {
		if c.ParentID != "" {
			parentHasChildren[c.ParentID] = struct{}{}
			if prev, ok := minChildFork[c.ParentID]; !ok || c.ForkEntrySeq < prev {
				minChildFork[c.ParentID] = c.ForkEntrySeq
			}
		}
	}
	entriesRemaining := lim
	for _, c := range convs {
		if entriesRemaining == 0 {
			break
		}
		safeBefore := c.HeadSeq
		if forkSeq, ok := minChildFork[c.ID]; ok && forkSeq < safeBefore {
			safeBefore = forkSeq
		}
		if safeBefore <= 1 {
			continue
		}
		seqs, err := queryCol[int64](ctx, exec,
			`SELECT seq FROM durable_entry WHERE conversation_id = ? AND seq < ? AND created_at_ms < ? ORDER BY seq ASC LIMIT ?`,
			c.ID, safeBefore, beforeMS, int64(entriesRemaining))
		if err != nil {
			return PruneReport{}, wrapSQLErr(err)
		}
		if len(seqs) == 0 {
			continue
		}
		entriesRemaining -= len(seqs)
		del, err := deleteByIDs(ctx, exec, `DELETE FROM durable_entry WHERE conversation_id = ? AND seq IN (`, seqs, c.ID)
		if err != nil {
			return PruneReport{}, err
		}
		report.Entries += del
	}

	// 5. Stale, unreferenced conversations.
	var staleCandidates []string
	for _, c := range convs {
		if c.UpdatedAtMS < beforeMS {
			if _, hasChildren := parentHasChildren[c.ID]; !hasChildren {
				staleCandidates = append(staleCandidates, c.ID)
			}
		}
	}
	if len(staleCandidates) == 0 {
		return report, nil
	}
	taskConvsList, err := queryCol[string](ctx, exec, `SELECT DISTINCT conversation_id FROM durable_task`)
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	subConvsList, err := queryCol[string](ctx, exec, `SELECT DISTINCT conversation_id FROM durable_submission`)
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	activeDocList, err := queryCol[string](ctx, exec, `SELECT DISTINCT scope_id FROM durable_document WHERE scope_kind = ? AND updated_at_ms >= ?`, ConversationScope, beforeMS)
	if err != nil {
		return PruneReport{}, wrapSQLErr(err)
	}
	taskConvs, subConvs, activeDocConvs := toStringSet(taskConvsList), toStringSet(subConvsList), toStringSet(activeDocList)

	var prunableConvs []string
	for _, id := range staleCandidates {
		if _, ok := taskConvs[id]; ok {
			continue
		}
		if _, ok := subConvs[id]; ok {
			continue
		}
		if _, ok := activeDocConvs[id]; ok {
			continue
		}
		prunableConvs = append(prunableConvs, id)
		if len(prunableConvs) >= lim {
			break
		}
	}
	if report.Documents, err = deleteByIDs(ctx, exec, `DELETE FROM durable_document WHERE scope_kind = ? AND scope_id IN (`, prunableConvs, ConversationScope); err != nil {
		return PruneReport{}, err
	}
	if delEntries, err := deleteByIDs(ctx, exec, `DELETE FROM durable_entry WHERE conversation_id IN (`, prunableConvs); err != nil {
		return PruneReport{}, err
	} else {
		report.Entries += delEntries
	}
	if report.Conversations, err = deleteByIDs(ctx, exec, `DELETE FROM durable_conversation WHERE id IN (`, prunableConvs); err != nil {
		return PruneReport{}, err
	}
	return report, nil
}

func toStringSet(xs []string) map[string]struct{} {
	m := make(map[string]struct{}, len(xs))
	for _, s := range xs {
		m[s] = struct{}{}
	}
	return m
}

func wrapSQLErr(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*Error](err); ok {
		return err
	}
	return WrapError(ErrSQL, err.Error(), err)
}
