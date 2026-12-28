-- name: ConnectorDeleteInboundByConnector :exec
DELETE FROM connector_inbound
WHERE connector = ?;

-- name: ConnectorGetAccount :one
SELECT connector, secrets, user_id, pair_code, cursor,
       reply_context, last_inbound, paused_until, connected_at, channel_id
FROM connector_account
WHERE connector = ?
LIMIT 1;

-- name: ConnectorUpsertAccount :exec
INSERT INTO connector_account (
    connector, secrets, user_id, pair_code, cursor,
    reply_context, last_inbound, paused_until, connected_at, channel_id
)
VALUES (?, ?, ?, ?, '', NULL, NULL, NULL, ?, NULL)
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
WHERE connector = ?;

-- name: ConnectorSetPausedUntil :exec
UPDATE connector_account
SET paused_until = ?
WHERE connector = ?;

-- name: ConnectorMarkReplied :exec
UPDATE connector_account
SET reply_context = ?,
    last_inbound = ?
WHERE connector = ?;

-- name: ConnectorSetChannel :exec
UPDATE connector_account
SET channel_id = ?
WHERE connector = ?;

-- name: ConnectorAccountExists :one
SELECT COUNT(*)
FROM connector_account
WHERE connector = ?;

-- name: ConnectorInsertInboundIgnore :exec
INSERT INTO connector_inbound (
    connector, ext_id, from_id, body, reply, quoted, message_id, created_at, delivered
)
VALUES (?, ?, ?, ?, ?, ?, NULL, ?, FALSE)
ON CONFLICT (connector, ext_id) DO NOTHING;

-- name: ConnectorSetCursor :exec
UPDATE connector_account
SET cursor = ?
WHERE connector = ?;

-- name: ConnectorListPendingInbound :many
SELECT ext_id, from_id, body, reply, quoted
FROM connector_inbound
WHERE connector = ? AND delivered = FALSE
ORDER BY seq ASC;

-- name: ConnectorMarkInboundDelivered :exec
UPDATE connector_inbound
SET delivered = TRUE,
    body = '',
    message_id = ?
WHERE connector = ? AND ext_id = ?;

-- name: ConnectorFindInboundMessageByExt :one
SELECT message_id
FROM connector_inbound
WHERE connector = ? AND ext_id = ? AND message_id IS NOT NULL
LIMIT 1;

-- name: ConnectorPruneInbound :exec
DELETE FROM connector_inbound
WHERE delivered = TRUE AND created_at < ?;
