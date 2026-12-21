package store

import (
	"cmp"
	"context"
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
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

// ChannelRepo provides SQLite persistence for channels, threads, direct messages,
// unified room participants/cursors, messages, mentions, and deliveries.
type ChannelRepo struct {
	db *Database
}

func newChannelRepo(d *Database) *ChannelRepo {
	return &ChannelRepo{db: d}
}

// WriteTx executes fn inside a tracked write transaction on the shared database pool.
func (s *ChannelRepo) WriteTx(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *db.Tx) error) error {
	return s.db.WriteTx(ctx, mask, stamps, fn)
}

func channelBoolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// --- Channel rooms, threads, direct messages ---

func decodeChannelRow(r sqlitegen.ChannelGetByIDRow) (ChannelRow, error) {
	ty, err := parseEnum("channel.type", r.Type, protocol.ParseChannelType)
	if err != nil {
		return ChannelRow{}, err
	}
	notify, err := parseEnum("channel.notify", r.Notify, protocol.ParseNotify)
	if err != nil {
		return ChannelRow{}, err
	}
	return ChannelRow{
		ID:                r.ID,
		Type:              ty,
		IsDefault:         r.IsDefault,
		RootID:            optStringPtr(r.RootID),
		RootNumber:        optInt64Ptr(r.RootNumber),
		LastNumber:        optInt64Ptr(r.LastNumber),
		ReplyCount:        r.ReplyCount,
		CreatedAt:         r.CreatedAt,
		Name:              optStringPtr(r.Name),
		Description:       optStringPtr(r.Description),
		Repo:              optStringPtr(r.Repo),
		ParentID:          optStringPtr(r.ParentID),
		Revision:          r.Revision,
		Category:          optStringPtr(r.Category),
		Position:          optInt64Ptr(r.Position),
		ArchivedAt:        optInt64Ptr(r.ArchivedAt),
		Notify:            notify,
		Orchestrator:      optStringPtr(r.Orchestrator),
		ResidentSessionID: optStringPtr(r.ResidentSessionID),
	}, nil
}

func createChannelOn(ctx context.Context, exec db.Executor, ch NewChannel) error {
	if err := sqliteQ(exec).ChannelCreate(ctx, sqlitegen.ChannelCreateParams{
		ID:          ch.ID,
		IsDefault:   ch.IsDefault,
		CreatedAt:   ch.At,
		Name:        sql.NullString{String: ch.Name, Valid: true},
		Description: nullString(ch.Description),
		Repo:        nullString(ch.Repo),
	}); err != nil {
		return wrapErr("channel.create", err)
	}
	if ch.Orchestrator != nil && strings.TrimSpace(*ch.Orchestrator) != "" {
		if err := sqliteQ(exec).ChannelUpsertAgentBinding(ctx, sqlitegen.ChannelUpsertAgentBindingParams{
			ChannelID:         ch.ID,
			AgentID:           strings.TrimSpace(*ch.Orchestrator),
			ResidentSessionID: sql.NullString{},
			UpdatedAt:         ch.At,
		}); err != nil {
			return wrapErr("channel.upsert_agent_binding", err)
		}
	}
	return nil
}

func (s *ChannelRepo) DefaultID(ctx context.Context) (*string, error) {
	id, err := sqliteQ(s.db.reader()).ChannelDefaultID(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.default_id", err)
	}
	return &id, nil
}

func (s *ChannelRepo) CreateChannel(ctx context.Context, ch NewChannel) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *db.Tx) error {
		return createChannelOn(ctx, tx, ch)
	})
}

