-- Durable conversations

-- name: DurableUpsertConversation :exec
INSERT INTO durable_conversation (
    id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
    provider_affinity, metadata_json, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE
SET owner_task_id = EXCLUDED.owner_task_id,
    parent_id = EXCLUDED.parent_id,
    fork_entry_seq = EXCLUDED.fork_entry_seq,
    head_seq = EXCLUDED.head_seq,
    next_seq = EXCLUDED.next_seq,
    provider_affinity = EXCLUDED.provider_affinity,
    metadata_json = EXCLUDED.metadata_json,
    updated_at_ms = EXCLUDED.updated_at_ms;

-- name: DurableInsertConversation :exec
INSERT INTO durable_conversation (
    id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
    provider_affinity, metadata_json, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DurableGetConversation :one
SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
       provider_affinity, metadata_json, created_at_ms, updated_at_ms
FROM durable_conversation
WHERE id = ?
LIMIT 1;

-- name: DurableListAllConversations :many
SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
       provider_affinity, metadata_json, created_at_ms, updated_at_ms
FROM durable_conversation;

-- name: DurableAdvanceConversationSequence :one
UPDATE durable_conversation
SET next_seq = next_seq + 1, updated_at_ms = ?
WHERE id = ?
RETURNING id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
          provider_affinity, metadata_json, created_at_ms, updated_at_ms;

-- name: DurableSetConversationHead :exec
UPDATE durable_conversation
SET head_seq = ?
WHERE id = ?;

-- name: DurableResetConversationHead :exec
UPDATE durable_conversation
SET head_seq = next_seq
WHERE id = ?;

-- name: DurableDeleteConversationsByIDs :execrows
DELETE FROM durable_conversation
WHERE id IN (sqlc.slice('ids'));

-- Durable entries

-- name: DurableInsertEntry :exec
INSERT INTO durable_entry (conversation_id, seq, kind, payload_json, created_at_ms)
VALUES (?, ?, ?, ?, ?);

-- name: DurableListEntriesAfter :many
SELECT conversation_id, seq, kind, payload_json, created_at_ms
FROM durable_entry
WHERE conversation_id = ? AND seq > ?
ORDER BY seq ASC;

-- name: DurableListEntriesAfterLimit :many
SELECT conversation_id, seq, kind, payload_json, created_at_ms
FROM durable_entry
WHERE conversation_id = ? AND seq > ?
ORDER BY seq ASC
LIMIT ?;

-- name: DurableListPrunableEntrySeqs :many
SELECT seq
FROM durable_entry
WHERE conversation_id = ? AND seq < ? AND created_at_ms < ?
ORDER BY seq ASC
LIMIT ?;

-- name: DurableDeleteEntriesBySeqs :execrows
DELETE FROM durable_entry
WHERE conversation_id = sqlc.arg('conversation_id')
  AND seq IN (sqlc.slice('seqs'));

-- name: DurableDeleteEntriesByConversationIDs :execrows
DELETE FROM durable_entry
WHERE conversation_id IN (sqlc.slice('conversation_ids'));

-- Durable documents

-- name: DurableGetDocument :one
SELECT scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms
FROM durable_document
WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ?
LIMIT 1;

-- name: DurableInsertDocument :exec
INSERT INTO durable_document (scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms)
VALUES (?, ?, ?, 1, ?, ?);

-- name: DurableUpdateDocumentCAS :one
UPDATE durable_document
SET rev = rev + 1, state_json = ?, updated_at_ms = ?
WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ? AND rev = ?
RETURNING rev;

-- name: DurableDocumentExists :one
SELECT 1
FROM durable_document
WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ?
LIMIT 1;

-- name: DurableUpsertDocument :one
INSERT INTO durable_document (scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms)
VALUES (?, ?, ?, 1, ?, ?)
ON CONFLICT (scope_kind, scope_id, doc_kind) DO UPDATE
SET rev = durable_document.rev + 1,
    state_json = EXCLUDED.state_json,
    updated_at_ms = EXCLUDED.updated_at_ms
RETURNING scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms;

-- name: DurableDeleteDocument :exec
DELETE FROM durable_document
WHERE scope_kind = ? AND scope_id = ? AND doc_kind = ?;

-- name: DurableListActiveDocumentScopeIDs :many
SELECT DISTINCT scope_id
FROM durable_document
WHERE scope_kind = ? AND updated_at_ms >= ?;

-- name: DurableDeleteDocumentsByScopeIDs :execrows
DELETE FROM durable_document
WHERE scope_kind = sqlc.arg('scope_kind')
  AND scope_id IN (sqlc.slice('scope_ids'));

-- Durable submissions

-- name: DurableUpsertSubmission :exec
INSERT INTO durable_submission (
    id, conversation_id, request_id, kind, status, payload_json,
    notify_task_id, result_json, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE
SET status = EXCLUDED.status,
    payload_json = EXCLUDED.payload_json,
    notify_task_id = EXCLUDED.notify_task_id,
    result_json = EXCLUDED.result_json,
    updated_at_ms = EXCLUDED.updated_at_ms;

-- name: DurableInsertSubmission :exec
INSERT INTO durable_submission (
    id, conversation_id, request_id, kind, status, payload_json,
    notify_task_id, result_json, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?);

-- name: DurableGetSubmission :one
SELECT id, conversation_id, request_id, kind, status, payload_json,
       notify_task_id, result_json, created_at_ms, updated_at_ms
FROM durable_submission
WHERE id = ?
LIMIT 1;

-- name: DurableGetSubmissionByRequest :one
SELECT id, conversation_id, request_id, kind, status, payload_json,
       notify_task_id, result_json, created_at_ms, updated_at_ms
FROM durable_submission
WHERE conversation_id = ? AND request_id = ?
LIMIT 1;

-- name: DurableSetSubmissionStatus :exec
UPDATE durable_submission
SET status = ?, updated_at_ms = ?
WHERE id = ?;

-- name: DurableSettleSubmission :exec
UPDATE durable_submission
SET status = ?, result_json = ?, updated_at_ms = ?
WHERE id = ?;

-- name: DurableListExpiredSubmissionIDs :many
SELECT id
FROM durable_submission
WHERE status IN ('done', 'unanswered') AND updated_at_ms < ?
ORDER BY updated_at_ms ASC
LIMIT ?;

-- name: DurableDeleteSubmissionsByIDs :execrows
DELETE FROM durable_submission
WHERE id IN (sqlc.slice('ids'));

-- name: DurableListDistinctSubmissionConversationIDs :many
SELECT DISTINCT conversation_id
FROM durable_submission;

-- Durable tasks

-- name: DurableUpsertTask :exec
INSERT INTO durable_task (
    id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
    status, terminal_reason, restart_count, restart_limit, phase_name,
    checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
    wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE
SET conversation_id = EXCLUDED.conversation_id,
    owner_task_id = EXCLUDED.owner_task_id,
    dedup_key = EXCLUDED.dedup_key,
    kind = EXCLUDED.kind,
    is_model_task = EXCLUDED.is_model_task,
    status = EXCLUDED.status,
    terminal_reason = EXCLUDED.terminal_reason,
    restart_count = EXCLUDED.restart_count,
    restart_limit = EXCLUDED.restart_limit,
    phase_name = EXCLUDED.phase_name,
    checkpoint_json = EXCLUDED.checkpoint_json,
    wake_until_ms = EXCLUDED.wake_until_ms,
    wait_mode = EXCLUDED.wait_mode,
    wait_task_ids_json = EXCLUDED.wait_task_ids_json,
    wait_signal_name = EXCLUDED.wait_signal_name,
    memo_json = EXCLUDED.memo_json,
    result_json = EXCLUDED.result_json,
    error_text = EXCLUDED.error_text,
    updated_at_ms = EXCLUDED.updated_at_ms;

-- name: DurableInsertTask :exec
INSERT INTO durable_task (
    id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
    status, terminal_reason, restart_count, restart_limit, phase_name,
    checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
    wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DurableUpdateTask :execrows
UPDATE durable_task
SET status = ?,
    terminal_reason = ?,
    restart_count = ?,
    restart_limit = ?,
    phase_name = ?,
    checkpoint_json = ?,
    wake_until_ms = ?,
    wait_mode = ?,
    wait_task_ids_json = ?,
    wait_signal_name = ?,
    memo_json = ?,
    result_json = ?,
    error_text = ?,
    updated_at_ms = ?
WHERE id = ?;

-- name: DurableGetTask :one
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE id = ?
LIMIT 1;

-- name: DurableGetTaskByDedup :one
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE owner_task_id = ? AND dedup_key = ? AND dedup_key <> ''
LIMIT 1;

-- name: DurableListTasksByStatus :many
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE status = ?
ORDER BY created_at_ms ASC, id ASC;

-- name: DurableListActiveTaskOwners :many
SELECT owner_task_id
FROM durable_task
WHERE status <> 'terminal' AND owner_task_id <> '';

-- name: DurableListExpiredTerminalTaskIDs :many
SELECT id
FROM durable_task
WHERE status = 'terminal' AND updated_at_ms < ?
ORDER BY updated_at_ms ASC
LIMIT ?;

-- name: DurableDeleteTasksByIDs :execrows
DELETE FROM durable_task
WHERE id IN (sqlc.slice('ids'));

-- name: DurableListDistinctTaskConversationIDs :many
SELECT DISTINCT conversation_id
FROM durable_task;

-- Durable signals

-- name: DurableInsertSignalExplicit :exec
INSERT INTO durable_signal (
    id, insert_seq, task_id, signal_name, signal_key, payload_json,
    consumed, consumed_at_ms, created_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: DurableInsertSignalAutoSeq :one
INSERT INTO durable_signal (
    id, task_id, signal_name, signal_key, payload_json,
    insert_seq, consumed, consumed_at_ms, created_at_ms
) VALUES (
    ?, ?, ?, ?, ?,
    (SELECT COALESCE(MAX(insert_seq), 0) + 1 FROM durable_signal),
    FALSE, 0, ?
)
RETURNING id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms;

-- name: DurableGetSignalByKey :one
SELECT id, insert_seq, task_id, signal_name, signal_key, payload_json,
       consumed, consumed_at_ms, created_at_ms
FROM durable_signal
WHERE task_id = ? AND signal_name = ? AND signal_key = ?
LIMIT 1;

-- name: DurableListPendingSignals :many
SELECT id, insert_seq, task_id, signal_name, signal_key, payload_json,
       consumed, consumed_at_ms, created_at_ms
FROM durable_signal
WHERE task_id = ? AND signal_name = ? AND consumed = FALSE
ORDER BY insert_seq ASC;

-- name: DurableConsumeSignal :execrows
UPDATE durable_signal
SET consumed = TRUE, consumed_at_ms = ?
WHERE id = ? AND consumed = FALSE;

-- name: DurableConsumeFirstSignal :one
UPDATE durable_signal
SET consumed = TRUE, consumed_at_ms = ?
WHERE id IN (
    SELECT s.id
    FROM durable_signal s
    WHERE s.task_id = ? AND s.signal_name = ? AND s.consumed = FALSE
    ORDER BY s.insert_seq ASC
    LIMIT 1
)
RETURNING id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms;

-- name: DurableListExpiredSignalIDs :many
SELECT id
FROM durable_signal
WHERE consumed = TRUE
  AND ((consumed_at_ms > 0 AND consumed_at_ms < sqlc.arg('before_ms'))
       OR (consumed_at_ms = 0 AND created_at_ms < sqlc.arg('before_ms')))
ORDER BY insert_seq ASC
LIMIT sqlc.arg('limit');

-- name: DurableDeleteSignalsByIDs :execrows
DELETE FROM durable_signal
WHERE id IN (sqlc.slice('ids'));
