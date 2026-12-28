-- Unified transactional outbox queries

-- name: OutboxInsertDoNothing :exec
INSERT INTO outbox (
    id, topic, idempotency_key, payload_json, ext_id,
    status, attempts, available_at, locked_until, last_error, created_at, settled_at
) VALUES (
    ?, ?, ?, ?, NULL,
    'pending', 0, ?, NULL, NULL, ?, NULL
)
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: OutboxGetByIdempotencyKey :one
SELECT id, topic, idempotency_key, payload_json, ext_id,
       status, attempts, available_at, locked_until, last_error, created_at, settled_at
FROM outbox
WHERE idempotency_key = ?
LIMIT 1;

-- name: OutboxListAll :many
SELECT id, topic, idempotency_key, payload_json, ext_id,
       status, attempts, available_at, locked_until, last_error, created_at, settled_at
FROM outbox
ORDER BY created_at ASC, id ASC;

-- name: OutboxListDueByTopic :many
SELECT id, topic, idempotency_key, payload_json, ext_id,
       status, attempts, available_at, locked_until, last_error, created_at, settled_at
FROM outbox
WHERE topic = ?
  AND status = 'pending'
  AND available_at <= ?
ORDER BY available_at ASC, created_at ASC, id ASC
LIMIT ?;

-- name: OutboxListDue :many
SELECT id, topic, idempotency_key, payload_json, ext_id,
       status, attempts, available_at, locked_until, last_error, created_at, settled_at
FROM outbox
WHERE status = 'pending'
  AND available_at <= ?
ORDER BY available_at ASC, created_at ASC, id ASC
LIMIT ?;

-- name: OutboxClaimByIDs :execrows
UPDATE outbox
SET status = 'processing',
    attempts = attempts + 1,
    locked_until = sqlc.arg('locked_until')
WHERE id IN (sqlc.slice('ids'))
  AND (
      status = 'pending'
      OR (status = 'processing' AND (locked_until IS NULL OR locked_until <= sqlc.arg('now_ms')))
  );

-- name: OutboxComplete :exec
UPDATE outbox
SET status = 'done',
    ext_id = COALESCE(sqlc.arg('ext_id'), ext_id),
    last_error = NULL,
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE id = sqlc.arg('id');

-- name: OutboxCompleteByIDs :exec
UPDATE outbox
SET status = 'done',
    ext_id = COALESCE(sqlc.arg('ext_id'), ext_id),
    last_error = NULL,
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE id IN (sqlc.slice('ids'));

-- name: OutboxReschedule :exec
UPDATE outbox
SET status = 'pending',
    available_at = ?,
    last_error = ?,
    locked_until = NULL
WHERE id = ?;

-- name: OutboxRescheduleByIDs :exec
UPDATE outbox
SET status = 'pending',
    last_error = sqlc.arg('last_error'),
    locked_until = NULL
WHERE id IN (sqlc.slice('ids'))
  AND status IN ('pending', 'processing');

-- name: OutboxFail :exec
UPDATE outbox
SET status = 'failed',
    last_error = ?,
    locked_until = NULL,
    settled_at = ?
WHERE id = ?;

-- name: OutboxFailActiveByTopic :execrows
UPDATE outbox
SET status = 'failed',
    last_error = ?,
    locked_until = NULL,
    settled_at = ?
WHERE topic = ?
  AND status IN ('pending', 'processing');

-- name: OutboxRecoverProcessingByTopic :execrows
UPDATE outbox
SET status = 'pending',
    locked_until = NULL
WHERE topic = ?
  AND status = 'processing';

-- name: OutboxRecoverAllProcessing :execrows
UPDATE outbox
SET status = 'pending',
    locked_until = NULL
WHERE status = 'processing';

-- name: OutboxReclaimExpiredLeases :execrows
UPDATE outbox
SET status = 'pending',
    locked_until = NULL
WHERE status = 'processing'
  AND (locked_until IS NULL OR locked_until <= ?);

-- name: OutboxCountPendingByTopic :one
SELECT COUNT(*)
FROM outbox
WHERE topic = ?
  AND status IN ('pending', 'processing');

-- name: OutboxNextPendingAtByTopic :one
SELECT available_at
FROM outbox
WHERE topic = ?
  AND status = 'pending'
ORDER BY available_at ASC, created_at ASC, id ASC
LIMIT 1;

-- name: OutboxFindByExtID :one
SELECT payload_json
FROM outbox
WHERE topic = ?
  AND ext_id = ?
LIMIT 1;

-- name: OutboxCountActiveByTopicKeyPrefix :one
SELECT COUNT(*)
FROM outbox
WHERE topic = ?
  AND idempotency_key LIKE ?
  AND status <> 'failed';

-- name: OutboxListLatestActiveIDsByTopic :many
SELECT id, created_at
FROM outbox
WHERE topic = ?
  AND status IN ('pending', 'processing')
ORDER BY created_at DESC, id DESC
LIMIT ?;

-- name: OutboxListActiveIDsOlderThan :many
SELECT id
FROM outbox
WHERE topic = ?
  AND status IN ('pending', 'processing')
  AND created_at < ?;

-- name: OutboxFailByIDs :execrows
UPDATE outbox
SET status = 'failed',
    last_error = sqlc.arg('last_error'),
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE id IN (sqlc.slice('ids'))
  AND status IN ('pending', 'processing');

-- name: OutboxListPrunableSettledIDs :many
SELECT id
FROM outbox
WHERE status IN ('done', 'failed')
  AND settled_at IS NOT NULL
  AND settled_at < ?
ORDER BY settled_at ASC, id ASC
LIMIT ?;

-- name: OutboxDeleteByIDs :execrows
DELETE FROM outbox
WHERE id IN (sqlc.slice('ids'));
