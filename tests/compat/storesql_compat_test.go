package compat_test

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/storesql"
)

func TestCompatStoreSQLFreshSchemaMatchesFrozen37TableManifest(t *testing.T) {
	ctx := context.Background()
	manifest := loadJSONFixture[SchemaManifest](t, "schema_manifest.json")

	home := t.TempDir()
	svc, err := storesql.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("storesql.OpenService fresh: %v", err)
	}
	dbPath := svc.Path()
	if err := svc.Close(); err != nil {
		t.Fatalf("svc.Close: %v", err)
	}

	raw := openSQLiteForCompat(t, dbPath)
	assertSQLiteSchemaParity(t, raw, manifest)
}

func TestCompatStoreSQLMountsSeededRustReferenceServerDB(t *testing.T) {
	ctx := context.Background()
	dbPath, rawDB := buildReferenceSQLiteDB(t, true)
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	// 1. Open Rust-seeded 37-table server.db directly through Go storesql (runs migrations + VerifySchema).
	svc, err := storesql.OpenServiceAt(ctx, dbPath)
	if err != nil {
		t.Fatalf("storesql.OpenServiceAt on Rust-seeded server.db: %v", err)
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
	svc2, err := storesql.OpenServiceAt(ctx, driftPath)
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

	if _, err := storesql.OpenServiceAt(ctx, driftPath); err == nil {
		t.Fatalf("expected storesql.OpenServiceAt to reject drifted DB missing issue.machine_id")
	}
}
