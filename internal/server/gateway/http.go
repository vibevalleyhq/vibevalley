package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

const (
	// LocalTokenPrefix prefixes random per-process loopback HTTP bearer tokens.
	LocalTokenPrefix = "vv_loc_"
	// DeviceTokenPrefix prefixes paired remote device bearer tokens.
	DeviceTokenPrefix = "vv_dev_"

	maxJSONBodyBytes   = 16 * 1024 * 1024
	maxMediaUploadSize = 512 << 20 // 512 MiB (matches domains/media.go)
)

var sseHeartbeatInterval = 20 * time.Second

// IsAllowedRemoteIP reports whether ip is permitted for the remote listener:
// loopback (127.0.0.0/8, ::1) and Tailscale CGNAT (100.64.0.0/10) are allowed by default;
// RFC1918 private IPv4 and IPv6 ULA (fc00::/7) are additionally permitted only when allowLAN is true.
func IsAllowedRemoteIP(ip net.IP, allowLAN bool) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		if v4.IsLoopback() {
			return true
		}
		if v4[0] == 100 && (v4[1]&0xc0) == 64 {
			return true
		}
		return allowLAN && v4.IsPrivate()
	}
	v6 := ip.To16()
	if v6 == nil {
		return false
	}
	if v6.IsLoopback() {
		return true
	}
	return allowLAN && (v6[0]&0xfe) == 0xfc
}

func parseHostIP(addr string) (net.IP, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	if strings.EqualFold(host, "localhost") {
		return net.IPv4(127, 0, 0, 1), nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, fmt.Errorf("listen host %q must be an IP address or localhost", host)
	}
	return ip, nil
}

func generatePrefixedToken(prefix string) (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return prefix + hex.EncodeToString(buf[:]), nil
}

// Listener manages a running HTTP/SSE gateway listener and its TaskGroup lifecycle.
type Listener struct {
	ln         net.Listener
	srv        *http.Server
	localToken core.Secret[string]
	tasks      *core.TaskGroup
	closeOnce  sync.Once
}

// Addr returns the bound network address.
func (l *Listener) Addr() net.Addr {
	if l == nil || l.ln == nil {
		return nil
	}
	return l.ln.Addr()
}

// URL returns the base HTTP URL (e.g. "http://127.0.0.1:7433").
func (l *Listener) URL() string {
	if l == nil || l.ln == nil {
		return ""
	}
	return "http://" + l.ln.Addr().String()
}

// LocalToken returns the random per-listener loopback bearer token (empty for remote listeners).
func (l *Listener) LocalToken() string {
	if l == nil {
		return ""
	}
	return l.localToken.Expose()
}

// Shutdown cancels active SSE streams and gracefully drains the HTTP server.
func (l *Listener) Shutdown(ctx context.Context) error {
	if l == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var shutdownErr error
	l.closeOnce.Do(func() {
		// Cancel BaseContext first so long-lived SSE handlers exit immediately before Server.Shutdown drains.
		l.tasks.Shutdown(0)
		shutdownErr = l.srv.Shutdown(ctx)
		l.tasks.Shutdown(2 * time.Second)
	})
	return shutdownErr
}

// Serve binds a loopback-only HTTP gateway listener on addr and generates a random vv_loc_ bearer token.
func Serve(server Server, ports GatewayPorts, addr string) (*Listener, error) {
	ip, err := parseHostIP(addr)
	if err != nil {
		return nil, err
	}
	if !ip.IsLoopback() {
		return nil, errors.New("loopback addresses only")
	}
	tok, err := generatePrefixedToken(LocalTokenPrefix)
	if err != nil {
		return nil, err
	}
	return bindAndServe(server, ports, addr, false, tok)
}

// ServeRemote binds a controlled remote HTTP gateway listener on addr, enforcing IsAllowedRemoteIP
// unless VIBEVALLEY_REMOTE_ALLOW_ALL=1 is set.
func ServeRemote(server Server, ports GatewayPorts, addr string, allowLAN bool) (*Listener, error) {
	ip, err := parseHostIP(addr)
	if err != nil {
		return nil, err
	}
	lanEnabled := allowLAN || env.VarFlag("VIBEVALLEY_REMOTE_ALLOW_LAN")
	if !env.VarFlag("VIBEVALLEY_REMOTE_ALLOW_ALL") && !IsAllowedRemoteIP(ip, lanEnabled) {
		return nil, errors.New("remote listener allows loopback or Tailscale addresses only (enable allowLan or VIBEVALLEY_REMOTE_ALLOW_LAN=1 for plaintext LAN)")
	}
	return bindAndServe(server, ports, addr, true, "")
}

