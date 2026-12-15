-- name: StorageInsertAttachment :exec
INSERT INTO attachment (id, name, "type", size, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (id) DO NOTHING;

-- name: StorageFindAttachment :one
SELECT id, name, "type", size
FROM attachment
WHERE id = ?
LIMIT 1;

-- name: StorageFindAttachmentsByIDs :many
SELECT id, name, "type", size
FROM attachment
WHERE id IN (sqlc.slice('ids'));

-- name: StorageFindMediaInput :one
SELECT id, metadata, size, phase, hash, created_at, expires_at
FROM media_input
WHERE id = ?
LIMIT 1;

-- name: StorageMediaInputPinExists :one
SELECT 1
FROM media_input_pin
WHERE input_id = ?
LIMIT 1;

-- name: StorageListMediaInputs :many
SELECT id, metadata, size, phase, hash, created_at, expires_at
FROM media_input
ORDER BY created_at DESC, id ASC;

-- name: StorageListPinnedMediaInputIDs :many
SELECT DISTINCT input_id
FROM media_input_pin;

-- name: StorageMediaInputQuota :one
SELECT CAST(COALESCE(SUM(size), 0) AS INTEGER) AS bytes, COUNT(id) AS entries
FROM media_input;

-- name: StorageInsertMediaInput :exec
INSERT INTO media_input (id, metadata, size, phase, hash, created_at, expires_at)
VALUES (?, ?, ?, ?, NULL, ?, ?);

-- name: StorageSetMediaInputPhase :exec
UPDATE media_input
SET phase = ?
WHERE id = ?;

-- name: StorageSetMediaInputHash :exec
UPDATE media_input
SET hash = ?
WHERE id = ?;

-- name: StorageMarkMediaInputReady :exec
UPDATE media_input
SET phase = 'ready',
    expires_at = ?
WHERE id = ?;

-- name: StorageFailUploadingMediaInputs :execrows
UPDATE media_input
SET phase = 'failed'
WHERE phase = 'uploading';

-- name: StorageMarkMediaInputDeletingIfUnpinned :execrows
UPDATE media_input
SET phase = 'deleting'
WHERE id = ?
  AND NOT EXISTS (
      SELECT 1
      FROM media_input_pin
      WHERE media_input_pin.input_id = media_input.id
  );

-- name: StorageDeleteMediaInput :exec
DELETE FROM media_input
WHERE id = ?;

-- name: StorageListSweepableMediaInputIDs :many
SELECT id
FROM media_input
WHERE (expires_at <= ? OR phase = 'deleting')
  AND NOT EXISTS (
      SELECT 1
      FROM media_input_pin
      WHERE media_input_pin.input_id = media_input.id
  );

-- name: StoragePinMediaInput :exec
INSERT INTO media_input_pin (input_id, holder)
VALUES (?, ?)
ON CONFLICT (input_id, holder) DO NOTHING;

-- name: StorageReleaseMediaInputPins :execrows
DELETE FROM media_input_pin
WHERE holder = ?;

-- name: StorageListAttachmentsOlderThan :many
SELECT id, size, created_at
FROM attachment
WHERE created_at < ?
ORDER BY created_at ASC, id ASC;

-- name: StorageListAllAttachmentIDs :many
SELECT id
FROM attachment;

-- name: StorageListMediaInputHashes :many
SELECT hash
FROM media_input
WHERE hash IS NOT NULL;

-- name: StorageListActiveLibraryAttachmentIDs :many
SELECT attachment_id
FROM media_library_item
WHERE removed_at IS NULL;

-- name: StorageListIssueAttachmentRefs :many
SELECT attachments, answer, delivery_evidence
FROM issue;

-- name: StorageListIssueCommentAttachmentRefs :many
SELECT attachments, body
FROM issue_comment;

-- name: StorageListMediaJobAttachmentRefs :many
SELECT data
FROM media_job;

-- name: StorageListChannelMessageAttachmentRefs :many
SELECT meta, body
FROM channel_message
WHERE deleted_at IS NULL;

-- name: StorageDeleteRemovedLibraryImports :exec
DELETE FROM media_library_item
WHERE removed_at IS NOT NULL AND source_job_id IS NULL
  AND attachment_id IN (sqlc.slice('ids'));

-- name: StorageDeleteAttachmentsByIDs :execrows
DELETE FROM attachment
WHERE id IN (sqlc.slice('ids'));
