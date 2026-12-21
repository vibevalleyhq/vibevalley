package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

type metaAttachmentsPayload struct {
	Attachments []struct {
		Mime string `json:"type"`
	} `json:"attachments"`
}

func metaAttachmentFlags(meta *string) (hasFile bool, hasImage bool) {
	if meta == nil || *meta == "" {
		return false, false
	}
	var parsed metaAttachmentsPayload
	if err := json.Unmarshal([]byte(*meta), &parsed); err != nil {
		return false, false
	}
	hasFile = len(parsed.Attachments) > 0
	for _, a := range parsed.Attachments {
		if strings.HasPrefix(a.Mime, "image/") {
			hasImage = true
			break
		}
	}
	return hasFile, hasImage
}

func bodyHasLink(body string) bool {
	return strings.Contains(body, "http://") || strings.Contains(body, "https://")
}

func decodeMsgRow(r sqlitegen.ChannelMessage) (MsgRow, error) {
	mk, err := parseEnum("channel_message.kind", r.Kind, protocol.ParseMessageKind)
	if err != nil {
		return MsgRow{}, err
	}
	sk, err := parseEnum("channel_message.sender_kind", r.SenderKind, protocol.ParseActorKind)
	if err != nil {
		return MsgRow{}, err
	}
	return MsgRow{
		ID:          r.ID,
		ChannelID:   r.ChannelID,
		Number:      r.Number,
		SenderID:    r.SenderID,
		Kind:        mk,
		Body:        r.Body,
		Meta:        optStringPtr(r.Meta),
		SendKey:     optStringPtr(r.SendKey),
		CreatedAt:   r.CreatedAt,
		Revision:    r.Revision,
		ReplyNumber: optInt64Ptr(r.ReplyNumber),
		EditedAt:    optInt64Ptr(r.EditedAt),
		DeletedAt:   optInt64Ptr(r.DeletedAt),
		PinnedAt:    optInt64Ptr(r.PinnedAt),
		Reactions:   optStringPtr(r.Reactions),
		SenderName:  r.SenderName,
		SenderKind:  sk,
		SenderAgent: optStringPtr(r.SenderAgent),
	}, nil
}

func decodeMsgRows(rows []sqlitegen.ChannelMessage) ([]MsgRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]MsgRow, 0, len(rows))
	for _, r := range rows {
		m, err := decodeMsgRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// channelPlacedRow unifies the distinct sqlitegen placed-message row structs (mentions, FTS, LIKE).
type channelPlacedRow struct {
	ID          string
	ChannelID   string
	Number      int64
	SenderID    string
	SenderKind  string
	SenderName  string
	SenderAgent sql.NullString
	Kind        string
	Body        string
	Meta        sql.NullString
	SystemCode  sql.NullString
	SendKey     sql.NullString
	CreatedAt   int64
	Revision    int64
	ReplyNumber sql.NullInt64
	EditedAt    sql.NullInt64
	DeletedAt   sql.NullInt64
	PinnedAt    sql.NullInt64
	Reactions   sql.NullString
	HasFile     bool
	HasImage    bool
	HasLink     bool
	ChannelType string
	RootNumber  sql.NullInt64
	TopID       string
	ChannelName string
}

func decodePlacedRows[T any](rows []T, conv func(T) channelPlacedRow) ([]PlacedRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]PlacedRow, 0, len(rows))
	for _, raw := range rows {
		r := conv(raw)
		mk, err := parseEnum("channel_message.kind", r.Kind, protocol.ParseMessageKind)
		if err != nil {
			return nil, err
		}
		sk, err := parseEnum("channel_message.sender_kind", r.SenderKind, protocol.ParseActorKind)
		if err != nil {
			return nil, err
		}
		ct, err := parseEnum("channel.type", r.ChannelType, protocol.ParseChannelType)
		if err != nil {
			return nil, err
		}
		out = append(out, PlacedRow{
			Row: MsgRow{
				ID:          r.ID,
				ChannelID:   r.ChannelID,
				Number:      r.Number,
				SenderID:    r.SenderID,
				Kind:        mk,
				Body:        r.Body,
				Meta:        optStringPtr(r.Meta),
				SendKey:     optStringPtr(r.SendKey),
				CreatedAt:   r.CreatedAt,
				Revision:    r.Revision,
				ReplyNumber: optInt64Ptr(r.ReplyNumber),
				EditedAt:    optInt64Ptr(r.EditedAt),
				DeletedAt:   optInt64Ptr(r.DeletedAt),
				PinnedAt:    optInt64Ptr(r.PinnedAt),
				Reactions:   optStringPtr(r.Reactions),
				SenderName:  r.SenderName,
				SenderKind:  sk,
				SenderAgent: optStringPtr(r.SenderAgent),
			},
			ChannelType: ct,
			RootNumber:  optInt64Ptr(r.RootNumber),
			TopID:       r.TopID,
			ChannelName: r.ChannelName,
		})
	}
	return out, nil
}

