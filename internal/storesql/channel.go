package storesql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// MessageLocation holds (ChannelID, Number) for a channel_message.
type MessageLocation struct {
	ChannelID string
	Number    int64
}

// MessageReceipt holds notification read receipt status for a message.
type MessageReceipt struct {
	UpdatedAt  *int64
	Superseded bool
}

// AgentWakeRecord holds an agent->agent waking delivery record after the last user message.
type AgentWakeRecord struct {
	ChannelID string
	Recipient protocol.ParticipantId
	CreatedAt int64
}

// ChannelNumberKey addresses a message by (ChannelID, Number).
type ChannelNumberKey struct {
	ChannelID string
	Number    int64
}

// ChannelService provides dual-backend persistence for channels, threads, direct messages,
// unified room participants/cursors, messages, mentions, and deliveries.
type ChannelService struct {
	db *Database
}

func newChannelService(d *Database) *ChannelService {
	return &ChannelService{db: d}
}

// --- Channel rooms, threads, direct messages ---

func scanChannelRows(rows *sql.Rows) ([]ChannelRow, error) {
	defer rows.Close()
	var out []ChannelRow
	for rows.Next() {
		var (
			id, tyStr        string
			isDefault        sqlBool
			rootID           sql.NullString
			rootNum, lastNum sql.NullInt64
			replyCount       int64
			createdAt        int64
			name, desc, repo sql.NullString
			parentID         sql.NullString
			revision         int64
			category         sql.NullString
			position         sql.NullInt64
			archivedAt       sql.NullInt64
			notifyStr        string
		)
		if err := rows.Scan(
			&id, &tyStr, &isDefault, &rootID, &rootNum, &lastNum, &replyCount, &createdAt,
			&name, &desc, &repo, &parentID, &revision, &category, &position, &archivedAt, &notifyStr,
		); err != nil {
			return nil, wrapErr("channel.scan", err)
		}
		ty, err := parseEnum("channel.type", tyStr, protocol.ParseChannelType)
		if err != nil {
			return nil, err
		}
		notify, err := parseEnum("channel.notify", notifyStr, protocol.ParseNotify)
		if err != nil {
			return nil, err
		}
		out = append(out, ChannelRow{
			ID:          id,
			Type:        ty,
			IsDefault:   bool(isDefault),
			RootID:      optStringPtr(rootID),
			RootNumber:  optInt64Ptr(rootNum),
			LastNumber:  optInt64Ptr(lastNum),
			ReplyCount:  replyCount,
			CreatedAt:   createdAt,
			Name:        optStringPtr(name),
			Description: optStringPtr(desc),
			Repo:        optStringPtr(repo),
			ParentID:    optStringPtr(parentID),
			Revision:    revision,
			Category:    optStringPtr(category),
			Position:    optInt64Ptr(position),
			ArchivedAt:  optInt64Ptr(archivedAt),
			Notify:      notify,
		})
	}
	return out, wrapErr("channel.rows", rows.Err())
}

func createChannelOn(ctx context.Context, exec db.Executor, ch NewChannel) error {
	setter := db.NewSetter().
		Set("id", db.TextVal(ch.ID)).
		Set("type", db.TextVal(string(protocol.ChannelTypeChannel))).
		Set("is_default", db.BoolVal(ch.IsDefault)).
		Set("root_id", db.NullVal()).
		Set("root_number", db.NullVal()).
		Set("last_number", db.NullVal()).
		Set("reply_count", db.IntVal(0)).
		Set("created_at", db.IntVal(ch.At)).
		Set("name", db.TextVal(ch.Name)).
		Set("description", db.OptTextVal(ch.Description)).
		Set("repo", db.OptTextVal(ch.Repo)).
		Set("parent_id", db.NullVal()).
		Set("revision", db.IntVal(0)).
		Set("category", db.NullVal()).
		Set("position", db.NullVal()).
		Set("archived_at", db.NullVal()).
		Set("notify", db.TextVal(string(protocol.NotifyAll)))
	_, err := db.ExecInsert(ctx, exec, tblChannel, setter)
	return wrapErr("channel.create", err)
}

func (s *ChannelService) DefaultID(ctx context.Context) (*string, error) {
	rows, err := db.From(tblChannel).WhereEq("is_default", db.BoolVal(true)).Limit(1).QueryRows(ctx, s.db.reader(), "id")
	if err != nil {
		return nil, wrapErr("channel.default_id", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("channel.default_id.rows", rows.Err())
	}
	var id string
	if err := rows.Scan(&id); err != nil {
		return nil, wrapErr("channel.default_id.scan", err)
	}
	return &id, nil
}

func (s *ChannelService) CreateChannel(ctx context.Context, ch NewChannel) error {
	return createChannelOn(ctx, s.db.writer(), ch)
}

func (s *ChannelService) CreateChannelInTx(ctx context.Context, tx *db.Tx, ch NewChannel) error {
	return createChannelOn(ctx, tx, ch)
}

func (s *ChannelService) CreateDirectInTx(ctx context.Context, tx *db.Tx, id string, at int64) error {
	setter := db.NewSetter().
		Set("id", db.TextVal(id)).
		Set("type", db.TextVal(string(protocol.ChannelTypeDirect))).
		Set("is_default", db.BoolVal(false)).
		Set("root_id", db.NullVal()).
		Set("root_number", db.NullVal()).
		Set("last_number", db.NullVal()).
		Set("reply_count", db.IntVal(0)).
		Set("created_at", db.IntVal(at)).
		Set("name", db.NullVal()).
		Set("description", db.NullVal()).
		Set("repo", db.NullVal()).
		Set("parent_id", db.NullVal()).
		Set("revision", db.IntVal(0)).
		Set("category", db.NullVal()).
		Set("position", db.NullVal()).
		Set("archived_at", db.NullVal()).
		Set("notify", db.TextVal(string(protocol.NotifyAll)))
	_, err := db.ExecUpsert(ctx, tx, tblChannel, []string{"id"}, setter, db.NewUpsertSpec())
	return wrapErr("channel.create_direct", err)
}

func (s *ChannelService) ClearDefaultInTx(ctx context.Context, tx *db.Tx) error {
	_, err := db.ExecUpdate(ctx, tx, db.From(tblChannel).WhereEq("is_default", db.BoolVal(true)), db.NewSetter().Set("is_default", db.BoolVal(false)))
	return wrapErr("channel.clear_default", err)
}

func (s *ChannelService) MakeDefaultInTx(ctx context.Context, tx *db.Tx, id string) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannel).WhereEq("id", db.TextVal(id)).WhereEq("type", db.TextVal(string(protocol.ChannelTypeChannel))),
		db.NewSetter().Set("is_default", db.BoolVal(true)),
	)
	return wrapErr("channel.make_default", err)
}

func (s *ChannelService) UpdateChannelInTx(ctx context.Context, tx *db.Tx, id string, description, repo *string) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannel).WhereEq("id", db.TextVal(id)).WhereEq("type", db.TextVal(string(protocol.ChannelTypeChannel))),
		db.NewSetter().Set("description", db.OptTextVal(description)).Set("repo", db.OptTextVal(repo)),
	)
	return wrapErr("channel.update", err)
}

func (s *ChannelService) CreateThreadInTx(ctx context.Context, tx *db.Tx, thread NewThread) error {
	setter := db.NewSetter().
		Set("id", db.TextVal(thread.ID)).
		Set("type", db.TextVal(string(protocol.ChannelTypeThread))).
		Set("is_default", db.BoolVal(false)).
		Set("root_id", db.TextVal(thread.RootID)).
		Set("root_number", db.IntVal(thread.RootNumber)).
		Set("last_number", db.NullVal()).
		Set("reply_count", db.IntVal(0)).
		Set("created_at", db.IntVal(thread.At)).
		Set("name", db.NullVal()).
		Set("description", db.NullVal()).
		Set("repo", db.NullVal()).
		Set("parent_id", db.TextVal(thread.ParentID)).
		Set("revision", db.IntVal(0)).
		Set("category", db.NullVal()).
		Set("position", db.NullVal()).
		Set("archived_at", db.NullVal()).
		Set("notify", db.TextVal(string(protocol.NotifyAll)))
	_, err := db.ExecInsert(ctx, tx, tblChannel, setter)
	return wrapErr("channel.create_thread", err)
}

// ChannelWithReadRow combines a ChannelRow with a single participant's optional read_number cursor.
type ChannelWithReadRow struct {
	ChannelRow
	ReadNumber *int64
}

func (s *ChannelService) AllChannels(ctx context.Context) ([]ChannelRow, error) {
	rows, err := db.From(tblChannel).OrderAsc("id").QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.all", err)
	}
	return scanChannelRows(rows)
}

// GetChannel returns a single channel by primary key (nil, nil when absent).
func (s *ChannelService) GetChannel(ctx context.Context, id string) (*ChannelRow, error) {
	rows, err := db.From(tblChannel).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.get", err)
	}
	list, err := scanChannelRows(rows)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// AllChannelsWithReadCursor returns all channels left-joined with participant's read_number in one query.
