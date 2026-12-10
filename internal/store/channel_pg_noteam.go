//go:build !team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgChannelCreate(_ context.Context, _ db.Executor, _ sqlitegen.ChannelCreateParams) error {
	return wrapErr("channel.create", db.ErrTeamNotEnabled)
}

func pgChannelDefaultID(_ context.Context, _ db.Executor) (string, error) {
	return "", wrapErr("channel.default_id", db.ErrTeamNotEnabled)
}

func pgChannelCreateDirect(_ context.Context, _ db.Executor, _ sqlitegen.ChannelCreateDirectParams) error {
	return wrapErr("channel.create_direct", db.ErrTeamNotEnabled)
}

func pgChannelClearDefault(_ context.Context, _ db.Executor) error {
	return wrapErr("channel.clear_default", db.ErrTeamNotEnabled)
}

func pgChannelMakeDefault(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("channel.make_default", db.ErrTeamNotEnabled)
}

func pgChannelUpdateMeta(_ context.Context, _ db.Executor, _ sqlitegen.ChannelUpdateMetaParams) error {
	return wrapErr("channel.update", db.ErrTeamNotEnabled)
}

func pgChannelCreateThread(_ context.Context, _ db.Executor, _ sqlitegen.ChannelCreateThreadParams) error {
	return wrapErr("channel.create_thread", db.ErrTeamNotEnabled)
}

func pgChannelListAll(_ context.Context, _ db.Executor) ([]ChannelRow, error) {
	return nil, wrapErr("channel.all", db.ErrTeamNotEnabled)
}

func pgChannelGetByID(_ context.Context, _ db.Executor, _ string) (sqlitegen.Channel, error) {
	return sqlitegen.Channel{}, wrapErr("channel.get", db.ErrTeamNotEnabled)
}

func pgChannelListAllWithReadCursor(_ context.Context, _ db.Executor, _ string) ([]sqlitegen.ChannelListAllWithReadCursorRow, error) {
	return nil, wrapErr("channel.all_with_read", db.ErrTeamNotEnabled)
}

func pgChannelListRecent(_ context.Context, _ db.Executor, _ int64) ([]ChannelRow, error) {
	return nil, wrapErr("channel.recent", db.ErrTeamNotEnabled)
}

func pgChannelTouch(_ context.Context, _ db.Executor, _ string, _ int64) error {
	return wrapErr("channel.touch", db.ErrTeamNotEnabled)
}

func pgChannelBumpRevision(_ context.Context, _ db.Executor, _ string) (int64, error) {
	return 0, wrapErr("channel.bump_revision", db.ErrTeamNotEnabled)
}

func pgChannelRename(_ context.Context, _ db.Executor, _ sqlitegen.ChannelRenameParams) error {
	return wrapErr("channel.rename", db.ErrTeamNotEnabled)
}

func pgChannelSetCategory(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetCategoryParams) error {
	return wrapErr("channel.set_category", db.ErrTeamNotEnabled)
}

func pgChannelSetPosition(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetPositionParams) error {
	return wrapErr("update channel.position", db.ErrTeamNotEnabled)
}

func pgChannelSetArchived(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetArchivedParams) error {
	return wrapErr("channel.set_archived", db.ErrTeamNotEnabled)
}

func pgChannelSetNotify(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetNotifyParams) error {
	return wrapErr("update channel.notify", db.ErrTeamNotEnabled)
}

func pgChannelDelete(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("channel.delete.channel", db.ErrTeamNotEnabled)
}

func pgChannelCountTopicThreads(_ context.Context, _ db.Executor, _ sql.NullString) (int64, error) {
	return 0, wrapErr("channel.topic_threads_in", db.ErrTeamNotEnabled)
}

func pgChannelListUnreadOf(_ context.Context, _ db.Executor, _, _ string) ([]sqlitegen.ChannelListUnreadOfRow, error) {
	return nil, wrapErr("channel.unread_of", db.ErrTeamNotEnabled)
}

func pgChannelGetDirectoryParticipant(_ context.Context, _ db.Executor, _ string) (sqlitegen.ChannelParticipant, error) {
	return sqlitegen.ChannelParticipant{}, wrapErr("channel.directory_row", db.ErrTeamNotEnabled)
}

func pgChannelUpsertDirectoryParticipant(_ context.Context, _ db.Executor, _ sqlitegen.ChannelUpsertDirectoryParticipantParams) error {
	return wrapErr("channel.upsert_participant.dir", db.ErrTeamNotEnabled)
}

func pgChannelUpsertRoomParticipant(_ context.Context, _ db.Executor, _ sqlitegen.ChannelUpsertRoomParticipantParams) error {
	return wrapErr("channel.upsert_participant.room", db.ErrTeamNotEnabled)
}

func pgChannelAddMember(_ context.Context, _ db.Executor, _ sqlitegen.ChannelAddMemberParams) error {
	return wrapErr("channel.upsert_room_participant", db.ErrTeamNotEnabled)
}

func pgChannelSetReadCursor(_ context.Context, _ db.Executor, _ sqlitegen.ChannelSetReadCursorParams) error {
	return wrapErr("channel.upsert_room_participant", db.ErrTeamNotEnabled)
}

func pgChannelAddParticipant(_ context.Context, _ db.Executor, _ sqlitegen.ChannelAddParticipantParams) error {
	return wrapErr("channel.add_participant", db.ErrTeamNotEnabled)
}

func pgChannelListParticipants(_ context.Context, _ db.Executor) ([]sqlitegen.ChannelParticipant, error) {
	return nil, wrapErr("channel.participants", db.ErrTeamNotEnabled)
}

func pgChannelMarkParticipantLeft(_ context.Context, _ db.Executor, _ sqlitegen.ChannelMarkParticipantLeftParams) error {
	return wrapErr("channel.participant_left", db.ErrTeamNotEnabled)
}

func pgChannelRemoveMember(_ context.Context, _ db.Executor, _ sqlitegen.ChannelRemoveMemberParams) error {
	return wrapErr("channel.remove_member", db.ErrTeamNotEnabled)
}

func pgChannelRemoveMemberFromAll(_ context.Context, _ db.Executor, _ sqlitegen.ChannelRemoveMemberFromAllParams) error {
	return wrapErr("channel.remove_from_all", db.ErrTeamNotEnabled)
}

func pgChannelInsertMention(_ context.Context, _ db.Executor, _ sqlitegen.ChannelInsertMentionParams) error {
	return wrapErr("channel.insert_mention", db.ErrTeamNotEnabled)
}

func pgChannelDeleteMentionsForMessage(_ context.Context, _ db.Executor, _ string) error {
	return wrapErr("channel.delete_mentions", db.ErrTeamNotEnabled)
}

func pgChannelGetReadCursor(_ context.Context, _ db.Executor, _ sqlitegen.ChannelGetReadCursorParams) (int64, error) {
	return 0, wrapErr("channel.read_cursor", db.ErrTeamNotEnabled)
}

func pgChannelMarkUnread(_ context.Context, _ db.Executor, _ sqlitegen.ChannelMarkUnreadParams) error {
	return wrapErr("channel.upsert_room_participant", db.ErrTeamNotEnabled)
}
