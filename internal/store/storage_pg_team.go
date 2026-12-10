//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func mediaInputRowFromPostgres(r postgresgen.MediaInput) mediaInputRow {
	return mediaInputRow{
		id:        r.ID,
		metadata:  r.Metadata,
		size:      r.Size,
		phase:     r.Phase,
		hash:      r.Hash,
		createdAt: r.CreatedAt,
		expiresAt: r.ExpiresAt,
	}
}

func pgStorageFindMediaInput(ctx context.Context, exec db.Executor, id string) (mediaInputRow, error) {
	r, err := postgresQ(exec).StorageFindMediaInput(ctx, id)
	if err != nil {
		return mediaInputRow{}, err
	}
	return mediaInputRowFromPostgres(r), nil
}

func pgStorageMediaInputPinExists(ctx context.Context, exec db.Executor, id string) error {
	_, err := postgresQ(exec).StorageMediaInputPinExists(ctx, id)
	return err
}

func pgStorageListMediaInputs(ctx context.Context, exec db.Executor) ([]mediaInputRow, error) {
	rows, err := postgresQ(exec).StorageListMediaInputs(ctx)
	if err != nil {
		return nil, wrapErr("storage.list_media_inputs", err)
	}
	raw := make([]mediaInputRow, len(rows))
	for i, r := range rows {
		raw[i] = mediaInputRowFromPostgres(r)
	}
	return raw, nil
}

func pgStorageListPinnedMediaInputIDs(ctx context.Context, exec db.Executor) ([]string, error) {
	return postgresQ(exec).StorageListPinnedMediaInputIDs(ctx)
}

func pgStorageMediaInputQuota(ctx context.Context, exec db.Executor) (MediaInputQuota, error) {
	q, err := postgresQ(exec).StorageMediaInputQuota(ctx)
	if db.IsNotFound(err) {
		return MediaInputQuota{}, nil
	}
	if err != nil {
		return MediaInputQuota{}, wrapErr("storage.media_input_quota", err)
	}
	return MediaInputQuota{Bytes: q.Bytes, Entries: q.Entries}, nil
}

func pgStorageInsertAttachment(ctx context.Context, exec db.Executor, id, name, contentType string, size, createdAt int64) error {
	return postgresQ(exec).StorageInsertAttachment(ctx, postgresgen.StorageInsertAttachmentParams{
		ID:        id,
		Name:      name,
		Type:      contentType,
		Size:      size,
		CreatedAt: createdAt,
	})
}

func pgStorageFindAttachment(ctx context.Context, exec db.Executor, id string) (*protocol.Attachment, error) {
	r, err := postgresQ(exec).StorageFindAttachment(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("storage.find_attachment", err)
	}
	return &protocol.Attachment{Id: r.ID, Name: r.Name, Type: r.Type, Size: r.Size}, nil
}

func pgStorageFindAttachmentsByIDs(ctx context.Context, exec db.Executor, ids []string) (map[string]protocol.Attachment, error) {
	rows, err := postgresQ(exec).StorageFindAttachmentsByIDs(ctx, json.RawMessage(mustJSONStringSlice(ids)))
	if err != nil {
		return nil, wrapErr("storage.find_attachments_map", err)
	}
	out := make(map[string]protocol.Attachment, len(rows))
	for _, r := range rows {
		out[r.ID] = protocol.Attachment{Id: r.ID, Name: r.Name, Type: r.Type, Size: r.Size}
	}
	return out, nil
}

func pgStorageInsertMediaInput(ctx context.Context, exec db.Executor, id, metaJSON string, size, createdAt, expiresAt int64) error {
	return postgresQ(exec).StorageInsertMediaInput(ctx, postgresgen.StorageInsertMediaInputParams{
		ID:        id,
		Metadata:  metaJSON,
		Size:      size,
		Phase:     string(protocol.MediaInputPhaseReserved),
		CreatedAt: createdAt,
		ExpiresAt: expiresAt,
	})
}

func pgStorageSetMediaInputPhase(ctx context.Context, exec db.Executor, phase protocol.MediaInputPhase, id string) error {
	return postgresQ(exec).StorageSetMediaInputPhase(ctx, postgresgen.StorageSetMediaInputPhaseParams{
		Phase: string(phase),
		ID:    id,
	})
}

func pgStorageSetMediaInputHash(ctx context.Context, exec db.Executor, ns sql.NullString, id string) error {
	return postgresQ(exec).StorageSetMediaInputHash(ctx, postgresgen.StorageSetMediaInputHashParams{
		Hash: ns,
		ID:   id,
	})
}

