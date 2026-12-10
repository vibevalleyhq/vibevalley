-- name: NoteGet :one
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE id = $1
LIMIT 1;

-- name: NoteInsert :exec
INSERT INTO note (
    id, title, note_type, parent_id, sort_order, in_tree, preview_json,
    by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: NoteSetSeq :exec
UPDATE note
SET seq = $1, updated_at = $2
WHERE id = $3;

-- name: NoteSetTitle :exec
UPDATE note
SET title = $1, updated_at = $2
WHERE id = $3;

-- name: NoteSetVersion :exec
UPDATE note
SET version = $1, updated_at = $2
WHERE id = $3;

-- name: NoteSetInTree :exec
UPDATE note
SET in_tree = $1, updated_at = $2
WHERE id = $3;

-- name: NoteSetPreview :exec
UPDATE note
SET preview_json = $1, updated_at = $2
WHERE id = $3;

-- name: NoteSetParentOrder :exec
UPDATE note
SET parent_id = $1, sort_order = $2, updated_at = $3
WHERE id = $4;

-- name: NoteGetHumanTouchedPaths :one
SELECT human_touched_paths
FROM note
WHERE id = $1
LIMIT 1;

-- name: NoteSetHumanTouchedPaths :exec
UPDATE note
SET human_touched_paths = $1
WHERE id = $2;

-- name: NoteInsertVersion :exec
INSERT INTO note_version (
    note_id, version, storage_id, size, note, by_id, by_name, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: NoteListVersions :many
SELECT note_id, version, storage_id, size, note, by_id, by_name, created_at
FROM note_version
WHERE note_id = $1
ORDER BY version ASC;

-- name: NoteGetVersion :one
SELECT note_id, version, storage_id, size, note, by_id, by_name, created_at
FROM note_version
WHERE note_id = $1 AND version = $2
LIMIT 1;

-- name: NoteListVersionsByNoteIDs :many
SELECT note_id, version, storage_id, size, note, by_id, by_name, created_at
FROM note_version
WHERE note_id IN (SELECT jsonb_array_elements_text(sqlc.arg('note_ids_json')::jsonb))
ORDER BY note_id ASC, version ASC;

-- name: NoteUpsertCollabSnapshot :exec
INSERT INTO note_collab (note_id, snapshot, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (note_id) DO UPDATE
SET snapshot = EXCLUDED.snapshot,
    updated_at = EXCLUDED.updated_at;

-- name: NoteGetCollabSnapshot :one
SELECT snapshot
FROM note_collab
WHERE note_id = $1
LIMIT 1;

-- name: NoteListCollabSnapshots :many
SELECT note_id, snapshot, updated_at
FROM note_collab
ORDER BY updated_at DESC, note_id ASC
LIMIT $1;

-- name: NoteInsertFileChange :exec
INSERT INTO note_change (
    note_id, seq, kind, batch_id, actor, targets, payload, created_at
)
VALUES ($1, $2, 'files', $3, $4, $5, $6, $7);

-- name: NoteListFileChangesAfter :many
SELECT seq, batch_id, actor, targets, payload
FROM note_change
WHERE note_id = $1 AND kind = 'files' AND seq > $2
ORDER BY seq ASC
LIMIT $3;

-- name: NoteInsertSuggestion :exec
INSERT INTO note_suggestion (
    id, note_id, path, author, origin, at_rev, base_hash, change,
    cursor_start, cursor_end, start_offset, end_offset,
    status, created_at, resolved_at, resolved_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, 'open', $13, NULL, NULL);

-- name: NoteResolveSuggestion :exec
UPDATE note_suggestion
SET status = $1, resolved_at = $2, resolved_by = $3
WHERE id = $4 AND status = 'open';

-- name: NoteGetSuggestion :one
SELECT id, note_id, path, author, origin, at_rev, base_hash, change,
       cursor_start, cursor_end, start_offset, end_offset,
       status, created_at, resolved_at, resolved_by
FROM note_suggestion
WHERE id = $1
LIMIT 1;

-- name: NoteListSuggestions :many
SELECT id, note_id, path, author, origin, at_rev, base_hash, change,
       cursor_start, cursor_end, start_offset, end_offset,
       status, created_at, resolved_at, resolved_by
FROM note_suggestion
WHERE note_id = $1
ORDER BY created_at ASC, id ASC
LIMIT $2;

-- name: NoteListLinkedIDs :many
SELECT target_id
FROM entity_link
WHERE source_kind = $1 AND source_id = $2 AND target_kind = 'note';

-- name: NoteListByIDs :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb))
  AND (sqlc.narg('note_type')::text IS NULL OR note_type = sqlc.narg('note_type')::text);

-- name: NoteListChildrenByParent :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE parent_id = sqlc.arg('parent_id')
  AND (sqlc.narg('note_type')::text IS NULL OR note_type = sqlc.narg('note_type')::text)
ORDER BY sort_order ASC, updated_at DESC, id ASC;

-- name: NoteListRootChildren :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE parent_id IS NULL
  AND in_tree = TRUE
  AND (sqlc.narg('note_type')::text IS NULL OR note_type = sqlc.narg('note_type')::text)
ORDER BY sort_order ASC, updated_at DESC, id ASC;

-- name: NoteList :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE in_tree = TRUE
  AND (sqlc.narg('note_type')::text IS NULL OR note_type = sqlc.narg('note_type')::text)
ORDER BY sort_order ASC, updated_at DESC, id ASC;

-- name: NoteListLimited :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE in_tree = TRUE
  AND (sqlc.narg('note_type')::text IS NULL OR note_type = sqlc.narg('note_type')::text)
ORDER BY sort_order ASC, updated_at DESC, id ASC
LIMIT sqlc.arg('row_limit');

-- name: NoteReparentChildrenToRoot :exec
UPDATE note
SET parent_id = NULL
WHERE parent_id = $1;

-- name: NoteDelete :exec
DELETE FROM note
WHERE id = $1;

-- name: NoteListPendingLegacyMarkdownSeeds :many
SELECT note_id, payload
FROM note_change
WHERE seq = 0 AND kind = 'files' AND actor = 'migration';

-- name: NoteClearLegacyMarkdownSeed :exec
DELETE FROM note_change
WHERE note_id = $1 AND seq = 0 AND kind = 'files' AND actor = 'migration';

-- name: NoteListAllIDs :many
SELECT id
FROM note;

-- name: NoteListExcessChangeKeys :many
SELECT nc.note_id, nc.seq
FROM note_change nc
WHERE (
    SELECT COUNT(*)
    FROM note_change nc2
    WHERE nc2.note_id = nc.note_id AND nc2.seq > nc.seq
) >= sqlc.arg('keep_per_note')::bigint
LIMIT sqlc.arg('batch_limit')::bigint;

-- name: NoteDeleteChangeByKey :execrows
DELETE FROM note_change
WHERE note_id = $1 AND seq = $2;
