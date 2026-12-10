//go:build !team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgChannelLockForMessageInsert(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("channel.insert_message.lock_channel", db.ErrTeamNotEnabled)
}

func pgChannelInsertMessage(_ context.Context, _ db.Executor, _ sqlitegen.ChannelInsertMessageParams) (int64, error) {
	return 0, wrapErr("channel.insert_message", db.ErrTeamNotEnabled)
}

func pgChannelGetMessageBySendKey(_ context.Context, _ db.Executor, _ sqlitegen.ChannelGetMessageBySendKeyParams) (sqlitegen.ChannelMessage, error) {
	return sqlitegen.ChannelMessage{}, wrapErr("channel.message_by_send_key", db.ErrTeamNotEnabled)
}

func pgChannelEditMessage(_ context.Context, _ db.Executor, _ sqlitegen.ChannelEditMessageParams) error {
	return wrapErr("channel.edit_message", db.ErrTeamNotEnabled)
}

func pgChannelGetActiveMessageChannelID(_ context.Context, _ db.Executor, _ string) (string, error) {
	return "", wrapErr("channel.delete_message.lookup", db.ErrTeamNotEnabled)
}

func pgChannelSoftDeleteMessage(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSoftDeleteMessageParams) error {
	return wrapErr("channel.delete_message.update", db.ErrTeamNotEnabled)
}

func pgChannelDecrementThreadReplyCount(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("channel.delete_message.dec_reply", db.ErrTeamNotEnabled)
}

func pgChannelSetMessageReactions(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetMessageReactionsParams) error {
	return wrapErr("channel.set_reactions", db.ErrTeamNotEnabled)
}

func pgChannelSetMessagePinned(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetMessagePinnedParams) error {
	return wrapErr("channel.set_pinned", db.ErrTeamNotEnabled)
}

func pgChannelSetMessageMeta(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetMessageMetaParams) error {
	return wrapErr("channel.set_meta", db.ErrTeamNotEnabled)
}

func pgChannelGetMessageByID(_ context.Context, _ db.Executor, _ string) (sqlitegen.ChannelMessage, error) {
	return sqlitegen.ChannelMessage{}, wrapErr("channel.message_by_id", db.ErrTeamNotEnabled)
}

func pgChannelGetMessageByNumber(_ context.Context, _ db.Executor, _ sqlitegen.ChannelGetMessageByNumberParams) (sqlitegen.ChannelMessage, error) {
	return sqlitegen.ChannelMessage{}, wrapErr("channel.message_by_number", db.ErrTeamNotEnabled)
}

func pgChannelListUserMentions(_ context.Context, _ db.Executor, _ string) ([]PlacedRow, error) {
	return nil, wrapErr("channel.user_mentions", db.ErrTeamNotEnabled)
}

func pgChannelListMessagesBefore(_ context.Context, _ db.Executor, _ string, _ int64, _ int) ([]MsgRow, error) {
	return nil, wrapErr("channel.messages_cursor", db.ErrTeamNotEnabled)
}

func pgChannelListMessagesAfter(_ context.Context, _ db.Executor, _ string, _ int64, _ int) ([]MsgRow, error) {
	return nil, wrapErr("channel.messages_cursor", db.ErrTeamNotEnabled)
}

func pgChannelListMessagesChangedAfter(_ context.Context, _ db.Executor, _ string, _ int64, _ int) ([]MsgRow, error) {
	return nil, wrapErr("channel.messages_cursor", db.ErrTeamNotEnabled)
}

func pgChannelListRecentReports(_ context.Context, _ db.Executor, _ int) ([]MsgRow, error) {
	return nil, wrapErr("channel.recent_reports", db.ErrTeamNotEnabled)
}

func pgChannelListReportsAfter(_ context.Context, _ db.Executor, _ string, _ int) ([]MsgRow, error) {
	return nil, wrapErr("channel.reports_after", db.ErrTeamNotEnabled)
}

func pgChannelFindRecentDuplicate(_ context.Context, _ db.Executor, _ sqlitegen.ChannelFindRecentDuplicateParams) (string, error) {
	return "", wrapErr("channel.recent_duplicate", db.ErrTeamNotEnabled)
}

func pgChannelCountUserUnread(_ context.Context, _ db.Executor, _ sqlitegen.ChannelCountUserUnreadParams) (int64, error) {
	return 0, wrapErr("channel.user_unread", db.ErrTeamNotEnabled)
}

func pgChannelListUserUnreadBatch(_ context.Context, _ db.Executor, _ string, _ []string, _ map[string]int64) error {
	return wrapErr("channel.user_unread_batch", db.ErrTeamNotEnabled)
}

func pgChannelListMessageBodiesByIDs(_ context.Context, _ db.Executor, _ []string, _ map[string]string) error {
	return wrapErr("channel.message_bodies_by_ids", db.ErrTeamNotEnabled)
}

func pgChannelListMessagesByChannelNumbers(_ context.Context, _ db.Executor, _ []ChannelNumberKey, _ map[string]MsgRow) (map[string]MsgRow, error) {
	return nil, wrapErr("channel.messages_by_channel_numbers", db.ErrTeamNotEnabled)
}

func pgChannelListCallersOf(_ context.Context, _ db.Executor, _ sqlitegen.ChannelListCallersOfParams) ([]string, error) {
	return nil, wrapErr("channel.callers_of", db.ErrTeamNotEnabled)
}

func pgChannelListUnseenIn(_ context.Context, _ db.Executor, _ sqlitegen.ChannelListUnseenInParams) ([]string, error) {
	return nil, wrapErr("channel.unseen_in", db.ErrTeamNotEnabled)
}

func pgChannelCountNoticeSinceUser(_ context.Context, _ db.Executor, _, _ string) (int64, error) {
	return 0, wrapErr("channel.notice_since_user", db.ErrTeamNotEnabled)
}

func pgChannelListPinnedIn(_ context.Context, _ db.Executor, _ string) ([]MsgRow, error) {
	return nil, wrapErr("channel.pinned_in", db.ErrTeamNotEnabled)
}

func pgChannelSearchMessagesLike(_ context.Context, _ db.Executor, _ SearchParams, _, _ string) ([]PlacedRow, error) {
	return nil, wrapErr("channel.search_messages", db.ErrTeamNotEnabled)
}

func pgChannelGetNotificationReceipt(_ context.Context, _ db.Executor, _ sqlitegen.ChannelGetNotificationReceiptParams) (sqlitegen.ChannelGetNotificationReceiptRow, error) {
	return sqlitegen.ChannelGetNotificationReceiptRow{}, wrapErr("channel.notification_receipt", db.ErrTeamNotEnabled)
}

func pgChannelListMessageLocations(_ context.Context, _ db.Executor, _ []string, _ map[string]MessageLocation) error {
	return wrapErr("channel.message_locations", db.ErrTeamNotEnabled)
}
