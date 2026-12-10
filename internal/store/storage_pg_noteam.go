//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func pgStorageFindMediaInput(_ context.Context, _ db.Executor, _ string) (mediaInputRow, error) {
	return mediaInputRow{}, wrapErr("storage.find_media_input", db.ErrTeamNotEnabled)
}

func pgStorageMediaInputPinExists(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("storage.find_media_input.pin", db.ErrTeamNotEnabled)
}

func pgStorageListMediaInputs(_ context.Context, _ db.Executor) ([]mediaInputRow, error) {
	return nil, wrapErr("storage.list_media_inputs", db.ErrTeamNotEnabled)
}

func pgStorageListPinnedMediaInputIDs(_ context.Context, _ db.Executor) ([]string, error) {
	return nil, wrapErr("storage.list_media_inputs.pins", db.ErrTeamNotEnabled)
}

func pgStorageMediaInputQuota(_ context.Context, _ db.Executor) (MediaInputQuota, error) {
	return MediaInputQuota{}, wrapErr("storage.media_input_quota", db.ErrTeamNotEnabled)
}

func pgStorageInsertAttachment(_ context.Context, _ db.Executor, _, _, _ string, _, _ int64) error {
	return wrapErr("storage.insert_attachment", db.ErrTeamNotEnabled)
}

func pgStorageFindAttachment(_ context.Context, _ db.Executor, _ string) (*protocol.Attachment, error) {
	return nil, wrapErr("storage.find_attachment", db.ErrTeamNotEnabled)
}

func pgStorageFindAttachmentsByIDs(_ context.Context, _ db.Executor, _ []string) (map[string]protocol.Attachment, error) {
	return nil, wrapErr("storage.find_attachments_map", db.ErrTeamNotEnabled)
}

func pgStorageInsertMediaInput(_ context.Context, _ db.Executor, _, _ string, _, _, _ int64) error {
	return wrapErr("storage.reserve_media_input.insert", db.ErrTeamNotEnabled)
}

func pgStorageSetMediaInputPhase(_ context.Context, _ db.Executor, _ protocol.MediaInputPhase, _ string) error {
	return wrapErr("update media_input.phase", db.ErrTeamNotEnabled)
}

func pgStorageSetMediaInputHash(_ context.Context, _ db.Executor, _ sql.NullString, _ string) error {
	return wrapErr("update media_input.hash", db.ErrTeamNotEnabled)
}

func pgStorageMarkMediaInputReady(_ context.Context, _ db.Executor, _ int64, _ string) error {
	return wrapErr("storage.mark_media_input_ready", db.ErrTeamNotEnabled)
}

func pgStorageFailUploadingMediaInputs(_ context.Context, _ db.Executor) (int64, error) {
	return 0, wrapErr("storage.fail_uploading_media_inputs", db.ErrTeamNotEnabled)
}

func pgStorageMarkMediaInputDeletingIfUnpinned(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("storage.mark_media_input_deleting", db.ErrTeamNotEnabled)
}

func pgStorageDeleteMediaInput(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("delete media_input", db.ErrTeamNotEnabled)
}

func pgStorageListSweepableMediaInputIDs(_ context.Context, _ db.Executor, _ int64) ([]string, error) {
	return nil, wrapErr("storage.list_sweepable_media_input_ids", db.ErrTeamNotEnabled)
}

func pgStoragePinMediaInput(_ context.Context, _ db.Executor, _, _ string) error {
	return wrapErr("storage.pin_media_input", db.ErrTeamNotEnabled)
}

func pgStorageReleaseMediaInputPins(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("storage.release_media_input_pins", db.ErrTeamNotEnabled)
}

func pgStorageListAttachmentsOlderThan(_ context.Context, _ db.Executor, _ int64) ([]AttachmentAgeRecord, error) {
	return nil, wrapErr("storage.list_attachments_older_than", db.ErrTeamNotEnabled)
}

func pgStorageListAllAttachmentIDs(_ context.Context, _ db.Executor) ([]string, error) {
	return nil, wrapErr("storage.list_all_attachment_ids", db.ErrTeamNotEnabled)
}

func pgStorageListMediaInputHashes(_ context.Context, _ db.Executor) ([]sql.NullString, error) {
	return nil, wrapErr("storage.list_referenced.media_input", db.ErrTeamNotEnabled)
}

func pgStorageListActiveLibraryAttachmentIDs(_ context.Context, _ db.Executor) ([]string, error) {
	return nil, wrapErr("storage.list_referenced.library", db.ErrTeamNotEnabled)
}

func pgStorageScanIssueAttachmentRefs(_ context.Context, _ db.Executor, _ func(...string), _ func() bool) error {
	return wrapErr("storage.list_referenced.issue", db.ErrTeamNotEnabled)
}

func pgStorageScanIssueCommentAttachmentRefs(_ context.Context, _ db.Executor, _ func(...string), _ func() bool) error {
	return wrapErr("storage.list_referenced.issue_comment", db.ErrTeamNotEnabled)
}

func pgStorageListMediaJobAttachmentRefs(_ context.Context, _ db.Executor) ([]string, error) {
	return nil, wrapErr("storage.list_referenced.media_job", db.ErrTeamNotEnabled)
}

func pgStorageScanChannelMessageAttachmentRefs(_ context.Context, _ db.Executor, _ func(...string), _ func() bool) error {
	return wrapErr("storage.list_referenced.channel_message", db.ErrTeamNotEnabled)
}

func pgStorageDeleteAttachmentsByIDs(_ context.Context, _ db.Executor, _ []string) (int64, error) {
	return 0, wrapErr("delete chunked attachment", db.ErrTeamNotEnabled)
}
