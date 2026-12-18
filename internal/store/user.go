package store

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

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

// UserService provides dual-backend persistence for app_user, user_identity, user_token,
// user_invite, and channel_policy.
type UserService struct {
	db *Database
}

func newUserService(d *Database) *UserService {
	return &UserService{db: d}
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
func (s *UserService) EnsureSelfOwner(ctx context.Context, nowMS int64) error {
	exec := s.db.writer()
	return wrapErr("user.ensure_self", sqliteQ(exec).UserEnsureSelf(ctx, sqlitegen.UserEnsureSelfParams{
		CreatedAt: nowMS,
		UpdatedAt: nowMS,
	}))
}

// CountActiveTeamOwners returns the count of active owner accounts excluding solo `"self"`.
func (s *UserService) CountActiveTeamOwners(ctx context.Context) (int64, error) {
	exec := s.db.reader()
	n, err := sqliteQ(exec).UserCountActiveTeamOwners(ctx)
	return n, wrapErr("user.count_team_owners", err)
}

// BootstrapOwner atomically creates the first team owner + initial session token when no team owner exists.
func (s *UserService) BootstrapOwner(ctx context.Context, u UserRow, tok UserTokenRow) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		var (
			cnt int64
			err error
		)
		cnt, err = sqliteQ(tx).UserCountActiveTeamOwners(ctx)
		if err != nil {
			return struct{}{}, wrapErr("user.bootstrap.count", err)
		}
		if cnt > 0 {
			return struct{}{}, ErrAlreadyBootstrapped
		}
		if err := insertUserExec(ctx, tx, u); err != nil {
			return struct{}{}, err
		}
		if err := insertTokenExec(ctx, tx, tok); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	})
	return err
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
func (s *UserService) CreateUser(ctx context.Context, u UserRow) error {
	return insertUserExec(ctx, s.db.writer(), u)
}

