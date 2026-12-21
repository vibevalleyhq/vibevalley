package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// SetChannelVisibilityInTx persists public/private visibility for a channel inside tx.
func (s *UserRepo) SetChannelVisibilityInTx(ctx context.Context, tx *db.Tx, channelID string, vis protocol.ChannelVisibility, createdBy string, nowMS int64) error {
	arg := sqlitegen.ChannelPolicyUpsertParams{
		ChannelID:  channelID,
		Visibility: string(vis),
		CreatedBy:  createdBy,
		CreatedAt:  nowMS,
		UpdatedAt:  nowMS,
	}
	if err := sqliteQ(tx).ChannelPolicyUpsert(ctx, arg); err != nil {
		return wrapErr("channel_policy.upsert", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskCollab, protocol.StampChannels)
	return nil
}

// SetChannelVisibility persists public/private visibility for a channel.
func (s *UserRepo) SetChannelVisibility(ctx context.Context, channelID string, vis protocol.ChannelVisibility, createdBy string, nowMS int64) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *db.Tx) error {
		return s.SetChannelVisibilityInTx(ctx, tx, channelID, vis, createdBy, nowMS)
	})
}

// GetChannelVisibility returns the visibility policy for channelID (defaults to public if absent).
func (s *UserRepo) GetChannelVisibility(ctx context.Context, channelID string) (protocol.ChannelVisibility, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.ChannelPolicy
		err error
	)
	r, err = sqliteQ(exec).ChannelPolicyGet(ctx, channelID)
	if db.IsNotFound(err) {
		return protocol.ChannelVisibilityPublic, nil
	}
	if err != nil {
		return "", wrapErr("channel_policy.get", err)
	}
	return protocol.ChannelVisibility(r.Visibility), nil
}

// ChannelPolicies returns all channel_policy rows keyed by channel_id.
func (s *UserRepo) ChannelPolicies(ctx context.Context) (map[string]ChannelPolicyRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.ChannelPolicy
		err  error
	)
	rows, err = sqliteQ(exec).ChannelPolicyListAll(ctx)
	if err != nil {
		return nil, wrapErr("channel_policy.list", err)
	}
	out := make(map[string]ChannelPolicyRow, len(rows))
	for _, r := range rows {
		out[r.ChannelID] = policyFromSQLite(r)
	}
	return out, nil
}

// IsChannelMember reports whether participantID is an active member (left_at IS NULL) of channelID.
func (s *UserRepo) IsChannelMember(ctx context.Context, channelID, participantID string) (bool, error) {
	exec := s.db.reader()
	var err error
	_, err = sqliteQ(exec).ChannelParticipantIsActive(ctx, sqlitegen.ChannelParticipantIsActiveParams{
		ChannelID:     channelID,
		ParticipantID: participantID,
	})
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("channel.is_member", err)
	}
	return true, nil
}

// ActiveChannelMembers returns active participant_ids in channelID.
func (s *UserRepo) ActiveChannelMembers(ctx context.Context, channelID string) ([]string, error) {
	exec := s.db.reader()
	var (
		ids []string
		err error
	)
	ids, err = sqliteQ(exec).ChannelParticipantListActiveByChannel(ctx, channelID)
	return ids, wrapErr("channel.list_members", err)
}

// ActiveChannelsForParticipant returns the set of channel_ids where participantID is an active member.
func (s *UserRepo) ActiveChannelsForParticipant(ctx context.Context, participantID string) (map[string]struct{}, error) {
	exec := s.db.reader()
	var (
		ids []string
		err error
	)
	ids, err = sqliteQ(exec).ChannelParticipantListActiveByParticipant(ctx, participantID)
	if err != nil {
		return nil, wrapErr("channel.list_by_member", err)
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		out[id] = struct{}{}
	}
	return out, nil
}

// RemoveChannelMember sets left_at on an active channel_participant row.
func (s *UserRepo) RemoveChannelMember(ctx context.Context, channelID, participantID string, nowMS int64) (bool, error) {
	var removed bool
	err := s.db.WriteTx(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).ChannelParticipantLeave(ctx, sqlitegen.ChannelParticipantLeaveParams{
			LeftAt:        sql.NullInt64{Int64: nowMS, Valid: true},
			ChannelID:     channelID,
			ParticipantID: participantID,
		})
		if err != nil {
			return wrapErr("channel.remove_member", err)
		}
		removed = n > 0
		return nil
	})
	return removed, err
}
