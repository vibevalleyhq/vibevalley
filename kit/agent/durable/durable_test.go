package durable

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/db"
)

const testWait = 5 * time.Second

// --- 1. Unified Storage Conformance across Memory, JSONL, and SQLite ---

func TestConformanceMemoryStorage(t *testing.T) {
	RunConformanceSuite(t, func(testing.TB) (*Store, error) {
		return NewMemoryStore(), nil
	})
}

func TestConformanceJSONLStorage(t *testing.T) {
	root := t.TempDir()
	var seq atomic.Int64
	RunConformanceSuite(t, func(testing.TB) (*Store, error) {
		n := seq.Add(1)
		return OpenJSONLStore(filepath.Join(root, fmt.Sprintf("jsonl-%d", n)), JsonlOptions{Fsync: false, ReadOnly: false})
	})

	reopenDir := filepath.Join(t.TempDir(), "reopen-jsonl")
	RunReopenConformance(t, func(testing.TB) (*Store, error) {
		return OpenJSONLStore(reopenDir, JsonlOptions{Fsync: false, ReadOnly: false})
	})
}

func TestConformanceSQLiteStorage(t *testing.T) {
	ctx := context.Background()
	RunConformanceSuite(t, func(testing.TB) (*Store, error) {
		return OpenSQLiteMemoryStore(ctx)
	})

	dbPath := filepath.Join(t.TempDir(), "reopen.sqlite")
	RunReopenConformance(t, func(testing.TB) (*Store, error) {
		return OpenSQLiteFileStore(ctx, dbPath)
	})
}

func TestConformanceRawSQLDB(t *testing.T) {
	ctx := context.Background()
	RunConformanceSuite(t, func(testing.TB) (*Store, error) {
		rawDB, err := sql.Open("sqlite", ":memory:?_pragma=busy_timeout(5000)&_txlock=immediate")
		if err != nil {
			return nil, err
		}
		rawDB.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = rawDB.Close() })
		st, err := NewSqlStorageFromDB(ctx, rawDB)
		if err != nil {
			return nil, err
		}
		return NewStore(st), nil
	})
}

// --- 2. Exact 6 Durable SQL Tables DDL & Migration Verification ---

func TestExactSixDurableSQLTablesAndIndexes(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLiteMemory(ctx)
	if err != nil {
		t.Fatalf("open sqlite memory: %v", err)
	}
	defer func() { _ = st.Close(ctx) }()

	pool := st.Pool()
	if pool == nil {
		t.Fatalf("expected non-nil SqlPool")
	}

	// Verify idempotent migration and no pending migrations.
	pending, err := HasPendingMigrations(ctx, pool)
	if err != nil || pending {
		t.Fatalf("HasPendingMigrations = (%v, %v), want (false, nil)", pending, err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("idempotent Migrate failed: %v", err)
	}

	// Verify exact 6 tables and columns via kit/db.CollectDrifts.
	existingTables, err := db.ListExistingTables(ctx, pool, nil)
	if err != nil {
		t.Fatalf("ListExistingTables: %v", err)
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existingTables)
	if err != nil {
		t.Fatalf("LoadActualColumns: %v", err)
	}
	drifts := db.CollectDrifts(ExpectedDurableSchema(), nil, existingTables, actualCols)
	if len(drifts) != 0 {
		t.Fatalf("unexpected schema drifts: %+v", drifts)
	}

	// Verify all 6 DurableTable enum values exist.
	for _, dt := range AllDurableTables() {
		if _, ok := existingTables[dt.TableName()]; !ok {
			t.Fatalf("missing durable table %q", dt.TableName())
		}
	}

	// Verify exact index names and partial unique index predicates in sqlite_master.
	rows, err := pool.Reader().QueryVal(ctx, `SELECT name, tbl_name, sql FROM sqlite_master WHERE type = 'index' AND name LIKE 'durable_%'`)
	if err != nil {
		t.Fatalf("query sqlite_master indexes: %v", err)
	}
	defer rows.Close()

	indexes := make(map[string]string)
	for rows.Next() {
		var name, tbl string
		var ddl sql.NullString
		if err := rows.Scan(&name, &tbl, &ddl); err != nil {
			t.Fatalf("scan index: %v", err)
		}
		indexes[name] = ddl.String
	}
	wantIndexes := []string{
		"durable_conversation_owner_idx",
		"durable_submission_conv_req_uidx",
		"durable_task_owner_dedup",
		"durable_task_owner_idx",
		"durable_task_status_idx",
		"durable_task_conv_idx",
		"durable_signal_task_key",
		"durable_signal_task_pending_idx",
		"durable_signal_order",
	}
	for _, idx := range wantIndexes {
		if _, ok := indexes[idx]; !ok {
			t.Fatalf("missing index %q; found: %v", idx, indexes)
		}
	}
	if !strings.Contains(indexes["durable_task_owner_dedup"], `WHERE "dedup_key" <> ''`) {
		t.Fatalf("durable_task_owner_dedup missing partial predicate: %s", indexes["durable_task_owner_dedup"])
	}
	if !strings.Contains(indexes["durable_signal_task_key"], `WHERE "signal_key" <> ''`) {
		t.Fatalf("durable_signal_task_key missing partial predicate: %s", indexes["durable_signal_task_key"])
	}
}

func TestMigrationFreshAndExistingSeaqlHistoryIsNoop(t *testing.T) {
	ctx := context.Background()
	pool, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		t.Fatalf("open in-memory pool: %v", err)
	}
	defer func() { _ = pool.Close() }()

	pending, err := HasPendingMigrations(ctx, pool)
	if err != nil || !pending {
		t.Fatalf("fresh DB should have pending migrations, got (%v, %v)", pending, err)
	}
	if err := MigratePool(ctx, pool); err != nil {
		t.Fatalf("MigratePool 1: %v", err)
	}
	pending, err = HasPendingMigrations(ctx, pool)
	if err != nil || pending {
		t.Fatalf("migrated DB should not have pending migrations, got (%v, %v)", pending, err)
	}
	if err := MigratePool(ctx, pool); err != nil {
		t.Fatalf("MigratePool 2 (idempotent): %v", err)
	}

	// Pre-populated seaql_migrations skips re-running and preserves existing rows.
	existing, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		t.Fatalf("open existing pool: %v", err)
	}
	defer func() { _ = existing.Close() }()
	if err := existing.ExecScript(ctx, `
		CREATE TABLE "seaql_migrations" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" BIGINT NOT NULL);
		INSERT INTO "seaql_migrations" ("version", "applied_at") VALUES ('m20261124_000001_create_durable_tables', 1700000000);
		CREATE TABLE "durable_document" (
			"scope_kind" TEXT NOT NULL,
			"scope_id" TEXT NOT NULL,
			"doc_kind" TEXT NOT NULL,
			"rev" BIGINT NOT NULL,
			"state_json" TEXT NOT NULL,
			"updated_at_ms" BIGINT NOT NULL,
			PRIMARY KEY ("scope_kind", "scope_id", "doc_kind")
		);
		INSERT INTO "durable_document" VALUES ('global', 'keep', 'pi.test', 7, '{"ok":true}', 123);
	`); err != nil {
		t.Fatalf("seed existing seaql_migrations: %v", err)
	}
	pending, err = HasPendingMigrations(ctx, existing)
	if err != nil || pending {
		t.Fatalf("existing seaql DB should have no pending migrations, got (%v, %v)", pending, err)
	}
	if err := MigratePool(ctx, existing); err != nil {
		t.Fatalf("MigratePool on existing seaql DB: %v", err)
	}
	var rev int64
	if err := existing.Reader().QueryRowVal(ctx, `SELECT "rev" FROM "durable_document" WHERE "scope_id" = 'keep'`).Scan(&rev); err != nil {
		t.Fatalf("query preserved doc: %v", err)
	}
	if rev != 7 {
		t.Fatalf("preserved rev = %d, want 7", rev)
	}
}

// --- 3. ID Generation, Errors, and Query Builder SQL Rendering ---

func TestDurableIDGenerationAndTypedErrors(t *testing.T) {
	before := NowMS()
	prev := NewID()
	for range 64 {
		next := NewID()
		if !(prev < next) {
			t.Fatalf("expected strictly monotonic UUID v7: %s < %s", prev, next)
		}
		prev = next
	}
	prefixed := NewPrefixedID("run")
	after := NowMS()
	if !strings.HasPrefix(prefixed, "run_") {
		t.Fatalf("prefixed id = %q", prefixed)
	}
	ts, ok := V7TimestampMS(prefixed)
	if !ok || ts < before || ts > after {
		t.Fatalf("v7 timestamp = (%d, %v), want in [%d, %d]", ts, ok, before, after)
	}
	if unprefixed := NewPrefixedID(""); strings.HasPrefix(unprefixed, "_") || len(unprefixed) != 36 {
		t.Fatalf("unprefixed id = %q", unprefixed)
	}

	// Error kinds and errors.Is / IsKind
	for _, kind := range []ErrorKind{ErrInvalid, ErrMissingApiKey, ErrMissing, ErrClosed, ErrCommit, ErrTimeout, ErrSQL, ErrJSON} {
		err := NewError(kind, "detail")
		if !errors.Is(err, kind) || !IsKind(err, kind) {
			t.Fatalf("errors.Is/IsKind failed for %v", kind)
		}
		wrapped := fmt.Errorf("outer: %w", err)
		if !errors.Is(wrapped, kind) || !IsKind(wrapped, kind) {
			t.Fatalf("wrapped errors.Is/IsKind failed for %v", kind)
		}
	}
}

