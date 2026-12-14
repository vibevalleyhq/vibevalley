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

-- name: DurableGetConversation :one
SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
       provider_affinity, metadata_json, created_at_ms, updated_at_ms
FROM durable_conversation
WHERE id = ?
LIMIT 1;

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

-- name: DurableGetSubmissionByRequest :one
SELECT id, conversation_id, request_id, kind, status, payload_json,
       notify_task_id, result_json, created_at_ms, updated_at_ms
FROM durable_submission
WHERE conversation_id = ? AND request_id = ?
LIMIT 1;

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

-- name: DurableGetTask :one
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE id = ?
LIMIT 1;

-- name: DurableListTasksByStatus :many
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE status = ?
ORDER BY created_at_ms ASC, id ASC;

-- name: DurableInsertSignalExplicit :exec
INSERT INTO durable_signal (
    id, insert_seq, task_id, signal_name, signal_key, payload_json,
    consumed, consumed_at_ms, created_at_ms
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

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

