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

func newChannelRepo(d *Database) *ChannelRepo {
	return &ChannelRepo{db: d}
}

// WriteTx executes fn inside a tracked write transaction on the shared database pool.
func (s *ChannelRepo) WriteTx(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *Tx) error) error {
	return s.db.WriteTx(ctx, mask, stamps, fn)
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
	vis := protocol.ChannelVisibilityPublic
	if r.Visibility == string(protocol.ChannelVisibilityPrivate) {
		vis = protocol.ChannelVisibilityPrivate
	}
	var pm *protocol.SessionPermissionMode
	if r.PermissionMode.Valid && r.PermissionMode.String != "" {
		v, pErr := parseEnum("channel.permission_mode", r.PermissionMode.String, protocol.ParseSessionPermissionMode)
		if pErr != nil {
			return ChannelRow{}, pErr
		}
		pm = &v
	}
	return ChannelRow{
		ID:             r.ID,
		Type:           ty,
		IsDefault:      r.IsDefault,
		RootID:         optStringPtr(r.RootID),
		RootNumber:     optInt64Ptr(r.RootNumber),
		LastNumber:     optInt64Ptr(r.LastNumber),
		ReplyCount:     r.ReplyCount,
		CreatedAt:      r.CreatedAt,
		Name:           optStringPtr(r.Name),
		Description:    optStringPtr(r.Description),
		Repo:           optStringPtr(r.Repo),
		ParentID:       optStringPtr(r.ParentID),
		Revision:       r.Revision,
		Category:       optStringPtr(r.Category),
		Position:       optInt64Ptr(r.Position),
		ArchivedAt:     optInt64Ptr(r.ArchivedAt),
		Notify:         notify,
		Visibility:     vis,
		MachineID:      optStringPtr(r.MachineID),
		PermissionMode: pm,
		IssueID:        optStringPtr(r.IssueID),
	}, nil
}

func createChannelOn(ctx context.Context, exec db.Executor, ch NewChannel) error {
	vis := string(ch.Visibility)
	if vis == "" {
		vis = string(protocol.ChannelVisibilityPublic)
	}
	if err := sqliteQ(exec).ChannelCreate(ctx, sqlitegen.ChannelCreateParams{
		ID:          ch.ID,
		IsDefault:   ch.IsDefault,
		CreatedAt:   ch.At,
		Name:        sql.NullString{String: ch.Name, Valid: true},
		Description: nullString(ch.Description),
		Repo:        nullString(ch.Repo),
		Visibility:  vis,
	}); err != nil {
		return wrapErr("channel.create", err)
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
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		return createChannelOn(ctx, tx.raw, ch)
	})
}