func bindAndServe(server Server, ports GatewayPorts, addr string, isRemote bool, localToken string) (*Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	tasks := core.NewTaskGroup(context.Background())
	srv := &http.Server{
		Handler:           Handler(server, ports, isRemote, localToken),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return tasks.Context()
		},
	}
	l := &Listener{
		ln:         ln,
		srv:        srv,
		localToken: core.NewSecret(localToken),
		tasks:      tasks,
	}
	tasks.Go("gateway.http.serve", func(_ context.Context) {
		if serveErr := srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			slog.Warn("gateway.http.serve exited with error", slog.String("addr", ln.Addr().String()), slog.Any("error", serveErr))
		}
	})
	return l, nil
}

// Handler returns the chi-backed http.Handler implementing all VibeValley gateway HTTP, SSE, media, and MCP routes.
func Handler(server Server, ports GatewayPorts, isRemote bool, localToken string) http.Handler {
	h := &gatewayHandler{
		server:     server,
		ports:      ports,
		isRemote:   isRemote,
		localToken: core.NewSecret(localToken),
	}
	h.router = h.buildRouter()
	return h
}

type gatewayHandler struct {
	server     Server
	ports      GatewayPorts
	isRemote   bool
	localToken core.Secret[string]
	router     chi.Router
}

func (h *gatewayHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.router.ServeHTTP(w, r)
}

func (h *gatewayHandler) buildRouter() chi.Router {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if peerIP := remoteIPFromRequest(req); peerIP != "" {
				req = req.WithContext(WithRemoteIP(req.Context(), peerIP))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Use(middleware.StripSlashes)

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		h.writeAPIError(w, req, protocol.NewApiError(protocol.BizCodeRouteNotFound, "no such route"))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/mcp" {
			h.writeAPIError(w, req, protocol.NewApiError(protocol.BizCodeMethodNotAllowed, "use POST"))
			return
		}
		if isGatewayResourcePath(req.URL.Path) {
			h.writeAPIError(w, req, protocol.NewApiError(protocol.BizCodeMethodNotAllowed, "method not allowed"))
			return
		}
		if req.Method == http.MethodGet && strings.HasPrefix(req.URL.Path, "/api/v1/") {
			h.writeAPIError(w, req, protocol.NewApiError(protocol.BizCodeMethodNotAllowed, "use POST"))
			return
		}
		h.writeAPIError(w, req, protocol.NewApiError(protocol.BizCodeRouteNotFound, "no such route"))
	})

	r.Post("/mcp", h.handleMCP)

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", h.handleHealth)
		api.Get("/schema", h.handleSchema)
		api.Get("/machine/ws", h.handleMachineWS)
		api.Get("/live", h.handleLive)
		api.Get("/events", h.handleLive)

		api.Get("/slice/{name}", func(w http.ResponseWriter, req *http.Request) {
			h.handleSlice(w, req, chi.URLParam(req, "name"))
		})
		api.Get("/subscribe/{name}", func(w http.ResponseWriter, req *http.Request) {
			h.handleSubscribe(w, req, chi.URLParam(req, "name"))
		})

		api.Get("/attachment/{id}", func(w http.ResponseWriter, req *http.Request) {
			h.handleAttachment(w, req, chi.URLParam(req, "id"))
		})
		api.Head("/attachment/{id}", func(w http.ResponseWriter, req *http.Request) {
			h.handleAttachment(w, req, chi.URLParam(req, "id"))
		})

		api.Get("/note/{id}/cover", func(w http.ResponseWriter, req *http.Request) {
			h.handleNoteCover(w, req, chi.URLParam(req, "id"))
		})
		api.Head("/note/{id}/cover", func(w http.ResponseWriter, req *http.Request) {
			h.handleNoteCover(w, req, chi.URLParam(req, "id"))
		})

		api.Get("/note/{id}/export.html", func(w http.ResponseWriter, req *http.Request) {
			h.handleNoteExportHTML(w, req, chi.URLParam(req, "id"))
		})
		api.Head("/note/{id}/export.html", func(w http.ResponseWriter, req *http.Request) {
			h.handleNoteExportHTML(w, req, chi.URLParam(req, "id"))
		})

		api.Get("/media/input/{id}/content", func(w http.ResponseWriter, req *http.Request) {
			h.handleMediaInputGet(w, req, chi.URLParam(req, "id"))
		})
		api.Head("/media/input/{id}/content", func(w http.ResponseWriter, req *http.Request) {
			h.handleMediaInputGet(w, req, chi.URLParam(req, "id"))
		})
		api.Put("/media/input/{id}/content", func(w http.ResponseWriter, req *http.Request) {
			h.handleMediaInputUpload(w, req, chi.URLParam(req, "id"))
		})

		for _, ep := range protocol.Endpoints {
			op := ep.Op
			api.Post("/"+strings.ReplaceAll(op, ".", "/"), func(w http.ResponseWriter, req *http.Request) {
				h.handleCommandOp(w, req, op)
			})
		}

		// Wildcard POST preserves auth-first + native-endpoint 404 + observer semantics for unknown/native ops.
		api.Post("/*", func(w http.ResponseWriter, req *http.Request) {
			rest := strings.Trim(chi.URLParam(req, "*"), "/")
			h.handleCommandOp(w, req, strings.ReplaceAll(rest, "/", "."))
		})
	})

	return r
}

