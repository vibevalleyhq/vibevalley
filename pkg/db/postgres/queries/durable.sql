-- Durable conversations

-- name: DurableUpsertConversation :exec
INSERT INTO durable_conversation (
    id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
    provider_affinity, metadata_json, created_at_ms, updated_at_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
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
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: DurableGetConversation :one
SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
       provider_affinity, metadata_json, created_at_ms, updated_at_ms
FROM durable_conversation
WHERE id = $1
LIMIT 1;

-- name: DurableListAllConversations :many
SELECT id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
       provider_affinity, metadata_json, created_at_ms, updated_at_ms
FROM durable_conversation;

-- name: DurableAdvanceConversationSequence :one
UPDATE durable_conversation
SET next_seq = next_seq + 1, updated_at_ms = $1
WHERE id = $2
RETURNING id, owner_task_id, parent_id, fork_entry_seq, head_seq, next_seq,
          provider_affinity, metadata_json, created_at_ms, updated_at_ms;

-- name: DurableSetConversationHead :exec
UPDATE durable_conversation
SET head_seq = $1
WHERE id = $2;

-- name: DurableResetConversationHead :exec
UPDATE durable_conversation
SET head_seq = next_seq
WHERE id = $1;

-- name: DurableDeleteConversationsByIDs :execrows
DELETE FROM durable_conversation
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- Durable entries

-- name: DurableInsertEntry :exec
INSERT INTO durable_entry (conversation_id, seq, kind, payload_json, created_at_ms)
VALUES ($1, $2, $3, $4, $5);

-- name: DurableListEntriesAfter :many
SELECT conversation_id, seq, kind, payload_json, created_at_ms
FROM durable_entry
WHERE conversation_id = $1 AND seq > $2
ORDER BY seq ASC;

-- name: DurableListEntriesAfterLimit :many
SELECT conversation_id, seq, kind, payload_json, created_at_ms
FROM durable_entry
WHERE conversation_id = $1 AND seq > $2
ORDER BY seq ASC
LIMIT $3;

-- name: DurableListPrunableEntrySeqs :many
SELECT seq
FROM durable_entry
WHERE conversation_id = $1 AND seq < $2 AND created_at_ms < $3
ORDER BY seq ASC
LIMIT $4;

-- name: DurableDeleteEntriesBySeqs :execrows
DELETE FROM durable_entry
WHERE conversation_id = sqlc.arg('conversation_id')
  AND seq IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('seqs_json')::jsonb) AS v);

-- name: DurableDeleteEntriesByConversationIDs :execrows
DELETE FROM durable_entry
WHERE conversation_id IN (SELECT jsonb_array_elements_text(sqlc.arg('conversation_ids_json')::jsonb));

-- Durable documents

-- name: DurableGetDocument :one
SELECT scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms
FROM durable_document
WHERE scope_kind = $1 AND scope_id = $2 AND doc_kind = $3
LIMIT 1;

-- name: DurableInsertDocument :exec
INSERT INTO durable_document (scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms)
VALUES ($1, $2, $3, 1, $4, $5);

-- name: DurableUpdateDocumentCAS :one
UPDATE durable_document
SET rev = rev + 1, state_json = $1, updated_at_ms = $2
WHERE scope_kind = $3 AND scope_id = $4 AND doc_kind = $5 AND rev = $6
RETURNING rev;

-- name: DurableDocumentExists :one
SELECT 1
FROM durable_document
WHERE scope_kind = $1 AND scope_id = $2 AND doc_kind = $3
LIMIT 1;

-- name: DurableUpsertDocument :one
INSERT INTO durable_document (scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms)
VALUES ($1, $2, $3, 1, $4, $5)
ON CONFLICT (scope_kind, scope_id, doc_kind) DO UPDATE
SET rev = durable_document.rev + 1,
    state_json = EXCLUDED.state_json,
    updated_at_ms = EXCLUDED.updated_at_ms
RETURNING scope_kind, scope_id, doc_kind, rev, state_json, updated_at_ms;

-- name: DurableDeleteDocument :exec
DELETE FROM durable_document
WHERE scope_kind = $1 AND scope_id = $2 AND doc_kind = $3;

-- name: DurableListActiveDocumentScopeIDs :many
SELECT DISTINCT scope_id
FROM durable_document
WHERE scope_kind = $1 AND updated_at_ms >= $2;

-- name: DurableDeleteDocumentsByScopeIDs :execrows
DELETE FROM durable_document
WHERE scope_kind = sqlc.arg('scope_kind')
  AND scope_id IN (SELECT jsonb_array_elements_text(sqlc.arg('scope_ids_json')::jsonb));

-- Durable submissions

-- name: DurableUpsertSubmission :exec
INSERT INTO durable_submission (
    id, conversation_id, request_id, kind, status, payload_json,
    notify_task_id, result_json, created_at_ms, updated_at_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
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
) VALUES ($1, $2, $3, $4, 'queued', $5, $6, $7, $8, $9);