// GetUser fetches a user by primary key ID, returning (nil, nil) if not found.
func (s *UserService) GetUser(ctx context.Context, id string) (*UserRow, error) {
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
func (s *UserService) GetByHandle(ctx context.Context, handle string) (*UserRow, error) {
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
func (s *UserService) GetByHandleOrEmail(ctx context.Context, login string) (*UserRow, error) {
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
func (s *UserService) ListUsers(ctx context.Context) ([]UserRow, error) {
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
func (s *UserService) UpdateProfile(ctx context.Context, id, displayName string, email, avatarURL *string, nowMS int64) (bool, error) {
	arg := sqlitegen.UserUpdateProfileParams{
		DisplayName: displayName,
		Email:       nullString(email),
		AvatarUrl:   nullString(avatarURL),
		UpdatedAt:   nowMS,
		ID:          id,
	}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).UserUpdateProfile(ctx, arg)
	return n > 0, wrapErr("user.update_profile", err)
}

// UpdateRoleStatus atomically updates role/status/profile while preventing demoting/disabling
// the last active team owner, and revoking all tokens when disabling a user.
func (s *UserService) UpdateRoleStatus(ctx context.Context, id string, role protocol.UserRole, status protocol.UserStatus, displayName string, email *string, nowMS int64) (bool, error) {
	updated, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (bool, error) {
		var (
			cur sqlitegen.AppUser
			err error
		)
		cur, err = sqliteQ(tx).UserGetByID(ctx, id)
		if db.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, wrapErr("user.update_role.get", err)
		}
		wasActiveTeamOwner := cur.ID != "self" && cur.Role == string(protocol.UserRoleOwner) && cur.Status == string(protocol.UserStatusActive)
		willStayActiveOwner := role == protocol.UserRoleOwner && status == protocol.UserStatusActive
		if wasActiveTeamOwner && !willStayActiveOwner {
			var ownerCnt int64
			ownerCnt, err = sqliteQ(tx).UserCountActiveTeamOwners(ctx)
			if err != nil {
				return false, wrapErr("user.update_role.count", err)
			}
			if ownerCnt <= 1 {
				return false, ErrLastOwner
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
		var n int64
		n, err = sqliteQ(tx).UserUpdateRoleStatus(ctx, arg)
		if err != nil {
			return false, wrapErr("user.update_role.exec", err)
		}
		if status == protocol.UserStatusDisabled {
			_, err = sqliteQ(tx).UserRevokeAllUserTokens(ctx, sqlitegen.UserRevokeAllUserTokensParams{
				RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
				UserID:    id,
			})
			if err != nil {
				return false, wrapErr("user.update_role.revoke_tokens", err)
			}
		}
		return n > 0, nil
	})
	return updated, err
}

// UpdatePasswordHash updates password_hash and optionally revokes all other session tokens.
func (s *UserService) UpdatePasswordHash(ctx context.Context, userID, passwordHash, keepTokenID string, revokeOtherSessions bool, nowMS int64) error {
	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		var err error
		_, err = sqliteQ(tx).UserUpdatePasswordHash(ctx, sqlitegen.UserUpdatePasswordHashParams{
			PasswordHash: sql.NullString{String: passwordHash, Valid: true},
			UpdatedAt:    nowMS,
			ID:           userID,
		})
		if err != nil {
			return struct{}{}, wrapErr("user.update_password", err)
		}
		if revokeOtherSessions {
			_, err = sqliteQ(tx).UserRevokeOtherSessions(ctx, sqlitegen.UserRevokeOtherSessionsParams{
				RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
				UserID:    userID,
				ID:        keepTokenID,
			})
			if err != nil {
				return struct{}{}, wrapErr("user.revoke_other_sessions", err)
			}
		}
		return struct{}{}, nil
	})
	return err
}

// CreateToken inserts a new session or PAT record.
func (s *UserService) CreateToken(ctx context.Context, t UserTokenRow) error {
	return insertTokenExec(ctx, s.db.writer(), t)
}

// AuthenticateTokenHash verifies a SHA-256 token hash against active tokens + active users.
func (s *UserService) AuthenticateTokenHash(ctx context.Context, tokenHash string, nowMS int64) (*AuthenticatedUserToken, error) {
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
func (s *UserService) TouchTokenLastUsed(ctx context.Context, tokenID string, nowMS int64) error {
	exec := s.db.writer()
	return wrapErr("user.touch_token", sqliteQ(exec).UserTouchTokenLastUsed(ctx, sqlitegen.UserTouchTokenLastUsedParams{
		LastUsedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		ID:         tokenID,
	}))
}

// ListTokens lists all tokens owned by userID.
func (s *UserService) ListTokens(ctx context.Context, userID string) ([]UserTokenRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.UserToken
		err  error
	)
	rows, err = sqliteQ(exec).UserListTokensByUser(ctx, userID)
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
func (s *UserService) RevokeToken(ctx context.Context, userID, tokenID string, nowMS int64) (bool, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).UserRevokeTokenByID(ctx, sqlitegen.UserRevokeTokenByIDParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		ID:        tokenID,
		UserID:    userID,
	})
	return n > 0, wrapErr("user.revoke_token", err)
}

// RevokeTokenByHash revokes a token by its SHA-256 hash.
func (s *UserService) RevokeTokenByHash(ctx context.Context, tokenHash string, nowMS int64) (bool, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).UserRevokeTokenByHash(ctx, sqlitegen.UserRevokeTokenByHashParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		TokenHash: tokenHash,
	})
	return n > 0, wrapErr("user.revoke_token_hash", err)
}

// CreateInvite inserts a new user_invite record.
func (s *UserService) CreateInvite(ctx context.Context, inv UserInviteRow) error {
	arg := sqlitegen.UserInsertInviteParams{
		Code:      inv.Code,
		Role:      string(inv.Role),
		CreatedBy: inv.CreatedBy,
		MaxUses:   inv.MaxUses,
		ExpiresAt: nullInt64(inv.ExpiresAt),
		CreatedAt: inv.CreatedAt,
	}
	exec := s.db.writer()
	return wrapErr("user.create_invite", sqliteQ(exec).UserInsertInvite(ctx, arg))
}

