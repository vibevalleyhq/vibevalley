//go:build team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgChannelCreate(ctx context.Context, exec db.Executor, p sqlitegen.ChannelCreateParams) error {
	return postgresQ(exec).ChannelCreate(ctx, postgresgen.ChannelCreateParams(p))
}

func pgChannelDefaultID(ctx context.Context, exec db.Executor) (string, error) {
	return postgresQ(exec).ChannelDefaultID(ctx)
}

func pgChannelCreateDirect(ctx context.Context, exec db.Executor, p sqlitegen.ChannelCreateDirectParams) error {
	return postgresQ(exec).ChannelCreateDirect(ctx, postgresgen.ChannelCreateDirectParams(p))
}

func pgChannelClearDefault(ctx context.Context, exec db.Executor) error {
	return postgresQ(exec).ChannelClearDefault(ctx)
}

func pgChannelMakeDefault(ctx context.Context, exec db.Executor, id string) error {
	return postgresQ(exec).ChannelMakeDefault(ctx, id)
}

func pgChannelUpdateMeta(ctx context.Context, exec db.Executor, p sqlitegen.ChannelUpdateMetaParams) error {
	return postgresQ(exec).ChannelUpdateMeta(ctx, postgresgen.ChannelUpdateMetaParams(p))
}

func pgChannelCreateThread(ctx context.Context, exec db.Executor, p sqlitegen.ChannelCreateThreadParams) error {
	return postgresQ(exec).ChannelCreateThread(ctx, postgresgen.ChannelCreateThreadParams(p))
}

func pgChannelListAll(ctx context.Context, exec db.Executor) ([]ChannelRow, error) {
	rows, err := postgresQ(exec).ChannelListAll(ctx)
	if err != nil {
		return nil, wrapErr("channel.all", err)
	}
	return decodeChannelRows(rows, func(r postgresgen.Channel) sqlitegen.Channel { return sqlitegen.Channel(r) })
}

func pgChannelGetByID(ctx context.Context, exec db.Executor, id string) (sqlitegen.Channel, error) {
	r, err := postgresQ(exec).ChannelGetByID(ctx, id)
	return sqlitegen.Channel(r), err
}

func pgChannelListAllWithReadCursor(ctx context.Context, exec db.Executor, participant string) ([]sqlitegen.ChannelListAllWithReadCursorRow, error) {
	pgRows, err := postgresQ(exec).ChannelListAllWithReadCursor(ctx, participant)
	if err != nil {
		return nil, wrapErr("channel.all_with_read", err)
	}
	rows := make([]sqlitegen.ChannelListAllWithReadCursorRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.ChannelListAllWithReadCursorRow(r)
	}
	return rows, nil
}

func pgChannelListRecent(ctx context.Context, exec db.Executor, n int64) ([]ChannelRow, error) {
	rows, err := postgresQ(exec).ChannelListRecent(ctx, int32(n))
	if err != nil {
		return nil, wrapErr("channel.recent", err)
	}
	return decodeChannelRows(rows, func(r postgresgen.Channel) sqlitegen.Channel { return sqlitegen.Channel(r) })
}

func pgChannelTouch(ctx context.Context, exec db.Executor, id string, number int64) error {
	return postgresQ(exec).ChannelTouch(ctx, postgresgen.ChannelTouchParams{
		Number: number,
		ID:     id,
	})
}

func pgChannelBumpRevision(ctx context.Context, exec db.Executor, id string) (int64, error) {
	return postgresQ(exec).ChannelBumpRevision(ctx, id)
}

func pgChannelRename(ctx context.Context, exec db.Executor, p sqlitegen.ChannelRenameParams) error {
	return postgresQ(exec).ChannelRename(ctx, postgresgen.ChannelRenameParams(p))
}

func pgChannelSetCategory(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetCategoryParams) error {
	return postgresQ(exec).ChannelSetCategory(ctx, postgresgen.ChannelSetCategoryParams(p))
}

func pgChannelSetPosition(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetPositionParams) error {
	return postgresQ(exec).ChannelSetPosition(ctx, postgresgen.ChannelSetPositionParams(p))
}

func pgChannelSetArchived(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetArchivedParams) error {
	return postgresQ(exec).ChannelSetArchived(ctx, postgresgen.ChannelSetArchivedParams(p))
}

func pgChannelSetNotify(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetNotifyParams) error {
	return postgresQ(exec).ChannelSetNotify(ctx, postgresgen.ChannelSetNotifyParams(p))
}

func pgChannelDelete(ctx context.Context, exec db.Executor, id string) error {
	nullID := sql.NullString{String: id, Valid: true}
	q := postgresQ(exec)
	if err := q.ChannelDeleteInboxForChannelAndThreads(ctx, id); err != nil {
		return wrapErr("channel.delete.inbox", err)
	}
	if err := q.ChannelDeleteThreadMessages(ctx, nullID); err != nil {
		return wrapErr("channel.delete.thread_msgs", err)
	}
	if err := q.ChannelDeleteParticipantsForChannelAndThreads(ctx, id); err != nil {
		return wrapErr("channel.delete.participants", err)
	}
	if err := q.ChannelDeleteThreadsByParent(ctx, nullID); err != nil {
		return wrapErr("channel.delete.threads", err)
	}
	if err := q.ChannelDeleteMessagesByChannel(ctx, id); err != nil {
		return wrapErr("channel.delete.msgs", err)
	}
	return wrapErr("channel.delete.channel", q.ChannelDeleteNonDefault(ctx, id))
}