func TestSQLQueryBuilderRendersSQLiteAndPostgresDialects(t *testing.T) {
	spec := NewQuerySpec().
		WhereEq("conversation_id", TextFilter("conv-1")).
		WhereInStrings("status", []string{"pending", "running"}).
		OrderByCol("created_at_ms", SortDesc).
		WithLimit(10)
	prepared, err := prepareQuery(&taskSchema, spec)
	if err != nil {
		t.Fatalf("prepareQuery: %v", err)
	}

	sqliteSQL, postSQLite, err := buildSQLQuery(&taskSchema, prepared, db.BackendSQLite)
	if err != nil {
		t.Fatalf("buildSQLQuery sqlite: %v", err)
	}
	if postSQLite {
		t.Fatalf("expected postSQLite=false")
	}
	if !strings.Contains(sqliteSQL.sql, `FROM "durable_task" WHERE "conversation_id" = ? AND "status" IN (?, ?)`) {
		t.Fatalf("unexpected sqlite sql: %s", sqliteSQL.sql)
	}
	if !strings.HasSuffix(sqliteSQL.sql, `ORDER BY "created_at_ms" DESC, "id" DESC LIMIT 11`) {
		t.Fatalf("unexpected sqlite suffix: %s", sqliteSQL.sql)
	}

	pgSQL, postPG, err := buildSQLQuery(&taskSchema, prepared, db.BackendPostgres)
	if err != nil {
		t.Fatalf("buildSQLQuery postgres: %v", err)
	}
	if postPG {
		t.Fatalf("expected postPG=false")
	}
	if !strings.Contains(pgSQL.sql, `FROM "durable_task" WHERE "conversation_id" = $1 AND "status" IN ($2, $3)`) {
		t.Fatalf("unexpected postgres sql: %s", pgSQL.sql)
	}
	if !strings.HasSuffix(pgSQL.sql, `ORDER BY "created_at_ms" DESC, "id" DESC LIMIT 11`) {
		t.Fatalf("unexpected postgres suffix: %s", pgSQL.sql)
	}

	// Signal spec When toggle
	unconsumed := specSignals("task-1", false)
	prepUnconsumed, err := prepareQuery(&signalSchema, unconsumed)
	if err != nil {
		t.Fatalf("prepare unconsumed: %v", err)
	}
	sqlUnconsumed, _, err := buildSQLQuery(&signalSchema, prepUnconsumed, db.BackendSQLite)
	if err != nil {
		t.Fatalf("build unconsumed: %v", err)
	}
	if !strings.Contains(sqlUnconsumed.sql, `WHERE "task_id" = ? AND "consumed" = ?`) {
		t.Fatalf("unexpected unconsumed sql: %s", sqlUnconsumed.sql)
	}

	all := specSignals("task-1", true)
	prepAll, err := prepareQuery(&signalSchema, all)
	if err != nil {
		t.Fatalf("prepare all: %v", err)
	}
	sqlAll, _, err := buildSQLQuery(&signalSchema, prepAll, db.BackendSQLite)
	if err != nil {
		t.Fatalf("build all: %v", err)
	}
	if !strings.Contains(sqlAll.sql, `WHERE "task_id" = ? ORDER BY`) {
		t.Fatalf("unexpected all signals sql: %s", sqlAll.sql)
	}
}

// --- 4. Storage Conformance Extras: SQLite Tx/Savepoint, JSONL Crash Repair & Locking, Custom Backend, Undo Rollback ---

