package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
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

func channelBoolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// --- Channel rooms, threads, direct messages ---

func decodeChannelRow(r sqlitegen.Channel) (ChannelRow, error) {
	ty, err := parseEnum("channel.type", r.Type, protocol.ParseChannelType)
	if err != nil {
		return ChannelRow{}, err
	}
	notify, err := parseEnum("channel.notify", r.Notify, protocol.ParseNotify)
	if err != nil {
		return ChannelRow{}, err
	}
	return ChannelRow{
		ID:          r.ID,
		Type:        ty,
		IsDefault:   r.IsDefault,
		RootID:      optStringPtr(r.RootID),
		RootNumber:  optInt64Ptr(r.RootNumber),
		LastNumber:  optInt64Ptr(r.LastNumber),
		ReplyCount:  r.ReplyCount,
		CreatedAt:   r.CreatedAt,
		Name:        optStringPtr(r.Name),
		Description: optStringPtr(r.Description),
		Repo:        optStringPtr(r.Repo),
		ParentID:    optStringPtr(r.ParentID),
		Revision:    r.Revision,
		Category:    optStringPtr(r.Category),
		Position:    optInt64Ptr(r.Position),
		ArchivedAt:  optInt64Ptr(r.ArchivedAt),
		Notify:      notify,
	}, nil
}

