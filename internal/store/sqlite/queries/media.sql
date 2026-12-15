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
  AND media_library_item.attachment_id = ?
LIMIT 1;

-- name: MediaKeepLibraryItem :exec
INSERT INTO media_library_item (
    attachment_id, kind, origin, added_at, last_at, source_job_id, removed_at
)
VALUES (?, ?, ?, ?, ?, NULL, NULL)
ON CONFLICT (attachment_id) DO UPDATE SET
    kind = CASE WHEN media_library_item.removed_at IS NOT NULL AND EXCLUDED.kind <> 'uploaded' THEN EXCLUDED.kind ELSE media_library_item.kind END,
    origin = CASE WHEN media_library_item.removed_at IS NOT NULL AND EXCLUDED.kind <> 'uploaded' THEN EXCLUDED.origin ELSE media_library_item.origin END,
    last_at = CASE WHEN media_library_item.last_at >= EXCLUDED.last_at THEN media_library_item.last_at ELSE EXCLUDED.last_at END,
    removed_at = NULL;

-- name: MediaRecordGeneratedLibraryItem :exec
INSERT INTO media_library_item (
    attachment_id, kind, origin, added_at, last_at, source_job_id, removed_at
)
VALUES (?, ?, ?, ?, ?, ?, NULL)
ON CONFLICT DO UPDATE SET
    kind = EXCLUDED.kind,
    origin = EXCLUDED.origin,
    added_at = EXCLUDED.added_at,
    last_at = EXCLUDED.last_at,
    source_job_id = EXCLUDED.source_job_id,
    removed_at = NULL
WHERE media_library_item.removed_at IS NOT NULL AND media_library_item.source_job_id IS NULL;

-- name: MediaListLibraryItemsRecent :many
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
  AND (sqlc.arg('filter_origin') = 0 OR media_library_item.kind = sqlc.arg('origin'))
  AND (
      sqlc.arg('filter_type') = 0
      OR (
          sqlc.arg('file_type') = 'other'
          AND NOT (
              LOWER(attachment."type") = 'image' OR LOWER(attachment."type") LIKE 'image/%'
              OR LOWER(attachment."type") = 'audio' OR LOWER(attachment."type") LIKE 'audio/%'
              OR LOWER(attachment."type") = 'video' OR LOWER(attachment."type") LIKE 'video/%'
          )
      )
      OR (
          sqlc.arg('file_type') <> 'other'
          AND (
              LOWER(attachment."type") = sqlc.arg('file_type')
              OR LOWER(attachment."type") LIKE sqlc.arg('file_type_prefix')
          )
      )
  )
  AND (sqlc.arg('filter_text') = 0 OR INSTR(LOWER(attachment.name), sqlc.arg('text_pattern')) > 0)
ORDER BY media_library_item.last_at DESC, media_library_item.attachment_id ASC
LIMIT sqlc.arg('limit_n');

-- name: MediaListLibraryItemsByName :many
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
  AND (sqlc.arg('filter_origin') = 0 OR media_library_item.kind = sqlc.arg('origin'))
  AND (
      sqlc.arg('filter_type') = 0
      OR (
          sqlc.arg('file_type') = 'other'
          AND NOT (
              LOWER(attachment."type") = 'image' OR LOWER(attachment."type") LIKE 'image/%'
              OR LOWER(attachment."type") = 'audio' OR LOWER(attachment."type") LIKE 'audio/%'
              OR LOWER(attachment."type") = 'video' OR LOWER(attachment."type") LIKE 'video/%'
          )
      )
      OR (
          sqlc.arg('file_type') <> 'other'
          AND (
              LOWER(attachment."type") = sqlc.arg('file_type')
              OR LOWER(attachment."type") LIKE sqlc.arg('file_type_prefix')
          )
      )
  )
  AND (sqlc.arg('filter_text') = 0 OR INSTR(LOWER(attachment.name), sqlc.arg('text_pattern')) > 0)
ORDER BY LOWER(attachment.name) ASC, media_library_item.last_at DESC, media_library_item.attachment_id ASC
LIMIT sqlc.arg('limit_n');

-- name: MediaListLibraryItemsBySize :many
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
  AND (sqlc.arg('filter_origin') = 0 OR media_library_item.kind = sqlc.arg('origin'))
  AND (
      sqlc.arg('filter_type') = 0
      OR (
          sqlc.arg('file_type') = 'other'
          AND NOT (
              LOWER(attachment."type") = 'image' OR LOWER(attachment."type") LIKE 'image/%'
              OR LOWER(attachment."type") = 'audio' OR LOWER(attachment."type") LIKE 'audio/%'
              OR LOWER(attachment."type") = 'video' OR LOWER(attachment."type") LIKE 'video/%'
          )
      )
      OR (
          sqlc.arg('file_type') <> 'other'
          AND (
              LOWER(attachment."type") = sqlc.arg('file_type')
              OR LOWER(attachment."type") LIKE sqlc.arg('file_type_prefix')
          )
      )
  )
  AND (sqlc.arg('filter_text') = 0 OR INSTR(LOWER(attachment.name), sqlc.arg('text_pattern')) > 0)
