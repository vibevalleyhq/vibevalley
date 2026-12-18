package protocol

import (
	"encoding/json"
	"fmt"
	"sync"
)

// UserRole defines the 3-role team RBAC hierarchy.
type UserRole string

const (
	UserRoleOwner  UserRole = "owner"
	UserRoleAdmin  UserRole = "admin"
	UserRoleMember UserRole = "member"
)

var AllUserRoles = []UserRole{UserRoleOwner, UserRoleAdmin, UserRoleMember}

func ParseUserRole(s string) (UserRole, bool) {
	return ParseWireEnum(s, AllUserRoles)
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
	return ParseWireEnum(s, AllUserStatuses)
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
	return ParseWireEnum(s, AllUserTokenKinds)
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
	return ParseWireEnum(s, AllChannelVisibilities)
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

// Default bearer token scope for remote interactive clients (mobile, CLI, remote GUI).
const ScopeRemoteClient = "remote:default"

// Bearer token scope for remote execution machines and ephemeral sandboxes.
const ScopeRemoteMachine = "remote:runtime"

type RemotePlatform string

const (
	RemotePlatformIos     RemotePlatform = "ios"
	RemotePlatformAndroid RemotePlatform = "android"
	RemotePlatformCli     RemotePlatform = "cli"
	RemotePlatformMachine RemotePlatform = "machine"
	RemotePlatformSandbox RemotePlatform = "sandbox"
	RemotePlatformOther   RemotePlatform = "other"
)

var AllRemotePlatforms = []RemotePlatform{
	RemotePlatformIos,
	RemotePlatformAndroid,
	RemotePlatformCli,
	RemotePlatformMachine,
	RemotePlatformSandbox,
	RemotePlatformOther,
}

func ParseRemotePlatform(s string) (RemotePlatform, bool) {
	return ParseWireEnum(s, AllRemotePlatforms)
}

func (p *RemotePlatform) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RemotePlatform", ParseRemotePlatform, p)
}

// RemoteDeviceSummary holds public metadata for a paired remote device; never exposes token_hash.
type RemoteDeviceSummary struct {
	Id         string         `json:"id"`
	Name       string         `json:"name"`
	Platform   RemotePlatform `json:"platform"`
	Scope      string         `json:"scope"`
	CreatedAt  int64          `json:"createdAt"`
	LastSeenAt *int64         `json:"lastSeenAt,omitempty"`
	ExpiresAt  *int64         `json:"expiresAt,omitempty"`
	RevokedAt  *int64         `json:"revokedAt,omitempty"`
}

type RemoteStatus struct {
	Enabled         bool                  `json:"enabled"`
	Listening       bool                  `json:"listening"`
	BindAddr        *string               `json:"bindAddr,omitempty"`
	Port            uint16                `json:"port"`
	LanIp           *string               `json:"lanIp,omitempty"`
	TailscaleIp     *string               `json:"tailscaleIp,omitempty"`
	TailscaleHost   *string               `json:"tailscaleHost,omitempty"`
	TailscaleOnline bool                  `json:"tailscaleOnline"`
	Url             *string               `json:"url,omitempty"`
	Devices         []RemoteDeviceSummary `json:"devices"`
}

func (s RemoteStatus) MarshalJSON() ([]byte, error) {
	type alias RemoteStatus
	cp := alias(s)
	cp.Devices = NonNilSlice(cp.Devices)
	return json.Marshal(cp)
}

type RemoteEnableRequest struct {
	BindAddr *string `json:"bindAddr,omitempty"`
	Port     *uint16 `json:"port,omitempty"`
	AllowLan *bool   `json:"allowLan,omitempty"`
}

type RemotePairCode struct {
	Code      string  `json:"code"`
	PairUrl   string  `json:"pairUrl"`
	Url       string  `json:"url"`
	ExpiresAt int64   `json:"expiresAt"`
	Scope     *string `json:"scope,omitempty"`
}

type RemotePairExchangeRequest struct {
	Code       string         `json:"code"`
	DeviceName string         `json:"deviceName"`
	Platform   RemotePlatform `json:"platform"`
	Scope      *string        `json:"scope,omitempty"`
}

type RemotePairExchangeResult struct {
	Device     RemoteDeviceSummary `json:"device"`
	Token      string              `json:"token"`
	ServerName string              `json:"serverName"`
	Version    string              `json:"version"`
}

type RemoteDeviceRevokeRequest struct {
	Id string `json:"id"`
}

