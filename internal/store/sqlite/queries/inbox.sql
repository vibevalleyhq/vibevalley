-- Unified Actor Inbox queries (recipient_kind IN ('user', 'bot'))

-- name: InboxInsertDoNothing :exec
INSERT INTO inbox (
    id, idempotency_key, recipient_kind, recipient_id, kind,
    subject_kind, subject_id, trigger_id, sender_kind, sender_id, sender_name,
    title, body, payload_json, status, attempts, available_at, locked_until, result,
    created_at, settled_at
) VALUES (
    ?, ?, ?, ?, ?,
    ?, ?, ?, ?, ?, ?,
    ?, ?, ?, 'pending', 0, ?, NULL, NULL,
    ?, NULL
)
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: InboxGetByIdempotencyKey :one
SELECT id, idempotency_key, recipient_kind, recipient_id, kind,
       subject_kind, subject_id, trigger_id, sender_kind, sender_id, sender_name,
       title, body, payload_json, status, attempts, available_at, locked_until, result,
       created_at, settled_at
FROM inbox
WHERE idempotency_key = ?
LIMIT 1;

-- name: InboxClaimBotHead :one
UPDATE inbox
SET status = 'working',
    attempts = attempts + 1,
    locked_until = sqlc.arg('locked_until')
WHERE id = (
    SELECT i.id
    FROM inbox i
    WHERE i.recipient_kind = 'bot'
      AND i.recipient_id = sqlc.arg('recipient_id')
      AND i.subject_kind = sqlc.arg('subject_kind')
      AND i.subject_id = sqlc.arg('subject_id')
      AND i.status = 'pending'
      AND i.available_at <= sqlc.arg('now_ms')
    ORDER BY i.available_at ASC, i.created_at ASC, i.id ASC
    LIMIT 1
)
  AND status = 'pending'
  AND NOT EXISTS (
      SELECT 1 FROM inbox w
      WHERE w.recipient_kind = 'bot'
        AND w.recipient_id = sqlc.arg('recipient_id')
        AND w.subject_kind = sqlc.arg('subject_kind')
        AND w.subject_id = sqlc.arg('subject_id')
        AND w.status = 'working'
  )
RETURNING id, idempotency_key, recipient_kind, recipient_id, kind,
          subject_kind, subject_id, trigger_id, sender_kind, sender_id, sender_name,
          title, body, payload_json, status, attempts, available_at, locked_until, result,
          created_at, settled_at;

-- name: InboxListPendingDueInLane :many
SELECT id, idempotency_key, recipient_kind, recipient_id, kind,
       subject_kind, subject_id, trigger_id, sender_kind, sender_id, sender_name,
       title, body, payload_json, status, attempts, available_at, locked_until, result,
       created_at, settled_at
FROM inbox
WHERE recipient_kind = 'bot'
  AND recipient_id = sqlc.arg('recipient_id')
  AND subject_kind = sqlc.arg('subject_kind')
  AND subject_id = sqlc.arg('subject_id')
  AND status = 'pending'
  AND available_at <= sqlc.arg('now_ms')
ORDER BY available_at ASC, created_at ASC, id ASC
LIMIT sqlc.arg('limit_n');

-- name: InboxListPendingBotLanes :many
SELECT DISTINCT recipient_id, subject_kind, subject_id
FROM inbox
WHERE recipient_kind = 'bot'
  AND status = 'pending'
  AND available_at <= ?
ORDER BY recipient_id ASC, subject_kind ASC, subject_id ASC;

-- name: InboxRecoverExpiredToPending :execrows
UPDATE inbox
SET status = 'pending',
    locked_until = NULL,
    available_at = sqlc.arg('next_available_at')
WHERE recipient_kind = 'bot'
  AND status = 'working'
  AND attempts < sqlc.arg('max_attempts')
  AND (locked_until IS NULL OR locked_until <= sqlc.arg('now_ms'));

-- name: InboxFailExpiredLeases :execrows
UPDATE inbox
SET status = 'failed',
    locked_until = NULL,
    result = 'lease expired after max attempts',
    settled_at = sqlc.arg('now_ms')
WHERE recipient_kind = 'bot'
  AND status = 'working'
  AND attempts >= sqlc.arg('max_attempts')
  AND (locked_until IS NULL OR locked_until <= sqlc.arg('now_ms'));

-- name: InboxSettleByIDs :execrows
UPDATE inbox
SET status = sqlc.arg('status'),
    result = sqlc.arg('result'),
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE id IN (sqlc.slice('ids'))
  AND status IN ('pending', 'working');

-- name: InboxRescheduleBotBatch :execrows
UPDATE inbox
SET status = 'pending',
    available_at = sqlc.arg('available_at'),
    locked_until = NULL,
    result = sqlc.arg('last_error')
WHERE id IN (sqlc.slice('ids'))
  AND status IN ('pending', 'working');

-- name: InboxCancelPendingByTrigger :execrows
UPDATE inbox
SET status = 'cancelled',
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE trigger_id = sqlc.arg('trigger_id')
  AND status = 'pending';

-- name: InboxCancelPendingBySubject :execrows
UPDATE inbox
SET status = 'cancelled',
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE subject_kind = sqlc.arg('subject_kind')
  AND subject_id = sqlc.arg('subject_id')
  AND status = 'pending';

-- name: InboxCancelPendingBySubjectAndBot :execrows
UPDATE inbox
SET status = 'cancelled',
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE recipient_kind = 'bot'
  AND recipient_id = sqlc.arg('recipient_id')
  AND subject_kind = sqlc.arg('subject_kind')
  AND subject_id = sqlc.arg('subject_id')
  AND status = 'pending';

-- name: InboxSettleBySubjectAndKinds :execrows
UPDATE inbox
SET status = sqlc.arg('status'),
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE recipient_kind = sqlc.arg('recipient_kind')
  AND recipient_id = sqlc.arg('recipient_id')
  AND subject_kind = sqlc.arg('subject_kind')
  AND subject_id = sqlc.arg('subject_id')
  AND kind IN (sqlc.slice('kinds'))
  AND status IN ('pending', 'working');

-- name: InboxSettleByIdempotencyKey :execrows
UPDATE inbox
SET status = sqlc.arg('status'),
    result = sqlc.arg('result'),
    locked_until = NULL,
    settled_at = sqlc.arg('settled_at')
WHERE idempotency_key = sqlc.arg('idempotency_key')
  AND status IN ('pending', 'working');

-- name: InboxListActiveForUser :many
SELECT id, idempotency_key, recipient_kind, recipient_id, kind,
       subject_kind, subject_id, trigger_id, sender_kind, sender_id, sender_name,
       title, body, payload_json, status, attempts, available_at, locked_until, result,
       created_at, settled_at
FROM inbox
WHERE recipient_kind = 'user'
  AND recipient_id = ?
  AND status = 'pending'
ORDER BY created_at DESC, id DESC
LIMIT ?;

-- name: InboxListPrunableSettledIDs :many
SELECT id
FROM inbox
WHERE status IN ('done', 'cancelled', 'failed')
  AND settled_at IS NOT NULL
  AND settled_at < ?
ORDER BY settled_at ASC, id ASC
LIMIT ?;

-- name: InboxDeleteByIDs :execrows
DELETE FROM inbox
WHERE id IN (sqlc.slice('ids'));
