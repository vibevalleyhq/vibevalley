//go:build team

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgChannelLockForMessageInsert(ctx context.Context, exec db.Executor, channelID string) error {
	// Lock the parent channel row so concurrent PG READ COMMITTED inserts
	// serialize their MAX(number)+1 computation cleanly without 23505 races.
	if _, err := postgresQ(exec).ChannelLockForMessageInsert(ctx, channelID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return wrapErr("channel.insert_message.lock_channel", err)
	}
	return nil
}

func pgChannelInsertMessage(ctx context.Context, exec db.Executor, p sqlitegen.ChannelInsertMessageParams) (int64, error) {
	return postgresQ(exec).ChannelInsertMessage(ctx, postgresgen.ChannelInsertMessageParams(p))
}

func pgChannelGetMessageBySendKey(ctx context.Context, exec db.Executor, p sqlitegen.ChannelGetMessageBySendKeyParams) (sqlitegen.ChannelMessage, error) {
	r, err := postgresQ(exec).ChannelGetMessageBySendKey(ctx, postgresgen.ChannelGetMessageBySendKeyParams(p))
	return sqlitegen.ChannelMessage(r), err
}

func pgChannelEditMessage(ctx context.Context, exec db.Executor, p sqlitegen.ChannelEditMessageParams) error {
	return postgresQ(exec).ChannelEditMessage(ctx, postgresgen.ChannelEditMessageParams(p))
}

func pgChannelGetActiveMessageChannelID(ctx context.Context, exec db.Executor, id string) (string, error) {
	return postgresQ(exec).ChannelGetActiveMessageChannelID(ctx, id)
}

func pgChannelSoftDeleteMessage(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSoftDeleteMessageParams) error {
	return postgresQ(exec).ChannelSoftDeleteMessage(ctx, postgresgen.ChannelSoftDeleteMessageParams(p))
}

func pgChannelDecrementThreadReplyCount(ctx context.Context, exec db.Executor, chID string) error {
	return postgresQ(exec).ChannelDecrementThreadReplyCount(ctx, chID)
}

func pgChannelSetMessageReactions(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetMessageReactionsParams) error {
	return postgresQ(exec).ChannelSetMessageReactions(ctx, postgresgen.ChannelSetMessageReactionsParams(p))
}

func pgChannelSetMessagePinned(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetMessagePinnedParams) error {
	return postgresQ(exec).ChannelSetMessagePinned(ctx, postgresgen.ChannelSetMessagePinnedParams(p))
}

func pgChannelSetMessageMeta(ctx context.Context, exec db.Executor, p sqlitegen.ChannelSetMessageMetaParams) error {
	return postgresQ(exec).ChannelSetMessageMeta(ctx, postgresgen.ChannelSetMessageMetaParams(p))
}

func pgChannelGetMessageByID(ctx context.Context, exec db.Executor, id string) (sqlitegen.ChannelMessage, error) {
	r, err := postgresQ(exec).ChannelGetMessageByID(ctx, id)
	return sqlitegen.ChannelMessage(r), err
}

func pgChannelGetMessageByNumber(ctx context.Context, exec db.Executor, p sqlitegen.ChannelGetMessageByNumberParams) (sqlitegen.ChannelMessage, error) {
	r, err := postgresQ(exec).ChannelGetMessageByNumber(ctx, postgresgen.ChannelGetMessageByNumberParams(p))
	return sqlitegen.ChannelMessage(r), err
}

func pgChannelListUserMentions(ctx context.Context, exec db.Executor, viewer string) ([]PlacedRow, error) {
	rows, err := postgresQ(exec).ChannelListUserMentions(ctx, viewer)
	if err != nil {
		return nil, wrapErr("channel.user_mentions", err)
	}
	return decodePlacedRows(rows, func(r postgresgen.ChannelListUserMentionsRow) channelPlacedSQLRow { return channelPlacedSQLRow(r) })
}