type RemoteWhoami struct {
	Device       *RemoteDeviceSummary `json:"device,omitempty"`
	User         *UserSummary         `json:"user,omitempty"`
	TeamMode     bool                 `json:"teamMode,omitempty"`
	Caller       string               `json:"caller"`
	ServerName   string               `json:"serverName"`
	Version      string               `json:"version"`
	Channel      string               `json:"channel"`
	ContractHash *string              `json:"contractHash,omitempty"`
}

// ContractFingerprintFrom computes a deterministic 64-bit FNV-1a 16-hex fingerprint of
// declared RPC endpoints and subscriptions (matching Rust contract_fingerprint()).
func ContractFingerprintFrom(endpoints []Endpoint, subscriptions []SubscriptionSpec) string {
	const fnvOffset uint64 = 0xcbf29ce484222325
	const fnvPrime uint64 = 0x100000001b3
	hash := fnvOffset
	feed := func(s string) {
		for i := 0; i < len(s); i++ {
			hash ^= uint64(s[i])
			hash *= fnvPrime
		}
		hash ^= 0xff
		hash *= fnvPrime
	}
	for _, ep := range endpoints {
		feed(ep.Op)
		feed(ep.Module)
		for _, caller := range ep.Can {
			feed(string(caller))
		}
	}
	for _, sub := range subscriptions {
		feed(sub.Name)
	}
	return fmt.Sprintf("%016x", hash)
}

type RemoteDeviceRotateResult struct {
	Device RemoteDeviceSummary `json:"device"`
	Token  string              `json:"token"`
}

type RemoteMediaSignRequest struct {
	Path string `json:"path"`
}

type RemoteMediaSignResult struct {
	Url       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
}

var (
	resultCheckersMu sync.RWMutex
	resultCheckers   = map[EndpointId]func(op string, raw json.RawMessage) error{}
)

// RegisterResultChecker registers a typed payload validator for an endpoint whose
// schema lives in a domain subpackage under internal/protocol/*.
func RegisterResultChecker(id EndpointId, fn func(op string, raw json.RawMessage) error) {
	resultCheckersMu.Lock()
	resultCheckers[id] = fn
	resultCheckersMu.Unlock()
}

func lookupResultChecker(id EndpointId) func(op string, raw json.RawMessage) error {
	resultCheckersMu.RLock()
	fn := resultCheckers[id]
	resultCheckersMu.RUnlock()
	return fn
}

// DecodeRelayPayload validates that raw JSON decodes cleanly into T.
func DecodeRelayPayload[T any](what string, raw json.RawMessage) error {
	return decodeRelayPayload[T](what, raw)
}

type RelayDecodeErrorKind int

const (
	RelayDecodeErrorUnknownOp RelayDecodeErrorKind = iota
	RelayDecodeErrorUnknownSubscription
	RelayDecodeErrorInvalidPayload
)

type RelayDecodeError struct {
	Kind  RelayDecodeErrorKind
	What  string
	Cause error
}

func (e *RelayDecodeError) Error() string {
	switch e.Kind {
	case RelayDecodeErrorUnknownOp:
		return fmt.Sprintf("%s: not an op of the contract", e.What)
	case RelayDecodeErrorUnknownSubscription:
		return fmt.Sprintf("%s: not a subscription of the contract", e.What)
	default:
		return fmt.Sprintf("%s: %v", e.What, e.Cause)
	}
}

func (e *RelayDecodeError) Unwrap() error {
	if e.Kind == RelayDecodeErrorInvalidPayload {
		return e.Cause
	}
	return nil
}

func decodeRelayPayload[T any](what string, raw json.RawMessage) error {
	if len(raw) == 0 {
		raw = json.RawMessage("null")
	}
	var dst T
	if err := json.Unmarshal(raw, &dst); err != nil {
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: what, Cause: err}
	}
	return nil
}

// CheckResult validates raw JSON as the result of op (Endpoints or NativeEndpoints).
func CheckResult(op string, data json.RawMessage) error {
	if id, ok := EndpointIdFromOp(op); ok {
		return id.CheckResult(data)
	}
	if id, ok := NativeEndpointIdFromOp(op); ok {
		switch id {
		case NativeEndpointMediaInputFile:
			return decodeRelayPayload[AttachmentFile](op, data)
		case NativeEndpointMediaInputUploadFile:
			return decodeRelayPayload[MediaInput](op, data)
		case NativeEndpointAttachmentFile:
			return decodeRelayPayload[AttachmentFile](op, data)
		}
	}
	return &RelayDecodeError{Kind: RelayDecodeErrorUnknownOp, What: op}
}