func decodeChannelRows[T any](rows []T, conv func(T) sqlitegen.Channel) ([]ChannelRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]ChannelRow, 0, len(rows))
	for _, r := range rows {
		ch, err := decodeChannelRow(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, nil
}

func createChannelOn(ctx context.Context, exec db.Executor, ch NewChannel) error {
	p := sqlitegen.ChannelCreateParams{
		ID:          ch.ID,
		IsDefault:   ch.IsDefault,
		CreatedAt:   ch.At,
		Name:        sql.NullString{String: ch.Name, Valid: true},
		Description: nullString(ch.Description),
		Repo:        nullString(ch.Repo),
	}
	var err error
	if isPostgres(exec) {
		err = pgChannelCreate(ctx, exec, p)
	} else {
		err = sqliteQ(exec).ChannelCreate(ctx, p)
	}
	return wrapErr("channel.create", err)
}

func (s *ChannelService) DefaultID(ctx context.Context) (*string, error) {
	exec := s.db.reader()
	var (
		id  string
		err error
	)
	if isPostgres(exec) {
		id, err = pgChannelDefaultID(ctx, exec)
	} else {
		id, err = sqliteQ(exec).ChannelDefaultID(ctx)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.default_id", err)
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
	p := sqlitegen.ChannelCreateDirectParams{ID: id, CreatedAt: at}
	var err error
	if isPostgres(tx) {
		err = pgChannelCreateDirect(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelCreateDirect(ctx, p)
	}
	return wrapErr("channel.create_direct", err)
}

func (s *ChannelService) ClearDefaultInTx(ctx context.Context, tx *db.Tx) error {
	var err error
	if isPostgres(tx) {
		err = pgChannelClearDefault(ctx, tx)
	} else {
		err = sqliteQ(tx).ChannelClearDefault(ctx)
	}
	return wrapErr("channel.clear_default", err)
}

func (s *ChannelService) MakeDefaultInTx(ctx context.Context, tx *db.Tx, id string) error {
	var err error
	if isPostgres(tx) {
		err = pgChannelMakeDefault(ctx, tx, id)
	} else {
		err = sqliteQ(tx).ChannelMakeDefault(ctx, id)
	}
	return wrapErr("channel.make_default", err)
}

func (s *ChannelService) UpdateChannelInTx(ctx context.Context, tx *db.Tx, id string, description, repo *string) error {
	p := sqlitegen.ChannelUpdateMetaParams{
		Description: nullString(description),
		Repo:        nullString(repo),
		ID:          id,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelUpdateMeta(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelUpdateMeta(ctx, p)
	}
	return wrapErr("channel.update", err)
}

func (s *ChannelService) CreateThreadInTx(ctx context.Context, tx *db.Tx, thread NewThread) error {
	p := sqlitegen.ChannelCreateThreadParams{
		ID:         thread.ID,
		RootID:     sql.NullString{String: thread.RootID, Valid: true},
		RootNumber: sql.NullInt64{Int64: thread.RootNumber, Valid: true},
		CreatedAt:  thread.At,
		ParentID:   sql.NullString{String: thread.ParentID, Valid: true},
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelCreateThread(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelCreateThread(ctx, p)
	}
	return wrapErr("channel.create_thread", err)
}

// ChannelWithReadRow combines a ChannelRow with a single participant's optional read_number cursor.
type ChannelWithReadRow struct {
	ChannelRow
	ReadNumber *int64
}

func (s *ChannelService) AllChannels(ctx context.Context) ([]ChannelRow, error) {
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListAll(ctx, exec)
	}
	rows, err := sqliteQ(exec).ChannelListAll(ctx)
	if err != nil {
		return nil, wrapErr("channel.all", err)
	}
	return decodeChannelRows(rows, func(r sqlitegen.Channel) sqlitegen.Channel { return r })
}

// GetChannel returns a single channel by primary key (nil, nil when absent).
func (s *ChannelService) GetChannel(ctx context.Context, id string) (*ChannelRow, error) {
	exec := s.db.reader()
	var (
		row sqlitegen.Channel
		err error
	)
	if isPostgres(exec) {
		row, err = pgChannelGetByID(ctx, exec, id)
	} else {
		row, err = sqliteQ(exec).ChannelGetByID(ctx, id)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.get", err)
	}
	ch, err := decodeChannelRow(row)
	if err != nil {
		return nil, err
	}
	return &ch, nil
}

// AllChannelsWithReadCursor returns all channels left-joined with participant's read_number in one query.
func (s *ChannelService) AllChannelsWithReadCursor(ctx context.Context, participant string) ([]ChannelWithReadRow, error) {
	exec := s.db.reader()
	var rows []sqlitegen.ChannelListAllWithReadCursorRow
	if isPostgres(exec) {
		var err error
		rows, err = pgChannelListAllWithReadCursor(ctx, exec, participant)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		rows, err = sqliteQ(exec).ChannelListAllWithReadCursor(ctx, participant)
		if err != nil {
			return nil, wrapErr("channel.all_with_read", err)
		}
	}
	var out []ChannelWithReadRow
	for _, r := range rows {
		ch, err := decodeChannelRow(sqlitegen.Channel{
			ID:          r.ID,
			Type:        r.Type,
			IsDefault:   r.IsDefault,
			RootID:      r.RootID,
			RootNumber:  r.RootNumber,
			LastNumber:  r.LastNumber,
			ReplyCount:  r.ReplyCount,
			CreatedAt:   r.CreatedAt,
			Name:        r.Name,
			Description: r.Description,
			Repo:        r.Repo,
			ParentID:    r.ParentID,
			Revision:    r.Revision,
			Category:    r.Category,
			Position:    r.Position,
			ArchivedAt:  r.ArchivedAt,
			Notify:      r.Notify,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, ChannelWithReadRow{
			ChannelRow: ch,
			ReadNumber: optInt64Ptr(r.ReadNumber),
		})
	}
	return out, nil
}

func (s *ChannelService) RecentChannels(ctx context.Context, n int64) ([]ChannelRow, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListRecent(ctx, exec, n)
	}
	rows, err := sqliteQ(exec).ChannelListRecent(ctx, n)
	if err != nil {
		return nil, wrapErr("channel.recent", err)
	}
	return decodeChannelRows(rows, func(r sqlitegen.Channel) sqlitegen.Channel { return r })
}

func (s *ChannelService) TouchChannelInTx(ctx context.Context, tx *db.Tx, id string, number int64) error {
	var err error
	if isPostgres(tx) {
		err = pgChannelTouch(ctx, tx, id, number)
	} else {
		err = sqliteQ(tx).ChannelTouch(ctx, sqlitegen.ChannelTouchParams{
			Number: sql.NullInt64{Int64: number, Valid: true},
			ID:     id,
		})
	}
	return wrapErr("channel.touch", err)
}

func (s *ChannelService) BumpRevisionInTx(ctx context.Context, tx *db.Tx, id string) (int64, error) {
	var (
		rev int64
		err error
	)
	if isPostgres(tx) {
		rev, err = pgChannelBumpRevision(ctx, tx, id)
	} else {
		rev, err = sqliteQ(tx).ChannelBumpRevision(ctx, id)
	}
	if db.IsNotFound(err) {
		return 0, errNotFound("channel " + id + " not found")
	}
	if err != nil {
		return 0, wrapErr("channel.bump_revision", err)
	}
	return rev, nil
}

func (s *ChannelService) RenameChannelInTx(ctx context.Context, tx *db.Tx, id string, name *string) error {
	p := sqlitegen.ChannelRenameParams{Name: nullString(name), ID: id}
	var err error
	if isPostgres(tx) {
		err = pgChannelRename(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelRename(ctx, p)
	}
	return wrapErr("channel.rename", err)
}

func (s *ChannelService) SetCategoryInTx(ctx context.Context, tx *db.Tx, id string, category *string) error {
	p := sqlitegen.ChannelSetCategoryParams{Category: nullString(category), ID: id}
	var err error
	if isPostgres(tx) {
		err = pgChannelSetCategory(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelSetCategory(ctx, p)
	}
	return wrapErr("channel.set_category", err)
}

func (s *ChannelService) PlaceChannelInTx(ctx context.Context, tx *db.Tx, id string, position int64) error {
	p := sqlitegen.ChannelSetPositionParams{Position: sql.NullInt64{Int64: position, Valid: true}, ID: id}
	var err error
	if isPostgres(tx) {
		err = pgChannelSetPosition(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelSetPosition(ctx, p)
	}
	return wrapErr("update channel.position", err)
}

func (s *ChannelService) SetArchivedInTx(ctx context.Context, tx *db.Tx, id string, at *int64) error {
	p := sqlitegen.ChannelSetArchivedParams{ArchivedAt: nullInt64(at), ID: id}
	var err error
	if isPostgres(tx) {
		err = pgChannelSetArchived(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelSetArchived(ctx, p)
	}
	return wrapErr("channel.set_archived", err)
}

func (s *ChannelService) SetNotifyInTx(ctx context.Context, tx *db.Tx, id string, notify protocol.Notify) error {
	p := sqlitegen.ChannelSetNotifyParams{Notify: string(notify), ID: id}
	var err error
	if isPostgres(tx) {
		err = pgChannelSetNotify(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelSetNotify(ctx, p)
	}
	return wrapErr("update channel.notify", err)
}

func (s *ChannelService) DeleteChannelInTx(ctx context.Context, tx *db.Tx, id string) error {
	nullID := sql.NullString{String: id, Valid: true}
	if isPostgres(tx) {
		return pgChannelDelete(ctx, tx, id)
	}
	q := sqliteQ(tx)
	if err := q.ChannelDeleteInboxForChannelAndThreads(ctx, nullID); err != nil {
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

func (s *ChannelService) TopicThreadsIn(ctx context.Context, id string) (int64, error) {
	exec := s.db.reader()
	nullID := sql.NullString{String: id, Valid: true}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgChannelCountTopicThreads(ctx, exec, nullID)
	} else {
		n, err = sqliteQ(exec).ChannelCountTopicThreads(ctx, nullID)
	}
	return n, wrapErr("channel.topic_threads_in", err)
}

func (s *ChannelService) UnreadOf(ctx context.Context, participant, channelID string) ([]UnreadRow, error) {
	exec := s.db.reader()
	var rows []sqlitegen.ChannelListUnreadOfRow
	if isPostgres(exec) {
		var err error
		rows, err = pgChannelListUnreadOf(ctx, exec, participant, channelID)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		rows, err = sqliteQ(exec).ChannelListUnreadOf(ctx, sqlitegen.ChannelListUnreadOfParams{
			Participant: participant,
			ChannelID:   channelID,
		})
		if err != nil {
			return nil, wrapErr("channel.unread_of", err)
		}
	}
	var out []UnreadRow
	for _, r := range rows {
		ty, err := parseEnum("channel.type", r.ChannelType, protocol.ParseChannelType)
		if err != nil {
			return nil, err
		}
		out = append(out, UnreadRow{
			Type:             ty,
			RootNumber:       optInt64Ptr(r.RootNumber),
			ChannelName:      r.ChannelName,
			Unread:           r.Unread,
			MentionsYou:      r.MentionsYou != 0,
			LatestSenderName: optStringPtr(r.LatestSenderName),
		})
	}
	return out, nil
}

// --- Participants, mentions, and read cursors ---

func decodeParticipantRow(r sqlitegen.ChannelParticipant) (ParticipantRow, error) {
	kind, err := parseEnum("channel_participant.kind", r.Kind, protocol.ParseActorKind)
	if err != nil {
		return ParticipantRow{}, err
	}
	return ParticipantRow{
		ChannelID:  r.ChannelID,
		ID:         r.ParticipantID,
		Kind:       kind,
		Name:       r.Name,
		AgentID:    optStringPtr(r.AgentID),
		IsHome:     r.IsHome,
		FromNumber: optInt64Ptr(r.FromNumber),
		ReadNumber: r.ReadNumber,
		ReadAt:     optInt64Ptr(r.ReadAt),
		JoinedAt:   r.JoinedAt,
		LeftAt:     optInt64Ptr(r.LeftAt),
	}, nil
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
	var (
		row sqlitegen.ChannelParticipant
		err error
	)
	if isPostgres(exec) {
		row, err = pgChannelGetDirectoryParticipant(ctx, exec, participantID)
	} else {
		row, err = sqliteQ(exec).ChannelGetDirectoryParticipant(ctx, participantID)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.directory_row", err)
	}
	p, err := decodeParticipantRow(row)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func upsertDirectoryAndOptionalRoomOn(ctx context.Context, exec db.Executor, p ParticipantRow) error {
	dirParams := sqlitegen.ChannelUpsertDirectoryParticipantParams{
		ParticipantID: p.ID,
		Kind:          string(p.Kind),
		Name:          p.Name,
		AgentID:       nullString(p.AgentID),
		JoinedAt:      p.JoinedAt,
		LeftAt:        nullInt64(p.LeftAt),
	}
	var err error
	if isPostgres(exec) {
		err = pgChannelUpsertDirectoryParticipant(ctx, exec, dirParams)
	} else {
		err = sqliteQ(exec).ChannelUpsertDirectoryParticipant(ctx, dirParams)
	}
	if err != nil {
		return wrapErr("channel.upsert_participant.dir", err)
	}
	if p.ChannelID != "" {
		roomParams := sqlitegen.ChannelUpsertRoomParticipantParams{
			ChannelID:     p.ChannelID,
			ParticipantID: p.ID,
			Kind:          string(p.Kind),
			Name:          p.Name,
			AgentID:       nullString(p.AgentID),
			IsHome:        p.IsHome,
			FromNumber:    nullInt64(p.FromNumber),
			ReadNumber:    p.ReadNumber,
			ReadAt:        nullInt64(p.ReadAt),
			JoinedAt:      p.JoinedAt,
			LeftAt:        nullInt64(p.LeftAt),
		}
		if isPostgres(exec) {
			err = pgChannelUpsertRoomParticipant(ctx, exec, roomParams)
		} else {
			err = sqliteQ(exec).ChannelUpsertRoomParticipant(ctx, roomParams)
		}
		if err != nil {
			return wrapErr("channel.upsert_participant.room", err)
		}
	}
	return nil
}

func addMemberOn(ctx context.Context, exec db.Executor, channelID, participant string, from int64, isHome bool) error {
	dir, err := directoryParticipantRow(ctx, exec, participant)
	if err != nil {
		return err
	}
	kind, name, agentID, joinedAt := inferParticipantIdentity(participant, dir, 0)
	p := sqlitegen.ChannelAddMemberParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		AgentID:       nullString(agentID),
		IsHome:        isHome,
		FromNumber:    sql.NullInt64{Int64: from, Valid: true},
		JoinedAt:      joinedAt,
	}
	if isPostgres(exec) {
		err = pgChannelAddMember(ctx, exec, p)
	} else {
		err = sqliteQ(exec).ChannelAddMember(ctx, p)
	}
	return wrapErr("channel.upsert_room_participant", err)
}

func setReadCursorOn(ctx context.Context, exec db.Executor, participant, channelID string, upto, at int64) error {
	dir, err := directoryParticipantRow(ctx, exec, participant)
	if err != nil {
		return err
	}
	kind, name, agentID, joinedAt := inferParticipantIdentity(participant, dir, at)
	p := sqlitegen.ChannelSetReadCursorParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		AgentID:       nullString(agentID),
		ReadNumber:    upto,
		ReadAt:        sql.NullInt64{Int64: at, Valid: true},
		JoinedAt:      joinedAt,
	}
	if isPostgres(exec) {
		err = pgChannelSetReadCursor(ctx, exec, p)
	} else {
		err = sqliteQ(exec).ChannelSetReadCursor(ctx, p)
	}
	return wrapErr("channel.upsert_room_participant", err)
}

func (s *ChannelService) UpsertParticipant(ctx context.Context, p ParticipantRow) error {
	return upsertDirectoryAndOptionalRoomOn(ctx, s.db.writer(), p)
}

func (s *ChannelService) UpsertParticipantInTx(ctx context.Context, tx *db.Tx, p ParticipantRow) error {
	return upsertDirectoryAndOptionalRoomOn(ctx, tx, p)
}

func (s *ChannelService) AddParticipant(ctx context.Context, id string, kind protocol.ActorKind, name string, at int64) error {
	exec := s.db.writer()
	p := sqlitegen.ChannelAddParticipantParams{
		ParticipantID: id,
		Kind:          string(kind),
		Name:          name,
		JoinedAt:      at,
	}
	var err error
	if isPostgres(exec) {
		err = pgChannelAddParticipant(ctx, exec, p)
	} else {
		err = sqliteQ(exec).ChannelAddParticipant(ctx, p)
	}
	return wrapErr("channel.add_participant", err)
}

func (s *ChannelService) Participants(ctx context.Context) ([]ParticipantRow, error) {
	exec := s.db.reader()
	var rows []sqlitegen.ChannelParticipant
	if isPostgres(exec) {
		var err error
		rows, err = pgChannelListParticipants(ctx, exec)
		if err != nil {
			return nil, err
		}
	} else {
		var err error
		rows, err = sqliteQ(exec).ChannelListParticipants(ctx)
		if err != nil {
			return nil, wrapErr("channel.participants", err)
		}
	}
	var out []ParticipantRow
	for _, r := range rows {
		p, err := decodeParticipantRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *ChannelService) ParticipantLeftInTx(ctx context.Context, tx *db.Tx, id string, at int64) error {
	p := sqlitegen.ChannelMarkParticipantLeftParams{
		LeftAt:        sql.NullInt64{Int64: at, Valid: true},
		ParticipantID: id,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelMarkParticipantLeft(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelMarkParticipantLeft(ctx, p)
	}
	return wrapErr("channel.participant_left", err)
}

func (s *ChannelService) AddMember(ctx context.Context, channelID, participant string, from int64) error {
	return addMemberOn(ctx, s.db.writer(), channelID, participant, from, false)
}

func (s *ChannelService) AddMemberInTx(ctx context.Context, tx *db.Tx, channelID, participant string, from int64, isHome bool) error {
	return addMemberOn(ctx, tx, channelID, participant, from, isHome)
}

func (s *ChannelService) RemoveMemberInTx(ctx context.Context, tx *db.Tx, channelID, participant string, at int64) error {
	p := sqlitegen.ChannelRemoveMemberParams{
		LeftAt:        sql.NullInt64{Int64: at, Valid: true},
		ParticipantID: participant,
		ChannelID:     channelID,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelRemoveMember(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelRemoveMember(ctx, p)
	}
	return wrapErr("channel.remove_member", err)
}

func (s *ChannelService) RemoveFromAllInTx(ctx context.Context, tx *db.Tx, participant string, at int64) error {
	p := sqlitegen.ChannelRemoveMemberFromAllParams{
		LeftAt:        sql.NullInt64{Int64: at, Valid: true},
		ParticipantID: participant,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelRemoveMemberFromAll(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelRemoveMemberFromAll(ctx, p)
	}
	return wrapErr("channel.remove_from_all", err)
}

func (s *ChannelService) InsertMentionInTx(ctx context.Context, tx *db.Tx, message, target string) error {
	p := sqlitegen.ChannelInsertMentionParams{MessageID: message, TargetID: target}
	var err error
	if isPostgres(tx) {
		err = pgChannelInsertMention(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelInsertMention(ctx, p)
	}
	return wrapErr("channel.insert_mention", err)
}

func (s *ChannelService) DeleteMentionsForMessageInTx(ctx context.Context, tx *db.Tx, message string) error {
	var err error
	if isPostgres(tx) {
		err = pgChannelDeleteMentionsForMessage(ctx, tx, message)
	} else {
		err = sqliteQ(tx).ChannelDeleteMentionsForMessage(ctx, message)
	}
	return wrapErr("channel.delete_mentions", err)
}

func (s *ChannelService) SetReadCursor(ctx context.Context, participant, channelID string, upto, at int64) error {
	return setReadCursorOn(ctx, s.db.writer(), participant, channelID, upto, at)
}

func (s *ChannelService) SetReadCursorInTx(ctx context.Context, tx *db.Tx, participant, channelID string, upto, at int64) error {
	return setReadCursorOn(ctx, tx, participant, channelID, upto, at)
}

func (s *ChannelService) ReadCursor(ctx context.Context, participant, channelID string) (*int64, error) {
	exec := s.db.reader()
	p := sqlitegen.ChannelGetReadCursorParams{ChannelID: channelID, ParticipantID: participant}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgChannelGetReadCursor(ctx, exec, p)
	} else {
		n, err = sqliteQ(exec).ChannelGetReadCursor(ctx, p)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.read_cursor", err)
	}
	return &n, nil
}

func (s *ChannelService) MarkUnreadInTx(ctx context.Context, tx *db.Tx, participant, channelID string, upto, at int64) error {
	dir, err := directoryParticipantRow(ctx, tx, participant)
	if err != nil {
		return err
	}
	kind, name, agentID, joinedAt := inferParticipantIdentity(participant, dir, at)
	p := sqlitegen.ChannelMarkUnreadParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		AgentID:       nullString(agentID),
		ReadNumber:    upto,
		ReadAt:        sql.NullInt64{Int64: at, Valid: true},
		JoinedAt:      joinedAt,
	}
	if isPostgres(tx) {
		err = pgChannelMarkUnread(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelMarkUnread(ctx, p)
	}
	return wrapErr("channel.upsert_room_participant", err)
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

func decodeMsgRows[T any](rows []T, conv func(T) sqlitegen.ChannelMessage) ([]MsgRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]MsgRow, 0, len(rows))
	for _, r := range rows {
		m, err := decodeMsgRow(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

type channelPlacedSQLRow struct {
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

func decodePlacedRows[T any](rows []T, conv func(T) channelPlacedSQLRow) ([]PlacedRow, error) {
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

func (s *ChannelService) InsertMessageInTx(ctx context.Context, tx *db.Tx, msg NewMessage) (int64, error) {
	if isPostgres(tx) {
		if err := pgChannelLockForMessageInsert(ctx, tx, msg.ChannelID); err != nil {
			return 0, err
		}
	}
	hasFile, hasImage := metaAttachmentFlags(msg.Meta)
	p := sqlitegen.ChannelInsertMessageParams{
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
	}
	var (
		num int64
		err error
	)
	if isPostgres(tx) {
		num, err = pgChannelInsertMessage(ctx, tx, p)
	} else {
		num, err = sqliteQ(tx).ChannelInsertMessage(ctx, p)
	}
	if err != nil {
		return 0, wrapErr("channel.insert_message", err)
	}
	return num, nil
}

func (s *ChannelService) MessageBySendKeyInTx(ctx context.Context, tx *db.Tx, sender, key string) (*MsgRow, error) {
	p := sqlitegen.ChannelGetMessageBySendKeyParams{
		SenderID: sender,
		SendKey:  sql.NullString{String: key, Valid: true},
	}
	var (
		row sqlitegen.ChannelMessage
		err error
	)
	if isPostgres(tx) {
		row, err = pgChannelGetMessageBySendKey(ctx, tx, p)
	} else {
		row, err = sqliteQ(tx).ChannelGetMessageBySendKey(ctx, p)
	}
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

func (s *ChannelService) EditMessageInTx(ctx context.Context, tx *db.Tx, id, body string, at, revision int64) error {
	p := sqlitegen.ChannelEditMessageParams{
		Body:     body,
		HasLink:  bodyHasLink(body),
		EditedAt: sql.NullInt64{Int64: at, Valid: true},
		Revision: revision,
		ID:       id,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelEditMessage(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelEditMessage(ctx, p)
	}
	return wrapErr("channel.edit_message", err)
}

func (s *ChannelService) DeleteMessageInTx(ctx context.Context, tx *db.Tx, id string, at, revision int64) error {
	var (
		chID  string
		hasCh bool
		err   error
	)
	if isPostgres(tx) {
		chID, err = pgChannelGetActiveMessageChannelID(ctx, tx, id)
	} else {
		chID, err = sqliteQ(tx).ChannelGetActiveMessageChannelID(ctx, id)
	}
	if err == nil {
		hasCh = true
	} else if !db.IsNotFound(err) {
		return wrapErr("channel.delete_message.lookup", err)
	}

	delParams := sqlitegen.ChannelSoftDeleteMessageParams{
		DeletedAt: sql.NullInt64{Int64: at, Valid: true},
		Revision:  revision,
		ID:        id,
	}
	if isPostgres(tx) {
		err = pgChannelSoftDeleteMessage(ctx, tx, delParams)
	} else {
		err = sqliteQ(tx).ChannelSoftDeleteMessage(ctx, delParams)
	}
	if err != nil {
		return wrapErr("channel.delete_message.update", err)
	}
	if hasCh {
		if isPostgres(tx) {
			err = pgChannelDecrementThreadReplyCount(ctx, tx, chID)
		} else {
			err = sqliteQ(tx).ChannelDecrementThreadReplyCount(ctx, chID)
		}
		if err != nil {
			return wrapErr("channel.delete_message.dec_reply", err)
		}
	}
	return nil
}

func (s *ChannelService) SetReactionsInTx(ctx context.Context, tx *db.Tx, id string, reactions *string, revision int64) error {
	p := sqlitegen.ChannelSetMessageReactionsParams{
		Reactions: nullString(reactions),
		Revision:  revision,
		ID:        id,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelSetMessageReactions(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelSetMessageReactions(ctx, p)
	}
	return wrapErr("channel.set_reactions", err)
}

func (s *ChannelService) SetPinnedInTx(ctx context.Context, tx *db.Tx, id string, at *int64, revision int64) error {
	p := sqlitegen.ChannelSetMessagePinnedParams{
		PinnedAt: nullInt64(at),
		Revision: revision,
		ID:       id,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelSetMessagePinned(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelSetMessagePinned(ctx, p)
	}
	return wrapErr("channel.set_pinned", err)
}

func (s *ChannelService) SetMetaInTx(ctx context.Context, tx *db.Tx, id string, meta *string, revision int64) error {
	hasFile, hasImage := metaAttachmentFlags(meta)
	p := sqlitegen.ChannelSetMessageMetaParams{
		Meta:     nullString(meta),
		HasFile:  hasFile,
		HasImage: hasImage,
		Revision: revision,
		ID:       id,
	}
	var err error
	if isPostgres(tx) {
		err = pgChannelSetMessageMeta(ctx, tx, p)
	} else {
		err = sqliteQ(tx).ChannelSetMessageMeta(ctx, p)
	}
	return wrapErr("channel.set_meta", err)
}

func (s *ChannelService) MessageByID(ctx context.Context, id string) (*MsgRow, error) {
	exec := s.db.reader()
	var (
		row sqlitegen.ChannelMessage
		err error
	)
	if isPostgres(exec) {
		row, err = pgChannelGetMessageByID(ctx, exec, id)
	} else {
		row, err = sqliteQ(exec).ChannelGetMessageByID(ctx, id)
	}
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

func (s *ChannelService) MessageByNumber(ctx context.Context, channelID string, number int64) (*MsgRow, error) {
	exec := s.db.reader()
	p := sqlitegen.ChannelGetMessageByNumberParams{ChannelID: channelID, Number: number}
	var (
		row sqlitegen.ChannelMessage
		err error
	)
	if isPostgres(exec) {
		row, err = pgChannelGetMessageByNumber(ctx, exec, p)
	} else {
		row, err = sqliteQ(exec).ChannelGetMessageByNumber(ctx, p)
	}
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

func (s *ChannelService) UserMentions(ctx context.Context, viewer string) ([]PlacedRow, error) {
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListUserMentions(ctx, exec, viewer)
	}
	rows, err := sqliteQ(exec).ChannelListUserMentions(ctx, viewer)
	if err != nil {
		return nil, wrapErr("channel.user_mentions", err)
	}
	return decodePlacedRows(rows, func(r sqlitegen.ChannelListUserMentionsRow) channelPlacedSQLRow { return channelPlacedSQLRow(r) })
}

func (s *ChannelService) MessagesBefore(ctx context.Context, channelID string, number int64, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListMessagesBefore(ctx, exec, channelID, number, n)
	}
	rows, err := sqliteQ(exec).ChannelListMessagesBefore(ctx, sqlitegen.ChannelListMessagesBeforeParams{
		ChannelID: channelID,
		Number:    number,
		Limit:     int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows, func(r sqlitegen.ChannelMessage) sqlitegen.ChannelMessage { return r })
}

func (s *ChannelService) MessagesAfter(ctx context.Context, channelID string, number int64, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListMessagesAfter(ctx, exec, channelID, number, n)
	}
	rows, err := sqliteQ(exec).ChannelListMessagesAfter(ctx, sqlitegen.ChannelListMessagesAfterParams{
		ChannelID: channelID,
		Number:    number,
		Limit:     int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows, func(r sqlitegen.ChannelMessage) sqlitegen.ChannelMessage { return r })
}

func (s *ChannelService) MessagesChangedAfter(ctx context.Context, channelID string, revision int64, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListMessagesChangedAfter(ctx, exec, channelID, revision, n)
	}
	rows, err := sqliteQ(exec).ChannelListMessagesChangedAfter(ctx, sqlitegen.ChannelListMessagesChangedAfterParams{
		ChannelID: channelID,
		Revision:  revision,
		Limit:     int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.messages_cursor", err)
	}
	return decodeMsgRows(rows, func(r sqlitegen.ChannelMessage) sqlitegen.ChannelMessage { return r })
}

func (s *ChannelService) RecentReports(ctx context.Context, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListRecentReports(ctx, exec, n)
	}
	rows, err := sqliteQ(exec).ChannelListRecentReports(ctx, int64(n))
	if err != nil {
		return nil, wrapErr("channel.recent_reports", err)
	}
	return decodeMsgRows(rows, func(r sqlitegen.ChannelMessage) sqlitegen.ChannelMessage { return r })
}

func (s *ChannelService) ReportsAfter(ctx context.Context, after string, n int) ([]MsgRow, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListReportsAfter(ctx, exec, after, n)
	}
	rows, err := sqliteQ(exec).ChannelListReportsAfter(ctx, sqlitegen.ChannelListReportsAfterParams{
		ID:    after,
		Limit: int64(n),
	})
	if err != nil {
		return nil, wrapErr("channel.reports_after", err)
	}
	return decodeMsgRows(rows, func(r sqlitegen.ChannelMessage) sqlitegen.ChannelMessage { return r })
}

func (s *ChannelService) RecentDuplicate(ctx context.Context, sender, channelID, body string, since int64) (*string, error) {
	exec := s.db.reader()
	p := sqlitegen.ChannelFindRecentDuplicateParams{
		ChannelID: channelID,
		SenderID:  sender,
		Body:      body,
		CreatedAt: since,
	}
	var (
		id  string
		err error
	)
	if isPostgres(exec) {
		id, err = pgChannelFindRecentDuplicate(ctx, exec, p)
	} else {
		id, err = sqliteQ(exec).ChannelFindRecentDuplicate(ctx, p)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.recent_duplicate", err)
	}
	return &id, nil
}

func (s *ChannelService) UserUnread(ctx context.Context, channelID, viewer string, read int64) (int64, error) {
	exec := s.db.reader()
	p := sqlitegen.ChannelCountUserUnreadParams{
		ChannelID: channelID,
		Number:    read,
		SenderID:  viewer,
	}
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgChannelCountUserUnread(ctx, exec, p)
	} else {
		n, err = sqliteQ(exec).ChannelCountUserUnread(ctx, p)
	}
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
		if isPostgres(exec) {
			if err := pgChannelListUserUnreadBatch(ctx, exec, viewer, chunk, out); err != nil {
				return nil, err
			}
		} else {
			rows, err := sqliteQ(exec).ChannelListUserUnreadBatch(ctx, sqlitegen.ChannelListUserUnreadBatchParams{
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
		if isPostgres(exec) {
			return nil, pgChannelListMessageBodiesByIDs(ctx, exec, chunk, out)
		}
		rows, err := sqliteQ(exec).ChannelListMessageBodiesByIDs(ctx, chunk)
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

func (s *ChannelService) MessagesByChannelNumbers(ctx context.Context, pairs []ChannelNumberKey) (map[string]MsgRow, error) {
	out := make(map[string]MsgRow, len(pairs))
	if len(pairs) == 0 {
		return out, nil
	}
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListMessagesByChannelNumbers(ctx, exec, pairs, out)
	}
	q := sqliteQ(exec)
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

func (s *ChannelService) CallersOf(ctx context.Context, speaker, channelID, before string, n int64) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	p := sqlitegen.ChannelListCallersOfParams{
		Speaker:   speaker,
		ChannelID: channelID,
		BeforeID:  before,
		LimitN:    n,
	}
	var (
		out []string
		err error
	)
	if isPostgres(exec) {
		out, err = pgChannelListCallersOf(ctx, exec, p)
	} else {
		out, err = sqliteQ(exec).ChannelListCallersOf(ctx, p)
	}
	return out, wrapErr("channel.callers_of", err)
}

func (s *ChannelService) UnseenIn(ctx context.Context, channelID, participant string) ([]string, error) {
	exec := s.db.reader()
	p := sqlitegen.ChannelListUnseenInParams{ChannelID: channelID, Participant: participant}
	var (
		out []string
		err error
	)
	if isPostgres(exec) {
		out, err = pgChannelListUnseenIn(ctx, exec, p)
	} else {
		out, err = sqliteQ(exec).ChannelListUnseenIn(ctx, p)
	}
	return out, wrapErr("channel.unseen_in", err)
}

func (s *ChannelService) NoticeSinceUser(ctx context.Context, channelID, code string) (int64, error) {
	exec := s.db.reader()
	var (
		count int64
		err   error
	)
	if isPostgres(exec) {
		count, err = pgChannelCountNoticeSinceUser(ctx, exec, channelID, code)
	} else {
		count, err = sqliteQ(exec).ChannelCountNoticeSinceUser(ctx, sqlitegen.ChannelCountNoticeSinceUserParams{
			ChannelID: channelID,
			Code:      sql.NullString{String: code, Valid: true},
		})
	}
	if err != nil {
		return 0, wrapErr("channel.notice_since_user", err)
	}
	return count, nil
}

func (s *ChannelService) PinnedIn(ctx context.Context, channelID string) ([]MsgRow, error) {
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgChannelListPinnedIn(ctx, exec, channelID)
	}
	rows, err := sqliteQ(exec).ChannelListPinnedIn(ctx, channelID)
	if err != nil {
		return nil, wrapErr("channel.pinned_in", err)
	}
	return decodeMsgRows(rows, func(r sqlitegen.ChannelMessage) sqlitegen.ChannelMessage { return r })
}

func (s *ChannelService) SearchMessages(ctx context.Context, q SearchParams) ([]PlacedRow, error) {
	if q.N <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	senderLower := strings.ToLower(q.Sender)
	textLower := strings.ToLower(q.Text)

	if isPostgres(exec) {
		return pgChannelSearchMessagesLike(ctx, exec, q, senderLower, textLower)
	}

	if q.Text != "" {
		if phrase, useFTS := fts5TrigramPhrase(q.Text); useFTS {
			rows, err := sqliteQ(exec).ChannelSearchMessagesFTS(ctx, sqlitegen.ChannelSearchMessagesFTSParams{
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
			return decodePlacedRows(rows, func(r sqlitegen.ChannelSearchMessagesFTSRow) channelPlacedSQLRow { return channelPlacedSQLRow(r) })
		}
	}

	rows, err := sqliteQ(exec).ChannelSearchMessagesLike(ctx, sqlitegen.ChannelSearchMessagesLikeParams{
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
	return decodePlacedRows(rows, func(r sqlitegen.ChannelSearchMessagesLikeRow) channelPlacedSQLRow { return channelPlacedSQLRow(r) })
}

func (s *ChannelService) NotificationReceipt(ctx context.Context, id, viewer string) (*MessageReceipt, error) {
	exec := s.db.reader()
	p := sqlitegen.ChannelGetNotificationReceiptParams{Viewer: viewer, MessageID: id}
	var (
		row sqlitegen.ChannelGetNotificationReceiptRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgChannelGetNotificationReceipt(ctx, exec, p)
	} else {
		row, err = sqliteQ(exec).ChannelGetNotificationReceipt(ctx, p)
	}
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

func (s *ChannelService) MessageLocations(ctx context.Context, ids []string) (map[string]MessageLocation, error) {
	out := make(map[string]MessageLocation)
	if len(ids) == 0 {
		return out, nil
	}
	exec := s.db.reader()
	_, err := queryChunked(ids, func(chunk []string) ([]struct{}, error) {
		if isPostgres(exec) {
			return nil, pgChannelListMessageLocations(ctx, exec, chunk, out)
		}
		rows, err := sqliteQ(exec).ChannelListMessageLocations(ctx, chunk)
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
