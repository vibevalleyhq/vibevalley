-- name: ConnectorDeleteInboundByConnector :exec
DELETE FROM connector_inbound
WHERE connector = $1;

-- name: ConnectorDropActiveOutbox :execrows
UPDATE connector_outbox
SET state = 'dropped',
    error = $1,
    locked_until = NULL
WHERE connector = $2
  AND state IN ('pending', 'processing');

-- name: ConnectorGetAccount :one
SELECT connector, secrets, user_id, pair_code, cursor,
       reply_context, last_inbound, paused_until, connected_at, channel_id
FROM connector_account
WHERE connector = $1
LIMIT 1;

-- name: ConnectorUpsertAccount :exec
INSERT INTO connector_account (
    connector, secrets, user_id, pair_code, cursor,
    reply_context, last_inbound, paused_until, connected_at, channel_id
)
VALUES ($1, $2, $3, $4, '', NULL, NULL, NULL, $5, NULL)
ON CONFLICT (connector) DO UPDATE
SET secrets = EXCLUDED.secrets,
    user_id = EXCLUDED.user_id,
    pair_code = EXCLUDED.pair_code,
    connected_at = EXCLUDED.connected_at,
    cursor = '',
    reply_context = NULL,
    last_inbound = NULL,
    paused_until = NULL;

-- name: ConnectorDeleteAccount :exec
DELETE FROM connector_account
WHERE connector = $1;

-- name: ConnectorSetPausedUntil :exec
UPDATE connector_account
SET paused_until = $1
WHERE connector = $2;

-- name: ConnectorMarkPairedAccount :exec
UPDATE connector_account
SET user_id = $1,
    pair_code = NULL,
    reply_context = $2,
    last_inbound = $3
WHERE connector = $4;

-- name: ConnectorMarkPairedInbound :exec
UPDATE connector_inbound
SET delivered = TRUE,
    body = ''
WHERE connector = $1 AND ext_id = $2;

-- name: ConnectorMarkReplied :exec
UPDATE connector_account
SET reply_context = $1,
    last_inbound = $2
WHERE connector = $3;

-- name: ConnectorSetChannel :exec
UPDATE connector_account
SET channel_id = $1
WHERE connector = $2;

-- name: ConnectorCountAccountsInChannel :one
SELECT COUNT(*)
FROM connector_account
WHERE channel_id = $1;

-- name: ConnectorAccountExists :one
SELECT COUNT(*)
FROM connector_account
WHERE connector = $1;

-- name: ConnectorInsertInboundIgnore :exec
INSERT INTO connector_inbound (
    connector, ext_id, from_id, body, reply, quoted, message_id, created_at, delivered
)
VALUES ($1, $2, $3, $4, $5, $6, NULL, $7, FALSE)
ON CONFLICT (connector, ext_id) DO NOTHING;

-- name: ConnectorSetCursor :exec
UPDATE connector_account
SET cursor = $1
WHERE connector = $2;

-- name: ConnectorListPendingInbound :many
SELECT ext_id, from_id, body, reply, quoted
FROM connector_inbound
WHERE connector = $1 AND delivered = FALSE
ORDER BY seq ASC;

-- name: ConnectorMarkInboundDelivered :exec
UPDATE connector_inbound
SET delivered = TRUE,
    body = '',
    message_id = $1
WHERE connector = $2 AND ext_id = $3;

-- name: ConnectorCountActiveOutgoingByMessage :one
SELECT COUNT(*)
FROM connector_outbox
WHERE connector = $1 AND message_id = $2 AND state <> 'dropped';

-- name: ConnectorInsertOutbox :exec
INSERT INTO connector_outbox (
    connector, message_id, body, meta, state, ext_id, error,
    created_at, available_at, sent_at, locked_until
)
VALUES ($1, $2, $3, $4, 'pending', NULL, NULL, $5, $6, NULL, NULL);

-- name: ConnectorListPendingOutgoing :many
SELECT seq, message_id, body, meta
FROM connector_outbox
WHERE connector = $1 AND state = 'pending'
ORDER BY seq ASC;