ORDER BY attachment.size DESC, media_library_item.last_at DESC, media_library_item.attachment_id ASC
LIMIT sqlc.arg('limit_n');

-- name: MediaListLibraryItemsFTSRecent :many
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
INNER JOIN attachment_fts ON attachment_fts.rowid = attachment.rowid
WHERE media_library_item.removed_at IS NULL
  AND (sqlc.arg('filter_origin') = 0 OR media_library_item.kind = sqlc.arg('origin'))
  AND (
      sqlc.arg('filter_type') = 0
      OR (
          sqlc.arg('file_type') = 'other'
          AND NOT (
              LOWER(attachment."type") = 'image' OR LOWER(attachment."type") LIKE 'image/%'
              OR LOWER(attachment."type") = 'audio' OR LOWER(attachment."type") LIKE 'audio/%'
              OR LOWER(attachment."type") = 'video' OR LOWER(attachment."type") LIKE 'video/%'
          )
      )
      OR (
          sqlc.arg('file_type') <> 'other'
          AND (
              LOWER(attachment."type") = sqlc.arg('file_type')
              OR LOWER(attachment."type") LIKE sqlc.arg('file_type_prefix')
          )
      )
  )
  AND attachment_fts MATCH sqlc.arg('fts_query')
ORDER BY media_library_item.last_at DESC, media_library_item.attachment_id ASC
LIMIT sqlc.arg('limit_n');

-- name: MediaListLibraryItemsFTSByName :many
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
INNER JOIN attachment_fts ON attachment_fts.rowid = attachment.rowid
WHERE media_library_item.removed_at IS NULL
  AND (sqlc.arg('filter_origin') = 0 OR media_library_item.kind = sqlc.arg('origin'))
  AND (
      sqlc.arg('filter_type') = 0
      OR (
          sqlc.arg('file_type') = 'other'
          AND NOT (
              LOWER(attachment."type") = 'image' OR LOWER(attachment."type") LIKE 'image/%'
              OR LOWER(attachment."type") = 'audio' OR LOWER(attachment."type") LIKE 'audio/%'
              OR LOWER(attachment."type") = 'video' OR LOWER(attachment."type") LIKE 'video/%'
          )
      )
      OR (
          sqlc.arg('file_type') <> 'other'
          AND (
              LOWER(attachment."type") = sqlc.arg('file_type')
              OR LOWER(attachment."type") LIKE sqlc.arg('file_type_prefix')
          )
      )
  )
  AND attachment_fts MATCH sqlc.arg('fts_query')
ORDER BY LOWER(attachment.name) ASC, media_library_item.last_at DESC, media_library_item.attachment_id ASC
LIMIT sqlc.arg('limit_n');

-- name: MediaListLibraryItemsFTSBySize :many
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
INNER JOIN attachment_fts ON attachment_fts.rowid = attachment.rowid
WHERE media_library_item.removed_at IS NULL
  AND (sqlc.arg('filter_origin') = 0 OR media_library_item.kind = sqlc.arg('origin'))
  AND (
      sqlc.arg('filter_type') = 0
      OR (
          sqlc.arg('file_type') = 'other'
          AND NOT (
              LOWER(attachment."type") = 'image' OR LOWER(attachment."type") LIKE 'image/%'
              OR LOWER(attachment."type") = 'audio' OR LOWER(attachment."type") LIKE 'audio/%'
              OR LOWER(attachment."type") = 'video' OR LOWER(attachment."type") LIKE 'video/%'
          )
      )
      OR (
          sqlc.arg('file_type') <> 'other'
          AND (
              LOWER(attachment."type") = sqlc.arg('file_type')
              OR LOWER(attachment."type") LIKE sqlc.arg('file_type_prefix')
          )
      )
  )
  AND attachment_fts MATCH sqlc.arg('fts_query')
ORDER BY attachment.size DESC, media_library_item.last_at DESC, media_library_item.attachment_id ASC
LIMIT sqlc.arg('limit_n');

-- name: MediaSoftRemoveLibraryItem :exec
UPDATE media_library_item
SET removed_at = ?
WHERE attachment_id = ? AND removed_at IS NULL;

-- name: MediaFindJob :one
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
WHERE id = ?
LIMIT 1;

-- name: MediaCountJobsInPhases :one
SELECT COUNT(*)
FROM media_job
WHERE phase IN (sqlc.slice('phases'));

-- name: MediaListRecentJobs :many
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
ORDER BY created_at DESC, id ASC
LIMIT ?;

-- name: MediaListJobsByPhases :many
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
WHERE phase IN (sqlc.slice('phases'));

-- name: MediaListJobsByPhasesAsc :many
SELECT id, kind, phase, data, created_at, updated_at
FROM media_job
WHERE phase IN (sqlc.slice('phases'))
ORDER BY created_at ASC, id ASC;

-- name: MediaSaveJob :exec
INSERT INTO media_job (id, kind, phase, data, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    phase = EXCLUDED.phase,
    data = EXCLUDED.data,
    updated_at = EXCLUDED.updated_at;