func isGatewayResourcePath(p string) bool {
	if !strings.HasPrefix(p, "/api/v1/") {
		return false
	}
	trimmed := strings.TrimSuffix(strings.TrimPrefix(p, "/api/v1/"), "/")
	switch trimmed {
	case "health", "schema", "machine/ws", "live", "events":
		return true
	}
	parts := strings.Split(trimmed, "/")
	switch len(parts) {
	case 2:
		return (parts[0] == "slice" || parts[0] == "subscribe" || parts[0] == "attachment") && parts[1] != ""
	case 3:
		return parts[0] == "note" && parts[1] != "" && (parts[2] == "cover" || parts[2] == "export.html")
	case 4:
		return parts[0] == "media" && parts[1] == "input" && parts[2] != "" && parts[3] == "content"
	default:
		return false
	}
}

func (h *gatewayHandler) handleMachineWS(w http.ResponseWriter, r *http.Request) {
	if h.ports.MachineWS == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "machine WebSocket unavailable"))
		return
	}
	h.ports.MachineWS.ServeHTTP(w, r)
}

func requestTraceID(r *http.Request) string {
	raw := strings.TrimSpace(r.Header.Get("X-Trace-Id"))
	if raw != "" && raw != "0" {
		return raw
	}
	return protocol.NewTraceID()
}

type authOptions struct {
	allowSignedQuery   bool
	allowLocalHealth   bool
	allowRemotePairing bool
	allowPublicAuth    bool
	requireClientScope bool
}

func (h *gatewayHandler) authenticate(r *http.Request, opts authOptions) (CallerContext, *protocol.ApiError) {
	traceID := requestTraceID(r)
	caller, apiErr := h.authenticateCore(r, traceID, opts)
	if apiErr != nil {
		return CallerContext{}, apiErr
	}
	if opts.requireClientScope {
		if err := AuthorizeAPI(caller, GatewayAction{Kind: ActionClientScope}); err != nil {
			return CallerContext{}, err
		}
	}
	return caller, nil
}

