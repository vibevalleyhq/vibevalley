// Package gateway implements the VibeValley server gateway: unified RBAC policy,
// 4-stage RPC execution kernel, zero-copy in-process desktop bridge, loopback and
// controlled remote HTTP/SSE/media/MCP transports, and paired-device remote access.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

// CallerPrincipalKind identifies how a caller authenticated at the gateway boundary.
type CallerPrincipalKind string

// MCPTokenPrefix prefixes per-session MCP bearer tokens bound to a single SQLite session.
const MCPTokenPrefix = "vv_mcp_"

const (
	PrincipalLocalOwner     CallerPrincipalKind = "local_owner"
	PrincipalLocalAnonymous CallerPrincipalKind = "local_anonymous"
	PrincipalRemotePairing  CallerPrincipalKind = "remote_pairing"
	PrincipalRemoteDevice   CallerPrincipalKind = "remote_device"
	PrincipalTeamUser       CallerPrincipalKind = "team_user"
	PrincipalPublicAuth     CallerPrincipalKind = "public_auth"
	PrincipalConnector      CallerPrincipalKind = "connector"
	PrincipalBotSession     CallerPrincipalKind = "bot_session"
)

// CallerPrincipal carries the authenticated identity metadata for a request.
type CallerPrincipal struct {
	Kind        CallerPrincipalKind
	UserID      string
	UserHandle  string
	DisplayName string
	Role        protocol.UserRole
	TokenID     string
	SessionID   string
	BotID       string
	DeviceID    string
	Scope       string
	App         string
}

// MCPTokenIdentity describes a verified per-session MCP bearer token (vv_mcp_*).
type MCPTokenIdentity struct {
	SessionID string
	Runtime   string
	BotID     string
}

type callerContextKey struct{}

// WithCallerContext attaches an authenticated CallerContext to ctx.
func WithCallerContext(ctx context.Context, c CallerContext) context.Context {
	return context.WithValue(ctx, callerContextKey{}, c)
}

// CallerContextFrom extracts an authenticated CallerContext attached by the gateway.
func CallerContextFrom(ctx context.Context) (CallerContext, bool) {
	if ctx == nil {
		return CallerContext{}, false
	}
	c, ok := ctx.Value(callerContextKey{}).(CallerContext)
	return c, ok
}

// BotSessionContext constructs a CallerContext for an authenticated bot/coding session token (vv_mcp_*).
func BotSessionContext(sessionID, runtime string) CallerContext {
	return BotSessionContextWithBot(sessionID, runtime, "")
}

// BotSessionContextWithBot constructs a CallerContext for a session token bound to an explicit specialist botID.
func BotSessionContextWithBot(sessionID, runtime, botID string) CallerContext {
	return CallerContext{
		Caller: protocol.CallerBot,
		Principal: CallerPrincipal{
			Kind:      PrincipalBotSession,
			SessionID: sessionID,
			BotID:     strings.TrimSpace(botID),
			Scope:     runtime,
		},
		Client: "mcp-bot",
	}
}

// CallerContext binds caller role, authenticated principal, client label, and trace ID.
type CallerContext struct {
	Caller    protocol.Caller
	Principal CallerPrincipal
	Client    string
	TraceID   string
}

// LocalOwnerContext constructs a CallerContext for the authenticated local machine owner.
func LocalOwnerContext() CallerContext {
	return CallerContext{
		Caller: protocol.CallerUser,
		Principal: CallerPrincipal{
			Kind:        PrincipalLocalOwner,
			UserID:      "self",
			UserHandle:  "self",
			DisplayName: "You",
			Role:        protocol.UserRoleOwner,
		},
		Client: "local",
	}
}

// LocalAnonymousContext constructs a CallerContext for an unauthenticated local loopback request.
func LocalAnonymousContext() CallerContext {
	return CallerContext{
		Caller:    protocol.CallerUser,
		Principal: CallerPrincipal{Kind: PrincipalLocalAnonymous},
		Client:    "local-anonymous",
	}
}

// RemotePairingContext constructs a CallerContext for an unauthenticated remote pairing handshake.
func RemotePairingContext() CallerContext {
	return CallerContext{
		Caller:    protocol.CallerRemote,
		Principal: CallerPrincipal{Kind: PrincipalRemotePairing},
		Client:    "remote-pairing",
	}
}