// CheckEvent validates raw JSON as an event of subscription name.
func CheckEvent(name string, event json.RawMessage) error {
	id, ok := SubscriptionIdFromName(name)
	if !ok {
		return &RelayDecodeError{Kind: RelayDecodeErrorUnknownSubscription, What: name}
	}
	switch id {
	case SubscriptionChannelFollow, SubscriptionChannelReports:
		return decodeRelayPayload[ChannelEvent](name, event)
	case SubscriptionNoteFollow:
		return decodeRelayPayload[NoteEvent](name, event)
	case SubscriptionNoteSuggestionFollow:
		return decodeRelayPayload[SuggestionEvent](name, event)
	case SubscriptionNotePresenceFollow:
		return decodeRelayPayload[NotePresenceEvent](name, event)
	case SubscriptionSessionWatch:
		return decodeRelayPayload[SessionWatchEvent](name, event)
	case SubscriptionIssueWatch:
		return decodeRelayPayload[IssueWatch](name, event)
	default:
		return &RelayDecodeError{Kind: RelayDecodeErrorUnknownSubscription, What: name}
	}
}

// CheckSlice validates raw JSON as a frame of slice kind.
func CheckSlice(kind SliceKind, frame json.RawMessage) error {
	switch kind {
	case SliceKindBoard:
		return decodeRelayPayload[BoardSlice]("board", frame)
	case SliceKindSessions:
		return decodeRelayPayload[SessionsSlice]("sessions", frame)
	case SliceKindCollab:
		return decodeRelayPayload[CollabSlice]("collab", frame)
	case SliceKindInbox:
		return decodeRelayPayload[InboxSlice]("inbox", frame)
	case SliceKindOps:
		return decodeRelayPayload[OpsSlice]("ops", frame)
	case SliceKindFarm:
		return decodeRelayPayload[FarmFrame]("farm", frame)
	default:
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: string(kind), Cause: fmt.Errorf("unknown slice kind")}
	}
}

type MemorySourceInfo struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	On          bool   `json:"on"`
	Off         string `json:"off"`
	CanList     bool   `json:"canList"`
	CanForget   bool   `json:"canForget"`
	Transcripts bool   `json:"transcripts"`
}

type MemorySourceKind string

const (
	MemorySourceKindNowledge MemorySourceKind = "nowledge"
	MemorySourceKindEveros   MemorySourceKind = "everos"
)

var AllMemorySourceKinds = []MemorySourceKind{
	MemorySourceKindNowledge,
	MemorySourceKindEveros,
}

func ParseMemorySourceKind(s string) (MemorySourceKind, bool) {
	return ParseWireEnum(s, AllMemorySourceKinds)
}

func (k *MemorySourceKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MemorySourceKind", ParseMemorySourceKind, k)
}

type MemorySource struct {
	Kind       MemorySourceKind `json:"kind"`
	Url        string           `json:"url"`
	Enabled    bool             `json:"enabled"`
	Read       bool             `json:"read"`
	Write      bool             `json:"write"`
	Everything bool             `json:"everything"`
	User       *string          `json:"user,omitempty"`
	Key        KeyStatus        `json:"key"`
}

type SpacePaths struct {
	Repos string `json:"repos"`
}

type Missing string

const (
	MissingDeepseekKey Missing = "deepseekKey"
	MissingMossAccount Missing = "mossAccount"
	MissingMossKey     Missing = "mossKey"
	MissingMossOff     Missing = "mossOff"
	MissingBinding     Missing = "binding"
)

var AllMissings = []Missing{
	MissingDeepseekKey,
	MissingMossAccount,
	MissingMossKey,
	MissingMossOff,
	MissingBinding,
}

func ParseMissing(s string) (Missing, bool) {
	return ParseWireEnum(s, AllMissings)
}

func (m *Missing) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Missing", ParseMissing, m)
}

// Readiness is an untagged union:
//   - ready: `{"ready":true}`
//   - not ready: `{"ready":false,"missing":"<Missing>"}`
type Readiness struct {
	Ready   bool     `json:"ready"`
	Missing *Missing `json:"missing,omitempty"`
}

func ReadinessReady() Readiness {
	return Readiness{Ready: true}
}

func ReadinessNotReady(missing Missing) Readiness {
	return Readiness{Ready: false, Missing: &missing}
}

// DefaultReadiness matches Rust's Default for Readiness: not ready until a chat key is known.
func DefaultReadiness() Readiness {
	return ReadinessNotReady(MissingDeepseekKey)
}

