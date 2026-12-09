-- name: LinkClearPrimarySlot :exec
DELETE FROM entity_link
WHERE source_kind = ? AND source_id = ? AND kind = ?;

-- name: LinkUpsert :exec
INSERT INTO entity_link (
    source_kind, source_id, kind, target_kind, target_id,
    origin, reason, created_by, created_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (source_kind, source_id, kind, target_kind, target_id) DO UPDATE
SET origin = EXCLUDED.origin,
    reason = EXCLUDED.reason,
    created_by = EXCLUDED.created_by,
    created_at = EXCLUDED.created_at;

-- name: LinkDeleteForEntity :exec
DELETE FROM entity_link
WHERE (source_kind = sqlc.arg('entity_kind') AND source_id = sqlc.arg('entity_id'))
   OR (target_kind = sqlc.arg('entity_kind') AND target_id = sqlc.arg('entity_id'));

-- name: LinkResolveIssueNumbers :many
SELECT number, id
FROM issue
WHERE number IN (sqlc.slice('numbers'));

-- name: LinkDeleteParsedBySource :exec
DELETE FROM entity_link
WHERE source_kind = ? AND source_id = ? AND origin = 'parsed';

-- name: LinkInsertIgnore :exec
INSERT INTO entity_link (
    source_kind, source_id, kind, target_kind, target_id,
    origin, reason, created_by, created_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (source_kind, source_id, kind, target_kind, target_id) DO NOTHING;

-- name: LinkDeleteExplicitNoteOwner :exec
DELETE FROM entity_link
WHERE source_kind = ?
  AND target_kind = 'note'
  AND target_id = ?
  AND kind = 'link'
  AND origin = 'explicit';

-- name: LinkDeleteExplicitIssueRelations :exec
DELETE FROM entity_link
WHERE origin = 'explicit'
  AND source_kind = 'issue'
  AND target_kind = 'issue'
  AND kind IN ('related', 'duplicate')
  AND (source_id = sqlc.arg('issue_id') OR target_id = sqlc.arg('issue_id'));

-- name: LinkDelete :exec
DELETE FROM entity_link
WHERE source_kind = ?
  AND source_id = ?
  AND kind = ?
  AND target_kind = ?
  AND target_id = ?;

-- name: LinkFindPrimarySource :one
SELECT source_id
FROM entity_link
WHERE target_kind = ? AND target_id = ? AND kind = ?
LIMIT 1;

-- name: LinkListByKind :many
SELECT source_kind, source_id, target_id
FROM entity_link
WHERE kind = ?
ORDER BY created_at ASC, target_id ASC;

-- name: LinkListSourceIDsBySourceKindTarget :many
SELECT source_id
FROM entity_link
WHERE source_kind = ? AND target_kind = ? AND target_id = ?;

-- name: LinkChannelIDsByMessageIDs :many
SELECT channel_id
FROM channel_message
WHERE id IN (sqlc.slice('ids')) AND deleted_at IS NULL;

-- name: LinkListOutgoing :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE source_kind = sqlc.arg('source_kind')
  AND source_id = sqlc.arg('source_id')
  AND (sqlc.narg('kind') IS NULL OR kind = sqlc.narg('kind'))
  AND (sqlc.narg('origin') IS NULL OR origin = sqlc.narg('origin'))
ORDER BY created_at ASC;

-- name: LinkListBacklinks :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE target_kind = sqlc.arg('target_kind')
  AND target_id = sqlc.arg('target_id')
  AND (sqlc.narg('kind') IS NULL OR kind = sqlc.narg('kind'))
  AND (sqlc.narg('origin') IS NULL OR origin = sqlc.narg('origin'))
ORDER BY created_at ASC;

-- name: LinkResolveNotesByIDs :many
SELECT id, title, note_type
FROM note
WHERE id IN (sqlc.slice('ids'));

-- name: LinkResolveIssuesByIDs :many
SELECT id, title, number
FROM issue
WHERE id IN (sqlc.slice('ids'));

-- name: LinkResolveIssuesByNumbers :many
SELECT id, title, number
FROM issue
WHERE number IN (sqlc.slice('numbers'));

-- name: LinkResolveChannelsByIDs :many
SELECT id, name, "type"
FROM channel
WHERE id IN (sqlc.slice('ids'));

-- name: LinkListIssueHydrateOutgoing :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE source_kind = 'issue'
  AND source_id IN (sqlc.slice('issue_ids'))
  AND kind IN ('related', 'duplicate', 'primary_project', 'in_project')
ORDER BY created_at ASC;

-- name: LinkListIssueHydrateBacklinks :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE target_kind = 'issue'
  AND target_id IN (sqlc.slice('issue_ids'))
  AND kind IN ('related', 'duplicate')
ORDER BY created_at ASC;

-- name: ServiceFindIssueIDsBySessionPattern :many
SELECT id
FROM issue
WHERE INSTR(assignments, sqlc.arg('pattern')) > 0
   OR INSTR(COALESCE(auto_review, ''), sqlc.arg('pattern')) > 0;

-- name: ServiceListIssueRefiningByIDs :many
SELECT refining
FROM issue
WHERE id IN (sqlc.slice('ids')) AND refining IS NOT NULL;