func (s *ChannelService) AllChannelsWithReadCursor(ctx context.Context, participant string) ([]ChannelWithReadRow, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT c."id", c."type", c."is_default", c."root_id", c."root_number", c."last_number", c."reply_count", c."created_at", c."name", c."description", c."repo", c."parent_id", c."revision", c."category", c."position", c."archived_at", c."notify", cp."read_number" FROM "channel" c LEFT JOIN "channel_participant" cp ON cp."channel_id" = c."id" AND cp."participant_id" = `).
		Bind(db.TextVal(participant)).
		SQL(` ORDER BY c."id" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.all_with_read", err)
	}
	defer rows.Close()
	var out []ChannelWithReadRow
	for rows.Next() {
		var (
			id, tyStr        string
			isDefault        sqlBool
			rootID           sql.NullString
			rootNum, lastNum sql.NullInt64
			replyCount       int64
			createdAt        int64
			name, desc, repo sql.NullString
			parentID         sql.NullString
			revision         int64
			category         sql.NullString
			position         sql.NullInt64
			archivedAt       sql.NullInt64
			notifyStr        string
			readNum          sql.NullInt64
		)
		if err := rows.Scan(
			&id, &tyStr, &isDefault, &rootID, &rootNum, &lastNum, &replyCount, &createdAt,
			&name, &desc, &repo, &parentID, &revision, &category, &position, &archivedAt, &notifyStr,
			&readNum,
		); err != nil {
			return nil, wrapErr("channel.all_with_read.scan", err)
		}
		ty, err := parseEnum("channel.type", tyStr, protocol.ParseChannelType)
		if err != nil {
			return nil, err
		}
		notify, err := parseEnum("channel.notify", notifyStr, protocol.ParseNotify)
		if err != nil {
			return nil, err
		}
		row := ChannelRow{
			ID:          id,
			Type:        ty,
			IsDefault:   bool(isDefault),
			RootID:      optStringPtr(rootID),
			RootNumber:  optInt64Ptr(rootNum),
			LastNumber:  optInt64Ptr(lastNum),
			ReplyCount:  replyCount,
			CreatedAt:   createdAt,
			Name:        optStringPtr(name),
			Description: optStringPtr(desc),
			Repo:        optStringPtr(repo),
			ParentID:    optStringPtr(parentID),
			Revision:    revision,
			Category:    optStringPtr(category),
			Position:    optInt64Ptr(position),
			ArchivedAt:  optInt64Ptr(archivedAt),
			Notify:      notify,
		}
		out = append(out, ChannelWithReadRow{
			ChannelRow: row,
			ReadNumber: optInt64Ptr(readNum),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("channel.all_with_read.rows", err)
	}
	return out, nil
}

func (s *ChannelService) RecentChannels(ctx context.Context, n int64) ([]ChannelRow, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "id", "type", "is_default", "root_id", "root_number", "last_number", "reply_count", "created_at", "name", "description", "repo", "parent_id", "revision", "category", "position", "archived_at", "notify" FROM "channel" ORDER BY COALESCE("last_number", 0) DESC, "id" DESC LIMIT `).
		Bind(db.IntVal(n))
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.recent", err)
	}
	return scanChannelRows(rows)
}

func (s *ChannelService) TouchChannelInTx(ctx context.Context, tx *db.Tx, id string, number int64) error {
	rq := db.NewRawQuery(tx.Backend())
	rq.SQL(`UPDATE "channel" SET "last_number" = CASE WHEN COALESCE("last_number", 0) >= `).
		Bind(db.IntVal(number)).
		SQL(` THEN COALESCE("last_number", 0) ELSE `).
		Bind(db.IntVal(number)).
		SQL(` END, "reply_count" = "reply_count" + CASE WHEN "type" = 'thread' THEN 1 ELSE 0 END WHERE "id" = `).
		Bind(db.TextVal(id))
	_, err := rq.Exec(ctx, tx)
	return wrapErr("channel.touch", err)
}

func (s *ChannelService) BumpRevisionInTx(ctx context.Context, tx *db.Tx, id string) (int64, error) {
	sqlStr, args, err := db.BuildUpdate(tx.Backend(), db.From(tblChannel).WhereEq("id", db.TextVal(id)), db.NewSetter().Increment("revision", 1), true)
	if err != nil {
		return 0, wrapErr("channel.bump_revision.build", err)
	}
	rows, err := tx.QueryVal(ctx, sqlStr, args...)
	if err != nil {
		return 0, wrapErr("channel.bump_revision", err)
	}
	chs, err := scanChannelRows(rows)
	if err != nil {
		return 0, err
	}
	if len(chs) == 0 {
		return 0, errNotFound("channel " + id + " not found")
	}
	return chs[0].Revision, nil
}

func (s *ChannelService) RenameChannelInTx(ctx context.Context, tx *db.Tx, id string, name *string) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannel).WhereEq("id", db.TextVal(id)).WhereNe("type", db.TextVal(string(protocol.ChannelTypeDirect))),
		db.NewSetter().Set("name", db.OptTextVal(name)),
	)
	return wrapErr("channel.rename", err)
}

func (s *ChannelService) SetCategoryInTx(ctx context.Context, tx *db.Tx, id string, category *string) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannel).WhereEq("id", db.TextVal(id)).WhereEq("type", db.TextVal(string(protocol.ChannelTypeChannel))),
		db.NewSetter().Set("category", db.OptTextVal(category)),
	)
	return wrapErr("channel.set_category", err)
}

func (s *ChannelService) PlaceChannelInTx(ctx context.Context, tx *db.Tx, id string, position int64) error {
	return updateColByID(ctx, tx, tblChannel, "id", id, "position", db.IntVal(position))
}

func (s *ChannelService) SetArchivedInTx(ctx context.Context, tx *db.Tx, id string, at *int64) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannel).WhereEq("id", db.TextVal(id)).WhereEq("is_default", db.BoolVal(false)),
		db.NewSetter().Set("archived_at", db.OptIntVal(at)),
	)
	return wrapErr("channel.set_archived", err)
}

func (s *ChannelService) SetNotifyInTx(ctx context.Context, tx *db.Tx, id string, notify protocol.Notify) error {
	return updateColByID(ctx, tx, tblChannel, "id", id, "notify", db.TextVal(string(notify)))
}

func (s *ChannelService) DeleteChannelInTx(ctx context.Context, tx *db.Tx, id string) error {
	b := tx.Backend()
	rqDeliv := db.NewRawQuery(b)
	rqDeliv.SQL(`DELETE FROM "session_inbox" WHERE "channel_id" = `).
		Bind(db.TextVal(id)).
		SQL(` OR "channel_id" IN (SELECT "id" FROM "channel" WHERE "parent_id" = `).
		Bind(db.TextVal(id)).
		SQL(`)`)
	if _, err := rqDeliv.Exec(ctx, tx); err != nil {
		return wrapErr("channel.delete.inbox", err)
	}

	rqThreadMsgs := db.NewRawQuery(b)
	rqThreadMsgs.SQL(`DELETE FROM "channel_message" WHERE "channel_id" IN (SELECT "id" FROM "channel" WHERE "parent_id" = `).
		Bind(db.TextVal(id)).
		SQL(`)`)
	if _, err := rqThreadMsgs.Exec(ctx, tx); err != nil {
		return wrapErr("channel.delete.thread_msgs", err)
	}

	rqPart := db.NewRawQuery(b)
	rqPart.SQL(`DELETE FROM "channel_participant" WHERE "channel_id" = `).
		Bind(db.TextVal(id)).
		SQL(` OR "channel_id" IN (SELECT "id" FROM "channel" WHERE "parent_id" = `).
		Bind(db.TextVal(id)).
		SQL(`)`)
	if _, err := rqPart.Exec(ctx, tx); err != nil {
		return wrapErr("channel.delete.participants", err)
	}

	if _, err := db.From(tblChannel).WhereEq("parent_id", db.TextVal(id)).Delete(ctx, tx); err != nil {
		return wrapErr("channel.delete.threads", err)
	}
	if _, err := db.From(tblChannelMessage).WhereEq("channel_id", db.TextVal(id)).Delete(ctx, tx); err != nil {
		return wrapErr("channel.delete.msgs", err)
	}
	_, err := db.From(tblChannel).WhereEq("id", db.TextVal(id)).WhereEq("is_default", db.BoolVal(false)).Delete(ctx, tx)
	return wrapErr("channel.delete.channel", err)
}

func (s *ChannelService) TopicThreadsIn(ctx context.Context, id string) (int64, error) {
	n, err := db.From(tblChannel).
		WhereEq("type", db.TextVal(string(protocol.ChannelTypeThread))).
		WhereEq("parent_id", db.TextVal(id)).
		Count(ctx, s.db.reader())
	return n, wrapErr("channel.topic_threads_in", err)
}

func (s *ChannelService) UnreadOf(ctx context.Context, participant, channelID string) ([]UnreadRow, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`WITH "cand" AS (
		SELECT
			c."id" AS "id",
			c."type" AS "channel_type",
			c."root_number" AS "root_number",
			COALESCE(ch."name", c."name", '') AS "channel_name",
			CASE
				WHEN COALESCE(cp."read_number", 0) >= COALESCE(cp."from_number", 0)
				THEN COALESCE(cp."read_number", 0)
				ELSE COALESCE(cp."from_number", 0)
			END AS "floor_number"
		FROM "channel" c
		LEFT JOIN "channel" ch ON ch."id" = c."parent_id"
		LEFT JOIN "channel_participant" cp
			ON cp."channel_id" = c."id" AND cp."participant_id" = `).
		Bind(db.TextVal(participant)).
		SQL(` WHERE c."id" = `).
		Bind(db.TextVal(channelID)).
		SQL(` OR (cp."from_number" IS NOT NULL AND cp."left_at" IS NULL)
	)
	SELECT
		u."channel_type" AS "channel_type",
		u."root_number" AS "root_number",
		u."channel_name" AS "channel_name",
		u."unread" AS "unread",
		u."mentions_you" AS "mentions_you",
		lm."sender_name" AS "latest_sender_name"
	FROM (
		SELECT
			cand."id" AS "id",
			cand."channel_type" AS "channel_type",
			cand."root_number" AS "root_number",
			cand."channel_name" AS "channel_name",
			COUNT(m."id") AS "unread",
			CAST(COALESCE(MAX(CASE WHEN EXISTS (
				SELECT 1 FROM "channel_mention" x
				WHERE x."message_id" = m."id" AND x."target_id" = `).
		Bind(db.TextVal(participant)).
		SQL(`) THEN 1 ELSE 0 END), 0) AS BIGINT) AS "mentions_you",
			COALESCE(MAX(m."number"), 0) AS "latest"
		FROM "cand" cand
		INNER JOIN "channel_message" m
			ON m."channel_id" = cand."id" AND m."number" > cand."floor_number"
		WHERE m."deleted_at" IS NULL
		  AND m."sender_id" <> `).
		Bind(db.TextVal(participant)).
		SQL(` AND m."kind" <> 'notice'
		GROUP BY cand."id", cand."channel_type", cand."root_number", cand."channel_name"
	) u
	LEFT JOIN "channel_message" lm
		ON lm."channel_id" = u."id" AND lm."number" = u."latest"
	ORDER BY u."latest" DESC
	LIMIT 20`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.unread_of", err)
	}
	defer rows.Close()
	var out []UnreadRow
	for rows.Next() {
		var (
			tyStr        string
			rootNum      sql.NullInt64
			chName       string
			unread       int64
			mentionsYou  int64
			latestSender sql.NullString
		)
		if err := rows.Scan(&tyStr, &rootNum, &chName, &unread, &mentionsYou, &latestSender); err != nil {
			return nil, wrapErr("channel.unread_of.scan", err)
		}
		ty, err := parseEnum("channel.type", tyStr, protocol.ParseChannelType)
		if err != nil {
			return nil, err
		}
		out = append(out, UnreadRow{
			Type:             ty,
			RootNumber:       optInt64Ptr(rootNum),
			ChannelName:      chName,
			Unread:           unread,
			MentionsYou:      mentionsYou != 0,
			LatestSenderName: optStringPtr(latestSender),
		})
	}
	return out, wrapErr("channel.unread_of.rows", rows.Err())
}

// --- Participants, mentions, and read cursors ---

func scanParticipantRows(rows *sql.Rows) ([]ParticipantRow, error) {
	defer rows.Close()
	var out []ParticipantRow
	for rows.Next() {
		var (
			channelID, participantID, kindStr, name string
			agentID                                 sql.NullString
			isHome                                  sqlBool
			fromNumber                              sql.NullInt64
			readNumber                              int64
			readAt                                  sql.NullInt64
			joinedAt                                int64
			leftAt                                  sql.NullInt64
		)
		if err := rows.Scan(
			&channelID, &participantID, &kindStr, &name, &agentID, &isHome,
			&fromNumber, &readNumber, &readAt, &joinedAt, &leftAt,
		); err != nil {
			return nil, wrapErr("channel.participant.scan", err)
		}
		kind, err := parseEnum("channel_participant.kind", kindStr, protocol.ParseActorKind)
		if err != nil {
			return nil, err
		}
		out = append(out, ParticipantRow{
			ChannelID:  channelID,
			ID:         participantID,
			Kind:       kind,
			Name:       name,
			AgentID:    optStringPtr(agentID),
			IsHome:     bool(isHome),
			FromNumber: optInt64Ptr(fromNumber),
			ReadNumber: readNumber,
			ReadAt:     optInt64Ptr(readAt),
			JoinedAt:   joinedAt,
			LeftAt:     optInt64Ptr(leftAt),
		})
	}
	return out, wrapErr("channel.participant.rows", rows.Err())
}

func inferParticipantIdentity(participantID string, dir *ParticipantRow, at int64) (protocol.ActorKind, string, *string, int64) {
	if dir != nil {
		joined := max(at, dir.JoinedAt)
		return dir.Kind, dir.Name, dir.AgentID, joined
	}
	if participantID == "user:self" || participantID == "user" {
		return protocol.ActorKindUser, "用户", nil, at
	}
	if after, ok := strings.CutPrefix(participantID, "agent:"); ok {
		agent := after
		return protocol.ActorKindAgent, agent, &agent, at
	}
	if participantID == "system" {
		return protocol.ActorKindSystem, "System", nil, at
	}
	return protocol.ActorKindAgent, participantID, nil, at
}

func directoryParticipantRow(ctx context.Context, exec db.Executor, participantID string) (*ParticipantRow, error) {
	rows, err := db.From(tblChannelParticipant).
		WhereEq("channel_id", db.TextVal("")).
		WhereEq("participant_id", db.TextVal(participantID)).
		Limit(1).
		QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.directory_row", err)
	}
	items, err := scanParticipantRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func upsertDirectoryAndOptionalRoomOn(ctx context.Context, exec db.Executor, p ParticipantRow) error {
	dirSetter := db.NewSetter().
		Set("channel_id", db.TextVal("")).
		Set("participant_id", db.TextVal(p.ID)).
		Set("kind", db.TextVal(string(p.Kind))).
		Set("name", db.TextVal(p.Name)).
		Set("agent_id", db.OptTextVal(p.AgentID)).
		Set("is_home", db.BoolVal(false)).
		Set("from_number", db.NullVal()).
		Set("read_number", db.IntVal(0)).
		Set("read_at", db.NullVal()).
		Set("joined_at", db.IntVal(p.JoinedAt)).
		Set("left_at", db.OptIntVal(p.LeftAt))
	dirSpec := db.NewUpsertSpec().
		UpdateCols("kind", "name", "agent_id").
		SetVal("left_at", db.OptIntVal(p.LeftAt))
	if _, err := db.ExecUpsert(ctx, exec, tblChannelParticipant, []string{"channel_id", "participant_id"}, dirSetter, dirSpec); err != nil {
		return wrapErr("channel.upsert_participant.dir", err)
	}
	if p.ChannelID != "" {
		roomSetter := db.NewSetter().
			Set("channel_id", db.TextVal(p.ChannelID)).
			Set("participant_id", db.TextVal(p.ID)).
			Set("kind", db.TextVal(string(p.Kind))).
			Set("name", db.TextVal(p.Name)).
			Set("agent_id", db.OptTextVal(p.AgentID)).
			Set("is_home", db.BoolVal(p.IsHome)).
			Set("from_number", db.OptIntVal(p.FromNumber)).
			Set("read_number", db.IntVal(p.ReadNumber)).
			Set("read_at", db.OptIntVal(p.ReadAt)).
			Set("joined_at", db.IntVal(p.JoinedAt)).
			Set("left_at", db.OptIntVal(p.LeftAt))
		roomSpec := db.NewUpsertSpec().
			UpdateCols("kind", "name", "agent_id").
			SetRaw("is_home", `"channel_participant"."is_home" OR EXCLUDED."is_home"`).
			SetRaw("from_number", `COALESCE("channel_participant"."from_number", EXCLUDED."from_number")`).
			SetRaw("read_number", `CASE WHEN "channel_participant"."read_number" >= EXCLUDED."read_number" THEN "channel_participant"."read_number" ELSE EXCLUDED."read_number" END`).
			SetRaw("read_at", `COALESCE(EXCLUDED."read_at", "channel_participant"."read_at")`).
			SetVal("left_at", db.OptIntVal(p.LeftAt))
		if _, err := db.ExecUpsert(ctx, exec, tblChannelParticipant, []string{"channel_id", "participant_id"}, roomSetter, roomSpec); err != nil {
			return wrapErr("channel.upsert_participant.room", err)
		}
	}
	return nil
}

func upsertRoomParticipantOn(ctx context.Context, exec db.Executor, channelID, participant string, defaultJoinedAt int64, isHome bool, fromNumber *int64, readNumber int64, readAt *int64, spec *db.UpsertSpec) error {
	dir, err := directoryParticipantRow(ctx, exec, participant)
	if err != nil {
		return err
	}
	kind, name, agentID, joinedAt := inferParticipantIdentity(participant, dir, defaultJoinedAt)
	setter := db.NewSetter().
		Set("channel_id", db.TextVal(channelID)).
		Set("participant_id", db.TextVal(participant)).
		Set("kind", db.TextVal(string(kind))).
		Set("name", db.TextVal(name)).
		Set("agent_id", db.OptTextVal(agentID)).
		Set("is_home", db.BoolVal(isHome)).
		Set("from_number", db.OptIntVal(fromNumber)).
		Set("read_number", db.IntVal(readNumber)).
		Set("read_at", db.OptIntVal(readAt)).
		Set("joined_at", db.IntVal(joinedAt)).
		Set("left_at", db.NullVal())
	_, err = db.ExecUpsert(ctx, exec, tblChannelParticipant, []string{"channel_id", "participant_id"}, setter, spec)
	return wrapErr("channel.upsert_room_participant", err)
}

func addMemberOn(ctx context.Context, exec db.Executor, channelID, participant string, from int64, isHome bool) error {
	spec := db.NewUpsertSpec().
		SetRaw("from_number", `COALESCE("channel_participant"."from_number", EXCLUDED."from_number")`).
		SetRaw("is_home", `"channel_participant"."is_home" OR EXCLUDED."is_home"`).
		SetVal("left_at", db.NullVal())
	return upsertRoomParticipantOn(ctx, exec, channelID, participant, 0, isHome, &from, 0, nil, spec)
}

func setReadCursorOn(ctx context.Context, exec db.Executor, participant, channelID string, upto, at int64) error {
	spec := db.NewUpsertSpec().
		SetRaw("read_number", `CASE WHEN "channel_participant"."read_number" >= EXCLUDED."read_number" THEN "channel_participant"."read_number" ELSE EXCLUDED."read_number" END`).
		UpdateCols("read_at")
	return upsertRoomParticipantOn(ctx, exec, channelID, participant, at, false, nil, upto, &at, spec)
}

func (s *ChannelService) UpsertParticipant(ctx context.Context, p ParticipantRow) error {
	return upsertDirectoryAndOptionalRoomOn(ctx, s.db.writer(), p)
}

func (s *ChannelService) UpsertParticipantInTx(ctx context.Context, tx *db.Tx, p ParticipantRow) error {
	return upsertDirectoryAndOptionalRoomOn(ctx, tx, p)
}

func (s *ChannelService) AddParticipant(ctx context.Context, id string, kind protocol.ActorKind, name string, at int64) error {
	setter := db.NewSetter().
		Set("channel_id", db.TextVal("")).
		Set("participant_id", db.TextVal(id)).
		Set("kind", db.TextVal(string(kind))).
		Set("name", db.TextVal(name)).
		Set("agent_id", db.NullVal()).
		Set("is_home", db.BoolVal(false)).
		Set("from_number", db.NullVal()).
		Set("read_number", db.IntVal(0)).
		Set("read_at", db.NullVal()).
		Set("joined_at", db.IntVal(at)).
		Set("left_at", db.NullVal())
	_, err := db.ExecUpsert(ctx, s.db.writer(), tblChannelParticipant, []string{"channel_id", "participant_id"}, setter, db.NewUpsertSpec())
	return wrapErr("channel.add_participant", err)
}

func (s *ChannelService) Participants(ctx context.Context) ([]ParticipantRow, error) {
	rows, err := db.From(tblChannelParticipant).
		OrderAsc("joined_at").
		OrderAsc("channel_id").
		OrderAsc("participant_id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.participants", err)
	}
	return scanParticipantRows(rows)
}

func (s *ChannelService) ParticipantLeftInTx(ctx context.Context, tx *db.Tx, id string, at int64) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannelParticipant).WhereEq("participant_id", db.TextVal(id)).WhereNull("left_at"),
		db.NewSetter().Set("left_at", db.IntVal(at)),
	)
	return wrapErr("channel.participant_left", err)
}

func (s *ChannelService) AddMember(ctx context.Context, channelID, participant string, from int64) error {
	return addMemberOn(ctx, s.db.writer(), channelID, participant, from, false)
}

func (s *ChannelService) AddMemberInTx(ctx context.Context, tx *db.Tx, channelID, participant string, from int64, isHome bool) error {
	return addMemberOn(ctx, tx, channelID, participant, from, isHome)
}

func (s *ChannelService) RemoveMemberInTx(ctx context.Context, tx *db.Tx, channelID, participant string, at int64) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannelParticipant).
			WhereEq("participant_id", db.TextVal(participant)).
			WhereNotNull("from_number").
			WhereNull("left_at").
			WhereEq("channel_id", db.TextVal(channelID)),
		db.NewSetter().Set("left_at", db.IntVal(at)),
	)
	return wrapErr("channel.remove_member", err)
}

func (s *ChannelService) RemoveFromAllInTx(ctx context.Context, tx *db.Tx, participant string, at int64) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblChannelParticipant).
			WhereEq("participant_id", db.TextVal(participant)).
			WhereNotNull("from_number").
			WhereNull("left_at").
			WhereNe("channel_id", db.TextVal("")),
		db.NewSetter().Set("left_at", db.IntVal(at)),
	)
	return wrapErr("channel.remove_from_all", err)
}

func (s *ChannelService) InsertMentionInTx(ctx context.Context, tx *db.Tx, message, target string) error {
	setter := db.NewSetter().Set("message_id", db.TextVal(message)).Set("target_id", db.TextVal(target))
	_, err := db.ExecUpsert(ctx, tx, tblChannelMention, []string{"message_id", "target_id"}, setter, db.NewUpsertSpec())
	return wrapErr("channel.insert_mention", err)
}

func (s *ChannelService) DeleteMentionsForMessageInTx(ctx context.Context, tx *db.Tx, message string) error {
	_, err := db.From(tblChannelMention).WhereEq("message_id", db.TextVal(message)).Delete(ctx, tx)
	return wrapErr("channel.delete_mentions", err)
}

func (s *ChannelService) SetReadCursor(ctx context.Context, participant, channelID string, upto, at int64) error {
	return setReadCursorOn(ctx, s.db.writer(), participant, channelID, upto, at)
}

func (s *ChannelService) SetReadCursorInTx(ctx context.Context, tx *db.Tx, participant, channelID string, upto, at int64) error {
	return setReadCursorOn(ctx, tx, participant, channelID, upto, at)
}

func (s *ChannelService) ReadCursor(ctx context.Context, participant, channelID string) (*int64, error) {
	rows, err := db.From(tblChannelParticipant).
		WhereEq("channel_id", db.TextVal(channelID)).
		WhereEq("participant_id", db.TextVal(participant)).
		Limit(1).
		QueryRows(ctx, s.db.reader(), "read_number")
	if err != nil {
		return nil, wrapErr("channel.read_cursor", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("channel.read_cursor.rows", rows.Err())
	}
	var n int64
	if err := rows.Scan(&n); err != nil {
		return nil, wrapErr("channel.read_cursor.scan", err)
	}
	return &n, nil
}

func (s *ChannelService) MarkUnreadInTx(ctx context.Context, tx *db.Tx, participant, channelID string, upto, at int64) error {
	spec := db.NewUpsertSpec().UpdateCols("read_number", "read_at")
	return upsertRoomParticipantOn(ctx, tx, channelID, participant, at, false, nil, upto, &at, spec)
}

// --- Messages, search, receipts, and channel deliveries (unified in session_inbox) ---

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

const channelMessageColsSQL = `"channel_message"."id", "channel_message"."channel_id", "channel_message"."number", ` +
	`"channel_message"."sender_id", "channel_message"."sender_kind", "channel_message"."sender_name", "channel_message"."sender_agent", ` +
	`"channel_message"."kind", "channel_message"."body", "channel_message"."meta", "channel_message"."system_code", ` +
	`"channel_message"."send_key", "channel_message"."created_at", "channel_message"."revision", "channel_message"."reply_number", ` +
	`"channel_message"."edited_at", "channel_message"."deleted_at", "channel_message"."pinned_at", "channel_message"."reactions", ` +
	`"channel_message"."has_file", "channel_message"."has_image", "channel_message"."has_link"`

const placedMsgSelectSQL = `SELECT ` + channelMessageColsSQL + `, ` +
	`c."type" AS "channel_type", c."root_number" AS "root_number", ` +
	`COALESCE(c."parent_id", c."id") AS "top_id", COALESCE(ch."name", c."name", '') AS "channel_name" ` +
	`FROM "channel_message" ` +
	`INNER JOIN "channel" c ON c."id" = "channel_message"."channel_id" ` +
	`LEFT JOIN "channel" ch ON ch."id" = c."parent_id"`

func scanMsgRowFields(dest []any, r *struct {
	id, channelID          string
	number                 int64
	senderID, senderKind   string
	senderName             string
	senderAgent            sql.NullString
	kind, body             string
	meta, sysCode, sendKey sql.NullString
	createdAt, revision    int64
	replyNum               sql.NullInt64
	editedAt, deletedAt    sql.NullInt64
	pinnedAt               sql.NullInt64
	reactions              sql.NullString
	hasFile, hasImg, hasLk sqlBool
}) []any {
	return append([]any{
		&r.id, &r.channelID, &r.number,
		&r.senderID, &r.senderKind, &r.senderName, &r.senderAgent,
		&r.kind, &r.body, &r.meta, &r.sysCode, &r.sendKey,
		&r.createdAt, &r.revision, &r.replyNum,
		&r.editedAt, &r.deletedAt, &r.pinnedAt, &r.reactions,
		&r.hasFile, &r.hasImg, &r.hasLk,
	}, dest...)
}

func scanMsgRows(rows *sql.Rows) ([]MsgRow, error) {
	defer rows.Close()
	var out []MsgRow
	for rows.Next() {
		var r struct {
			id, channelID          string
			number                 int64
			senderID, senderKind   string
			senderName             string
			senderAgent            sql.NullString
			kind, body             string
			meta, sysCode, sendKey sql.NullString
			createdAt, revision    int64
			replyNum               sql.NullInt64
			editedAt, deletedAt    sql.NullInt64
			pinnedAt               sql.NullInt64
			reactions              sql.NullString
			hasFile, hasImg, hasLk sqlBool
		}
		if err := rows.Scan(scanMsgRowFields(nil, &r)...); err != nil {
			return nil, wrapErr("channel.msg.scan", err)
		}
		mk, err := parseEnum("channel_message.kind", r.kind, protocol.ParseMessageKind)
		if err != nil {
			return nil, err
		}
		sk, err := parseEnum("channel_message.sender_kind", r.senderKind, protocol.ParseActorKind)
		if err != nil {
			return nil, err
		}
		out = append(out, MsgRow{
			ID:          r.id,
			ChannelID:   r.channelID,
			Number:      r.number,
			SenderID:    r.senderID,
			Kind:        mk,
			Body:        r.body,
			Meta:        optStringPtr(r.meta),
			SendKey:     optStringPtr(r.sendKey),
			CreatedAt:   r.createdAt,
			Revision:    r.revision,
			ReplyNumber: optInt64Ptr(r.replyNum),
			EditedAt:    optInt64Ptr(r.editedAt),
			DeletedAt:   optInt64Ptr(r.deletedAt),
			PinnedAt:    optInt64Ptr(r.pinnedAt),
			Reactions:   optStringPtr(r.reactions),
			SenderName:  r.senderName,
			SenderKind:  sk,
			SenderAgent: optStringPtr(r.senderAgent),
		})
	}
	return out, wrapErr("channel.msg.rows", rows.Err())
}

func scanPlacedRows(rows *sql.Rows) ([]PlacedRow, error) {
	defer rows.Close()
	var out []PlacedRow
	for rows.Next() {
		var r struct {
			id, channelID          string
			number                 int64
			senderID, senderKind   string
			senderName             string
			senderAgent            sql.NullString
			kind, body             string
			meta, sysCode, sendKey sql.NullString
			createdAt, revision    int64
			replyNum               sql.NullInt64
			editedAt, deletedAt    sql.NullInt64
			pinnedAt               sql.NullInt64
			reactions              sql.NullString
			hasFile, hasImg, hasLk sqlBool
		}
		var (
			chTypeStr string
			rootNum   sql.NullInt64
			topID     string
			chName    string
		)
		if err := rows.Scan(scanMsgRowFields([]any{&chTypeStr, &rootNum, &topID, &chName}, &r)...); err != nil {
			return nil, wrapErr("channel.placed.scan", err)
		}
		mk, err := parseEnum("channel_message.kind", r.kind, protocol.ParseMessageKind)
		if err != nil {
			return nil, err
		}
		sk, err := parseEnum("channel_message.sender_kind", r.senderKind, protocol.ParseActorKind)
		if err != nil {
			return nil, err
		}
		ct, err := parseEnum("channel.type", chTypeStr, protocol.ParseChannelType)
		if err != nil {
			return nil, err
		}
		out = append(out, PlacedRow{
			Row: MsgRow{
				ID:          r.id,
				ChannelID:   r.channelID,
				Number:      r.number,
				SenderID:    r.senderID,
				Kind:        mk,
				Body:        r.body,
				Meta:        optStringPtr(r.meta),
				SendKey:     optStringPtr(r.sendKey),
				CreatedAt:   r.createdAt,
				Revision:    r.revision,
				ReplyNumber: optInt64Ptr(r.replyNum),
				EditedAt:    optInt64Ptr(r.editedAt),
				DeletedAt:   optInt64Ptr(r.deletedAt),
				PinnedAt:    optInt64Ptr(r.pinnedAt),
				Reactions:   optStringPtr(r.reactions),
				SenderName:  r.senderName,
				SenderKind:  sk,
				SenderAgent: optStringPtr(r.senderAgent),
			},
			ChannelType: ct,
			RootNumber:  optInt64Ptr(rootNum),
			TopID:       topID,
			ChannelName: chName,
		})
	}
	return out, wrapErr("channel.placed.rows", rows.Err())
}

func (s *ChannelService) InsertMessageInTx(ctx context.Context, tx *db.Tx, msg NewMessage) (int64, error) {
	if tx.Backend() == db.BackendPostgres {
		// Lock the parent channel row so concurrent PG READ COMMITTED inserts
		// serialize their MAX(number)+1 computation cleanly without 23505 races.
		var lockedID string
		lockQ := db.NewRawQuery(tx.Backend()).
			SQL(`SELECT "id" FROM "channel" WHERE "id" = `).
			Bind(db.TextVal(msg.ChannelID)).
			SQL(` FOR UPDATE`)
		if err := lockQ.QueryRow(ctx, tx).Scan(&lockedID); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, wrapErr("channel.insert_message.lock_channel", err)
		}
	}
	hasFile, hasImage := metaAttachmentFlags(msg.Meta)
	rq := db.NewRawQuery(tx.Backend())
	rq.SQL(`INSERT INTO "channel_message" ("id", "channel_id", "number", "sender_id", "sender_kind", "sender_name", "sender_agent", "kind", "body", "meta", "system_code", "send_key", "created_at", "revision", "reply_number", "has_file", "has_image", "has_link") VALUES (`).
		Bind(db.TextVal(msg.ID)).SQL(`, `).
		Bind(db.TextVal(msg.ChannelID)).SQL(`, (SELECT COALESCE(MAX("number"), 0) + 1 FROM "channel_message" WHERE "channel_id" = `).
		Bind(db.TextVal(msg.ChannelID)).SQL(`), `).
		Bind(db.TextVal(msg.Sender)).SQL(`, `).
		Bind(db.TextVal(string(msg.SenderKind))).SQL(`, `).
		Bind(db.TextVal(msg.SenderName)).SQL(`, `).
		Bind(db.OptTextVal(msg.SenderAgent)).SQL(`, `).
		Bind(db.TextVal(string(msg.Kind))).SQL(`, `).
		Bind(db.TextVal(msg.Body)).SQL(`, `).
		Bind(db.OptTextVal(msg.Meta)).SQL(`, `).
		Bind(db.OptTextVal(msg.SystemCode)).SQL(`, `).
		Bind(db.OptTextVal(msg.SendKey)).SQL(`, `).
		Bind(db.IntVal(msg.At)).SQL(`, `).
		Bind(db.IntVal(msg.Revision)).SQL(`, `).
		Bind(db.OptIntVal(msg.ReplyNumber)).SQL(`, `).
		Bind(db.BoolVal(hasFile)).SQL(`, `).
		Bind(db.BoolVal(hasImage)).SQL(`, `).
		Bind(db.BoolVal(bodyHasLink(msg.Body))).SQL(`) RETURNING "number"`)
	var num int64
	if err := rq.QueryRow(ctx, tx).Scan(&num); err != nil {
		return 0, wrapErr("channel.insert_message", err)
	}
	return num, nil
}

func (s *ChannelService) MessageBySendKeyInTx(ctx context.Context, tx *db.Tx, sender, key string) (*MsgRow, error) {
	rows, err := db.From(tblChannelMessage).
		WhereEq("sender_id", db.TextVal(sender)).
		WhereEq("send_key", db.TextVal(key)).
		Limit(1).
		QueryRows(ctx, tx)
	if err != nil {
		return nil, wrapErr("channel.message_by_send_key", err)
	}
	items, err := scanMsgRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (s *ChannelService) EditMessageInTx(ctx context.Context, tx *db.Tx, id, body string, at, revision int64) error {
	setter := db.NewSetter().
		Set("body", db.TextVal(body)).
		Set("has_link", db.BoolVal(bodyHasLink(body))).
		Set("edited_at", db.IntVal(at)).
		Set("revision", db.IntVal(revision))
	_, err := db.ExecUpdate(ctx, tx, db.From(tblChannelMessage).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("channel.edit_message", err)
}

func (s *ChannelService) DeleteMessageInTx(ctx context.Context, tx *db.Tx, id string, at, revision int64) error {
	var chID string
	hasCh := false
	rqSel := db.NewRawQuery(tx.Backend())
	rqSel.SQL(`SELECT "channel_id" FROM "channel_message" WHERE "id" = `).Bind(db.TextVal(id)).SQL(` AND "deleted_at" IS NULL`)
	err := rqSel.QueryRow(ctx, tx).Scan(&chID)
	if err == nil {
		hasCh = true
	} else if !db.IsNotFound(err) {
		return wrapErr("channel.delete_message.lookup", err)
	}

	setter := db.NewSetter().
		Set("body", db.TextVal("")).
		Set("meta", db.NullVal()).
		Set("system_code", db.NullVal()).
		Set("reactions", db.NullVal()).
		Set("has_file", db.BoolVal(false)).
		Set("has_image", db.BoolVal(false)).
		Set("has_link", db.BoolVal(false)).
		Set("deleted_at", db.IntVal(at)).
		Set("revision", db.IntVal(revision))
	if _, err := db.ExecUpdate(ctx, tx, db.From(tblChannelMessage).WhereEq("id", db.TextVal(id)), setter); err != nil {
		return wrapErr("channel.delete_message.update", err)
	}
	if hasCh {
		rqDec := db.NewRawQuery(tx.Backend())
		rqDec.SQL(`UPDATE "channel" SET "reply_count" = CASE WHEN "reply_count" > 0 THEN "reply_count" - 1 ELSE 0 END WHERE "id" = `).
			Bind(db.TextVal(chID)).
			SQL(` AND "type" = 'thread'`)
		if _, err := rqDec.Exec(ctx, tx); err != nil {
			return wrapErr("channel.delete_message.dec_reply", err)
		}
	}
	return nil
}

func (s *ChannelService) SetReactionsInTx(ctx context.Context, tx *db.Tx, id string, reactions *string, revision int64) error {
	setter := db.NewSetter().Set("reactions", db.OptTextVal(reactions)).Set("revision", db.IntVal(revision))
	_, err := db.ExecUpdate(ctx, tx, db.From(tblChannelMessage).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("channel.set_reactions", err)
}

func (s *ChannelService) SetPinnedInTx(ctx context.Context, tx *db.Tx, id string, at *int64, revision int64) error {
	setter := db.NewSetter().Set("pinned_at", db.OptIntVal(at)).Set("revision", db.IntVal(revision))
	_, err := db.ExecUpdate(ctx, tx, db.From(tblChannelMessage).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("channel.set_pinned", err)
}

func (s *ChannelService) SetMetaInTx(ctx context.Context, tx *db.Tx, id string, meta *string, revision int64) error {
	hasFile, hasImage := metaAttachmentFlags(meta)
	setter := db.NewSetter().
		Set("meta", db.OptTextVal(meta)).
		Set("has_file", db.BoolVal(hasFile)).
		Set("has_image", db.BoolVal(hasImage)).
		Set("revision", db.IntVal(revision))
	_, err := db.ExecUpdate(ctx, tx, db.From(tblChannelMessage).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("channel.set_meta", err)
}

func (s *ChannelService) MessageByID(ctx context.Context, id string) (*MsgRow, error) {
	rows, err := db.From(tblChannelMessage).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.message_by_id", err)
	}
	items, err := scanMsgRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (s *ChannelService) MessageByNumber(ctx context.Context, channelID string, number int64) (*MsgRow, error) {
	rows, err := db.From(tblChannelMessage).
		WhereEq("channel_id", db.TextVal(channelID)).
		WhereEq("number", db.IntVal(number)).
		Limit(1).
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.message_by_number", err)
	}
	items, err := scanMsgRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (s *ChannelService) UserMentions(ctx context.Context, viewer string) ([]PlacedRow, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(placedMsgSelectSQL).
		SQL(` INNER JOIN "channel_mention" ON "channel_mention"."message_id" = "channel_message"."id" ` +
			`LEFT JOIN "channel_participant" ON "channel_participant"."channel_id" = "channel_message"."channel_id" AND "channel_participant"."participant_id" = `).
		Bind(db.TextVal(viewer)).
		SQL(` WHERE "channel_mention"."target_id" = `).
		Bind(db.TextVal(viewer)).
		SQL(` AND "channel_message"."sender_id" <> `).
		Bind(db.TextVal(viewer)).
		SQL(` AND "channel_message"."deleted_at" IS NULL AND "channel_message"."number" > COALESCE("channel_participant"."read_number", 0) ` +
			`AND NOT EXISTS (SELECT 1 FROM "channel_message" reply WHERE reply."channel_id" = "channel_message"."channel_id" AND reply."sender_id" = `).
		Bind(db.TextVal(viewer)).
		SQL(` AND reply."deleted_at" IS NULL AND reply."number" > "channel_message"."number") ORDER BY "channel_message"."id" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.user_mentions", err)
	}
	return scanPlacedRows(rows)
}