// RemoteDeviceContext constructs a CallerContext for an authenticated paired remote device.
func RemoteDeviceContext(deviceID, scope string) CallerContext {
	return CallerContext{
		Caller: protocol.CallerRemote,
		Principal: CallerPrincipal{
			Kind:     PrincipalRemoteDevice,
			DeviceID: deviceID,
			Scope:    scope,
		},
		Client: deviceID,
	}
}

// RemoteScope is the typed capability scope assigned to a paired remote device.
type RemoteScope string

const (
	RemoteScopeClient  RemoteScope = protocol.ScopeRemoteClient
	RemoteScopeMachine RemoteScope = protocol.ScopeRemoteMachine
)

// ParseRemoteScope parses a canonical wire scope string into a RemoteScope.
func ParseRemoteScope(raw string) (RemoteScope, bool) {
	switch raw {
	case protocol.ScopeRemoteClient:
		return RemoteScopeClient, true
	case protocol.ScopeRemoteMachine:
		return RemoteScopeMachine, true
	default:
		return "", false
	}
}

// RemoteScopeForPlatform returns the default RemoteScope for a remote device platform.
func RemoteScopeForPlatform(p protocol.RemotePlatform) RemoteScope {
	switch p {
	case protocol.RemotePlatformMachine, protocol.RemotePlatformSandbox:
		return RemoteScopeMachine
	default:
		return RemoteScopeClient
	}
}

// GatewayActionKind discriminates every principal/scope-gated gateway action.
type GatewayActionKind string

const (
	ActionInvokeEndpoint    GatewayActionKind = "invoke_endpoint"
	ActionSubscribe         GatewayActionKind = "subscribe"
	ActionClientScope       GatewayActionKind = "client_scope"
	ActionMachineScope      GatewayActionKind = "machine_scope"
	ActionManageRemote      GatewayActionKind = "manage_remote"
	ActionPairDevice        GatewayActionKind = "pair_device"
	ActionRotateDeviceToken GatewayActionKind = "rotate_device_token"
	ActionSignMedia         GatewayActionKind = "sign_media"
)

// GatewayAction describes a single authorization query evaluated by AuthorizeAPI.
type GatewayAction struct {
	Kind      GatewayActionKind
	Op        string
	Name      string
	Can       []protocol.Caller
	Bound     *RemoteScope
	Requested *RemoteScope
}

// AuthorizeAPI evaluates the fail-closed gateway RBAC policy for action, returning
// nil when permitted or a BizCodeForbidden ApiError when denied.
func AuthorizeAPI(ctx CallerContext, action GatewayAction) *protocol.ApiError {
	if reason := evaluatePolicy(ctx, action); reason != "" {
		return protocol.NewApiError(protocol.BizCodeForbidden, reason)
	}
	return nil
}

// CheckCan checks endpoint invocation permission, returning a refusal Envelope on denial or nil on allow.
func CheckCan(ctx CallerContext, op string, can []protocol.Caller) *protocol.Envelope {
	apiErr := AuthorizeAPI(ctx, GatewayAction{
		Kind: ActionInvokeEndpoint,
		Op:   op,
		Can:  can,
	})
	if apiErr == nil {
		return nil
	}
	env := protocol.EnvelopeFailure(apiErr)
	return &env
}

// CheckSubscribe checks subscription permission, returning a refusal Envelope on denial or nil on allow.
func CheckSubscribe(ctx CallerContext, name string, can []protocol.Caller) *protocol.Envelope {
	apiErr := AuthorizeAPI(ctx, GatewayAction{
		Kind: ActionSubscribe,
		Name: name,
		Can:  can,
	})
	if apiErr == nil {
		return nil
	}
	env := protocol.EnvelopeFailure(apiErr)
	return &env
}