func TestSQLiteSameTxRollbackAndSavepointRecovery(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "sql.db")
	store, err := OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite file store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	err = store.Write(ctx, func(tx *Tx) error {
		if tx.DBTx() == nil || tx.DBTx().Backend() != db.BackendSQLite {
			t.Fatalf("expected sqlite DBTx")
		}
		if _, err := tx.DBTx().ExecVal(ctx, "SELECT 1"); err != nil {
			return err
		}
		if _, err := tx.PutDocument("global", "sql-tx", "pi.aborted", json.RawMessage(`{"ok":false}`)); err != nil {
			return err
		}
		return NewError(ErrInvalid, "rollback")
	})
	if err == nil {
		t.Fatalf("expected rollback error")
	}
	if err := store.Read(ctx, func(r *Read) error {
		doc, err := r.Document("global", "sql-tx", "pi.aborted")
		if err != nil || doc != nil {
			t.Fatalf("expected nil doc, got %+v (%v)", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("read after rollback: %v", err)
	}

	// Duplicate conversation inside Write caught via savepoint allows outer tx to commit.
	if err := store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("async-conv-1", "deepseek-flash"); err != nil {
			return err
		}
		if _, err := tx.CreateConversation("async-conv-1", "deepseek-flash"); err == nil {
			t.Fatalf("expected duplicate conversation error")
		}
		e, err := tx.AppendEntry("async-conv-1", "pi.user", json.RawMessage(`{"text":"after-savepoint"}`))
		if err != nil || e.Seq != 1 {
			t.Fatalf("append after savepoint: %+v, %v", e, err)
		}
		_, err = tx.PutDocument("global", "async-tx", "pi.committed", json.RawMessage(`{"ok":true}`))
		return err
	}); err != nil {
		t.Fatalf("savepoint outer commit failed: %v", err)
	}

	if err := store.Read(ctx, func(r *Read) error {
		entries, err := r.Entries("async-conv-1", 1)
		if err != nil || len(entries) != 1 {
			t.Fatalf("entries = %+v, err=%v", entries, err)
		}
		doc, err := r.Document("global", "async-tx", "pi.committed")
		if err != nil || doc == nil || string(doc.State) != `{"ok":true}` {
			t.Fatalf("doc = %+v, err=%v", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify savepoint commit: %v", err)
	}
}

func TestJSONLCrashRepairTruncatesTornLinesAndDiscardsUncommittedSidecars(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := OpenJSONLStore(dir, DefaultJsonlOptions())
	if err != nil {
		t.Fatalf("open jsonl: %v", err)
	}
	if err := store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("worker:vv-1", "deepseek-flash"); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("worker:vv-1", "pi.user", json.RawMessage(`{"text":"committed"}`)); err != nil {
			return err
		}
		_, err := tx.PutDocument(ConversationScope, "worker:vv-1", "pi.state", json.RawMessage(`{"ok":true}`))
		return err
	}); err != nil {
		t.Fatalf("seed jsonl: %v", err)
	}
	if err := store.Close(ctx); err != nil {
		t.Fatalf("close jsonl: %v", err)
	}

	// Simulate crash mid-commit:
	// 1) uncommitted op in docs.jsonl (tx: 999)
	// 2) torn partial line in conversations/worker%3Avv-1.jsonl
	// 3) torn trailing JSON line in commits.jsonl
	appendFile(t, filepath.Join(dir, "docs.jsonl"),
		`{"tx":999,"opSeq":0,"op":"putDocument","scope_kind":"conversation","scope_id":"worker:vv-1","doc_kind":"pi.uncommitted","rev":1,"state":{"bad":1},"updated_at_ms":123}`+"\n")
	convFile := filepath.Join(dir, "conversations", "worker%3Avv-1.jsonl")
	if _, err := os.Stat(convFile); err != nil {
		t.Fatalf("percent-encoded conversation sidecar must exist: %v", err)
	}
	appendFile(t, convFile,
		`{"tx":999,"opSeq":1,"op":"insertEntry","entry":{"conversationId":"worker:vv-1","seq":2,"kind":"pi.user","payload":{}`)
	appendFile(t, filepath.Join(dir, "commits.jsonl"), `{"tx":999,"atMs":123,"opCount":2`)

	recovered, err := OpenJSONLStore(dir, DefaultJsonlOptions())
	if err != nil {
		t.Fatalf("reopen jsonl for repair: %v", err)
	}
	defer func() { _ = recovered.Close(ctx) }()

	if err := recovered.Read(ctx, func(r *Read) error {
		entries, err := r.Entries("worker:vv-1", 1)
		if err != nil || len(entries) != 1 {
			t.Fatalf("entries = %d, err=%v", len(entries), err)
		}
		doc, err := r.Document(ConversationScope, "worker:vv-1", "pi.state")
		if err != nil || doc == nil || string(doc.State) != `{"ok":true}` {
			t.Fatalf("pi.state = %+v, err=%v", doc, err)
		}
		uncommitted, err := r.Document(ConversationScope, "worker:vv-1", "pi.uncommitted")
		if err != nil || uncommitted != nil {
			t.Fatalf("uncommitted doc must vanish, got %+v (%v)", uncommitted, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("read after repair: %v", err)
	}

	if err := recovered.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("subagent:gen-1/step:2", "deepseek-flash"); err != nil {
			return err
		}
		e, err := tx.AppendEntry("worker:vv-1", "pi.assistant", json.RawMessage(`{"text":"resumed"}`))
		if err != nil || e.Seq != 2 {
			t.Fatalf("resumed entry = %+v, err=%v", e, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("write after repair: %v", err)
	}

	docsRaw, _ := os.ReadFile(filepath.Join(dir, "docs.jsonl"))
	commitsRaw, _ := os.ReadFile(filepath.Join(dir, "commits.jsonl"))
	if strings.Contains(string(docsRaw), `"tx":999`) || strings.Contains(string(commitsRaw), `"tx":999`) {
		t.Fatalf("repaired files must not retain uncommitted tx 999")
	}
}

func TestJSONLReadOnlySnapshotsAndDirLockPreventsDoubleWriter(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	writer, err := OpenJSONLStore(dir, JsonlOptions{Fsync: false, ReadOnly: false})
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}

	// Second writable open on same dir must fail because .lock is held.
	if _, err := OpenJSONLStore(dir, DefaultJsonlOptions()); err == nil {
		t.Fatalf("expected second writable open to fail while .lock is held")
	}

	if err := writer.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("c1", "deepseek-flash"); err != nil {
			return err
		}
		_, err := tx.AppendEntry("c1", "pi.user", json.RawMessage(`{"text":"one"}`))
		return err
	}); err != nil {
		t.Fatalf("writer tx 1: %v", err)
	}

	reader, err := OpenJSONLReadOnlyStore(dir)
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	if !reader.IsReadOnly() {
		t.Fatalf("expected IsReadOnly=true")
	}
	if err := reader.Read(ctx, func(r *Read) error {
		entries, err := r.Entries("c1", 1)
		if err != nil || len(entries) != 1 {
			t.Fatalf("reader entries 1 = %d, %v", len(entries), err)
		}
		return nil
	}); err != nil {
		t.Fatalf("reader read 1: %v", err)
	}
	if err := reader.Write(ctx, func(tx *Tx) error {
		_, err := tx.PutDocument("global", "g", "pi.x", json.RawMessage("1"))
		return err
	}); err == nil {
		t.Fatalf("read-only store must reject writes")
	}

	if err := writer.Write(ctx, func(tx *Tx) error {
		_, err := tx.AppendEntry("c1", "pi.assistant", json.RawMessage(`{"text":"two"}`))
		return err
	}); err != nil {
		t.Fatalf("writer tx 2: %v", err)
	}
	if err := reader.Read(ctx, func(r *Read) error {
		entries, err := r.Entries("c1", 1)
		if err != nil || len(entries) != 2 {
			t.Fatalf("reader entries 2 = %d, %v", len(entries), err)
		}
		return nil
	}); err != nil {
		t.Fatalf("reader read 2: %v", err)
	}

	// Uncommitted op + torn commit line must not mutate disk on read-only open/refresh.
	appendFile(t, filepath.Join(dir, "docs.jsonl"),
		`{"tx":888,"opSeq":0,"op":"putDocument","scope_kind":"global","scope_id":"g","doc_kind":"pi.ghost","rev":1,"state":{},"updated_at_ms":1}`+"\n")
	appendFile(t, filepath.Join(dir, "commits.jsonl"), `{"tx":888`)
	rawBefore, _ := os.ReadFile(filepath.Join(dir, "commits.jsonl"))

	if err := reader.Read(ctx, func(r *Read) error {
		doc, err := r.Document("global", "g", "pi.ghost")
		if err != nil || doc != nil {
			t.Fatalf("ghost doc must not be visible: %+v (%v)", doc, err)
		}
		entries, err := r.Entries("c1", 1)
		if err != nil || len(entries) != 2 {
			t.Fatalf("reader entries 3 = %d, %v", len(entries), err)
		}
		return nil
	}); err != nil {
		t.Fatalf("reader read 3: %v", err)
	}
	rawAfter, _ := os.ReadFile(filepath.Join(dir, "commits.jsonl"))
	if string(rawBefore) != string(rawAfter) {
		t.Fatalf("read-only store mutated commits.jsonl")
	}

	_ = reader.Close(ctx)
	_ = writer.Close(ctx)

	// Releasing .lock allows a new writer to open cleanly.
	writer2, err := OpenJSONLStore(dir, DefaultJsonlOptions())
	if err != nil {
		t.Fatalf("reopen writer2 after close: %v", err)
	}
	defer func() { _ = writer2.Close(ctx) }()
	if err := writer2.Read(ctx, func(r *Read) error {
		entries, err := r.Entries("c1", 1)
		if err != nil || len(entries) != 2 {
			t.Fatalf("writer2 entries = %d, %v", len(entries), err)
		}
		return nil
	}); err != nil {
		t.Fatalf("writer2 read: %v", err)
	}
}

type customBackendWrapper struct {
	*JSONLStorage
}

func (c customBackendWrapper) Kind() string { return "custom-test" }

func TestCustomThirdPartyStorageBackendPassesConformance(t *testing.T) {
	root := t.TempDir()
	var seq atomic.Int64
	RunConformanceSuite(t, func(testing.TB) (*Store, error) {
		n := seq.Add(1)
		inner, err := OpenJSONLStorageWithOptions(filepath.Join(root, fmt.Sprintf("custom-%d", n)), JsonlOptions{Fsync: false, ReadOnly: false})
		if err != nil {
			return nil, err
		}
		store := NewStore(customBackendWrapper{inner})
		if store.BackendKind() != "custom-test" {
			t.Fatalf("backend kind = %q, want custom-test", store.BackendKind())
		}
		return store, nil
	})
}

func TestMemoryJSONLAndSQLiteUndoRollbackPreservesStateAndFIFO(t *testing.T) {
	ctx := context.Background()
	sqlStore, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	jsonlStore, err := OpenJSONLStore(t.TempDir(), JsonlOptions{Fsync: false, ReadOnly: false})
	if err != nil {
		t.Fatalf("open jsonl: %v", err)
	}
	stores := []struct {
		label string
		store *Store
	}{
		{"memory", NewMemoryStore()},
		{"sqlite", sqlStore},
		{"jsonl", jsonlStore},
	}

	for _, tc := range stores {
		store := tc.store
		label := tc.label
		defer func(s *Store) { _ = s.Close(ctx) }(store)

		// Seed all op kinds
		if err := store.Write(ctx, func(tx *Tx) error {
			if _, err := tx.CreateConversation("conv-1", "deepseek-flash"); err != nil {
				return err
			}
			if _, err := tx.AppendEntry("conv-1", "pi.user", json.RawMessage(`{"text":"seed"}`)); err != nil {
				return err
			}
			if _, err := tx.PutDocument(ConversationScope, "conv-1", "pi.state", json.RawMessage(`{"v":1}`)); err != nil {
				return err
			}
			if _, _, err := tx.Submit("conv-1", "req-seed", "prompt", json.RawMessage(`{"k":1}`), ""); err != nil {
				return err
			}
			task := NewTask("seed", "init")
			task.ID = "task-seed"
			task.ConversationID = "conv-1"
			task.DedupKey = "dk-seed"
			if _, _, err := tx.CreateTask(task); err != nil {
				return err
			}
			_, _, err := tx.SendSignal("task-seed", "sig", "k1", json.RawMessage(`{"n":1}`))
			return err
		}); err != nil {
			t.Fatalf("%s seed: %v", label, err)
		}

		assertIntact := func() {
			if err := store.Read(ctx, func(r *Read) error {
				c, err := r.Conversation("conv-1")
				if err != nil || c.ProviderAffinity != "deepseek-flash" {
					t.Fatalf("%s conv-1: %+v (%v)", label, c, err)
				}
				if entries, err := r.Entries("conv-1", 1); err != nil || len(entries) != 1 {
					t.Fatalf("%s entries: %d (%v)", label, len(entries), err)
				}
				if doc, err := r.Document(ConversationScope, "conv-1", "pi.state"); err != nil || doc == nil || string(doc.State) != `{"v":1}` {
					t.Fatalf("%s pi.state: %+v (%v)", label, doc, err)
				}
				if doc, err := r.Document(ConversationScope, "conv-1", "pi.temp"); err != nil || doc != nil {
					t.Fatalf("%s pi.temp should be nil", label)
				}
				if subs, err := r.Submissions("conv-1"); err != nil || len(subs) != 1 {
					t.Fatalf("%s subs: %d (%v)", label, len(subs), err)
				}
				if d, err := r.TaskByDedup("", "dk-seed"); err != nil || d == nil {
					t.Fatalf("%s dk-seed missing", label)
				}
				if d, err := r.TaskByDedup("", "dk-aborted"); err != nil || d != nil {
					t.Fatalf("%s dk-aborted leaked", label)
				}
				if _, err := r.Conversation("conv-aborted"); err == nil {
					t.Fatalf("%s conv-aborted leaked", label)
				}
				pending, err := r.Signals("task-seed", false)
				if err != nil || len(pending) != 1 || string(pending[0].Payload) != `{"n":1}` {
					t.Fatalf("%s pending signals: %+v (%v)", label, pending, err)
				}
				return nil
			}); err != nil {
				t.Fatalf("%s assertIntact: %v", label, err)
			}
		}

		mutate := func(tx *Tx) error {
			if _, err := tx.CreateConversation("conv-aborted", "deepseek-pro"); err != nil {
				return err
			}
			if _, err := tx.AppendEntry("conv-1", "pi.assistant", json.RawMessage(`{"text":"rolled back"}`)); err != nil {
				return err
			}
			if _, err := tx.PutDocument(ConversationScope, "conv-1", "pi.state", json.RawMessage(`{"v":99}`)); err != nil {
				return err
			}
			if _, err := tx.PutDocument(ConversationScope, "conv-1", "pi.temp", json.RawMessage(`{"temp":true}`)); err != nil {
				return err
			}
			if _, _, err := tx.Submit("conv-1", "req-aborted", "prompt", json.RawMessage(`{"k":2}`), ""); err != nil {
				return err
			}
			task := NewTask("aborted", "init")
			task.ID = "task-aborted"
			task.ConversationID = "conv-1"
			task.DedupKey = "dk-aborted"
			if _, _, err := tx.CreateTask(task); err != nil {
				return err
			}
			sig, err := tx.ConsumeFirstSignal("task-seed", "sig")
			if err != nil || sig == nil {
				t.Fatalf("%s consume_first_signal failed: %+v %v", label, sig, err)
			}
			_, _, err = tx.SendSignal("task-seed", "sig", "k-aborted", json.RawMessage(`{"n":2}`))
			return err
		}

		assertIntact()
		if err := store.Write(ctx, func(tx *Tx) error {
			if err := mutate(tx); err != nil {
				return err
			}
			return NewError(ErrInvalid, "intentional abort")
		}); err == nil {
			t.Fatalf("%s expected error", label)
		}
		assertIntact()

		var panicked any
		func() {
			defer func() { panicked = recover() }()
			_ = store.Write(ctx, func(tx *Tx) error {
				if err := mutate(tx); err != nil {
					return err
				}
				panic("boom")
			})
		}()
		if panicked == nil {
			t.Fatalf("%s expected panic", label)
		}
		assertIntact()

		// 200 FIFO signals after rollbacks
		if err := store.Write(ctx, func(tx *Tx) error {
			for i := range 200 {
				if _, _, err := tx.SendSignal("task-seed", "fifo", "", json.RawMessage(fmt.Sprintf(`{"i":%d}`, i))); err != nil {
					return err
				}
			}
			for i := range 200 {
				sig, err := tx.ConsumeFirstSignal("task-seed", "fifo")
				if err != nil || sig == nil {
					t.Fatalf("%s fifo %d missing: %v", label, i, err)
				}
				want := fmt.Sprintf(`{"i":%d}`, i)
				if string(sig.Payload) != want {
					t.Fatalf("%s fifo %d = %s, want %s", label, i, string(sig.Payload), want)
				}
			}
			if extra, err := tx.ConsumeFirstSignal("task-seed", "fifo"); err != nil || extra != nil {
				t.Fatalf("%s expected no remaining fifo signal", label)
			}
			return nil
		}); err != nil {
			t.Fatalf("%s fifo write: %v", label, err)
		}
	}
}

// --- 5. Scheduler Parity Tests (from scheduler.rs & durable_parity.rs) ---

func TestSettleImmediatelyWakesSleepingTaskWithoutPolling(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	sched := NewScheduler(store, 4)
	defer sched.Close(ctx)

	sched.Register("waiter", "wait", func(_ context.Context, tc *TaskContext) (Transition, error) {
		if tc.Signal != nil && tc.Signal.SignalName == "pi.submission_settled" {
			return Complete(json.RawMessage(`{"woken":true}`)), nil
		}
		return WaitSignal("wait", nil, "pi.submission_settled"), nil
	})

	parent := NewTask("waiter", "wait")
	parent.ID = "parent-waiter"
	var subID string
	if err := store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("child-conv", "mock"); err != nil {
			return err
		}
		sub, _, err := tx.Submit("child-conv", "req-1", "prompt", json.RawMessage(`{"text":"hi"}`), parent.ID)
		if err != nil {
			return err
		}
		subID = sub.ID
		return nil
	}); err != nil {
		t.Fatalf("seed submission: %v", err)
	}
	if _, _, err := sched.Start(ctx, parent); err != nil {
		t.Fatalf("start parent: %v", err)
	}

	changes, unsub, err := store.SubscribeTasks()
	if err != nil {
		t.Fatalf("subscribe tasks: %v", err)
	}
	defer unsub()
	deadline := time.Now().Add(2 * time.Second)
	for {
		var status TaskStatus
		if err := store.Read(ctx, func(r *Read) error {
			tsk, err := r.Task("parent-waiter")
			if err != nil {
				return err
			}
			status = tsk.Status
			return nil
		}); err != nil {
			t.Fatalf("read parent: %v", err)
		}
		if status == TaskSleeping {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("parent failed to reach Sleeping (status=%s)", status)
		}
		select {
		case <-changes:
		case <-time.After(25 * time.Millisecond):
		}
	}

	t0 := time.Now()
	if err := store.Write(ctx, func(tx *Tx) error {
		_, err := tx.Settle(subID, SubmissionDone, json.RawMessage(`{"ok":1}`))
		return err
	}); err != nil {
		t.Fatalf("settle: %v", err)
	}
	done, err := sched.WaitTask(ctx, "parent-waiter", 2*time.Second)
	if err != nil {
		t.Fatalf("wait parent: %v", err)
	}
	if done.TerminalReason != "completed" || string(done.Result) != `{"woken":true}` {
		t.Fatalf("done = %+v", done)
	}
	if elapsed := time.Since(t0); elapsed >= time.Second {
		t.Fatalf("wakeup took too long: %v", elapsed)
	}
}

