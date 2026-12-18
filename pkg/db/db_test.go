package db_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"vibevalley.dev/vibevalley/pkg/db"
)

func TestConfigURLParsingAndRedaction(t *testing.T) {
	if _, err := db.ParseDatabaseURL("postgres://admin:supersecret@127.0.0.1:5432/vibevalley"); err == nil {
		t.Fatalf("expected error for unsupported postgres url")
	} else if strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("ParseDatabaseURL error leaked password: %v", err)
	}
	if _, err := db.ParseDatabaseURL("postgresql://admin:supersecret@127.0.0.1:5432/vibevalley"); err == nil {
		t.Fatalf("expected error for unsupported postgresql url")
	}
	redacted := db.RedactDBURL("postgres://admin:supersecret@127.0.0.1:5432/vibevalley")
	if strings.Contains(redacted, "supersecret") {
		t.Fatalf("RedactDBURL leaked password: %s", redacted)
	}
	if !strings.Contains(redacted, "***") {
		t.Fatalf("RedactDBURL missing redaction marker: %s", redacted)
	}

	sq, err := db.ParseDatabaseURL("sqlite:///tmp/test-server.db")
	if err != nil {
		t.Fatalf("parse sqlite url: %v", err)
	}
	if sq.Backend != db.BackendSQLite || sq.Path != "/tmp/test-server.db" {
		t.Fatalf("unexpected sqlite config: %+v", sq)
	}

	if _, err := db.ParseDatabaseURL("sqlite::memory:"); err == nil {
		t.Fatalf("expected error for sqlite::memory:")
	}
	if _, err := db.ParseDatabaseURL("mysql://localhost/db"); err == nil {
		t.Fatalf("expected error for mysql url")
	}

	encoded := db.SQLiteFileURL("/tmp/My App/state #1.db")
	if encoded != "sqlite:///tmp/My%20App/state%20%231.db?mode=rwc" {
		t.Fatalf("unexpected encoded url: %s", encoded)
	}
}

func TestSQLiteSplitPoolsWALConcurrencyAndPragmas(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "nested", "server.db")

	wCfg := db.WriterSQLiteConfig(dbPath).WithServerPragmas()
	rCfg := db.ReaderSQLiteConfig(dbPath, 6).WithServerPragmas()
	pool, err := db.OpenSQLiteSplit(ctx, dbPath, wCfg, rCfg)
	if err != nil {
		t.Fatalf("OpenSQLiteSplit: %v", err)
	}
	defer func() { _ = pool.Close() }()

	if !pool.IsSplit() {
		t.Fatalf("expected split pool")
	}

	// Verify writer pragmas.
	var journal string
	if err := pool.Writer().QueryRowVal(ctx, "PRAGMA journal_mode;").Scan(&journal); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if strings.ToLower(journal) != "wal" {
		t.Fatalf("expected wal journal mode, got %q", journal)
	}
	var fk int64
	if err := pool.Writer().QueryRowVal(ctx, "PRAGMA foreign_keys;").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d (err=%v)", fk, err)
	}
	var wCache, rCache int64
	_ = pool.Writer().QueryRowVal(ctx, "PRAGMA cache_size;").Scan(&wCache)
	_ = pool.Reader().QueryRowVal(ctx, "PRAGMA cache_size;").Scan(&rCache)
	if wCache != -16000 || rCache != -16000 {
		t.Fatalf("expected cache_size writer=-16000 reader=-16000, got %d / %d", wCache, rCache)
	}
	var queryOnly int64
	if err := pool.Reader().QueryRowVal(ctx, "PRAGMA query_only;").Scan(&queryOnly); err != nil || queryOnly != 1 {
		t.Fatalf("expected query_only=1 on read pool, got %d (err=%v)", queryOnly, err)
	}

	// Create table & seed 1 row.
	if err := pool.ExecScript(ctx, `CREATE TABLE items (id TEXT PRIMARY KEY, val INTEGER NOT NULL); INSERT INTO items VALUES ('a', 1);`); err != nil {
		t.Fatalf("create items: %v", err)
	}

	// Hold an open BEGIN IMMEDIATE write tx inserting row 'b'.
	wtx, err := pool.BeginWrite(ctx)
	if err != nil {
		t.Fatalf("BeginWrite: %v", err)
	}
	if _, err := wtx.ExecVal(ctx, `INSERT INTO items VALUES (?, ?)`, db.TextVal("b"), db.IntVal(2)); err != nil {
		t.Fatalf("insert in write tx: %v", err)
	}

	// 8 concurrent readers must read the committed WAL snapshot (count=1) immediately without blocking!
	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			var cnt int64
			if err := pool.Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM items`).Scan(&cnt); err != nil {
				errs <- err
				return
			}
			if cnt != 1 {
				errs <- fmt.Errorf("expected committed snapshot count=1, got %d", cnt)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent reader error: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("concurrent reads took too long while write tx held: %v", time.Since(start))
	}

	// Read pool must reject writes.
	if _, err := pool.Reader().ExecVal(ctx, `INSERT INTO items VALUES ('illegal', 3)`); err == nil {
		t.Fatalf("expected read pool to reject write")
	}

	// Commit write tx -> readers now see 2 rows.
	if _, err := wtx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	var cnt int64
	if err := pool.Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM items`).Scan(&cnt); err != nil || cnt != 2 {
		t.Fatalf("expected count=2 after commit, got %d (err=%v)", cnt, err)
	}
}