func evaluatePolicy(ctx CallerContext, action GatewayAction) string {
	switch action.Kind {
	case ActionInvokeEndpoint:
		return checkEndpointPolicy(ctx, action.Op, action.Can)
	case ActionSubscribe:
		return checkSubscribePolicy(ctx, action.Name, action.Can)
	case ActionClientScope:
		if hasClientScope(ctx) {
			return ""
		}
		return "forbidden"
	case ActionMachineScope:
		if ctx.Principal.Kind == PrincipalRemoteDevice {
			if scope, ok := ParseRemoteScope(ctx.Principal.Scope); ok && scope == RemoteScopeMachine {
				return ""
			}
		}
		return fmt.Sprintf("machine WebSocket requires `%s` scope", protocol.ScopeRemoteMachine)
	case ActionManageRemote:
		if ctx.Caller == protocol.CallerUser && (ctx.Principal.Kind == PrincipalLocalOwner || (ctx.Principal.Kind == PrincipalTeamUser && ctx.EffectiveRole().IsAdmin())) {
			return ""
		}
		return "remote management requires local owner or team admin"
	case ActionPairDevice:
		if ctx.Principal.Kind != PrincipalRemotePairing && ctx.Principal.Kind != PrincipalLocalOwner {
			return "pairing exchange requires a pairing or local owner principal"
		}
		if action.Bound != nil && action.Requested != nil && *action.Bound != *action.Requested {
			return fmt.Sprintf("requested scope %q is not allowed for this pairing code", string(*action.Requested))
		}
		return ""
	case ActionRotateDeviceToken:
		if ctx.Principal.Kind == PrincipalRemoteDevice {
			return ""
		}
		return "device token rotation requires a paired remote device"
	case ActionSignMedia:
		switch ctx.Principal.Kind {
		case PrincipalLocalOwner, PrincipalTeamUser:
			return ""
		case PrincipalRemoteDevice:
			if ctx.Principal.DeviceID != "" {
				if scope, ok := ParseRemoteScope(ctx.Principal.Scope); ok && scope == RemoteScopeClient {
					return ""
				}
			}
			return "caller cannot sign media URLs"
		default:
			return "caller cannot sign media URLs"
		}
	default:
		return "forbidden"
	}
}

func checkEndpointPolicy(ctx CallerContext, op string, can []protocol.Caller) string {
	if ctx.Principal.Kind == PrincipalPublicAuth {
		if isPublicAuthOp(op) || op == protocol.OpServerHealthGet.Op() {
			return ""
		}
		return fmt.Sprintf("%s requires authentication", op)
	}
	if ctx.Principal.Kind == PrincipalLocalAnonymous {
		if op == protocol.OpServerHealthGet.Op() {
			return ""
		}
		return fmt.Sprintf("%s requires a local authentication token", op)
	}
	if ctx.Principal.Kind == PrincipalTeamUser {
		switch ctx.Principal.Scope {
		case "", protocol.ScopeRemoteClient:
		case protocol.ScopeRemoteMachine:
			switch op {
			case protocol.OpRemoteWhoami.Op(), protocol.OpServerHealthGet.Op():
			default:
				return fmt.Sprintf("token scope `%s` does not permit %s", ctx.Principal.Scope, op)
			}
		default:
			return fmt.Sprintf("unknown token scope `%s` for %s", ctx.Principal.Scope, op)
		}
		if isAdminOnlyOp(op) && !ctx.EffectiveRole().IsAdmin() {
			return fmt.Sprintf("%s requires team admin or owner role", op)
		}
	}
	if !slices.Contains(can, ctx.Caller) {
		return fmt.Sprintf("%s is not for the %s", op, ctx.Caller)
	}
	if ctx.Caller != protocol.CallerRemote {
		return ""
	}
	switch ctx.Principal.Kind {
	case PrincipalRemotePairing:
		if op == protocol.OpRemotePairExchange.Op() {
			return ""
		}
		return fmt.Sprintf("%s requires an authenticated remote device", op)
	case PrincipalRemoteDevice:
		scope, ok := ParseRemoteScope(ctx.Principal.Scope)
		if !ok {
			return fmt.Sprintf("unknown remote scope `%s` for %s", ctx.Principal.Scope, op)
		}
		switch scope {
		case RemoteScopeClient:
			return ""
		case RemoteScopeMachine:
			switch op {
			case protocol.OpRemoteWhoami.Op(), protocol.OpRemoteDeviceRotate.Op(), protocol.OpServerHealthGet.Op():
				return ""
			default:
				return fmt.Sprintf("remote scope `%s` does not permit %s", ctx.Principal.Scope, op)
			}
		default:
			return fmt.Sprintf("unknown remote scope `%s` for %s", ctx.Principal.Scope, op)
		}
	default:
		return fmt.Sprintf("invalid remote principal for %s", op)
	}
}