func pgChannelCountTopicThreads(ctx context.Context, exec db.Executor, nullID sql.NullString) (int64, error) {
	return postgresQ(exec).ChannelCountTopicThreads(ctx, nullID)
}

func pgChannelListUnreadOf(ctx context.Context, exec db.Executor, participant, channelID string) ([]sqlitegen.ChannelListUnreadOfRow, error) {
	pgRows, err := postgresQ(exec).ChannelListUnreadOf(ctx, postgresgen.ChannelListUnreadOfParams{
		Participant: participant,
		ChannelID:   channelID,
	})
	if err != nil {
		return nil, wrapErr("channel.unread_of", err)
	}
	rows := make([]sqlitegen.ChannelListUnreadOfRow, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.ChannelListUnreadOfRow(r)
	}
	return rows, nil
}

func pgChannelGetDirectoryParticipant(ctx context.Context, exec db.Executor, participantID string) (sqlitegen.ChannelParticipant, error) {
	r, err := postgresQ(exec).ChannelGetDirectoryParticipant(ctx, participantID)
	return sqlitegen.ChannelParticipant(r), err
}

func pgChannelUpsertDirectoryParticipant(ctx context.Context, exec db.Executor, p sqlitegen.ChannelUpsertDirectoryParticipantParams) error {
	return postgresQ(exec).ChannelUpsertDirectoryParticipant(ctx, postgresgen.ChannelUpsertDirectoryParticipantParams(p))
}

func pgChannelUpsertRoomParticipant(ctx context.Context, exec db.Executor, p sqlitegen.ChannelUpsertRoomParticipantParams) error {
	return postgresQ(exec).ChannelUpsertRoomParticipant(ctx, postgresgen.ChannelUpsertRoomParticipantParams(p))
}

func pgChannelAddMember(ctx context.Context, exec db.Executor, p sqlitegen.ChannelAddMemberParams) error {
	return postgresQ(exec).ChannelAddMember(ctx, postgresgen.ChannelAddMemberParams(p))
}

func pgChannelSetReadCursor(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetReadCursorParams) error {
	return postgresQ(exec).ChannelSetReadCursor(ctx, postgresgen.ChannelSetReadCursorParams(p))
}

func pgChannelAddParticipant(ctx context.Context, exec db.Executor, p sqlitegen.ChannelAddParticipantParams) error {
	return postgresQ(exec).ChannelAddParticipant(ctx, postgresgen.ChannelAddParticipantParams(p))
}

func pgChannelListParticipants(ctx context.Context, exec db.Executor) ([]sqlitegen.ChannelParticipant, error) {
	pgRows, err := postgresQ(exec).ChannelListParticipants(ctx)
	if err != nil {
		return nil, wrapErr("channel.participants", err)
	}
	rows := make([]sqlitegen.ChannelParticipant, len(pgRows))
	for i, r := range pgRows {
		rows[i] = sqlitegen.ChannelParticipant(r)
	}
	return rows, nil
}

func pgChannelMarkParticipantLeft(ctx context.Context, exec db.Executor, p sqlitegen.ChannelMarkParticipantLeftParams) error {
	return postgresQ(exec).ChannelMarkParticipantLeft(ctx, postgresgen.ChannelMarkParticipantLeftParams(p))
}

func pgChannelRemoveMember(ctx context.Context, exec db.Executor, p sqlitegen.ChannelRemoveMemberParams) error {
	return postgresQ(exec).ChannelRemoveMember(ctx, postgresgen.ChannelRemoveMemberParams(p))
}

func pgChannelRemoveMemberFromAll(ctx context.Context, exec db.Executor, p sqlitegen.ChannelRemoveMemberFromAllParams) error {
	return postgresQ(exec).ChannelRemoveMemberFromAll(ctx, postgresgen.ChannelRemoveMemberFromAllParams(p))
}

func pgChannelInsertMention(ctx context.Context, exec db.Executor, p sqlitegen.ChannelInsertMentionParams) error {
	return postgresQ(exec).ChannelInsertMention(ctx, postgresgen.ChannelInsertMentionParams(p))
}

func pgChannelDeleteMentionsForMessage(ctx context.Context, exec db.Executor, message string) error {
	return postgresQ(exec).ChannelDeleteMentionsForMessage(ctx, message)
}

func pgChannelGetReadCursor(ctx context.Context, exec db.Executor, p sqlitegen.ChannelGetReadCursorParams) (int64, error) {
	return postgresQ(exec).ChannelGetReadCursor(ctx, postgresgen.ChannelGetReadCursorParams(p))
}

func pgChannelMarkUnread(ctx context.Context, exec db.Executor, p sqlitegen.ChannelMarkUnreadParams) error {
	return postgresQ(exec).ChannelMarkUnread(ctx, postgresgen.ChannelMarkUnreadParams(p))
}