func (h *gatewayHandler) authenticateCore(r *http.Request, traceID string, opts authOptions) (CallerContext, *protocol.ApiError) {
	if token, ok := parseBearerHeader(r); ok {
		if h.matchesLocalToken(token) {
			if !isLoopbackOriginAllowed(r) {
				return CallerContext{}, protocol.NewApiError(protocol.BizCodeForbidden, "forbidden")
			}
			ctx := LocalOwnerContext()
			ctx.TraceID = traceID
			if client := strings.TrimSpace(r.Header.Get("X-VibeValley-Client")); client != "" {
				ctx.Client = client
			} else {
				ctx.Client = "http-loopback"
			}
			return ctx, nil
		}
		if strings.HasPrefix(token, LocalTokenPrefix) {
			return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
		}
		if isUserBearerToken(token) {
			if h.ports.UserAuth == nil {
				return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
			}
			ident, verified := h.ports.UserAuth.AuthenticateUserToken(r.Context(), token)
			if !verified {
				return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
			}
			ctx := TeamUserContext(ident)
			ctx.TraceID = traceID
			return ctx, nil
		}
		if h.ports.RemoteAuth == nil {
			return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
		}
		ident, verified := h.ports.RemoteAuth.AuthenticateDevice(r.Context(), token)
		if !verified {
			return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
		}
		ctx := RemoteDeviceContext(ident.DeviceID, ident.Scope)
		ctx.TraceID = traceID
		if ident.Name != "" {
			ctx.Client = ident.Name
		}
		return ctx, nil
	}

	if opts.allowSignedQuery {
		q := r.URL.Query()
		if strings.TrimSpace(q.Get("token")) != "" {
			return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "long-lived tokens are not permitted in URL query parameters; use a signed media URL")
		}
		expStr := strings.TrimSpace(q.Get("exp"))
		sig := strings.TrimSpace(q.Get("sig"))
		if expStr != "" || sig != "" {
			expMS, err := strconv.ParseInt(expStr, 10, 64)
			if err != nil || sig == "" || h.ports.RemoteAuth == nil {
				return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
			}
			normPath := strings.TrimRight(r.URL.Path, "/")
			if !h.ports.RemoteAuth.VerifyMediaSignature(normPath, expMS, sig) {
				return CallerContext{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
			}
			if !h.isRemote {
				if !isLoopbackOriginAllowed(r) {
					return CallerContext{}, protocol.NewApiError(protocol.BizCodeForbidden, "forbidden")
				}
				ctx := LocalOwnerContext()
				ctx.TraceID = traceID
				return ctx, nil
			}
			ctx := RemoteDeviceContext("signed-media", string(RemoteScopeClient))
			ctx.TraceID = traceID
			return ctx, nil
		}
	}

	if opts.allowPublicAuth {
		ctx := PublicAuthContext()
		ctx.TraceID = traceID
		return ctx, nil
	}

	if opts.allowRemotePairing && h.isRemote {
		ctx := RemotePairingContext()
		ctx.TraceID = traceID
		return ctx, nil
	}

	if opts.allowLocalHealth && !h.isRemote && isLoopbackOriginAllowed(r) {
		ctx := LocalAnonymousContext()
		ctx.TraceID = traceID
		return ctx, nil
	}

	return CallerContext{}, protocol.NewApiError(protocol.BizCodeForbidden, "forbidden")
}

func (h *gatewayHandler) writeAPIError(w http.ResponseWriter, r *http.Request, apiErr *protocol.ApiError) {
	env := protocol.EnvelopeFailure(apiErr).WithTraceID(requestTraceID(r))
	writeEnvelope(w, env)
}

