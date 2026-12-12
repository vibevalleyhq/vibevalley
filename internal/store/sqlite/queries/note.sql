-- name: NoteGet :one
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE id = ?
LIMIT 1;

-- name: NoteInsert :exec
INSERT INTO note (
    id, title, note_type, parent_id, sort_order, in_tree, preview_json,
    by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: NoteSetSeq :exec
UPDATE note
SET seq = ?, updated_at = ?
WHERE id = ?;

-- name: NoteSetTitle :exec
UPDATE note
SET title = ?, updated_at = ?
WHERE id = ?;

-- name: NoteSetVersion :exec
UPDATE note
SET version = ?, updated_at = ?
WHERE id = ?;

-- name: NoteSetInTree :exec
UPDATE note
SET in_tree = ?, updated_at = ?
WHERE id = ?;

-- name: NoteSetPreview :exec
UPDATE note
SET preview_json = ?, updated_at = ?
WHERE id = ?;

-- name: NoteSetParentOrder :exec
UPDATE note
SET parent_id = ?, sort_order = ?, updated_at = ?
WHERE id = ?;

-- name: NoteGetHumanTouchedPaths :one
SELECT human_touched_paths
FROM note
WHERE id = ?
LIMIT 1;

-- name: NoteSetHumanTouchedPaths :exec
UPDATE note
SET human_touched_paths = ?
WHERE id = ?;

-- name: NoteInsertVersion :exec
INSERT INTO note_version (
    note_id, version, storage_id, size, note, by_id, by_name, created_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: NoteListVersions :many
SELECT note_id, version, storage_id, size, note, by_id, by_name, created_at
FROM note_version
WHERE note_id = ?
ORDER BY version ASC;

-- name: NoteGetVersion :one
SELECT note_id, version, storage_id, size, note, by_id, by_name, created_at
FROM note_version
WHERE note_id = ? AND version = ?
LIMIT 1;

-- name: NoteListVersionsByNoteIDs :many
SELECT note_id, version, storage_id, size, note, by_id, by_name, created_at
FROM note_version
WHERE note_id IN (sqlc.slice('note_ids'))
ORDER BY note_id ASC, version ASC;

-- name: NoteUpsertCollabSnapshot :exec
INSERT INTO note_collab (note_id, snapshot, updated_at)
VALUES (?, ?, ?)
ON CONFLICT (note_id) DO UPDATE
SET snapshot = EXCLUDED.snapshot,
    updated_at = EXCLUDED.updated_at;

-- name: NoteGetCollabSnapshot :one
SELECT snapshot
FROM note_collab
WHERE note_id = ?
LIMIT 1;

-- name: NoteListCollabSnapshots :many
SELECT note_id, snapshot, updated_at
FROM note_collab
ORDER BY updated_at DESC, note_id ASC
LIMIT ?;

-- name: NoteInsertFileChange :exec
INSERT INTO note_change (
    note_id, seq, kind, batch_id, actor, targets, payload, created_at
)
VALUES (?, ?, 'files', ?, ?, ?, ?, ?);

-- name: NoteListFileChangesAfter :many
SELECT seq, batch_id, actor, targets, payload
FROM note_change
WHERE note_id = ? AND kind = 'files' AND seq > ?
ORDER BY seq ASC
LIMIT ?;

-- name: NoteInsertSuggestion :exec
INSERT INTO note_suggestion (
    id, note_id, path, author, origin, at_rev, base_hash, change,
    cursor_start, cursor_end, start_offset, end_offset,
    status, created_at, resolved_at, resolved_by
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?, NULL, NULL);

-- name: NoteResolveSuggestion :exec
UPDATE note_suggestion
SET status = ?, resolved_at = ?, resolved_by = ?
WHERE id = ? AND status = 'open';

-- name: NoteGetSuggestion :one
SELECT id, note_id, path, author, origin, at_rev, base_hash, change,
       cursor_start, cursor_end, start_offset, end_offset,
       status, created_at, resolved_at, resolved_by
FROM note_suggestion
WHERE id = ?
LIMIT 1;

-- name: NoteListSuggestions :many
SELECT id, note_id, path, author, origin, at_rev, base_hash, change,
       cursor_start, cursor_end, start_offset, end_offset,
       status, created_at, resolved_at, resolved_by
FROM note_suggestion
WHERE note_id = ?
ORDER BY created_at ASC, id ASC
LIMIT ?;

-- name: NoteListLinkedIDs :many
SELECT target_id
FROM entity_link
WHERE source_kind = ? AND source_id = ? AND target_kind = 'note';

-- name: NoteListByIDs :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE id IN (sqlc.slice('ids'))
  AND (sqlc.narg('note_type') IS NULL OR note_type = sqlc.narg('note_type'));

-- name: NoteListChildrenByParent :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE parent_id = sqlc.arg('parent_id')
  AND (sqlc.narg('note_type') IS NULL OR note_type = sqlc.narg('note_type'))
ORDER BY sort_order ASC, updated_at DESC, id ASC;

-- name: NoteListRootChildren :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE parent_id IS NULL
  AND in_tree = TRUE
  AND (sqlc.narg('note_type') IS NULL OR note_type = sqlc.narg('note_type'))
ORDER BY sort_order ASC, updated_at DESC, id ASC;

-- name: NoteList :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE in_tree = TRUE
  AND (sqlc.narg('note_type') IS NULL OR note_type = sqlc.narg('note_type'))
ORDER BY sort_order ASC, updated_at DESC, id ASC;

-- name: NoteListLimited :many
SELECT id, title, note_type, parent_id, sort_order, in_tree, preview_json,
       by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
FROM note
WHERE in_tree = TRUE
  AND (sqlc.narg('note_type') IS NULL OR note_type = sqlc.narg('note_type'))
ORDER BY sort_order ASC, updated_at DESC, id ASC
LIMIT sqlc.arg('row_limit');

-- name: NoteReparentChildrenToRoot :exec
UPDATE note
SET parent_id = NULL
WHERE parent_id = ?;

-- name: NoteDelete :exec
DELETE FROM note
WHERE id = ?;

-- name: NoteListPendingLegacyMarkdownSeeds :many
SELECT note_id, payload
FROM note_change
WHERE seq = 0 AND kind = 'files' AND actor = 'migration';

-- name: NoteClearLegacyMarkdownSeed :exec
DELETE FROM note_change
WHERE note_id = ? AND seq = 0 AND kind = 'files' AND actor = 'migration';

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
) >= CAST(sqlc.arg('keep_per_note') AS INTEGER)
LIMIT CAST(sqlc.arg('batch_limit') AS INTEGER);

-- name: NoteDeleteChangeByKey :execrows
DELETE FROM note_change
WHERE note_id = ? AND seq = ?;

-- name: NoteInsertComment :exec
INSERT INTO note_comment (
    id, note_id, parent_id, block_id, quote,
    cursor_start, cursor_end, start_offset, end_offset,
    author_id, author_name, author_kind, body, mentions_json,
    status, created_at, updated_at, resolved_at, resolved_by
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: NoteGetComment :one
SELECT id, note_id, parent_id, block_id, quote,
       cursor_start, cursor_end, start_offset, end_offset,
       author_id, author_name, author_kind, body, mentions_json,
       status, created_at, updated_at, resolved_at, resolved_by
FROM note_comment
WHERE id = ?
LIMIT 1;

-- name: NoteListComments :many
SELECT id, note_id, parent_id, block_id, quote,
       cursor_start, cursor_end, start_offset, end_offset,
       author_id, author_name, author_kind, body, mentions_json,
       status, created_at, updated_at, resolved_at, resolved_by
FROM note_comment
WHERE note_id = ?
ORDER BY created_at ASC, id ASC
LIMIT ?;

-- name: NoteSetCommentStatus :exec
UPDATE note_comment
SET status = ?, updated_at = ?, resolved_at = ?, resolved_by = ?
WHERE id = ? AND note_id = ?;

-- name: NoteTouchCommentUpdated :exec
UPDATE note_comment
SET updated_at = ?
WHERE id = ? AND note_id = ?;

-- name: NoteDeleteCommentThread :exec
DELETE FROM note_comment
WHERE note_id = ? AND (id = sqlc.arg('comment_id') OR parent_id = sqlc.arg('comment_id'));
