package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/db"
)

type manifestColumn struct {
	Name    string  `json:"name"`
	Type    string  `json:"type"`
	NotNull bool    `json:"not_null"`
	Default *string `json:"default"`
	PK      int     `json:"pk"`
}

type manifestIndex struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Partial bool     `json:"partial"`
	Columns []string `json:"columns"`
}

type manifestTable struct {
	Category string           `json:"category"`
	Columns  []manifestColumn `json:"columns"`
	Indexes  []manifestIndex  `json:"indexes"`
}

type schemaManifest struct {
	TableCount      int                      `json:"table_count"`
	TotalColumns    int                      `json:"total_column_count"`
	TotalIndexes    int                      `json:"total_named_index_count"`
	FTSTables       []string                 `json:"fts_tables"`
	Triggers        []string                 `json:"triggers"`
	MigrationTables map[string][]string      `json:"migration_tables"`
	Tables          map[string]manifestTable `json:"tables"`
}

func TestFreshMigrationsMatchRustSchemaManifestExactly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()

	database, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Verify exact table count in ExpectedFullSchema (38 business + 2 kit + 6 durable = 46).
	expected := store.ExpectedFullSchema()
	if len(expected) != 46 {
		t.Fatalf("expected 46 tables in ExpectedFullSchema, got %d", len(expected))
	}

	// Cross-check against frozen Rust schema_manifest.json from tests/compat/fixtures/.
	manifestPath := filepath.Join("..", "..", "tests", "compat", "fixtures", "schema_manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read schema_manifest.json: %v", err)
	}
	var manifest schemaManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("unmarshal schema_manifest.json: %v", err)
	}

	// Build map of live tables and columns from our Go-migrated SQLite DB.
	pool := database.Pool()
	ftsPrefixes := []string{"channel_message_fts", "memory_fts", "attachment_fts"}
	existing, err := db.ListExistingTables(ctx, pool, ftsPrefixes)
	if err != nil {
		t.Fatalf("ListExistingTables: %v", err)
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existing)
	if err != nil {
		t.Fatalf("LoadActualColumns: %v", err)
	}

	// Verify every table & column in Rust's manifest exists identically in Go-migrated DB.
	totalCols := 0
	for tblName, mt := range manifest.Tables {
		if _, ok := existing[tblName]; !ok {
			t.Errorf("missing Rust table %q in Go-migrated DB", tblName)
			continue
		}
		gotCols := actualCols[tblName]
		totalCols += len(gotCols)
		// Migrations 0012 + 0013 rebuild permission_mode and append user_questions + crew_state.
		if tblName == "session" {
			cols := make([]manifestColumn, 0, len(mt.Columns)+2)
			for _, col := range mt.Columns {
				if col.Name != "permission_mode" {
					cols = append(cols, col)
				}
			}
			mt.Columns = append(
				cols,
				manifestColumn{Name: "user_questions"},
				manifestColumn{Name: "permission_mode"},
				manifestColumn{Name: "crew_state"},
			)
		}
		if len(gotCols) != len(mt.Columns) {
			t.Errorf("table %q column count mismatch: Go=%d Rust=%d", tblName, len(gotCols), len(mt.Columns))
			continue
		}
		for i, mc := range mt.Columns {
			if gotCols[i].Name != mc.Name {
				t.Errorf("table %q col[%d] mismatch: Go=%q Rust=%q", tblName, i, gotCols[i].Name, mc.Name)
			}
		}
	}
	if totalCols != manifest.TotalColumns+2 {
		t.Errorf("total column count mismatch: Go=%d expected Rust=%d + 2", totalCols, manifest.TotalColumns)
	}

	// Verify every named index in Rust's manifest exists in Go-migrated DB.
	idxRows, err := pool.Reader().QueryVal(ctx, `SELECT name FROM sqlite_master WHERE type = 'index' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatalf("query indexes: %v", err)
	}
	gotIndexes := make(map[string]struct{})
	for idxRows.Next() {
		var name string
		_ = idxRows.Scan(&name)
		gotIndexes[name] = struct{}{}
	}
	_ = idxRows.Close()

	for tblName, mt := range manifest.Tables {
		for _, mi := range mt.Indexes {
			if _, ok := gotIndexes[mi.Name]; !ok {
				t.Errorf("missing Rust index %q on table %q", mi.Name, tblName)
			}
		}
	}
	// Go adds 16 secondary/partial indexes beyond the frozen Rust baseline manifest (VV-031 + perf + team users + note_comment + project).
	const extraGoIndexes = 16
	if len(gotIndexes) != manifest.TotalIndexes+extraGoIndexes {
		t.Errorf("total named index count mismatch: Go=%d expected=%d (Rust=%d + %d)", len(gotIndexes), manifest.TotalIndexes+extraGoIndexes, manifest.TotalIndexes, extraGoIndexes)
	}

	// Verify all 9 triggers exist.
	trigRows, err := pool.Reader().QueryVal(ctx, `SELECT name FROM sqlite_master WHERE type = 'trigger'`)
	if err != nil {
		t.Fatalf("query triggers: %v", err)
	}
	gotTriggers := make(map[string]struct{})
	for trigRows.Next() {
		var name string
		_ = trigRows.Scan(&name)
		gotTriggers[name] = struct{}{}
	}
	_ = trigRows.Close()
	for _, tr := range manifest.Triggers {
		if _, ok := gotTriggers[tr]; !ok {
			t.Errorf("missing Rust trigger %q", tr)
		}
	}

	// Verify all 3 FTS5 virtual tables exist.
	ftsRows, err := pool.Reader().QueryVal(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('channel_message_fts', 'memory_fts', 'attachment_fts')`)
	if err != nil {
		t.Fatalf("query fts tables: %v", err)
	}
	gotFTS := make(map[string]struct{})
	for ftsRows.Next() {
		var name string
		_ = ftsRows.Scan(&name)
		gotFTS[name] = struct{}{}
	}
	_ = ftsRows.Close()
	for _, fts := range []string{"channel_message_fts", "memory_fts", "attachment_fts"} {
		if _, ok := gotFTS[fts]; !ok {
			t.Errorf("missing FTS5 virtual table %q", fts)
		}
	}

	// Partial unique index must reject second primary_thread for the same issue.
	if err := pool.ExecScript(ctx, `
		INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
		VALUES ('issue', 'i1', 'primary_thread', 'channel', 'th_1', 'explicit', 'user:self', 1000);
	`); err != nil {
		t.Fatalf("insert primary_thread 1: %v", err)
	}
	if err := pool.ExecScript(ctx, `
		INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
		VALUES ('issue', 'i1', 'primary_thread', 'channel', 'th_2', 'explicit', 'user:self', 2000);
	`); err == nil {
		t.Fatalf("expected partial unique index to reject second primary_thread")
	}
}

