//go:build team

package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgUserEnsureSelf(ctx context.Context, exec db.Executor, nowMS int64) error {
	return postgresQ(exec).UserEnsureSelf(ctx, postgresgen.UserEnsureSelfParams{
		CreatedAt: nowMS,
		UpdatedAt: nowMS,
	})
}

func pgUserCountActiveTeamOwners(ctx context.Context, exec db.Executor) (int64, error) {
	return postgresQ(exec).UserCountActiveTeamOwners(ctx)
}

func pgUserInsert(ctx context.Context, exec db.Executor, arg sqlitegen.UserInsertParams) error {
	return postgresQ(exec).UserInsert(ctx, postgresgen.UserInsertParams(arg))
}

func pgUserInsertToken(ctx context.Context, exec db.Executor, arg sqlitegen.UserInsertTokenParams) error {
	return postgresQ(exec).UserInsertToken(ctx, postgresgen.UserInsertTokenParams(arg))
}

func pgUserGetByID(ctx context.Context, exec db.Executor, id string) (sqlitegen.AppUser, error) {
	r, err := postgresQ(exec).UserGetByID(ctx, id)
	return sqlitegen.AppUser(r), err
}

func pgUserGetByHandle(ctx context.Context, exec db.Executor, handle string) (sqlitegen.AppUser, error) {
	r, err := postgresQ(exec).UserGetByHandle(ctx, handle)
	return sqlitegen.AppUser(r), err
}

func pgUserGetByHandleOrEmail(ctx context.Context, exec db.Executor, login string) (sqlitegen.AppUser, error) {
	r, err := postgresQ(exec).UserGetByHandleOrEmail(ctx, login)
	return sqlitegen.AppUser(r), err
}

func pgUserListAll(ctx context.Context, exec db.Executor) ([]sqlitegen.AppUser, error) {
	rows, err := postgresQ(exec).UserListAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitegen.AppUser, len(rows))
	for i, r := range rows {
		out[i] = sqlitegen.AppUser(r)
	}
	return out, nil
}

func pgUserUpdateProfile(ctx context.Context, exec db.Executor, arg sqlitegen.UserUpdateProfileParams) (int64, error) {
	return postgresQ(exec).UserUpdateProfile(ctx, postgresgen.UserUpdateProfileParams(arg))
}

func pgUserUpdateRoleStatus(ctx context.Context, exec db.Executor, arg sqlitegen.UserUpdateRoleStatusParams) (int64, error) {
	return postgresQ(exec).UserUpdateRoleStatus(ctx, postgresgen.UserUpdateRoleStatusParams(arg))
}

func pgUserRevokeAllUserTokens(ctx context.Context, exec db.Executor, userID string, nowMS int64) (int64, error) {
	return postgresQ(exec).UserRevokeAllUserTokens(ctx, postgresgen.UserRevokeAllUserTokensParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		UserID:    userID,
	})
}

func pgUserUpdatePasswordHash(ctx context.Context, exec db.Executor, userID, passwordHash string, nowMS int64) (int64, error) {
	return postgresQ(exec).UserUpdatePasswordHash(ctx, postgresgen.UserUpdatePasswordHashParams{
		PasswordHash: sql.NullString{String: passwordHash, Valid: true},
		UpdatedAt:    nowMS,
		ID:           userID,
	})
}

func pgUserRevokeOtherSessions(ctx context.Context, exec db.Executor, userID, keepTokenID string, nowMS int64) (int64, error) {
	return postgresQ(exec).UserRevokeOtherSessions(ctx, postgresgen.UserRevokeOtherSessionsParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		UserID:    userID,
		ID:        keepTokenID,
	})
}

func pgUserGetTokenAuthByHash(ctx context.Context, exec db.Executor, tokenHash string) (sqlitegen.UserGetTokenAuthByHashRow, error) {
	r, err := postgresQ(exec).UserGetTokenAuthByHash(ctx, tokenHash)
	return sqlitegen.UserGetTokenAuthByHashRow(r), err
}

func pgUserTouchTokenLastUsed(ctx context.Context, exec db.Executor, tokenID string, nowMS int64) error {
	return postgresQ(exec).UserTouchTokenLastUsed(ctx, postgresgen.UserTouchTokenLastUsedParams{
		LastUsedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		ID:         tokenID,
	})
}

func pgUserListTokensByUser(ctx context.Context, exec db.Executor, userID string) ([]sqlitegen.UserToken, error) {
	rows, err := postgresQ(exec).UserListTokensByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitegen.UserToken, len(rows))
	for i, r := range rows {
		out[i] = sqlitegen.UserToken(r)
	}
	return out, nil
}

