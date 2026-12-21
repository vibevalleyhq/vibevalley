package store

import (
	"context"
	"database/sql"
	"errors"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// ErrInviteInvalid is returned when a team invite code is missing, revoked, expired, or exhausted.
var ErrInviteInvalid = errors.New("invite code is invalid, expired, or exhausted")

// ErrAlreadyBootstrapped is returned when team bootstrap is attempted after an owner already exists.
var ErrAlreadyBootstrapped = errors.New("team owner already initialized")

// ErrLastOwner is returned when attempting to demote or disable the last active team owner.
var ErrLastOwner = errors.New("cannot demote or disable the last active owner")

// UserRow is the persisted app_user record (including optional password hash for auth checks).
type UserRow struct {
	ID           string
	Handle       string
	DisplayName  string
	Email        *string
	AvatarURL    *string
	PasswordHash *string
	Role         protocol.UserRole
	Status       protocol.UserStatus
	CreatedAt    int64
	UpdatedAt    int64
}

// Summary projects UserRow into the public protocol.UserSummary (never exposing password_hash).
func (u UserRow) Summary() protocol.UserSummary {
	return protocol.UserSummary{
		Id:            u.ID,
		ParticipantId: protocol.ParticipantUser(u.ID).String(),
		Handle:        u.Handle,
		DisplayName:   u.DisplayName,
		Email:         u.Email,
		AvatarUrl:     u.AvatarURL,
		Role:          u.Role,
		Status:        u.Status,
		CreatedAt:     u.CreatedAt,
		UpdatedAt:     u.UpdatedAt,
	}
}

// UserIdentityRow is an external SSO/OAuth/connector identity binding for an app_user.
type UserIdentityRow struct {
	Provider    string
	Subject     string
	UserID      string
	Email       *string
	ProfileJSON string
	CreatedAt   int64
}

// UserTokenRow is a persisted user_token record (never exposes raw secret).
type UserTokenRow struct {
	ID          string
	UserID      string
	Kind        protocol.UserTokenKind
	Name        string
	Platform    string
	TokenHash   string
	TokenPrefix string
	Scope       string
	CreatedAt   int64
	LastUsedAt  *int64
	ExpiresAt   *int64
	RevokedAt   *int64
}

// Summary projects UserTokenRow into protocol.UserTokenSummary.
func (t UserTokenRow) Summary() protocol.UserTokenSummary {
	return protocol.UserTokenSummary{
		Id:          t.ID,
		Kind:        t.Kind,
		Name:        t.Name,
		Platform:    t.Platform,
		TokenPrefix: t.TokenPrefix,
		Scope:       t.Scope,
		CreatedAt:   t.CreatedAt,
		LastUsedAt:  t.LastUsedAt,
		ExpiresAt:   t.ExpiresAt,
		RevokedAt:   t.RevokedAt,
	}
}

// AuthenticatedUserToken combines a verified active token with its owning active user.
type AuthenticatedUserToken struct {
	TokenID     string
	UserID      string
	Kind        protocol.UserTokenKind
	Name        string
	Platform    string
	Scope       string
	LastUsedAt  *int64
	ExpiresAt   *int64
	Handle      string
	DisplayName string
	Email       *string
	AvatarURL   *string
	Role        protocol.UserRole
	Status      protocol.UserStatus
}

// UserInviteRow is a persisted user_invite record.
type UserInviteRow struct {
	Code      string
	Role      protocol.UserRole
	CreatedBy string
	MaxUses   int64
	UsedCount int64
	ExpiresAt *int64
	RevokedAt *int64
	CreatedAt int64
}

// Summary projects UserInviteRow into protocol.UserInviteSummary.
func (inv UserInviteRow) Summary() protocol.UserInviteSummary {
	return protocol.UserInviteSummary{
		Code:      inv.Code,
		Role:      inv.Role,
		CreatedBy: inv.CreatedBy,
		MaxUses:   inv.MaxUses,
		UsedCount: inv.UsedCount,
		ExpiresAt: inv.ExpiresAt,
		RevokedAt: inv.RevokedAt,
		CreatedAt: inv.CreatedAt,
	}
}

// ChannelPolicyRow stores visibility metadata for a channel.
type ChannelPolicyRow struct {
	ChannelID  string
	Visibility protocol.ChannelVisibility
	CreatedBy  string
	CreatedAt  int64
	UpdatedAt  int64
}

// UserRepo provides dual-backend persistence for app_user, user_identity, user_token,
// user_invite, and channel_policy.
type UserRepo struct {
	db *Database
}

func newUserRepo(d *Database) *UserRepo {
	return &UserRepo{db: d}
}

func userFromSQLite(r sqlitegen.AppUser) UserRow {
	return UserRow{
		ID:           r.ID,
		Handle:       r.Handle,
		DisplayName:  r.DisplayName,
		Email:        optStringPtr(r.Email),
		AvatarURL:    optStringPtr(r.AvatarUrl),
		PasswordHash: optStringPtr(r.PasswordHash),
		Role:         protocol.UserRole(r.Role),
		Status:       protocol.UserStatus(r.Status),
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
}

func tokenFromSQLite(r sqlitegen.UserToken) UserTokenRow {
	return UserTokenRow{
		ID:          r.ID,
		UserID:      r.UserID,
		Kind:        protocol.UserTokenKind(r.Kind),
		Name:        r.Name,
		Platform:    r.Platform,
		TokenHash:   r.TokenHash,
		TokenPrefix: r.TokenPrefix,
		Scope:       r.Scope,
		CreatedAt:   r.CreatedAt,
		LastUsedAt:  optInt64Ptr(r.LastUsedAt),
		ExpiresAt:   optInt64Ptr(r.ExpiresAt),
		RevokedAt:   optInt64Ptr(r.RevokedAt),
	}
}

func inviteFromSQLite(r sqlitegen.UserInvite) UserInviteRow {
	return UserInviteRow{
		Code:      r.Code,
		Role:      protocol.UserRole(r.Role),
		CreatedBy: r.CreatedBy,
		MaxUses:   r.MaxUses,
		UsedCount: r.UsedCount,
		ExpiresAt: optInt64Ptr(r.ExpiresAt),
		RevokedAt: optInt64Ptr(r.RevokedAt),
		CreatedAt: r.CreatedAt,
	}
}

func policyFromSQLite(r sqlitegen.ChannelPolicy) ChannelPolicyRow {
	return ChannelPolicyRow{
		ChannelID:  r.ChannelID,
		Visibility: protocol.ChannelVisibility(r.Visibility),
		CreatedBy:  r.CreatedBy,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
	}
}

// EnsureSelfOwner idempotently seeds the solo local owner row (`id = "self"`).
func (s *UserRepo) EnsureSelfOwner(ctx context.Context, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("user.ensure_self", sqliteQ(tx).UserEnsureSelf(ctx, sqlitegen.UserEnsureSelfParams{
			CreatedAt: nowMS,
			UpdatedAt: nowMS,
		}))
	})
}