func (s *ChannelRepo) CreateChannelInTx(ctx context.Context, tx *Tx, ch NewChannel) error {
	if err := createChannelOn(ctx, tx.raw, ch); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) CreateDirectInTx(ctx context.Context, tx *Tx, id string, at int64) error {
	if err := sqliteQ(tx.raw).ChannelCreateDirect(ctx, sqlitegen.ChannelCreateDirectParams{ID: id, CreatedAt: at}); err != nil {
		return wrapErr("channel.create_direct", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) UpdateChannelInTx(ctx context.Context, tx *Tx, id string, description, repo *string) error {
	if err := sqliteQ(tx.raw).ChannelUpdateMeta(ctx, sqlitegen.ChannelUpdateMetaParams{
		Description: nullString(description),
		Repo:        nullString(repo),
		ID:          id,
	}); err != nil {
		return wrapErr("channel.update", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) CreateThreadInTx(ctx context.Context, tx *Tx, thread NewThread) error {
	if err := sqliteQ(tx.raw).ChannelCreateThread(ctx, sqlitegen.ChannelCreateThreadParams{
		ID:         thread.ID,
		RootID:     sql.NullString{String: thread.RootID, Valid: true},
		RootNumber: sql.NullInt64{Int64: thread.RootNumber, Valid: true},
		CreatedAt:  thread.At,
		ParentID:   sql.NullString{String: thread.ParentID, Valid: true},
		IssueID:    nullString(thread.IssueID),
	}); err != nil {
		return wrapErr("channel.create_thread", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) AllChannels(ctx context.Context) ([]ChannelRow, error) {
	rows, err := sqliteQ(s.db.reader()).ChannelListAll(ctx)
	if err != nil {
		return nil, wrapErr("channel.all", err)
	}
	out := make([]ChannelRow, 0, len(rows))
	for _, r := range rows {
		ch, err := decodeChannelRow(r)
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

// FindByIssueID returns the channel bound to issueID via channel.issue_id (nil, nil when absent).
func (s *ChannelRepo) FindByIssueID(ctx context.Context, issueID string) (*ChannelRow, error) {
	row, err := sqliteQ(s.db.reader()).ChannelGetByIssueID(ctx, sql.NullString{String: issueID, Valid: true})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("channel.find_by_issue", err)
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
		ch, err := decodeChannelRow(sqlitegen.Channel{
			ID:             r.ID,
			Type:           r.Type,
			IsDefault:      r.IsDefault,
			RootID:         r.RootID,
			RootNumber:     r.RootNumber,
			LastNumber:     r.LastNumber,
			ReplyCount:     r.ReplyCount,
			CreatedAt:      r.CreatedAt,
			Name:           r.Name,
			Description:    r.Description,
			Repo:           r.Repo,
			ParentID:       r.ParentID,
			Revision:       r.Revision,
			Category:       r.Category,
			Position:       r.Position,
			ArchivedAt:     r.ArchivedAt,
			Notify:         r.Notify,
			Visibility:     r.Visibility,
			MachineID:      r.MachineID,
			PermissionMode: r.PermissionMode,
			IssueID:        r.IssueID,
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

func (s *ChannelRepo) TouchChannelInTx(ctx context.Context, tx *Tx, id string, number int64) error {
	err := sqliteQ(tx.raw).ChannelTouch(ctx, sqlitegen.ChannelTouchParams{
		Number: sql.NullInt64{Int64: number, Valid: true},
		ID:     id,
	})
	return wrapErr("channel.touch", err)
}

func (s *ChannelRepo) BumpRevisionInTx(ctx context.Context, tx *Tx, id string) (int64, error) {
	rev, err := sqliteQ(tx.raw).ChannelBumpRevision(ctx, id)
	if db.IsNotFound(err) {
		return 0, errNotFound("channel " + id + " not found")
	}
	if err != nil {
		return 0, wrapErr("channel.bump_revision", err)
	}
	return rev, nil
}

func (s *ChannelRepo) RenameChannelInTx(ctx context.Context, tx *Tx, id string, name *string) error {
	if err := sqliteQ(tx.raw).ChannelRename(ctx, sqlitegen.ChannelRenameParams{Name: nullString(name), ID: id}); err != nil {
		return wrapErr("channel.rename", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetCategoryInTx(ctx context.Context, tx *Tx, id string, category *string) error {
	if err := sqliteQ(tx.raw).ChannelSetCategory(ctx, sqlitegen.ChannelSetCategoryParams{Category: nullString(category), ID: id}); err != nil {
		return wrapErr("channel.set_category", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) PlaceChannelInTx(ctx context.Context, tx *Tx, id string, position int64) error {
	if err := sqliteQ(tx.raw).ChannelSetPosition(ctx, sqlitegen.ChannelSetPositionParams{
		Position: sql.NullInt64{Int64: position, Valid: true},
		ID:       id,
	}); err != nil {
		return wrapErr("update channel.position", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetArchivedInTx(ctx context.Context, tx *Tx, id string, at *int64) error {
	if err := sqliteQ(tx.raw).ChannelSetArchived(ctx, sqlitegen.ChannelSetArchivedParams{ArchivedAt: nullInt64(at), ID: id}); err != nil {
		return wrapErr("channel.set_archived", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetNotifyInTx(ctx context.Context, tx *Tx, id string, notify protocol.Notify) error {
	if err := sqliteQ(tx.raw).ChannelSetNotify(ctx, sqlitegen.ChannelSetNotifyParams{Notify: string(notify), ID: id}); err != nil {
		return wrapErr("update channel.notify", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetVisibilityInTx(ctx context.Context, tx *Tx, id string, vis protocol.ChannelVisibility) error {
	if err := sqliteQ(tx.raw).ChannelSetVisibility(ctx, sqlitegen.ChannelSetVisibilityParams{Visibility: string(vis), ID: id}); err != nil {
		return wrapErr("channel.set_visibility", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetMachineInTx(ctx context.Context, tx *Tx, id string, machineID *string) error {
	if err := sqliteQ(tx.raw).ChannelSetMachine(ctx, sqlitegen.ChannelSetMachineParams{MachineID: nullString(machineID), ID: id}); err != nil {
		return wrapErr("channel.set_machine", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) SetMachine(ctx context.Context, id string, machineID *string, bumpStamp bool) error {
	var stamps []protocol.DomainStampKind
	if bumpStamp {
		stamps = []protocol.DomainStampKind{protocol.StampChannels}
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, stamps, func(tx *Tx) error {
		return wrapErr("channel.set_machine", sqliteQ(tx.raw).ChannelSetMachine(ctx, sqlitegen.ChannelSetMachineParams{
			MachineID: nullString(machineID),
			ID:        id,
		}))
	})
}

func (s *ChannelRepo) SetPermissionMode(ctx context.Context, id string, mode *protocol.SessionPermissionMode) error {
	var modeStr *string
	if mode != nil && *mode != "" {
		v := string(*mode)
		modeStr = &v
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		return wrapErr("channel.set_permission_mode", sqliteQ(tx.raw).ChannelSetPermissionMode(ctx, sqlitegen.ChannelSetPermissionModeParams{
			PermissionMode: nullString(modeStr),
			ID:             id,
		}))
	})
}

func (s *ChannelRepo) SetIssueIDInTx(ctx context.Context, tx *Tx, id string, issueID *string) error {
	if err := sqliteQ(tx.raw).ChannelSetIssueID(ctx, sqlitegen.ChannelSetIssueIDParams{IssueID: nullString(issueID), ID: id}); err != nil {
		return wrapErr("channel.set_issue_id", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

func (s *ChannelRepo) DeleteChannelInTx(ctx context.Context, tx *Tx, id string) error {
	nullID := sql.NullString{String: id, Valid: true}
	q := sqliteQ(tx.raw)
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
	if err := q.ChannelDeleteNonDefault(ctx, id); err != nil {
		return wrapErr("channel.delete.channel", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

// --- Participants, mentions, and read cursors ---

func decodeParticipantRow(r sqlitegen.ChannelParticipant) (ParticipantRow, error) {
	kind, err := parseEnum("channel_participant.kind", r.Kind, protocol.ParseActorKind)
	if err != nil {
		return ParticipantRow{}, err
	}
	policy, err := parseEnum("channel_participant.reply_policy", r.ReplyPolicy, protocol.ParseChannelReplyPolicy)
	if err != nil {
		return ParticipantRow{}, err
	}
	return ParticipantRow{
		ChannelID:   r.ChannelID,
		ID:          r.ParticipantID,
		Kind:        kind,
		Name:        r.Name,
		BotID:       optStringPtr(r.BotID),
		ReplyPolicy: policy,
		FromNumber:  optInt64Ptr(r.FromNumber),
		ReadNumber:  r.ReadNumber,
		ReadAt:      optInt64Ptr(r.ReadAt),
		JoinedAt:    r.JoinedAt,
		LeftAt:      optInt64Ptr(r.LeftAt),
	}, nil
}

func inferParticipantIdentity(participantID string) (protocol.ActorKind, string, *string) {
	if participantID == "user:self" || participantID == "user" || strings.HasPrefix(participantID, "user:") {
		return protocol.ActorKindUser, cmp.Or(strings.TrimPrefix(participantID, "user:"), "You"), nil
	}
	for _, pfx := range []string{"agent:", "bot:"} {
		if after, ok := strings.CutPrefix(participantID, pfx); ok {
			botID := after
			return protocol.ActorKindBot, botID, &botID
		}
	}
	return protocol.ActorKindBot, participantID, &participantID
}

func upsertRoomParticipantOn(ctx context.Context, exec db.Executor, p ParticipantRow) error {
	if p.ChannelID == "" || p.Kind == protocol.ActorKindSystem {
		return nil
	}
	policy := p.ReplyPolicy
	if policy == "" {
		policy = protocol.ChannelReplyPolicyMention
	}
	botID := p.BotID
	if p.Kind != protocol.ActorKindBot {
		botID = nil
	}
	if err := sqliteQ(exec).ChannelUpsertRoomParticipant(ctx, sqlitegen.ChannelUpsertRoomParticipantParams{
		ChannelID:     p.ChannelID,
		ParticipantID: p.ID,
		Kind:          string(p.Kind),
		Name:          p.Name,
		BotID:         nullString(botID),
		ReplyPolicy:   string(policy),
		FromNumber:    nullInt64(p.FromNumber),
		ReadNumber:    p.ReadNumber,
		ReadAt:        nullInt64(p.ReadAt),
		JoinedAt:      p.JoinedAt,
		LeftAt:        nullInt64(p.LeftAt),
	}); err != nil {
		return wrapErr("channel.upsert_participant.room", err)
	}
	return nil
}

func setReadCursorOn(ctx context.Context, exec db.Executor, participant, channelID string, upto, at int64) error {
	if channelID == "" {
		return nil
	}
	kind, name, botID := inferParticipantIdentity(participant)
	if kind == protocol.ActorKindSystem {
		return nil
	}
	err := sqliteQ(exec).ChannelSetReadCursor(ctx, sqlitegen.ChannelSetReadCursorParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		BotID:         nullString(botID),
		ReadNumber:    upto,
		ReadAt:        sql.NullInt64{Int64: at, Valid: true},
		JoinedAt:      at,
	})
	return wrapErr("channel.upsert_room_participant", err)
}

func (s *ChannelRepo) UpsertParticipantInTx(ctx context.Context, tx *Tx, p ParticipantRow) error {
	return upsertRoomParticipantOn(ctx, tx.raw, p)
}

func (s *ChannelRepo) SetParticipantReplyPolicy(ctx context.Context, channelID, participantID string, policy protocol.ChannelReplyPolicy) (bool, error) {
	var updated bool
	err := s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		n, err := sqliteQ(tx.raw).ChannelSetParticipantReplyPolicy(ctx, sqlitegen.ChannelSetParticipantReplyPolicyParams{
			ReplyPolicy:   string(policy),
			ChannelID:     channelID,
			ParticipantID: participantID,
		})
		if err != nil {
			return wrapErr("channel.set_reply_policy", err)
		}
		updated = n > 0
		return nil
	})
	return updated, err
}

func (s *ChannelRepo) ParticipantLeftInTx(ctx context.Context, tx *Tx, id string, at int64) error {
	err := sqliteQ(tx.raw).ChannelMarkParticipantLeft(ctx, sqlitegen.ChannelMarkParticipantLeftParams{
		LeftAt:        sql.NullInt64{Int64: at, Valid: true},
		ParticipantID: id,
	})
	return wrapErr("channel.participant_left", err)
}

// SeedRoomParticipantIfAbsent records a room participant only when no membership row exists yet,
// preserving any explicit removal (left_at IS NOT NULL) or existing reply_policy.
func (s *ChannelRepo) SeedRoomParticipantIfAbsent(ctx context.Context, channelID, participantID string, kind protocol.ActorKind, name string, botID *string, policy protocol.ChannelReplyPolicy, at int64) error {
	if channelID == "" || kind == protocol.ActorKindSystem {
		return nil
	}
	if policy == "" {
		policy = protocol.ChannelReplyPolicyMention
	}
	if kind != protocol.ActorKindBot {
		botID = nil
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		err := sqliteQ(tx.raw).ChannelSeedRoomParticipantIfAbsent(ctx, sqlitegen.ChannelSeedRoomParticipantIfAbsentParams{
			ChannelID:     channelID,
			ParticipantID: participantID,
			Kind:          string(kind),
			Name:          name,
			BotID:         nullString(botID),
			ReplyPolicy:   string(policy),
			JoinedAt:      at,
		})
		return wrapErr("channel.seed_participant.room", err)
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

func (s *ChannelRepo) InsertMentionInTx(ctx context.Context, tx *Tx, message, target string) error {
	err := sqliteQ(tx.raw).ChannelInsertMention(ctx, sqlitegen.ChannelInsertMentionParams{
		MessageID: message, TargetID: target,
	})
	return wrapErr("channel.insert_mention", err)
}

func (s *ChannelRepo) DeleteMentionsForMessageInTx(ctx context.Context, tx *Tx, message string) error {
	return wrapErr("channel.delete_mentions", sqliteQ(tx.raw).ChannelDeleteMentionsForMessage(ctx, message))
}

func (s *ChannelRepo) SetReadCursor(ctx context.Context, participant, channelID string, upto, at int64) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		return setReadCursorOn(ctx, tx.raw, participant, channelID, upto, at)
	})
}

func (s *ChannelRepo) SetReadCursorInTx(ctx context.Context, tx *Tx, participant, channelID string, upto, at int64) error {
	return setReadCursorOn(ctx, tx.raw, participant, channelID, upto, at)
}

func (s *ChannelRepo) MarkUnreadInTx(ctx context.Context, tx *Tx, participant, channelID string, upto, at int64) error {
	if channelID == "" {
		return nil
	}
	kind, name, botID := inferParticipantIdentity(participant)
	if kind == protocol.ActorKindSystem {
		return nil
	}
	err := sqliteQ(tx.raw).ChannelMarkUnread(ctx, sqlitegen.ChannelMarkUnreadParams{
		ChannelID:     channelID,
		ParticipantID: participant,
		Kind:          string(kind),
		Name:          name,
		BotID:         nullString(botID),
		ReadNumber:    upto,
		ReadAt:        sql.NullInt64{Int64: at, Valid: true},
		JoinedAt:      at,
	})
	return wrapErr("channel.upsert_room_participant", err)
}