func TestValValidateIdentAndEscapeLike(t *testing.T) {
	if err := db.ValidateIdent("channel_message_2"); err != nil {
		t.Fatalf("expected valid ident: %v", err)
	}
	if err := db.ValidateIdent(""); err == nil {
		t.Fatalf("expected error on empty ident")
	}
	if err := db.ValidateIdent("bad-ident;DROP"); err == nil {
		t.Fatalf("expected error on invalid ident")
	}
	if got := db.EscapeLike(`100%_a\b`); got != `100\%\_a\\b` {
		t.Fatalf("EscapeLike mismatch: got %q", got)
	}
	v, err := db.JSONVal(map[string]int{"a": 1})
	if err != nil || v.Kind != db.ValText || v.Text != `{"a":1}` {
		t.Fatalf("JSONVal mismatch: %+v err=%v", v, err)
	}
}

func TestPostCommitHooksFIFOAndCASRetry(t *testing.T) {
	ctx := context.Background()
	pool, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = pool.Close() }()

	if err := pool.ExecScript(ctx, `CREATE TABLE counters (id TEXT PRIMARY KEY, val INTEGER NOT NULL, rev INTEGER NOT NULL); INSERT INTO counters VALUES ('c1', 0, 1);`); err != nil {
		t.Fatalf("schema: %v", err)
	}

	// Rolled-back tx must NOT fire hooks or return staged events.
	var fired int
	_, _, _, err = db.RunTxWithEvents[int, string](ctx, pool, db.TxOptions{MaxAttempts: 1}, func(tx *db.Tx, evs *db.EventCollector[string]) (int, error) {
		tx.MarkDirty(db.DirtyBit(1))
		tx.OnCommit(func() { fired++ })
		evs.Emit("should-not-leak")
		return 0, errors.New("abort")
	})
	if err == nil || fired != 0 {
		t.Fatalf("expected rollback error and 0 fired hooks, got err=%v fired=%d", err, fired)
	}

	// Retried CAS tx discards hooks & events from failed attempt and fires FIFO on winning attempt.
	locks := db.NewKeyLock[string]()
	var attempts atomic.Int32
	var order []string
	val, dirty, events, err := db.RunTxWithEvents[int64, string](ctx, pool, db.TxOptions{
		MaxAttempts: 4,
		LockFn:      func() func() { return locks.Lock("c1") },
	}, func(tx *db.Tx, evs *db.EventCollector[string]) (int64, error) {
		n := attempts.Add(1)
		tx.MarkDirty(db.DirtyBit(2))
		evs.Emit(fmt.Sprintf("attempt-%d", n))
		tx.OnCommit(func() { order = append(order, fmt.Sprintf("first-%d", n)) })
		tx.OnCommit(func() { order = append(order, fmt.Sprintf("second-%d", n)) })

		expectedRev := int64(1)
		if n == 1 {
			expectedRev = 999 // force RevisionConflictError on attempt 1
		}
		res, err := tx.ExecContext(ctx, `UPDATE counters SET val = ?, rev = rev + 1 WHERE id = ? AND rev = ?`, 42, "c1", expectedRev)
		if err != nil {
			return 0, err
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			actual := int64(1)
			return 0, &db.RevisionConflictError{Table: "counters", ID: "c1", Expected: expectedRev, Actual: &actual}
		}
		evs.Emit("committed")
		return expectedRev + 1, nil
	})
	if err != nil {
		t.Fatalf("RunTxWithEvents retry failed: %v", err)
	}
	if val != 2 || attempts.Load() != 2 {
		t.Fatalf("expected rev=2 after 2 attempts, got rev=%d attempts=%d", val, attempts.Load())
	}
	if !dirty.Has(db.DirtyBit(2)) {
		t.Fatalf("expected dirty bit 2 set")
	}
	if len(order) != 2 || order[0] != "first-2" || order[1] != "second-2" {
		t.Fatalf("expected FIFO hooks from winning attempt 2 only, got %v", order)
	}
	if len(events) != 2 || events[0] != "attempt-2" || events[1] != "committed" {
		t.Fatalf("expected events from winning attempt 2 only, got %v", events)
	}
}

