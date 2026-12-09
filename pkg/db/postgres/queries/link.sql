-- name: LinkClearPrimarySlot :exec
DELETE FROM entity_link
WHERE source_kind = $1 AND source_id = $2 AND kind = $3;

-- name: LinkUpsert :exec
INSERT INTO entity_link (
    source_kind, source_id, kind, target_kind, target_id,
    origin, reason, created_by, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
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
WHERE number IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('numbers_json')::jsonb) AS v);

-- name: LinkDeleteParsedBySource :exec
DELETE FROM entity_link
WHERE source_kind = $1 AND source_id = $2 AND origin = 'parsed';

-- name: LinkInsertIgnore :exec
INSERT INTO entity_link (
    source_kind, source_id, kind, target_kind, target_id,
    origin, reason, created_by, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (source_kind, source_id, kind, target_kind, target_id) DO NOTHING;

-- name: LinkDeleteExplicitNoteOwner :exec
DELETE FROM entity_link
WHERE source_kind = $1
  AND target_kind = 'note'
  AND target_id = $2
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
WHERE source_kind = $1
  AND source_id = $2
  AND kind = $3
  AND target_kind = $4
  AND target_id = $5;

-- name: LinkFindPrimarySource :one
SELECT source_id
FROM entity_link
WHERE target_kind = $1 AND target_id = $2 AND kind = $3
LIMIT 1;

-- name: LinkListByKind :many
SELECT source_kind, source_id, target_id
FROM entity_link
WHERE kind = $1
ORDER BY created_at ASC, target_id ASC;

-- name: LinkListSourceIDsBySourceKindTarget :many
SELECT source_id
FROM entity_link
WHERE source_kind = $1 AND target_kind = $2 AND target_id = $3;

-- name: LinkChannelIDsByMessageIDs :many
SELECT channel_id
FROM channel_message
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb))
  AND deleted_at IS NULL;

-- name: LinkListOutgoing :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE source_kind = sqlc.arg('source_kind')
  AND source_id = sqlc.arg('source_id')
  AND (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind')::text)
  AND (sqlc.narg('origin')::text IS NULL OR origin = sqlc.narg('origin')::text)
ORDER BY created_at ASC;

-- name: LinkListBacklinks :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE target_kind = sqlc.arg('target_kind')
  AND target_id = sqlc.arg('target_id')
  AND (sqlc.narg('kind')::text IS NULL OR kind = sqlc.narg('kind')::text)
  AND (sqlc.narg('origin')::text IS NULL OR origin = sqlc.narg('origin')::text)
ORDER BY created_at ASC;

-- name: LinkResolveNotesByIDs :many
SELECT id, title, note_type
FROM note
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: LinkResolveIssuesByIDs :many
SELECT id, title, number
FROM issue
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: LinkResolveIssuesByNumbers :many
SELECT id, title, number
FROM issue
WHERE number IN (SELECT (v)::bigint FROM jsonb_array_elements_text(sqlc.arg('numbers_json')::jsonb) AS v);

-- name: LinkResolveChannelsByIDs :many
SELECT id, name, "type"
FROM channel
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: LinkListIssueHydrateOutgoing :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE source_kind = 'issue'
  AND source_id IN (SELECT jsonb_array_elements_text(sqlc.arg('issue_ids_json')::jsonb))
  AND kind IN ('related', 'duplicate', 'primary_project', 'in_project')
ORDER BY created_at ASC;

-- name: LinkListIssueHydrateBacklinks :many
SELECT source_kind, source_id, kind, target_kind, target_id,
       origin, reason, created_by, created_at
FROM entity_link
WHERE target_kind = 'issue'
  AND target_id IN (SELECT jsonb_array_elements_text(sqlc.arg('issue_ids_json')::jsonb))
  AND kind IN ('related', 'duplicate')
ORDER BY created_at ASC;

-- name: ServiceFindIssueIDsBySessionPattern :many
SELECT id
FROM issue
WHERE assignments LIKE sqlc.arg('pattern')::text ESCAPE '\'
   OR auto_review LIKE sqlc.arg('pattern')::text ESCAPE '\';

-- name: ServiceListIssueRefiningByIDs :many
SELECT refining
FROM issue
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb))
  AND refining IS NOT NULL;
