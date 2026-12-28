package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/store"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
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

func TestFreshMigrationsMatchCanonicalSchemaAndManifest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()

	database, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Verify exact table count in ExpectedFullSchema (34 business + 2 kit + 6 durable = 42).
	expected := store.ExportExpectedFullSchema()
	if len(expected) != 42 {
		t.Fatalf("expected 42 tables in ExpectedFullSchema, got %d", len(expected))
	}

	// Cross-check against baseline schema_manifest.json from tests/compat/fixtures/.
	manifestPath := filepath.Join("..", "..", "tests", "compat", "fixtures", "schema_manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read schema_manifest.json: %v", err)
	}
	var manifest schemaManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("unmarshal schema_manifest.json: %v", err)
	}

	pool := store.ExportDatabasePool(database)
	ftsPrefixes := []string{"channel_message_fts", "memory_fts", "attachment_fts"}
	existing, err := db.ListExistingTables(ctx, pool, ftsPrefixes)
	if err != nil {
		t.Fatalf("ListExistingTables: %v", err)
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existing)
	if err != nil {
		t.Fatalf("LoadActualColumns: %v", err)
	}

	// Verify schema_migrations recorded all 6 ordered migrations.
	verRows, err := pool.Reader().QueryVal(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	var gotVersions []string
	for verRows.Next() {
		var v string
		_ = verRows.Scan(&v)
		gotVersions = append(gotVersions, v)
	}
	_ = verRows.Close()
	wantVersions := []string{"0001_init", "0002_drop_channel_agent_binding", "0003_vivian_agent_profile", "0004_session_archive", "0005_projects_table", "0006_bot_dual_mailbox"}
	if !slices.Equal(gotVersions, wantVersions) {
		t.Fatalf("schema_migrations versions = %v, want %v", gotVersions, wantVersions)
	}

	retiredTables := map[string]bool{
		"pull":             true,
		"session_run":      true,
		"session_inbox":    true,
		"channel_policy":   true,
		"outbox_item":      true,
		"connector_outbox": true,
	}

	// Verify every retained baseline table & column exists in migrated DB.
	totalCols := 0
	for tblName, mt := range manifest.Tables {
		if retiredTables[tblName] {
			if _, ok := existing[tblName]; ok {
				t.Errorf("retired table %q still exists in migrated DB", tblName)
			}
			continue
		}
		if _, ok := existing[tblName]; !ok {
			t.Errorf("missing baseline table %q in migrated DB", tblName)
			continue
		}
		gotCols := actualCols[tblName]
		totalCols += len(gotCols)
		switch tblName {
		case "channel":
			mt.Columns = append(
				mt.Columns,
				manifestColumn{Name: "visibility"},
				manifestColumn{Name: "machine_id"},
				manifestColumn{Name: "permission_mode"},
				manifestColumn{Name: "issue_id"},
			)
		case "channel_participant":
			cols := make([]manifestColumn, 0, len(mt.Columns))
			for _, col := range mt.Columns {
				switch col.Name {
				case "is_home":
					continue
				case "agent_id":
					cols = append(cols, manifestColumn{Name: "bot_id"})
				default:
					cols = append(cols, col)
				}
			}
			mt.Columns = append(cols, manifestColumn{Name: "reply_policy"})
		case "session":
			cols := make([]manifestColumn, 0, len(mt.Columns)+5)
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
				manifestColumn{Name: "archived_at"},
				manifestColumn{Name: "pending_action"},
				manifestColumn{Name: "pending_request_id"},
			)
		}
		if len(gotCols) != len(mt.Columns) {
			t.Errorf("table %q column count mismatch: got=%d want=%d", tblName, len(gotCols), len(mt.Columns))
			continue
		}
		gotSet := make(map[string]struct{}, len(gotCols))
		for _, gc := range gotCols {
			gotSet[gc.Name] = struct{}{}
		}
		for _, mc := range mt.Columns {
			if _, ok := gotSet[mc.Name]; !ok {
				t.Errorf("table %q missing column %q", tblName, mc.Name)
			}
		}
	}
	for _, added := range []string{"bot", "inbox", "outbox"} {
		if _, ok := existing[added]; !ok {
			t.Errorf("missing added Wave 2 table %q in migrated DB", added)
		}
	}
	var retiredCols int
	for tbl := range retiredTables {
		retiredCols += len(manifest.Tables[tbl].Columns)
	}
	wantRetainedCols := manifest.TotalColumns - retiredCols + 9
	if totalCols != wantRetainedCols {
		t.Errorf("retained column count mismatch: got=%d expected=%d", totalCols, wantRetainedCols)
	}

	// Verify every retained named index exists in migrated DB.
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

	var retiredIdx int
	for tblName, mt := range manifest.Tables {
		if retiredTables[tblName] {
			retiredIdx += len(mt.Indexes)
			continue
		}
		for _, mi := range mt.Indexes {
			if _, ok := gotIndexes[mi.Name]; !ok {
				t.Errorf("missing index %q on table %q", mi.Name, tblName)
			}
		}
	}
	const extraGoIndexes = 23
	wantIndexes := manifest.TotalIndexes - retiredIdx + extraGoIndexes
	if len(gotIndexes) != wantIndexes {
		t.Errorf("total named index count mismatch: got=%d expected=%d", len(gotIndexes), wantIndexes)
	}

	// Verify all 9 FTS5 sync triggers exist.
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
			t.Errorf("missing trigger %q", tr)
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

