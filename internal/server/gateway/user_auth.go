package gateway

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	// SessionTokenPrefix prefixes team login session bearer tokens.
	SessionTokenPrefix = "vv_ses_"
	// PATTokenPrefix prefixes team personal access tokens.
	PATTokenPrefix = "vv_pat_"
)

// UserTokenIdentity describes a verified team user bearer token (session or PAT).
type UserTokenIdentity struct {
	TokenID     string
	UserID      string
	Handle      string
	DisplayName string
	Role        protocol.UserRole
	Scope       string
	Name        string
}

// UserAuth verifies team user session (`vv_ses_*`) and personal access (`vv_pat_*`) bearer tokens.
type UserAuth interface {
	AuthenticateUserToken(ctx context.Context, token string) (UserTokenIdentity, bool)
}

// UserSliceServer is an optional extension of Server that renders per-user projections
// for SliceKindCollab and SliceKindInbox when a team user (UserID != "self") reads slices.
type UserSliceServer interface {
	UserSliceSnapshot(ctx context.Context, caller CallerContext, kind protocol.SliceKind) (feed.RawSliceSnapshot, bool)
}

// PublicAuthContext constructs a CallerContext for unauthenticated auth handshake endpoints
// (`auth.status`, `auth.bootstrap`, `auth.login`, `auth.register`).
func PublicAuthContext() CallerContext {
	return CallerContext{
		Caller:    protocol.CallerRemote,
		Principal: CallerPrincipal{Kind: PrincipalPublicAuth},
		Client:    "public-auth",
	}
}

// TeamUserContext constructs a CallerContext for an authenticated team user (`vv_ses_*` or `vv_pat_*`).
func TeamUserContext(ident UserTokenIdentity) CallerContext {
	client := ident.Name
	if client == "" {
		client = ident.Handle
	}
	scope := ident.Scope
	if scope == "" {
		scope = protocol.ScopeRemoteClient
	}
	return CallerContext{
		Caller: protocol.CallerUser,
		Principal: CallerPrincipal{
			Kind:        PrincipalTeamUser,
			UserID:      ident.UserID,
			UserHandle:  ident.Handle,
			DisplayName: ident.DisplayName,
			Role:        ident.Role,
			TokenID:     ident.TokenID,
			Scope:       scope,
		},
		Client: client,
	}
}

// UserID returns the authenticated human user ID, "" for unauthenticated principals,
// or "self" for solo local owner / paired devices / bot session contexts.
func (c CallerContext) UserID() string {
	if c.Principal.Kind == PrincipalPublicAuth || c.Principal.Kind == PrincipalLocalAnonymous || c.Principal.Kind == PrincipalRemotePairing {
		return ""
	}
	if c.Principal.UserID != "" {
		return c.Principal.UserID
	}
	return "self"
}

// EffectiveRole returns the caller's effective team role (local owner & solo paired devices are owner).
func (c CallerContext) EffectiveRole() protocol.UserRole {
	if c.Principal.Role != "" {
		return c.Principal.Role
	}
	if c.Principal.Kind == PrincipalLocalOwner || c.Principal.Kind == PrincipalRemoteDevice {
		return protocol.UserRoleOwner
	}
	return protocol.UserRoleMember
}

func isPublicAuthOp(op string) bool {
	switch op {
	case protocol.OpAuthStatus.Op(),
		protocol.OpAuthBootstrap.Op(),
		protocol.OpAuthLogin.Op(),
		protocol.OpAuthRegister.Op():
		return true
	default:
		return false
	}
}

func isAdminOnlyOp(op string) bool {
	switch op {
	case protocol.OpUserCreate.Op(),
		protocol.OpUserUpdate.Op(),
		protocol.OpUserInviteCreate.Op(),
		protocol.OpUserInviteList.Op(),
		protocol.OpUserInviteRevoke.Op(),
		protocol.OpSettingUpdate.Op(),
		protocol.OpRemoteEnable.Op(),
		protocol.OpRemoteDisable.Op(),
		protocol.OpRemotePairCreate.Op(),
		protocol.OpRemoteDeviceRevoke.Op(),
		protocol.OpRepoCreate.Op(),
		protocol.OpRepoMount.Op(),
		protocol.OpRepoUnmount.Op(),
		protocol.OpRuntimeSettingUpdate.Op(),
		protocol.OpRuntimeMcpInstall.Op(),
		protocol.OpRuntimeMcpUninstall.Op(),
		protocol.OpRuntimeMcpServerSave.Op(),
		protocol.OpRuntimeMcpServerToggle.Op(),
		protocol.OpRuntimeMcpServerRemove.Op(),
		protocol.OpMachineExec.Op(),
		protocol.OpAgentCreate.Op(),
		protocol.OpAgentUpdate.Op(),
		protocol.OpAgentDelete.Op(),
		protocol.OpAgentTemplateInstall.Op(),
		protocol.OpSkillCreate.Op(),
		protocol.OpSkillUpdate.Op(),
		protocol.OpSkillDelete.Op(),
		protocol.OpRuntimeInstall.Op(),
		protocol.OpRuntimeUpgrade.Op(),
		protocol.OpRuntimeAuthLogin.Op(),
		protocol.OpRuntimeAuthLogout.Op(),
		protocol.OpComputerKillSwitch.Op(),
		protocol.OpVoiceCallStart.Op(),
		protocol.OpVoiceCallStop.Op(),
		protocol.OpVoiceCallMute.Op(),
		protocol.OpVoiceCallSay.Op():
		return true
	}
	if strings.HasPrefix(op, "connector.") {
		return true
	}
	if strings.HasPrefix(op, "provider.") && !strings.HasSuffix(op, ".list") && !strings.HasSuffix(op, ".get") {
		return true
	}
	return false
}

func isUserBearerToken(token string) bool {
	return strings.HasPrefix(token, SessionTokenPrefix) || strings.HasPrefix(token, PATTokenPrefix)
}

func (h *gatewayHandler) snapshotForCaller(ctx context.Context, caller CallerContext, sf *feed.StateFeed, kind protocol.SliceKind) (feed.RawSliceSnapshot, bool) {
	if caller.Principal.Kind == PrincipalTeamUser && (kind == protocol.SliceKindCollab || kind == protocol.SliceKindInbox) {
		if us, ok := h.server.(UserSliceServer); ok {
			return us.UserSliceSnapshot(ctx, caller, kind)
		}
	}
	return sf.SnapshotRaw(kind)
}

func parseBearerHeader(r *http.Request) (string, bool) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if raw == "" {
		return "", false
	}
	scheme, token, ok := strings.Cut(raw, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

func isLoopbackHost(rawHost string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}
	host := h
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		host = parsedHost
	} else if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	}
	host = strings.TrimSuffix(host, ".")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isLoopbackOriginAllowed(r *http.Request) bool {
	if !isLoopbackHost(r.Host) {
		return false
	}
	if sfs := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); sfs != "" {
		if !strings.EqualFold(sfs, "same-origin") && !strings.EqualFold(sfs, "same-site") && !strings.EqualFold(sfs, "none") {
			return false
		}
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

func (h *gatewayHandler) matchesLocalToken(token string) bool {
	if h.isRemote {
		return false
	}
	expected := h.localToken.Expose()
	return expected != "" && core.ConstantTimeEqual([]byte(token), []byte(expected))
}
