package protocol

import "encoding/json"

// UserRole defines the 3-role team RBAC hierarchy.
type UserRole string

const (
	UserRoleOwner  UserRole = "owner"
	UserRoleAdmin  UserRole = "admin"
	UserRoleMember UserRole = "member"
)

var AllUserRoles = []UserRole{UserRoleOwner, UserRoleAdmin, UserRoleMember}

func ParseUserRole(s string) (UserRole, bool) {
	switch UserRole(s) {
	case UserRoleOwner, UserRoleAdmin, UserRoleMember:
		return UserRole(s), true
	default:
		return "", false
	}
}

func (r *UserRole) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "UserRole", ParseUserRole, r)
}

// IsAdmin reports whether role has administrative privileges (owner or admin).
func (r UserRole) IsAdmin() bool {
	return r == UserRoleOwner || r == UserRoleAdmin
}

// UserStatus discriminates active vs disabled accounts.
type UserStatus string

const (
	UserStatusActive   UserStatus = "active"
	UserStatusDisabled UserStatus = "disabled"
)

var AllUserStatuses = []UserStatus{UserStatusActive, UserStatusDisabled}

func ParseUserStatus(s string) (UserStatus, bool) {
	switch UserStatus(s) {
	case UserStatusActive, UserStatusDisabled:
		return UserStatus(s), true
	default:
		return "", false
	}
}

func (s *UserStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "UserStatus", ParseUserStatus, s)
}

// UserTokenKind discriminates login session tokens (vv_ses_) vs CLI PATs (vv_pat_).
type UserTokenKind string

const (
	UserTokenKindSession UserTokenKind = "session"
	UserTokenKindPat     UserTokenKind = "pat"
)

var AllUserTokenKinds = []UserTokenKind{UserTokenKindSession, UserTokenKindPat}

func ParseUserTokenKind(s string) (UserTokenKind, bool) {
	switch UserTokenKind(s) {
	case UserTokenKindSession, UserTokenKindPat:
		return UserTokenKind(s), true
	default:
		return "", false
	}
}

func (k *UserTokenKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "UserTokenKind", ParseUserTokenKind, k)
}

// ChannelVisibility discriminates public vs private channels.
type ChannelVisibility string

const (
	ChannelVisibilityPublic  ChannelVisibility = "public"
	ChannelVisibilityPrivate ChannelVisibility = "private"
)

var AllChannelVisibilities = []ChannelVisibility{ChannelVisibilityPublic, ChannelVisibilityPrivate}

func ParseChannelVisibility(s string) (ChannelVisibility, bool) {
	switch ChannelVisibility(s) {
	case ChannelVisibilityPublic, ChannelVisibilityPrivate:
		return ChannelVisibility(s), true
	default:
		return "", false
	}
}

func (v *ChannelVisibility) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ChannelVisibility", ParseChannelVisibility, v)
}

// UserSummary is the public wire representation of a team or solo user (never exposes password_hash).
type UserSummary struct {
	Id            string     `json:"id"`
	ParticipantId string     `json:"participantId"`
	Handle        string     `json:"handle"`
	DisplayName   string     `json:"displayName"`
	Email         *string    `json:"email,omitempty"`
	AvatarUrl     *string    `json:"avatarUrl,omitempty"`
	Role          UserRole   `json:"role"`
	Status        UserStatus `json:"status"`
	CreatedAt     int64      `json:"createdAt"`
	UpdatedAt     int64      `json:"updatedAt"`
}

// AuthStatus describes server mode (solo vs team) and whether initial owner bootstrap is needed.
type AuthStatus struct {
	TeamMode       bool   `json:"teamMode"`
	NeedsBootstrap bool   `json:"needsBootstrap"`
	ServerName     string `json:"serverName"`
	Version        string `json:"version"`
	Channel        string `json:"channel"`
}

// AuthBootstrapRequest claims the initial Team Owner account on a fresh team server.
type AuthBootstrapRequest struct {
	Handle      string          `json:"handle"`
	DisplayName string          `json:"displayName"`
	Email       *string         `json:"email,omitempty"`
	Password    string          `json:"password"`
	DeviceName  *string         `json:"deviceName,omitempty"`
	Platform    *RemotePlatform `json:"platform,omitempty"`
}

// AuthLoginRequest authenticates a team user with handle or email + password.
type AuthLoginRequest struct {
	User       string          `json:"user"`
	Password   string          `json:"password"`
	DeviceName *string         `json:"deviceName,omitempty"`
	Platform   *RemotePlatform `json:"platform,omitempty"`
}

