package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	mediaURLTTLMS      = int64(5 * 60 * 1000)
	mediaURLMaxSkewMS  = int64(60 * 1000)
	lastUsedThrottleMS = int64(60 * 1000)
	defaultRemotePort  = uint16(7533)
)

// RemoteConfig holds persisted remote gateway listener configuration and media signing key.
type RemoteConfig struct {
	Enabled    bool
	BindAddr   string
	Port       uint16
	AllowLAN   bool
	SigningKey []byte
}

// RemoteManager manages the optional remote HTTP listener (default OFF), one-time pairing codes,
// paired device bearer authentication, token rotation/revocation, and short-lived signed media URLs.
type RemoteManager struct {
	clock   core.Clock
	store   RemoteStore
	version string

	lifecycleMu    sync.Mutex
	mu             sync.Mutex
	server         Server
	ports          GatewayPorts
	enabled        bool
	listener       *Listener
	signingKey     []byte
	pairCodes      []pairCodeEntry
	failedAttempts map[string][]int64
	lastUsedAt     map[string]int64
}

var _ RemoteAuth = (*RemoteManager)(nil)

// NewRemoteManager constructs a RemoteManager in the default OFF state.
func NewRemoteManager(clock core.Clock, store RemoteStore, server Server, ports GatewayPorts, version string) *RemoteManager {
	if clock == nil {
		clock = core.DefaultClock()
	}
	if store == nil {
		store = NewMemoryRemoteStore()
	}
	var signingKey []byte
	if cfg, err := store.GetConfig(context.Background()); err == nil && len(cfg.SigningKey) > 0 {
		signingKey = slices.Clone(cfg.SigningKey)
	}
	if len(signingKey) == 0 {
		signingKey = make([]byte, 32)
		_, _ = rand.Read(signingKey)
	}
	return &RemoteManager{
		clock:          clock,
		store:          store,
		version:        version,
		server:         server,
		ports:          ports,
		enabled:        false,
		signingKey:     signingKey,
		failedAttempts: make(map[string][]int64),
		lastUsedAt:     make(map[string]int64),
	}
}

// SetServer binds or updates the Server and GatewayPorts used when launching the remote listener.
func (m *RemoteManager) SetServer(server Server, ports GatewayPorts) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.server = server
	m.ports = ports
}

// Status returns the current remote listener state, network addresses, and paired device summaries.
func (m *RemoteManager) Status(ctx context.Context) protocol.RemoteStatus {
	cfg, _ := m.store.GetConfig(ctx)
	records, _ := m.store.ListDevices(ctx)

	devices := make([]protocol.RemoteDeviceSummary, 0, len(records))
	for _, rec := range records {
		devices = append(devices, rec.toSummary())
	}

	m.mu.Lock()
	enabled := m.enabled
	ln := m.listener
	m.mu.Unlock()

	listening := false
	var bindAddr *string
	var urlStr *string
	port := cfg.Port
	if port == 0 {
		port = defaultRemotePort
	}
	if ln != nil {
		listening = true
		if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
			ipStr := tcpAddr.IP.String()
			bindAddr = &ipStr
			port = uint16(tcpAddr.Port)
		}
		u := ln.URL()
		urlStr = &u
	} else if strings.TrimSpace(cfg.BindAddr) != "" {
		b := cfg.BindAddr
		bindAddr = &b
	}

	lanIP, tsIP := detectInterfaceIPs()
	var lanPtr, tsPtr *string
	if lanIP != "" {
		lanPtr = &lanIP
	}
	if tsIP != "" {
		tsPtr = &tsIP
	}

	return protocol.RemoteStatus{
		Enabled:         enabled,
		Listening:       listening,
		BindAddr:        bindAddr,
		Port:            port,
		LanIp:           lanPtr,
		TailscaleIp:     tsPtr,
		TailscaleOnline: tsIP != "",
		Url:             urlStr,
		Devices:         devices,
	}
}

