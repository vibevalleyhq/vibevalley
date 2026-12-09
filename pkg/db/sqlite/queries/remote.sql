-- name: RemoteInsertDevice :exec
INSERT INTO remote_device (
    id, name, platform, token_hash, scope,
    created_at, last_seen_at, expires_at, revoked_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: RemoteFindDeviceByTokenHash :one
SELECT id, name, platform, token_hash, scope, created_at, last_seen_at, expires_at, revoked_at
FROM remote_device
WHERE token_hash = ?
LIMIT 1;

-- name: RemoteFindDeviceByID :one
SELECT id, name, platform, token_hash, scope, created_at, last_seen_at, expires_at, revoked_at
FROM remote_device
WHERE id = ?
LIMIT 1;

-- name: RemoteListDevices :many
SELECT id, name, platform, token_hash, scope, created_at, last_seen_at, expires_at, revoked_at
FROM remote_device
ORDER BY created_at DESC, id DESC;

-- name: RemoteTouchDeviceLastSeen :exec
UPDATE remote_device
SET last_seen_at = ?
WHERE id = ?;

-- name: RemoteRotateDeviceToken :exec
UPDATE remote_device
SET token_hash = ?,
    expires_at = ?,
    last_seen_at = ?
WHERE id = ? AND revoked_at IS NULL;

-- name: RemoteRevokeDevice :exec
UPDATE remote_device
SET revoked_at = ?
WHERE id = ? AND revoked_at IS NULL;
