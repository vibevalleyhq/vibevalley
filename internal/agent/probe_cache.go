package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	probeCacheKVNamespace = "runtimebridge"
	probeCacheKVKey       = "probe_cache_v1"
	probeCacheTTLMS       = 24 * 60 * 60 * 1000
)

type persistedRuntimeProbe struct {
	BinaryPath      string                 `json:"binaryPath"`
	ModTimeUnixNano int64                  `json:"modTimeUnixNano"`
	SizeBytes       int64                  `json:"sizeBytes"`
	AuxFingerprint  string                 `json:"auxFingerprint,omitempty"`
	Via             protocol.Via           `json:"via"`
	Version         *string                `json:"version,omitempty"`
	Models          []protocol.ModelEntry  `json:"models,omitempty"`
	Usage           *protocol.AccountUsage `json:"usage,omitempty"`
	CapturedAtMS    int64                  `json:"capturedAtMs"`
	CredentialGen   uint64                 `json:"-"`
}

type cachedRuntimeProbe struct {
	info          protocol.RuntimeInfo
	binPath       string
	credentialGen uint64
}

// BumpCredentialGen advances the in-process credential generation and clears all cached
// probe/model entries so any provider/API-key change takes effect immediately.
func (b *Bridge) BumpCredentialGen() uint64 {
	if b == nil {
		return 0
	}
	next := b.credentialGen.Add(1)
	b.probeMu.Lock()
	clear(b.liveProbes)
	clear(b.diskProbeCache)
	clear(b.modelsCache)
	b.probeMu.Unlock()
	return next
}

// SetCachedProbe records an in-memory probe snapshot in Bridge's single probe cache.
func (b *Bridge) SetCachedProbe(id string, info protocol.RuntimeInfo) {
	if b == nil {
		return
	}
	norm := b.NormalizeRuntimeID(id)
	b.probeMu.Lock()
	if b.liveProbes == nil {
		b.liveProbes = make(map[string]cachedRuntimeProbe)
	}
	b.liveProbes[norm] = cachedRuntimeProbe{
		info:          info,
		binPath:       strings.TrimSpace(info.Settings.BinPath),
		credentialGen: b.credentialGen.Load(),
	}
	b.probeMu.Unlock()
}

// InvalidateRuntimeProbe evicts a single runtime from both in-memory and disk probe caches.
func (b *Bridge) InvalidateRuntimeProbe(id string) {
	if b == nil {
		return
	}
	norm := b.NormalizeRuntimeID(id)
	b.probeMu.Lock()
	delete(b.liveProbes, norm)
	delete(b.diskProbeCache, norm)
	delete(b.modelsCache, norm)
	b.probeMu.Unlock()
}

// CachedRuntimeInfo returns the latest cached RuntimeInfo for id from Bridge's unified probe cache.
func (b *Bridge) CachedRuntimeInfo(id string, settings protocol.RuntimeSettings) (protocol.RuntimeInfo, bool) {
	if b == nil {
		return protocol.RuntimeInfo{}, false
	}
	norm := b.NormalizeRuntimeID(id)
	curGen := b.credentialGen.Load()
	wantBin := strings.TrimSpace(settings.BinPath)

	b.probeMu.RLock()
	live, hasLive := b.liveProbes[norm]
	b.probeMu.RUnlock()
	if hasLive && live.credentialGen == curGen && (wantBin == "" || live.binPath == "" || live.binPath == wantBin) {
		info := live.info
		info.Settings = settings
		info.Stop = MoneyStop(&info, b.locale)
		return info, true
	}
	return b.tryCachedRuntimeProbe(norm, settings)
}

func runtimeProbeAuxFingerprint(norm string) string {
	switch norm {
	case "codex":
		codexHome := strings.TrimSpace(os.Getenv("CODEX_HOME"))
		if codexHome == "" {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				codexHome = filepath.Join(home, ".codex")
			}
		}
		if codexHome == "" {
			return ""
		}
		return statFilesFingerprint(
			filepath.Join(codexHome, "config.toml"),
			filepath.Join(codexHome, "models_cache.json"),
		)
	case "dsh":
		dshHome := strings.TrimSpace(os.Getenv("DSH_HOME"))
		if dshHome == "" {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				dshHome = filepath.Join(home, ".dsh")
			}
		}
		if dshHome == "" {
			return ""
		}
		return statFilesFingerprint(
			filepath.Join(dshHome, ".credentials.yaml"),
			filepath.Join(dshHome, "cordis.yml"),
		)
	default:
		return ""
	}
}