// Enable starts or rebinds the remote HTTP listener on an allowed address (loopback/Tailscale,
// or RFC1918 LAN/ULA when allowLan is explicitly set).
func (m *RemoteManager) Enable(ctx context.Context, caller CallerContext, req protocol.RemoteEnableRequest) (protocol.RemoteStatus, *protocol.ApiError) {
	if err := AuthorizeAPI(caller, GatewayAction{Kind: ActionManageRemote}); err != nil {
		return m.Status(ctx), err
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	stored, _ := m.store.GetConfig(ctx)
	allowLAN := (req.AllowLan != nil && *req.AllowLan) || env.VarFlag("VIBEVALLEY_REMOTE_ALLOW_LAN")

	var rawBind string
	if req.BindAddr != nil && strings.TrimSpace(*req.BindAddr) != "" {
		rawBind = strings.TrimSpace(*req.BindAddr)
	} else if envBind, ok := env.VarTrimmed("VIBEVALLEY_REMOTE_BIND"); ok {
		rawBind = envBind
	}

	var ip net.IP
	if rawBind != "" {
		if strings.EqualFold(rawBind, "localhost") {
			ip = net.IPv4(127, 0, 0, 1)
		} else {
			ip = net.ParseIP(rawBind)
		}
		if ip == nil {
			return m.Status(ctx), protocol.NewApiError(protocol.BizCodeRefused, fmt.Sprintf("invalid bind address %q", rawBind))
		}
	} else {
		lanIP, tsIP := detectInterfaceIPs()
		if tsIP != "" {
			ip = net.ParseIP(tsIP)
		} else if allowLAN && lanIP != "" {
			ip = net.ParseIP(lanIP)
		} else {
			ip = net.IPv4(127, 0, 0, 1)
		}
	}

	if !env.VarFlag("VIBEVALLEY_REMOTE_ALLOW_ALL") && !IsAllowedRemoteIP(ip, allowLAN) {
		return m.Status(ctx), protocol.NewApiError(protocol.BizCodeRefused, "address must be loopback or Tailscale (set allowLan or VIBEVALLEY_REMOTE_ALLOW_LAN=1 for plaintext LAN)")
	}

	var port uint16
	if req.Port != nil {
		port = *req.Port
	} else if stored.Port != 0 {
		port = stored.Port
	} else {
		port = defaultRemotePort
	}

	targetAddr := net.JoinHostPort(ip.String(), fmt.Sprintf("%d", port))

	m.mu.Lock()
	srv := m.server
	ports := m.ports
	oldLn := m.listener
	signingKey := slices.Clone(m.signingKey)
	if srv == nil {
		m.mu.Unlock()
		return m.Status(ctx), protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable")
	}
	if ports.RemoteAuth == nil {
		ports.RemoteAuth = m
	}

	// If rebinding the exact same non-zero port, stop the old listener first to avoid EADDRINUSE.
	var droppedOld *Listener
	if oldLn != nil {
		if tcpAddr, ok := oldLn.Addr().(*net.TCPAddr); ok && port != 0 && uint16(tcpAddr.Port) == port {
			m.listener = nil
			droppedOld = oldLn
		}
	}
	m.mu.Unlock()

	if droppedOld != nil {
		_ = droppedOld.Shutdown(ctx)
	}

	nextLn, err := ServeRemote(srv, ports, targetAddr, allowLAN)
	if err != nil {
		return m.Status(ctx), protocol.NewApiError(protocol.BizCodeRefused, fmt.Sprintf("failed to bind %s: %v", targetAddr, err))
	}

	var actualIP string
	var actualPort uint16
	if tcpAddr, ok := nextLn.Addr().(*net.TCPAddr); ok {
		actualIP = tcpAddr.IP.String()
		actualPort = uint16(tcpAddr.Port)
	}

	if saveErr := m.store.SaveConfig(ctx, RemoteConfig{
		Enabled:    true,
		BindAddr:   actualIP,
		Port:       actualPort,
		AllowLAN:   allowLAN,
		SigningKey: signingKey,
	}); saveErr != nil {
		_ = nextLn.Shutdown(ctx)
		return m.Status(ctx), protocol.NewApiError(protocol.BizCodeInternalError, saveErr.Error())
	}

	m.mu.Lock()
	prev := m.listener
	m.listener = nextLn
	m.enabled = true
	m.mu.Unlock()

	if prev != nil && prev != droppedOld {
		_ = prev.Shutdown(ctx)
	}

	return m.Status(ctx), nil
}

// Disable stops the remote listener, clears active pairing codes, and persists Enabled=false.
func (m *RemoteManager) Disable(ctx context.Context, caller CallerContext) (protocol.RemoteStatus, *protocol.ApiError) {
	if err := AuthorizeAPI(caller, GatewayAction{Kind: ActionManageRemote}); err != nil {
		return m.Status(ctx), err
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	old := m.listener
	m.listener = nil
	m.enabled = false
	m.pairCodes = nil
	signingKey := slices.Clone(m.signingKey)
	m.mu.Unlock()

	if old != nil {
		_ = old.Shutdown(ctx)
	}

	stored, _ := m.store.GetConfig(ctx)
	port := stored.Port
	if port == 0 {
		port = defaultRemotePort
	}
	if err := m.store.SaveConfig(ctx, RemoteConfig{
		Enabled:    false,
		BindAddr:   stored.BindAddr,
		Port:       port,
		AllowLAN:   stored.AllowLAN,
		SigningKey: signingKey,
	}); err != nil {
		return m.Status(ctx), protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}

	return m.Status(ctx), nil
}

// SignMedia mints a short-lived (5-minute TTL) HMAC-SHA256 signed URL for one of the 5 signable media routes.
func (m *RemoteManager) SignMedia(_ context.Context, caller CallerContext, req protocol.RemoteMediaSignRequest) (protocol.RemoteMediaSignResult, *protocol.ApiError) {
	normPath := strings.TrimRight(strings.TrimSpace(req.Path), "/")
	if !isSignableMediaPath(normPath) {
		return protocol.RemoteMediaSignResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "path is not a signable media or attachment route")
	}
	if err := AuthorizeAPI(caller, GatewayAction{Kind: ActionSignMedia}); err != nil {
		return protocol.RemoteMediaSignResult{}, err
	}

	expiresAt := m.clock.NowMS() + mediaURLTTLMS
	m.mu.Lock()
	key := slices.Clone(m.signingKey)
	m.mu.Unlock()

	sig := hmacSHA256Hex(key, fmt.Sprintf("%s\n%d", normPath, expiresAt))
	return protocol.RemoteMediaSignResult{
		Url:       fmt.Sprintf("%s?exp=%d&sig=%s", normPath, expiresAt, sig),
		ExpiresAt: expiresAt,
	}, nil
}

// Whoami returns identity and server metadata for the caller.
func (m *RemoteManager) Whoami(ctx context.Context, caller CallerContext) (protocol.RemoteWhoami, *protocol.ApiError) {
	var device *protocol.RemoteDeviceSummary
	if caller.Principal.Kind == PrincipalRemoteDevice && caller.Principal.DeviceID != "" {
		records, err := m.store.ListDevices(ctx)
		if err != nil {
			return protocol.RemoteWhoami{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		for _, rec := range records {
			if rec.ID == caller.Principal.DeviceID {
				summary := rec.toSummary()
				device = &summary
				break
			}
		}
	}
	fp := protocol.ContractFingerprint()
	return protocol.RemoteWhoami{
		Device:       device,
		Caller:       string(caller.Caller),
		ServerName:   serverHostName(),
		Version:      m.version,
		Channel:      "local",
		ContractHash: &fp,
	}, nil
}

// AuthenticateDevice verifies a vv_dev_ bearer token against the remote store.
func (m *RemoteManager) AuthenticateDevice(ctx context.Context, token string) (RemoteDeviceIdentity, bool) {
	m.mu.Lock()
	enabled := m.enabled
	m.mu.Unlock()
	if !enabled {
		return RemoteDeviceIdentity{}, false
	}
	if !strings.HasPrefix(token, DeviceTokenPrefix) || len(token) <= len(DeviceTokenPrefix) {
		return RemoteDeviceIdentity{}, false
	}
	hash := core.SHA256Hex([]byte(token))
	rec, found, err := m.store.FindByTokenHash(ctx, hash)
	if err != nil || !found {
		return RemoteDeviceIdentity{}, false
	}
	now := m.clock.NowMS()
	if rec.RevokedAtMS > 0 || rec.isExpired(now) {
		return RemoteDeviceIdentity{}, false
	}
	if _, ok := ParseRemoteScope(rec.Scope); !ok {
		return RemoteDeviceIdentity{}, false
	}

	shouldTouch := false
	m.mu.Lock()
	if last, seen := m.lastUsedAt[rec.ID]; !seen || now-last >= lastUsedThrottleMS {
		m.lastUsedAt[rec.ID] = now
		shouldTouch = true
	}
	m.mu.Unlock()
	if shouldTouch {
		_ = m.store.UpdateLastUsed(ctx, rec.ID, now)
	}

	return RemoteDeviceIdentity{
		DeviceID: rec.ID,
		Scope:    rec.Scope,
		Name:     rec.Name,
	}, true
}

// VerifyMediaSignature verifies an HMAC-SHA256 signed media path and expiration timestamp.
func (m *RemoteManager) VerifyMediaSignature(path string, expMS int64, sig string) bool {
	normPath := strings.TrimRight(strings.TrimSpace(path), "/")
	if !isSignableMediaPath(normPath) {
		return false
	}
	now := m.clock.NowMS()
	if now > expMS || expMS > now+mediaURLTTLMS+mediaURLMaxSkewMS {
		return false
	}
	m.mu.Lock()
	key := slices.Clone(m.signingKey)
	m.mu.Unlock()
	expected := hmacSHA256Hex(key, fmt.Sprintf("%s\n%d", normPath, expMS))
	return core.ConstantTimeEqual([]byte(sig), []byte(expected))
}

// Close stops any active remote HTTP listener without mutating persisted config.
func (m *RemoteManager) Close(ctx context.Context) error {
	m.mu.Lock()
	ln := m.listener
	m.listener = nil
	m.mu.Unlock()
	if ln != nil {
		return ln.Shutdown(ctx)
	}
	return nil
}

func hmacSHA256Hex(key []byte, message string) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func isValidPathSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\ `) {
		return false
	}
	for i := 0; i < len(seg); i++ {
		if seg[i] < 0x20 || seg[i] == 0x7f {
			return false
		}
	}
	return true
}

// isSignableMediaPath returns true only for the 5 binary media/attachment HTTP routes
// that support short-lived HMAC-SHA256 signed URLs.
func isSignableMediaPath(path string) bool {
	if strings.ContainsAny(path, "?#") {
		return false
	}
	norm := strings.TrimRight(path, "/")
	rest, ok := strings.CutPrefix(norm, "/api/v1/")
	if !ok {
		return false
	}
	parts := strings.Split(rest, "/")
	switch len(parts) {
	case 2:
		return parts[0] == "attachment" && isValidPathSegment(parts[1])
	case 3:
		return parts[0] == "note" && isValidPathSegment(parts[1]) && (parts[2] == "cover" || parts[2] == "export.html")
	case 4:
		if parts[0] != "media" || !isValidPathSegment(parts[2]) {
			return false
		}
		return (parts[1] == "input" && parts[3] == "content") || (parts[1] == "speech" && parts[3] == "stream")
	default:
		return false
	}
}

func serverHostName() string {
	if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
		return strings.TrimSpace(h)
	}
	return "VibeValley"
}

func detectInterfaceIPs() (lanIP, tailscaleIP string) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", ""
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		v4 := ipNet.IP.To4()
		if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsUnspecified() {
			continue
		}
		if tailscaleIP == "" && v4[0] == 100 && (v4[1]&0xc0) == 64 {
			tailscaleIP = v4.String()
			continue
		}
		if lanIP == "" && v4.IsPrivate() {
			lanIP = v4.String()
		}
	}
	return lanIP, tailscaleIP
}