-- name: ConnectorListPendingOutgoingDue :many
SELECT seq, message_id, body, meta
FROM connector_outbox
WHERE connector = $1 AND state = 'pending' AND available_at <= $2
ORDER BY seq ASC;

-- name: ConnectorNextPendingOutgoingAt :one
SELECT available_at
FROM connector_outbox
WHERE connector = $1 AND state = 'pending'
ORDER BY available_at ASC, seq ASC
LIMIT 1;

-- name: ConnectorCountPendingOutbox :one
SELECT COUNT(*)
FROM connector_outbox
WHERE connector = $1 AND state IN ('pending', 'processing');

-- name: ConnectorClaimOutgoing :execrows
UPDATE connector_outbox
SET state = 'processing',
    locked_until = sqlc.arg('locked_until')
WHERE seq IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('seqs_json')::jsonb) AS v)
  AND (
      state = 'pending'
      OR (state = 'processing' AND (locked_until IS NULL OR locked_until <= sqlc.arg('at')))
  );

-- name: ConnectorReclaimExpiredOutbox :execrows
UPDATE connector_outbox
SET state = 'pending',
    locked_until = NULL
WHERE state = 'processing'
  AND (locked_until IS NULL OR locked_until <= $1);

-- name: ConnectorRecoverProcessingOutbox :execrows
UPDATE connector_outbox
SET state = 'pending',
    locked_until = NULL
WHERE state = 'processing';

-- name: ConnectorWithdrawOutgoing :exec
UPDATE connector_outbox
SET state = 'dropped',
    error = 'withdrawn',
    locked_until = NULL
WHERE message_id = $1 AND state = 'pending';

-- name: ConnectorWithdrawOutgoingByPrefix :execrows
UPDATE connector_outbox
SET state = 'dropped',
    error = 'withdrawn',
    locked_until = NULL
WHERE connector = $1
  AND state = 'pending'
  AND message_id LIKE $2 ESCAPE '\';

-- name: ConnectorMarkOutboxSent :exec
UPDATE connector_outbox
SET state = 'sent',
    sent_at = sqlc.arg('sent_at'),
    ext_id = sqlc.arg('ext_id'),
    error = NULL,
    locked_until = NULL
WHERE seq IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('seqs_json')::jsonb) AS v);

-- name: ConnectorMarkOutboxNotSent :exec
UPDATE connector_outbox
SET state = 'pending',
    locked_until = NULL,
    error = sqlc.arg('error')
WHERE seq IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('seqs_json')::jsonb) AS v)
  AND state IN ('pending', 'processing');

-- name: ConnectorFindOutboxMessageByExt :one
SELECT message_id
FROM connector_outbox
WHERE connector = $1 AND ext_id = $2
LIMIT 1;

-- name: ConnectorFindInboundMessageByExt :one
SELECT message_id
FROM connector_inbound
WHERE connector = $1 AND ext_id = $2 AND message_id IS NOT NULL
LIMIT 1;

-- name: ConnectorPruneInbound :exec
DELETE FROM connector_inbound
WHERE delivered = TRUE AND created_at < $1;

-- name: ConnectorPruneOutbox :exec
DELETE FROM connector_outbox
WHERE state NOT IN ('pending', 'processing') AND created_at < $1;

-- name: ConnectorListLatestActiveOutboxSeqs :many
SELECT seq
FROM connector_outbox
WHERE connector = $1 AND state IN ('pending', 'processing')
ORDER BY seq DESC
LIMIT $2;

-- name: ConnectorDropActiveOutboxBeforeSeq :execrows
UPDATE connector_outbox
SET state = 'dropped',
    error = $1,
    locked_until = NULL
WHERE connector = $2
  AND state IN ('pending', 'processing')
  AND seq < $3;

-- name: ConnectorDropStaleActiveOutbox :execrows
UPDATE connector_outbox
SET state = 'dropped',
    error = $1,
    locked_until = NULL
WHERE connector = $2
  AND state IN ('pending', 'processing')
  AND created_at < $3;