func TestMountSeededDatabaseZeroDrift(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "server.db")

	rawPool, err := db.OpenSQLiteSplit(ctx, dbPath, db.WriterSQLiteConfig(dbPath).WithServerPragmas(), db.ReaderSQLiteConfig(dbPath, 1).WithServerPragmas())
	if err != nil {
		t.Fatalf("initial OpenSQLiteSplit: %v", err)
	}
	migs := sqlitedb.Migrations()
	if _, err := db.RunMigrations(ctx, rawPool, store.MigrationsTable, migs[:len(migs)-1], 1700000000); err != nil {
		_ = rawPool.Close()
		t.Fatalf("run pre-0006 migrations: %v", err)
	}
	seedSQL, err := os.ReadFile(filepath.Join("..", "..", "tests", "compat", "fixtures", "server_seed.sql"))
	if err != nil {
		_ = rawPool.Close()
		t.Fatalf("read server_seed.sql: %v", err)
	}
	if err := rawPool.ExecScript(ctx, string(seedSQL)); err != nil {
		_ = rawPool.Close()
		t.Fatalf("apply server_seed.sql: %v", err)
	}
	_ = rawPool.Close()

	// Re-mount via store.OpenAt -> migrations must be idempotent and VerifySchema must pass with 0 drift.
	database, err := store.OpenAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenAt on seeded server.db failed: %v", err)
	}
	defer func() { _ = database.Close() }()

	var noteCount, issueCount, durableTaskCount int64
	_ = store.ExportDatabasePool(database).Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM note`).Scan(&noteCount)
	_ = store.ExportDatabasePool(database).Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM issue`).Scan(&issueCount)
	_ = store.ExportDatabasePool(database).Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM durable_task`).Scan(&durableTaskCount)
	if noteCount == 0 || issueCount == 0 || durableTaskCount == 0 {
		t.Fatalf("expected non-zero seeded rows, got note=%d issue=%d durable_task=%d", noteCount, issueCount, durableTaskCount)
	}
}

func TestVerifySchemaRejectsDriftAndAheadOfBinaryMigrations(t *testing.T) {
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
	rep := store.ExportSchemaMismatch(err)
	if rep == nil {
		t.Fatalf("expected SchemaMismatch error, got %v", err)
	}
	if len(rep.Drifts) != 1 || rep.Drifts[0].Table != "issue" || len(rep.Drifts[0].MissingColumns) != 1 || rep.Drifts[0].MissingColumns[0] != "machine_id" {
		t.Fatalf("unexpected drift report: %+v", rep)
	}
	detail := rep.FormatDetail()
	if !strings.Contains(detail, "machine_id") || !strings.Contains(detail, store.InitMigrationVersion) {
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
	rep2 := store.ExportSchemaMismatch(err)
	if rep2 == nil || len(rep2.Drifts) != 1 || rep2.Drifts[0].Table != "issue_comment" || !rep2.Drifts[0].MissingTable {
		t.Fatalf("expected missing issue_comment drift, got %v (%+v)", err, rep2)
	}

	// 3. Ahead-of-binary unknown migration in schema_migrations.
	dir3 := t.TempDir()
	dbPath3 := filepath.Join(dir3, "server.db")
	d3, err := store.OpenAt(ctx, dbPath3)
	if err != nil {
		t.Fatalf("OpenAt: %v", err)
	}
	_ = d3.Close()

	raw3, err := db.OpenSQLiteFile(ctx, dbPath3)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if err := raw3.ExecScript(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES ('0099_future_feature', 1800000000);`); err != nil {
		t.Fatalf("insert future migration: %v", err)
	}
	_ = raw3.Close()

	_, err = store.OpenAt(ctx, dbPath3)
	rep3 := store.ExportSchemaMismatch(err)
	if rep3 == nil || len(rep3.UnknownMigrations) != 1 || rep3.UnknownMigrations[0] != "0099_future_feature" {
		t.Fatalf("expected ahead-of-binary SchemaMismatch, got %v (%+v)", err, rep3)
	}
	if !strings.Contains(rep3.Error(), "ahead of this binary") || !strings.Contains(rep3.FormatDetail(), "0099_future_feature") {
		t.Fatalf("unexpected ahead-of-binary report:\nerr=%s\ndetail=%s", rep3.Error(), rep3.FormatDetail())
	}
}

