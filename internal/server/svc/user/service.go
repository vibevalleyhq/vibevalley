// Package user implements the isolated solo/team user account, auth, and invite service.
// It explicitly depends only on store.UserService, kit/core.Clock, and a slice-invalidation hook.
package user

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// Deps declares the explicit, immutable dependencies of the User service.
type Deps struct {
	Repo       *store.UserService
	Clock      kitcore.Clock
	Version    string
	Channel    string
	TeamMode   bool
	SyncSlices func(ctx context.Context, mask protocol.SliceMask)
}

const (
	defaultSessionTTLMS     = int64(90 * 24 * 60 * 60 * 1000) // 90 days
	defaultInviteTTLMS      = int64(7 * 24 * 60 * 60 * 1000)  // 7 days
	tokenLastUsedThrottleMS = int64(60 * 1000)                // 1 minute
	minPasswordLength       = 8
	maxHandleLength         = 32
	maxDisplayNameLength    = 80
)

var reservedHandles = map[string]struct{}{
	"self":     {},
	"everyone": {},
	"here":     {},
	"system":   {},
	"user":     {},
	"agent":    {},
	"admin":    {},
	"root":     {},
}

// VerifiedUserToken is returned by UserService.AuthenticateBearerToken for gateway auth.
type VerifiedUserToken struct {
	TokenID     string
	UserID      string
	Handle      string
	DisplayName string
	Role        protocol.UserRole
	Scope       string
	Name        string
}

// Service owns solo/team user accounts, self-hosted password + invite auth,
// session/PAT bearer tokens, and active user directory lookups.
type Service struct {
	repo       *store.UserService
	clock      kitcore.Clock
	version    string
	channel    string
	teamMode   bool
	syncSlices func(ctx context.Context, mask protocol.SliceMask)

	mu        sync.Mutex
	lastTouch map[string]int64
}

// Open initializes User Service and idempotently seeds the solo local owner ("self")
// so solo mode always works out of the box with zero setup.
func Open(ctx context.Context, deps Deps) (*Service, error) {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	if err := deps.Repo.EnsureSelfOwner(ctx, clk.Now().UnixMilli()); err != nil {
		return nil, err
	}
	return &Service{
		repo:       deps.Repo,
		clock:      clk,
		version:    deps.Version,
		channel:    deps.Channel,
		teamMode:   deps.TeamMode,
		syncSlices: deps.SyncSlices,
		lastTouch:  make(map[string]int64),
	}, nil
}

func (u *Service) nowMS() int64 {
	return u.clock.Now().UnixMilli()
}

// IsTeamMode reports whether multi-user team mode is active.
func (u *Service) IsTeamMode() bool {
	return u != nil && u.teamMode
}

func (u *Service) notifyChange(ctx context.Context) {
	if u.syncSlices != nil {
		u.syncSlices(ctx, protocol.SliceMaskCollab)
	}
}

func serverHostName() string {
	if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
		return strings.TrimSpace(h)
	}
	return "vibevalley"
}

func validateHandle(raw string, allowSelf bool) (string, *protocol.ApiError) {
	h := strings.ToLower(strings.TrimSpace(raw))
	h = strings.TrimPrefix(h, "@")
	if len(h) < 2 || len(h) > maxHandleLength {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "handle must be 2-32 lowercase characters [a-z0-9._-]")
	}
	if !((h[0] >= 'a' && h[0] <= 'z') || (h[0] >= '0' && h[0] <= '9')) {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "handle must start with a lowercase letter or digit")
	}
	for i := 0; i < len(h); i++ {
		b := h[i]
		if !((b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '.' || b == '_' || b == '-') {
			return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "handle may only contain lowercase letters, digits, '.', '_', '-'")
		}
	}
	if !allowSelf {
		if _, reserved := reservedHandles[h]; reserved {
			return "", protocol.NewApiError(protocol.BizCodeInvalidInput, fmt.Sprintf("handle %q is reserved", h))
		}
	}
	return h, nil
}

func normalizeEmail(raw *string) *string {
	if raw == nil {
		return nil
	}
	s := strings.ToLower(strings.TrimSpace(*raw))
	if s == "" {
		return nil
	}
	return &s
}

func normalizeDisplayName(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	if len(s) > maxDisplayNameLength {
		s = s[:maxDisplayNameLength]
	}
	return s
}