func TestSqlOutboxAndSeqAllocatorAndMigrations(t *testing.T) {
	ctx := context.Background()
	pool, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = pool.Close() }()

	// Outbox lifecycle.
	outbox := db.NewSqlOutbox(pool)
	if err := outbox.EnsureSchema(ctx); err != nil {
		t.Fatalf("outbox EnsureSchema: %v", err)
	}
	// Rollback tx enqueue must not persist.
	tx, _ := pool.BeginWrite(ctx)
	_, err = outbox.EnqueueInTx(ctx, tx, "aborted", `{"ok":false}`, 100, 100)
	if err != nil {
		t.Fatalf("EnqueueInTx: %v", err)
	}
	_ = tx.Rollback()
	all, _ := outbox.ListAll(ctx)
	if len(all) != 0 {
		t.Fatalf("expected 0 rows after rollback, got %d", len(all))
	}

	// Commit enqueue, claim with lease, expire lease, reclaim, fail, replay, complete, prune.
	id, err := outbox.EnqueueAt(ctx, "notify", `{"ok":true}`, 100, 100)
	if err != nil {
		t.Fatalf("EnqueueAt: %v", err)
	}
	lease := int64(50)
	claimed, err := outbox.ClaimWithLease(ctx, 100, 10, &lease)
	if err != nil || len(claimed) != 1 || claimed[0].ID != id || claimed[0].Attempts != 1 {
		t.Fatalf("unexpected claim: %+v err=%v", claimed, err)
	}
	reclaimed, err := outbox.ReclaimExpiredLeases(ctx, 160)
	if err != nil || reclaimed != 1 {
		t.Fatalf("expected 1 reclaimed lease, got %d err=%v", reclaimed, err)
	}
	if err := outbox.Fail(ctx, id, "boom"); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	failedCnt, _ := outbox.CountFailed(ctx)
	if failedCnt != 1 {
		t.Fatalf("expected 1 failed, got %d", failedCnt)
	}
	ok, _ := outbox.ReplayFailed(ctx, id, 200)
	if !ok {
		t.Fatalf("expected ReplayFailed=true")
	}
	if err := outbox.Complete(ctx, id); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	pruned, err := outbox.PruneDoneBatch(ctx, 500, 10)
	if err != nil || pruned != 1 {
		t.Fatalf("expected 1 pruned, got %d err=%v", pruned, err)
	}

	// SeqAllocator lifecycle.
	seq := db.NewSeqAllocator(pool)
	if err := seq.EnsureSchema(ctx); err != nil {
		t.Fatalf("seq EnsureSchema: %v", err)
	}
	for _, tc := range []struct {
		atLeast int64
		want    int64
	}{
		{0, 1}, {0, 2}, {10, 11}, {5, 12},
	} {
		got, err := seq.NextSeq(ctx, "issue", tc.atLeast)
		if err != nil || got != tc.want {
			t.Fatalf("NextSeq(%d) = %d (err=%v), want %d", tc.atLeast, got, err, tc.want)
		}
	}

	// Migration runner.
	var hookRan bool
	migs := []db.Migration{
		{Version: "0001_init", SQL: `CREATE TABLE mig_test (id TEXT PRIMARY KEY);`},
		{
			Version: "0002_col",
			SQL:     `ALTER TABLE mig_test ADD COLUMN name TEXT;`,
			After: func(ctx context.Context, tx *db.Tx) error {
				hookRan = true
				_, err := tx.ExecVal(ctx, `INSERT INTO mig_test (id, name) VALUES ('seed', 'ok')`)
				return err
			},
		},
	}
	has, err := db.HasPendingMigrations(ctx, pool, "schema_migrations", migs)
	if err != nil || !has {
		t.Fatalf("expected pending migrations, has=%v err=%v", has, err)
	}
	applied, err := db.RunMigrations(ctx, pool, "schema_migrations", migs, 1700000000)
	if err != nil || len(applied) != 2 || !hookRan {
		t.Fatalf("RunMigrations applied=%v hookRan=%v err=%v", applied, hookRan, err)
	}
	applied2, err := db.RunMigrations(ctx, pool, "schema_migrations", migs, 1700000001)
	if err != nil || len(applied2) != 0 {
		t.Fatalf("second RunMigrations should be no-op, got %v err=%v", applied2, err)
	}
	unknown, err := db.UnknownAppliedMigrations(ctx, pool, "schema_migrations", migs[:1])
	if err != nil || len(unknown) != 1 || unknown[0] != "0002_col" {
		t.Fatalf("UnknownAppliedMigrations = (%v, %v), want [0002_col]", unknown, err)
	}
}

