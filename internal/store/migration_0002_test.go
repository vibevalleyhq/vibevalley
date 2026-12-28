package store_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/internal/store"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestMigration0015UpgradesChannelBindingsRemovesGhostOrchestratorAndDropsTable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade0015.db")

	raw, err := db.OpenConfig(ctx, db.DatabaseConfig{Backend: db.BackendSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("OpenConfig: %v", err)
	}
	if _, err := db.RunMigrations(ctx, raw, store.MigrationsTable, sqlitedb.Migrations()[:1], 1700000000); err != nil {
		_ = raw.Close()
		t.Fatalf("run 0001_init: %v", err)
	}
	seedPre0015 := `
		INSERT INTO domain_kv (namespace, key, value_json, updated_at) VALUES
			('agent_profile', 'fullstack', '{"id":"fullstack","name":"全栈工程师","enabled":true,"runtime":"claude"}', 1000),
			('agent_profile', 'architect', '{"id":"architect","name":"系统架构师","enabled":true,"runtime":"codex"}', 1001),
			('agent_profile', 'disabled_bot', '{"id":"disabled_bot","name":"停用助手","enabled":false,"runtime":"claude"}', 1002);

		INSERT INTO channel (id, "type", is_default, created_at, name) VALUES
			('general', 'channel', 1, 100, 'general'),
			('ch_proj', 'channel', 0, 200, 'proj'),
			('dm_fullstack', 'direct', 0, 300, NULL),
			('dm_orchestrator', 'direct', 0, 400, NULL),
			('01a2013b-18d6-73dd-ac9e-1c9e8b195f3d', 'direct', 0, 500, NULL);

		INSERT INTO channel_participant (channel_id, participant_id, kind, name, agent_id, joined_at) VALUES
			('', 'orchestrator', 'agent', '全能主助手', NULL, 100),
			('general', 'orchestrator', 'agent', '全能主助手', NULL, 100),
			('01a2013b-18d6-73dd-ac9e-1c9e8b195f3d', 'orchestrator', 'agent', '全能主助手', NULL, 500),
			('01a2013b-18d6-73dd-ac9e-1c9e8b195f3d', 'user:self', 'user', '用户', NULL, 500);

		INSERT INTO channel_agent_binding (channel_id, agent_id, resident_session_id, updated_at) VALUES
			('ch_proj', 'architect', 'sess-old', 1500),
			('general', 'orchestrator', 'sess-orch', 1500);
	`
	if err := raw.ExecScript(ctx, seedPre0015); err != nil {
		_ = raw.Close()
		t.Fatalf("seed pre-0015 data: %v", err)
	}
	_ = raw.Close()

	svc, err := store.OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenStoreAt (runs 0002..0006): %v", err)
	}
	defer func() { _ = svc.Close() }()

	chs, err := svc.Channel.AllChannels(ctx)
	if err != nil {
		t.Fatalf("AllChannels: %v", err)
	}
	var ids []string
	for _, ch := range chs {
		ids = append(ids, ch.ID)
	}
	for _, want := range []string{"general", "ch_proj", "dm_fullstack"} {
		if !slices.Contains(ids, want) {
			t.Fatalf("expected channel %q retained, got %v", want, ids)
		}
	}
	for _, gone := range []string{"dm_orchestrator", "01a2013b-18d6-73dd-ac9e-1c9e8b195f3d"} {
		if slices.Contains(ids, gone) {
			t.Fatalf("expected phantom orchestrator DM %q deleted, got %v", gone, ids)
		}
	}

	parts, err := svc.Channel.Participants(ctx)
	if err != nil {
		t.Fatalf("Participants: %v", err)
	}
	byChannel := make(map[string][]string)
	for _, pt := range parts {
		if pt.ChannelID == "" {
			t.Fatalf("unexpected directory row after 0006: %+v", pt)
		}
		if pt.ID == "orchestrator" || pt.ID == "agent:orchestrator" {
			t.Fatalf("unexpected leftover orchestrator participant: %+v", pt)
		}
		if pt.LeftAt == nil {
			byChannel[pt.ChannelID] = append(byChannel[pt.ChannelID], pt.ID)
		}
	}
	if !slices.Contains(byChannel["ch_proj"], "agent:architect") {
		t.Fatalf("expected ch_proj bound architect upgraded into channel_participant, got %v", byChannel["ch_proj"])
	}
	if !slices.Contains(byChannel["dm_fullstack"], "agent:fullstack") || !slices.Contains(byChannel["dm_fullstack"], "user:self") {
		t.Fatalf("expected dm_fullstack participants backfilled, got %v", byChannel["dm_fullstack"])
	}
	if !slices.Contains(byChannel["general"], "agent:fullstack") || !slices.Contains(byChannel["general"], "agent:architect") {
		t.Fatalf("expected enabled agents seeded into #general, got %v", byChannel["general"])
	}
	if slices.Contains(byChannel["general"], "agent:disabled_bot") {
		t.Fatalf("did not expect disabled agent seeded into #general, got %v", byChannel["general"])
	}
}