func (r Readiness) IsReady() bool {
	return r.Ready
}

func (r Readiness) MarshalJSON() ([]byte, error) {
	if r.Ready {
		return json.Marshal(struct {
			Ready LitTrue `json:"ready"`
		}{})
	}
	missing := MissingDeepseekKey
	if r.Missing != nil {
		missing = *r.Missing
	}
	return json.Marshal(struct {
		Ready   LitFalse `json:"ready"`
		Missing Missing  `json:"missing"`
	}{Missing: missing})
}

func (r *Readiness) UnmarshalJSON(data []byte) error {
	var raw struct {
		Ready   *bool    `json:"ready"`
		Missing *Missing `json:"missing"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Ready == nil {
		return fmt.Errorf("Readiness: missing ready field")
	}
	if *raw.Ready {
		*r = Readiness{Ready: true}
		return nil
	}
	if raw.Missing == nil {
		return fmt.Errorf("Readiness(false): missing field required")
	}
	*r = Readiness{Ready: false, Missing: raw.Missing}
	return nil
}

type Feature string

const (
	FeatureOrchestrator  Feature = "orchestrator"
	FeatureImage         Feature = "image"
	FeatureUnderstanding Feature = "understanding"
	FeatureSpeech        Feature = "speech"
	FeatureSpeakers      Feature = "speakers"
	FeatureVoiceDesign   Feature = "voiceDesign"
	FeatureTranscription Feature = "transcription"
	FeatureLive          Feature = "live"
	FeatureVision        Feature = "vision"
	FeatureCall          Feature = "call"
)

var AllFeatures = []Feature{
	FeatureOrchestrator,
	FeatureImage,
	FeatureUnderstanding,
	FeatureSpeech,
	FeatureSpeakers,
	FeatureVoiceDesign,
	FeatureTranscription,
	FeatureLive,
	FeatureVision,
	FeatureCall,
}

func ParseFeature(s string) (Feature, bool) {
	return ParseWireEnum(s, AllFeatures)
}

func (f *Feature) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "Feature", ParseFeature, f)
}

type UserProfile struct {
	DisplayName        *string `json:"displayName,omitempty"`
	AvatarAttachmentId *string `json:"avatarAttachmentId,omitempty"`
	AvatarPreset       *string `json:"avatarPreset,omitempty"`
	Tagline            *string `json:"tagline,omitempty"`
}

type SettingsStatus struct {
	File            string                  `json:"file"`
	Home            string                  `json:"home"`
	Paths           SpacePaths              `json:"paths"`
	Version         string                  `json:"version"`
	Locale          Locale                  `json:"locale"`
	DeepseekApiKey  KeyStatus               `json:"deepseekApiKey"`
	GithubToken     KeyStatus               `json:"githubToken"`
	Voice           VoiceSettings           `json:"voice"`
	VoiceDefaults   VoiceSettings           `json:"voiceDefaults"`
	Readiness       map[Feature]Readiness   `json:"readiness"`
	MemorySources   []MemorySource          `json:"memorySources"`
	Profile         *UserProfile            `json:"profile,omitempty"`
	StorageBackend  *string                 `json:"storageBackend,omitempty"`
	ConnectorOutbox ConnectorOutboxSettings `json:"connectorOutbox"`
}

func (s SettingsStatus) MarshalJSON() ([]byte, error) {
	type alias SettingsStatus
	cp := alias(s)
	cp.Readiness = NonNilMap(cp.Readiness)
	cp.MemorySources = NonNilSlice(cp.MemorySources)
	return json.Marshal(cp)
}

type MemorySourceUpdate struct {
	Kind       MemorySourceKind `json:"kind"`
	Url        string           `json:"url"`
	Enabled    bool             `json:"enabled"`
	Read       bool             `json:"read"`
	Write      bool             `json:"write"`
	Everything *bool            `json:"everything,omitempty"`
	User       *string          `json:"user,omitempty"`
	Key        *string          `json:"key,omitempty"`
}

type SettingsUpdate struct {
	Locale          *Locale                  `json:"locale,omitempty"`
	DeepseekApiKey  *string                  `json:"deepseekApiKey,omitempty"`
	GithubToken     *string                  `json:"githubToken,omitempty"`
	Voice           *SettingsUpdateVoice     `json:"voice,omitempty"`
	MemorySources   *[]MemorySourceUpdate    `json:"memorySources,omitempty"`
	Profile         *UserProfile             `json:"profile,omitempty"`
	ConnectorOutbox *ConnectorOutboxSettings `json:"connectorOutbox,omitempty"`
}