func (s *ChannelService) messagesCursor(ctx context.Context, channelID, col string, gt bool, cursor int64, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	q := db.From(tblChannelMessage).WhereEq("channel_id", db.TextVal(channelID))
	if gt {
		q.WhereGt(col, db.IntVal(cursor)).OrderAsc(col)
	} else {
		q.WhereLt(col, db.IntVal(cursor)).OrderDesc(col)
	}
	rows, err := q.Limit(n).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return scanMsgRows(rows)
}

func (s *ChannelService) MessagesBefore(ctx context.Context, channelID string, number int64, n int) ([]MsgRow, error) {
	return s.messagesCursor(ctx, channelID, "number", false, number, n)
}

func (s *ChannelService) MessagesAfter(ctx context.Context, channelID string, number int64, n int) ([]MsgRow, error) {
	return s.messagesCursor(ctx, channelID, "number", true, number, n)
}

func (s *ChannelService) MessagesChangedAfter(ctx context.Context, channelID string, revision int64, n int) ([]MsgRow, error) {
	return s.messagesCursor(ctx, channelID, "revision", true, revision, n)
}

func (s *ChannelService) RecentReports(ctx context.Context, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := db.From(tblChannelMessage).
		WhereEq("kind", db.TextVal(string(protocol.MessageKindReport))).
		OrderDesc("id").
		Limit(n).
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.recent_reports", err)
	}
	return scanMsgRows(rows)
}

