package db

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

func TestStmtCacheConcurrentReadsAndDDLInvalidation(t *testing.T) {
	ctx := context.Background()
	p, err := OpenSQLiteSplit(ctx, filepath.Join(t.TempDir(), "stmt_cache.db"),
		WriterSQLiteConfig("").WithServerPragmas(),
		ReaderSQLiteConfig("", 4).WithServerPragmas(),
	)
	if err != nil {
		t.Fatalf("OpenSQLiteSplit: %v", err)
	}
	defer func() { _ = p.Close() }()

	if err := p.ExecScript(ctx, `CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT NOT NULL);`); err != nil {
		t.Fatalf("ExecScript: %v", err)
	}
	for i := range 20 {
		if _, err := p.Writer().ExecVal(ctx, `INSERT INTO kv (k, v) VALUES (?, ?)`, TextVal(string(rune('a'+i))), TextVal("val")); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 100 {
				var v string
				err := p.Reader().QueryRowVal(ctx, `SELECT v FROM kv WHERE k = ?`, TextVal(string(rune('a'+(i+g)%20)))).Scan(&v)
				if err != nil || v != "val" {
					t.Errorf("concurrent read failed: v=%q err=%v", v, err)
					return
				}
			}
		})
	}
	wg.Wait()

	// Run DDL script to trigger statement cache invalidation and verify subsequent queries still succeed.
	if err := p.ExecScript(ctx, `CREATE INDEX idx_kv_v ON kv(v);`); err != nil {
		t.Fatalf("ExecScript DDL: %v", err)
	}
	var count int
	if err := p.Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM kv WHERE v = ?`, TextVal("val")).Scan(&count); err != nil || count != 20 {
		t.Fatalf("post-DDL query failed: count=%d err=%v", count, err)
	}
}

func BenchmarkPreparedStmtCacheLookup(b *testing.B) {
	ctx := context.Background()
	p, err := OpenSQLiteSplit(ctx, filepath.Join(b.TempDir(), "bench_stmt.db"),
		WriterSQLiteConfig("").WithServerPragmas(),
		ReaderSQLiteConfig("", 4).WithServerPragmas(),
	)
	if err != nil {
		b.Fatalf("OpenSQLiteSplit: %v", err)
	}
	defer func() { _ = p.Close() }()

	if err := p.ExecScript(ctx, `CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT NOT NULL);`); err != nil {
		b.Fatalf("ExecScript: %v", err)
	}
	if _, err := p.Writer().ExecVal(ctx, `INSERT INTO kv (k, v) VALUES (?, ?)`, TextVal("hot"), TextVal("value")); err != nil {
		b.Fatalf("insert: %v", err)
	}

	reader := p.Reader()
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		var v string
		if err := reader.QueryRowVal(ctx, `SELECT v FROM kv WHERE k = ?`, TextVal("hot")).Scan(&v); err != nil {
			b.Fatal(err)
		}
	}
}