func (s *ChannelRepo) InsertMessageInTx(ctx context.Context, tx *db.Tx, msg NewMessage) (int64, error) {
	hasFile, hasImage := metaAttachmentFlags(msg.Meta)
	num, err := sqliteQ(tx).ChannelInsertMessage(ctx, sqlitegen.ChannelInsertMessageParams{
		ID:          msg.ID,
		ChannelID:   msg.ChannelID,
		SenderID:    msg.Sender,
		SenderKind:  string(msg.SenderKind),
		SenderName:  msg.SenderName,
		SenderAgent: nullString(msg.SenderAgent),
		Kind:        string(msg.Kind),
		Body:        msg.Body,
		Meta:        nullString(msg.Meta),
		SystemCode:  nullString(msg.SystemCode),
		SendKey:     nullString(msg.SendKey),
		CreatedAt:   msg.At,
		Revision:    msg.Revision,
		ReplyNumber: nullInt64(msg.ReplyNumber),
		HasFile:     hasFile,
		HasImage:    hasImage,
		HasLink:     bodyHasLink(msg.Body),
	})
	if err != nil {
		return 0, wrapErr("channel.insert_message", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return num, nil
}

func (s *ChannelRepo) MessageBySendKeyInTx(ctx context.Context, tx *db.Tx, sender, key string) (*MsgRow, error) {
	row, err := sqliteQ(tx).ChannelGetMessageBySendKey(ctx, sqlitegen.ChannelGetMessageBySendKeyParams{
		SenderID: sender,
		SendKey:  sql.NullString{String: key, Valid: true},
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.message_by_send_key", err)
	}
	m, err := decodeMsgRow(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *ChannelRepo) EditMessageInTx(ctx context.Context, tx *db.Tx, id, body string, at, revision int64) error {
	err := sqliteQ(tx).ChannelEditMessage(ctx, sqlitegen.ChannelEditMessageParams{
		Body:     body,
		HasLink:  bodyHasLink(body),
		EditedAt: sql.NullInt64{Int64: at, Valid: true},
		Revision: revision,
		ID:       id,
	})
	if err != nil {
		return wrapErr("channel.edit_message", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) DeleteMessageInTx(ctx context.Context, tx *db.Tx, id string, at, revision int64) error {
	q := sqliteQ(tx)
	chID, err := q.ChannelGetActiveMessageChannelID(ctx, id)
	hasCh := false
	if err == nil {
		hasCh = true
	} else if !db.IsNotFound(err) {
		return wrapErr("channel.delete_message.lookup", err)
	}

	if err := q.ChannelSoftDeleteMessage(ctx, sqlitegen.ChannelSoftDeleteMessageParams{
		DeletedAt: sql.NullInt64{Int64: at, Valid: true},
		Revision:  revision,
		ID:        id,
	}); err != nil {
		return wrapErr("channel.delete_message.update", err)
	}
	if hasCh {
		if err := q.ChannelDecrementThreadReplyCount(ctx, chID); err != nil {
			return wrapErr("channel.delete_message.dec_reply", err)
		}
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetReactionsInTx(ctx context.Context, tx *db.Tx, id string, reactions *string, revision int64) error {
	err := sqliteQ(tx).ChannelSetMessageReactions(ctx, sqlitegen.ChannelSetMessageReactionsParams{
		Reactions: nullString(reactions),
		Revision:  revision,
		ID:        id,
	})
	if err != nil {
		return wrapErr("channel.set_reactions", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetPinnedInTx(ctx context.Context, tx *db.Tx, id string, at *int64, revision int64) error {
	err := sqliteQ(tx).ChannelSetMessagePinned(ctx, sqlitegen.ChannelSetMessagePinnedParams{
		PinnedAt: nullInt64(at),
		Revision: revision,
		ID:       id,
	})
	if err != nil {
		return wrapErr("channel.set_pinned", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetMetaInTx(ctx context.Context, tx *db.Tx, id string, meta *string, revision int64) error {
	hasFile, hasImage := metaAttachmentFlags(meta)
	err := sqliteQ(tx).ChannelSetMessageMeta(ctx, sqlitegen.ChannelSetMessageMetaParams{
		Meta:     nullString(meta),
		HasFile:  hasFile,
		HasImage: hasImage,
		Revision: revision,
		ID:       id,
	})
	if err != nil {
		return wrapErr("channel.set_meta", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) MessageByID(ctx context.Context, id string) (*MsgRow, error) {
	row, err := sqliteQ(s.db.reader()).ChannelGetMessageByID(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.message_by_id", err)
	}
	m, err := decodeMsgRow(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *ChannelRepo) MessageByNumber(ctx context.Context, channelID string, number int64) (*MsgRow, error) {
	row, err := sqliteQ(s.db.reader()).ChannelGetMessageByNumber(ctx, sqlitegen.ChannelGetMessageByNumberParams{
		ChannelID: channelID, Number: number,
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.message_by_number", err)
	}
	m, err := decodeMsgRow(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *ChannelRepo) UserMentions(ctx context.Context, viewer string) ([]PlacedRow, error) {
	rows, err := sqliteQ(s.db.reader()).ChannelListUserMentions(ctx, viewer)
	if err != nil {
		return nil, wrapErr("channel.user_mentions", err)
	}
	return decodePlacedRows(rows, func(r sqlitegen.ChannelListUserMentionsRow) channelPlacedRow { return channelPlacedRow(r) })
}

func (s *ChannelRepo) MessagesBefore(ctx context.Context, channelID string, number int64, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := sqliteQ(s.db.reader()).ChannelListMessagesBefore(ctx, sqlitegen.ChannelListMessagesBeforeParams{
		ChannelID: channelID,
		Number:    number,
		Limit:     int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows)
}

func (s *ChannelRepo) MessagesAfter(ctx context.Context, channelID string, number int64, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := sqliteQ(s.db.reader()).ChannelListMessagesAfter(ctx, sqlitegen.ChannelListMessagesAfterParams{
		ChannelID: channelID,
		Number:    number,
		Limit:     int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows)
}

func (s *ChannelRepo) MessagesChangedAfter(ctx context.Context, channelID string, revision int64, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := sqliteQ(s.db.reader()).ChannelListMessagesChangedAfter(ctx, sqlitegen.ChannelListMessagesChangedAfterParams{
		ChannelID: channelID,
		Revision:  revision,
		Limit:     int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows)
}

func (s *ChannelRepo) RecentReports(ctx context.Context, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := sqliteQ(s.db.reader()).ChannelListRecentReports(ctx, int64(n))
	if err != nil {
		return nil, wrapErr("channel.recent_reports", err)
	}
	return decodeMsgRows(rows)
}

func (s *ChannelRepo) ReportsAfter(ctx context.Context, after string, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := sqliteQ(s.db.reader()).ChannelListReportsAfter(ctx, sqlitegen.ChannelListReportsAfterParams{
		ID:    after,
		Limit: int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.reports_after", err)
	}
	return decodeMsgRows(rows)
}

func (s *ChannelRepo) RecentDuplicate(ctx context.Context, sender, channelID, body string, since int64) (*string, error) {
	id, err := sqliteQ(s.db.reader()).ChannelFindRecentDuplicate(ctx, sqlitegen.ChannelFindRecentDuplicateParams{
		ChannelID: channelID,
		SenderID:  sender,
		Body:      body,
		CreatedAt: since,
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.recent_duplicate", err)
	}
	return &id, nil
}

func (s *ChannelRepo) UserUnread(ctx context.Context, channelID, viewer string, read int64) (int64, error) {
	n, err := sqliteQ(s.db.reader()).ChannelCountUserUnread(ctx, sqlitegen.ChannelCountUserUnreadParams{
		ChannelID: channelID,
		Number:    read,
		SenderID:  viewer,
	})
	return n, wrapErr("channel.user_unread", err)
}

func (s *ChannelRepo) UserUnreadBatch(ctx context.Context, channelIDs []string, viewer string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(channelIDs) == 0 {
		return out, nil
	}
	q := sqliteQ(s.db.reader())
	chunkSize := MaxSQLBindParams - 2
	for start := 0; start < len(channelIDs); start += chunkSize {
		chunk := channelIDs[start:min(start+chunkSize, len(channelIDs))]
		rows, err := q.ChannelListUserUnreadBatch(ctx, sqlitegen.ChannelListUserUnreadBatchParams{
			Viewer:     viewer,
			ChannelIds: chunk,
		})
		if err != nil {
			return nil, wrapErr("channel.user_unread_batch", err)
		}
		for _, r := range rows {
			out[r.ChannelID] = r.UnreadCount
		}
	}
	return out, nil
}

func (s *ChannelRepo) MessageBodiesByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string)
	if len(ids) == 0 {
		return out, nil
	}
	q := sqliteQ(s.db.reader())
	_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
		rows, err := q.ChannelListMessageBodiesByIDs(ctx, chunk)
		if err != nil {
			return nil, wrapErr("channel.message_bodies_by_ids", err)
		}
		for _, r := range rows {
			out[r.ID] = r.Body
		}
		return nil, nil
	})
	return out, err
}

func (s *ChannelRepo) MessagesByChannelNumbers(ctx context.Context, pairs []ChannelNumberKey) (map[string]MsgRow, error) {
	out := make(map[string]MsgRow, len(pairs))
	if len(pairs) == 0 {
		return out, nil
	}
	q := sqliteQ(s.db.reader())
	for _, p := range pairs {
		row, err := q.ChannelGetMessageByNumber(ctx, sqlitegen.ChannelGetMessageByNumberParams{
			ChannelID: p.ChannelID,
			Number:    p.Number,
		})
		if db.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, wrapErr("channel.messages_by_channel_numbers", err)
		}
		m, err := decodeMsgRow(row)
		if err != nil {
			return nil, err
		}
		out[m.ChannelID] = m
	}
	return out, nil
}

func (s *ChannelRepo) CallersOf(ctx context.Context, speaker, channelID, before string, n int64) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	out, err := sqliteQ(s.db.reader()).ChannelListCallersOf(ctx, sqlitegen.ChannelListCallersOfParams{
		Speaker:   speaker,
		ChannelID: channelID,
		BeforeID:  before,
		LimitN:    n,
	})
	return out, wrapErr("channel.callers_of", err)
}

func (s *ChannelRepo) UnseenIn(ctx context.Context, channelID, participant string) ([]string, error) {
	out, err := sqliteQ(s.db.reader()).ChannelListUnseenIn(ctx, sqlitegen.ChannelListUnseenInParams{
		ChannelID: channelID, Participant: participant,
	})
	return out, wrapErr("channel.unseen_in", err)
}

func (s *ChannelRepo) NoticeSinceUser(ctx context.Context, channelID, code string) (int64, error) {
	count, err := sqliteQ(s.db.reader()).ChannelCountNoticeSinceUser(ctx, sqlitegen.ChannelCountNoticeSinceUserParams{
		ChannelID: channelID,
		Code:      sql.NullString{String: code, Valid: true},
	})
	if err != nil {
		return 0, wrapErr("channel.notice_since_user", err)
	}
	return count, nil
}

func (s *ChannelRepo) PinnedIn(ctx context.Context, channelID string) ([]MsgRow, error) {
	rows, err := sqliteQ(s.db.reader()).ChannelListPinnedIn(ctx, channelID)
	if err != nil {
		return nil, wrapErr("channel.pinned_in", err)
	}
	return decodeMsgRows(rows)
}

func (s *ChannelRepo) SearchMessages(ctx context.Context, q SearchParams) ([]PlacedRow, error) {
	if q.N <= 0 {
		return nil, nil
	}
	queries := sqliteQ(s.db.reader())
	senderLower := strings.ToLower(q.Sender)
	textLower := strings.ToLower(q.Text)

	if q.Text != "" {
		if phrase, useFTS := fts5TrigramPhrase(q.Text); useFTS {
			rows, err := queries.ChannelSearchMessagesFTS(ctx, sqlitegen.ChannelSearchMessagesFTSParams{
				AfterTs:        q.After,
				BeforeTs:       q.Before,
				FtsQuery:       phrase,
				FilterChannel:  channelBoolInt(q.Channel != ""),
				ChannelID:      q.Channel,
				FilterSender:   channelBoolInt(q.Sender != ""),
				Sender:         q.Sender,
				SenderLower:    senderLower,
				FilterHasFile:  channelBoolInt(q.HasFile),
				FilterHasImage: channelBoolInt(q.HasImage),
				FilterHasLink:  channelBoolInt(q.HasLink),
				LimitN:         q.N,
			})
			if err != nil {
				return nil, wrapErr("channel.search_messages", err)
			}
			return decodePlacedRows(rows, func(r sqlitegen.ChannelSearchMessagesFTSRow) channelPlacedRow { return channelPlacedRow(r) })
		}
	}

	rows, err := queries.ChannelSearchMessagesLike(ctx, sqlitegen.ChannelSearchMessagesLikeParams{
		AfterTs:        q.After,
		BeforeTs:       q.Before,
		FilterText:     channelBoolInt(q.Text != ""),
		LikePattern:    textLower,
		FilterChannel:  channelBoolInt(q.Channel != ""),
		ChannelID:      q.Channel,
		FilterSender:   channelBoolInt(q.Sender != ""),
		Sender:         q.Sender,
		SenderLower:    senderLower,
		FilterHasFile:  channelBoolInt(q.HasFile),
		FilterHasImage: channelBoolInt(q.HasImage),
		FilterHasLink:  channelBoolInt(q.HasLink),
		LimitN:         q.N,
	})
	if err != nil {
		return nil, wrapErr("channel.search_messages", err)
	}
	return decodePlacedRows(rows, func(r sqlitegen.ChannelSearchMessagesLikeRow) channelPlacedRow { return channelPlacedRow(r) })
}

func (s *ChannelRepo) NotificationReceipt(ctx context.Context, id, viewer string) (*MessageReceipt, error) {
	row, err := sqliteQ(s.db.reader()).ChannelGetNotificationReceipt(ctx, sqlitegen.ChannelGetNotificationReceiptParams{
		Viewer: viewer, MessageID: id,
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.notification_receipt", err)
	}
	return &MessageReceipt{
		UpdatedAt:  optInt64Ptr(row.UpdatedAt),
		Superseded: row.Superseded != 0,
	}, nil
}

func (s *ChannelRepo) MessageLocations(ctx context.Context, ids []string) (map[string]MessageLocation, error) {
	out := make(map[string]MessageLocation)
	if len(ids) == 0 {
		return out, nil
	}
	q := sqliteQ(s.db.reader())
	_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
		rows, err := q.ChannelListMessageLocations(ctx, chunk)
		if err != nil {
			return nil, wrapErr("channel.message_locations", err)
		}
		for _, r := range rows {
			out[r.ID] = MessageLocation{ChannelID: r.ChannelID, Number: r.Number}
		}
		return nil, nil
	})
	return out, err
}