func TestSettleBeforeSleepWakesTaskImmediatelyUponSleeping(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	sched := NewScheduler(store, 4)
	defer sched.Close(ctx)

	ready := make(chan struct{}, 1)
	goCh := make(chan struct{}, 1)
	sched.Register("waiter", "wait", func(_ context.Context, tc *TaskContext) (Transition, error) {
		if tc.Signal != nil && tc.Signal.SignalName == "pi.submission_settled" {
			return Complete(json.RawMessage(`{"woken":true}`)), nil
		}
		ready <- struct{}{}
		<-goCh
		return WaitSignal("wait", nil, "pi.submission_settled"), nil
	})

	parent := NewTask("waiter", "wait")
	parent.ID = "parent-early"
	var subID string
	if err := store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("child-early", "mock"); err != nil {
			return err
		}
		sub, _, err := tx.Submit("child-early", "req-early", "prompt", json.RawMessage(`{"text":"hi"}`), parent.ID)
		if err != nil {
			return err
		}
		subID = sub.ID
		return nil
	}); err != nil {
		t.Fatalf("seed early: %v", err)
	}
	if _, _, err := sched.Start(ctx, parent); err != nil {
		t.Fatalf("start early: %v", err)
	}
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatalf("task did not start")
	}

	if err := store.Write(ctx, func(tx *Tx) error {
		_, err := tx.Settle(subID, SubmissionDone, json.RawMessage(`{"ok":1}`))
		return err
	}); err != nil {
		t.Fatalf("settle early: %v", err)
	}
	goCh <- struct{}{}

	done, err := sched.WaitTask(ctx, "parent-early", 2*time.Second)
	if err != nil {
		t.Fatalf("wait early: %v", err)
	}
	if done.TerminalReason != "completed" || string(done.Result) != `{"woken":true}` {
		t.Fatalf("done = %+v", done)
	}
}

