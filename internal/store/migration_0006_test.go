package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestMigration0006UpgradesBotMailboxChannelAndFTS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade0006.db")

	raw, err := db.OpenConfig(ctx, db.DatabaseConfig{Backend: db.BackendSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("OpenConfig: %v", err)
	}
	migs := sqlitedb.Migrations()
	if _, err := db.RunMigrations(ctx, raw, store.MigrationsTable, migs[:5], 1700000000); err != nil {
		_ = raw.Close()
		t.Fatalf("run 0001..0005: %v", err)
	}
	seed := `
		INSERT INTO domain_kv (namespace, key, value_json, updated_at) VALUES
			('agent_profile', 'coder', '{"id":"coder","name":"Coder","runtime":"codex","model":"gpt-5","persona":"ship clean code","skills":["go"],"enabled":true}', 1000),
			('agent_profile', 'orchestrator', '{"id":"orchestrator","name":"Ghost","runtime":"vivian","enabled":true}', 1001),
			('channel', 'machines', '{"ch_dev":"remote-mac"}', 1002);

		INSERT INTO channel (id, "type", is_default, created_at, name) VALUES
			('ch_dev', 'channel', 0, 100, 'dev');
		INSERT INTO channel_policy (channel_id, visibility, created_by, created_at, updated_at) VALUES
			('ch_dev', 'private', 'user:self', 100, 100);
		INSERT INTO channel_participant (channel_id, participant_id, kind, name, agent_id, joined_at) VALUES
			('', 'agent:coder', 'agent', 'Coder', 'coder', 100),
			('ch_dev', 'agent:coder', 'agent', 'Coder', 'coder', 100),
			('ch_dev', 'agent:reviewer', 'agent', 'Reviewer', 'reviewer', 200);
		INSERT INTO channel_message (id, channel_id, number, sender_id, sender_kind, sender_name, sender_agent, kind, body, created_at, revision) VALUES
			('msg_1', 'ch_dev', 1, 'agent:coder', 'agent', 'Coder', 'coder', 'chat', 'quantum mailbox migration', 100, 1);
		INSERT INTO channel_mention (message_id, target_id) VALUES ('msg_1', 'user:self');
		INSERT INTO memory (id, agent, kind, scope, title, body, author, importance, created_at, updated_at) VALUES
			('mem_1', 'coder', 'note', 'agent', 'WAL', 'always split write and read pools', 'agent', 2, 100, 100);
		INSERT INTO session (id, controller, role, name, profile, runtime, brief, policy, bindings, hired_at, runs, phase, owner_type, owner_id) VALUES
			('sess_1', 'user', 'orchestrator', 'proj', 'coder', 'codex', '', '{"kind":"sandboxDir"}', '[]', 100, 0, '{"_tag":"resting"}', 'workspace', 'project:proj_1');
		INSERT INTO outbox_item (id, topic, payload_json, status, attempts, available_at, created_at) VALUES
			(1, 'media.announcement', '{"text":"hi"}', 'pending', 0, 100, 100);
		INSERT INTO connector_outbox (seq, connector, message_id, body, state, created_at, available_at) VALUES
			(1, 'weixin', 'm1', 'hello wx', 'pending', 100, 100);
	`
	if err := raw.ExecScript(ctx, seed); err != nil {
		_ = raw.Close()
		t.Fatalf("seed pre-0006 data: %v", err)
	}
	_ = raw.Close()

	svc, err := store.OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenStoreAt (runs 0006): %v", err)
	}
	defer func() { _ = svc.Close() }()

	// Bot migrated, ghost orchestrator skipped, KV cleared.
	bots, err := svc.Bot.List(ctx)
	if err != nil || len(bots) != 1 || bots[0].ID != "coder" || bots[0].Prompt != "ship clean code" {
		t.Fatalf("unexpected bots after 0006: %+v err=%v", bots, err)
	}
	if _, ok, _ := svc.KV.Get(ctx, "agent_profile", "coder"); ok {
		t.Fatalf("expected agent_profile KV cleared")
	}

	// Channel visibility & machine_id absorbed.
	ch, err := svc.Channel.GetChannel(ctx, "ch_dev")
	if err != nil || ch == nil || ch.Visibility != protocol.ChannelVisibilityPrivate || ch.MachineID == nil || *ch.MachineID != "remote-mac" {
		t.Fatalf("unexpected channel after 0006: %+v err=%v", ch, err)
	}

	// Directory row removed, first active bot gets auto, second gets mention.
	parts, err := svc.Channel.Participants(ctx)
	if err != nil || len(parts) != 2 {
		t.Fatalf("expected 2 real room participants, got %+v err=%v", parts, err)
	}
	polByID := make(map[string]protocol.ChannelReplyPolicy)
	for _, p := range parts {
		if p.ChannelID == "" || p.Kind != protocol.ActorKindBot {
			t.Fatalf("unexpected participant: %+v", p)
		}
		polByID[p.ID] = p.ReplyPolicy
	}
	if polByID["agent:coder"] != protocol.ChannelReplyPolicyAuto || polByID["agent:reviewer"] != protocol.ChannelReplyPolicyMention {
		t.Fatalf("unexpected reply policies: %+v", polByID)
	}

	// FTS5 intact on rebuilt channel_message and memory, with 'agent' -> 'bot'.
	hits, err := svc.Channel.SearchMessages(ctx, store.SearchParams{Text: "quantum", Before: 9999, N: 10})
	if err != nil || len(hits) != 1 || hits[0].Row.SenderKind != protocol.ActorKindBot {
		t.Fatalf("channel FTS search after 0006: %+v err=%v", hits, err)
	}
	memHits, err := svc.Memory.Search(ctx, "coder", "split write", 10)
	if err != nil || len(memHits) != 1 || memHits[0].Author != protocol.ActorKindBot {
		t.Fatalf("memory FTS search after 0006: %+v err=%v", memHits, err)
	}

	// Session owner_type collapsed to project and role='worker'.
	sess, err := svc.Session.Get(ctx, "sess_1")
	if err != nil || sess == nil || sess.Role == nil || *sess.Role != protocol.AgentRoleWorker {
		t.Fatalf("unexpected session after 0006: %+v err=%v", sess, err)
	}
	if sess.Subject == nil || sess.Subject.Kind != protocol.SessionSubjectKindProject || sess.Subject.Id != "proj_1" {
		t.Fatalf("unexpected session subject after 0006: %+v", sess.Subject)
	}

	// Unified outbox contains both migrated rows.
	outbox, err := svc.Outbox.List(ctx)
	if err != nil || len(outbox) != 2 {
		t.Fatalf("expected 2 migrated outbox rows, got %+v err=%v", outbox, err)
	}
}
