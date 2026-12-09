-- name: StorageInsertAttachment :exec
INSERT INTO attachment (id, name, "type", size, created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (id) DO NOTHING;

-- name: StorageFindAttachment :one
SELECT id, name, "type", size
FROM attachment
WHERE id = $1
LIMIT 1;

-- name: StorageFindAttachmentsByIDs :many
SELECT id, name, "type", size
FROM attachment
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));

-- name: StorageFindMediaInput :one
SELECT id, metadata, size, phase, hash, created_at, expires_at
FROM media_input
WHERE id = $1
LIMIT 1;

-- name: StorageMediaInputPinExists :one
SELECT 1
FROM media_input_pin
WHERE input_id = $1
LIMIT 1;

-- name: StorageListMediaInputs :many
SELECT id, metadata, size, phase, hash, created_at, expires_at
FROM media_input
ORDER BY created_at DESC, id ASC;

-- name: StorageListPinnedMediaInputIDs :many
SELECT DISTINCT input_id
FROM media_input_pin;

-- name: StorageMediaInputQuota :one
SELECT CAST(COALESCE(SUM(size), 0) AS BIGINT) AS bytes, COUNT(id) AS entries
FROM media_input;

-- name: StorageInsertMediaInput :exec
INSERT INTO media_input (id, metadata, size, phase, hash, created_at, expires_at)
VALUES ($1, $2, $3, $4, NULL, $5, $6);

-- name: StorageSetMediaInputPhase :exec
UPDATE media_input
SET phase = $1
WHERE id = $2;

-- name: StorageSetMediaInputHash :exec
UPDATE media_input
SET hash = $1
WHERE id = $2;

-- name: StorageMarkMediaInputReady :exec
UPDATE media_input
SET phase = 'ready',
    expires_at = $1
WHERE id = $2;

-- name: StorageFailUploadingMediaInputs :execrows
UPDATE media_input
SET phase = 'failed'
WHERE phase = 'uploading';

-- name: StorageMarkMediaInputDeletingIfUnpinned :execrows
UPDATE media_input
SET phase = 'deleting'
WHERE id = $1
  AND NOT EXISTS (
      SELECT 1
      FROM media_input_pin
      WHERE media_input_pin.input_id = media_input.id
  );

-- name: StorageDeleteMediaInput :exec
DELETE FROM media_input
WHERE id = $1;

-- name: StorageListSweepableMediaInputIDs :many
SELECT id
FROM media_input
WHERE (expires_at <= $1 OR phase = 'deleting')
  AND NOT EXISTS (
      SELECT 1
      FROM media_input_pin
      WHERE media_input_pin.input_id = media_input.id
  );

-- name: StoragePinMediaInput :exec
INSERT INTO media_input_pin (input_id, holder)
VALUES ($1, $2)
ON CONFLICT (input_id, holder) DO NOTHING;

-- name: StorageReleaseMediaInputPins :execrows
DELETE FROM media_input_pin
WHERE holder = $1;

-- name: StorageListAttachmentsOlderThan :many
SELECT id, size, created_at
FROM attachment
WHERE created_at < $1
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

-- name: StorageDeleteAttachmentsByIDs :execrows
DELETE FROM attachment
WHERE id IN (SELECT jsonb_array_elements_text(sqlc.arg('ids_json')::jsonb));
