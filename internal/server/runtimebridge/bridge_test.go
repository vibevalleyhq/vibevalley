package runtimebridge

import (
	"context"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	agentruntime "vibevalley.dev/vibevalley/pkg/agent/runtime"
)

func TestOpenBridgeSchemaScriptedTurnProbeAndRecall(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	storeSvc, err := store.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("store.OpenService: %v", err)
	}
	defer func() { _ = storeSvc.Close() }()

	bridge, err := OpenBridge(ctx, Options{
		Home:          home,
		Store:         storeSvc,
		ServerVersion: "0.2.0-test",
		FakeMode:      true,
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	// VerifySchema must report zero drift after durable.SqlStorage attaches to server.db.
	if err := store.VerifySchema(ctx, storeSvc.Pool(), storeSvc.Path()); err != nil {
		t.Fatalf("VerifySchema after OpenBridge: %v", err)
	}

	// ProbeRuntimes must return registered runtimes including scripted & vibevalley.
	probed := bridge.ProbeRuntimes(ctx)
	if len(probed) == 0 {
		t.Fatal("expected non-empty ProbeRuntimes output")
	}
	foundScripted := false
	foundVivian := false
	for _, info := range probed {
		switch info.Id {
		case "scripted":
			foundScripted = true
			if info.Installation.Status != protocol.InstallationStatusAvailable {
				t.Fatalf("expected scripted runtime available, got %+v", info.Installation)
			}
		case agentruntime.ID:
			foundVivian = true
		}
	}
	if !foundScripted || !foundVivian {
		t.Fatalf("expected scripted=%v and %s=%v in ProbeRuntimes", foundScripted, agentruntime.ID, foundVivian)
	}

	// Execute a scripted turn and verify it returns output and persists an entry in durable_entry.
	reply, err := bridge.RunDurableSessionTurn(ctx, "sess-1", "scripted", home, "hello pure go bridge")
	if err != nil {
		t.Fatalf("RunDurableSessionTurn: %v", err)
	}
	if !strings.Contains(reply, "hello pure go bridge") {
		t.Fatalf("unexpected scripted reply: %q", reply)
	}

	var entries []durable.Entry
	if err := bridge.DurableStore.Read(ctx, func(r *durable.Read) error {
		var rErr error
		entries, rErr = r.Entries("bridge:sess-1", 0)
		return rErr
	}); err != nil {
		t.Fatalf("DurableStore.Read: %v", err)
	}
	if len(entries) != 1 || entries[0].Kind != "session_turn" {
		t.Fatalf("expected 1 persisted durable session_turn entry, got %+v", entries)
	}

	// RecallMemories must rank both Chinese (GSE segmentation) and ASCII matches cleanly.
	memories := []protocol.Memory{
		{
			Id:     "m-zh-sql",
			Agent:  "backend",
			Kind:   protocol.MemoryKindNote,
			Text:   "数据库迁移必须使用纯 Go 的 SQLite WAL 双池架构",
			Author: protocol.ActorKindAgent,
			At:     1000,
		},
		{
			Id:     "m-en-ws",
			Agent:  "backend",
			Kind:   protocol.MemoryKindNote,
			Text:   "MachineBus WebSocket requires RemoteScopeMachine bearer token",
			Author: protocol.ActorKindAgent,
			At:     1000,
		},
		{
			Id:     "m-unrelated",
			Agent:  "backend",
			Kind:   protocol.MemoryKindNote,
			Text:   "pixel farm rain particle shader tint",
			Author: protocol.ActorKindAgent,
			At:     1000,
		},
	}

	zhHits := bridge.RecallMemories(memories, "数据库迁移 SQLite 架构", 2)
	if len(zhHits) == 0 || zhHits[0].Id != "m-zh-sql" {
		t.Fatalf("expected m-zh-sql top recall hit for Chinese query, got %+v", zhHits)
	}

	enHits := bridge.RecallMemories(memories, "WebSocket RemoteScopeMachine token", 2)
	if len(enHits) == 0 || enHits[0].Id != "m-en-ws" {
		t.Fatalf("expected m-en-ws top recall hit for ASCII query, got %+v", enHits)
	}
}