func hasClientScope(ctx CallerContext) bool {
	if ctx.Principal.Kind == PrincipalLocalAnonymous || ctx.Principal.Kind == PrincipalRemotePairing || ctx.Principal.Kind == PrincipalPublicAuth || ctx.Principal.Kind == PrincipalBotSession {
		return false
	}
	if ctx.Caller != protocol.CallerRemote {
		return true
	}
	if ctx.Principal.Kind != PrincipalRemoteDevice {
		return false
	}
	scope, ok := ParseRemoteScope(ctx.Principal.Scope)
	return ok && scope == RemoteScopeClient
}

func checkSubscribePolicy(ctx CallerContext, name string, can []protocol.Caller) string {
	if !slices.Contains(can, ctx.Caller) {
		return fmt.Sprintf("%s is not for the %s", name, ctx.Caller)
	}
	if !hasClientScope(ctx) {
		return fmt.Sprintf("remote scope does not permit subscription %s", name)
	}
	return ""
}

// FaultGate injects deterministic latency into non-debug RPC calls for testing and chaos verification.
type FaultGate interface {
	DelayMS(op string) int64
}

// InvokeObserver records non-debug RPC start/end lifecycle callbacks.
type InvokeObserver interface {
	OnCallStart(ctx CallerContext, op string, payload json.RawMessage)
	OnCallEnd(ctx CallerContext, op string, bizCode uint32, durationUS uint64)
}