func platformString(p *protocol.RemotePlatform) string {
	if p == nil || *p == "" {
		return string(protocol.RemotePlatformOther)
	}
	return string(*p)
}

func deviceLabel(raw *string, fallback string) string {
	if raw != nil && strings.TrimSpace(*raw) != "" {
		return strings.TrimSpace(*raw)
	}
	return fallback
}

// AuthStatus returns solo/team mode and whether initial team owner bootstrap is still required.
func (u *Service) AuthStatus(ctx context.Context) (protocol.AuthStatus, *protocol.ApiError) {
	needsBootstrap := false
	if u.teamMode {
		cnt, err := u.repo.CountActiveTeamOwners(ctx)
		if err != nil {
			return protocol.AuthStatus{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		needsBootstrap = cnt == 0
	}
	return protocol.AuthStatus{
		TeamMode:       u.teamMode,
		NeedsBootstrap: needsBootstrap,
		ServerName:     serverHostName(),
		Version:        u.version,
		Channel:        u.channel,
	}, nil
}

// Bootstrap creates the initial Team Owner account on an uninitialized team server and returns a session token.
func (u *Service) Bootstrap(ctx context.Context, req protocol.AuthBootstrapRequest) (protocol.AuthLoginResult, *protocol.ApiError) {
	if !u.teamMode {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeForbidden, "auth.bootstrap is only available in team mode")
	}
	handle, apiErr := validateHandle(req.Handle, false)
	if apiErr != nil {
		return protocol.AuthLoginResult{}, apiErr
	}
	if len(req.Password) < minPasswordLength {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "password must be at least 8 characters")
	}
	pwHash, err := store.HashPassword(req.Password)
	if err != nil {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	now := u.nowMS()
	exp := now + defaultSessionTTLMS
	rawTok, tokHash, tokPref, err := store.GeneratePrefixedSecretToken(store.SessionTokenPrefix, 32)
	if err != nil {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	user := store.UserRow{
		ID:           newID("usr"),
		Handle:       handle,
		DisplayName:  normalizeDisplayName(req.DisplayName, handle),
		Email:        normalizeEmail(req.Email),
		PasswordHash: &pwHash,
		Role:         protocol.UserRoleOwner,
		Status:       protocol.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	tok := store.UserTokenRow{
		ID:          newID("tok"),
		UserID:      user.ID,
		Kind:        protocol.UserTokenKindSession,
		Name:        deviceLabel(req.DeviceName, "bootstrap"),
		Platform:    platformString(req.Platform),
		TokenHash:   tokHash,
		TokenPrefix: tokPref,
		Scope:       protocol.ScopeRemoteClient,
		CreatedAt:   now,
		ExpiresAt:   &exp,
	}
	if err := u.repo.BootstrapOwner(ctx, user, tok); err != nil {
		if errors.Is(err, store.ErrAlreadyBootstrapped) {
			return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeForbidden, "team owner already initialized")
		}
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeRefused, err.Error())
	}
	u.notifyChange(ctx)
	return protocol.AuthLoginResult{
		User:       user.Summary(),
		Token:      rawTok,
		TokenId:    tok.ID,
		ExpiresAt:  &exp,
		ServerName: serverHostName(),
		Version:    u.version,
	}, nil
}

// Login authenticates an active team user by handle or email + password and mints a vv_ses_ token.
func (u *Service) Login(ctx context.Context, req protocol.AuthLoginRequest) (protocol.AuthLoginResult, *protocol.ApiError) {
	login := strings.TrimSpace(strings.TrimPrefix(req.User, "@"))
	if login == "" || req.Password == "" {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "user and password are required")
	}
	row, err := u.repo.GetByHandleOrEmail(ctx, login)
	if err != nil {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil || row.Status != protocol.UserStatusActive || row.PasswordHash == nil || !store.VerifyPassword(req.Password, *row.PasswordHash) {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "invalid credentials")
	}
	now := u.nowMS()
	exp := now + defaultSessionTTLMS
	rawTok, tokHash, tokPref, err := store.GeneratePrefixedSecretToken(store.SessionTokenPrefix, 32)
	if err != nil {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	tok := store.UserTokenRow{
		ID:          newID("tok"),
		UserID:      row.ID,
		Kind:        protocol.UserTokenKindSession,
		Name:        deviceLabel(req.DeviceName, "session"),
		Platform:    platformString(req.Platform),
		TokenHash:   tokHash,
		TokenPrefix: tokPref,
		Scope:       protocol.ScopeRemoteClient,
		CreatedAt:   now,
		ExpiresAt:   &exp,
	}
	if err := u.repo.CreateToken(ctx, tok); err != nil {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.AuthLoginResult{
		User:       row.Summary(),
		Token:      rawTok,
		TokenId:    tok.ID,
		ExpiresAt:  &exp,
		ServerName: serverHostName(),
		Version:    u.version,
	}, nil
}

// Register redeems a team invite code, creates the user with the invite's bound role, and mints a vv_ses_ token.
func (u *Service) Register(ctx context.Context, req protocol.AuthRegisterRequest) (protocol.AuthLoginResult, *protocol.ApiError) {
	if !u.teamMode {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeForbidden, "auth.register is only available in team mode")
	}
	code := strings.TrimSpace(req.InviteCode)
	if code == "" {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "inviteCode is required")
	}
	handle, apiErr := validateHandle(req.Handle, false)
	if apiErr != nil {
		return protocol.AuthLoginResult{}, apiErr
	}
	if len(req.Password) < minPasswordLength {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "password must be at least 8 characters")
	}
	pwHash, err := store.HashPassword(req.Password)
	if err != nil {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	now := u.nowMS()
	exp := now + defaultSessionTTLMS
	rawTok, tokHash, tokPref, err := store.GeneratePrefixedSecretToken(store.SessionTokenPrefix, 32)
	if err != nil {
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	user := store.UserRow{
		ID:           newID("usr"),
		Handle:       handle,
		DisplayName:  normalizeDisplayName(req.DisplayName, handle),
		Email:        normalizeEmail(req.Email),
		PasswordHash: &pwHash,
		Role:         protocol.UserRoleMember,
		Status:       protocol.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	tok := store.UserTokenRow{
		ID:          newID("tok"),
		UserID:      user.ID,
		Kind:        protocol.UserTokenKindSession,
		Name:        deviceLabel(req.DeviceName, "session"),
		Platform:    platformString(req.Platform),
		TokenHash:   tokHash,
		TokenPrefix: tokPref,
		Scope:       protocol.ScopeRemoteClient,
		CreatedAt:   now,
		ExpiresAt:   &exp,
	}
	created, err := u.repo.RedeemInviteAndCreateUser(ctx, code, user, tok, now)
	if err != nil {
		if errors.Is(err, store.ErrInviteInvalid) {
			return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeUnauthorized, err.Error())
		}
		return protocol.AuthLoginResult{}, protocol.NewApiError(protocol.BizCodeRefused, err.Error())
	}
	u.notifyChange(ctx)
	return protocol.AuthLoginResult{
		User:       created.Summary(),
		Token:      rawTok,
		TokenId:    tok.ID,
		ExpiresAt:  &exp,
		ServerName: serverHostName(),
		Version:    u.version,
	}, nil
}

// Logout revokes the caller's active session/PAT token (no-op for local owner).
func (u *Service) Logout(ctx context.Context) *protocol.ApiError {
	caller := actor.From(ctx)
	if caller.TokenID == "" {
		return nil
	}
	if _, err := u.repo.RevokeToken(ctx, caller.UserID, caller.TokenID, u.nowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// ChangePassword rotates the caller's password and optionally revokes other active sessions.
func (u *Service) ChangePassword(ctx context.Context, req protocol.AuthPasswordChangeRequest) *protocol.ApiError {
	caller := actor.From(ctx)
	if caller.UserID == "self" {
		return protocol.NewApiError(protocol.BizCodeForbidden, "solo local user has no password")
	}
	row, err := u.repo.GetUser(ctx, caller.UserID)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.NewApiError(protocol.BizCodeNotFound, "user not found")
	}
	if row.PasswordHash != nil && !store.VerifyPassword(req.CurrentPassword, *row.PasswordHash) {
		return protocol.NewApiError(protocol.BizCodeUnauthorized, "current password is incorrect")
	}
	if len(req.NewPassword) < minPasswordLength {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, "new password must be at least 8 characters")
	}
	newHash, err := store.HashPassword(req.NewPassword)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	revokeOthers := true
	if req.RevokeOtherSessions != nil {
		revokeOthers = *req.RevokeOtherSessions
	}
	if err := u.repo.UpdatePasswordHash(ctx, caller.UserID, newHash, caller.TokenID, revokeOthers, u.nowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// TokenList returns all sessions and PATs owned by the calling user.
func (u *Service) TokenList(ctx context.Context) ([]protocol.UserTokenSummary, *protocol.ApiError) {
	caller := actor.From(ctx)
	rows, err := u.repo.ListTokens(ctx, caller.UserID)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	out := make([]protocol.UserTokenSummary, len(rows))
	for i, r := range rows {
		out[i] = r.Summary()
	}
	return out, nil
}

// TokenCreate mints a Personal Access Token (`vv_pat_*`) for the calling user.
func (u *Service) TokenCreate(ctx context.Context, req protocol.UserTokenCreateRequest) (protocol.UserTokenCreateResult, *protocol.ApiError) {
	caller := actor.From(ctx)
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.UserTokenCreateResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "token name is required")
	}
	scope := protocol.ScopeRemoteClient
	if req.Scope != nil && strings.TrimSpace(*req.Scope) != "" {
		scope = strings.TrimSpace(*req.Scope)
	}
	now := u.nowMS()
	var exp *int64
	if req.ExpiresInDays != nil && *req.ExpiresInDays > 0 {
		v := now + (*req.ExpiresInDays)*24*60*60*1000
		exp = &v
	}
	rawTok, tokHash, tokPref, err := store.GeneratePrefixedSecretToken(store.PATTokenPrefix, 32)
	if err != nil {
		return protocol.UserTokenCreateResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	tok := store.UserTokenRow{
		ID:          newID("tok"),
		UserID:      caller.UserID,
		Kind:        protocol.UserTokenKindPat,
		Name:        name,
		Platform:    string(protocol.RemotePlatformCli),
		TokenHash:   tokHash,
		TokenPrefix: tokPref,
		Scope:       scope,
		CreatedAt:   now,
		ExpiresAt:   exp,
	}
	if err := u.repo.CreateToken(ctx, tok); err != nil {
		return protocol.UserTokenCreateResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.UserTokenCreateResult{
		TokenSummary: tok.Summary(),
		Token:        rawTok,
	}, nil
}

// TokenRevoke revokes one of the caller's tokens by ID.
func (u *Service) TokenRevoke(ctx context.Context, id string) *protocol.ApiError {
	caller := actor.From(ctx)
	ok, err := u.repo.RevokeToken(ctx, caller.UserID, strings.TrimSpace(id), u.nowMS())
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return protocol.NewApiError(protocol.BizCodeNotFound, "token not found")
	}
	return nil
}

// Me returns the calling user's profile summary.
func (u *Service) Me(ctx context.Context) (protocol.UserSummary, *protocol.ApiError) {
	caller := actor.From(ctx)
	row, err := u.repo.GetUser(ctx, caller.UserID)
	if err != nil {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.UserSummary{
			Id:            caller.UserID,
			ParticipantId: caller.ParticipantString(),
			Handle:        caller.Handle,
			DisplayName:   caller.DisplayName,
			Role:          caller.Role,
			Status:        protocol.UserStatusActive,
		}, nil
	}
	return row.Summary(), nil
}

// List returns all team users (excluding solo "self" in team mode unless it's the only user).
func (u *Service) List(ctx context.Context) ([]protocol.UserSummary, *protocol.ApiError) {
	rows, err := u.repo.ListUsers(ctx)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	out := make([]protocol.UserSummary, 0, len(rows))
	for _, r := range rows {
		if u.teamMode && r.ID == "self" {
			continue
		}
		out = append(out, r.Summary())
	}
	return out, nil
}

// ListActiveSummaries returns active user summaries for CollabSlice.Users.
func (u *Service) ListActiveSummaries(ctx context.Context) []protocol.UserSummary {
	all, apiErr := u.List(ctx)
	if apiErr != nil {
		return nil
	}
	out := make([]protocol.UserSummary, 0, len(all))
	for _, usr := range all {
		if usr.Status == protocol.UserStatusActive {
			out = append(out, usr)
		}
	}
	return out
}

// ResolveHandle resolves a handle (with or without leading '@') to an active UserRow.
func (u *Service) ResolveHandle(ctx context.Context, raw string) (*store.UserRow, error) {
	h := strings.TrimSpace(strings.TrimPrefix(raw, "@"))
	if h == "" {
		return nil, nil
	}
	row, err := u.repo.GetByHandle(ctx, h)
	if err != nil || row == nil || row.Status != protocol.UserStatusActive {
		return nil, err
	}
	return row, nil
}

// Create creates a team user directly (owner/admin only; only owner can create owner/admin).
func (u *Service) Create(ctx context.Context, req protocol.UserCreateRequest) (protocol.UserSummary, *protocol.ApiError) {
	caller := actor.From(ctx)
	role := protocol.UserRoleMember
	if req.Role != nil {
		role = *req.Role
	}
	if role.IsAdmin() && caller.Role != protocol.UserRoleOwner {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeForbidden, "only owner can create owner or admin accounts")
	}
	handle, apiErr := validateHandle(req.Handle, false)
	if apiErr != nil {
		return protocol.UserSummary{}, apiErr
	}
	var pwHash *string
	if req.Password != nil && *req.Password != "" {
		if len(*req.Password) < minPasswordLength {
			return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "password must be at least 8 characters")
		}
		h, err := store.HashPassword(*req.Password)
		if err != nil {
			return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
		}
		pwHash = &h
	}
	now := u.nowMS()
	row := store.UserRow{
		ID:           newID("usr"),
		Handle:       handle,
		DisplayName:  normalizeDisplayName(req.DisplayName, handle),
		Email:        normalizeEmail(req.Email),
		PasswordHash: pwHash,
		Role:         role,
		Status:       protocol.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := u.repo.CreateUser(ctx, row); err != nil {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeRefused, err.Error())
	}
	u.notifyChange(ctx)
	return row.Summary(), nil
}