func TestRedactSQLLiteralsAndMetrics(t *testing.T) {
	raw := "SELECT id, col_2 FROM channel_message WHERE sender_id = 'secret-user' AND body LIKE '%it''s private%' AND created_at > 1700000000 LIMIT 50"
	got := db.RedactSQLLiterals(raw)
	want := "SELECT id, col_2 FROM channel_message WHERE sender_id = ? AND body LIKE ? AND created_at > ? LIMIT ?"
	if got != want {
		t.Fatalf("RedactSQLLiterals mismatch:\n got: %s\nwant: %s", got, want)
	}

	m := db.NewQueryMetrics(20 * time.Millisecond)
	m.Record("fast", "SELECT 1", 400*time.Microsecond)
	m.Record("mid", "SELECT 2", 8*time.Millisecond)
	m.Record("slow", raw, 65*time.Millisecond)
	snap := m.Snapshot()
	if snap.TotalQueries != 3 || snap.SlowQueries != 1 || snap.Lt1ms != 1 || snap.Ms5To20 != 1 || snap.Ge50ms != 1 || snap.MaxMicros != 65000 {
		t.Fatalf("unexpected metrics snapshot: %+v", snap)
	}
}

func TestLoadMigrationsFSAndAtomicAfterHook(t *testing.T) {
	fsys := fstest.MapFS{
		"migrations/0010_ten.up.sql":  {Data: []byte("SELECT 10;")},
		"migrations/0002_two.up.sql":  {Data: []byte("SELECT 2;")},
		"migrations/0001_init.up.sql": {Data: []byte("SELECT 1;")},
		"migrations/README.md":        {Data: []byte("ignored")},
	}
	migs, err := db.LoadMigrationsFS(fsys, "migrations")
	if err != nil {
		t.Fatalf("LoadMigrationsFS: %v", err)
	}
	if len(migs) != 3 || migs[0].Version != "0001_init" || migs[1].Version != "0002_two" || migs[2].Version != "0010_ten" {
		t.Fatalf("unexpected migration order: %+v", migs)
	}

	dupFS := fstest.MapFS{
		"migrations/0001_a.up.sql": {Data: []byte("SELECT 1;")},
		"migrations/0001_b.up.sql": {Data: []byte("SELECT 2;")},
	}
	if _, err := db.LoadMigrationsFS(dupFS, "migrations"); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate prefix error, got %v", err)
	}

	badFS := fstest.MapFS{
		"migrations/badname.up.sql": {Data: []byte("SELECT 1;")},
	}
	if _, err := db.LoadMigrationsFS(badFS, "migrations"); err == nil {
		t.Fatalf("expected malformed filename error")
	}

	// Verify After hook failure rolls back SQL + history insert atomically.
	ctx := context.Background()
	pool, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		t.Fatalf("OpenSQLiteInMemory: %v", err)
	}
	defer func() { _ = pool.Close() }()

	_, err = db.RunMigrations(ctx, pool, "schema_migrations", []db.Migration{
		{
			Version: "0001_fail",
			SQL:     `CREATE TABLE should_rollback (id TEXT PRIMARY KEY);`,
			After: func(context.Context, *db.Tx) error {
				return errors.New("boom")
			},
		},
	}, 1700000000)
	if err == nil {
		t.Fatalf("expected After hook failure")
	}
	var cnt int
	if err := pool.Reader().QueryRowVal(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='should_rollback'`).Scan(&cnt); err != nil || cnt != 0 {
		t.Fatalf("expected should_rollback rolled back, cnt=%d err=%v", cnt, err)
	}
	pending, err := db.PendingMigrations(ctx, pool, "schema_migrations", []db.Migration{{Version: "0001_fail"}})
	if err != nil || len(pending) != 1 {
		t.Fatalf("expected 0001_fail still pending after rollback, pending=%v err=%v", pending, err)
	}
}