func writeEnvelope(w http.ResponseWriter, env protocol.Envelope) {
	status := http.StatusOK
	if env.BizCode != 0 {
		if code, ok := protocol.BizCodeFromCode(env.BizCode); ok {
			status = int(code.Meta().Status)
		} else {
			status = http.StatusInternalServerError
		}
	}
	wire := env
	if status >= 500 {
		slog.Error("gateway.http.redacting_5xx",
			slog.Uint64("biz_code", uint64(env.BizCode)),
			slog.Int("status", status),
			slog.String("message", env.Message),
		)
		safeMsg := "internal server error"
		if status == http.StatusServiceUnavailable {
			safeMsg = "service unavailable"
		}
		wire = protocol.Envelope{
			BizCode: env.BizCode,
			Message: safeMsg,
			TraceId: env.TraceId,
		}
	}
	body, err := json.Marshal(wire)
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"bizCode":100007,"message":"internal server error"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if wire.TraceId != nil && *wire.TraceId != "" {
		w.Header().Set("X-Trace-Id", *wire.TraceId)
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (h *gatewayHandler) handleSchema(w http.ResponseWriter, r *http.Request) {
	if _, apiErr := h.authenticate(r, authOptions{allowLocalHealth: true}); apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	raw, err := protocol.ExportSchemaJSON(format)
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (h *gatewayHandler) handleHealth(w http.ResponseWriter, r *http.Request) {
	caller, apiErr := h.authenticate(r, authOptions{allowLocalHealth: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.server == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"))
		return
	}
	env := h.server.Call(r.Context(), caller, "server.health.get", json.RawMessage("{}"))
	if env.TraceId == nil {
		env = env.WithTraceID(caller.TraceID)
	}
	writeEnvelope(w, env)
}

func (h *gatewayHandler) handleCommandOp(w http.ResponseWriter, r *http.Request, op string) {
	if _, isNative := protocol.NativeEndpointIdFromOp(op); isNative {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeRouteNotFound, "this operation is only available in the native app"))
		return
	}
	caller, apiErr := h.authenticate(r, authOptions{
		allowLocalHealth:   op == "server.health.get",
		allowRemotePairing: op == "remote.pair.exchange",
		allowPublicAuth:    op == "auth.status" || op == "auth.bootstrap" || op == "auth.login" || op == "auth.register",
	})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.server == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes+1))
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error()))
		return
	}
	if len(body) > maxJSONBodyBytes {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodePayloadTooLarge, "request body too large"))
		return
	}
	trimmedBody := bytes.TrimSpace(body)
	var payload json.RawMessage
	if len(trimmedBody) == 0 {
		payload = json.RawMessage("{}")
	} else {
		if !json.Valid(trimmedBody) {
			h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid JSON payload"))
			return
		}
		payload = json.RawMessage(trimmedBody)
	}
	env := h.server.Call(r.Context(), caller, op, payload)
	if env.TraceId == nil {
		env = env.WithTraceID(caller.TraceID)
	}
	writeEnvelope(w, env)
}

func (h *gatewayHandler) handleMCP(w http.ResponseWriter, r *http.Request) {
	if h.isRemote || !isLoopbackOriginAllowed(r) {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeForbidden, "forbidden"))
		return
	}
	rawToken, hasBearer := parseBearerHeader(r)
	if strings.HasPrefix(rawToken, DeviceTokenPrefix) {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeForbidden, "forbidden"))
		return
	}
	if !hasBearer || !h.matchesLocalToken(rawToken) {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized"))
		return
	}
	bearerToken := ""

	if h.ports.MCP == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "no MCP here"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes+1))
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error()))
		return
	}
	if len(body) > maxJSONBodyBytes {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodePayloadTooLarge, "request body too large"))
		return
	}

	headers := make(map[string]string, len(r.Header))
	for k, vals := range r.Header {
		if len(vals) > 0 {
			headers[strings.ToLower(k)] = vals[0]
		}
	}

	reply := h.ports.MCP.HandleHTTP(r.Context(), headers, bearerToken, string(body))
	status := reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	if reply.ProtocolVersion != "" {
		w.Header().Set("MCP-Protocol-Version", reply.ProtocolVersion)
	}
	if reply.CacheControl != "" {
		w.Header().Set("Cache-Control", reply.CacheControl)
	}
	if reply.Body != "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if reply.Body != "" {
		_, _ = w.Write([]byte(reply.Body))
	}
}

func parseAfterSeq(r *http.Request) (int64, bool) {
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return v, true
		}
	}
	if raw := kitnet.LastEventID(r); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return v, true
		}
	}
	return 0, false
}