func TestAbortTreeTerminatesChildrenBeforeParent(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	if err := store.Write(ctx, func(tx *Tx) error {
		for _, pair := range [][2]string{{"root", ""}, {"child", "root"}, {"grandchild", "child"}} {
			task := NewTask("work", "run")
			task.ID = pair[0]
			task.OwnerTaskID = pair[1]
			task.Status = TaskRunning
			if _, _, err := tx.CreateTask(task); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed tree: %v", err)
	}
	var order []string
	if err := store.Write(ctx, func(tx *Tx) error {
		var err error
		order, err = abortTree(tx, "root", "restart_limit")
		return err
	}); err != nil {
		t.Fatalf("abortTree: %v", err)
	}
	if !slices.Equal(order, []string{"grandchild", "child", "root"}) {
		t.Fatalf("abort order = %v, want [grandchild child root]", order)
	}
	if err := store.Read(ctx, func(r *Read) error {
		r1, _ := r.Task("root")
		r2, _ := r.Task("child")
		r3, _ := r.Task("grandchild")
		if r1.TerminalReason != "restart_limit" || r2.TerminalReason != "aborted" || r3.TerminalReason != "aborted" {
			t.Fatalf("reasons = (%s, %s, %s)", r1.TerminalReason, r2.TerminalReason, r3.TerminalReason)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify tree: %v", err)
	}
}

// --- 6. Full durable_parity.rs Port ---

func TestParityDeferredFKAndConcurrentSavepoints(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "failed.db")
	store, err := OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	docCh, unsub, err := store.SubscribeDocuments()
	if err != nil {
		t.Fatalf("subscribe docs: %v", err)
	}
	defer unsub()

	execRawSQLiteFile(t, dbPath, `
		CREATE TABLE allowed(kind TEXT PRIMARY KEY);
		CREATE TABLE check_commit(kind TEXT REFERENCES allowed(kind) DEFERRABLE INITIALLY DEFERRED);
		CREATE TRIGGER check_doc AFTER INSERT ON durable_document BEGIN INSERT INTO check_commit VALUES(NEW.doc_kind); END;
	`)

	if err := store.Write(ctx, func(tx *Tx) error {
		_, err := tx.PutDocument(ConversationScope, "c", "denied", json.RawMessage("null"))
		return err
	}); err == nil {
		t.Fatalf("expected deferred FK commit failure")
	}
	select {
	case ev := <-docCh:
		t.Fatalf("failed commit must not publish doc event: %+v", ev)
	default:
	}
	if err := store.Read(ctx, func(r *Read) error {
		doc, err := r.Document(ConversationScope, "c", "denied")
		if err != nil || doc != nil {
			t.Fatalf("denied doc must not exist: %+v (%v)", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify denied doc: %v", err)
	}
}

func TestParityGoStoreFixtureInteroperability(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "go.db")
	store, err := OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	// Exact contents of v/agent/tests/fixtures/go-store.sql
	execRawSQLiteFile(t, dbPath, `
INSERT INTO "durable_conversation" VALUES('from-go','','',0,4,8,'test-model','{}',1700000000000,1700000000000);
INSERT INTO "durable_conversation" VALUES('branch','p','from-go',2,1,3,'test-model','{}',1700000000000,1700000000000);
INSERT INTO "durable_document" VALUES('global','x','pi.governance',1,'{"budget":42}',1700000000000);
INSERT INTO "durable_entry" VALUES('from-go',1,'pi.user','{"n":1}',1700000000000);
INSERT INTO "durable_entry" VALUES('from-go',2,'pi.user','{"n":2}',1700000000000);
INSERT INTO "durable_entry" VALUES('from-go',3,'pi.user','{"n":3}',1700000000000);
INSERT INTO "durable_entry" VALUES('from-go',4,'pi.user','{"n":4}',1700000000000);
INSERT INTO "durable_entry" VALUES('from-go',5,'pi.user','{"n":5}',1700000000000);
INSERT INTO "durable_entry" VALUES('from-go',6,'pi.user','{"n":6}',1700000000000);
INSERT INTO "durable_entry" VALUES('from-go',7,'pi.compaction','{"level":"hard","baseHeadSeq":1,"fromSeq":1,"cutSeq":3,"summary":"three earlier turns"}',1700000000000);
INSERT INTO "durable_signal" VALUES('018bcfe5-6800-7d10-b197-d7cd2bde9d0f',1,'p','pi.submission_settled','question','{"conversationId":"from-go","requestId":"request","result":{"ok":true},"status":"done","submissionId":"question"}',0,0,1700000000000);
INSERT INTO "durable_submission" VALUES('question','from-go','request','prompt','done','{"text":"work"}','p','{"ok":true}',1700000000000,1700000000000);
INSERT INTO "durable_task" VALUES('p','from-go','','','answer',0,'sleeping','',0,5,'resumed','{}',0,'','[]','pi.submission_settled','{}','{}','',1700000000000,1700000000000);
	`)

	if err := store.Read(ctx, func(r *Read) error {
		branch, err := r.VisibleEntries("branch")
		if err != nil || len(branch) != 2 {
			t.Fatalf("branch visible = %d (%v)", len(branch), err)
		}
		root, err := r.VisibleEntries("from-go")
		if err != nil {
			return err
		}
		if got := entrySeqSlice(root); !slices.Equal(got, []int64{7, 4, 5, 6}) {
			t.Fatalf("root visible seqs = %v, want [7 4 5 6]", got)
		}
		doc, err := r.Document("global", "x", "pi.governance")
		if err != nil || doc == nil || string(doc.State) != `{"budget":42}` {
			t.Fatalf("governance doc = %+v (%v)", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("read go-store fixture: %v", err)
	}

	sched := NewScheduler(store, 1)
	defer sched.Close(ctx)
	sched.Register("answer", "resumed", func(hCtx context.Context, tc *TaskContext) (Transition, error) {
		if tc.Signal == nil || tc.Signal.SignalKey != "question" {
			return Fail("missing or wrong signal"), nil
		}
		if err := tc.Store.Write(hCtx, func(tx *Tx) error {
			_, err := tx.AppendEntry("from-go", "pi.assistant", json.RawMessage(`"reply"`))
			return err
		}); err != nil {
			return Transition{}, err
		}
		return Complete(json.RawMessage(`"answer"`)), nil
	})
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	done, err := sched.WaitTask(ctx, "p", testWait)
	if err != nil {
		t.Fatalf("wait p: %v", err)
	}
	if string(done.Result) != `"answer"` {
		t.Fatalf("p result = %s", string(done.Result))
	}
	if err := store.Read(ctx, func(r *Read) error {
		entries, err := r.Entries("from-go", 8)
		if err != nil || len(entries) != 1 || string(entries[0].Payload) != `"reply"` {
			t.Fatalf("entry 8 = %+v (%v)", entries, err)
		}
		sigs, err := r.Signals("p", true)
		if err != nil || len(sigs) != 1 || !sigs[0].Consumed {
			t.Fatalf("signals = %+v (%v)", sigs, err)
		}
		sub, err := r.SubmissionByRequest("from-go", "request")
		if err != nil || sub == nil || sub.ID != "question" {
			t.Fatalf("submission = %+v (%v)", sub, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify post-recovery: %v", err)
	}
}

func TestParityCircuitBreakerSkipsModelTaskAndEmitsOneAlert(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	for _, pair := range [][2]string{{"root", ""}, {"child", "root"}, {"grandchild", "child"}, {"model", ""}} {
		task := NewTask("work", "run")
		task.ID = pair[0]
		task.OwnerTaskID = pair[1]
		task.IsModelTask = pair[0] == "model"
		task.RestartCount = 4
		if pair[1] == "" {
			task.Status = TaskRunning
		} else {
			task.Status = TaskSleeping
		}
		if err := store.Write(ctx, func(tx *Tx) error {
			_, _, err := tx.CreateTask(task)
			return err
		}); err != nil {
			t.Fatalf("create %s: %v", pair[0], err)
		}
	}

	sched := NewScheduler(store, 2)
	defer sched.Close(ctx)
	sched.Register("work", "run", func(_ context.Context, _ *TaskContext) (Transition, error) {
		return Complete(json.RawMessage(`"resumed"`)), nil
	})
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	root, err := sched.WaitTask(ctx, "root", testWait)
	if err != nil || root.TerminalReason != "restart_limit" {
		t.Fatalf("root = %+v (%v)", root, err)
	}
	model, err := sched.WaitTask(ctx, "model", testWait)
	if err != nil || string(model.Result) != `"resumed"` {
		t.Fatalf("model = %+v (%v)", model, err)
	}
	if err := store.Read(ctx, func(r *Read) error {
		doc, err := r.Document("global", "inbox", "pi.inbox")
		if err != nil || doc == nil {
			t.Fatalf("inbox doc missing: %v", err)
		}
		var inbox inboxDocument
		if err := json.Unmarshal(doc.State, &inbox); err != nil {
			return err
		}
		if len(inbox.Items) != 1 {
			t.Fatalf("expected 1 inbox alert, got %d", len(inbox.Items))
		}
		return nil
	}); err != nil {
		t.Fatalf("verify inbox: %v", err)
	}
}

func TestParityCancellationWakesBlockedPhaseAndIgnoresLateCompletion(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	sched := NewScheduler(store, 1)
	started := make(chan struct{}, 1)
	sched.Register("io", "run", func(hCtx context.Context, tc *TaskContext) (Transition, error) {
		started <- struct{}{}
		select {
		case <-hCtx.Done():
		case <-time.After(testWait):
			t.Errorf("task context was not cancelled")
		}
		if !tc.IsCancelled() {
			t.Errorf("expected tc.IsCancelled() == true")
		}
		return Complete(json.RawMessage(`"late"`)), nil
	})
	task, _, err := sched.Start(ctx, NewTask("io", "run"))
	if err != nil {
		t.Fatalf("start io: %v", err)
	}
	select {
	case <-started:
	case <-time.After(testWait):
		t.Fatalf("io task did not start")
	}
	if err := sched.Abort(ctx, task.ID); err != nil {
		t.Fatalf("abort io: %v", err)
	}
	sched.Close(ctx)

	if err := store.Read(ctx, func(r *Read) error {
		final, err := r.Task(task.ID)
		if err != nil {
			return err
		}
		if final.TerminalReason != "aborted" || string(final.Result) == `"late"` {
			t.Fatalf("final task = %+v", final)
		}
		return nil
	}); err != nil {
		t.Fatalf("read final task: %v", err)
	}
}

func TestParityAdvancingClockWakesSleepersAndLeavesPoolFree(t *testing.T) {
	ctx := context.Background()
	clock := core.NewManualClock(10)
	store, err := OpenSQLiteMemoryStoreWithClock(ctx, clock.NowMS)
	if err != nil {
		t.Fatalf("open sqlite with clock: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	sched := NewScheduler(store, 1)
	defer sched.Close(ctx)

	entered := make(chan struct{}, 1)
	sched.Register("park", "wait", func(_ context.Context, _ *TaskContext) (Transition, error) {
		return WakeAfter("done", nil, 120000), nil
	})
	sched.Register("park", "done", func(_ context.Context, _ *TaskContext) (Transition, error) {
		return Complete(json.RawMessage(`"awoke"`)), nil
	})
	sched.Register("barrier", "done", func(_ context.Context, _ *TaskContext) (Transition, error) {
		entered <- struct{}{}
		return Complete(json.RawMessage("null")), nil
	})

	var ids []string
	for i := range 30 {
		tsk, _, err := sched.Start(ctx, NewTask("park", "wait"))
		if err != nil {
			t.Fatalf("start sleeper %d: %v", i, err)
		}
		ids = append(ids, tsk.ID)
	}
	last, _, err := sched.Start(ctx, NewTask("barrier", "done"))
	if err != nil {
		t.Fatalf("start barrier: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(testWait):
		t.Fatalf("barrier did not execute while sleepers parked")
	}
	if _, err := sched.WaitTask(ctx, last.ID, testWait); err != nil {
		t.Fatalf("wait barrier: %v", err)
	}
	if err := store.Read(ctx, func(r *Read) error {
		sleeping, err := r.TasksByStatus(TaskSleeping)
		if err != nil || len(sleeping) != 30 {
			t.Fatalf("sleeping = %d, want 30 (%v)", len(sleeping), err)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify 30 sleepers: %v", err)
	}

	clock.SetMS(120001)
	sched.Wake()
	for _, id := range ids {
		done, err := sched.WaitTask(ctx, id, testWait)
		if err != nil || string(done.Result) != `"awoke"` {
			t.Fatalf("sleeper %s = %+v (%v)", id, done, err)
		}
	}
}

func TestParityWALReadKeepsLastCommittedSnapshotDuringPairedWrite(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "wal.db")
	store, err := OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	if err := store.Write(ctx, func(tx *Tx) error {
		_, err := tx.PutDocument("global", "desk", "pi.agent", json.RawMessage(`"old"`))
		return err
	}); err != nil {
		t.Fatalf("seed old doc: %v", err)
	}

	started := make(chan struct{})
	allow := make(chan struct{})
	var writeErr error
	var wg sync.WaitGroup
	wg.Add(1)
	tg := core.NewTaskGroup(ctx)
	tg.Go("wal.writer", func(wCtx context.Context) {
		defer wg.Done()
		writeErr = store.Write(wCtx, func(tx *Tx) error {
			if _, err := tx.PutDocument("global", "desk", "pi.agent", json.RawMessage(`"new"`)); err != nil {
				return err
			}
			close(started)
			<-allow
			return nil
		})
	})

	select {
	case <-started:
	case <-time.After(testWait):
		t.Fatalf("writer did not start")
	}

	// Concurrent WAL reader sees "old" while write tx is open.
	if err := store.Read(ctx, func(r *Read) error {
		doc, err := r.Document("global", "desk", "pi.agent")
		if err != nil || doc == nil || string(doc.State) != `"old"` {
			t.Fatalf("during open write, reader saw %+v (%v), want \"old\"", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("wal concurrent read: %v", err)
	}

	close(allow)
	wg.Wait()
	tg.Shutdown(time.Second)
	if writeErr != nil {
		t.Fatalf("writer error: %v", writeErr)
	}

	if err := store.Read(ctx, func(r *Read) error {
		doc, err := r.Document("global", "desk", "pi.agent")
		if err != nil || doc == nil || string(doc.State) != `"new"` {
			t.Fatalf("after commit, reader saw %+v (%v), want \"new\"", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("post-commit read: %v", err)
	}
}

func TestParityDomainWriteSettlementAndTelemetryCommitOnly(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "domain.db")
	store, err := OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite file: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	execRawSQLiteFile(t, dbPath, `
		CREATE TABLE expected_result (id TEXT PRIMARY KEY);
		CREATE TABLE domain_result (id TEXT PRIMARY KEY REFERENCES expected_result(id) DEFERRABLE INITIALLY DEFERRED);
	`)

	sink := NewMemoryTelemetrySink()
	store.SetTelemetry(sink)

	var sub Submission
	if err := store.Write(ctx, func(tx *Tx) error {
		var err error
		sub, _, err = tx.Submit("issue-followup", "reply", "prompt", json.RawMessage(`{}`), "")
		return err
	}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(sink.Events()) != 1 {
		t.Fatalf("expected 1 telemetry event after submit, got %d", len(sink.Events()))
	}

	docCh, unsub, err := store.SubscribeDocuments()
	if err != nil {
		t.Fatalf("subscribe docs: %v", err)
	}
	defer unsub()

	settle := func() error {
		return store.Write(ctx, func(tx *Tx) error {
			if _, err := tx.DBTx().ExecVal(ctx, "INSERT INTO domain_result VALUES ('run')"); err != nil {
				return err
			}
			if _, err := tx.Settle(sub.ID, SubmissionDone, json.RawMessage(`"delivered"`)); err != nil {
				return err
			}
			_, err := tx.PutDocument("run", "run", "issue.report", json.RawMessage(`"report"`))
			return err
		})
	}

	// Fails on deferred FK commit -> no doc event, no telemetry flush, submission stays Queued.
	if err := settle(); err == nil {
		t.Fatalf("expected deferred FK failure")
	}
	select {
	case ev := <-docCh:
		t.Fatalf("unexpected doc event on rollback: %+v", ev)
	default:
	}
	if len(sink.Events()) != 1 {
		t.Fatalf("telemetry must not flush on rollback, got %d events", len(sink.Events()))
	}

	execRawSQLiteFile(t, dbPath, `INSERT INTO expected_result VALUES ('run');`)
	if err := settle(); err != nil {
		t.Fatalf("settle after FK satisfied: %v", err)
	}
	select {
	case ev := <-docCh:
		if string(ev.Document.State) != `"report"` {
			t.Fatalf("doc event state = %s", string(ev.Document.State))
		}
	default:
		t.Fatalf("expected committed doc event")
	}
	if len(sink.Events()) != 2 {
		t.Fatalf("expected 2 telemetry events after commit, got %d", len(sink.Events()))
	}
}

// --- 7. Scheduler Memo, Checkpoint, NextPhase, Cancel, Panic, Step, RunUntilIdle ---

func TestSchedulerMemoCheckpointStepRunUntilIdleCancelAndPanic(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	defer func() { _ = store.Close(ctx) }()

	sink := NewMemoryTelemetrySink()
	store.SetTelemetry(sink)

	sched := NewScheduler(store, 2)
	defer sched.Close(ctx)

	var memoCalls atomic.Int32
	sched.Register("pipe", "step1", func(hCtx context.Context, tc *TaskContext) (Transition, error) {
		val1, err := tc.Memo(hCtx, "expensive", func(context.Context) (json.RawMessage, error) {
			memoCalls.Add(1)
			return json.RawMessage(`{"computed":42}`), nil
		})
		if err != nil {
			return Transition{}, err
		}
		val2, err := tc.Memo(hCtx, "expensive", func(context.Context) (json.RawMessage, error) {
			memoCalls.Add(1)
			return json.RawMessage(`{"computed":999}`), nil
		})
		if err != nil {
			return Transition{}, err
		}
		if string(val1) != `{"computed":42}` || string(val2) != `{"computed":42}` {
			return Fail("memo mismatch"), nil
		}
		if _, err := tc.Memo(hCtx, wokenMemoKey, func(context.Context) (json.RawMessage, error) {
			return json.RawMessage("1"), nil
		}); !IsKind(err, ErrInvalid) {
			return Fail("expected ErrInvalid for reserved memo key"), nil
		}
		if err := tc.Checkpoint(hCtx, json.RawMessage(`{"progress":50}`)); err != nil {
			return Transition{}, err
		}
		return NextPhase("step2", json.RawMessage(`{"progress":100}`)), nil
	})
	sched.Register("pipe", "step2", func(_ context.Context, tc *TaskContext) (Transition, error) {
		return Complete(tc.Task.Checkpoint), nil
	})
	sched.Register("panicker", "boom", func(_ context.Context, _ *TaskContext) (Transition, error) {
		panic("handler exploded")
	})
	sched.Register("canceller", "stop", func(_ context.Context, _ *TaskContext) (Transition, error) {
		return Cancel("user_cancelled"), nil
	})

	// Test Step & RunUntilIdle
	tPipe := NewTask("pipe", "step1")
	tPipe.ID = "pipe-1"
	if err := store.Write(ctx, func(tx *Tx) error {
		_, _, err := tx.CreateTask(tPipe)
		return err
	}); err != nil {
		t.Fatalf("seed pipe-1: %v", err)
	}
	claimed, err := sched.Step(ctx)
	if err != nil || claimed != 1 {
		t.Fatalf("Step 1 = (%d, %v), want (1, nil)", claimed, err)
	}
	if err := sched.RunUntilIdle(ctx); err != nil {
		t.Fatalf("RunUntilIdle: %v", err)
	}
	if memoCalls.Load() != 1 {
		t.Fatalf("memo compute called %d times, want 1", memoCalls.Load())
	}
	if err := store.Read(ctx, func(r *Read) error {
		got, err := r.Task("pipe-1")
		if err != nil {
			return err
		}
		if got.Status != TaskTerminal || string(got.Result) != `{"progress":100}` {
			t.Fatalf("pipe-1 = %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatalf("read pipe-1: %v", err)
	}

	// Test panic conversion -> Fail("phase panicked")
	pTask, _, err := sched.Start(ctx, NewTask("panicker", "boom"))
	if err != nil {
		t.Fatalf("start panicker: %v", err)
	}
	pDone, err := sched.WaitTask(ctx, pTask.ID, testWait)
	if err != nil {
		t.Fatalf("wait panicker: %v", err)
	}
	if pDone.TerminalReason != "failed" || !strings.HasPrefix(pDone.ErrorText, "phase panicked:") || !strings.Contains(pDone.ErrorText, "handler exploded") {
		t.Fatalf("panicker = %+v", pDone)
	}

	// Test TransitionCancel
	cTask, _, err := sched.Start(ctx, NewTask("canceller", "stop"))
	if err != nil {
		t.Fatalf("start canceller: %v", err)
	}
	cDone, err := sched.WaitTask(ctx, cTask.ID, testWait)
	if err != nil {
		t.Fatalf("wait canceller: %v", err)
	}
	if cDone.TerminalReason != "user_cancelled" {
		t.Fatalf("canceller reason = %q, want user_cancelled", cDone.TerminalReason)
	}

	// Verify checkpoint and phase telemetry events were emitted.
	events := sink.Events()
	hasCheckpoint, hasPhasePanic := false, false
	for _, ev := range events {
		if ev.Event == TelemetryEventCheckpoint && ev.TaskID == "pipe-1" {
			hasCheckpoint = true
		}
		if ev.Event == TelemetryEventPhase && ev.TaskID == pTask.ID && ev.ErrorKind != nil && *ev.ErrorKind == "phase_panicked" {
			hasPhasePanic = true
		}
	}
	if !hasCheckpoint || !hasPhasePanic {
		t.Fatalf("missing expected telemetry events (checkpoint=%v panic=%v): %+v", hasCheckpoint, hasPhasePanic, events)
	}
}

// --- 8. TaskGraph, ExportConversation, PruneExpiredBatch, and JsonlTelemetrySink ---

func TestTaskGraphAndExportAndPruneAndJsonlTelemetry(t *testing.T) {
	ctx := context.Background()
	src, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = src.Close(ctx) }()

	// Seed root + child conversation + tasks + signals + docs + submissions
	if err := src.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("root-conv", "deepseek-flash"); err != nil {
			return err
		}
		for i := 1; i <= 4; i++ {
			if _, err := tx.AppendEntry("root-conv", "pi.user", json.RawMessage(fmt.Sprintf(`{"n":%d}`, i))); err != nil {
				return err
			}
		}
		if _, err := tx.PutDocument(ConversationScope, "root-conv", "pi.state", json.RawMessage(`{"s":1}`)); err != nil {
			return err
		}
		if _, err := tx.PutDocument(ConversationScope, "root-conv", "pi.skip", json.RawMessage(`{"s":2}`)); err != nil {
			return err
		}
		sub, _, err := tx.Submit("root-conv", "r1", "prompt", json.RawMessage(`{"p":1}`), "")
		if err != nil {
			return err
		}
		if _, err := tx.Settle(sub.ID, SubmissionDone, json.RawMessage(`{"ok":true}`)); err != nil {
			return err
		}

		rootTask := NewTask("agent", "run")
		rootTask.ID = "t-root"
		rootTask.ConversationID = "root-conv"
		rootTask.Status = TaskRunning
		if _, _, err := tx.CreateTask(rootTask); err != nil {
			return err
		}
		childTask := NewTask("subagent", "run")
		childTask.ID = "t-child"
		childTask.OwnerTaskID = "t-root"
		childTask.ConversationID = "root-conv"
		childTask.Status = TaskTerminal
		childTask.TerminalReason = "completed"
		if _, _, err := tx.CreateTask(childTask); err != nil {
			return err
		}
		if _, err := tx.CreateOwnedConversation("sub-conv", "deepseek-pro", "t-child"); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("sub-conv", "pi.user", json.RawMessage(`{"sub":true}`)); err != nil {
			return err
		}
		subTask := NewTask("subwork", "run")
		subTask.ID = "t-subwork"
		subTask.ConversationID = "sub-conv"
		subTask.Status = TaskTerminal
		subTask.TerminalReason = "aborted"
		if _, _, err := tx.CreateTask(subTask); err != nil {
			return err
		}
		if _, _, err := tx.SendSignal("t-root", "ping", "k1", json.RawMessage(`{"v":1}`)); err != nil {
			return err
		}
		_, err = tx.ConsumeFirstSignal("t-root", "ping")
		return err
	}); err != nil {
		t.Fatalf("seed graph/export: %v", err)
	}

	// TaskGraph rooted at root-conv should discover t-root, t-child, and t-subwork via owned sub-conv.
	graph, err := src.TaskGraph(ctx, "root-conv")
	if err != nil {
		t.Fatalf("TaskGraph: %v", err)
	}
	if graph.RootConversationID == nil || *graph.RootConversationID != "root-conv" {
		t.Fatalf("unexpected rootConversationID: %v", graph.RootConversationID)
	}
	if len(graph.Nodes) != 3 {
		t.Fatalf("expected 3 graph nodes, got %d: %+v", len(graph.Nodes), graph.Nodes)
	}

	// Full closure export to MemoryStore with document filter skipping pi.skip.
	destMem := NewMemoryStore()
	defer func() { _ = destMem.Close(ctx) }()
	manifest, err := src.ExportConversationFiltered(ctx, "root-conv", destMem, DefaultExportOptions(), func(doc Document, _ bool) (*Document, error) {
		if doc.DocKind == "pi.skip" {
			return nil, nil
		}
		return &doc, nil
	})
	if err != nil {
		t.Fatalf("ExportConversationFiltered: %v", err)
	}
	if manifest.ConversationsExported != 2 || manifest.EntriesExported != 5 || manifest.DocumentsExported != 1 || manifest.TasksExported != 3 || manifest.SignalsExported != 1 || manifest.SubmissionsExported != 1 {
		t.Fatalf("unexpected full export manifest: %+v", manifest)
	}

	// Sliced export at_seq = 2 to JSONL directory.
	cut := int64(2)
	jsonlOut := filepath.Join(t.TempDir(), "export-slice")
	sliceManifest, err := src.ExportConversationJSONLFiltered(ctx, "root-conv", jsonlOut, ExportOptions{
		AtSeq:           &cut,
		IncludeChildren: true,
		Fsync:           false,
	}, nil)
	if err != nil {
		t.Fatalf("ExportConversationJSONLFiltered: %v", err)
	}
	if sliceManifest.ConversationsExported != 1 || sliceManifest.EntriesExported != 2 || sliceManifest.TasksExported != 0 {
		t.Fatalf("unexpected slice manifest: %+v", sliceManifest)
	}

	// PruneExpiredBatch on SQLite and MemoryStore.
	for _, s := range []*Store{src, destMem} {
		// Force stale timestamps by pruning with future cutoff.
		future := NowMS() + 60_000
		report, err := s.PruneExpiredBatch(ctx, future, 100)
		if err != nil {
			t.Fatalf("%s PruneExpiredBatch: %v", s.BackendKind(), err)
		}
		if report.Signals != 1 || report.Submissions != 1 || report.Tasks < 2 {
			t.Fatalf("%s unexpected prune report: %+v", s.BackendKind(), report)
		}
	}

	// JsonlTelemetrySink + ReadTelemetryJSONL with torn trailing line.
	telPath := filepath.Join(t.TempDir(), "telemetry.jsonl")
	telSink, err := OpenJsonlTelemetrySink(telPath)
	if err != nil {
		t.Fatalf("OpenJsonlTelemetrySink: %v", err)
	}
	telSink.Record(NewEntryTelemetry("c1", 1, "pi.user", 1000))
	telSink.Record(NewCheckpointTelemetry("t1", "run", 1001))
	if err := telSink.Close(); err != nil {
		t.Fatalf("close telemetry sink: %v", err)
	}
	appendFile(t, telPath, `{"event":"pi.durable.entry","conversationId":"torn`)
	readEvents, err := ReadTelemetryJSONL(telPath)
	if err != nil {
		t.Fatalf("ReadTelemetryJSONL: %v", err)
	}
	if len(readEvents) != 2 || readEvents[0].EventName() != TelemetryEventEntry || readEvents[1].EventName() != TelemetryEventCheckpoint {
		t.Fatalf("unexpected telemetry events: %+v", readEvents)
	}
}

func TestParityEarlyAndLateSignalsSingleWorkerReuse(t *testing.T) {
	ctx := context.Background()
	store, err := OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	sched := NewScheduler(store, 1)
	defer sched.Close(ctx)

	sched.Register("talk", "wait", func(_ context.Context, _ *TaskContext) (Transition, error) {
		return WaitSignal("continue", json.RawMessage(`{"read":true}`), "answer"), nil
	})
	sched.Register("talk", "continue", func(_ context.Context, tc *TaskContext) (Transition, error) {
		if tc.Signal == nil {
			return Fail("missing signal"), nil
		}
		return Complete(tc.Signal.Payload), nil
	})
	sched.Register("check", "run", func(_ context.Context, _ *TaskContext) (Transition, error) {
		return Complete(json.RawMessage("null")), nil
	})

	// Early signals (before task starts) are ordered FIFO and deduplicated by key.
	t1 := NewTask("talk", "wait")
	if _, _, err := sched.SendSignal(ctx, t1.ID, "answer", "a", json.RawMessage("1")); err != nil {
		t.Fatalf("send signal a: %v", err)
	}
	if _, dup, err := sched.SendSignal(ctx, t1.ID, "answer", "a", json.RawMessage("3")); err != nil || !dup {
		t.Fatalf("expected dup signal a, got dup=%v err=%v", dup, err)
	}
	if _, _, err := sched.SendSignal(ctx, t1.ID, "answer", "b", json.RawMessage("2")); err != nil {
		t.Fatalf("send signal b: %v", err)
	}
	if _, _, err := sched.Start(ctx, t1); err != nil {
		t.Fatalf("start t1: %v", err)
	}
	done1, err := sched.WaitTask(ctx, t1.ID, testWait)
	if err != nil || string(done1.Result) != "1" {
		t.Fatalf("t1 = %+v (%v)", done1, err)
	}
	if err := store.Read(ctx, func(r *Read) error {
		rem, err := r.Signals(t1.ID, false)
		if err != nil || len(rem) != 1 {
			t.Fatalf("remaining signals = %d (%v)", len(rem), err)
		}
		return nil
	}); err != nil {
		t.Fatalf("read signals: %v", err)
	}

	// Late signal: single worker is reused by another task while t2 is parked Sleeping.
	t2 := NewTask("talk", "wait")
	if _, _, err := sched.Start(ctx, t2); err != nil {
		t.Fatalf("start t2: %v", err)
	}
	probe, _, err := sched.Start(ctx, NewTask("check", "run"))
	if err != nil {
		t.Fatalf("start probe: %v", err)
	}
	if _, err := sched.WaitTask(ctx, probe.ID, testWait); err != nil {
		t.Fatalf("wait probe: %v", err)
	}
	if err := store.Read(ctx, func(r *Read) error {
		cur, err := r.Task(t2.ID)
		if err != nil || cur.Status != TaskSleeping {
			t.Fatalf("t2 status = %s (%v), want sleeping", cur.Status, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify t2 sleeping: %v", err)
	}
	if _, _, err := sched.SendSignal(ctx, t2.ID, "answer", "", json.RawMessage("4")); err != nil {
		t.Fatalf("send late signal: %v", err)
	}
	done2, err := sched.WaitTask(ctx, t2.ID, testWait)
	if err != nil || string(done2.Result) != "4" {
		t.Fatalf("t2 = %+v (%v)", done2, err)
	}
}

func TestParityKilledRunningPhaseReopensFromCheckpoint(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "crash.db")

	// First run: task enters Running, persists Checkpoint + durable Document, then process crashes (store closed while Running).
	s1, err := OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open s1: %v", err)
	}
	sched1 := NewScheduler(s1, 1)
	checkpointed := make(chan struct{}, 1)
	sched1.Register("work", "run", func(hCtx context.Context, tc *TaskContext) (Transition, error) {
		if err := tc.Checkpoint(hCtx, json.RawMessage(`{"survived":true}`)); err != nil {
			return Transition{}, err
		}
		if err := tc.Store.Write(hCtx, func(tx *Tx) error {
			_, err := tx.PutDocument(ConversationScope, "c", "pi.live", json.RawMessage(`"durable"`))
			return err
		}); err != nil {
			return Transition{}, err
		}
		checkpointed <- struct{}{}
		<-hCtx.Done()
		return Fail("killed"), nil
	})
	crashTask := NewTask("work", "run")
	crashTask.ID = "crash-task"
	if _, _, err := sched1.Start(ctx, crashTask); err != nil {
		t.Fatalf("start crash-task: %v", err)
	}
	select {
	case <-checkpointed:
	case <-time.After(testWait):
		t.Fatalf("crash-task did not checkpoint")
	}
	// Simulate crash: close scheduler (cancels worker before advance) and close DB.
	sched1.Close(ctx)
	if err := s1.Close(ctx); err != nil {
		t.Fatalf("close s1: %v", err)
	}

	// Second run: reopen DB, verify Running status & durable doc, recover, verify restart_count == 1 and checkpoint preserved.
	s2, err := OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open s2: %v", err)
	}
	defer func() { _ = s2.Close(ctx) }()

	if err := s2.Read(ctx, func(r *Read) error {
		interrupted, err := r.Task("crash-task")
		if err != nil || interrupted.Status != TaskRunning {
			t.Fatalf("interrupted = %+v (%v), want Running", interrupted, err)
		}
		doc, err := r.Document(ConversationScope, "c", "pi.live")
		if err != nil || doc == nil || string(doc.State) != `"durable"` {
			t.Fatalf("pi.live = %+v (%v)", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect interrupted state: %v", err)
	}

	sched2 := NewScheduler(s2, 1)
	defer sched2.Close(ctx)
	sched2.Register("work", "run", func(_ context.Context, tc *TaskContext) (Transition, error) {
		if tc.Task.RestartCount != 1 {
			return Fail(fmt.Sprintf("restart_count = %d, want 1", tc.Task.RestartCount)), nil
		}
		return Complete(tc.Task.Checkpoint), nil
	})
	if err := sched2.Recover(ctx); err != nil {
		t.Fatalf("recover s2: %v", err)
	}
	done, err := sched2.WaitTask(ctx, "crash-task", testWait)
	if err != nil || string(done.Result) != `{"survived":true}` {
		t.Fatalf("recovered crash-task = %+v (%v)", done, err)
	}
}

func appendFile(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open %s for append: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(content); err != nil {
		t.Fatalf("append %s: %v", path, err)
	}
}

func execRawSQLiteFile(t *testing.T, path, script string) {
	t.Helper()
	raw, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", filepath.ToSlash(path)))
	if err != nil {
		t.Fatalf("open raw sqlite %s: %v", path, err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(script); err != nil {
		t.Fatalf("exec raw sqlite script: %v", err)
	}
}

func TestInvokeHandlerSafeCapturesPanicAndStack(t *testing.T) {
	var logBuf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelError})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	tc := &TaskContext{
		Task: Task{
			ID:        "task-panic-1",
			PhaseName: "explode",
		},
	}
	_, err, panicked := invokeHandlerSafe(context.Background(), tc, func(context.Context, *TaskContext) (Transition, error) {
		panic("unexpected nil dereference in phase")
	})
	if !panicked {
		t.Fatal("expected panicked=true")
	}
	if err == nil {
		t.Fatal("expected non-nil error containing panic details")
	}
	errMsg := err.Error()
	if !strings.Contains(errMsg, "unexpected nil dereference in phase") {
		t.Fatalf("error missing panic message: %q", errMsg)
	}
	if !strings.Contains(errMsg, "TestInvokeHandlerSafeCapturesPanicAndStack") {
		t.Fatalf("error missing stack frame: %q", errMsg)
	}
	logged := logBuf.String()
	if !strings.Contains(logged, "durable phase panicked") ||
		!strings.Contains(logged, "task-panic-1") ||
		!strings.Contains(logged, "unexpected nil dereference in phase") ||
		!strings.Contains(logged, "TestInvokeHandlerSafeCapturesPanicAndStack") {
		t.Fatalf("slog output missing panic details or stack: %q", logged)
	}
}
