package storesql_test

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/storesql"
)

func TestKVServiceCRUDAndPersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	svc, err := storesql.OpenService(ctx, dir)
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}

	// Missing key returns ("", false, nil).
	val, ok, err := svc.KV.Get(ctx, "game", "state")
	if err != nil || ok || val != "" {
		t.Fatalf("Get missing = (%q, %v, %v), want (\"\", false, nil)", val, ok, err)
	}

	// Put and Get.
	if err := svc.KV.Put(ctx, "game", "state", `{"coins":42}`, 1000); err != nil {
		t.Fatalf("Put game/state: %v", err)
	}
	val, ok, err = svc.KV.Get(ctx, "game", "state")
	if err != nil || !ok || val != `{"coins":42}` {
		t.Fatalf("Get game/state = (%q, %v, %v)", val, ok, err)
	}

	// Upsert overwrites existing value.
	if err := svc.KV.Put(ctx, "game", "state", `{"coins":99}`, 2000); err != nil {
		t.Fatalf("Put overwrite: %v", err)
	}
	val, ok, err = svc.KV.Get(ctx, "game", "state")
	if err != nil || !ok || val != `{"coins":99}` {
		t.Fatalf("Get after overwrite = (%q, %v, %v)", val, ok, err)
	}

	// Multiple keys and namespace isolation.
	if err := svc.KV.Put(ctx, "game", "season", `"spring"`, 2001); err != nil {
		t.Fatalf("Put game/season: %v", err)
	}
	if err := svc.KV.Put(ctx, "repos", "r1", `{"id":"r1"}`, 2002); err != nil {
		t.Fatalf("Put repos/r1: %v", err)
	}

	gameMap, err := svc.KV.ListNamespace(ctx, "game")
	if err != nil {
		t.Fatalf("ListNamespace(game): %v", err)
	}
	if len(gameMap) != 2 || gameMap["state"] != `{"coins":99}` || gameMap["season"] != `"spring"` {
		t.Fatalf("ListNamespace(game) = %#v", gameMap)
	}

	reposMap, err := svc.KV.ListNamespace(ctx, "repos")
	if err != nil {
		t.Fatalf("ListNamespace(repos): %v", err)
	}
	if len(reposMap) != 1 || reposMap["r1"] != `{"id":"r1"}` {
		t.Fatalf("ListNamespace(repos) = %#v", reposMap)
	}

	emptyMap, err := svc.KV.ListNamespace(ctx, "nonexistent")
	if err != nil {
		t.Fatalf("ListNamespace(nonexistent): %v", err)
	}
	if len(emptyMap) != 0 {
		t.Fatalf("ListNamespace(nonexistent) = %#v, want empty", emptyMap)
	}

	// Delete removes target key and is idempotent on missing keys.
	if err := svc.KV.Delete(ctx, "game", "season"); err != nil {
		t.Fatalf("Delete game/season: %v", err)
	}
	if err := svc.KV.Delete(ctx, "game", "season"); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
	if _, ok, err := svc.KV.Get(ctx, "game", "season"); err != nil || ok {
		t.Fatalf("Get deleted = (ok=%v, err=%v), want (false, nil)", ok, err)
	}

	// Reopen database and verify persistence.
	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := storesql.OpenService(ctx, dir)
	if err != nil {
		t.Fatalf("reopen OpenService: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	val, ok, err = reopened.KV.Get(ctx, "game", "state")
	if err != nil || !ok || val != `{"coins":99}` {
		t.Fatalf("reopen Get game/state = (%q, %v, %v)", val, ok, err)
	}
	val, ok, err = reopened.KV.Get(ctx, "repos", "r1")
	if err != nil || !ok || val != `{"id":"r1"}` {
		t.Fatalf("reopen Get repos/r1 = (%q, %v, %v)", val, ok, err)
	}
}
