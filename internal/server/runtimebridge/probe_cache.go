package runtimebridge

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"strings"

	agentprofile "vibevalley.dev/vibevalley/internal/agent/profile"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	probeCacheKVNamespace = "runtimebridge"
	probeCacheKVKey       = "probe_cache_v1"
	probeCacheTTLMS       = 15 * 60 * 1000
)

type persistedRuntimeProbe struct {
	BinaryPath      string                 `json:"binaryPath"`
	ModTimeUnixNano int64                  `json:"modTimeUnixNano"`
	SizeBytes       int64                  `json:"sizeBytes"`
	Via             protocol.Via           `json:"via"`
	Version         *string                `json:"version,omitempty"`
	Models          []protocol.ModelEntry  `json:"models,omitempty"`
	Usage           *protocol.AccountUsage `json:"usage,omitempty"`
	CapturedAtMS    int64                  `json:"capturedAtMs"`
}

func (b *Bridge) loadPersistedProbeCache(ctx context.Context) {
	if b == nil || b.Store == nil || b.Store.KV == nil {
		return
	}
	raw, ok, err := b.Store.KV.Get(ctx, probeCacheKVNamespace, probeCacheKVKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return
	}
	var cached map[string]persistedRuntimeProbe
	if json.Unmarshal([]byte(raw), &cached) != nil || len(cached) == 0 {
		return
	}
	b.probeMu.Lock()
	if b.diskProbeCache == nil {
		b.diskProbeCache = make(map[string]persistedRuntimeProbe, len(cached))
	}
	for id, entry := range cached {
		b.diskProbeCache[id] = entry
		if len(entry.Models) > 0 {
			b.modelsCache[id] = append([]protocol.ModelEntry(nil), entry.Models...)
		}
	}
	b.probeMu.Unlock()
}

func (b *Bridge) tryCachedRuntimeProbe(norm string, settings protocol.RuntimeSettings) (protocol.RuntimeInfo, bool) {
	if b == nil {
		return protocol.RuntimeInfo{}, false
	}
	b.probeMu.RLock()
	entry, ok := b.diskProbeCache[norm]
	b.probeMu.RUnlock()
	if !ok || entry.BinaryPath == "" {
		return protocol.RuntimeInfo{}, false
	}
	if want := strings.TrimSpace(settings.BinPath); want != "" && want != entry.BinaryPath {
		return protocol.RuntimeInfo{}, false
	}
	now := b.clock.Now().UnixMilli()
	if entry.CapturedAtMS <= 0 || now-entry.CapturedAtMS > probeCacheTTLMS {
		return protocol.RuntimeInfo{}, false
	}
	st, err := os.Stat(entry.BinaryPath)
	if err != nil || st.IsDir() || st.ModTime().UnixNano() != entry.ModTimeUnixNano || st.Size() != entry.SizeBytes {
		return protocol.RuntimeInfo{}, false
	}

	inst := protocol.NewInstallationAvailable(protocol.InstallationAvailable{
		Via:     entry.Via,
		Command: entry.BinaryPath,
		Version: entry.Version,
	})
	var modelsPtr *[]protocol.ModelEntry
	if len(entry.Models) > 0 {
		cp := append([]protocol.ModelEntry(nil), entry.Models...)
		modelsPtr = &cp
	}
	var usagePtr *protocol.AccountUsage
	if entry.Usage != nil {
		u := *entry.Usage
		usagePtr = &u
	}
	localID := protocol.LocalMachineId
	info := protocol.RuntimeInfo{
		Id:           norm,
		MachineId:    &localID,
		Preset:       agentprofile.PresetOf(norm, b.locale),
		Support:      agentprofile.SupportOf(norm, b.locale),
		Installation: inst,
		Models:       modelsPtr,
		Usage:        usagePtr,
		Settings:     settings,
		CheckedAt:    entry.CapturedAtMS,
	}
	info.Quota = agentprofile.QuotaOf(info.Usage)
	info.Stop = agentprofile.MoneyStop(&info, b.locale)
	return info, true
}

func (b *Bridge) savePersistedRuntimeProbe(ctx context.Context, norm string, info protocol.RuntimeInfo) {
	if b == nil || b.Store == nil || b.Store.KV == nil {
		return
	}
	if info.Installation.Status != protocol.InstallationStatusAvailable || info.Installation.Available == nil {
		return
	}
	binPath := strings.TrimSpace(info.Installation.Available.Command)
	if binPath == "" {
		return
	}
	st, err := os.Stat(binPath)
	if err != nil || st.IsDir() {
		return
	}

	entry := persistedRuntimeProbe{
		BinaryPath:      binPath,
		ModTimeUnixNano: st.ModTime().UnixNano(),
		SizeBytes:       st.Size(),
		Via:             info.Installation.Available.Via,
		Version:         info.Installation.Available.Version,
		CapturedAtMS:    info.CheckedAt,
	}
	if info.Models != nil && len(*info.Models) > 0 {
		entry.Models = append([]protocol.ModelEntry(nil), (*info.Models)...)
	}
	if info.Usage != nil {
		u := *info.Usage
		entry.Usage = &u
	}

	b.probeMu.Lock()
	if b.diskProbeCache == nil {
		b.diskProbeCache = make(map[string]persistedRuntimeProbe)
	}
	b.diskProbeCache[norm] = entry
	snapshot := make(map[string]persistedRuntimeProbe, len(b.diskProbeCache))
	maps.Copy(snapshot, b.diskProbeCache)
	b.probeMu.Unlock()

	raw, err := json.Marshal(snapshot)
	if err != nil {
		return
	}
	_ = b.Store.KV.Put(ctx, probeCacheKVNamespace, probeCacheKVKey, string(raw), b.clock.Now().UnixMilli())
}