// CountActiveTeamOwners returns the count of active owner accounts excluding solo `"self"`.
func (s *UserRepo) CountActiveTeamOwners(ctx context.Context) (int64, error) {
	exec := s.db.reader()
	n, err := sqliteQ(exec).UserCountActiveTeamOwners(ctx)
	return n, wrapErr("user.count_team_owners", err)
}

// BootstrapOwner atomically creates the first team owner + initial session token when no team owner exists.
func (s *UserRepo) BootstrapOwner(ctx context.Context, u UserRow, tok UserTokenRow) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, nil, func(tx *db.Tx) error {
		cnt, err := sqliteQ(tx).UserCountActiveTeamOwners(ctx)
		if err != nil {
			return wrapErr("user.bootstrap.count", err)
		}
		if cnt > 0 {
			return ErrAlreadyBootstrapped
		}
		if err := insertUserExec(ctx, tx, u); err != nil {
			return err
		}
		return insertTokenExec(ctx, tx, tok)
	})
}

func insertUserExec(ctx context.Context, exec db.Executor, u UserRow) error {
	arg := sqlitegen.UserInsertParams{
		ID:           u.ID,
		Handle:       u.Handle,
		DisplayName:  u.DisplayName,
		Email:        nullString(u.Email),
		AvatarUrl:    nullString(u.AvatarURL),
		PasswordHash: nullString(u.PasswordHash),
		Role:         string(u.Role),
		Status:       string(u.Status),
		CreatedAt:    u.CreatedAt,
		UpdatedAt:    u.UpdatedAt,
	}
	return wrapErr("user.insert", sqliteQ(exec).UserInsert(ctx, arg))
}