// Update modifies a user's role, status, displayName, or email (owner/admin only).
func (u *Service) Update(ctx context.Context, req protocol.UserUpdateRequest) (protocol.UserSummary, *protocol.ApiError) {
	caller := actor.From(ctx)
	target, err := u.repo.GetUser(ctx, strings.TrimSpace(req.Id))
	if err != nil {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if target == nil {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeNotFound, "user not found")
	}
	nextRole := target.Role
	if req.Role != nil {
		nextRole = *req.Role
	}
	nextStatus := target.Status
	if req.Status != nil {
		nextStatus = *req.Status
	}
	if (target.Role.IsAdmin() || nextRole.IsAdmin()) && caller.Role != protocol.UserRoleOwner {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeForbidden, "only owner can modify owner or admin accounts")
	}
	nextName := target.DisplayName
	if req.DisplayName != nil {
		nextName = normalizeDisplayName(*req.DisplayName, target.Handle)
	}
	nextEmail := target.Email
	if req.Email != nil {
		nextEmail = normalizeEmail(req.Email)
	}
	ok, err := u.repo.UpdateRoleStatus(ctx, target.ID, nextRole, nextStatus, nextName, nextEmail, u.nowMS())
	if err != nil {
		if errors.Is(err, store.ErrLastOwner) {
			return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeForbidden, err.Error())
		}
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeRefused, err.Error())
	}
	if !ok {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeNotFound, "user not found")
	}
	updated, _ := u.repo.GetUser(ctx, target.ID)
	u.notifyChange(ctx)
	if updated == nil {
		return target.Summary(), nil
	}
	return updated.Summary(), nil
}