func pgUserRevokeTokenByID(ctx context.Context, exec db.Executor, userID, tokenID string, nowMS int64) (int64, error) {
	return postgresQ(exec).UserRevokeTokenByID(ctx, postgresgen.UserRevokeTokenByIDParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		ID:        tokenID,
		UserID:    userID,
	})
}

func pgUserRevokeTokenByHash(ctx context.Context, exec db.Executor, tokenHash string, nowMS int64) (int64, error) {
	return postgresQ(exec).UserRevokeTokenByHash(ctx, postgresgen.UserRevokeTokenByHashParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		TokenHash: tokenHash,
	})
}

func pgUserInsertInvite(ctx context.Context, exec db.Executor, arg sqlitegen.UserInsertInviteParams) error {
	return postgresQ(exec).UserInsertInvite(ctx, postgresgen.UserInsertInviteParams(arg))
}

func pgUserGetInvite(ctx context.Context, exec db.Executor, code string) (sqlitegen.UserInvite, error) {
	r, err := postgresQ(exec).UserGetInvite(ctx, code)
	return sqlitegen.UserInvite(r), err
}

func pgUserListInvites(ctx context.Context, exec db.Executor) ([]sqlitegen.UserInvite, error) {
	rows, err := postgresQ(exec).UserListInvites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitegen.UserInvite, len(rows))
	for i, r := range rows {
		out[i] = sqlitegen.UserInvite(r)
	}
	return out, nil
}

func pgUserConsumeInvite(ctx context.Context, exec db.Executor, code string, nowMS int64) (int64, error) {
	return postgresQ(exec).UserConsumeInvite(ctx, postgresgen.UserConsumeInviteParams{
		Code:  code,
		NowMs: nowMS,
	})
}

func pgUserRevokeInvite(ctx context.Context, exec db.Executor, code string, nowMS int64) (int64, error) {
	return postgresQ(exec).UserRevokeInvite(ctx, postgresgen.UserRevokeInviteParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		Code:      code,
	})
}

func pgUserUpsertIdentity(ctx context.Context, exec db.Executor, arg sqlitegen.UserUpsertIdentityParams) error {
	return postgresQ(exec).UserUpsertIdentity(ctx, postgresgen.UserUpsertIdentityParams(arg))
}

func pgChannelPolicyUpsert(ctx context.Context, exec db.Executor, arg sqlitegen.ChannelPolicyUpsertParams) error {
	return postgresQ(exec).ChannelPolicyUpsert(ctx, postgresgen.ChannelPolicyUpsertParams(arg))
}

func pgChannelPolicyGet(ctx context.Context, exec db.Executor, channelID string) (sqlitegen.ChannelPolicy, error) {
	r, err := postgresQ(exec).ChannelPolicyGet(ctx, channelID)
	return sqlitegen.ChannelPolicy(r), err
}

func pgChannelPolicyListAll(ctx context.Context, exec db.Executor) ([]sqlitegen.ChannelPolicy, error) {
	rows, err := postgresQ(exec).ChannelPolicyListAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sqlitegen.ChannelPolicy, len(rows))
	for i, r := range rows {
		out[i] = sqlitegen.ChannelPolicy(r)
	}
	return out, nil
}

func pgChannelParticipantIsActive(ctx context.Context, exec db.Executor, channelID, participantID string) (int32, error) {
	return postgresQ(exec).ChannelParticipantIsActive(ctx, postgresgen.ChannelParticipantIsActiveParams{
		ChannelID:     channelID,
		ParticipantID: participantID,
	})
}

func pgChannelParticipantListActiveByChannel(ctx context.Context, exec db.Executor, channelID string) ([]string, error) {
	return postgresQ(exec).ChannelParticipantListActiveByChannel(ctx, channelID)
}

func pgChannelParticipantListActiveByParticipant(ctx context.Context, exec db.Executor, participantID string) ([]string, error) {
	return postgresQ(exec).ChannelParticipantListActiveByParticipant(ctx, participantID)
}

func pgChannelParticipantLeave(ctx context.Context, exec db.Executor, channelID, participantID string, nowMS int64) (int64, error) {
	return postgresQ(exec).ChannelParticipantLeave(ctx, postgresgen.ChannelParticipantLeaveParams{
		LeftAt:        sql.NullInt64{Int64: nowMS, Valid: true},
		ChannelID:     channelID,
		ParticipantID: participantID,
	})
}