func (s *ChannelRepo) CreateChannelInTx(ctx context.Context, tx *db.Tx, ch NewChannel) error {
	if err := createChannelOn(ctx, tx, ch); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) CreateDirectInTx(ctx context.Context, tx *db.Tx, id string, at int64) error {
	if err := sqliteQ(tx).ChannelCreateDirect(ctx, sqlitegen.ChannelCreateDirectParams{ID: id, CreatedAt: at}); err != nil {
		return wrapErr("channel.create_direct", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) ClearDefaultInTx(ctx context.Context, tx *db.Tx) error {
	return wrapErr("channel.clear_default", sqliteQ(tx).ChannelClearDefault(ctx))
}

func (s *ChannelRepo) MakeDefaultInTx(ctx context.Context, tx *db.Tx, id string) error {
	return wrapErr("channel.make_default", sqliteQ(tx).ChannelMakeDefault(ctx, id))
}

func (s *ChannelRepo) UpdateChannelInTx(ctx context.Context, tx *db.Tx, id string, description, repo, orchestrator *string, at int64) error {
	if err := sqliteQ(tx).ChannelUpdateMeta(ctx, sqlitegen.ChannelUpdateMetaParams{
		Description: nullString(description),
		Repo:        nullString(repo),
		ID:          id,
	}); err != nil {
		return wrapErr("channel.update", err)
	}
	if orchestrator == nil || strings.TrimSpace(*orchestrator) == "" {
		if err := sqliteQ(tx).ChannelDeleteAgentBinding(ctx, id); err != nil {
			return wrapErr("channel.delete_agent_binding", err)
		}
		s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
		return nil
	}
	if err := sqliteQ(tx).ChannelUpsertAgentBinding(ctx, sqlitegen.ChannelUpsertAgentBindingParams{
		ChannelID:         id,
		AgentID:           strings.TrimSpace(*orchestrator),
		ResidentSessionID: sql.NullString{},
		UpdatedAt:         at,
	}); err != nil {
		return wrapErr("channel.upsert_agent_binding", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetResidentSession(ctx context.Context, id string, sessionID *string, at int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return s.SetResidentSessionInTx(ctx, tx, id, sessionID, at)
	})
}

func (s *ChannelRepo) UpsertResidentSession(ctx context.Context, channelID, agentID, sessionID string, at int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).ChannelUpsertAgentBinding(ctx, sqlitegen.ChannelUpsertAgentBindingParams{
			ChannelID:         channelID,
			AgentID:           strings.TrimSpace(agentID),
			ResidentSessionID: sql.NullString{String: strings.TrimSpace(sessionID), Valid: strings.TrimSpace(sessionID) != ""},
			UpdatedAt:         at,
		})
		return wrapErr("channel.upsert_resident_session", err)
	})
}

func (s *ChannelRepo) SetResidentSessionInTx(ctx context.Context, tx *db.Tx, id string, sessionID *string, at int64) error {
	err := sqliteQ(tx).ChannelSetResidentSession(ctx, sqlitegen.ChannelSetResidentSessionParams{
		ResidentSessionID: nullString(sessionID),
		UpdatedAt:         at,
		ChannelID:         id,
	})
	return wrapErr("channel.set_resident_session", err)
}

