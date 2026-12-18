package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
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

const (
	pairCodeAlphabet           = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	pairCodeLen                = 6
	pairCodeTTLMS              = int64(5 * 60 * 1000)
	expiredCodeRetentionMS     = int64(30 * 60 * 1000)
	maxActivePairCodes         = 8
	maxRetainedExpired         = 16
	rateLimitWindowMS          = int64(60 * 1000)
	maxFailedPairAttempts      = 10
	deviceTokenTTLMS           = int64(90 * 24 * 60 * 60 * 1000)
	maxDeviceNameRunes         = 128
	maxTrackedPairRateLimitIPs = 1024
)

// RemoteDeviceRecord is the persisted storage record for a paired remote device.
type RemoteDeviceRecord struct {
	ID           string
	Name         string
	Platform     protocol.RemotePlatform
	Scope        string
	TokenHash    string
	CreatedAtMS  int64
	LastUsedAtMS int64
	ExpiresAtMS  int64
	RevokedAtMS  int64
}

func (r RemoteDeviceRecord) toSummary() protocol.RemoteDeviceSummary {
	s := protocol.RemoteDeviceSummary{
		Id:        r.ID,
		Name:      r.Name,
		Platform:  r.Platform,
		Scope:     r.Scope,
		CreatedAt: r.CreatedAtMS,
	}
	if r.LastUsedAtMS > 0 {
		s.LastSeenAt = new(r.LastUsedAtMS)
	}
	if r.ExpiresAtMS > 0 {
		s.ExpiresAt = new(r.ExpiresAtMS)
	}
	if r.RevokedAtMS > 0 {
		s.RevokedAt = new(r.RevokedAtMS)
	}
	return s
}

func (r RemoteDeviceRecord) isExpired(nowMS int64) bool {
	exp := r.ExpiresAtMS
	if exp <= 0 {
		exp = r.CreatedAtMS + deviceTokenTTLMS
	}
	return nowMS >= exp
}

// RemoteStore is the persistence port used by RemoteManager.
type RemoteStore interface {
	GetConfig(ctx context.Context) (RemoteConfig, error)
	SaveConfig(ctx context.Context, cfg RemoteConfig) error
	ListDevices(ctx context.Context) ([]RemoteDeviceRecord, error)
	UpsertDevice(ctx context.Context, rec RemoteDeviceRecord) error
	FindByTokenHash(ctx context.Context, tokenHash string) (RemoteDeviceRecord, bool, error)
	RevokeDevice(ctx context.Context, id string, revokedAtMS int64) (bool, error)
	UpdateLastUsed(ctx context.Context, id string, lastUsedAtMS int64) error
}

// MemoryRemoteStore is a thread-safe in-memory RemoteStore implementation.
type MemoryRemoteStore struct {
	mu      sync.RWMutex
	cfg     RemoteConfig
	devices map[string]RemoteDeviceRecord
}

// NewMemoryRemoteStore returns an initialized MemoryRemoteStore.
func NewMemoryRemoteStore() *MemoryRemoteStore {
	return &MemoryRemoteStore{
		devices: make(map[string]RemoteDeviceRecord),
	}
}

func (m *MemoryRemoteStore) GetConfig(_ context.Context) (RemoteConfig, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := m.cfg
	cp.SigningKey = slices.Clone(m.cfg.SigningKey)
	return cp, nil
}

func (m *MemoryRemoteStore) SaveConfig(_ context.Context, cfg RemoteConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := cfg
	cp.SigningKey = slices.Clone(cfg.SigningKey)
	m.cfg = cp
	return nil
}

func (m *MemoryRemoteStore) ListDevices(_ context.Context) ([]RemoteDeviceRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]RemoteDeviceRecord, 0, len(m.devices))
	for _, rec := range m.devices {
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b RemoteDeviceRecord) int {
		if a.CreatedAtMS != b.CreatedAtMS {
			if a.CreatedAtMS > b.CreatedAtMS {
				return -1
			}
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
	return out, nil
}

func (m *MemoryRemoteStore) UpsertDevice(_ context.Context, rec RemoteDeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.devices == nil {
		m.devices = make(map[string]RemoteDeviceRecord)
	}
	m.devices[rec.ID] = rec
	return nil
}

func (m *MemoryRemoteStore) FindByTokenHash(_ context.Context, tokenHash string) (RemoteDeviceRecord, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, rec := range m.devices {
		if rec.TokenHash == tokenHash {
			return rec, true, nil
		}
	}
	return RemoteDeviceRecord{}, false, nil
}

func (m *MemoryRemoteStore) RevokeDevice(_ context.Context, id string, revokedAtMS int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.devices[id]
	if !ok {
		return false, nil
	}
	if rec.RevokedAtMS == 0 {
		rec.RevokedAtMS = revokedAtMS
		m.devices[id] = rec
	}
	return true, nil
}

func (m *MemoryRemoteStore) UpdateLastUsed(_ context.Context, id string, lastUsedAtMS int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.devices[id]
	if !ok {
		return nil
	}
	rec.LastUsedAtMS = lastUsedAtMS
	m.devices[id] = rec
	return nil
}

type pairCodeEntry struct {
	code        string
	expiresAtMS int64
	boundScope  *RemoteScope
}

type remoteIPContextKey struct{}

// WithRemoteIP attaches the normalized peer IP address to ctx for per-IP pairing rate limiting.
func WithRemoteIP(ctx context.Context, ip string) context.Context {
	norm := normalizeRemoteIP(ip)
	if norm == "" {
		return ctx
	}
	return context.WithValue(ctx, remoteIPContextKey{}, norm)
}

func remoteIPFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if ip, ok := ctx.Value(remoteIPContextKey{}).(string); ok {
		return ip
	}
	return ""
}

func remoteIPFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	return normalizeRemoteIP(r.RemoteAddr)
}

func normalizeRemoteIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	if ip := net.ParseIP(s); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
		return ip.String()
	}
	return s
}

// CreatePairCode mints a single-use 6-character pairing code (5-minute TTL, max 8 active).
func (m *RemoteManager) CreatePairCode(_ context.Context, caller CallerContext) (protocol.RemotePairCode, *protocol.ApiError) {
	if err := AuthorizeAPI(caller, GatewayAction{Kind: ActionManageRemote}); err != nil {
		return protocol.RemotePairCode{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.enabled || m.listener == nil {
		return protocol.RemotePairCode{}, protocol.NewApiError(protocol.BizCodeRefused, "remote access is disabled")
	}

	now := m.clock.NowMS()
	m.prunePairCodesLocked(now)

	// Enforce max 8 active codes by evicting oldest active code when full.
	for m.activePairCodeCountLocked(now) >= maxActivePairCodes {
		idx := -1
		for i, entry := range m.pairCodes {
			if entry.expiresAtMS > now {
				idx = i
				break
			}
		}
		if idx < 0 {
			break
		}
		m.pairCodes = slices.Delete(m.pairCodes, idx, idx+1)
	}

	code := m.uniquePairCodeLocked()
	expiresAt := now + pairCodeTTLMS
	m.pairCodes = append(m.pairCodes, pairCodeEntry{
		code:        code,
		expiresAtMS: expiresAt,
	})

	baseURL := m.listener.URL()
	pairURL := fmt.Sprintf("vibevalley://pair?url=%s&code=%s", url.QueryEscape(baseURL), url.QueryEscape(code))
	defaultScope := string(RemoteScopeClient)
	return protocol.RemotePairCode{
		Code:      code,
		PairUrl:   pairURL,
		Url:       baseURL,
		ExpiresAt: expiresAt,
		Scope:     &defaultScope,
	}, nil
}

// ExchangePairCode redeems a single-use pairing code (rate-limited 10 failures / 60s)
// and issues a paired device bearer token (`vv_dev_`, 90-day TTL).
func (m *RemoteManager) ExchangePairCode(ctx context.Context, caller CallerContext, req protocol.RemotePairExchangeRequest) (protocol.RemotePairExchangeResult, *protocol.ApiError) {
	var requestedScope *RemoteScope
	if req.Scope != nil && strings.TrimSpace(*req.Scope) != "" {
		raw := strings.TrimSpace(*req.Scope)
		parsed, ok := ParseRemoteScope(raw)
		if !ok {
			return protocol.RemotePairExchangeResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, fmt.Sprintf("unsupported remote scope %q", raw))
		}
		requestedScope = &parsed
	}

	now := m.clock.NowMS()
	peerIP := remoteIPFromContext(ctx)

	m.mu.Lock()
	if !m.enabled {
		m.mu.Unlock()
		return protocol.RemotePairExchangeResult{}, protocol.NewApiError(protocol.BizCodeRefused, "remote access is disabled")
	}
	boundScope, redeemErr := m.redeemPairCodeLocked(now, peerIP, caller, requestedScope, req.Code)
	m.mu.Unlock()

	if redeemErr != nil {
		return protocol.RemotePairExchangeResult{}, redeemErr
	}

	effectiveScope := RemoteScopeForPlatform(req.Platform)
	if boundScope != nil {
		effectiveScope = *boundScope
	} else if requestedScope != nil {
		effectiveScope = *requestedScope
	}

	name := strings.TrimSpace(req.DeviceName)
	if name == "" {
		name = "Remote Device"
	} else if runes := []rune(name); len(runes) > maxDeviceNameRunes {
		name = string(runes[:maxDeviceNameRunes])
	}

	token, err := generatePrefixedToken(DeviceTokenPrefix)
	if err != nil {
		return protocol.RemotePairExchangeResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	tokenHash := core.SHA256Hex([]byte(token))

	rec := RemoteDeviceRecord{
		ID:          "dev_" + strings.ReplaceAll(core.NewID(), "-", ""),
		Name:        name,
		Platform:    req.Platform,
		Scope:       string(effectiveScope),
		TokenHash:   tokenHash,
		CreatedAtMS: now,
		ExpiresAtMS: now + deviceTokenTTLMS,
	}
	if err := m.store.UpsertDevice(ctx, rec); err != nil {
		return protocol.RemotePairExchangeResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}

	return protocol.RemotePairExchangeResult{
		Device:     rec.toSummary(),
		Token:      token,
		ServerName: serverHostName(),
		Version:    m.version,
	}, nil
}

// RevokeDevice permanently revokes a paired device by ID.
func (m *RemoteManager) RevokeDevice(ctx context.Context, caller CallerContext, req protocol.RemoteDeviceRevokeRequest) *protocol.ApiError {
	if err := AuthorizeAPI(caller, GatewayAction{Kind: ActionManageRemote}); err != nil {
		return err
	}
	id := strings.TrimSpace(req.Id)
	if id == "" {
		return protocol.NewApiError(protocol.BizCodeNotFound, "device not found")
	}
	ok, err := m.store.RevokeDevice(ctx, id, m.clock.NowMS())
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return protocol.NewApiError(protocol.BizCodeNotFound, "device not found")
	}
	m.mu.Lock()
	delete(m.lastUsedAt, id)
	m.mu.Unlock()
	return nil
}

// RotateDeviceToken replaces the calling paired remote device's bearer token and extends its 90-day TTL.
func (m *RemoteManager) RotateDeviceToken(ctx context.Context, caller CallerContext) (protocol.RemoteDeviceRotateResult, *protocol.ApiError) {
	if err := AuthorizeAPI(caller, GatewayAction{Kind: ActionRotateDeviceToken}); err != nil {
		return protocol.RemoteDeviceRotateResult{}, err
	}
	deviceID := strings.TrimSpace(caller.Principal.DeviceID)
	if deviceID == "" {
		return protocol.RemoteDeviceRotateResult{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "unauthorized")
	}

	records, err := m.store.ListDevices(ctx)
	if err != nil {
		return protocol.RemoteDeviceRotateResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	var target *RemoteDeviceRecord
	for i := range records {
		if records[i].ID == deviceID {
			target = &records[i]
			break
		}
	}
	if target == nil || target.RevokedAtMS > 0 {
		return protocol.RemoteDeviceRotateResult{}, protocol.NewApiError(protocol.BizCodeUnauthorized, "device revoked or not found")
	}

	now := m.clock.NowMS()
	newToken, tokErr := generatePrefixedToken(DeviceTokenPrefix)
	if tokErr != nil {
		return protocol.RemoteDeviceRotateResult{}, protocol.NewApiError(protocol.BizCodeInternalError, tokErr.Error())
	}
	target.TokenHash = core.SHA256Hex([]byte(newToken))
	target.ExpiresAtMS = now + deviceTokenTTLMS
	target.LastUsedAtMS = now

	if err := m.store.UpsertDevice(ctx, *target); err != nil {
		return protocol.RemoteDeviceRotateResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.RemoteDeviceRotateResult{
		Device: target.toSummary(),
		Token:  newToken,
	}, nil
}

func (m *RemoteManager) prunePairCodesLocked(now int64) {
	kept := m.pairCodes[:0]
	expiredCount := 0
	for _, entry := range m.pairCodes {
		if entry.expiresAtMS > now {
			kept = append(kept, entry)
		} else if now-entry.expiresAtMS <= expiredCodeRetentionMS {
			expiredCount++
			kept = append(kept, entry)
		}
	}
	// Trim oldest expired codes if over retention cap.
	if expiredCount > maxRetainedExpired {
		toDrop := expiredCount - maxRetainedExpired
		trimmed := kept[:0]
		for _, entry := range kept {
			if entry.expiresAtMS <= now && toDrop > 0 {
				toDrop--
				continue
			}
			trimmed = append(trimmed, entry)
		}
		kept = trimmed
	}
	m.pairCodes = kept
}

func (m *RemoteManager) activePairCodeCountLocked(now int64) int {
	n := 0
	for _, entry := range m.pairCodes {
		if entry.expiresAtMS > now {
			n++
		}
	}
	return n
}

func (m *RemoteManager) uniquePairCodeLocked() string {
	for {
		cand := generatePairCode()
		exists := false
		for _, entry := range m.pairCodes {
			if entry.code == cand {
				exists = true
				break
			}
		}
		if !exists {
			return cand
		}
	}
}

func (m *RemoteManager) recordFailedPairAttemptLocked(peerKey string, now int64) {
	if m.failedAttempts == nil {
		m.failedAttempts = make(map[string][]int64)
	}
	if _, exists := m.failedAttempts[peerKey]; !exists && len(m.failedAttempts) >= maxTrackedPairRateLimitIPs {
		cutoff := now - rateLimitWindowMS
		for k, list := range m.failedAttempts {
			kept := list[:0]
			for _, ts := range list {
				if ts > cutoff {
					kept = append(kept, ts)
				}
			}
			if len(kept) == 0 {
				delete(m.failedAttempts, k)
			} else {
				m.failedAttempts[k] = kept
			}
		}
		if len(m.failedAttempts) >= maxTrackedPairRateLimitIPs {
			for k := range m.failedAttempts {
				delete(m.failedAttempts, k)
				break
			}
		}
	}
	m.failedAttempts[peerKey] = append(m.failedAttempts[peerKey], now)
}

func (m *RemoteManager) redeemPairCodeLocked(now int64, peerIP string, caller CallerContext, requestedScope *RemoteScope, rawCode string) (*RemoteScope, *protocol.ApiError) {
	peerKey := peerIP
	if peerKey == "" {
		peerKey = "local"
	}

	// Prune old failed attempt timestamps outside sliding 60s window for this peer IP.
	cutoff := now - rateLimitWindowMS
	if existing := m.failedAttempts[peerKey]; len(existing) > 0 {
		kept := existing[:0]
		for _, ts := range existing {
			if ts > cutoff {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(m.failedAttempts, peerKey)
		} else {
			m.failedAttempts[peerKey] = kept
		}
	}

	if len(m.failedAttempts[peerKey]) >= maxFailedPairAttempts {
		return nil, protocol.NewApiError(protocol.BizCodeRefused, "too many failed pairing attempts; try again later")
	}

	m.prunePairCodesLocked(now)
	normalized := []byte(strings.ToUpper(strings.TrimSpace(rawCode)))
	matchIdx := -1
	for i, entry := range m.pairCodes {
		if core.ConstantTimeEqual([]byte(entry.code), normalized) {
			matchIdx = i
		}
	}
	if matchIdx >= 0 {
		entry := m.pairCodes[matchIdx]
		if entry.expiresAtMS <= now {
			m.recordFailedPairAttemptLocked(peerKey, now)
			return nil, protocol.NewApiError(protocol.BizCodeAuthRefused, "pairing code has expired")
		}
		// Authorize caller/scope BEFORE burning the single-use pairing code.
		if err := AuthorizeAPI(caller, GatewayAction{
			Kind:      ActionPairDevice,
			Bound:     entry.boundScope,
			Requested: requestedScope,
		}); err != nil {
			return nil, err
		}
		// Single-use: remove upon authorized redemption.
		m.pairCodes = slices.Delete(m.pairCodes, matchIdx, matchIdx+1)
		return entry.boundScope, nil
	}

	m.recordFailedPairAttemptLocked(peerKey, now)
	return nil, protocol.NewApiError(protocol.BizCodeAuthRefused, "invalid pairing code")
}

func generatePairCode() string {
	var raw [pairCodeLen]byte
	_, _ = rand.Read(raw[:])
	var out [pairCodeLen]byte
	for i := range pairCodeLen {
		out[i] = pairCodeAlphabet[raw[i]&0x1f]
	}
	return string(out[:])
}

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

// UserID returns the authenticated human user ID (defaults to "self" for solo local owner / paired devices).
func (c CallerContext) UserID() string {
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
	case "server.health.get", "auth.status", "auth.bootstrap", "auth.login", "auth.register":
		return true
	default:
		return false
	}
}

func isAdminOnlyOp(op string) bool {
	switch op {
	case "user.create", "user.update", "user.invite.create", "user.invite.list", "user.invite.revoke",
		"setting.update", "remote.enable", "remote.disable", "remote.pair.create", "remote.device.revoke",
		"repo.create", "repo.mount", "repo.unmount",
		"runtime.setting.update", "runtime.mcp.install", "runtime.mcp.uninstall",
		"runtime.mcp.server.save", "runtime.mcp.server.toggle", "runtime.mcp.server.remove":
		return true
	}
	if strings.HasPrefix(op, "connector.") && !strings.HasSuffix(op, ".status") && !strings.HasSuffix(op, ".list") && !strings.HasSuffix(op, ".get") {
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