-- name: DurableGetSubmission :one
SELECT id, conversation_id, request_id, kind, status, payload_json,
       notify_task_id, result_json, created_at_ms, updated_at_ms
FROM durable_submission
WHERE id = $1
LIMIT 1;

-- name: DurableGetSubmissionByRequest :one
SELECT id, conversation_id, request_id, kind, status, payload_json,
       notify_task_id, result_json, created_at_ms, updated_at_ms
FROM durable_submission
WHERE conversation_id = $1 AND request_id = $2
LIMIT 1;

-- name: DurableSetSubmissionStatus :exec
UPDATE durable_submission
SET status = $1, updated_at_ms = $2
WHERE id = $3;

-- name: DurableSettleSubmission :exec
UPDATE durable_submission
SET status = $1, result_json = $2, updated_at_ms = $3
WHERE id = $4;

-- name: DurableListExpiredSubmissionIDs :many
SELECT id
FROM durable_submission
WHERE status IN ('done', 'unanswered') AND updated_at_ms < $1
ORDER BY updated_at_ms ASC
LIMIT $2;

-- name: DurableDeleteSubmissionsByIDs :execrows
DELETE FROM durable_submission
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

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
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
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
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21);

-- name: DurableUpdateTask :execrows
UPDATE durable_task
SET status = $1,
    terminal_reason = $2,
    restart_count = $3,
    restart_limit = $4,
    phase_name = $5,
    checkpoint_json = $6,
    wake_until_ms = $7,
    wait_mode = $8,
    wait_task_ids_json = $9,
    wait_signal_name = $10,
    memo_json = $11,
    result_json = $12,
    error_text = $13,
    updated_at_ms = $14
WHERE id = $15;

-- name: DurableGetTask :one
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE id = $1
LIMIT 1;

-- name: DurableGetTaskByDedup :one
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE owner_task_id = $1 AND dedup_key = $2 AND dedup_key <> ''
LIMIT 1;

-- name: DurableListTasksByStatus :many
SELECT id, conversation_id, owner_task_id, dedup_key, kind, is_model_task,
       status, terminal_reason, restart_count, restart_limit, phase_name,
       checkpoint_json, wake_until_ms, wait_mode, wait_task_ids_json,
       wait_signal_name, memo_json, result_json, error_text, created_at_ms, updated_at_ms
FROM durable_task
WHERE status = $1
ORDER BY created_at_ms ASC, id ASC;

-- name: DurableListActiveTaskOwners :many
SELECT owner_task_id
FROM durable_task
WHERE status <> 'terminal' AND owner_task_id <> '';

-- name: DurableListExpiredTerminalTaskIDs :many
SELECT id
FROM durable_task
WHERE status = 'terminal' AND updated_at_ms < $1
ORDER BY updated_at_ms ASC
LIMIT $2;

-- name: DurableDeleteTasksByIDs :execrows
DELETE FROM durable_task
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: DurableListDistinctTaskConversationIDs :many
SELECT DISTINCT conversation_id
FROM durable_task;

-- Durable signals

-- name: DurableAcquireSignalSeqLock :exec
SELECT pg_advisory_xact_lock($1::bigint);

-- name: DurableInsertSignalExplicit :exec
INSERT INTO durable_signal (
    id, insert_seq, task_id, signal_name, signal_key, payload_json,
    consumed, consumed_at_ms, created_at_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: DurableInsertSignalAutoSeq :one
INSERT INTO durable_signal (
    id, task_id, signal_name, signal_key, payload_json,
    insert_seq, consumed, consumed_at_ms, created_at_ms
) VALUES (
    $1, $2, $3, $4, $5,
    (SELECT COALESCE(MAX(insert_seq), 0) + 1 FROM durable_signal),
    FALSE, 0, $6
)
RETURNING id, insert_seq, task_id, signal_name, signal_key, payload_json, consumed, consumed_at_ms, created_at_ms;

-- name: DurableGetSignalByKey :one
SELECT id, insert_seq, task_id, signal_name, signal_key, payload_json,
       consumed, consumed_at_ms, created_at_ms
FROM durable_signal
WHERE task_id = $1 AND signal_name = $2 AND signal_key = $3
LIMIT 1;

-- name: DurableListPendingSignals :many
SELECT id, insert_seq, task_id, signal_name, signal_key, payload_json,
       consumed, consumed_at_ms, created_at_ms
FROM durable_signal
WHERE task_id = $1 AND signal_name = $2 AND consumed = FALSE
ORDER BY insert_seq ASC;

-- name: DurableConsumeSignal :execrows
UPDATE durable_signal
SET consumed = TRUE, consumed_at_ms = $1
WHERE id = $2 AND consumed = FALSE;

-- name: DurableConsumeFirstSignal :one
UPDATE durable_signal
SET consumed = TRUE, consumed_at_ms = $1
WHERE id IN (
    SELECT s.id
    FROM durable_signal s
    WHERE s.task_id = $2 AND s.signal_name = $3 AND s.consumed = FALSE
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
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));