// UpdateProfile updates the caller's own displayName, email, or avatarUrl.
func (u *Service) UpdateProfile(ctx context.Context, req protocol.UserProfileUpdateRequest) (protocol.UserSummary, *protocol.ApiError) {
	caller := actor.From(ctx)
	cur, err := u.repo.GetUser(ctx, caller.UserID)
	if err != nil {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if cur == nil {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeNotFound, "user not found")
	}
	nextName := cur.DisplayName
	if req.DisplayName != nil {
		nextName = normalizeDisplayName(*req.DisplayName, cur.Handle)
	}
	nextEmail := cur.Email
	if req.Email != nil {
		nextEmail = normalizeEmail(req.Email)
	}
	nextAvatar := cur.AvatarURL
	if req.AvatarUrl != nil {
		s := strings.TrimSpace(*req.AvatarUrl)
		if s == "" {
			nextAvatar = nil
		} else {
			nextAvatar = &s
		}
	}
	if _, err := u.repo.UpdateProfile(ctx, cur.ID, nextName, nextEmail, nextAvatar, u.nowMS()); err != nil {
		return protocol.UserSummary{}, protocol.NewApiError(protocol.BizCodeRefused, err.Error())
	}
	updated, _ := u.repo.GetUser(ctx, cur.ID)
	u.notifyChange(ctx)
	if updated == nil {
		return cur.Summary(), nil
	}
	return updated.Summary(), nil
}