// AuthRegisterRequest redeems a team invite code to create a user account and session token.
type AuthRegisterRequest struct {
	InviteCode  string          `json:"inviteCode"`
	Handle      string          `json:"handle"`
	DisplayName string          `json:"displayName"`
	Email       *string         `json:"email,omitempty"`
	Password    string          `json:"password"`
	DeviceName  *string         `json:"deviceName,omitempty"`
	Platform    *RemotePlatform `json:"platform,omitempty"`
}

// AuthLoginResult returns the authenticated user and minted Bearer session token (`vv_ses_*`).
type AuthLoginResult struct {
	User       UserSummary `json:"user"`
	Token      string      `json:"token"`
	TokenId    string      `json:"tokenId"`
	ExpiresAt  *int64      `json:"expiresAt,omitempty"`
	ServerName string      `json:"serverName"`
	Version    string      `json:"version"`
}

// AuthPasswordChangeRequest rotates the caller's password.
type AuthPasswordChangeRequest struct {
	CurrentPassword     string `json:"currentPassword"`
	NewPassword         string `json:"newPassword"`
	RevokeOtherSessions *bool  `json:"revokeOtherSessions,omitempty"`
}

// UserTokenSummary holds public metadata for a user's session or PAT (never exposes token_hash).
type UserTokenSummary struct {
	Id          string        `json:"id"`
	Kind        UserTokenKind `json:"kind"`
	Name        string        `json:"name"`
	Platform    string        `json:"platform"`
	TokenPrefix string        `json:"tokenPrefix"`
	Scope       string        `json:"scope"`
	CreatedAt   int64         `json:"createdAt"`
	LastUsedAt  *int64        `json:"lastUsedAt,omitempty"`
	ExpiresAt   *int64        `json:"expiresAt,omitempty"`
	RevokedAt   *int64        `json:"revokedAt,omitempty"`
}

// UserTokenCreateRequest mints a Personal Access Token (`vv_pat_*`) for CLI / automation.
type UserTokenCreateRequest struct {
	Name          string  `json:"name"`
	ExpiresInDays *int64  `json:"expiresInDays,omitempty"`
	Scope         *string `json:"scope,omitempty"`
}

// UserTokenCreateResult returns the newly minted PAT secret once alongside its summary.
type UserTokenCreateResult struct {
	TokenSummary UserTokenSummary `json:"tokenSummary"`
	Token        string           `json:"token"`
}

// UserTokenRevokeRequest revokes one of the caller's tokens by ID.
type UserTokenRevokeRequest struct {
	Id string `json:"id"`
}

// UserCreateRequest creates a team user directly (owner/admin only).
type UserCreateRequest struct {
	Handle      string    `json:"handle"`
	DisplayName string    `json:"displayName"`
	Email       *string   `json:"email,omitempty"`
	Password    *string   `json:"password,omitempty"`
	Role        *UserRole `json:"role,omitempty"`
}

// UserUpdateRequest updates another user's role, status, or profile (owner/admin only).
type UserUpdateRequest struct {
	Id          string      `json:"id"`
	Role        *UserRole   `json:"role,omitempty"`
	Status      *UserStatus `json:"status,omitempty"`
	DisplayName *string     `json:"displayName,omitempty"`
	Email       *string     `json:"email,omitempty"`
}

// UserProfileUpdateRequest updates the caller's own profile fields.
type UserProfileUpdateRequest struct {
	DisplayName *string `json:"displayName,omitempty"`
	Email       *string `json:"email,omitempty"`
	AvatarUrl   *string `json:"avatarUrl,omitempty"`
}

// UserInviteSummary describes an invitation code issued by a team admin/owner.
type UserInviteSummary struct {
	Code      string   `json:"code"`
	Role      UserRole `json:"role"`
	CreatedBy string   `json:"createdBy"`
	MaxUses   int64    `json:"maxUses"`
	UsedCount int64    `json:"usedCount"`
	ExpiresAt *int64   `json:"expiresAt,omitempty"`
	RevokedAt *int64   `json:"revokedAt,omitempty"`
	CreatedAt int64    `json:"createdAt"`
}

// UserInviteCreateRequest creates a team invite code.
type UserInviteCreateRequest struct {
	Role           *UserRole `json:"role,omitempty"`
	MaxUses        *int64    `json:"maxUses,omitempty"`
	ExpiresInHours *int64    `json:"expiresInHours,omitempty"`
}

// UserInviteRevokeRequest revokes an existing invite code.
type UserInviteRevokeRequest struct {
	Code string `json:"code"`
}

// ChannelMemberRequest adds or removes a participant on a private channel.
type ChannelMemberRequest struct {
	Id          string `json:"id"`
	Participant string `json:"participant"`
}

func (s AuthStatus) MarshalJSON() ([]byte, error) {
	type alias AuthStatus
	return json.Marshal(alias(s))
}
