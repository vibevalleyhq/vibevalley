package runtimebridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

func TestRuntimeProbeCacheHitAndMtimeInvalidation(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	cfgPath := filepath.Join(codexHome, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("model = \"gpt-6-luna\"\n"), 0o644); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	b, err := OpenBridge(ctx, Options{
		Home:     home,
		FakeMode: true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = b.Close(ctx) }()

	binPath := filepath.Join(t.TempDir(), "fake-cli")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho 1.0.0\n"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	models := []protocol.ModelEntry{{Id: "fast-model", Name: "Fast Model"}}
	now := b.clock.Now().UnixMilli()
	ver := "1.0.0"
	info := protocol.RuntimeInfo{
		Id: "codex",
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     protocol.ViaExecutable,
			Command: binPath,
			Version: &ver,
		}),
		Models:    &models,
		CheckedAt: now,
	}
	b.savePersistedRuntimeProbe(ctx, "codex", info)

	// Re-open bridge on the same home to verify cold-boot hydration from domain_kv.
	b2, err := OpenBridge(ctx, Options{
		Home:     home,
		FakeMode: true,
	})
	if err != nil {
		t.Fatalf("OpenBridge 2: %v", err)
	}
	defer func() { _ = b2.Close(ctx) }()

	got, hit := b2.tryCachedRuntimeProbe("codex", protocol.RuntimeSettings{})
	if !hit {
		t.Fatal("expected cold-boot cache hit from domain_kv")
	}
	if got.Installation.Available == nil || got.Installation.Available.Version == nil || *got.Installation.Available.Version != "1.0.0" {
		t.Fatalf("unexpected cached installation: %+v", got.Installation)
	}
	if got.Models == nil || len(*got.Models) != 1 || (*got.Models)[0].Id != "fast-model" {
		t.Fatalf("unexpected cached models: %+v", got.Models)
	}

	// Mutating CODEX_HOME/config.toml must invalidate both diskProbeCache and modelsCache.
	if err := os.WriteFile(cfgPath, []byte("model = \"gpt-6.3-astra\"\n"), 0o644); err != nil {
		t.Fatalf("update config.toml: %v", err)
	}
	if _, hitCfg := b2.tryCachedRuntimeProbe("codex", protocol.RuntimeSettings{}); hitCfg {
		t.Fatal("expected CODEX_HOME/config.toml change to invalidate runtime probe cache")
	}
	b2.probeMu.RLock()
	_, hasStaleModels := b2.modelsCache["codex"]
	b2.probeMu.RUnlock()
	if hasStaleModels {
		t.Fatal("expected stale modelsCache[codex] to be evicted on cache miss")
	}

	// Re-save with updated config.toml, then mutate binary mtime and verify cold-boot skips stale modelsCache.
	b2.savePersistedRuntimeProbe(ctx, "codex", info)
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(binPath, future, future); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	if _, hitAfter := b2.tryCachedRuntimeProbe("codex", protocol.RuntimeSettings{}); hitAfter {
		t.Fatal("expected mtime change to invalidate persisted runtime probe cache")
	}

	b3, err := OpenBridge(ctx, Options{
		Home:     home,
		FakeMode: true,
	})
	if err != nil {
		t.Fatalf("OpenBridge 3: %v", err)
	}
	defer func() { _ = b3.Close(ctx) }()
	b3.probeMu.RLock()
	_, hydratedStaleModels := b3.modelsCache["codex"]
	b3.probeMu.RUnlock()
	if hydratedStaleModels {
		t.Fatal("expected cold-boot loadPersistedProbeCache NOT to hydrate stale modelsCache after binary upgrade")
	}
}

func TestSavePersistedProbeEvictsOnUnavailableAndReadOnlyMapsToPlan(t *testing.T) {
	if got := toOARPermissionMode(protocol.SessionPermissionModeReadOnly); got != oarcore.PermissionPlan {
		t.Fatalf("toOARPermissionMode(read_only) = %q, want %q", got, oarcore.PermissionPlan)
	}

	ctx := context.Background()
	home := t.TempDir()
	b, err := OpenBridge(ctx, Options{Home: home, FakeMode: true})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = b.Close(ctx) }()

	binPath := filepath.Join(t.TempDir(), "fake-cli")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\necho 1.0.0\n"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	models := []protocol.ModelEntry{{Id: "m1", Name: "M1"}}
	b.savePersistedRuntimeProbe(ctx, "claude", protocol.RuntimeInfo{
		Id: "claude",
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     protocol.ViaExecutable,
			Command: binPath,
		}),
		Models:    &models,
		CheckedAt: b.clock.Now().UnixMilli(),
	})
	if _, hit := b.tryCachedRuntimeProbe("claude", protocol.RuntimeSettings{}); !hit {
		t.Fatal("expected initial probe cache hit")
	}

	// Bumping credential generation must immediately invalidate cached probes.
	b.BumpCredentialGen()
	if _, hit := b.tryCachedRuntimeProbe("claude", protocol.RuntimeSettings{}); hit {
		t.Fatal("expected BumpCredentialGen to invalidate cached runtime probe")
	}

	// Re-save under the new credential generation, then verify unavailable probe evicts disk cache.
	b.savePersistedRuntimeProbe(ctx, "claude", protocol.RuntimeInfo{
		Id: "claude",
		Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
			Via:     protocol.ViaExecutable,
			Command: binPath,
		}),
		Models:    &models,
		CheckedAt: b.clock.Now().UnixMilli(),
	})
	if _, hit := b.tryCachedRuntimeProbe("claude", protocol.RuntimeSettings{}); !hit {
		t.Fatal("expected probe cache hit after re-saving under bumped credential generation")
	}

	// Saving an unavailable/not-found probe must evict both in-memory and persisted cache entries.
	b.savePersistedRuntimeProbe(ctx, "claude", protocol.RuntimeInfo{
		Id:           "claude",
		Installation: protocol.NewInstallationNotFound(),
		CheckedAt:    b.clock.Now().UnixMilli(),
	})
	if _, hit := b.tryCachedRuntimeProbe("claude", protocol.RuntimeSettings{}); hit {
		t.Fatal("expected unavailable probe to evict in-memory diskProbeCache")
	}

	b2, err := OpenBridge(ctx, Options{Home: home, FakeMode: true})
	if err != nil {
		t.Fatalf("OpenBridge 2: %v", err)
	}
	defer func() { _ = b2.Close(ctx) }()
	if _, hit := b2.tryCachedRuntimeProbe("claude", protocol.RuntimeSettings{}); hit {
		t.Fatal("expected unavailable probe eviction to persist to domain_kv")
	}
}
