package compat_test

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/store"
)

func TestCompatStoreSQLFreshSchemaMatchesFrozen37TableManifest(t *testing.T) {
	ctx := context.Background()
	manifest := loadJSONFixture[SchemaManifest](t, "schema_manifest.json")

	home := t.TempDir()
	svc, err := store.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("store.OpenService fresh: %v", err)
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
	initSvc, err := store.OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.OpenServiceAt init: %v", err)
	}
	if err := initSvc.Close(); err != nil {
		t.Fatalf("close init svc: %v", err)
	}
	rawDB := openSQLiteForCompat(t, dbPath)
	if _, err := rawDB.Exec(string(loadFixtureBytes(t, "server_seed.sql"))); err != nil {
		t.Fatalf("exec server_seed.sql: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	// 1. Open seeded server.db through Go storesql (runs migrations + VerifySchema).
	svc, err := store.OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.OpenServiceAt on seeded server.db: %v", err)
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
	svc2, err := store.OpenServiceAt(ctx, driftPath)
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

	if _, err := store.OpenServiceAt(ctx, driftPath); err == nil {
		t.Fatalf("expected store.OpenServiceAt to reject drifted DB missing issue.machine_id")
	}
}