func pgChannelListMessagesBefore(ctx context.Context, exec db.Executor, channelID string, number int64, n int) ([]MsgRow, error) {
	rows, err := postgresQ(exec).ChannelListMessagesBefore(ctx, postgresgen.ChannelListMessagesBeforeParams{
		ChannelID: channelID,
		Number:    number,
		Limit:     int32(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows, func(r postgresgen.ChannelMessage) sqlitegen.ChannelMessage { return sqlitegen.ChannelMessage(r) })
}

func pgChannelListMessagesAfter(ctx context.Context, exec db.Executor, channelID string, number int64, n int) ([]MsgRow, error) {
	rows, err := postgresQ(exec).ChannelListMessagesAfter(ctx, postgresgen.ChannelListMessagesAfterParams{
		ChannelID: channelID,
		Number:    number,
		Limit:     int32(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows, func(r postgresgen.ChannelMessage) sqlitegen.ChannelMessage { return sqlitegen.ChannelMessage(r) })
}

func pgChannelListMessagesChangedAfter(ctx context.Context, exec db.Executor, channelID string, revision int64, n int) ([]MsgRow, error) {
	rows, err := postgresQ(exec).ChannelListMessagesChangedAfter(ctx, postgresgen.ChannelListMessagesChangedAfterParams{
		ChannelID: channelID,
		Revision:  revision,
		Limit:     int32(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows, func(r postgresgen.ChannelMessage) sqlitegen.ChannelMessage { return sqlitegen.ChannelMessage(r) })
}

func pgChannelListRecentReports(ctx context.Context, exec db.Executor, n int) ([]MsgRow, error) {
	rows, err := postgresQ(exec).ChannelListRecentReports(ctx, int32(n))
	if err != nil {
		return nil, wrapErr("channel.recent_reports", err)
	}
	return decodeMsgRows(rows, func(r postgresgen.ChannelMessage) sqlitegen.ChannelMessage { return sqlitegen.ChannelMessage(r) })
}

func pgChannelListReportsAfter(ctx context.Context, exec db.Executor, after string, n int) ([]MsgRow, error) {
	rows, err := postgresQ(exec).ChannelListReportsAfter(ctx, postgresgen.ChannelListReportsAfterParams{
		ID:    after,
		Limit: int32(n),
	})
	if err != nil {
		return nil, wrapErr("channel.reports_after", err)
	}
	return decodeMsgRows(rows, func(r postgresgen.ChannelMessage) sqlitegen.ChannelMessage { return sqlitegen.ChannelMessage(r) })
}

func pgChannelFindRecentDuplicate(ctx context.Context, exec db.Executor, p sqlitegen.ChannelFindRecentDuplicateParams) (string, error) {
	return postgresQ(exec).ChannelFindRecentDuplicate(ctx, postgresgen.ChannelFindRecentDuplicateParams(p))
}

func pgChannelCountUserUnread(ctx context.Context, exec db.Executor, p sqlitegen.ChannelCountUserUnreadParams) (int64, error) {
	return postgresQ(exec).ChannelCountUserUnread(ctx, postgresgen.ChannelCountUserUnreadParams(p))
}

func pgChannelListUserUnreadBatch(ctx context.Context, exec db.Executor, viewer string, chunk []string, dst map[string]int64) error {
	rows, err := postgresQ(exec).ChannelListUserUnreadBatch(ctx, postgresgen.ChannelListUserUnreadBatchParams{
		Viewer:         viewer,
		ChannelIdsJson: json.RawMessage(mustJSONStringSlice(chunk)),
	})
	if err != nil {
		return wrapErr("channel.user_unread_batch", err)
	}
	for _, r := range rows {
		dst[r.ChannelID] = r.UnreadCount
	}
	return nil
}

func pgChannelListMessageBodiesByIDs(ctx context.Context, exec db.Executor, chunk []string, dst map[string]string) error {
	rows, err := postgresQ(exec).ChannelListMessageBodiesByIDs(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return wrapErr("channel.message_bodies_by_ids", err)
	}
	for _, r := range rows {
		dst[r.ID] = r.Body
	}
	return nil
}

func pgChannelListMessagesByChannelNumbers(ctx context.Context, exec db.Executor, pairs []ChannelNumberKey, out map[string]MsgRow) (map[string]MsgRow, error) {
	chunkSize := db.BatchChunkRows(2)
	for start := 0; start < len(pairs); start += chunkSize {
		end := min(start+chunkSize, len(pairs))
		chunk := pairs[start:end]
		channelIDs := make([]string, len(chunk))
		pairKeys := make([]string, len(chunk))
		for i, p := range chunk {
			channelIDs[i] = p.ChannelID
			pairKeys[i] = fmt.Sprintf("%s:%d", p.ChannelID, p.Number)
		}
		rows, err := postgresQ(exec).ChannelListMessagesByChannelNumbers(ctx, postgresgen.ChannelListMessagesByChannelNumbersParams{
			ChannelIdsJson: json.RawMessage(mustJSONStringSlice(channelIDs)),
			PairKeysJson:   json.RawMessage(mustJSONStringSlice(pairKeys)),
		})
		if err != nil {
			return nil, wrapErr("channel.messages_by_channel_numbers", err)
		}
		items, err := decodeMsgRows(rows, func(r postgresgen.ChannelMessage) sqlitegen.ChannelMessage { return sqlitegen.ChannelMessage(r) })
		if err != nil {
			return nil, err
		}
		for _, m := range items {
			out[m.ChannelID] = m
		}
	}
	return out, nil
}

func pgChannelListCallersOf(ctx context.Context, exec db.Executor, p sqlitegen.ChannelListCallersOfParams) ([]string, error) {
	return postgresQ(exec).ChannelListCallersOf(ctx, postgresgen.ChannelListCallersOfParams(p))
}

func pgChannelListUnseenIn(ctx context.Context, exec db.Executor, p sqlitegen.ChannelListUnseenInParams) ([]string, error) {
	return postgresQ(exec).ChannelListUnseenIn(ctx, postgresgen.ChannelListUnseenInParams(p))
}

func pgChannelCountNoticeSinceUser(ctx context.Context, exec db.Executor, channelID, code string) (int64, error) {
	return postgresQ(exec).ChannelCountNoticeSinceUser(ctx, postgresgen.ChannelCountNoticeSinceUserParams{
		ChannelID: channelID,
		Code:      code,
	})
}

func pgChannelListPinnedIn(ctx context.Context, exec db.Executor, channelID string) ([]MsgRow, error) {
	rows, err := postgresQ(exec).ChannelListPinnedIn(ctx, channelID)
	if err != nil {
		return nil, wrapErr("channel.pinned_in", err)
	}
	return decodeMsgRows(rows, func(r postgresgen.ChannelMessage) sqlitegen.ChannelMessage { return sqlitegen.ChannelMessage(r) })
}

func pgChannelSearchMessagesLike(ctx context.Context, exec db.Executor, q SearchParams, senderLower, textLower string) ([]PlacedRow, error) {
	var likePattern string
	if q.Text != "" {
		likePattern = "%" + db.EscapeLike(textLower) + "%"
	}
	rows, err := postgresQ(exec).ChannelSearchMessagesLike(ctx, postgresgen.ChannelSearchMessagesLikeParams{
		AfterTs:        q.After,
		BeforeTs:       q.Before,
		FilterText:     q.Text != "",
		LikePattern:    likePattern,
		FilterChannel:  q.Channel != "",
		ChannelID:      q.Channel,
		FilterSender:   q.Sender != "",
		Sender:         q.Sender,
		SenderLower:    senderLower,
		FilterHasFile:  q.HasFile,
		FilterHasImage: q.HasImage,
		FilterHasLink:  q.HasLink,
		LimitN:         q.N,
	})
	if err != nil {
		return nil, wrapErr("channel.search_messages", err)
	}
	return decodePlacedRows(rows, func(r postgresgen.ChannelSearchMessagesLikeRow) channelPlacedSQLRow { return channelPlacedSQLRow(r) })
}

func pgChannelGetNotificationReceipt(ctx context.Context, exec db.Executor, p sqlitegen.ChannelGetNotificationReceiptParams) (sqlitegen.ChannelGetNotificationReceiptRow, error) {
	r, err := postgresQ(exec).ChannelGetNotificationReceipt(ctx, postgresgen.ChannelGetNotificationReceiptParams(p))
	return sqlitegen.ChannelGetNotificationReceiptRow(r), err
}

func pgChannelListMessageLocations(ctx context.Context, exec db.Executor, chunk []string, dst map[string]MessageLocation) error {
	rows, err := postgresQ(exec).ChannelListMessageLocations(ctx, json.RawMessage(mustJSONStringSlice(chunk)))
	if err != nil {
		return wrapErr("channel.message_locations", err)
	}
	for _, r := range rows {
		dst[r.ID] = MessageLocation{ChannelID: r.ChannelID, Number: r.Number}
	}
	return nil
}