func insertTokenExec(ctx context.Context, exec db.Executor, t UserTokenRow) error {
	arg := sqlitegen.UserInsertTokenParams{
		ID:          t.ID,
		UserID:      t.UserID,
		Kind:        string(t.Kind),
		Name:        t.Name,
		Platform:    t.Platform,
		TokenHash:   t.TokenHash,
		TokenPrefix: t.TokenPrefix,
		Scope:       t.Scope,
		CreatedAt:   t.CreatedAt,
		LastUsedAt:  nullInt64(t.LastUsedAt),
		ExpiresAt:   nullInt64(t.ExpiresAt),
		RevokedAt:   nullInt64(t.RevokedAt),
	}
	return wrapErr("user.insert_token", sqliteQ(exec).UserInsertToken(ctx, arg))
}

// CreateUser inserts a new app_user row.
func (s *UserRepo) CreateUser(ctx context.Context, u UserRow) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskCollab, nil, func(tx *db.Tx) error {
		return insertUserExec(ctx, tx, u)
	})
}

// GetUser fetches a user by primary key ID, returning (nil, nil) if not found.
func (s *UserRepo) GetUser(ctx context.Context, id string) (*UserRow, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.AppUser
		err error
	)
	r, err = sqliteQ(exec).UserGetByID(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("user.get", err)
	}
	row := userFromSQLite(r)
	return &row, nil
}

// GetByHandle fetches a user by case-insensitive handle, returning (nil, nil) if not found.
func (s *UserRepo) GetByHandle(ctx context.Context, handle string) (*UserRow, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.AppUser
		err error
	)
	r, err = sqliteQ(exec).UserGetByHandle(ctx, handle)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("user.get_by_handle", err)
	}
	row := userFromSQLite(r)
	return &row, nil
}

// GetByHandleOrEmail looks up a user by case-insensitive handle or email.
func (s *UserRepo) GetByHandleOrEmail(ctx context.Context, login string) (*UserRow, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.AppUser
		err error
	)
	r, err = sqliteQ(exec).UserGetByHandleOrEmail(ctx, login)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("user.get_by_login", err)
	}
	row := userFromSQLite(r)
	return &row, nil
}

// ListUsers returns all users ordered by created_at ASC, id ASC.
func (s *UserRepo) ListUsers(ctx context.Context) ([]UserRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.AppUser
		err  error
	)
	rows, err = sqliteQ(exec).UserListAll(ctx)
	if err != nil {
		return nil, wrapErr("user.list", err)
	}
	out := make([]UserRow, len(rows))
	for i, r := range rows {
		out[i] = userFromSQLite(r)
	}
	return out, nil
}

// UpdateProfile updates display_name, email, and avatar_url for id.
func (s *UserRepo) UpdateProfile(ctx context.Context, id, displayName string, email, avatarURL *string, nowMS int64) (bool, error) {
	arg := sqlitegen.UserUpdateProfileParams{
		DisplayName: displayName,
		Email:       nullString(email),
		AvatarUrl:   nullString(avatarURL),
		UpdatedAt:   nowMS,
		ID:          id,
	}
	var updated bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).UserUpdateProfile(ctx, arg)
		if err != nil {
			return wrapErr("user.update_profile", err)
		}
		if n > 0 {
			updated = true
			s.db.markTxDirty(tx, protocol.SliceMaskCollab)
		}
		return nil
	})
	return updated, err
}

// UpdateRoleStatus atomically updates role/status/profile while preventing demoting/disabling
// the last active team owner, and revoking all tokens when disabling a user.
func (s *UserRepo) UpdateRoleStatus(ctx context.Context, id string, role protocol.UserRole, status protocol.UserStatus, displayName string, email *string, nowMS int64) (bool, error) {
	var updated bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		cur, err := sqliteQ(tx).UserGetByID(ctx, id)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return wrapErr("user.update_role.get", err)
		}
		wasActiveTeamOwner := cur.ID != "self" && cur.Role == string(protocol.UserRoleOwner) && cur.Status == string(protocol.UserStatusActive)
		willStayActiveOwner := role == protocol.UserRoleOwner && status == protocol.UserStatusActive
		if wasActiveTeamOwner && !willStayActiveOwner {
			ownerCnt, err := sqliteQ(tx).UserCountActiveTeamOwners(ctx)
			if err != nil {
				return wrapErr("user.update_role.count", err)
			}
			if ownerCnt <= 1 {
				return ErrLastOwner
			}
		}

		arg := sqlitegen.UserUpdateRoleStatusParams{
			Role:        string(role),
			Status:      string(status),
			DisplayName: displayName,
			Email:       nullString(email),
			UpdatedAt:   nowMS,
			ID:          id,
		}
		n, err := sqliteQ(tx).UserUpdateRoleStatus(ctx, arg)
		if err != nil {
			return wrapErr("user.update_role.exec", err)
		}
		if status == protocol.UserStatusDisabled {
			if _, err := sqliteQ(tx).UserRevokeAllUserTokens(ctx, sqlitegen.UserRevokeAllUserTokensParams{
				RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
				UserID:    id,
			}); err != nil {
				return wrapErr("user.update_role.revoke_tokens", err)
			}
		}
		if n > 0 {
			updated = true
			s.db.markTxDirty(tx, protocol.SliceMaskCollab)
		}
		return nil
	})
	return updated, err
}

