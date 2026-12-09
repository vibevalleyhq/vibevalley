-- name: RemoteInsertDevice :exec
INSERT INTO remote_device (
    id, name, platform, token_hash, scope,
    created_at, last_seen_at, expires_at, revoked_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: RemoteFindDeviceByTokenHash :one
SELECT id, name, platform, token_hash, scope, created_at, last_seen_at, expires_at, revoked_at
FROM remote_device
WHERE token_hash = $1
LIMIT 1;

-- name: RemoteFindDeviceByID :one
SELECT id, name, platform, token_hash, scope, created_at, last_seen_at, expires_at, revoked_at
FROM remote_device
WHERE id = $1
LIMIT 1;

-- name: RemoteListDevices :many
SELECT id, name, platform, token_hash, scope, created_at, last_seen_at, expires_at, revoked_at
FROM remote_device
ORDER BY created_at DESC, id DESC;

-- name: RemoteTouchDeviceLastSeen :exec
UPDATE remote_device
SET last_seen_at = $1
WHERE id = $2;

-- name: RemoteRotateDeviceToken :exec
UPDATE remote_device
SET token_hash = $1,
    expires_at = $2,
    last_seen_at = $3
WHERE id = $4 AND revoked_at IS NULL;

-- name: RemoteRevokeDevice :exec
UPDATE remote_device
SET revoked_at = $1
WHERE id = $2 AND revoked_at IS NULL;
