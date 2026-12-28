package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/store"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestMigration0016UpgradesLegacyOrchestratorAndVibevalleyToVivian(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade0016.db")

	raw, err := db.OpenConfig(ctx, db.DatabaseConfig{Backend: db.BackendSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("OpenConfig: %v", err)
	}
	if _, err := db.RunMigrations(ctx, raw, store.MigrationsTable, sqlitedb.Migrations()[:2], 1700000000); err != nil {
		_ = raw.Close()
		t.Fatalf("run 0001..0002: %v", err)
	}
	seedPre0016 := `
		INSERT INTO domain_kv (namespace, key, value_json, updated_at) VALUES
			('agent_profile', '0-18', '{"id":"0-18","code":"0-18","name":"全能主助手","role":"orchestrator","mode":"managed","personaMode":"append","duty":"理解目标、拆解任务、统筹派活并汇总验收结果","runtime":"vibevalley","enabled":true,"look":{"build":"biped","head":"rounded"}}', 1000),
			('agent_profile', 'claude-dev', '{"id":"claude-dev","code":"W-01","name":"Claude Code","role":"worker","mode":"managed","personaMode":"append","duty":"coding","runtime":"claude","enabled":true,"look":{"build":"biped","head":"rounded"}}', 1001);
	`
	if err := raw.ExecScript(ctx, seedPre0016); err != nil {
		_ = raw.Close()
		t.Fatalf("seed pre-0016 state: %v", err)
	}
	_ = raw.Close()

	svc, err := store.OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenStoreAt after 0003..0006: %v", err)
	}
	defer func() { _ = svc.Close() }()

	got, err := svc.Bot.Get(ctx, "0-18")
	if err != nil || got == nil {
		t.Fatalf("bot.Get(0-18): %+v err=%v", got, err)
	}
	if got.Name != "Vivian" || got.Runtime != "vivian" {
		t.Fatalf("unexpected upgraded 0-18: %+v", got)
	}

	other, err := svc.Bot.Get(ctx, "claude-dev")
	if err != nil || other == nil {
		t.Fatalf("bot.Get(claude-dev): %+v err=%v", other, err)
	}
	if other.Name != "Claude Code" || other.Runtime != "claude" {
		t.Fatalf("untouched bot drifted: %+v", other)
	}
}
