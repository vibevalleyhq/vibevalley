-- name: UserEnsureSelf :exec
INSERT INTO app_user (id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at)
VALUES ('self', 'self', 'You', NULL, NULL, NULL, 'owner', 'active', $1, $2)
ON CONFLICT (id) DO NOTHING;

-- name: UserInsert :exec
INSERT INTO app_user (id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: UserGetByID :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE id = $1;

-- name: UserGetByHandle :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE LOWER(handle) = LOWER($1);

-- name: UserGetByEmail :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE email IS NOT NULL AND LOWER(email) = LOWER($1);

-- name: UserGetByHandleOrEmail :one
SELECT id, handle, display_name, email, avatar_url, password_hash, role, status, created_at, updated_at
FROM app_user
WHERE LOWER(handle) = LOWER(sqlc.arg('login')::text)
   OR (email IS NOT NULL AND LOWER(email) = LOWER(sqlc.arg('login')::text))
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
SET display_name = $1, email = $2, avatar_url = $3, updated_at = $4
WHERE id = $5;

-- name: UserUpdateRoleStatus :execrows
UPDATE app_user
SET role = $1, status = $2, display_name = $3, email = $4, updated_at = $5
WHERE id = $6;

-- name: UserUpdatePasswordHash :execrows
UPDATE app_user
SET password_hash = $1, updated_at = $2
WHERE id = $3;

-- External identity bindings

-- name: UserUpsertIdentity :exec
INSERT INTO user_identity (provider, subject, user_id, email, profile_json, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (provider, subject) DO UPDATE SET
    user_id = EXCLUDED.user_id,
    email = EXCLUDED.email,
    profile_json = EXCLUDED.profile_json;

-- name: UserGetIdentity :one
SELECT provider, subject, user_id, email, profile_json, created_at
FROM user_identity
WHERE provider = $1 AND subject = $2;

-- name: UserListIdentitiesByUser :many
SELECT provider, subject, user_id, email, profile_json, created_at
FROM user_identity
WHERE user_id = $1
ORDER BY created_at ASC;

-- name: UserDeleteIdentity :execrows
DELETE FROM user_identity
WHERE provider = $1 AND subject = $2;

-- Bearer tokens (sessions + PATs)

-- name: UserInsertToken :exec
INSERT INTO user_token (id, user_id, kind, name, platform, token_hash, token_prefix, scope, created_at, last_used_at, expires_at, revoked_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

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
WHERE t.token_hash = $1;

-- name: UserListTokensByUser :many
SELECT id, user_id, kind, name, platform, token_hash, token_prefix, scope, created_at, last_used_at, expires_at, revoked_at
FROM user_token
WHERE user_id = $1
ORDER BY created_at DESC, id DESC;

-- name: UserTouchTokenLastUsed :exec
UPDATE user_token
SET last_used_at = $1
WHERE id = $2;

-- name: UserRevokeTokenByID :execrows
UPDATE user_token
SET revoked_at = $1
WHERE id = $2 AND user_id = $3 AND revoked_at IS NULL;

-- name: UserRevokeTokenByHash :execrows
UPDATE user_token
SET revoked_at = $1
WHERE token_hash = $2 AND revoked_at IS NULL;

-- name: UserRevokeAllUserTokens :execrows
UPDATE user_token
SET revoked_at = $1
WHERE user_id = $2 AND revoked_at IS NULL;

-- name: UserRevokeOtherSessions :execrows
UPDATE user_token
SET revoked_at = $1
WHERE user_id = $2 AND kind = 'session' AND id <> $3 AND revoked_at IS NULL;

-- Invites

-- name: UserInsertInvite :exec
INSERT INTO user_invite (code, role, created_by, max_uses, used_count, expires_at, revoked_at, created_at)
VALUES ($1, $2, $3, $4, 0, $5, NULL, $6);

-- name: UserGetInvite :one
SELECT code, role, created_by, max_uses, used_count, expires_at, revoked_at, created_at
FROM user_invite
WHERE code = $1;

-- name: UserListInvites :many
SELECT code, role, created_by, max_uses, used_count, expires_at, revoked_at, created_at
FROM user_invite
ORDER BY created_at DESC, code ASC;

-- name: UserConsumeInvite :execrows
UPDATE user_invite
SET used_count = used_count + 1
WHERE code = sqlc.arg('code')::text
  AND revoked_at IS NULL
  AND (expires_at IS NULL OR expires_at > sqlc.arg('now_ms')::bigint)
  AND (max_uses = 0 OR used_count < max_uses);

-- name: UserRevokeInvite :execrows
UPDATE user_invite
SET revoked_at = $1
WHERE code = $2 AND revoked_at IS NULL;

-- Channel visibility policies & active membership

-- name: ChannelPolicyUpsert :exec
INSERT INTO channel_policy (channel_id, visibility, created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (channel_id) DO UPDATE SET
    visibility = EXCLUDED.visibility,
    updated_at = EXCLUDED.updated_at;

-- name: ChannelPolicyGet :one
SELECT channel_id, visibility, created_by, created_at, updated_at
FROM channel_policy
WHERE channel_id = $1;

-- name: ChannelPolicyListAll :many
SELECT channel_id, visibility, created_by, created_at, updated_at
FROM channel_policy;

-- name: ChannelPolicyDelete :exec
DELETE FROM channel_policy
WHERE channel_id = $1;

-- name: ChannelParticipantIsActive :one
SELECT 1
FROM channel_participant
WHERE channel_id = $1 AND participant_id = $2 AND left_at IS NULL
LIMIT 1;

-- name: ChannelParticipantListActiveByChannel :many
SELECT participant_id
FROM channel_participant
WHERE channel_id = $1 AND left_at IS NULL
ORDER BY joined_at ASC, participant_id ASC;

-- name: ChannelParticipantListActiveByParticipant :many
SELECT channel_id
FROM channel_participant
WHERE participant_id = $1 AND left_at IS NULL;

-- name: ChannelParticipantLeave :execrows
UPDATE channel_participant
SET left_at = $1
WHERE channel_id = $2 AND participant_id = $3 AND left_at IS NULL;
