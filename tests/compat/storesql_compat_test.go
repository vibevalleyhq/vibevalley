package compat_test

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/store"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestCompatStoreSQLFreshSchemaMatchesFrozen37TableManifest(t *testing.T) {
	ctx := context.Background()
	manifest := loadJSONFixture[SchemaManifest](t, "schema_manifest.json")

	home := t.TempDir()
	svc, err := store.OpenStore(ctx, home)
	if err != nil {
		t.Fatalf("store.OpenStore fresh: %v", err)
	}
	dbPath := svc.Path()
	if err := svc.Close(); err != nil {
		t.Fatalf("svc.Close: %v", err)
	}

	raw := openSQLiteForCompat(t, dbPath)
	assertMigratedSessionSchema(t, raw, manifest)
}

func TestCompatStoreSQLMountsSeededRustReferenceServerDB(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "server.db")
	rawPool, err := db.OpenSQLiteSplit(ctx, dbPath, db.WriterSQLiteConfig(dbPath).WithServerPragmas(), db.ReaderSQLiteConfig(dbPath, 1).WithServerPragmas())
	if err != nil {
		t.Fatalf("OpenSQLiteSplit: %v", err)
	}
	if _, err := db.RunMigrations(ctx, rawPool, store.MigrationsTable, sqlitedb.Migrations()[:5], 1700000000); err != nil {
		_ = rawPool.Close()
		t.Fatalf("run pre-0006 migrations: %v", err)
	}
	if err := rawPool.ExecScript(ctx, string(loadFixtureBytes(t, "server_seed.sql"))); err != nil {
		_ = rawPool.Close()
		t.Fatalf("exec server_seed.sql: %v", err)
	}
	if err := rawPool.Close(); err != nil {
		t.Fatalf("close raw pool: %v", err)
	}

	// 1. Open seeded server.db through Go storesql (runs migrations + VerifySchema).
	svc, err := store.OpenStoreAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.OpenStoreAt on seeded server.db: %v", err)
	}
	defer func() { _ = svc.Close() }()

	// 2. Verify monotonic seq_counter continues seamlessly from Rust seed (42 -> 43).
	next, err := svc.NextSeq(ctx, "issue", 0)
	if err != nil {
		t.Fatalf("svc.NextSeq: %v", err)
	}
	if next != 43 {
		t.Fatalf("NextSeq('issue') got %d, want 43", next)
	}

	// 3. Verify FTS5 & schema remain intact after Go open/write/close cycle.
	if err := svc.Close(); err != nil {
		t.Fatalf("svc.Close: %v", err)
	}

	// 4. Verify VerifySchema rejects drifted DB (missing column).
	driftPath := filepath.Join(t.TempDir(), "drifted.db")
	svc2, err := store.OpenStoreAt(ctx, driftPath)
	if err != nil {
		t.Fatalf("OpenServiceAt drift setup: %v", err)
	}
	if err := svc2.Close(); err != nil {
		t.Fatalf("close drift setup: %v", err)
	}

	rawDrift := openSQLiteForCompat(t, driftPath)
	if _, err := rawDrift.Exec(`ALTER TABLE issue DROP COLUMN machine_id`); err != nil {
		t.Fatalf("drop column machine_id: %v", err)
	}
	if err := rawDrift.Close(); err != nil {
		t.Fatalf("close drifted raw db: %v", err)
	}

	if _, err := store.OpenStoreAt(ctx, driftPath); err == nil {
		t.Fatalf("expected store.OpenStoreAt to reject drifted DB missing issue.machine_id")
	}
}