func TestLegacySeaQLHandoffAndVacuumBackupRotation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "server.db")

	// Seed a DB simulating an existing alpha DB on legacy seaql_server_migrations (0014, before 0015/0016).
	rawPool, err := db.OpenSQLiteSplit(ctx, dbPath, db.WriterSQLiteConfig(dbPath).WithServerPragmas(), db.ReaderSQLiteConfig(dbPath, 1).WithServerPragmas())
	if err != nil {
		t.Fatalf("OpenSQLiteSplit: %v", err)
	}
	if _, err := db.RunMigrations(ctx, rawPool, store.MigrationsTable, sqlitedb.Migrations()[:1], 1700000000); err != nil {
		_ = rawPool.Close()
		t.Fatalf("run 0001_init: %v", err)
	}
	if err := rawPool.ExecScript(ctx, `
		INSERT INTO channel (id, type, is_default, created_at, name) VALUES ('general', 'channel', 1, 100, 'general');
		DROP TABLE schema_migrations;
		CREATE TABLE seaql_server_migrations (version TEXT NOT NULL PRIMARY KEY, applied_at BIGINT NOT NULL);
		CREATE TABLE seaql_migrations (version TEXT NOT NULL PRIMARY KEY, applied_at BIGINT NOT NULL);
		INSERT INTO seaql_server_migrations VALUES ('m20261203_000001_baseline', 1700000000);
		INSERT INTO seaql_server_migrations VALUES ('m20261216_000002_full_structural_upgrade', 1700000001);
		INSERT INTO seaql_migrations VALUES ('m20261124_000001_create_durable_tables', 1700000000);
	`); err != nil {
		_ = rawPool.Close()
		t.Fatalf("seed legacy seaql history: %v", err)
	}
	_ = rawPool.Close()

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
		t.Fatalf("handoff legacy seaql DB failed: %v", err)
	}
	defer func() { _ = upgraded.Close() }()

	// Verify schema_migrations adopted 0001_init and ran 0002 + 0003, dropping channel_agent_binding and seaql_*.
	verRows, err := store.ExportDatabasePool(upgraded).Reader().QueryVal(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	var gotVersions []string
	for verRows.Next() {
		var v string
		_ = verRows.Scan(&v)
		gotVersions = append(gotVersions, v)
	}
	_ = verRows.Close()
	wantVersions := []string{"0001_init", "0002_drop_channel_agent_binding", "0003_vivian_agent_profile", "0004_session_archive", "0005_projects_table", "0006_bot_dual_mailbox"}
	if !slices.Equal(gotVersions, wantVersions) {
		t.Fatalf("expected %v in schema_migrations, got %v", wantVersions, gotVersions)
	}
	var legacyCnt int
	if err := store.ExportDatabasePool(upgraded).Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('seaql_server_migrations', 'seaql_migrations', 'channel_agent_binding')`).Scan(&legacyCnt); err != nil || legacyCnt != 0 {
		t.Fatalf("expected legacy seaql tables and channel_agent_binding dropped, got %d (err=%v)", legacyCnt, err)
	}
	var chName string
	if err := store.ExportDatabasePool(upgraded).Reader().QueryRowVal(ctx, `SELECT name FROM channel WHERE id='general'`).Scan(&chName); err != nil || chName != "general" {
		t.Fatalf("expected channel preserved, got %q (err=%v)", chName, err)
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

	// Also verify legacy seaql_server_migrations with an unknown newer version is rejected clearly.
	dirAhead := t.TempDir()
	aheadPath := filepath.Join(dirAhead, "server.db")
	dAhead, err := store.OpenAt(ctx, aheadPath)
	if err != nil {
		t.Fatalf("OpenAt ahead setup: %v", err)
	}
	if err := store.ExportDatabasePool(dAhead).ExecScript(ctx, `
		DROP TABLE schema_migrations;
		CREATE TABLE seaql_server_migrations (version TEXT NOT NULL PRIMARY KEY, applied_at BIGINT NOT NULL);
		INSERT INTO seaql_server_migrations VALUES ('m20261216_000002_full_structural_upgrade', 1700000001);
		INSERT INTO seaql_server_migrations VALUES ('m20261225_000001_future_seaql_migration', 1700000002);
	`); err != nil {
		_ = dAhead.Close()
		t.Fatalf("seed ahead seaql history: %v", err)
	}
	_ = dAhead.Close()

	_, err = store.OpenAt(ctx, aheadPath)
	rep := store.ExportSchemaMismatch(err)
	if rep == nil || len(rep.UnknownMigrations) != 1 || rep.UnknownMigrations[0] != "m20261225_000001_future_seaql_migration" {
		t.Fatalf("expected ahead legacy seaql rejection, got %v (%+v)", err, rep)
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
	if err := store.ExportDatabasePool(database).ExecScript(ctx, `INSERT INTO channel (id, type, is_default, created_at, name) VALUES ('c1', 'channel', 1, 100, 'general');`); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if _, _, err := db.RunTx(ctx, store.ExportDatabasePool(database), func(wtx *db.Tx) (struct{}, error) {
		if _, err := wtx.ExecVal(ctx, `INSERT INTO channel (id, type, is_default, created_at, name) VALUES ('c2', 'channel', 0, 200, 'pending')`); err != nil {
			return struct{}{}, err
		}
		start := time.Now()
		var wg sync.WaitGroup
		errs := make(chan error, 6)
		for range 6 {
			wg.Go(func() {
				var cnt int64
				if err := store.ExportDatabasePool(database).Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM channel`).Scan(&cnt); err != nil {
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
			return struct{}{}, err
		}
		if time.Since(start) > time.Second {
			return struct{}{}, fmt.Errorf("WAL readers stalled: %v", time.Since(start))
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatalf("WAL write/read concurrency: %v", err)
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
	migTables, err := db.ListExistingTables(ctx, store.ExportDatabasePool(migDB), ftsPrefixes)
	if err != nil {
		t.Fatalf("ListExistingTables(mig): %v", err)
	}
	sqlcTables, err := db.ListExistingTables(ctx, sqlcPool, ftsPrefixes)
	if err != nil {
		t.Fatalf("ListExistingTables(sqlc): %v", err)
	}
	delete(migTables, store.MigrationsTable)

	if len(migTables) != len(sqlcTables) {
		t.Fatalf("table count mismatch: migrated=%d schema.sql=%d", len(migTables), len(sqlcTables))
	}
	migCols, err := db.LoadActualColumns(ctx, store.ExportDatabasePool(migDB), migTables)
	if err != nil {
		t.Fatalf("LoadActualColumns(mig): %v", err)
	}
	sqlcCols, err := db.LoadActualColumns(ctx, sqlcPool, sqlcTables)
	if err != nil {
		t.Fatalf("LoadActualColumns(sqlc): %v", err)
	}
	for tbl := range migTables {
		if _, ok := sqlcTables[tbl]; !ok {
			t.Errorf("table %q exists in migrations but missing in internal/store/sqlite/schema.sql", tbl)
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
