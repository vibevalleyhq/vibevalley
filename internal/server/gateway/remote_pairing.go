package gateway

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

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
		ID:          "dev_" + strings.ReplaceAll(xid.New(), "-", ""),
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