func (s *ChannelService) ReportsAfter(ctx context.Context, after string, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := db.From(tblChannelMessage).
		WhereEq("kind", db.TextVal(string(protocol.MessageKindReport))).
		WhereGt("id", db.TextVal(after)).
		OrderAsc("id").
		Limit(n).
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.reports_after", err)
	}
	return scanMsgRows(rows)
}

func (s *ChannelService) RecentDuplicate(ctx context.Context, sender, channelID, body string, since int64) (*string, error) {
	rows, err := db.From(tblChannelMessage).
		WhereEq("channel_id", db.TextVal(channelID)).
		WhereEq("sender_id", db.TextVal(sender)).
		WhereEq("body", db.TextVal(body)).
		WhereGt("created_at", db.IntVal(since)).
		OrderDesc("id").
		Limit(1).
		QueryRows(ctx, s.db.reader(), "id")
	if err != nil {
		return nil, wrapErr("channel.recent_duplicate", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, wrapErr("channel.recent_duplicate.rows", rows.Err())
	}
	var id string
	if err := rows.Scan(&id); err != nil {
		return nil, wrapErr("channel.recent_duplicate.scan", err)
	}
	return &id, nil
}

func (s *ChannelService) UserUnread(ctx context.Context, channelID, viewer string, read int64) (int64, error) {
	n, err := db.From(tblChannelMessage).
		WhereEq("channel_id", db.TextVal(channelID)).
		WhereGt("number", db.IntVal(read)).
		WhereNe("sender_id", db.TextVal(viewer)).
		WhereNe("kind", db.TextVal(string(protocol.MessageKindNotice))).
		WhereNull("deleted_at").
		Count(ctx, s.db.reader())
	return n, wrapErr("channel.user_unread", err)
}

func (s *ChannelService) UserUnreadBatch(ctx context.Context, channelIDs []string, viewer string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(channelIDs) == 0 {
		return out, nil
	}
	exec := s.db.reader()
	chunkSize := MaxSQLBindParams - 2
	for start := 0; start < len(channelIDs); start += chunkSize {
		end := min(start+chunkSize, len(channelIDs))
		chunk := channelIDs[start:end]
		vals := make([]db.Val, len(chunk))
		for i, id := range chunk {
			vals[i] = db.TextVal(id)
		}
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT "channel_message"."channel_id", COUNT("channel_message"."id") FROM "channel_message" ` +
			`LEFT JOIN "channel_participant" ON "channel_participant"."channel_id" = "channel_message"."channel_id" AND "channel_participant"."participant_id" = `).
			Bind(db.TextVal(viewer)).
			SQL(` WHERE "channel_message"."channel_id" IN (`).
			BindList(vals).
			SQL(`) AND "channel_message"."number" > COALESCE("channel_participant"."read_number", 0) AND "channel_message"."sender_id" <> `).
			Bind(db.TextVal(viewer)).
			SQL(` AND "channel_message"."kind" <> 'notice' AND "channel_message"."deleted_at" IS NULL GROUP BY "channel_message"."channel_id"`)
		rows, err := rq.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("channel.user_unread_batch", err)
		}
		for rows.Next() {
			var cid string
			var cnt int64
			if err := rows.Scan(&cid, &cnt); err != nil {
				rows.Close()
				return nil, wrapErr("channel.user_unread_batch.scan", err)
			}
			out[cid] = cnt
		}
		rows.Close()
	}
	return out, nil
}

func (s *ChannelService) MessageBodiesByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string)
	if len(ids) == 0 {
		return out, nil
	}
	exec := s.db.reader()
	_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
		rows, err := db.From(tblChannelMessage).WhereInStrings("id", chunk).QueryRows(ctx, exec, "id", "body")
		if err != nil {
			return nil, wrapErr("channel.message_bodies_by_ids", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id, body string
			if err := rows.Scan(&id, &body); err != nil {
				return nil, wrapErr("channel.message_bodies_by_ids.scan", err)
			}
			out[id] = body
		}
		return nil, wrapErr("channel.message_bodies_by_ids.rows", rows.Err())
	})
	return out, err
}

func (s *ChannelService) MessagesByChannelNumbers(ctx context.Context, pairs []ChannelNumberKey) (map[string]MsgRow, error) {
	out := make(map[string]MsgRow, len(pairs))
	if len(pairs) == 0 {
		return out, nil
	}
	chunkSize := db.BatchChunkRows(2)
	for start := 0; start < len(pairs); start += chunkSize {
		end := min(start+chunkSize, len(pairs))
		chunk := pairs[start:end]
		q := db.From(tblChannelMessage).WhereAny(func(sub *db.Query) {
			for _, p := range chunk {
				pair := p
				sub.WhereAll(func(inner *db.Query) {
					inner.WhereEq("channel_id", db.TextVal(pair.ChannelID)).WhereEq("number", db.IntVal(pair.Number))
				})
			}
		})
		rows, err := q.QueryRows(ctx, s.db.reader())
		if err != nil {
			return nil, wrapErr("channel.messages_by_channel_numbers", err)
		}
		items, err := scanMsgRows(rows)
		if err != nil {
			return nil, err
		}
		for _, m := range items {
			out[m.ChannelID] = m
		}
	}
	return out, nil
}

func (s *ChannelService) CallersOf(ctx context.Context, speaker, channelID, before string, n int64) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "channel_message"."sender_id" FROM "channel_message" INNER JOIN "channel_mention" ON "channel_mention"."message_id" = "channel_message"."id" AND "channel_mention"."target_id" = `).
		Bind(db.TextVal(speaker)).
		SQL(` WHERE "channel_message"."channel_id" = `).Bind(db.TextVal(channelID)).
		SQL(` AND "channel_message"."sender_id" <> `).Bind(db.TextVal(speaker)).
		SQL(` AND "channel_message"."id" < `).Bind(db.TextVal(before)).
		SQL(` AND "channel_message"."id" > COALESCE((SELECT MAX(s."id") FROM "channel_message" s WHERE s."channel_id" = `).
		Bind(db.TextVal(channelID)).
		SQL(` AND s."sender_id" = `).Bind(db.TextVal(speaker)).
		SQL(` AND s."id" < `).Bind(db.TextVal(before)).
		SQL(`), '') ORDER BY "channel_message"."id" DESC LIMIT `).Bind(db.IntVal(n))
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.callers_of", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sender string
		if err := rows.Scan(&sender); err != nil {
			return nil, wrapErr("channel.callers_of.scan", err)
		}
		out = append(out, sender)
	}
	return out, wrapErr("channel.callers_of.rows", rows.Err())
}