func (h *gatewayHandler) handleSlice(w http.ResponseWriter, r *http.Request, name string) {
	caller, apiErr := h.authenticate(r, authOptions{requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	kind, ok := protocol.ParseSliceKind(name)
	if !ok {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeRouteNotFound, fmt.Sprintf("unknown slice %s", name)))
		return
	}
	if h.server == nil || h.server.Feed() == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("slice stream unavailable for %s", name)))
		return
	}
	sf := h.server.Feed()

	wantsJSON := r.URL.Query().Get("once") == "1" || strings.Contains(r.Header.Get("Accept"), "application/json")
	if wantsJSON {
		snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind)
		if !found {
			h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("slice snapshot unavailable for %s", name)))
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(snap.JSON))
		return
	}

	afterSeq, hasAfter := parseAfterSeq(r)
	ch, unsub, subOK := sf.SubscribeKind(kind)
	if !subOK {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("slice stream unavailable for %s", name)))
		return
	}
	defer unsub()

	sse, err := kitnet.NewSSEWriter(w)
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInternalError, err.Error()))
		return
	}

	lastSent := int64(-1)
	if hasAfter {
		lastSent = afterSeq
	}
	if snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind); found && (!hasAfter || snap.Seq > afterSeq) {
		if err := sse.Send(kitnet.SSEEvent{
			ID:   strconv.FormatInt(snap.Seq, 10),
			Data: snap.JSON,
		}); err != nil {
			return
		}
		lastSent = snap.Seq
	}

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case _, open := <-ch:
			if !open {
				return
			}
			snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind)
			if found && snap.Seq > lastSent {
				if err := sse.Send(kitnet.SSEEvent{
					ID:   strconv.FormatInt(snap.Seq, 10),
					Data: snap.JSON,
				}); err != nil {
					return
				}
				lastSent = snap.Seq
			}
		case <-ticker.C:
			if err := sse.SendComment("ping"); err != nil {
				return
			}
		}
	}
}

func (h *gatewayHandler) handleLive(w http.ResponseWriter, r *http.Request) {
	caller, apiErr := h.authenticate(r, authOptions{requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.server == nil || h.server.Feed() == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "live feed unavailable"))
		return
	}
	sf := h.server.Feed()
	afterSeq, hasAfter := parseAfterSeq(r)

	chBoard, unsubBoard, _ := sf.SubscribeKind(protocol.SliceKindBoard)
	defer unsubBoard()
	chSessions, unsubSessions, _ := sf.SubscribeKind(protocol.SliceKindSessions)
	defer unsubSessions()
	chCollab, unsubCollab, _ := sf.SubscribeKind(protocol.SliceKindCollab)
	defer unsubCollab()
	chInbox, unsubInbox, _ := sf.SubscribeKind(protocol.SliceKindInbox)
	defer unsubInbox()
	chOps, unsubOps, _ := sf.SubscribeKind(protocol.SliceKindOps)
	defer unsubOps()
	chFarm, unsubFarm, _ := sf.SubscribeKind(protocol.SliceKindFarm)
	defer unsubFarm()

	sse, err := kitnet.NewSSEWriter(w)
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInternalError, err.Error()))
		return
	}

	lastSent := map[protocol.SliceKind]int64{
		protocol.SliceKindBoard:    -1,
		protocol.SliceKindSessions: -1,
		protocol.SliceKindCollab:   -1,
		protocol.SliceKindInbox:    -1,
		protocol.SliceKindOps:      -1,
		protocol.SliceKindFarm:     -1,
	}
	if hasAfter {
		for k := range lastSent {
			lastSent[k] = afterSeq
		}
	}

	sendSlice := func(kind protocol.SliceKind) error {
		snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind)
		if !found || snap.Seq <= lastSent[kind] {
			return nil
		}
		if err := sse.Send(kitnet.SSEEvent{
			ID:    strconv.FormatInt(snap.Seq, 10),
			Event: string(kind),
			Data:  snap.JSON,
		}); err != nil {
			return err
		}
		lastSent[kind] = snap.Seq
		return nil
	}

	for _, kind := range protocol.AllSliceKinds {
		if err := sendSlice(kind); err != nil {
			return
		}
	}

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		if chBoard == nil && chSessions == nil && chCollab == nil && chInbox == nil && chOps == nil && chFarm == nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case _, open := <-chBoard:
			if !open {
				chBoard = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindBoard); err != nil {
				return
			}
		case _, open := <-chSessions:
			if !open {
				chSessions = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindSessions); err != nil {
				return
			}
		case _, open := <-chCollab:
			if !open {
				chCollab = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindCollab); err != nil {
				return
			}
		case _, open := <-chInbox:
			if !open {
				chInbox = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindInbox); err != nil {
				return
			}
		case _, open := <-chOps:
			if !open {
				chOps = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindOps); err != nil {
				return
			}
		case _, open := <-chFarm:
			if !open {
				chFarm = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindFarm); err != nil {
				return
			}
		case <-ticker.C:
			if err := sse.SendComment("ping"); err != nil {
				return
			}
		}
	}
}

