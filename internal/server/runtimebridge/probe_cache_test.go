package runtimebridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestRuntimeProbeCacheHitAndMtimeInvalidation(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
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

	// Mutating binary mtime/size must invalidate the cached entry immediately.
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(binPath, future, future); err != nil {
		t.Fatalf("Chtimes: %v", err)
	}
	if _, hitAfter := b2.tryCachedRuntimeProbe("codex", protocol.RuntimeSettings{}); hitAfter {
		t.Fatal("expected mtime change to invalidate persisted runtime probe cache")
	}
}