func TestMountFrozenRustSeededDatabaseZeroDrift(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "server.db")

	schemaSQL, err := os.ReadFile(filepath.Join("..", "..", "tests", "compat", "fixtures", "server_schema.sql"))
	if err != nil {
		t.Fatalf("read server_schema.sql: %v", err)
	}
	seedSQL, err := os.ReadFile(filepath.Join("..", "..", "tests", "compat", "fixtures", "server_seed.sql"))
	if err != nil {
		t.Fatalf("read server_seed.sql: %v", err)
	}

	// Materialize a Rust-identical server.db directly from frozen SQL fixtures.
	rawPool, err := db.OpenSQLiteFile(ctx, dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	if err := rawPool.ExecScript(ctx, string(schemaSQL)); err != nil {
		t.Fatalf("apply server_schema.sql: %v", err)
	}
	if err := rawPool.ExecScript(ctx, string(seedSQL)); err != nil {
		t.Fatalf("apply server_seed.sql: %v", err)
	}
	_ = rawPool.Close()

	// Mount it via store.OpenAt -> migrations must be idempotent and VerifySchema must pass with 0 drift!
	database, err := store.OpenAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenAt on Rust-seeded server.db failed: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Verify seeded rows are intact and readable through readPool.
	var noteCount, issueCount, durableTaskCount int64
	_ = database.Pool().Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM note`).Scan(&noteCount)
	_ = database.Pool().Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM issue`).Scan(&issueCount)
	_ = database.Pool().Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM durable_task`).Scan(&durableTaskCount)
	if noteCount == 0 || issueCount == 0 || durableTaskCount == 0 {
		t.Fatalf("expected non-zero seeded rows, got note=%d issue=%d durable_task=%d", noteCount, issueCount, durableTaskCount)
	}
}

func TestVerifySchemaRejectsDriftedColumnAndMissingTable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Missing column.
	dir1 := t.TempDir()
	dbPath1 := filepath.Join(dir1, "server.db")
	d1, err := store.OpenAt(ctx, dbPath1)
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	_ = d1.Close()

	raw1, err := db.OpenSQLiteFile(ctx, dbPath1)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if err := raw1.ExecScript(ctx, `ALTER TABLE issue DROP COLUMN machine_id;`); err != nil {
		t.Fatalf("drop column: %v", err)
	}
	_ = raw1.Close()

	_, err = store.OpenAt(ctx, dbPath1)
	rep := store.SchemaMismatch(err)
	if rep == nil {
		t.Fatalf("expected SchemaMismatch error, got %v", err)
	}
	if len(rep.Drifts) != 1 || rep.Drifts[0].Table != "issue" || len(rep.Drifts[0].MissingColumns) != 1 || rep.Drifts[0].MissingColumns[0] != "machine_id" {
		t.Fatalf("unexpected drift report: %+v", rep)
	}
	detail := rep.FormatDetail()
	if !strings.Contains(detail, "machine_id") || !strings.Contains(detail, store.BaselineMigrationVersion) {
		t.Fatalf("unexpected detail: %s", detail)
	}

	// 2. Missing table.
	dir2 := t.TempDir()
	dbPath2 := filepath.Join(dir2, "server.db")
	d2, err := store.OpenAt(ctx, dbPath2)
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	_ = d2.Close()

	raw2, err := db.OpenSQLiteFile(ctx, dbPath2)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if err := raw2.ExecScript(ctx, `DROP TABLE issue_comment;`); err != nil {
		t.Fatalf("drop table: %v", err)
	}
	_ = raw2.Close()

	_, err = store.OpenAt(ctx, dbPath2)
	rep2 := store.SchemaMismatch(err)
	if rep2 == nil || len(rep2.Drifts) != 1 || rep2.Drifts[0].Table != "issue_comment" || !rep2.Drifts[0].MissingTable {
		t.Fatalf("expected missing issue_comment drift, got %v (%+v)", err, rep2)
	}
}

func TestAlpha18PreSpineUpgradeAndVacuumBackupRotation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "server.db")

	// Seed a DB downgraded to exact pre-spine alpha.18 schema.
	d, err := store.OpenAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	_ = d.Close()

	raw, err := db.OpenSQLiteFile(ctx, dbPath)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	downgradeSQL := `
		PRAGMA foreign_keys = OFF;
		DROP TABLE session_inbox;
		DROP INDEX session_owner;
		ALTER TABLE session DROP COLUMN crew_state;
		ALTER TABLE session DROP COLUMN user_questions;
		ALTER TABLE session RENAME COLUMN permission_mode TO pm_0013;
		ALTER TABLE session ADD COLUMN permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'readOnly', 'plan'));
		ALTER TABLE session DROP COLUMN pm_0013;
		ALTER TABLE session DROP COLUMN owner_type;
		ALTER TABLE session DROP COLUMN owner_id;
		ALTER TABLE session DROP COLUMN mode;
		ALTER TABLE session ADD COLUMN base TEXT;
		ALTER TABLE session ADD COLUMN helper_mode TEXT;
		DROP TABLE entity_link;
		CREATE TABLE entity_link (
			source_kind TEXT NOT NULL,
			source_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			target_kind TEXT NOT NULL,
			target_id TEXT NOT NULL,
			origin TEXT NOT NULL,
			reason TEXT,
			created_by TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (source_kind, source_id, kind, target_kind, target_id)
		);
		DROP INDEX connector_outbox_waiting;
		ALTER TABLE connector_outbox DROP COLUMN meta;
		ALTER TABLE connector_outbox DROP COLUMN available_at;
		CREATE INDEX connector_outbox_waiting ON connector_outbox (connector, state, seq);
		ALTER TABLE issue DROP COLUMN refining;
		ALTER TABLE issue_comment DROP COLUMN mentions;

		CREATE TABLE channel_delivery (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			message_id TEXT NOT NULL,
			channel_id TEXT NOT NULL,
			recipient_kind TEXT NOT NULL,
			recipient_id TEXT NOT NULL,
			reason TEXT NOT NULL,
			wakes BOOLEAN NOT NULL DEFAULT FALSE,
			held_by TEXT,
			status TEXT NOT NULL DEFAULT 'pending',
			created_at INTEGER NOT NULL,
			settled_at INTEGER
		);
		CREATE TABLE session_mailbox (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT NOT NULL,
			idempotency_key TEXT NOT NULL UNIQUE,
			source TEXT NOT NULL,
			source_message_id TEXT,
			payload TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			result TEXT,
			locked_until INTEGER
		);

		INSERT INTO channel (id, type, is_default, created_at, name) VALUES ('general', 'channel', 1, 100, 'general');
		INSERT INTO session (id, controller, role, name, profile, runtime, brief, cwd, policy, bindings, hired_at, runs, phase, departed, base, helper_mode)
		VALUES
			('orchestrator', 'daemon', 'orchestrator', 'Orch', 'main', 'claude', '', NULL, '{}', '[]', 100, 0, 'idle', 0, NULL, NULL),
			('w1', 'user', NULL, 'W1', NULL, 'claude', '', '/tmp/ws', '{}', '[]', 100, 0, 'idle', 0, 'main', NULL),
			('helper-1', 'issueBoard', 'worker', 'Helper', NULL, 'claude', '', NULL, '{}', '[]', 100, 0, 'idle', 0, NULL, 'drafting');
		INSERT INTO entity_link (source_kind, source_id, kind, target_kind, target_id, origin, created_by, created_at)
		VALUES ('issue', 'iss-1', 'helper_session', 'session', 'helper-1', 'explicit', 'user:self', 100);
		INSERT INTO channel_delivery (message_id, channel_id, recipient_kind, recipient_id, reason, wakes, held_by, status, created_at, settled_at)
		VALUES
			('m1', 'general', 'agent', 'orchestrator', 'mention', 1, NULL, 'delivered', 1000, 1050),
			('m2', 'general', 'user', 'user', 'direct', 0, NULL, 'pending', 2000, NULL);
		INSERT INTO session_mailbox (session_id, idempotency_key, source, source_message_id, payload, status, created_at, updated_at, result, locked_until)
		VALUES
			('w1', 'mb-key-1', 'workspace_user', 'm3', '{"text":"hi"}', 'done', 3000, 3100, NULL, NULL),
			('orchestrator', 'mb-key-2', 'channel_orchestrator', 'm4', '{"text":"ping"}', 'pending', 4000, 4000, NULL, NULL);
		INSERT INTO connector_outbox (connector, message_id, body, state, created_at)
		VALUES ('feishu', 'm1', 'hello', 'sent', 1000);
		UPDATE session SET permission_mode = 'readOnly' WHERE id = 'w1';
		DELETE FROM seaql_server_migrations WHERE version <> 'm20261203_000001_baseline';
		PRAGMA foreign_keys = ON;
	`
	if err := raw.ExecScript(ctx, downgradeSQL); err != nil {
		t.Fatalf("downgrade script: %v", err)
	}
	_ = raw.Close()

	// Pre-seed 5 old backups to verify VACUUM INTO backup creation + rotation.
	backupDir := filepath.Join(dir, "backups", "migrations")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatalf("mkdir backups: %v", err)
	}
	for i := 1; i <= 5; i++ {
		_ = os.WriteFile(filepath.Join(backupDir, fmt.Sprintf("000000000000%d.db", i)), []byte("old"), 0o644)
	}

	upgraded, err := store.OpenAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("upgrade alpha.18 DB failed: %v", err)
	}
	defer func() { _ = upgraded.Close() }()

	var policy string
	if err := upgraded.Pool().Reader().QueryRowVal(ctx, `SELECT permission_mode FROM session WHERE id = 'w1'`).Scan(&policy); err != nil || policy != "plan" {
		t.Fatalf("expected legacy readOnly permission upgraded to 'plan', got %q (%v)", policy, err)
	}
	// Verify all migrated rows.
	var inboxCount int64
	_ = upgraded.Pool().Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM session_inbox`).Scan(&inboxCount)
	if inboxCount != 4 {
		t.Fatalf("expected 4 migrated session_inbox rows, got %d", inboxCount)
	}
	var helperMode string
	_ = upgraded.Pool().Reader().QueryRowVal(ctx, `SELECT mode FROM session WHERE id = 'helper-1'`).Scan(&helperMode)
	if helperMode != "draft" {
		t.Fatalf("expected helper-1 mode='draft', got %q", helperMode)
	}

	// Verify backup rotated to keep 5 files and oldest evicted.
	entries, _ := os.ReadDir(backupDir)
	var dbs []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".db") {
			dbs = append(dbs, e.Name())
		}
	}
	sort.Strings(dbs)
	if len(dbs) != 5 {
		t.Fatalf("expected 5 backup files after rotation, got %d (%v)", len(dbs), dbs)
	}
	if _, err := os.Stat(filepath.Join(backupDir, "0000000000001.db")); !os.IsNotExist(err) {
		t.Fatalf("expected oldest backup to be evicted")
	}
}