func (h *gatewayHandler) handleSubscribe(w http.ResponseWriter, r *http.Request, name string) {
	caller, apiErr := h.authenticate(r, authOptions{})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.server == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"))
		return
	}
	rawPayload := strings.TrimSpace(r.URL.Query().Get("payload"))
	if rawPayload == "" {
		rawPayload = "{}"
	}
	if !json.Valid([]byte(rawPayload)) {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid JSON payload"))
		return
	}
	ch, unsub, subErr := h.server.Subscribe(r.Context(), caller, name, json.RawMessage(rawPayload))
	if subErr != nil {
		h.writeAPIError(w, r, subErr)
		return
	}
	if unsub != nil {
		defer unsub()
	}

	sse, err := kitnet.NewSSEWriter(w)
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInternalError, err.Error()))
		return
	}

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if err := sse.Send(kitnet.SSEEvent{
				ID:    ev.ID,
				Event: ev.Event,
				Data:  string(ev.Data),
			}); err != nil {
				return
			}
		case <-ticker.C:
			if err := sse.SendComment("ping"); err != nil {
				return
			}
		}
	}
}

func (h *gatewayHandler) serveMediaFile(w http.ResponseWriter, r *http.Request, name, cacheControl string, mf *MediaFile) {
	if mf == nil || mf.Open == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeNotFound, "media file not found"))
		return
	}
	rs, err := mf.Open()
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeNotFound, err.Error()))
		return
	}
	defer func() { _ = rs.Close() }()

	ct := strings.TrimSpace(mf.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeContent(w, r, name, mf.ModTime, rs)
}

func (h *gatewayHandler) handleAttachment(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	mf, openErr := h.ports.Media.OpenAttachment(r.Context(), id)
	if openErr != nil {
		h.writeAPIError(w, r, openErr)
		return
	}
	h.serveMediaFile(w, r, id, "private, max-age=31536000, immutable", mf)
}

func (h *gatewayHandler) handleNoteCover(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	mf, openErr := h.ports.Media.OpenNoteCover(r.Context(), id)
	if openErr != nil {
		h.writeAPIError(w, r, openErr)
		return
	}
	h.serveMediaFile(w, r, "cover", "private, no-cache", mf)
}

func (h *gatewayHandler) handleNoteExportHTML(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	htmlBody, exportErr := h.ports.Media.ExportNoteHTML(r.Context(), id)
	if exportErr != nil {
		h.writeAPIError(w, r, exportErr)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeContent(w, r, id+".html", time.Time{}, strings.NewReader(htmlBody))
}

func (h *gatewayHandler) handleMediaInputGet(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	mf, openErr := h.ports.Media.OpenMediaInput(r.Context(), id)
	if openErr != nil {
		h.writeAPIError(w, r, openErr)
		return
	}
	h.serveMediaFile(w, r, id, "private, no-store", mf)
}

func (h *gatewayHandler) handleMediaInputUpload(w http.ResponseWriter, r *http.Request, id string) {
	caller, apiErr := h.authenticate(r, authOptions{requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if r.ContentLength > maxMediaUploadSize {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodePayloadTooLarge, fmt.Sprintf("the body exceeds %d bytes", maxMediaUploadSize)))
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	limited := io.LimitReader(r.Body, maxMediaUploadSize+1)
	res, uploadErr := h.ports.Media.UploadMediaInput(r.Context(), id, r.Header.Get("Content-Type"), limited)
	if uploadErr != nil {
		h.writeAPIError(w, r, uploadErr)
		return
	}
	writeEnvelope(w, protocol.EnvelopeRawOK(res).WithTraceID(caller.TraceID))
}

// InProcBridge wraps a Server for zero-serialization in-process desktop UI integration.
// Slice reads load lock-free atomic.Pointer snapshots directly from StateFeed.
type InProcBridge struct {
	server Server
}

// NewInProcBridge creates an InProcBridge bound to server.
func NewInProcBridge(server Server) *InProcBridge {
	return &InProcBridge{server: server}
}

// Feed returns the underlying lock-free StateFeed (or nil if uninitialized).
func (b *InProcBridge) Feed() *feed.StateFeed {
	if b == nil || b.server == nil {
		return nil
	}
	return b.server.Feed()
}

// Board returns the latest immutable BoardSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Board() *feed.SliceSnapshot[protocol.BoardSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Board().Load()
}

// Sessions returns the latest immutable SessionsSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Sessions() *feed.SliceSnapshot[protocol.SessionsSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Sessions().Load()
}