func (s *ChannelService) UnseenIn(ctx context.Context, channelID, participant string) ([]string, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "channel_message"."id" FROM "channel_message" WHERE "channel_message"."channel_id" = `).
		Bind(db.TextVal(channelID)).
		SQL(` AND "channel_message"."sender_id" <> `).Bind(db.TextVal(participant)).
		SQL(` AND "channel_message"."number" > COALESCE((SELECT "read_number" FROM "channel_participant" WHERE "channel_id" = `).
		Bind(db.TextVal(channelID)).
		SQL(` AND "participant_id" = `).Bind(db.TextVal(participant)).
		SQL(`), 0) ORDER BY "channel_message"."number" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.unseen_in", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, wrapErr("channel.unseen_in.scan", err)
		}
		out = append(out, id)
	}
	return out, wrapErr("channel.unseen_in.rows", rows.Err())
}

func (s *ChannelService) NoticeSinceUser(ctx context.Context, channelID, code string) (int64, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT COUNT("channel_message"."id") FROM "channel_message" WHERE "channel_message"."channel_id" = `).
		Bind(db.TextVal(channelID)).
		SQL(` AND "channel_message"."sender_id" = 'system' AND "channel_message"."system_code" = `).
		Bind(db.TextVal(code)).
		SQL(` AND "channel_message"."id" > COALESCE((SELECT MAX(u."id") FROM "channel_message" u WHERE u."channel_id" = `).
		Bind(db.TextVal(channelID)).
		SQL(` AND u."sender_kind" = 'user'), '')`)
	var count int64
	if err := rq.QueryRow(ctx, exec).Scan(&count); err != nil {
		return 0, wrapErr("channel.notice_since_user", err)
	}
	return count, nil
}

func (s *ChannelService) PinnedIn(ctx context.Context, channelID string) ([]MsgRow, error) {
	rows, err := db.From(tblChannelMessage).
		WhereEq("channel_id", db.TextVal(channelID)).
		WhereNotNull("pinned_at").
		OrderDesc("pinned_at").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.pinned_in", err)
	}
	return scanMsgRows(rows)
}

func (s *ChannelService) SearchMessages(ctx context.Context, q SearchParams) ([]PlacedRow, error) {
	if q.N <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	backend := exec.Backend()
	phrase, useFTS := "", false
	if q.Text != "" && backend == db.BackendSQLite {
		phrase, useFTS = fts5TrigramPhrase(q.Text)
	}

	rq := db.NewRawQuery(backend)
	rq.SQL(placedMsgSelectSQL)
	if useFTS {
		rq.SQL(` INNER JOIN "channel_message_fts" ON "channel_message_fts"."rowid" = "channel_message"."rowid"`)
	}
	rq.SQL(` WHERE "channel_message"."deleted_at" IS NULL AND "channel_message"."kind" <> 'notice' AND "channel_message"."created_at" >= `).
		Bind(db.IntVal(q.After)).
		SQL(` AND "channel_message"."created_at" < `).
		Bind(db.IntVal(q.Before))

	if q.Text != "" {
		if useFTS {
			rq.SQL(` AND "channel_message_fts" MATCH `).Bind(db.TextVal(phrase))
		} else {
			rq.SQL(` AND LOWER("channel_message"."body") LIKE `).
				Bind(db.TextVal("%" + db.EscapeLike(strings.ToLower(q.Text)) + "%")).
				SQL(` ESCAPE '\'`)
		}
	}
	if q.Channel != "" {
		rq.SQL(` AND ("channel_message"."channel_id" = `).
			Bind(db.TextVal(q.Channel)).
			SQL(` OR c."parent_id" = `).
			Bind(db.TextVal(q.Channel)).
			SQL(`)`)
	}
	if q.Sender != "" {
		rq.SQL(` AND ("channel_message"."sender_id" = `).
			Bind(db.TextVal(q.Sender)).
			SQL(` OR LOWER("channel_message"."sender_name") = `).
			Bind(db.TextVal(strings.ToLower(q.Sender))).
			SQL(`)`)
	}
	if q.HasFile {
		rq.SQL(` AND "channel_message"."has_file" = `).Bind(db.BoolVal(true))
	}
	if q.HasImage {
		rq.SQL(` AND "channel_message"."has_image" = `).Bind(db.BoolVal(true))
	}
	if q.HasLink {
		rq.SQL(` AND "channel_message"."has_link" = `).Bind(db.BoolVal(true))
	}
	rq.SQL(` ORDER BY "channel_message"."id" DESC LIMIT `).Bind(db.IntVal(q.N))

	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.search_messages", err)
	}
	return scanPlacedRows(rows)
}