func TestDatabaseWALConcurrencyAndDurableStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	database, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Seed channel row, hold BEGIN IMMEDIATE write tx, verify 6 concurrent readers don't block.
	if err := database.Pool().ExecScript(ctx, `INSERT INTO channel (id, type, is_default, created_at, name) VALUES ('c1', 'channel', 1, 100, 'general');`); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	wtx, err := database.BeginTx(ctx)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if _, err := wtx.ExecVal(ctx, `INSERT INTO channel (id, type, is_default, created_at, name) VALUES ('c2', 'channel', 0, 200, 'pending')`); err != nil {
		t.Fatalf("insert c2: %v", err)
	}

	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Go(func() {
			var cnt int64
			if err := database.Pool().Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM channel`).Scan(&cnt); err != nil {
				errs <- err
				return
			}
			if cnt != 1 {
				errs <- fmt.Errorf("expected 1 committed channel, got %d", cnt)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent reader error: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("WAL readers stalled: %v", time.Since(start))
	}
	if _, err := wtx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// DurableStore roundtrip across all 6 durable tables.
	ds := database.Durable()
	if err := ds.UpsertConversation(ctx, store.DurableConversationRecord{
		ID: "conv-1", OwnerTaskID: "task-1", HeadSeq: 1, NextSeq: 2, MetadataJSON: "{}", CreatedAtMs: 100, UpdatedAtMs: 100,
	}); err != nil {
		t.Fatalf("UpsertConversation: %v", err)
	}
	conv, err := ds.GetConversation(ctx, "conv-1")
	if err != nil || conv == nil || conv.OwnerTaskID != "task-1" {
		t.Fatalf("GetConversation: %+v err=%v", conv, err)
	}
	if err := ds.AppendEntry(ctx, store.DurableEntryRecord{
		ConversationID: "conv-1", Seq: 1, Kind: "message", PayloadJSON: `{"role":"user"}`, CreatedAtMs: 101,
	}); err != nil {
		t.Fatalf("AppendEntry: %v", err)
	}
	entries, err := ds.ListEntries(ctx, "conv-1", 0, 10)
	if err != nil || len(entries) != 1 {
		t.Fatalf("ListEntries: %+v err=%v", entries, err)
	}
	rev1, err := ds.PutDocumentCAS(ctx, store.DurableDocumentRecord{
		ScopeKind: "global", ScopeID: "s1", DocKind: "state", StateJSON: `{"v":1}`, UpdatedAtMs: 102,
	}, 0)
	if err != nil || rev1 != 1 {
		t.Fatalf("PutDocumentCAS insert: rev=%d err=%v", rev1, err)
	}
	if _, err := ds.PutDocumentCAS(ctx, store.DurableDocumentRecord{
		ScopeKind: "global", ScopeID: "s1", DocKind: "state", StateJSON: `{"v":2}`, UpdatedAtMs: 103,
	}, 99); !store.IsRevisionConflict(err) {
		t.Fatalf("expected revision conflict, got %v", err)
	}
	if err := ds.UpsertSubmission(ctx, store.DurableSubmissionRecord{
		ID: "sub-1", ConversationID: "conv-1", RequestID: "req-1", Kind: "turn", Status: "queued",
		PayloadJSON: "{}", ResultJSON: "{}", CreatedAtMs: 104, UpdatedAtMs: 104,
	}); err != nil {
		t.Fatalf("UpsertSubmission: %v", err)
	}
	if err := ds.UpsertTask(ctx, store.DurableTaskRecord{
		ID: "task-1", ConversationID: "conv-1", Kind: "agent", IsModelTask: true, Status: "running",
		RestartLimit: 5, CheckpointJSON: "{}", WaitTaskIDsJSON: "[]", MemoJSON: "{}", ResultJSON: "{}",
		CreatedAtMs: 105, UpdatedAtMs: 105,
	}); err != nil {
		t.Fatalf("UpsertTask: %v", err)
	}
	if err := ds.InsertSignal(ctx, store.DurableSignalRecord{
		ID: "sig-1", InsertSeq: 1, TaskID: "task-1", SignalName: "steer", SignalKey: "k1",
		PayloadJSON: "{}", CreatedAtMs: 106,
	}); err != nil {
		t.Fatalf("InsertSignal: %v", err)
	}
	ok, err := ds.ConsumeSignal(ctx, "sig-1", 107)
	if err != nil || !ok {
		t.Fatalf("ConsumeSignal: ok=%v err=%v", ok, err)
	}
}

func TestSqlcSchemaMatchesLiveMigratedDB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Live migrated SQLite DB.
	migDB, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = migDB.Close() }()

	// 2. Fresh SQLite DB initialized directly from internal/store/sqlite/schema.sql.
	schemaPath := filepath.Join("sqlite", "schema.sql")
	schemaSQL, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read %s: %v", schemaPath, err)
	}
	sqlcPool, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		t.Fatalf("OpenSQLiteInMemory: %v", err)
	}
	defer func() { _ = sqlcPool.Close() }()
	if err := sqlcPool.ExecScript(ctx, string(schemaSQL)); err != nil {
		t.Fatalf("apply internal/store/sqlite/schema.sql: %v", err)
	}

	ftsPrefixes := []string{"channel_message_fts", "memory_fts", "attachment_fts"}
	migTables, err := db.ListExistingTables(ctx, migDB.Pool(), ftsPrefixes)
	if err != nil {
		t.Fatalf("ListExistingTables(mig): %v", err)
	}
	sqlcTables, err := db.ListExistingTables(ctx, sqlcPool, ftsPrefixes)
	if err != nil {
		t.Fatalf("ListExistingTables(sqlc): %v", err)
	}
	// Exclude SeaORM migration history tables from migrated DB comparison.
	delete(migTables, store.ServerMigrationsTable)
	delete(migTables, store.DurableMigrationsTable)

	if len(migTables) != len(sqlcTables) {
		t.Fatalf("table count mismatch: migrated=%d schema.sql=%d", len(migTables), len(sqlcTables))
	}
	migCols, err := db.LoadActualColumns(ctx, migDB.Pool(), migTables)
	if err != nil {
		t.Fatalf("LoadActualColumns(mig): %v", err)
	}
	sqlcCols, err := db.LoadActualColumns(ctx, sqlcPool, sqlcTables)
	if err != nil {
		t.Fatalf("LoadActualColumns(sqlc): %v", err)
	}
	for tbl := range migTables {
		if _, ok := sqlcTables[tbl]; !ok {
			t.Errorf("table %q exists in migrations but missing in pkg/db/sqlite/schema.sql", tbl)
			continue
		}
		mc := migCols[tbl]
		sc := sqlcCols[tbl]
		if len(mc) != len(sc) {
			t.Errorf("table %q column count mismatch: migrated=%d schema.sql=%d", tbl, len(mc), len(sc))
			continue
		}
		for i := range mc {
			if mc[i].Name != sc[i].Name || mc[i].RequiredWithoutDefault != sc[i].RequiredWithoutDefault {
				t.Errorf("table %q col[%d] drift: migrated=%+v schema.sql=%+v", tbl, i, mc[i], sc[i])
			}
		}
	}
}

func TestMigration0013UpgradesPermissionsInteractionsSubagentReportsAndCrewState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade0013.db")

	initSvc, err := store.OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("initial OpenStoreAt: %v", err)
	}
	_ = initSvc.Close()

	raw, err := db.OpenConfig(ctx, db.DatabaseConfig{Backend: db.BackendSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("OpenConfig: %v", err)
	}
	seed0012 := `
		ALTER TABLE session DROP COLUMN crew_state;
		ALTER TABLE session RENAME COLUMN permission_mode TO pm_0013;
		ALTER TABLE session ADD COLUMN permission_mode TEXT CHECK (permission_mode IS NULL OR permission_mode IN ('ask', 'acceptEdits', 'bypass', 'readOnly', 'plan', 'inherit'));
		ALTER TABLE session DROP COLUMN pm_0013;
		DELETE FROM seaql_server_migrations WHERE version = 'm20261216_000001_structured_session_upgrade';

		INSERT INTO session (id, controller, name, runtime, brief, policy, bindings, hired_at, runs, phase, permission_mode)
		VALUES
			('s-ro', 'user', 'Reviewer', 'codex', '', '{"kind":"directCwd","permissionMode":"readOnly"}', '[]', 1000, 1, '{"_tag":"resting"}', 'readOnly'),
			('s-inh', 'user', 'Builder', 'antigravity', '', '{"kind":"directCwd","permissionMode":"inherit"}', '[]', 1001, 1, '{"_tag":"resting"}', 'inherit');

		INSERT INTO session_event (session_id, seq, event_type, payload)
		VALUES
			('s-ro', 1, 'interaction/request', '{"seq":1,"revision":1,"time":1000,"type":"interaction/request","text":"Pick DB?","interaction":{"requestId":"req-1","question":"Pick DB?","header":"Storage","options":[{"id":"sqlite","label":"SQLite"}],"allowCustom":true,"multiSelect":false,"secret":false}}'),
			('s-inh', 2, 'user/message', '{"seq":2,"revision":1,"time":2000,"type":"user/message","text":"[subagent Builder (CodeGen); runtime minimax-code; turn 2; completed; session child-99]\nRefactored store layer cleanly."}');
	`
	if err := raw.ExecScript(ctx, seed0012); err != nil {
		t.Fatalf("seed 0012 legacy data: %v", err)
	}
	_ = raw.Close()

	svc, err := store.OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenStoreAt (runs 0013): %v", err)
	}
	defer func() { _ = svc.Close() }()

	sRO, err := svc.Session.Get(ctx, "s-ro")
	if err != nil || sRO == nil || sRO.Policy.PermissionMode != "plan" {
		t.Fatalf("expected s-ro upgraded to 'plan', got %+v (err=%v)", sRO, err)
	}
	cfgRO, err := svc.Session.Config(ctx, "s-ro")
	if err != nil || cfgRO == nil || cfgRO.PermissionMode == nil || *cfgRO.PermissionMode != "plan" {
		t.Fatalf("expected s-ro config upgraded to 'plan', got %+v (err=%v)", cfgRO, err)
	}

	sInh, err := svc.Session.Get(ctx, "s-inh")
	if err != nil || sInh == nil || sInh.Policy.PermissionMode != "bypass" {
		t.Fatalf("expected s-inh upgraded to 'bypass', got %+v (err=%v)", sInh, err)
	}

	// Verify legacy flat interaction/request upgraded to structured Questions.
	evsRO, err := svc.Session.ListEventsTail(ctx, "s-ro", "", 10)
	if err != nil || len(evsRO) != 1 || evsRO[0].Interaction == nil || len(evsRO[0].Interaction.Questions) != 1 {
		t.Fatalf("expected s-ro interaction upgraded to Questions[1], got %+v (err=%v)", evsRO, err)
	}
	q := evsRO[0].Interaction.Questions[0]
	if q.Question != "Pick DB?" || !q.AllowOther || len(q.Options) != 1 || q.Options[0].ID != "sqlite" {
		t.Fatalf("unexpected upgraded question item: %+v", q)
	}

	// Verify legacy [subagent ...] user/message upgraded to typed subagent/report event.
	evsInh, err := svc.Session.ListEventsTail(ctx, "s-inh", "", 10)
	if err != nil || len(evsInh) != 1 || evsInh[0].Type != "subagent/report" || evsInh[0].SubagentReport == nil {
		t.Fatalf("expected s-inh [subagent ...] upgraded to subagent/report, got %+v (err=%v)", evsInh, err)
	}
	rep := evsInh[0].SubagentReport
	if rep.MemberID != "Builder" || rep.Name != "CodeGen" || rep.Runtime != "minimax-code" || rep.Turn != 2 || rep.ChildSessionID != "child-99" || rep.Body != "Refactored store layer cleanly." {
		t.Fatalf("unexpected upgraded SubagentReport: %+v", rep)
	}
}
