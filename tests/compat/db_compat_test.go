package compat_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/kit/db"
)

func TestCompatKitDBAgainstReferenceServerDB(t *testing.T) {
	ctx := context.Background()
	manifest := loadJSONFixture[SchemaManifest](t, "schema_manifest.json")

	// Materialize a real Rust-format seeded server.db on disk, then close raw handle.
	dbPath, rawDB := buildReferenceSQLiteDB(t, true)
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw seeded db: %v", err)
	}

	// Open with kit/db split WAL pools (writePool=1, readPool=N).
	pool, err := db.OpenConfig(ctx, db.DatabaseConfig{
		Backend: db.BackendSQLite,
		Path:    dbPath,
	})
	if err != nil {
		t.Fatalf("kit/db.OpenConfig: %v", err)
	}
	defer func() {
		if err := pool.Close(); err != nil {
			t.Errorf("pool.Close: %v", err)
		}
	}()

	if !pool.IsSplit() {
		t.Fatalf("expected split read/write SQLite pools")
	}

	// 1. Schema verification via kit/db introspection against all 37 frozen tables.
	existing, err := db.ListExistingTables(ctx, pool, manifest.FTSTables)
	if err != nil {
		t.Fatalf("ListExistingTables: %v", err)
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existing)
	if err != nil {
		t.Fatalf("LoadActualColumns: %v", err)
	}
	expected := make([]db.ExpectedTable, 0, len(manifest.Tables))
	for name, tbl := range manifest.Tables {
		cols := make([]string, len(tbl.Columns))
		for i, c := range tbl.Columns {
			cols[i] = c.Name
		}
		expected = append(expected, db.ExpectedTable{Name: name, Columns: cols})
	}
	drifts := db.CollectDrifts(expected, nil, existing, actualCols)
	if len(drifts) != 0 {
		t.Fatalf("kit/db CollectDrifts reported unexpected drifts on reference server.db: %+v", drifts)
	}

	// 2. SeqAllocator reads & advances Rust-seeded seq_counter (issue=42 -> 43).
	seq := db.NewSeqAllocator(pool)
	nextIssue, err := seq.NextSeq(ctx, "issue", 0)
	if err != nil {
		t.Fatalf("SeqAllocator.NextSeq: %v", err)
	}
	if nextIssue != 43 {
		t.Fatalf("SeqAllocator next issue seq: got %d, want 43", nextIssue)
	}

	// 3. SqlOutbox reads, claims, and completes Rust-seeded outbox_item row (id=1, pending).
	outbox := db.NewSqlOutbox(pool)
	lease := int64(30_000)
	claimed, err := outbox.ClaimWithLease(ctx, 1765065600000, 10, &lease)
	if err != nil {
		t.Fatalf("SqlOutbox.ClaimWithLease: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != 1 || claimed[0].Topic != "slice.notify" {
		t.Fatalf("unexpected claimed outbox items: %+v", claimed)
	}
	if err := outbox.Complete(ctx, claimed[0].ID); err != nil {
		t.Fatalf("SqlOutbox.Complete: %v", err)
	}

	// 4. WAL split-pool concurrency: concurrent BeginRead + Reader queries succeed
	// while a writer holds BEGIN IMMEDIATE; readPool rejects writes.
	wtx, err := pool.BeginWrite(ctx)
	if err != nil {
		t.Fatalf("BeginWrite: %v", err)
	}
	if _, err := wtx.ExecVal(ctx,
		`INSERT INTO seq_counter (name, last_number) VALUES (?1, ?2)`,
		db.TextVal("uncommitted_probe"), db.IntVal(999),
	); err != nil {
		_ = wtx.Rollback()
		t.Fatalf("insert inside write tx: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rtx, err := pool.BeginRead(ctx)
			if err != nil {
				errCh <- err
				return
			}
			defer func() { _ = rtx.Rollback() }()
			var cnt int
			if err := rtx.QueryRowVal(ctx, `SELECT COUNT(*) FROM seq_counter WHERE name = 'uncommitted_probe'`).Scan(&cnt); err != nil {
				errCh <- err
				return
			}
			if cnt != 0 {
				errCh <- errors.New("reader saw uncommitted write tx row")
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for rerr := range errCh {
		_ = wtx.Rollback()
		t.Fatalf("concurrent WAL reader failed: %v", rerr)
	}

	// Reader pool must reject writes (query_only=ON).
	if _, err := pool.Reader().ExecVal(ctx, `INSERT INTO seq_counter (name, last_number) VALUES ('illegal', 1)`); err == nil {
		_ = wtx.Rollback()
		t.Fatalf("readPool allowed write despite query_only=ON")
	}

	// 5. PostCommitHooks: FIFO on commit, discarded on rollback.
	var order []int
	wtx.MarkDirty(db.DirtyBit(0))
	wtx.OnCommit(func() { order = append(order, 1) })
	wtx.OnCommit(func() { order = append(order, 2) })
	if err := wtx.Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("PostCommitHooks fired on rollback: %v", order)
	}

	mask, err := func() (db.DirtyMask, error) {
		_, m, e := db.RunTx(ctx, pool, func(tx *db.Tx) (struct{}, error) {
			tx.MarkDirty(db.DirtyBit(1).Or(db.DirtyBit(3)))
			tx.OnCommit(func() { order = append(order, 10) })
			tx.OnCommit(func() { order = append(order, 20) })
			_, e := tx.ExecVal(ctx, `INSERT INTO seq_counter (name, last_number) VALUES (?1, ?2)`, db.TextVal("committed_probe"), db.IntVal(7))
			return struct{}{}, e
		})
		return m, e
	}()
	if err != nil {
		t.Fatalf("RunTx commit: %v", err)
	}
	if !mask.Has(db.DirtyBit(1).Or(db.DirtyBit(3))) {
		t.Fatalf("unexpected DirtyMask: %b", mask)
	}
	if len(order) != 2 || order[0] != 10 || order[1] != 20 {
		t.Fatalf("PostCommitHooks FIFO mismatch: %v", order)
	}
}
