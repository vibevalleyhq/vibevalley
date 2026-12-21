package db_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/db"
)

func TestRunTxRetryBackoffAndContextCancel(t *testing.T) {
	ctx := context.Background()
	pool, err := db.OpenSQLite(ctx, db.InMemorySQLiteConfig())
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer func() { _ = pool.Close() }()

	// 1. Verify backoff delays retries rather than zero-delay spinning.
	var attempts atomic.Int32
	start := time.Now()
	val, _, err := db.RunTxRetry(ctx, pool, db.TxOptions{MaxAttempts: 4}, func(_ *db.Tx) (int, error) {
		n := attempts.Add(1)
		if n < 4 {
			return 0, &db.RevisionConflictError{Table: "counter", ID: "c1"}
		}
		return 42, nil
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunTxRetry: %v", err)
	}
	if val != 42 || attempts.Load() != 4 {
		t.Fatalf("got (val=%d, attempts=%d), want (42, 4)", val, attempts.Load())
	}
	// Minimum total delay across 3 backoffs (attempt 0, 1, 2): >= 1ms + 2ms + 4ms = 7ms.
	if elapsed < 5*time.Millisecond {
		t.Fatalf("expected bounded exponential backoff >= 5ms, got %v", elapsed)
	}

	// 2. Verify ctx cancellation aborts backoff wait promptly.
	cancelCtx, cancel := context.WithCancel(context.Background())
	var cancelAttempts atomic.Int32
	_, _, err = db.RunTxRetry(cancelCtx, pool, db.TxOptions{MaxAttempts: 10}, func(_ *db.Tx) (int, error) {
		if cancelAttempts.Add(1) == 1 {
			cancel()
		}
		return 0, &db.RevisionConflictError{Table: "counter", ID: "c1"}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if cancelAttempts.Load() != 1 {
		t.Fatalf("expected 1 attempt before ctx cancel, got %d", cancelAttempts.Load())
	}
}

func TestRunTxRetryConcurrentCAS(t *testing.T) {
	ctx := context.Background()
	pool, err := db.OpenSQLiteFile(ctx, t.TempDir()+"/retry.db")
	if err != nil {
		t.Fatalf("OpenSQLiteFile: %v", err)
	}
	defer func() { _ = pool.Close() }()

	if err := pool.ExecScript(ctx, `CREATE TABLE counter (id TEXT PRIMARY KEY, val INTEGER NOT NULL, rev INTEGER NOT NULL); INSERT INTO counter VALUES ('c1', 0, 0);`); err != nil {
		t.Fatalf("create counter: %v", err)
	}

	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := db.RunTxRetry(ctx, pool, db.TxOptions{MaxAttempts: 20}, func(tx *db.Tx) (struct{}, error) {
				var val, rev int64
				if err := tx.QueryRowVal(ctx, `SELECT val, rev FROM counter WHERE id = ?`, db.TextVal("c1")).Scan(&val, &rev); err != nil {
					return struct{}{}, err
				}
				res, err := tx.ExecVal(ctx, `UPDATE counter SET val = ?, rev = ? WHERE id = ? AND rev = ?`,
					db.IntVal(val+1), db.IntVal(rev+1), db.TextVal("c1"), db.IntVal(rev))
				if err != nil {
					return struct{}{}, err
				}
				n, _ := res.RowsAffected()
				if n == 0 {
					return struct{}{}, &db.RevisionConflictError{Table: "counter", ID: "c1"}
				}
				return struct{}{}, nil
			})
			if err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent RunTxRetry error: %v", err)
	}

	var finalVal int64
	if err := pool.Reader().QueryRowVal(ctx, `SELECT val FROM counter WHERE id = ?`, db.TextVal("c1")).Scan(&finalVal); err != nil {
		t.Fatalf("read final counter: %v", err)
	}
	if finalVal != workers {
		t.Fatalf("final counter = %d, want %d", finalVal, workers)
	}
}