// UpdatePasswordHash updates password_hash and optionally revokes all other session tokens.
func (s *UserRepo) UpdatePasswordHash(ctx context.Context, userID, passwordHash, keepTokenID string, revokeOtherSessions bool, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		if _, err := sqliteQ(tx).UserUpdatePasswordHash(ctx, sqlitegen.UserUpdatePasswordHashParams{
			PasswordHash: sql.NullString{String: passwordHash, Valid: true},
			UpdatedAt:    nowMS,
			ID:           userID,
		}); err != nil {
			return wrapErr("user.update_password", err)
		}
		if revokeOtherSessions {
			if _, err := sqliteQ(tx).UserRevokeOtherSessions(ctx, sqlitegen.UserRevokeOtherSessionsParams{
				RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
				UserID:    userID,
				ID:        keepTokenID,
			}); err != nil {
				return wrapErr("user.revoke_other_sessions", err)
			}
		}
		return nil
	})
}

// CreateToken inserts a new session or PAT record.
func (s *UserRepo) CreateToken(ctx context.Context, t UserTokenRow) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return insertTokenExec(ctx, tx, t)
	})
}

// AuthenticateTokenHash verifies a SHA-256 token hash against active tokens + active users.
func (s *UserRepo) AuthenticateTokenHash(ctx context.Context, tokenHash string, nowMS int64) (*AuthenticatedUserToken, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.UserGetTokenAuthByHashRow
		err error
	)
	r, err = sqliteQ(exec).UserGetTokenAuthByHash(ctx, tokenHash)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("user.auth_token", err)
	}
	if r.RevokedAt.Valid || r.Status != string(protocol.UserStatusActive) {
		return nil, nil
	}
	if r.ExpiresAt.Valid && nowMS >= r.ExpiresAt.Int64 {
		return nil, nil
	}
	return &AuthenticatedUserToken{
		TokenID:     r.ID,
		UserID:      r.UserID,
		Kind:        protocol.UserTokenKind(r.Kind),
		Name:        r.Name,
		Platform:    r.Platform,
		Scope:       r.Scope,
		LastUsedAt:  optInt64Ptr(r.LastUsedAt),
		ExpiresAt:   optInt64Ptr(r.ExpiresAt),
		Handle:      r.Handle,
		DisplayName: r.DisplayName,
		Email:       optStringPtr(r.Email),
		AvatarURL:   optStringPtr(r.AvatarUrl),
		Role:        protocol.UserRole(r.Role),
		Status:      protocol.UserStatus(r.Status),
	}, nil
}

// TouchTokenLastUsed updates last_used_at for tokenID.
func (s *UserRepo) TouchTokenLastUsed(ctx context.Context, tokenID string, nowMS int64) error {
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("user.touch_token", sqliteQ(tx).UserTouchTokenLastUsed(ctx, sqlitegen.UserTouchTokenLastUsedParams{
			LastUsedAt: sql.NullInt64{Int64: nowMS, Valid: true},
			ID:         tokenID,
		}))
	})
}

// ListTokens lists all tokens owned by userID.
func (s *UserRepo) ListTokens(ctx context.Context, userID string) ([]UserTokenRow, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).UserListTokensByUser(ctx, userID)
	if err != nil {
		return nil, wrapErr("user.list_tokens", err)
	}
	out := make([]UserTokenRow, len(rows))
	for i, r := range rows {
		out[i] = tokenFromSQLite(r)
	}
	return out, nil
}