// InviteCreate issues a new team invite code (owner/admin only; only owner can invite admin).
func (u *Service) InviteCreate(ctx context.Context, req protocol.UserInviteCreateRequest) (protocol.UserInviteSummary, *protocol.ApiError) {
	caller := actor.From(ctx)
	role := protocol.UserRoleMember
	if req.Role != nil {
		role = *req.Role
	}
	if role == protocol.UserRoleOwner {
		return protocol.UserInviteSummary{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invite role must be member or admin")
	}
	if role == protocol.UserRoleAdmin && caller.Role != protocol.UserRoleOwner {
		return protocol.UserInviteSummary{}, protocol.NewApiError(protocol.BizCodeForbidden, "only owner can create admin invites")
	}
	maxUses := int64(1)
	if req.MaxUses != nil && *req.MaxUses >= 0 {
		maxUses = *req.MaxUses
	}
	now := u.nowMS()
	exp := now + defaultInviteTTLMS
	if req.ExpiresInHours != nil && *req.ExpiresInHours > 0 {
		exp = now + (*req.ExpiresInHours)*60*60*1000
	}
	code, _, _, err := store.GeneratePrefixedSecretToken(store.InviteCodePrefix, 16)
	if err != nil {
		return protocol.UserInviteSummary{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	inv := store.UserInviteRow{
		Code:      code,
		Role:      role,
		CreatedBy: caller.UserID,
		MaxUses:   maxUses,
		ExpiresAt: &exp,
		CreatedAt: now,
	}
	if err := u.repo.CreateInvite(ctx, inv); err != nil {
		return protocol.UserInviteSummary{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return inv.Summary(), nil
}

// InviteList returns all team invites.
func (u *Service) InviteList(ctx context.Context) ([]protocol.UserInviteSummary, *protocol.ApiError) {
	rows, err := u.repo.ListInvites(ctx)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	out := make([]protocol.UserInviteSummary, len(rows))
	for i, r := range rows {
		out[i] = r.Summary()
	}
	return out, nil
}

// InviteRevoke revokes an invite code.
func (u *Service) InviteRevoke(ctx context.Context, code string) *protocol.ApiError {
	ok, err := u.repo.RevokeInvite(ctx, strings.TrimSpace(code), u.nowMS())
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return protocol.NewApiError(protocol.BizCodeNotFound, "invite not found")
	}
	return nil
}

// AuthenticateBearerToken verifies a vv_ses_ or vv_pat_ bearer token and throttles last_used_at updates.
func (u *Service) AuthenticateBearerToken(ctx context.Context, rawToken string) (VerifiedUserToken, bool) {
	if !strings.HasPrefix(rawToken, store.SessionTokenPrefix) && !strings.HasPrefix(rawToken, store.PATTokenPrefix) {
		return VerifiedUserToken{}, false
	}
	now := u.nowMS()
	authed, err := u.repo.AuthenticateTokenHash(ctx, store.HashBearerToken(rawToken), now)
	if err != nil || authed == nil {
		return VerifiedUserToken{}, false
	}
	shouldTouch := false
	u.mu.Lock()
	if prev, ok := u.lastTouch[authed.TokenID]; !ok || now-prev >= tokenLastUsedThrottleMS {
		u.lastTouch[authed.TokenID] = now
		shouldTouch = true
	}
	u.mu.Unlock()
	if shouldTouch {
		_ = u.repo.TouchTokenLastUsed(ctx, authed.TokenID, now)
	}
	return VerifiedUserToken{
		TokenID:     authed.TokenID,
		UserID:      authed.UserID,
		Handle:      authed.Handle,
		DisplayName: authed.DisplayName,
		Role:        authed.Role,
		Scope:       authed.Scope,
		Name:        authed.Name,
	}, true
}

func newID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return prefix + "_" + hex.EncodeToString(buf[:])
}
