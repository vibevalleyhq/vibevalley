package domains

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/storesql"
	"vibevalley.dev/vibevalley/kit/core"
)

// SQLRemoteStore adapts storesql.RemoteService (real `remote_device` table)
// plus atomic remote config JSON under <home>/records/remote.json to gateway.RemoteStore.
type SQLRemoteStore struct {
	mu      sync.Mutex
	sql     *storesql.RemoteService
	cfgPath string
	cfg     gateway.RemoteConfig
}

// NewSQLRemoteStore creates a gateway.RemoteStore backed by storesql.RemoteService.
func NewSQLRemoteStore(sqlRemote *storesql.RemoteService, home string) *SQLRemoteStore {
	s := &SQLRemoteStore{
		sql:     sqlRemote,
		cfgPath: filepath.Join(env.RecordsPath(home), "remote.json"),
	}
	if raw, err := os.ReadFile(s.cfgPath); err == nil {
		_ = json.Unmarshal(raw, &s.cfg)
	}
	return s
}

func (s *SQLRemoteStore) GetConfig(_ context.Context) (gateway.RemoteConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.cfg
	if len(s.cfg.SigningKey) > 0 {
		cp.SigningKey = append([]byte(nil), s.cfg.SigningKey...)
	}
	return cp, nil
}

func (s *SQLRemoteStore) SaveConfig(_ context.Context, cfg gateway.RemoteConfig) error {
	s.mu.Lock()
	s.cfg = cfg
	_ = os.MkdirAll(filepath.Dir(s.cfgPath), 0o700)
	err := core.WriteJSONAtomic(s.cfgPath, cfg, true)
	s.mu.Unlock()
	return err
}

func summaryToRecord(d protocol.RemoteDeviceSummary) gateway.RemoteDeviceRecord {
	var lastUsed, expires, revoked int64
	if d.LastSeenAt != nil {
		lastUsed = *d.LastSeenAt
	}
	if d.ExpiresAt != nil {
		expires = *d.ExpiresAt
	}
	if d.RevokedAt != nil {
		revoked = *d.RevokedAt
	}
	return gateway.RemoteDeviceRecord{
		ID:           d.Id,
		Name:         d.Name,
		Platform:     d.Platform,
		Scope:        d.Scope,
		CreatedAtMS:  d.CreatedAt,
		LastUsedAtMS: lastUsed,
		ExpiresAtMS:  expires,
		RevokedAtMS:  revoked,
	}
}

func recordToSummary(r gateway.RemoteDeviceRecord) protocol.RemoteDeviceSummary {
	var lastSeen, expires, revoked *int64
	if r.LastUsedAtMS > 0 {
		v := r.LastUsedAtMS
		lastSeen = &v
	}
	if r.ExpiresAtMS > 0 {
		v := r.ExpiresAtMS
		expires = &v
	}
	if r.RevokedAtMS > 0 {
		v := r.RevokedAtMS
		revoked = &v
	}
	return protocol.RemoteDeviceSummary{
		Id:         r.ID,
		Name:       r.Name,
		Platform:   r.Platform,
		Scope:      r.Scope,
		CreatedAt:  r.CreatedAtMS,
		LastSeenAt: lastSeen,
		ExpiresAt:  expires,
		RevokedAt:  revoked,
	}
}

func (s *SQLRemoteStore) ListDevices(ctx context.Context) ([]gateway.RemoteDeviceRecord, error) {
	items, err := s.sql.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]gateway.RemoteDeviceRecord, 0, len(items))
	for _, it := range items {
		out = append(out, summaryToRecord(it))
	}
	return out, nil
}

func (s *SQLRemoteStore) UpsertDevice(ctx context.Context, rec gateway.RemoteDeviceRecord) error {
	existing, err := s.sql.FindDeviceByID(ctx, rec.ID)
	if err == nil && existing != nil {
		_, err = s.sql.RotateDeviceToken(ctx, rec.ID, rec.TokenHash, rec.ExpiresAtMS, rec.LastUsedAtMS)
		return err
	}
	return s.sql.InsertDevice(ctx, recordToSummary(rec), rec.TokenHash)
}

func (s *SQLRemoteStore) FindByTokenHash(ctx context.Context, tokenHash string) (gateway.RemoteDeviceRecord, bool, error) {
	d, err := s.sql.FindDeviceByTokenHash(ctx, tokenHash)
	if err != nil {
		return gateway.RemoteDeviceRecord{}, false, err
	}
	if d == nil {
		return gateway.RemoteDeviceRecord{}, false, nil
	}
	rec := summaryToRecord(*d)
	rec.TokenHash = tokenHash
	return rec, true, nil
}

func (s *SQLRemoteStore) RevokeDevice(ctx context.Context, id string, revokedAtMS int64) (bool, error) {
	return s.sql.RevokeDevice(ctx, id, revokedAtMS)
}

func (s *SQLRemoteStore) UpdateLastUsed(ctx context.Context, id string, lastUsedAtMS int64) error {
	return s.sql.TouchDeviceLastSeen(ctx, id, lastUsedAtMS)
}