// LiveEvent is a single frame emitted on a server live subscription channel.
type LiveEvent struct {
	ID    string          `json:"id,omitempty"`
	Event string          `json:"event,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Server is the narrow in-process contract served by gateway transports and InProcBridge.
type Server interface {
	Call(ctx context.Context, caller CallerContext, op string, payload json.RawMessage) protocol.Envelope
	Feed() *feed.StateFeed
	Subscribe(ctx context.Context, caller CallerContext, name string, payload json.RawMessage) (<-chan LiveEvent, func(), *protocol.ApiError)
}

// DirectCallServer is an optional fast-path interface implemented by in-process routers
// to execute typed RPC calls without JSON marshal/unmarshal round-trips.
// When handled is false, callers fall back to the standard JSON Server.Call path.
type DirectCallServer interface {
	CallDirect(ctx context.Context, caller CallerContext, op string, req any) (resp any, apiErr *protocol.ApiError, handled bool)
}

// McpReply is the HTTP response returned by an MCP door handler.
type McpReply struct {
	Status          int
	ProtocolVersion string
	CacheControl    string
	Body            string
}

// McpDoor handles stateless Streamable HTTP JSON-RPC 2.0 MCP traffic on local listeners.
type McpDoor interface {
	HandleHTTP(ctx context.Context, headers map[string]string, bearerToken string, body string) McpReply
}

// RemoteDeviceIdentity describes a verified remote paired device.
type RemoteDeviceIdentity struct {
	DeviceID string
	Scope    string
	Name     string
}

// MediaPort serves attachment, note cover/export, and media input binary HTTP routes.
type MediaPort interface {
	OpenAttachment(ctx context.Context, id string) (*storage.MediaFile, *protocol.ApiError)
	OpenNoteCover(ctx context.Context, id string) (*storage.MediaFile, *protocol.ApiError)
	ExportNoteHTML(ctx context.Context, id string) (string, *protocol.ApiError)
	OpenMediaInput(ctx context.Context, id string) (*storage.MediaFile, *protocol.ApiError)
	UploadMediaInput(ctx context.Context, id string, contentType string, r io.Reader) (json.RawMessage, *protocol.ApiError)
}

// GatewayPorts aggregates non-RPC HTTP ports attached to the gateway listener.
type GatewayPorts struct {
	MCP                  McpDoor
	AuthenticateMCPToken func(token string) (MCPTokenIdentity, bool)
	RemoteAuth           *RemoteManager
	UserAuth             UserAuth
	Media                MediaPort
	Storage              storage.Backend
	MachineWS            http.Handler
	DictateWS            http.Handler
}

// GatewayMeta carries optional RPC instrumentation and fault injection hooks.
type GatewayMeta struct {
	FaultGate FaultGate
	Observer  InvokeObserver
}

// NormalizePayload normalizes an RPC input payload according to spec.NoInput:
// void inputs become JSON null; non-void empty/null inputs become {}.
func NormalizePayload(spec protocol.Endpoint, payload json.RawMessage) json.RawMessage {
	if spec.NoInput {
		return json.RawMessage("null")
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage("{}")
	}
	return payload
}

// FinishOutcome wraps a handler result or ApiError into a canonical protocol.Envelope.
func FinishOutcome(spec protocol.Endpoint, raw json.RawMessage, apiErr *protocol.ApiError) protocol.Envelope {
	if apiErr != nil {
		return protocol.EnvelopeFailure(apiErr)
	}
	if spec.NoOutput {
		return protocol.EnvelopeVoid()
	}
	return protocol.EnvelopeRawOK(raw)
}

// DecodeInput decodes an RPC JSON payload into a strongly typed T, returning BizCodeInvalidInput on error.
func DecodeInput[T any](payload json.RawMessage) (T, *protocol.ApiError) {
	var out T
	if err := json.Unmarshal(payload, &out); err != nil {
		return out, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	return out, nil
}

// EncodeResult marshals v as canonical JSON, returning BizCodeInternalError on failure.
func EncodeResult(v any) (json.RawMessage, *protocol.ApiError) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return json.RawMessage(raw), nil
}

// RunRPC executes the 4-stage RPC kernel:
//  1. Trace ID normalization & context binding.
//  2. InvokeObserver callbacks for non-debug.* ops.
//  3. FaultGate latency injection for non-debug.* ops.
//  4. Unified endpoint resolution, RBAC CheckCan, payload normalization, and dispatch.
func RunRPC(
	ctx context.Context,
	meta *GatewayMeta,
	caller CallerContext,
	op string,
	payload json.RawMessage,
	dispatchEp func(context.Context, CallerContext, protocol.EndpointId, json.RawMessage) (json.RawMessage, *protocol.ApiError),
) protocol.Envelope {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmedTrace := strings.TrimSpace(caller.TraceID)
	if trimmedTrace == "" || trimmedTrace == "0" {
		trimmedTrace = protocol.NewTraceID()
	}
	caller.TraceID = trimmedTrace
	ctx = xid.WithTrace(ctx, trimmedTrace)

	started := time.Now() //cse:allow time-now
	isDebug := strings.HasPrefix(op, "debug.")

	var obs InvokeObserver
	if !isDebug && meta != nil && meta.Observer != nil {
		obs = meta.Observer
		obs.OnCallStart(caller, op, payload)
	}

	env := executeRPCInner(ctx, meta, isDebug, caller, op, payload, dispatchEp)
	env = env.WithTraceID(trimmedTrace)

	elapsedUS := uint64(max(int64(0), time.Since(started).Microseconds()))
	if obs != nil {
		obs.OnCallEnd(caller, op, env.BizCode, elapsedUS)
	}
	if env.BizCode != 0 {
		slog.Warn("gateway.rpc.refused",
			slog.String("op", op),
			slog.String("trace_id", trimmedTrace),
			slog.Uint64("biz_code", uint64(env.BizCode)),
			slog.Uint64("duration_us", elapsedUS),
		)
	} else {
		slog.Debug("gateway.rpc.ok",
			slog.String("op", op),
			slog.String("trace_id", trimmedTrace),
			slog.Uint64("duration_us", elapsedUS),
		)
	}
	return env
}

func executeRPCInner(
	ctx context.Context,
	meta *GatewayMeta,
	isDebug bool,
	caller CallerContext,
	op string,
	payload json.RawMessage,
	dispatchEp func(context.Context, CallerContext, protocol.EndpointId, json.RawMessage) (json.RawMessage, *protocol.ApiError),
) protocol.Envelope {
	if !isDebug && meta != nil && meta.FaultGate != nil {
		if delayMS := meta.FaultGate.DelayMS(op); delayMS > 0 {
			timer := time.NewTimer(time.Duration(delayMS) * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return protocol.EnvelopeFailure(protocol.NewApiError(protocol.BizCodeServiceUnavailable, ctx.Err().Error()))
			case <-timer.C:
			}
		}
	}

	if epID, ok := protocol.EndpointIdFromOp(op); ok {
		spec := epID.Spec()
		if denied := CheckCan(caller, op, spec.Can); denied != nil {
			return *denied
		}
		norm := NormalizePayload(spec, payload)
		if dispatchEp == nil {
			return protocol.EnvelopeFailure(protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("no handler for %s", op)))
		}
		raw, apiErr := dispatchEp(ctx, caller, epID, norm)
		return FinishOutcome(spec, raw, apiErr)
	}

	return protocol.EnvelopeFailure(protocol.NewApiError(protocol.BizCodeRouteNotFound, fmt.Sprintf("no endpoint %s", op)))
}