func pgStorageMarkMediaInputReady(ctx context.Context, exec db.Executor, expiresAt int64, id string) error {
	return postgresQ(exec).StorageMarkMediaInputReady(ctx, postgresgen.StorageMarkMediaInputReadyParams{
		ExpiresAt: expiresAt,
		ID:        id,
	})
}

func pgStorageFailUploadingMediaInputs(ctx context.Context, exec db.Executor) (int64, error) {
	return postgresQ(exec).StorageFailUploadingMediaInputs(ctx)
}

func pgStorageMarkMediaInputDeletingIfUnpinned(ctx context.Context, exec db.Executor, id string) (int64, error) {
	return postgresQ(exec).StorageMarkMediaInputDeletingIfUnpinned(ctx, id)
}

func pgStorageDeleteMediaInput(ctx context.Context, exec db.Executor, id string) error {
	return postgresQ(exec).StorageDeleteMediaInput(ctx, id)
}

func pgStorageListSweepableMediaInputIDs(ctx context.Context, exec db.Executor, nowMs int64) ([]string, error) {
	return postgresQ(exec).StorageListSweepableMediaInputIDs(ctx, nowMs)
}

func pgStoragePinMediaInput(ctx context.Context, exec db.Executor, inputID, holder string) error {
	return postgresQ(exec).StoragePinMediaInput(ctx, postgresgen.StoragePinMediaInputParams{
		InputID: inputID,
		Holder:  holder,
	})
}

func pgStorageReleaseMediaInputPins(ctx context.Context, exec db.Executor, holder string) (int64, error) {
	return postgresQ(exec).StorageReleaseMediaInputPins(ctx, holder)
}

func pgStorageListAttachmentsOlderThan(ctx context.Context, exec db.Executor, beforeMs int64) ([]AttachmentAgeRecord, error) {
	rows, err := postgresQ(exec).StorageListAttachmentsOlderThan(ctx, beforeMs)
	if err != nil {
		return nil, wrapErr("storage.list_attachments_older_than", err)
	}
	out := make([]AttachmentAgeRecord, len(rows))
	for i, r := range rows {
		out[i] = AttachmentAgeRecord{ID: r.ID, Size: r.Size, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

func pgStorageListAllAttachmentIDs(ctx context.Context, exec db.Executor) ([]string, error) {
	return postgresQ(exec).StorageListAllAttachmentIDs(ctx)
}

func pgStorageListMediaInputHashes(ctx context.Context, exec db.Executor) ([]sql.NullString, error) {
	return postgresQ(exec).StorageListMediaInputHashes(ctx)
}

func pgStorageListActiveLibraryAttachmentIDs(ctx context.Context, exec db.Executor) ([]string, error) {
	return postgresQ(exec).StorageListActiveLibraryAttachmentIDs(ctx)
}

func pgStorageScanIssueAttachmentRefs(ctx context.Context, exec db.Executor, retain func(...string), done func() bool) error {
	rows, err := postgresQ(exec).StorageListIssueAttachmentRefs(ctx)
	if err != nil {
		return wrapErr("storage.list_referenced.issue", err)
	}
	for _, r := range rows {
		retain(r.Attachments, r.Answer.String, r.DeliveryEvidence.String)
		if done() {
			break
		}
	}
	return nil
}

func pgStorageScanIssueCommentAttachmentRefs(ctx context.Context, exec db.Executor, retain func(...string), done func() bool) error {
	rows, err := postgresQ(exec).StorageListIssueCommentAttachmentRefs(ctx)
	if err != nil {
		return wrapErr("storage.list_referenced.issue_comment", err)
	}
	for _, r := range rows {
		retain(r.Attachments, r.Body)
		if done() {
			break
		}
	}
	return nil
}

func pgStorageListMediaJobAttachmentRefs(ctx context.Context, exec db.Executor) ([]string, error) {
	return postgresQ(exec).StorageListMediaJobAttachmentRefs(ctx)
}

func pgStorageScanChannelMessageAttachmentRefs(ctx context.Context, exec db.Executor, retain func(...string), done func() bool) error {
	rows, err := postgresQ(exec).StorageListChannelMessageAttachmentRefs(ctx)
	if err != nil {
		return wrapErr("storage.list_referenced.channel_message", err)
	}
	for _, r := range rows {
		retain(r.Meta.String, r.Body)
		if done() {
			break
		}
	}
	return nil
}

func pgStorageDeleteAttachmentsByIDs(ctx context.Context, exec db.Executor, ids []string) (int64, error) {
	n, err := postgresQ(exec).StorageDeleteAttachmentsByIDs(ctx, json.RawMessage(mustJSONStringSlice(ids)))
	return n, wrapErr("delete chunked attachment", err)
}