// RevokeToken revokes one token owned by userID.
func (s *UserRepo) RevokeToken(ctx context.Context, userID, tokenID string, nowMS int64) (bool, error) {
	var revoked bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).UserRevokeTokenByID(ctx, sqlitegen.UserRevokeTokenByIDParams{
			RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
			ID:        tokenID,
			UserID:    userID,
		})
		if err != nil {
			return wrapErr("user.revoke_token", err)
		}
		revoked = n > 0
		return nil
	})
	return revoked, err
}

// RevokeTokenByHash revokes a token by its SHA-256 hash.
func (s *UserRepo) RevokeTokenByHash(ctx context.Context, tokenHash string, nowMS int64) (bool, error) {
	var revoked bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).UserRevokeTokenByHash(ctx, sqlitegen.UserRevokeTokenByHashParams{
			RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
			TokenHash: tokenHash,
		})
		if err != nil {
			return wrapErr("user.revoke_token_hash", err)
		}
		revoked = n > 0
		return nil
	})
	return revoked, err
}

// CreateInvite inserts a new user_invite record.
func (s *UserRepo) CreateInvite(ctx context.Context, inv UserInviteRow) error {
	arg := sqlitegen.UserInsertInviteParams{
		Code:      inv.Code,
		Role:      string(inv.Role),
		CreatedBy: inv.CreatedBy,
		MaxUses:   inv.MaxUses,
		ExpiresAt: nullInt64(inv.ExpiresAt),
		CreatedAt: inv.CreatedAt,
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("user.create_invite", sqliteQ(tx).UserInsertInvite(ctx, arg))
	})
}

// ListInvites returns all invites ordered by created_at DESC.
func (s *UserRepo) ListInvites(ctx context.Context) ([]UserInviteRow, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).UserListInvites(ctx)
	if err != nil {
		return nil, wrapErr("user.list_invites", err)
	}
	out := make([]UserInviteRow, len(rows))
	for i, r := range rows {
		out[i] = inviteFromSQLite(r)
	}
	return out, nil
}

// RevokeInvite revokes an invite code.
func (s *UserRepo) RevokeInvite(ctx context.Context, code string, nowMS int64) (bool, error) {
	var revoked bool
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		n, err := sqliteQ(tx).UserRevokeInvite(ctx, sqlitegen.UserRevokeInviteParams{
			RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
			Code:      code,
		})
		if err != nil {
			return wrapErr("user.revoke_invite", err)
		}
		revoked = n > 0
		return nil
	})
	return revoked, err
}

// RedeemInviteAndCreateUser atomically validates & consumes an invite code, inserts the new user
// with the invite's bound role, and mints their initial session token.
func (s *UserRepo) RedeemInviteAndCreateUser(ctx context.Context, code string, u UserRow, tok UserTokenRow, nowMS int64) (UserRow, error) {
	var created UserRow
	err := s.db.WriteTx(ctx, protocol.SliceMaskCollab, nil, func(tx *db.Tx) error {
		inv, err := sqliteQ(tx).UserGetInvite(ctx, code)
		if db.IsNotFound(err) {
			return ErrInviteInvalid
		}
		if err != nil {
			return wrapErr("user.redeem_invite.get", err)
		}

		n, err := sqliteQ(tx).UserConsumeInvite(ctx, sqlitegen.UserConsumeInviteParams{
			Code:  code,
			NowMs: sql.NullInt64{Int64: nowMS, Valid: true},
		})
		if err != nil {
			return wrapErr("user.redeem_invite.consume", err)
		}
		if n == 0 {
			return ErrInviteInvalid
		}

		u.Role = protocol.UserRole(inv.Role)
		if err := insertUserExec(ctx, tx, u); err != nil {
			return err
		}
		if err := insertTokenExec(ctx, tx, tok); err != nil {
			return err
		}
		created = u
		return nil
	})
	return created, err
}

// UpsertIdentity links an external identity provider subject to a user_id.
func (s *UserRepo) UpsertIdentity(ctx context.Context, id UserIdentityRow) error {
	arg := sqlitegen.UserUpsertIdentityParams{
		Provider:    id.Provider,
		Subject:     id.Subject,
		UserID:      id.UserID,
		Email:       nullString(id.Email),
		ProfileJson: id.ProfileJSON,
		CreatedAt:   id.CreatedAt,
	}
	if arg.ProfileJson == "" {
		arg.ProfileJson = "{}"
	}
	return s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		return wrapErr("user.upsert_identity", sqliteQ(tx).UserUpsertIdentity(ctx, arg))
	})
}
