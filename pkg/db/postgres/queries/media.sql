-- name: MediaFindLibraryItem :one
SELECT
    media_library_item.attachment_id,
    media_library_item.origin,
    media_library_item.added_at,
    media_library_item.last_at,
    attachment.name,
    attachment."type",
    attachment.size
FROM media_library_item
INNER JOIN attachment ON attachment.id = media_library_item.attachment_id
WHERE media_library_item.removed_at IS NULL
  AND media_library_item.attachment_id = $1
LIMIT 1;

-- name: MediaKeepLibraryItem :exec
INSERT INTO media_library_item (
    attachment_id, kind, origin, added_at, last_at, source_job_id, removed_at
)
VALUES ($1, $2, $3, $4, $5, NULL, NULL)
ON CONFLICT (attachment_id) DO UPDATE SET
    kind = CASE WHEN media_library_item.removed_at IS NOT NULL THEN EXCLUDED.kind ELSE media_library_item.kind END,
    origin = CASE WHEN media_library_item.removed_at IS NOT NULL THEN EXCLUDED.origin ELSE media_library_item.origin END,
    last_at = CASE WHEN media_library_item.last_at >= EXCLUDED.last_at THEN media_library_item.last_at ELSE EXCLUDED.last_at END,
    removed_at = NULL;

-- name: MediaRecordGeneratedLibraryItem :exec
INSERT INTO media_library_item (
    attachment_id, kind, origin, added_at, last_at, source_job_id, removed_at
)
VALUES ($1, $2, $3, $4, $5, $6, NULL)
ON CONFLICT DO NOTHING;

-- name: MediaListLibraryItems :many
SELECT
    media_library_item.attachment_id,
    media_library_item.origin,
    media_library_item.added_at,
    media_library_item.last_at,
    attachment.name,
    attachment."type",
    attachment.size
FROM media_library_item
INNER JOIN attachment ON attachment.id = media_library_item.attachment_id
WHERE media_library_item.removed_at IS NULL
  AND (NOT sqlc.arg('filter_origin')::bool OR media_library_item.kind = sqlc.arg('origin')::text)
  AND (
      NOT sqlc.arg('filter_type')::bool
      OR (
          sqlc.arg('file_type')::text = 'other'
          AND NOT (
              LOWER(attachment."type") = 'image' OR LOWER(attachment."type") LIKE 'image/%'
              OR LOWER(attachment."type") = 'audio' OR LOWER(attachment."type") LIKE 'audio/%'
              OR LOWER(attachment."type") = 'video' OR LOWER(attachment."type") LIKE 'video/%'
          )
      )
      OR (
          sqlc.arg('file_type')::text <> 'other'
          AND (
              LOWER(attachment."type") = sqlc.arg('file_type')::text
              OR LOWER(attachment."type") LIKE sqlc.arg('file_type_prefix')::text
          )
      )
  )
  AND (NOT sqlc.arg('filter_text')::bool OR LOWER(attachment.name) LIKE sqlc.arg('text_pattern')::text ESCAPE '\')
ORDER BY
    CASE WHEN sqlc.arg('sort_by')::text = 'name' THEN LOWER(attachment.name) END ASC,
    CASE WHEN sqlc.arg('sort_by')::text = 'size' THEN attachment.size END DESC,
    media_library_item.last_at DESC,
    media_library_item.attachment_id ASC
LIMIT sqlc.arg('limit_n')::bigint;

-- name: MediaSoftRemoveLibraryItem :exec
UPDATE media_library_item
SET removed_at = $1
WHERE attachment_id = $2 AND source_job_id IS NOT NULL;

-- name: MediaHardDeleteLibraryItem :exec
DELETE FROM media_library_item
WHERE attachment_id = $1 AND source_job_id IS NULL;

-- name: MediaFindJob :one
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
WHERE id = $1
LIMIT 1;

-- name: MediaCountJobsInPhases :one
SELECT COUNT(*)
FROM media_job
WHERE phase IN (SELECT jsonb_array_elements_text(sqlc.arg('phases_json')::jsonb));

-- name: MediaListRecentJobs :many
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
ORDER BY created_at DESC, id ASC
LIMIT $1;

-- name: MediaListJobsByPhases :many
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
WHERE phase IN (SELECT jsonb_array_elements_text(sqlc.arg('phases_json')::jsonb));

-- name: MediaListJobsByPhasesAsc :many
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
WHERE phase IN (SELECT jsonb_array_elements_text(sqlc.arg('phases_json')::jsonb))
ORDER BY created_at ASC, id ASC;

-- name: MediaSaveJob :exec
INSERT INTO media_job (id, kind, phase, data, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO UPDATE SET
    phase = EXCLUDED.phase,
    data = EXCLUDED.data,
    updated_at = EXCLUDED.updated_at;
