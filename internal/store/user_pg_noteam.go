//go:build !team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

func pgUserEnsureSelf(_ context.Context, _ db.Executor, _ int64) error {
	return wrapErr("user.ensure_self", db.ErrTeamNotEnabled)
}

func pgUserCountActiveTeamOwners(_ context.Context, _ db.Executor) (int64, error) {
	return 0, wrapErr("user.count_team_owners", db.ErrTeamNotEnabled)
}

func pgUserInsert(_ context.Context, _ db.Executor, _ sqlitegen.UserInsertParams) error {
	return wrapErr("user.insert", db.ErrTeamNotEnabled)
}

func pgUserInsertToken(_ context.Context, _ db.Executor, _ sqlitegen.UserInsertTokenParams) error {
	return wrapErr("user.insert_token", db.ErrTeamNotEnabled)
}

func pgUserGetByID(_ context.Context, _ db.Executor, _ string) (sqlitegen.AppUser, error) {
	return sqlitegen.AppUser{}, wrapErr("user.get", db.ErrTeamNotEnabled)
}

func pgUserGetByHandle(_ context.Context, _ db.Executor, _ string) (sqlitegen.AppUser, error) {
	return sqlitegen.AppUser{}, wrapErr("user.get_by_handle", db.ErrTeamNotEnabled)
}

func pgUserGetByHandleOrEmail(_ context.Context, _ db.Executor, _ string) (sqlitegen.AppUser, error) {
	return sqlitegen.AppUser{}, wrapErr("user.get_by_login", db.ErrTeamNotEnabled)
}

func pgUserListAll(_ context.Context, _ db.Executor) ([]sqlitegen.AppUser, error) {
	return nil, wrapErr("user.list", db.ErrTeamNotEnabled)
}

func pgUserUpdateProfile(_ context.Context, _ db.Executor, _ sqlitegen.UserUpdateProfileParams) (int64, error) {
	return 0, wrapErr("user.update_profile", db.ErrTeamNotEnabled)
}

func pgUserUpdateRoleStatus(_ context.Context, _ db.Executor, _ sqlitegen.UserUpdateRoleStatusParams) (int64, error) {
	return 0, wrapErr("user.update_role", db.ErrTeamNotEnabled)
}

func pgUserRevokeAllUserTokens(_ context.Context, _ db.Executor, _ string, _ int64) (int64, error) {
	return 0, wrapErr("user.revoke_all_tokens", db.ErrTeamNotEnabled)
}

func pgUserUpdatePasswordHash(_ context.Context, _ db.Executor, _, _ string, _ int64) (int64, error) {
	return 0, wrapErr("user.update_password", db.ErrTeamNotEnabled)
}

func pgUserRevokeOtherSessions(_ context.Context, _ db.Executor, _, _ string, _ int64) (int64, error) {
	return 0, wrapErr("user.revoke_other_sessions", db.ErrTeamNotEnabled)
}

func pgUserGetTokenAuthByHash(_ context.Context, _ db.Executor, _ string) (sqlitegen.UserGetTokenAuthByHashRow, error) {
	return sqlitegen.UserGetTokenAuthByHashRow{}, wrapErr("user.auth_token", db.ErrTeamNotEnabled)
}

func pgUserTouchTokenLastUsed(_ context.Context, _ db.Executor, _ string, _ int64) error {
	return wrapErr("user.touch_token", db.ErrTeamNotEnabled)
}

func pgUserListTokensByUser(_ context.Context, _ db.Executor, _ string) ([]sqlitegen.UserToken, error) {
	return nil, wrapErr("user.list_tokens", db.ErrTeamNotEnabled)
}

func pgUserRevokeTokenByID(_ context.Context, _ db.Executor, _, _ string, _ int64) (int64, error) {
	return 0, wrapErr("user.revoke_token", db.ErrTeamNotEnabled)
}

func pgUserRevokeTokenByHash(_ context.Context, _ db.Executor, _ string, _ int64) (int64, error) {
	return 0, wrapErr("user.revoke_token_hash", db.ErrTeamNotEnabled)
}

func pgUserInsertInvite(_ context.Context, _ db.Executor, _ sqlitegen.UserInsertInviteParams) error {
	return wrapErr("user.create_invite", db.ErrTeamNotEnabled)
}

func pgUserGetInvite(_ context.Context, _ db.Executor, _ string) (sqlitegen.UserInvite, error) {
	return sqlitegen.UserInvite{}, wrapErr("user.get_invite", db.ErrTeamNotEnabled)
}

func pgUserListInvites(_ context.Context, _ db.Executor) ([]sqlitegen.UserInvite, error) {
	return nil, wrapErr("user.list_invites", db.ErrTeamNotEnabled)
}

func pgUserConsumeInvite(_ context.Context, _ db.Executor, _ string, _ int64) (int64, error) {
	return 0, wrapErr("user.consume_invite", db.ErrTeamNotEnabled)
}

func pgUserRevokeInvite(_ context.Context, _ db.Executor, _ string, _ int64) (int64, error) {
	return 0, wrapErr("user.revoke_invite", db.ErrTeamNotEnabled)
}

func pgUserUpsertIdentity(_ context.Context, _ db.Executor, _ sqlitegen.UserUpsertIdentityParams) error {
	return wrapErr("user.upsert_identity", db.ErrTeamNotEnabled)
}

func pgChannelPolicyUpsert(_ context.Context, _ db.Executor, _ sqlitegen.ChannelPolicyUpsertParams) error {
	return wrapErr("channel_policy.upsert", db.ErrTeamNotEnabled)
}

func pgChannelPolicyGet(_ context.Context, _ db.Executor, _ string) (sqlitegen.ChannelPolicy, error) {
	return sqlitegen.ChannelPolicy{}, wrapErr("channel_policy.get", db.ErrTeamNotEnabled)
}

func pgChannelPolicyListAll(_ context.Context, _ db.Executor) ([]sqlitegen.ChannelPolicy, error) {
	return nil, wrapErr("channel_policy.list", db.ErrTeamNotEnabled)
}

func pgChannelParticipantIsActive(_ context.Context, _ db.Executor, _, _ string) (int32, error) {
	return 0, wrapErr("channel.is_member", db.ErrTeamNotEnabled)
}

func pgChannelParticipantListActiveByChannel(_ context.Context, _ db.Executor, _ string) ([]string, error) {
	return nil, wrapErr("channel.list_members", db.ErrTeamNotEnabled)
}

func pgChannelParticipantListActiveByParticipant(_ context.Context, _ db.Executor, _ string) ([]string, error) {
	return nil, wrapErr("channel.list_by_member", db.ErrTeamNotEnabled)
}

func pgChannelParticipantLeave(_ context.Context, _ db.Executor, _, _ string, _ int64) (int64, error) {
	return 0, wrapErr("channel.remove_member", db.ErrTeamNotEnabled)
}
