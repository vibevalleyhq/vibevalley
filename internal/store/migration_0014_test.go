package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/db"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func TestMigration0014UpgradesEntityLinksNoteSeedsToolMetaAndSubagentActivity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade0014.db")

	initSvc, err := store.OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("initial OpenServiceAt: %v", err)
	}
	_ = initSvc.Close()

	raw, err := db.OpenConfig(ctx, db.DatabaseConfig{Backend: db.BackendSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("OpenConfig: %v", err)
	}
	// Simulate a pre-0014 database where entity_link still allowed 'talk'/'repo' rows,
	// note_change still held a pending seq=0 migration markdown seed, and session_event
	// held un-annotated tool/call + string-concatenated subagent hook/notice events.
	seed0013 := `
		DROP TABLE entity_link;
		CREATE TABLE entity_link (
			source_kind TEXT NOT NULL,
			source_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			target_kind TEXT NOT NULL,
			target_id TEXT NOT NULL,
			origin TEXT NOT NULL DEFAULT 'explicit',
			reason TEXT,
			created_by TEXT NOT NULL DEFAULT 'user:self',
			created_at INTEGER NOT NULL,
			PRIMARY KEY (source_kind, source_id, kind, target_kind, target_id)
		);
		CREATE UNIQUE INDEX idx_entity_link_primary_slot ON entity_link (source_kind, source_id, kind)
			WHERE kind IN ('primary_thread', 'primary_project');

		INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
		VALUES
			('talk', 'ch-1', 'link', 'repo', 'proj-1', 'explicit', 'user:self', 1000),
			('channel', 'ch-1', 'link', 'project', 'proj-1', 'explicit', 'user:self', 1001),
			('note', 'n-seed', 'mentions', 'talk', 'ch-2', 'parsed', 'user:self', 1002);

		INSERT INTO note (id, title, note_type, sort_order, in_tree, by_id, by_name, version, seq, human_touched_paths, created_at, updated_at)
		VALUES ('n-seed', 'Architecture Seed', 'doc', 0, 1, 'user:self', 'Self', 1, 0, '[]', 1000, 1000);

		INSERT INTO note_change (note_id, seq, kind, actor, targets, payload, created_at)
		VALUES ('n-seed', 0, 'files', 'migration', '["structure/doc.json"]', '# Seeded Heading

Migrated paragraph body.', 1000);

		INSERT INTO session (id, controller, name, runtime, brief, policy, bindings, hired_at, runs, phase, permission_mode)
		VALUES ('s-0014', 'user', 'Architect', 'antigravity', '', '{"kind":"directCwd","permissionMode":"ask"}', '[]', 1000, 1, '{"_tag":"resting"}', 'ask');

		INSERT INTO session_event (session_id, seq, event_type, payload)
		VALUES
			('s-0014', 1, 'tool/call', '{"seq":1,"revision":2,"time":1000,"type":"tool/call","text":"read_file","tool":"read_file","action":"read_file","input":"{\"Path\":\"internal/store/migrations.go\",\"StartLine\":10,\"EndLine\":42}","output":"Showing lines 10-42 of 460","ok":true}'),
			('s-0014', 2, 'hook/notice', '{"seq":2,"revision":1,"time":1005,"type":"hook/notice","text":"reviewer-1: spawned — Audit SQLite migrations"}'),
			('s-0014', 3, 'hook/notice', '{"seq":3,"revision":1,"time":1010,"type":"hook/notice","text":"pre-tool-hook: allowed","tool":"bash"}');

		DELETE FROM seaql_server_migrations WHERE version = 'm20261216_000002_full_structural_upgrade';
	`
	if err := raw.ExecScript(ctx, seed0013); err != nil {
		t.Fatalf("seed pre-0014 legacy data: %v", err)
	}
	_ = raw.Close()

	svc, err := store.OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenServiceAt (runs 0014): %v", err)
	}
	defer func() { _ = svc.Close() }()

	// 1. Verify entity_link upgraded 'talk' -> 'channel' and 'repo' -> 'project' with PK collision deduplicated.
	linksCh1, err := svc.Link.ListForEntity(ctx, protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindChannel,
		EntityId:   "ch-1",
	})
	if err != nil {
		t.Fatalf("ListForEntity ch-1: %v", err)
	}
	if len(linksCh1.Outgoing) != 1 ||
		linksCh1.Outgoing[0].SourceKind != protocol.EntityKindChannel ||
		linksCh1.Outgoing[0].TargetKind != protocol.EntityKindProject ||
		linksCh1.Outgoing[0].TargetId != "proj-1" {
		t.Fatalf("expected deduplicated canonical channel->project link, got %+v", linksCh1.Outgoing)
	}
	linksNote, err := svc.Link.ListForEntity(ctx, protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindNote,
		EntityId:   "n-seed",
	})
	if err != nil {
		t.Fatalf("ListForEntity n-seed: %v", err)
	}
	if len(linksNote.Outgoing) != 1 ||
		linksNote.Outgoing[0].TargetKind != protocol.EntityKindChannel ||
		linksNote.Outgoing[0].TargetId != "ch-2" {
		t.Fatalf("expected target 'talk' upgraded to 'channel', got %+v", linksNote.Outgoing)
	}

	// 2. Verify pending note_change markdown seed was materialized into note_collab CRDT snapshot and deleted from note_change.
	snapBytes, err := svc.Note.CollabSnapshot(ctx, "n-seed")
	if err != nil || len(snapBytes) == 0 {
		t.Fatalf("expected materialized note_collab snapshot for n-seed, len=%d err=%v", len(snapBytes), err)
	}
	hydrated, err := note.CollabDocFromSnapshot(snapBytes)
	if err != nil {
		t.Fatalf("CollabDocFromSnapshot: %v", err)
	}
	blocks := hydrated.ExportDocBlocks()
	if len(blocks) < 2 || blocks[0].Kind.Heading == nil || blocks[0].Kind.Heading.Text != "Seeded Heading" {
		t.Fatalf("unexpected materialized CRDT blocks: %+v", blocks)
	}
	var remainingSeeds int64
	row := svc.Database.Pool().Writer().QueryRowVal(ctx, `SELECT COUNT(*) FROM note_change WHERE seq = 0 AND actor = 'migration'`)
	if err := row.Scan(&remainingSeeds); err != nil {
		t.Fatalf("count remaining migration seeds: %v", err)
	}
	if remainingSeeds != 0 {
		t.Fatalf("expected 0 remaining migration seed rows in note_change, got %d", remainingSeeds)
	}

	// 3. Verify historical tool/call ToolMeta backfill and subagent hook/notice -> subagent/activity upgrade.
	evs, err := svc.Session.ListEventsTail(ctx, "s-0014", "", 10)
	if err != nil || len(evs) != 3 {
		t.Fatalf("ListEventsTail s-0014: len=%d err=%v", len(evs), err)
	}
	if evs[0].Type != protocol.SessionEventTypeToolCall || evs[0].ToolMeta == nil {
		t.Fatalf("expected seq=1 tool/call backfilled with ToolMeta, got %+v", evs[0])
	}
	if evs[0].ToolMeta.Kind != sessionmodel.ToolMetaFile ||
		evs[0].ToolMeta.FileOp != sessionmodel.FileOpRead ||
		evs[0].ToolMeta.FilePath != "internal/store/migrations.go" ||
		evs[0].ToolMeta.StartLine == nil || *evs[0].ToolMeta.StartLine != 10 ||
		evs[0].ToolMeta.EndLine == nil || *evs[0].ToolMeta.EndLine != 42 {
		t.Fatalf("unexpected backfilled ToolMeta: %+v", evs[0].ToolMeta)
	}

	if evs[1].Type != protocol.SessionEventTypeSubagentActivity || evs[1].SubagentActivity == nil {
		t.Fatalf("expected seq=2 subagent hook/notice upgraded to subagent/activity, got %+v", evs[1])
	}
	if evs[1].SubagentActivity.AgentName != "reviewer-1" ||
		evs[1].SubagentActivity.Phase != sessionmodel.SubagentPhaseSpawned ||
		evs[1].SubagentActivity.Detail != "Audit SQLite migrations" {
		t.Fatalf("unexpected upgraded SubagentActivity: %+v", evs[1].SubagentActivity)
	}

	// Real tool hook/notice (with ev.Tool != nil) must remain a hook/notice untouched.
	if evs[2].Type != protocol.SessionEventTypeHookNotice {
		t.Fatalf("expected seq=3 real tool hook/notice preserved, got %s", evs[2].Type)
	}
}