func (s *ChannelService) NotificationReceipt(ctx context.Context, id, viewer string) (*MessageReceipt, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "channel_participant"."read_at" AS "updated_at", CAST(CASE WHEN EXISTS (` +
		`SELECT 1 FROM "channel_message" n WHERE n."channel_id" = "channel_message"."channel_id" ` +
		`AND n."number" > "channel_message"."number" AND n."deleted_at" IS NULL AND (n."sender_id" = `).
		Bind(db.TextVal(viewer)).
		SQL(` OR ("channel_message"."kind" = 'report' AND n."kind" = 'report' AND n."sender_id" = "channel_message"."sender_id"))` +
			`) THEN 1 ELSE 0 END AS BIGINT) AS "superseded" ` +
			`FROM "channel_message" LEFT JOIN "channel_participant" ON "channel_participant"."channel_id" = "channel_message"."channel_id" ` +
			`AND "channel_participant"."participant_id" = `).
		Bind(db.TextVal(viewer)).
		SQL(` AND "channel_participant"."read_number" >= "channel_message"."number" WHERE "channel_message"."id" = `).
		Bind(db.TextVal(id))
	var updatedAt sql.NullInt64
	var superseded int64
	err := rq.QueryRow(ctx, exec).Scan(&updatedAt, &superseded)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.notification_receipt", err)
	}
	return &MessageReceipt{
		UpdatedAt:  optInt64Ptr(updatedAt),
		Superseded: superseded != 0,
	}, nil
}

func (s *ChannelService) MessageLocations(ctx context.Context, ids []string) (map[string]MessageLocation, error) {
	out := make(map[string]MessageLocation)
	if len(ids) == 0 {
		return out, nil
	}
	exec := s.db.reader()
	_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
		rows, err := db.From(tblChannelMessage).WhereInStrings("id", chunk).QueryRows(ctx, exec, "id", "channel_id", "number")
		if err != nil {
			return nil, wrapErr("channel.message_locations", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var loc MessageLocation
			if err := rows.Scan(&id, &loc.ChannelID, &loc.Number); err != nil {
				return nil, wrapErr("channel.message_locations.scan", err)
			}
			out[id] = loc
		}
		return nil, wrapErr("channel.message_locations.rows", rows.Err())
	})
	return out, err
}

func scanDeliveryRows(rows *sql.Rows) ([]DeliveryRow, error) {
	defer rows.Close()
	var out []DeliveryRow
	for rows.Next() {
		var (
			id              int64
			recKind, recID  string
			idemKey, source string
			chID, srcMsgID  sql.NullString
			reason          sql.NullString
			wakes           sqlBool
			heldBy          sql.NullString
			payload, status string
			result          sql.NullString
			createdAt       int64
			updatedAt       int64
			lockedUntil     sql.NullInt64
		)
		if err := rows.Scan(
			&id, &recKind, &recID, &idemKey, &source,
			&chID, &srcMsgID, &reason, &wakes, &heldBy,
			&payload, &status, &result, &createdAt, &updatedAt, &lockedUntil,
		); err != nil {
			return nil, wrapErr("channel.delivery.scan", err)
		}
		participant, ok := protocol.ParticipantFromParts(recKind, recID)
		if !ok {
			return nil, errCustom(fmt.Sprintf("corrupt session_inbox recipient %q:%q", recKind, recID))
		}
		var dStatus DeliveryStatus
		switch status {
		case "pending", "claimed":
			dStatus = DeliveryStatusPending
		case "done":
			dStatus = DeliveryStatusDelivered
		case "withdrawn":
			dStatus = DeliveryStatusWithdrawn
		case "failed":
			dStatus = DeliveryStatusFailed
		default:
			return nil, errCustom(fmt.Sprintf("corrupt session_inbox.status %q", status))
		}
		var settledAt *int64
		if status != "pending" && status != "claimed" {
			u := updatedAt
			settledAt = &u
		}
		out = append(out, DeliveryRow{
			ID:        id,
			MessageID: srcMsgID.String,
			ChannelID: chID.String,
			Recipient: participant,
			Reason:    reason.String,
			Wakes:     bool(wakes),
			HeldBy:    optStringPtr(heldBy),
			Status:    dStatus,
			CreatedAt: createdAt,
			SettledAt: settledAt,
		})
	}
	return out, wrapErr("channel.delivery.rows", rows.Err())
}

func (s *ChannelService) InsertDeliveryInTx(ctx context.Context, tx *db.Tx, d NewDelivery) (int64, error) {
	key := fmt.Sprintf("ch:%s:%s:%s", d.MessageID, d.Recipient.KindStr(), d.Recipient.RawId())
	setter := db.NewSetter().
		Set("recipient_kind", db.TextVal(d.Recipient.KindStr())).
		Set("recipient_id", db.TextVal(d.Recipient.RawId())).
		Set("idempotency_key", db.TextVal(key)).
		Set("source", db.TextVal("channel")).
		Set("channel_id", db.TextVal(d.ChannelID)).
		Set("source_message_id", db.TextVal(d.MessageID)).
		Set("reason", db.TextVal(d.Reason)).
		Set("wakes", db.BoolVal(d.Wakes)).
		Set("held_by", db.OptTextVal(d.HeldBy)).
		Set("payload", db.TextVal("")).
		Set("status", db.TextVal("pending")).
		Set("result", db.NullVal()).
		Set("created_at", db.IntVal(d.At)).
		Set("updated_at", db.IntVal(d.At)).
		Set("locked_until", db.NullVal())
	sqlStr, args, err := db.BuildInsert(tx.Backend(), tblSessionInbox, setter, true)
	if err != nil {
		return 0, wrapErr("channel.insert_delivery.build", err)
	}
	rows, err := tx.QueryVal(ctx, sqlStr, args...)
	if err != nil {
		return 0, wrapErr("channel.insert_delivery", err)
	}
	items, err := scanDeliveryRows(rows)
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, errCustom("channel.insert_delivery returned no row")
	}
	return items[0].ID, nil
}

func (s *ChannelService) PendingDeliveriesAll(ctx context.Context) ([]DeliveryRow, error) {
	rows, err := db.From(tblSessionInbox).
		WhereEq("source", db.TextVal("channel")).
		WhereEq("status", db.TextVal("pending")).
		OrderAsc("id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.pending_deliveries_all", err)
	}
	return scanDeliveryRows(rows)
}

func (s *ChannelService) PendingDeliveriesForRecipient(ctx context.Context, recipient protocol.ParticipantId, maxID int64) ([]DeliveryRow, error) {
	rows, err := db.From(tblSessionInbox).
		WhereEq("source", db.TextVal("channel")).
		WhereEq("recipient_kind", db.TextVal(recipient.KindStr())).
		WhereEq("recipient_id", db.TextVal(recipient.RawId())).
		WhereEq("status", db.TextVal("pending")).
		WhereLte("id", db.IntVal(maxID)).
		OrderAsc("id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("channel.pending_deliveries_for_recipient", err)
	}
	return scanDeliveryRows(rows)
}

func (s *ChannelService) DeliveryIsPending(ctx context.Context, id int64) (bool, error) {
	ok, err := db.From(tblSessionInbox).
		WhereEq("id", db.IntVal(id)).
		WhereEq("status", db.TextVal("pending")).
		Exists(ctx, s.db.reader())
	return ok, wrapErr("channel.delivery_is_pending", err)
}

func (s *ChannelService) PendingDeliveriesForMessage(ctx context.Context, messageID string) (int64, error) {
	n, err := db.From(tblSessionInbox).
		WhereEq("source", db.TextVal("channel")).
		WhereEq("source_message_id", db.TextVal(messageID)).
		WhereEq("status", db.TextVal("pending")).
		Count(ctx, s.db.reader())
	return n, wrapErr("channel.pending_deliveries_for_message", err)
}

func (s *ChannelService) WithdrawDeliveriesForMessageInTx(ctx context.Context, tx *db.Tx, messageID string, at int64) error {
	setter := db.NewSetter().
		Set("status", db.TextVal("withdrawn")).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.NullVal())
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblSessionInbox).WhereEq("source_message_id", db.TextVal(messageID)).WhereEq("status", db.TextVal("pending")),
		setter,
	)
	return wrapErr("channel.withdraw_deliveries_for_message", err)
}

func (s *ChannelService) WithdrawDeliveriesForRecipientInTx(ctx context.Context, tx *db.Tx, recipient protocol.ParticipantId, at int64) error {
	setter := db.NewSetter().
		Set("status", db.TextVal("withdrawn")).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.NullVal())
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblSessionInbox).
			WhereEq("source", db.TextVal("channel")).
			WhereEq("recipient_kind", db.TextVal(recipient.KindStr())).
			WhereEq("recipient_id", db.TextVal(recipient.RawId())).
			WhereEq("status", db.TextVal("pending")),
		setter,
	)
	return wrapErr("channel.withdraw_deliveries_for_recipient", err)
}

// SettleDelivery atomically settles a pending delivery and advances the monotonic read_number cursor
// for non-human deliveries (skipping synthetic pre-hire session:issue:<id> pool slots).
func (s *ChannelService) SettleDelivery(ctx context.Context, id int64, status DeliveryStatus, at int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		rows, err := db.From(tblSessionInbox).WhereEq("id", db.IntVal(id)).Limit(1).QueryRows(ctx, tx)
		if err != nil {
			return struct{}{}, wrapErr("channel.settle_delivery.select", err)
		}
		items, err := scanDeliveryRows(rows)
		if err != nil || len(items) == 0 {
			return struct{}{}, err
		}
		deliv := items[0]
		dbStatus := string(status)
		if status == DeliveryStatusDelivered {
			dbStatus = "done"
		}
		setter := db.NewSetter().
			Set("status", db.TextVal(dbStatus)).
			Set("updated_at", db.IntVal(at)).
			Set("locked_until", db.NullVal())
		affected, err := db.ExecUpdate(
			ctx, tx,
			db.From(tblSessionInbox).WhereEq("id", db.IntVal(id)).WhereEq("status", db.TextVal("pending")),
			setter,
		)
		if err != nil {
			return struct{}{}, wrapErr("channel.settle_delivery.update", err)
		}
		if affected > 0 &&
			status == DeliveryStatusDelivered &&
			deliv.Recipient.Kind != protocol.ParticipantKindUser &&
			!(deliv.Recipient.Kind == protocol.ParticipantKindSession && strings.HasPrefix(deliv.Recipient.ID, "issue:")) &&
			deliv.ChannelID != "" &&
			deliv.MessageID != "" {
			msgRows, err := db.From(tblChannelMessage).WhereEq("id", db.TextVal(deliv.MessageID)).Limit(1).QueryRows(ctx, tx, "number")
			if err != nil {
				return struct{}{}, wrapErr("channel.settle_delivery.msg_num", err)
			}
			var msgNum int64
			hasNum := false
			if msgRows.Next() {
				if err := msgRows.Scan(&msgNum); err != nil {
					msgRows.Close()
					return struct{}{}, wrapErr("channel.settle_delivery.msg_num.scan", err)
				}
				hasNum = true
			}
			msgRows.Close()
			if hasNum {
				target := deliv.Recipient.ID
				if deliv.Recipient.Kind != protocol.ParticipantKindSession {
					agentPrefixed := "agent:" + deliv.Recipient.ID
					pRows, err := db.From(tblChannelParticipant).
						WhereAny(func(sub *db.Query) {
							sub.WhereEq("channel_id", db.TextVal(deliv.ChannelID)).WhereEq("channel_id", db.TextVal(""))
						}).
						WhereAny(func(sub *db.Query) {
							sub.WhereEq("participant_id", db.TextVal(deliv.Recipient.ID)).
								WhereEq("participant_id", db.TextVal(agentPrefixed)).
								WhereEq("agent_id", db.TextVal(deliv.Recipient.ID))
						}).
						OrderDesc("channel_id").
						Limit(1).
						QueryRows(ctx, tx, "participant_id")
					if err != nil {
						return struct{}{}, wrapErr("channel.settle_delivery.find_part", err)
					}
					target = agentPrefixed
					if pRows.Next() {
						var found string
						if err := pRows.Scan(&found); err == nil {
							target = found
						}
					}
					pRows.Close()
				}
				if err := setReadCursorOn(ctx, tx, target, deliv.ChannelID, msgNum, at); err != nil {
					return struct{}{}, err
				}
			}
		}
		return struct{}{}, nil
	})
	return err
}

func (s *ChannelService) RecentAgentWakesSinceUser(ctx context.Context, limit int64) ([]AgentWakeRecord, error) {
	if limit <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT d."channel_id", d."recipient_kind", d."recipient_id", d."created_at" ` +
		`FROM "session_inbox" d ` +
		`JOIN "channel_message" m ON m."id" = d."source_message_id" ` +
		`WHERE d."source" = 'channel' ` +
		`  AND d."channel_id" IS NOT NULL ` +
		`  AND d."wakes" = `).Bind(db.BoolVal(true)).
		SQL(` AND d."held_by" IS NULL ` +
			`  AND m."sender_kind" = 'agent' ` +
			`  AND d."recipient_kind" IN ('agent', 'session') ` +
			`  AND m."number" > COALESCE((SELECT MAX(u."number") FROM "channel_message" u WHERE u."channel_id" = d."channel_id" AND u."sender_kind" = 'user'), 0) ` +
			`ORDER BY d."id" DESC LIMIT `).
		Bind(db.IntVal(limit))
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("channel.recent_agent_wakes", err)
	}
	defer rows.Close()
	var out []AgentWakeRecord
	for rows.Next() {
		var chID, rKind, rID string
		var createdAt int64
		if err := rows.Scan(&chID, &rKind, &rID, &createdAt); err != nil {
			return nil, wrapErr("channel.recent_agent_wakes.scan", err)
		}
		part, ok := protocol.ParticipantFromParts(rKind, rID)
		if !ok {
			return nil, errCustom(fmt.Sprintf("corrupt session_inbox recipient %q:%q", rKind, rID))
		}
		out = append(out, AgentWakeRecord{
			ChannelID: chID,
			Recipient: part,
			CreatedAt: createdAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("channel.recent_agent_wakes.rows", err)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