func statFilesFingerprint(paths ...string) string {
	var b strings.Builder
	for i, p := range paths {
		if i > 0 {
			b.WriteByte('|')
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			b.WriteString("missing")
			continue
		}
		fmt.Fprintf(&b, "%d:%d", st.ModTime().UnixNano(), st.Size())
	}
	return b.String()
}

func isPersistedProbeFresh(norm string, entry persistedRuntimeProbe, wantBinPath string, nowMS int64) bool {
	if entry.BinaryPath == "" {
		return false
	}
	if wantBinPath != "" && wantBinPath != entry.BinaryPath {
		return false
	}
	if entry.CapturedAtMS <= 0 || nowMS-entry.CapturedAtMS > probeCacheTTLMS {
		return false
	}
	st, err := os.Stat(entry.BinaryPath)
	if err != nil || st.IsDir() || st.ModTime().UnixNano() != entry.ModTimeUnixNano || st.Size() != entry.SizeBytes {
		return false
	}
	if aux := runtimeProbeAuxFingerprint(norm); aux != entry.AuxFingerprint {
		return false
	}
	return true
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
	now := b.clock.Now().UnixMilli()
	b.probeMu.Lock()
	if b.diskProbeCache == nil {
		b.diskProbeCache = make(map[string]persistedRuntimeProbe, len(cached))
	}
	for id, entry := range cached {
		if !isPersistedProbeFresh(id, entry, "", now) {
			delete(b.diskProbeCache, id)
			delete(b.modelsCache, id)
			continue
		}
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
	if !ok {
		return protocol.RuntimeInfo{}, false
	}
	now := b.clock.Now().UnixMilli()
	curGen := b.credentialGen.Load()
	if entry.CredentialGen != curGen || !isPersistedProbeFresh(norm, entry, strings.TrimSpace(settings.BinPath), now) {
		b.probeMu.Lock()
		delete(b.liveProbes, norm)
		delete(b.diskProbeCache, norm)
		delete(b.modelsCache, norm)
		b.probeMu.Unlock()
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
		Preset:       PresetOf(norm, b.locale),
		Support:      SupportOf(norm, b.locale),
		Installation: inst,
		Models:       modelsPtr,
		Usage:        usagePtr,
		Settings:     settings,
		CheckedAt:    entry.CapturedAtMS,
	}
	info.Quota = QuotaOf(info.Usage)
	info.Stop = MoneyStop(&info, b.locale)
	return info, true
}

func (b *Bridge) savePersistedRuntimeProbe(ctx context.Context, norm string, info protocol.RuntimeInfo) {
	if b == nil || b.Store == nil || b.Store.KV == nil {
		return
	}
	if info.Installation.Status != protocol.InstallationStatusAvailable || info.Installation.Available == nil {
		b.probeMu.Lock()
		_, hadDisk := b.diskProbeCache[norm]
		delete(b.diskProbeCache, norm)
		delete(b.modelsCache, norm)
		var snapshot map[string]persistedRuntimeProbe
		if hadDisk {
			snapshot = make(map[string]persistedRuntimeProbe, len(b.diskProbeCache))
			maps.Copy(snapshot, b.diskProbeCache)
		}
		b.probeMu.Unlock()
		if hadDisk {
			if raw, err := json.Marshal(snapshot); err == nil {
				_ = b.Store.KV.Put(ctx, probeCacheKVNamespace, probeCacheKVKey, string(raw), b.clock.Now().UnixMilli())
			}
		}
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
		AuxFingerprint:  runtimeProbeAuxFingerprint(norm),
		Via:             info.Installation.Available.Via,
		Version:         info.Installation.Available.Version,
		CapturedAtMS:    info.CheckedAt,
		CredentialGen:   b.credentialGen.Load(),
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
