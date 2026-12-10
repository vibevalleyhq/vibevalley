package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// SetChannelVisibility persists public/private visibility for a channel.
func (s *UserService) SetChannelVisibility(ctx context.Context, channelID string, vis protocol.ChannelVisibility, createdBy string, nowMS int64) error {
	arg := sqlitegen.ChannelPolicyUpsertParams{
		ChannelID:  channelID,
		Visibility: string(vis),
		CreatedBy:  createdBy,
		CreatedAt:  nowMS,
		UpdatedAt:  nowMS,
	}
	exec := s.db.writer()
	if isPostgres(exec) {
		return wrapErr("channel_policy.upsert", pgChannelPolicyUpsert(ctx, exec, arg))
	}
	return wrapErr("channel_policy.upsert", sqliteQ(exec).ChannelPolicyUpsert(ctx, arg))
}

// GetChannelVisibility returns the visibility policy for channelID (defaults to public if absent).
func (s *UserService) GetChannelVisibility(ctx context.Context, channelID string) (protocol.ChannelVisibility, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.ChannelPolicy
		err error
	)
	if isPostgres(exec) {
		r, err = pgChannelPolicyGet(ctx, exec, channelID)
	} else {
		r, err = sqliteQ(exec).ChannelPolicyGet(ctx, channelID)
	}
	if db.IsNotFound(err) {
		return protocol.ChannelVisibilityPublic, nil
	}
	if err != nil {
		return "", wrapErr("channel_policy.get", err)
	}
	return protocol.ChannelVisibility(r.Visibility), nil
}

// ChannelPolicies returns all channel_policy rows keyed by channel_id.
func (s *UserService) ChannelPolicies(ctx context.Context) (map[string]ChannelPolicyRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.ChannelPolicy
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgChannelPolicyListAll(ctx, exec)
	} else {
		rows, err = sqliteQ(exec).ChannelPolicyListAll(ctx)
	}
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
func (s *UserService) IsChannelMember(ctx context.Context, channelID, participantID string) (bool, error) {
	exec := s.db.reader()
	var err error
	if isPostgres(exec) {
		_, err = pgChannelParticipantIsActive(ctx, exec, channelID, participantID)
	} else {
		_, err = sqliteQ(exec).ChannelParticipantIsActive(ctx, sqlitegen.ChannelParticipantIsActiveParams{
			ChannelID:     channelID,
			ParticipantID: participantID,
		})
	}
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("channel.is_member", err)
	}
	return true, nil
}

// ActiveChannelMembers returns active participant_ids in channelID.
func (s *UserService) ActiveChannelMembers(ctx context.Context, channelID string) ([]string, error) {
	exec := s.db.reader()
	var (
		ids []string
		err error
	)
	if isPostgres(exec) {
		ids, err = pgChannelParticipantListActiveByChannel(ctx, exec, channelID)
	} else {
		ids, err = sqliteQ(exec).ChannelParticipantListActiveByChannel(ctx, channelID)
	}
	return ids, wrapErr("channel.list_members", err)
}

// ActiveChannelsForParticipant returns the set of channel_ids where participantID is an active member.
func (s *UserService) ActiveChannelsForParticipant(ctx context.Context, participantID string) (map[string]struct{}, error) {
	exec := s.db.reader()
	var (
		ids []string
		err error
	)
	if isPostgres(exec) {
		ids, err = pgChannelParticipantListActiveByParticipant(ctx, exec, participantID)
	} else {
		ids, err = sqliteQ(exec).ChannelParticipantListActiveByParticipant(ctx, participantID)
	}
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
func (s *UserService) RemoveChannelMember(ctx context.Context, channelID, participantID string, nowMS int64) (bool, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgChannelParticipantLeave(ctx, exec, channelID, participantID, nowMS)
	} else {
		n, err = sqliteQ(exec).ChannelParticipantLeave(ctx, sqlitegen.ChannelParticipantLeaveParams{
			LeftAt:        sql.NullInt64{Int64: nowMS, Valid: true},
			ChannelID:     channelID,
			ParticipantID: participantID,
		})
	}
	return n > 0, wrapErr("channel.remove_member", err)
}
