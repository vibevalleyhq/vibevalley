package store_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestMigration0016UpgradesLegacyOrchestratorAndVibevalleyToVivian(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade0016.db")

	initSvc, err := store.OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("initial OpenServiceAt: %v", err)
	}
	_ = initSvc.Close()

	raw, err := db.OpenConfig(ctx, db.DatabaseConfig{Backend: db.BackendSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("OpenConfig: %v", err)
	}
	seedPre0016 := `
		DELETE FROM seaql_server_migrations WHERE version = 'm20261219_000001_vivian_agent_profile';
		INSERT INTO domain_kv (namespace, key, value_json, updated_at) VALUES
			('agent_profile', '0-18', '{"id":"0-18","code":"0-18","name":"全能主助手","role":"orchestrator","mode":"managed","personaMode":"append","duty":"理解目标、拆解任务、统筹派活并汇总验收结果","runtime":"vibevalley","enabled":true,"look":{"build":"biped","head":"rounded"}}', 1000),
			('agent_profile', 'claude-dev', '{"id":"claude-dev","code":"W-01","name":"Claude Code","role":"worker","mode":"managed","personaMode":"append","duty":"coding","runtime":"claude","enabled":true,"look":{"build":"biped","head":"rounded"}}', 1001);
	`
	if err := raw.ExecScript(ctx, seedPre0016); err != nil {
		_ = raw.Close()
		t.Fatalf("seed pre-0016 state: %v", err)
	}
	_ = raw.Close()

	svc, err := store.OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenServiceAt after 0016: %v", err)
	}
	defer func() { _ = svc.Close() }()

	val, ok, err := svc.KV.Get(ctx, "agent_profile", "0-18")
	if err != nil || !ok {
		t.Fatalf("kv get 0-18: ok=%v err=%v", ok, err)
	}
	var got protocol.Agent
	if err := json.Unmarshal([]byte(val), &got); err != nil {
		t.Fatalf("unmarshal 0-18: %v", err)
	}
	if got.Name != "Vivian" || got.Runtime != "vivian" || got.Role != protocol.AgentRoleWorker {
		t.Fatalf("unexpected upgraded 0-18: name=%q runtime=%q role=%q", got.Name, got.Runtime, got.Role)
	}

	otherVal, ok, err := svc.KV.Get(ctx, "agent_profile", "claude-dev")
	if err != nil || !ok {
		t.Fatalf("kv get claude-dev: ok=%v err=%v", ok, err)
	}
	var other protocol.Agent
	if err := json.Unmarshal([]byte(otherVal), &other); err != nil {
		t.Fatalf("unmarshal claude-dev: %v", err)
	}
	if other.Name != "Claude Code" || other.Runtime != "claude" {
		t.Fatalf("untouched agent drifted: %+v", other)
	}
}