// Collab returns the latest immutable CollabSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Collab() *feed.SliceSnapshot[protocol.CollabSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Collab().Load()
}

// Inbox returns the latest immutable InboxSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Inbox() *feed.SliceSnapshot[protocol.InboxSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Inbox().Load()
}

// Ops returns the latest immutable OpsSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Ops() *feed.SliceSnapshot[protocol.OpsSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Ops().Load()
}

// Farm returns the latest immutable FarmSlice snapshot pointer with zero locks and zero JSON decoding.
func (b *InProcBridge) Farm() *feed.SliceSnapshot[protocol.FarmSlice] {
	f := b.Feed()
	if f == nil {
		return nil
	}
	return f.Farm().Load()
}

// SubscribeSlice subscribes to coalesced wake notifications for a specific StateFeed slice.
func (b *InProcBridge) SubscribeSlice(kind protocol.SliceKind) (<-chan struct{}, func(), bool) {
	f := b.Feed()
	if f == nil {
		return nil, nil, false
	}
	return f.SubscribeKind(kind)
}

// SubscribeSessionEvents subscribes to coalesced push wakeups for a streaming session.
func (b *InProcBridge) SubscribeSessionEvents(sessionID string) (<-chan struct{}, func(), bool) {
	f := b.Feed()
	if f == nil {
		return nil, nil, false
	}
	return f.SubscribeSessionEvents(sessionID)
}

// CallDirect invokes op as the authenticated local owner using the zero-serialization fast path
// when supported by the underlying server.
func (b *InProcBridge) CallDirect(ctx context.Context, op string, req any) (any, *protocol.ApiError, bool) {
	return b.CallDirectWith(ctx, LocalOwnerContext(), op, req)
}

// CallDirectWith invokes op with an explicit CallerContext using the zero-serialization fast path
// when supported by the underlying server.
func (b *InProcBridge) CallDirectWith(ctx context.Context, caller CallerContext, op string, req any) (any, *protocol.ApiError, bool) {
	if b == nil || b.server == nil {
		return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"), true
	}
	direct, ok := b.server.(DirectCallServer)
	if !ok {
		return nil, nil, false
	}
	return direct.CallDirect(ctx, caller, op, req)
}

// Call invokes op as the authenticated local owner.
func (b *InProcBridge) Call(ctx context.Context, op string, payload json.RawMessage) protocol.Envelope {
	return b.CallWith(ctx, LocalOwnerContext(), op, payload)
}

// CallWith invokes op using an explicit CallerContext.
func (b *InProcBridge) CallWith(ctx context.Context, caller CallerContext, op string, payload json.RawMessage) protocol.Envelope {
	if b == nil || b.server == nil {
		return protocol.EnvelopeFailure(protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"))
	}
	return b.server.Call(ctx, caller, op, payload)
}

// Subscribe opens a server subscription stream as the authenticated local owner.
func (b *InProcBridge) Subscribe(ctx context.Context, name string, payload json.RawMessage) (<-chan LiveEvent, func(), *protocol.ApiError) {
	if b == nil || b.server == nil {
		return nil, nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable")
	}
	return b.server.Subscribe(ctx, LocalOwnerContext(), name, payload)
}

// InvokeTyped invokes op on b as local owner, preferring the zero-serialization DirectCallServer
// path when supported and falling back to JSON marshal/unmarshal otherwise.
func InvokeTyped[Req, Resp any](ctx context.Context, b *InProcBridge, op string, req Req) (Resp, *protocol.ApiError) {
	var zero Resp
	if resp, apiErr, handled := b.CallDirect(ctx, op, req); handled {
		if apiErr != nil {
			return zero, apiErr
		}
		if resp == nil {
			return zero, nil
		}
		if typed, ok := resp.(Resp); ok {
			return typed, nil
		}
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return zero, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	env := b.Call(ctx, op, raw)
	if env.BizCode != 0 {
		return zero, env.ApiErr()
	}
	trimmed := bytes.TrimSpace(env.Data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return zero, nil
	}
	var resp Resp
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return zero, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return resp, nil
}
