-- name: UserEnsureSelf :exec
INSERT INTO app_user (id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at)
VALUES ('self', 'self', 'You', NULL, NULL, NULL, 'owner', 'active', ?, ?)
ON CONFLICT (id) DO NOTHING;

-- name: UserInsert :exec
INSERT INTO app_user (id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UserGetByID :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE id = ?;

-- name: UserGetByHandle :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE LOWER(handle) = LOWER(?);

-- name: UserGetByEmail :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE email IS NOT NULL AND LOWER(email) = LOWER(?);

-- name: UserGetByHandleOrEmail :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE LOWER(handle) = LOWER(sqlc.arg('login'))
   OR (email IS NOT NULL AND LOWER(email) = LOWER(sqlc.arg('login')))
LIMIT 1;

-- name: UserListAll :many
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
ORDER BY created_at ASC, id ASC;

-- name: UserCountActiveTeamOwners :one
SELECT COUNT(*)
FROM app_user
WHERE role = 'owner' AND status = 'active' AND id <> 'self';

-- name: UserCountActiveOwners :one
SELECT COUNT(*)
FROM app_user
WHERE role = 'owner' AND status = 'active';

-- name: UserUpdateProfile :execrows
UPDATE app_user
SET display_name = ?, email = ?, avatar_url = ?, updated_at = ?
WHERE id = ?;

-- name: UserUpdateRoleStatus :execrows
UPDATE app_user
SET role = ?, status = ?, display_name = ?, email = ?, updated_at = ?
WHERE id = ?;

-- name: UserUpdatePasswordHash :execrows
UPDATE app_user
SET password_hash = ?, updated_at = ?
WHERE id = ?;

-- External identity bindings

-- name: UserUpsertIdentity :exec
INSERT INTO user_identity (provider, subject, user_id, email, profile_json, created_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (provider, subject) DO UPDATE SET
    user_id = EXCLUDED.user_id,
    email = EXCLUDED.email,
    profile_json = EXCLUDED.profile_json;

-- name: UserGetIdentity :one
SELECT provider, subject, user_id, email, profile_json, created_at
FROM user_identity
WHERE provider = ? AND subject = ?;

-- name: UserListIdentitiesByUser :many
SELECT provider, subject, user_id, email, profile_json, created_at
FROM user_identity
WHERE user_id = ?
ORDER BY created_at ASC;

-- name: UserDeleteIdentity :execrows
DELETE FROM user_identity
WHERE provider = ? AND subject = ?;

-- Bearer tokens (sessions + PATs)

-- name: UserInsertToken :exec
INSERT INTO user_token (id, user_id, kind, name, platform, token_hash, token_prefix, scope, created_at, last_used_at, expires_at, revoked_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UserGetTokenAuthByHash :one
SELECT
    t.id,
    t.user_id,
    t.kind,
    t.name,
    t.platform,
    t.token_prefix,
    t.scope,
    t.created_at,
    t.last_used_at,
    t.expires_at,
    t.revoked_at,
    u.handle,
    u.display_name,
    u.email,
    u.avatar_url,
    u.role,
    u.status
FROM user_token t
INNER JOIN app_user u ON u.id = t.user_id
WHERE t.token_hash = ?;

-- name: UserListTokensByUser :many
SELECT id, user_id, kind, name, platform, token_hash, token_prefix, scope, created_at, last_used_at, expires_at, revoked_at
FROM user_token
WHERE user_id = ?
ORDER BY created_at DESC, id DESC;

-- name: UserTouchTokenLastUsed :exec
UPDATE user_token
SET last_used_at = ?
WHERE id = ?;

-- name: UserRevokeTokenByID :execrows
UPDATE user_token
SET revoked_at = ?
WHERE id = ? AND user_id = ? AND revoked_at IS NULL;

-- name: UserRevokeTokenByHash :execrows
UPDATE user_token
SET revoked_at = ?
WHERE token_hash = ? AND revoked_at IS NULL;

-- name: UserRevokeAllUserTokens :execrows
UPDATE user_token
SET revoked_at = ?
WHERE user_id = ? AND revoked_at IS NULL;

-- name: UserRevokeOtherSessions :execrows
UPDATE user_token
SET revoked_at = ?
WHERE user_id = ? AND kind = 'session' AND id <> ? AND revoked_at IS NULL;

-- Invites

-- name: UserInsertInvite :exec
INSERT INTO user_invite (code, role, created_by, max_uses, used_count, expires_at, revoked_at, created_at)
VALUES (?, ?, ?, ?, 0, ?, NULL, ?);

-- name: UserGetInvite :one
SELECT code, role, created_by, max_uses, used_count, expires_at, revoked_at, created_at
FROM user_invite
WHERE code = ?;

-- name: UserListInvites :many
SELECT code, role, created_by, max_uses, used_count, expires_at, revoked_at, created_at
FROM user_invite
ORDER BY created_at DESC, code ASC;

-- name: UserConsumeInvite :execrows
UPDATE user_invite
SET used_count = used_count + 1
WHERE code = sqlc.arg('code')
  AND revoked_at IS NULL
  AND (expires_at IS NULL OR expires_at > sqlc.arg('now_ms'))
  AND (max_uses = 0 OR used_count < max_uses);

-- name: UserRevokeInvite :execrows
UPDATE user_invite
SET revoked_at = ?
WHERE code = ? AND revoked_at IS NULL;

-- Channel visibility policies & active membership

-- name: ChannelPolicyUpsert :exec
INSERT INTO channel_policy (channel_id, visibility, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (channel_id) DO UPDATE SET
    visibility = EXCLUDED.visibility,
    updated_at = EXCLUDED.updated_at;

-- name: ChannelPolicyGet :one
SELECT channel_id, visibility, created_by, created_at, updated_at
FROM channel_policy
WHERE channel_id = ?;

-- name: ChannelPolicyListAll :many
SELECT channel_id, visibility, created_by, created_at, updated_at
FROM channel_policy;

-- name: ChannelPolicyDelete :exec
DELETE FROM channel_policy
WHERE channel_id = ?;

-- name: ChannelParticipantIsActive :one
SELECT 1
FROM channel_participant
WHERE channel_id = ? AND participant_id = ? AND left_at IS NULL
LIMIT 1;

-- name: ChannelParticipantListActiveByChannel :many
SELECT participant_id
FROM channel_participant
WHERE channel_id = ? AND left_at IS NULL
ORDER BY joined_at ASC, participant_id ASC;

-- name: ChannelParticipantListActiveByParticipant :many
SELECT channel_id
FROM channel_participant
WHERE participant_id = ? AND left_at IS NULL;

-- name: ChannelParticipantLeave :execrows
UPDATE channel_participant
SET left_at = ?
WHERE channel_id = ? AND participant_id = ? AND left_at IS NULL;