// ListInvites returns all invites ordered by created_at DESC.
func (s *UserService) ListInvites(ctx context.Context) ([]UserInviteRow, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.UserInvite
		err  error
	)
	rows, err = sqliteQ(exec).UserListInvites(ctx)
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
func (s *UserService) RevokeInvite(ctx context.Context, code string, nowMS int64) (bool, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).UserRevokeInvite(ctx, sqlitegen.UserRevokeInviteParams{
		RevokedAt: sql.NullInt64{Int64: nowMS, Valid: true},
		Code:      code,
	})
	return n > 0, wrapErr("user.revoke_invite", err)
}

// RedeemInviteAndCreateUser atomically validates & consumes an invite code, inserts the new user
// with the invite's bound role, and mints their initial session token.
func (s *UserService) RedeemInviteAndCreateUser(ctx context.Context, code string, u UserRow, tok UserTokenRow, nowMS int64) (UserRow, error) {
	created, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (UserRow, error) {
		var (
			inv sqlitegen.UserInvite
			err error
		)
		inv, err = sqliteQ(tx).UserGetInvite(ctx, code)
		if db.IsNotFound(err) {
			return UserRow{}, ErrInviteInvalid
		}
		if err != nil {
			return UserRow{}, wrapErr("user.redeem_invite.get", err)
		}

		var n int64
		n, err = sqliteQ(tx).UserConsumeInvite(ctx, sqlitegen.UserConsumeInviteParams{
			Code:  code,
			NowMs: sql.NullInt64{Int64: nowMS, Valid: true},
		})
		if err != nil {
			return UserRow{}, wrapErr("user.redeem_invite.consume", err)
		}
		if n == 0 {
			return UserRow{}, ErrInviteInvalid
		}

		u.Role = protocol.UserRole(inv.Role)
		if err := insertUserExec(ctx, tx, u); err != nil {
			return UserRow{}, err
		}
		if err := insertTokenExec(ctx, tx, tok); err != nil {
			return UserRow{}, err
		}
		return u, nil
	})
	return created, err
}

// UpsertIdentity links an external identity provider subject to a user_id.
func (s *UserService) UpsertIdentity(ctx context.Context, id UserIdentityRow) error {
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
	exec := s.db.writer()
	return wrapErr("user.upsert_identity", sqliteQ(exec).UserUpsertIdentity(ctx, arg))
}

const (
	// SessionTokenPrefix prefixes team login session bearer tokens.
	SessionTokenPrefix = "vv_ses_"
	// PATTokenPrefix prefixes team personal access tokens for CLI / automation.
	PATTokenPrefix = "vv_pat_"
	// InviteCodePrefix prefixes team invitation codes.
	InviteCodePrefix = "vv_inv_"

	passwordAlgoLabel  = "pbkdf2-sha256"
	passwordIterations = 210000
	passwordSaltBytes  = 16
	passwordKeyBytes   = 32
)

// HashPassword hashes a plaintext password with PBKDF2-HMAC-SHA256 and a random 16-byte salt.
func HashPassword(plain string) (string, error) {
	if len(plain) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	dk, err := pbkdf2.Key(sha256.New, plain, salt, passwordIterations, passwordKeyBytes)
	if err != nil {
		return "", fmt.Errorf("derive password key: %w", err)
	}
	return fmt.Sprintf("%s$%d$%s$%s", passwordAlgoLabel, passwordIterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

// VerifyPassword verifies plain against an encoded PBKDF2-HMAC-SHA256 hash in constant time.
func VerifyPassword(plain, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != passwordAlgoLabel {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 10000 || iters > 5_000_000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, plain, salt, iters, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// GeneratePrefixedSecretToken mints a high-entropy random secret with prefix and returns
// (rawToken, sha256HexHash, displayPrefix, err).
func GeneratePrefixedSecretToken(prefix string, numBytes int) (rawToken, tokenHash, tokenPrefix string, err error) {
	if numBytes <= 0 {
		numBytes = 32
	}
	buf := make([]byte, numBytes)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate random secret: %w", err)
	}
	rawToken = prefix + hex.EncodeToString(buf)
	tokenHash = HashBearerToken(rawToken)
	prefLen := min(len(prefix)+6, len(rawToken))
	tokenPrefix = rawToken[:prefLen]
	return rawToken, tokenHash, tokenPrefix, nil
}

// HashBearerToken computes the canonical lowercase SHA-256 hex digest of a raw bearer token.
func HashBearerToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