func (s *ChannelRepo) CreateThreadInTx(ctx context.Context, tx *db.Tx, thread NewThread) error {
	if err := sqliteQ(tx).ChannelCreateThread(ctx, sqlitegen.ChannelCreateThreadParams{
		ID:         thread.ID,
		RootID:     sql.NullString{String: thread.RootID, Valid: true},
		RootNumber: sql.NullInt64{Int64: thread.RootNumber, Valid: true},
		CreatedAt:  thread.At,
		ParentID:   sql.NullString{String: thread.ParentID, Valid: true},
	}); err != nil {
		return wrapErr("channel.create_thread", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

// ChannelWithReadRow includes a participant's read cursor and the latest undeleted message preview.
type ChannelWithReadRow struct {
	ChannelRow
	ReadNumber *int64
	Last       *protocol.ChannelLast
}

func (s *ChannelRepo) AllChannels(ctx context.Context) ([]ChannelRow, error) {
	rows, err := sqliteQ(s.db.reader()).ChannelListAll(ctx)
	if err != nil {
		return nil, wrapErr("channel.all", err)
	}
	out := make([]ChannelRow, 0, len(rows))
	for _, r := range rows {
		ch, err := decodeChannelRow(sqlitegen.ChannelGetByIDRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, nil
}

// GetChannel returns a single channel by primary key (nil, nil when absent).
func (s *ChannelRepo) GetChannel(ctx context.Context, id string) (*ChannelRow, error) {
	row, err := sqliteQ(s.db.reader()).ChannelGetByID(ctx, id)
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
func (s *ChannelRepo) AllChannelsWithReadCursor(ctx context.Context, participant string) ([]ChannelWithReadRow, error) {
	rows, err := sqliteQ(s.db.reader()).ChannelListAllWithReadCursor(ctx, participant)
	if err != nil {
		return nil, wrapErr("channel.all_with_read", err)
	}
	var out []ChannelWithReadRow
	for _, r := range rows {
		ch, err := decodeChannelRow(sqlitegen.ChannelGetByIDRow{
			ID:                r.ID,
			Type:              r.Type,
			IsDefault:         r.IsDefault,
			RootID:            r.RootID,
			RootNumber:        r.RootNumber,
			LastNumber:        r.LastNumber,
			ReplyCount:        r.ReplyCount,
			CreatedAt:         r.CreatedAt,
			Name:              r.Name,
			Description:       r.Description,
			Repo:              r.Repo,
			ParentID:          r.ParentID,
			Revision:          r.Revision,
			Category:          r.Category,
			Position:          r.Position,
			ArchivedAt:        r.ArchivedAt,
			Notify:            r.Notify,
			Orchestrator:      r.Orchestrator,
			ResidentSessionID: r.ResidentSessionID,
		})
		if err != nil {
			return nil, err
		}
		row := ChannelWithReadRow{ChannelRow: ch, ReadNumber: optInt64Ptr(r.ReadNumber)}
		if r.LastAt.Valid {
			row.Last = &protocol.ChannelLast{
				From: r.LastSenderID.String,
				Name: cmp.Or(r.LastSenderName.String, r.LastSenderID.String),
				Text: r.LastText,
				At:   r.LastAt.Int64,
			}
		}
		out = append(out, row)
	}
	return out, nil
}

func (s *ChannelRepo) RecentChannels(ctx context.Context, n int64) ([]ChannelRow, error) {
	if n <= 0 {
		return nil, nil
	}
	rows, err := sqliteQ(s.db.reader()).ChannelListRecent(ctx, n)
	if err != nil {
		return nil, wrapErr("channel.recent", err)
	}
	out := make([]ChannelRow, 0, len(rows))
	for _, r := range rows {
		ch, err := decodeChannelRow(sqlitegen.ChannelGetByIDRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, nil
}

func (s *ChannelRepo) TouchChannelInTx(ctx context.Context, tx *db.Tx, id string, number int64) error {
	err := sqliteQ(tx).ChannelTouch(ctx, sqlitegen.ChannelTouchParams{
		Number: sql.NullInt64{Int64: number, Valid: true},
		ID:     id,
	})
	return wrapErr("channel.touch", err)
}

func (s *ChannelRepo) BumpRevisionInTx(ctx context.Context, tx *db.Tx, id string) (int64, error) {
	rev, err := sqliteQ(tx).ChannelBumpRevision(ctx, id)
	if db.IsNotFound(err) {
		return 0, errNotFound("channel " + id + " not found")
	}
	if err != nil {
		return 0, wrapErr("channel.bump_revision", err)
	}
	return rev, nil
}

func (s *ChannelRepo) RenameChannelInTx(ctx context.Context, tx *db.Tx, id string, name *string) error {
	if err := sqliteQ(tx).ChannelRename(ctx, sqlitegen.ChannelRenameParams{Name: nullString(name), ID: id}); err != nil {
		return wrapErr("channel.rename", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetCategoryInTx(ctx context.Context, tx *db.Tx, id string, category *string) error {
	if err := sqliteQ(tx).ChannelSetCategory(ctx, sqlitegen.ChannelSetCategoryParams{Category: nullString(category), ID: id}); err != nil {
		return wrapErr("channel.set_category", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) PlaceChannelInTx(ctx context.Context, tx *db.Tx, id string, position int64) error {
	if err := sqliteQ(tx).ChannelSetPosition(ctx, sqlitegen.ChannelSetPositionParams{
		Position: sql.NullInt64{Int64: position, Valid: true},
		ID:       id,
	}); err != nil {
		return wrapErr("update channel.position", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetArchivedInTx(ctx context.Context, tx *db.Tx, id string, at *int64) error {
	if err := sqliteQ(tx).ChannelSetArchived(ctx, sqlitegen.ChannelSetArchivedParams{ArchivedAt: nullInt64(at), ID: id}); err != nil {
		return wrapErr("channel.set_archived", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetNotifyInTx(ctx context.Context, tx *db.Tx, id string, notify protocol.Notify) error {
	if err := sqliteQ(tx).ChannelSetNotify(ctx, sqlitegen.ChannelSetNotifyParams{Notify: string(notify), ID: id}); err != nil {
		return wrapErr("update channel.notify", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) DeleteChannelInTx(ctx context.Context, tx *db.Tx, id string) error {
	nullID := sql.NullString{String: id, Valid: true}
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
	if err := q.ChannelDeleteNonDefault(ctx, id); err != nil {
		return wrapErr("channel.delete.channel", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) TopicThreadsIn(ctx context.Context, id string) (int64, error) {
	n, err := sqliteQ(s.db.reader()).ChannelCountTopicThreads(ctx, sql.NullString{String: id, Valid: true})
	return n, wrapErr("channel.topic_threads_in", err)
}

func (s *ChannelRepo) UnreadOf(ctx context.Context, participant, channelID string) ([]UnreadRow, error) {
	rows, err := sqliteQ(s.db.reader()).ChannelListUnreadOf(ctx, sqlitegen.ChannelListUnreadOfParams{
		Participant: participant,
		ChannelID:   channelID,
	})
	if err != nil {
		return nil, wrapErr("channel.unread_of", err)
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
	row, err := sqliteQ(exec).ChannelGetDirectoryParticipant(ctx, participantID)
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
	q := sqliteQ(exec)
	if err := q.ChannelUpsertDirectoryParticipant(ctx, sqlitegen.ChannelUpsertDirectoryParticipantParams{
		ParticipantID: p.ID,
		Kind:          string(p.Kind),
		Name:          p.Name,
		AgentID:       nullString(p.AgentID),
		JoinedAt:      p.JoinedAt,
		LeftAt:        nullInt64(p.LeftAt),
	}); err != nil {
		return wrapErr("channel.upsert_participant.dir", err)
	}
	if p.ChannelID != "" {
		if err := q.ChannelUpsertRoomParticipant(ctx, sqlitegen.ChannelUpsertRoomParticipantParams{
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
		}); err != nil {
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
	err = sqliteQ(exec).ChannelAddMember(ctx, sqlitegen.ChannelAddMemberParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		AgentID:       nullString(agentID),
		IsHome:        isHome,
		FromNumber:    sql.NullInt64{Int64: from, Valid: true},
		JoinedAt:      joinedAt,
	})
	return wrapErr("channel.upsert_room_participant", err)
}

func setReadCursorOn(ctx context.Context, exec db.Executor, participant, channelID string, upto, at int64) error {
	dir, err := directoryParticipantRow(ctx, exec, participant)
	if err != nil {
		return err
	}
	kind, name, agentID, joinedAt := inferParticipantIdentity(participant, dir, at)
	err = sqliteQ(exec).ChannelSetReadCursor(ctx, sqlitegen.ChannelSetReadCursorParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		AgentID:       nullString(agentID),
		ReadNumber:    upto,
		ReadAt:        sql.NullInt64{Int64: at, Valid: true},
		JoinedAt:      joinedAt,
	})
	return wrapErr("channel.upsert_room_participant", err)
}

func (s *ChannelRepo) UpsertParticipant(ctx context.Context, p ParticipantRow) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *db.Tx) error {
		return upsertDirectoryAndOptionalRoomOn(ctx, tx, p)
	})
}

func (s *ChannelRepo) UpsertParticipantInTx(ctx context.Context, tx *db.Tx, p ParticipantRow) error {
	return upsertDirectoryAndOptionalRoomOn(ctx, tx, p)
}

func (s *ChannelRepo) AddParticipant(ctx context.Context, id string, kind protocol.ActorKind, name string, at int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).ChannelAddParticipant(ctx, sqlitegen.ChannelAddParticipantParams{
			ParticipantID: id,
			Kind:          string(kind),
			Name:          name,
			JoinedAt:      at,
		})
		return wrapErr("channel.add_participant", err)
	})
}

func (s *ChannelRepo) Participants(ctx context.Context) ([]ParticipantRow, error) {
	rows, err := sqliteQ(s.db.reader()).ChannelListParticipants(ctx)
	if err != nil {
		return nil, wrapErr("channel.participants", err)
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

func (s *ChannelRepo) ParticipantLeftInTx(ctx context.Context, tx *db.Tx, id string, at int64) error {
	err := sqliteQ(tx).ChannelMarkParticipantLeft(ctx, sqlitegen.ChannelMarkParticipantLeftParams{
		LeftAt:        sql.NullInt64{Int64: at, Valid: true},
		ParticipantID: id,
	})
	return wrapErr("channel.participant_left", err)
}

func (s *ChannelRepo) AddMember(ctx context.Context, channelID, participant string, from int64) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *db.Tx) error {
		return addMemberOn(ctx, tx, channelID, participant, from, false)
	})
}

func (s *ChannelRepo) AddMemberInTx(ctx context.Context, tx *db.Tx, channelID, participant string, from int64, isHome bool) error {
	return addMemberOn(ctx, tx, channelID, participant, from, isHome)
}

func (s *ChannelRepo) RemoveMemberInTx(ctx context.Context, tx *db.Tx, channelID, participant string, at int64) error {
	err := sqliteQ(tx).ChannelRemoveMember(ctx, sqlitegen.ChannelRemoveMemberParams{
		LeftAt:        sql.NullInt64{Int64: at, Valid: true},
		ParticipantID: participant,
		ChannelID:     channelID,
	})
	return wrapErr("channel.remove_member", err)
}

func (s *ChannelRepo) RemoveFromAllInTx(ctx context.Context, tx *db.Tx, participant string, at int64) error {
	err := sqliteQ(tx).ChannelRemoveMemberFromAll(ctx, sqlitegen.ChannelRemoveMemberFromAllParams{
		LeftAt:        sql.NullInt64{Int64: at, Valid: true},
		ParticipantID: participant,
	})
	return wrapErr("channel.remove_from_all", err)
}

func (s *ChannelRepo) InsertMentionInTx(ctx context.Context, tx *db.Tx, message, target string) error {
	err := sqliteQ(tx).ChannelInsertMention(ctx, sqlitegen.ChannelInsertMentionParams{
		MessageID: message, TargetID: target,
	})
	return wrapErr("channel.insert_mention", err)
}

func (s *ChannelRepo) DeleteMentionsForMessageInTx(ctx context.Context, tx *db.Tx, message string) error {
	return wrapErr("channel.delete_mentions", sqliteQ(tx).ChannelDeleteMentionsForMessage(ctx, message))
}

func (s *ChannelRepo) SetReadCursor(ctx context.Context, participant, channelID string, upto, at int64) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *db.Tx) error {
		return setReadCursorOn(ctx, tx, participant, channelID, upto, at)
	})
}

func (s *ChannelRepo) SetReadCursorInTx(ctx context.Context, tx *db.Tx, participant, channelID string, upto, at int64) error {
	return setReadCursorOn(ctx, tx, participant, channelID, upto, at)
}

func (s *ChannelRepo) ReadCursor(ctx context.Context, participant, channelID string) (*int64, error) {
	n, err := sqliteQ(s.db.reader()).ChannelGetReadCursor(ctx, sqlitegen.ChannelGetReadCursorParams{
		ChannelID: channelID, ParticipantID: participant,
	})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.read_cursor", err)
	}
	return &n, nil
}

func (s *ChannelRepo) MarkUnreadInTx(ctx context.Context, tx *db.Tx, participant, channelID string, upto, at int64) error {
	dir, err := directoryParticipantRow(ctx, tx, participant)
	if err != nil {
		return err
	}
	kind, name, agentID, joinedAt := inferParticipantIdentity(participant, dir, at)
	err = sqliteQ(tx).ChannelMarkUnread(ctx, sqlitegen.ChannelMarkUnreadParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		AgentID:       nullString(agentID),
		ReadNumber:    upto,
		ReadAt:        sql.NullInt64{Int64: at, Valid: true},
		JoinedAt:      joinedAt,
	})
	return wrapErr("channel.upsert_room_participant", err)
}
