package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
)

const (
	readPoolMaxConnections = 6
	sqliteOptimizeInterval = 4 * time.Hour
	migrationBackupsKeep   = 5
)

// Database is the single shared SQLite database handle:
//   - Physically separated writePool (MaxOpenConns=1, _txlock=immediate, WAL)
//     and readPool (query_only=ON, max=6).
//   - Mechanism tables (`seq_counter`, `outbox_item`) run on kit/db SeqAllocator and SqlOutbox.
//   - Durable execution tables (6 `durable_*` tables) are owned by pkg/agent/durable on the shared pool.
type Database struct {
	config        db.DatabaseConfig
	pool          *db.SqlPool
	seq           *db.SeqAllocator
	outbox        *db.SqlOutbox
	tasks         *core.TaskGroup
	onDomainDirty atomic.Pointer[func(protocol.SliceMask, []protocol.DomainStampKind)]
	txDirtyMu     sync.Mutex
	txDirty       map[*db.Tx]*txDirtyAcc
	closeOnce     sync.Once
}

type txDirtyAcc struct {
	mask   protocol.SliceMask
	stamps []protocol.DomainStampKind
}

func (a *txDirtyAcc) add(mask protocol.SliceMask, stamps ...protocol.DomainStampKind) {
	a.mask |= mask
	for _, st := range stamps {
		if !slices.Contains(a.stamps, st) {
			a.stamps = append(a.stamps, st)
		}
	}
}

func sqliteHasUserTables(ctx context.Context, pool *db.SqlPool) (bool, error) {
	var cnt int64
	if err := pool.Writer().QueryRowVal(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&cnt); err != nil {
		return false, err
	}
	return cnt > 0, nil
}

func nextMigrationBackupPath(backupDir string, tsMs int64) string {
	first := filepath.Join(backupDir, fmt.Sprintf("%d.db", tsMs))
	if _, err := os.Stat(first); os.IsNotExist(err) {
		return first
	}
	for n := 2; n <= 999; n++ {
		cand := filepath.Join(backupDir, fmt.Sprintf("%d-%d.db", tsMs, n))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(backupDir, fmt.Sprintf("%d-%d.db", tsMs, os.Getpid()))
}

func pruneOldMigrationBackups(backupDir string, keep int) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".db") {
			files = append(files, e.Name())
		}
	}
	if len(files) <= keep {
		return
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	for _, name := range files[keep:] {
		_ = os.Remove(filepath.Join(backupDir, name))
	}
}

func backupSQLiteBeforeMigration(ctx context.Context, pool *db.SqlPool, dbPath string) (string, error) {
	if dbPath == "" {
		return "", nil
	}
	hasTables, err := sqliteHasUserTables(ctx, pool)
	if err != nil || !hasTables {
		return "", err
	}
	pending, err := hasPendingMigrations(ctx, pool)
	if err != nil || !pending {
		return "", err
	}

	home := filepath.Dir(dbPath)
	if home == "" || home == "." {
		return "", nil
	}
	backupDir := filepath.Join(home, "backups", "migrations")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", wrapErr("create backup dir", err)
	}

	backupPath := nextMigrationBackupPath(backupDir, time.Now().UnixMilli())
	escaped := strings.ReplaceAll(backupPath, "'", "''")
	if err := pool.ExecScript(ctx, fmt.Sprintf("VACUUM INTO '%s';", escaped)); err != nil {
		return "", wrapErr("vacuum pre-migration sqlite backup", err)
	}
	slog.Info("created pre-migration sqlite backup", slog.String("backup", backupPath))
	pruneOldMigrationBackups(backupDir, migrationBackupsKeep)
	return backupPath, nil
}

func runMigrationsAndVerify(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	if err := checkUnknownMigrations(ctx, pool, dbPath); err != nil {
		if rep := schemaMismatch(err); rep != nil {
			slog.Error("database migration check failed",
				slog.String("backend", pool.Backend().String()),
				slog.String("detail", rep.FormatDetail()),
			)
		}
		return err
	}
	if pool.Backend() == db.BackendSQLite && dbPath != "" {
		if _, err := backupSQLiteBeforeMigration(ctx, pool, dbPath); err != nil {
			return err
		}
	}

	if _, err := migrationUp(ctx, pool, dbPath); err != nil {
		if rep := schemaMismatch(err); rep != nil {
			slog.Error("database migration check failed",
				slog.String("backend", pool.Backend().String()),
				slog.String("detail", rep.FormatDetail()),
			)
		}
		return err
	}
	if err := verifySchema(ctx, pool, dbPath); err != nil {
		if rep := schemaMismatch(err); rep != nil {
			slog.Error("post-migration database schema verification failed",
				slog.String("backend", pool.Backend().String()),
				slog.String("detail", rep.FormatDetail()),
			)
		}
		return err
	}
	return nil
}

// Open opens `<home>/server.db` with split SQLite read/write pools, runs all migrations,
// and verifies all 38 tables at column level.
func Open(ctx context.Context, home string) (*Database, error) {
	return OpenAt(ctx, filepath.Join(home, "server.db"))
}

// OpenAt opens a SQLite database at path with split read/write pools, runs migrations, and verifies schema.
func OpenAt(ctx context.Context, path string) (*Database, error) {
	return openConfig(ctx, db.SQLiteDatabaseConfig(path))
}

// OpenURL opens a SQLite database from a URL (`sqlite:...`).
func OpenURL(ctx context.Context, rawURL string) (*Database, error) {
	cfg, err := db.ParseDatabaseURL(rawURL)
	if err != nil {
		return nil, wrapErr("parse database url", err)
	}
	return openConfig(ctx, cfg)
}

var (
	testTemplateOnce  sync.Once
	testTemplateBytes []byte
)

func isGoTestBinary() bool {
	return flag.Lookup("test.v") != nil
}

func testTemplateCachePath() string {
	h := sha256.New()
	_, _ = h.Write([]byte("vv-store-tpl-v2\n"))
	for _, m := range sqlitedb.Migrations() {
		_, _ = h.Write([]byte(m.Version))
		_, _ = h.Write([]byte(m.SQL))
	}
	_, _ = h.Write([]byte(sqlitedb.CanonicalSchemaSQL))
	sum := h.Sum(nil)
	return filepath.Join(os.TempDir(), "vv-store-tpl-"+hex.EncodeToString(sum[:8])+".db")
}

func loadTestTemplateBytes() []byte {
	testTemplateOnce.Do(func() {
		cachePath := testTemplateCachePath()
		if raw, err := os.ReadFile(cachePath); err == nil && len(raw) > 0 {
			testTemplateBytes = raw
			return
		}
		tmpDir, err := os.MkdirTemp("", "vv-store-tpl-*")
		if err != nil {
			return
		}
		defer os.RemoveAll(tmpDir)
		tplPath := filepath.Join(tmpDir, "template.db")
		wCfg := db.WriterSQLiteConfig(tplPath).WithServerPragmas()
		rCfg := db.ReaderSQLiteConfig(tplPath, 1).WithServerPragmas()
		bg := context.Background()
		pool, err := db.OpenSQLiteSplit(bg, tplPath, wCfg, rCfg)
		if err != nil {
			return
		}
		if err := runMigrationsAndVerify(bg, pool, tplPath); err != nil {
			_ = pool.Close()
			return
		}
		_ = pool.ExecScript(bg, "PRAGMA wal_checkpoint(TRUNCATE);")
		if err := pool.Close(); err != nil {
			return
		}
		raw, err := os.ReadFile(tplPath)
		if err != nil || len(raw) == 0 {
			return
		}
		testTemplateBytes = raw
		if tf, err := os.CreateTemp(os.TempDir(), "vv-store-tpl-*.tmp"); err == nil {
			tmpFile := tf.Name()
			_, wErr := tf.Write(raw)
			cErr := tf.Close()
			if wErr == nil && cErr == nil {
				if os.Rename(tmpFile, cachePath) != nil {
					_ = os.Remove(tmpFile)
				}
			} else {
				_ = os.Remove(tmpFile)
			}
		}
	})
	return testTemplateBytes
}

// Tx is an opaque write-transaction handle owned by internal/store.
// Callers never depend on pkg/db or database/sql directly.
type Tx struct {
	raw *db.Tx
}

// OnCommit registers fn to run strictly after the enclosing transaction commits.
func (t *Tx) OnCommit(fn func()) {
	if t != nil && t.raw != nil {
		t.raw.OnCommit(fn)
	}
}

func openConfig(ctx context.Context, cfg db.DatabaseConfig) (*Database, error) {
	var pool *db.SqlPool
	var err error
	var dbPath string
	seededFromTemplate := false

	switch cfg.Backend {
	case db.BackendSQLite:
		if cfg.Path == "" {
			pool, err = db.OpenSQLiteInMemory(ctx)
			if err != nil {
				return nil, wrapErr("open in-memory sqlite", err)
			}
			if err := runMigrationsAndVerify(ctx, pool, ""); err != nil {
				_ = pool.Close()
				return nil, err
			}
		} else {
			dbPath = cfg.Path
			// Open writer first, migrate + verify + PRAGMA optimize(0x10002), then attach read pool.
			wCfg := db.WriterSQLiteConfig(dbPath).WithServerPragmas()
			rCfg := db.ReaderSQLiteConfig(dbPath, readPoolMaxConnections).WithServerPragmas()
			if isGoTestBinary() {
				if _, statErr := os.Stat(dbPath); os.IsNotExist(statErr) {
					if tpl := loadTestTemplateBytes(); len(tpl) > 0 {
						if mkErr := os.MkdirAll(filepath.Dir(dbPath), 0o755); mkErr == nil {
							if wErr := os.WriteFile(dbPath, tpl, 0o600); wErr == nil {
								seededFromTemplate = true
							}
						}
					}
				}
			}
			pool, err = db.OpenSQLiteSplit(ctx, dbPath, wCfg, rCfg)
			if err != nil {
				return nil, wrapErr("open split sqlite pools", err)
			}
			if !seededFromTemplate {
				if err := runMigrationsAndVerify(ctx, pool, dbPath); err != nil {
					_ = pool.Close()
					return nil, err
				}
			}
		}
	default:
		return nil, errCustom(fmt.Sprintf("unsupported database backend: %v", cfg.Backend))
	}

	if !seededFromTemplate {
		if repaired, err := sqliteQ(pool.Writer()).IssueRepairDriftedStatus(ctx); err != nil {
			slog.Warn("repair drifted issue statuses failed", slog.Any("error", err))
		} else if repaired > 0 {
			slog.Info("repaired drifted closed issue statuses on open", slog.Int64("rows", repaired))
		}
	}

	d := &Database{
		config:  cfg,
		pool:    pool,
		seq:     db.NewSeqAllocator(pool),
		outbox:  db.NewSqlOutbox(pool),
		tasks:   core.NewTaskGroup(context.Background()),
		txDirty: make(map[*db.Tx]*txDirtyAcc),
	}

	if cfg.Backend == db.BackendSQLite && dbPath != "" && !isGoTestBinary() {
		d.tasks.Every("sqlite-pragma-optimize", sqliteOptimizeInterval, func(tCtx context.Context) bool {
			pCtx, cancel := context.WithTimeout(tCtx, 10*time.Second)
			defer cancel()
			if err := d.pool.ExecScript(pCtx, "PRAGMA optimize;"); err != nil {
				slog.Debug("periodic sqlite PRAGMA optimize failed", slog.Any("error", err))
			}
			return true
		})
	}

	return d, nil
}

func (d *Database) rawPool() *db.SqlPool        { return d.pool }
func (d *Database) backend() db.Backend         { return d.pool.Backend() }
func (d *Database) dbConfig() db.DatabaseConfig { return d.config }
func (d *Database) Path() string                { return d.pool.Path() }

func (d *Database) reader() db.Executor { return d.pool.Reader() }

// SetOnDomainDirty registers a post-commit callback fired whenever a repository writes domain state.
func (d *Database) SetOnDomainDirty(fn func(protocol.SliceMask, []protocol.DomainStampKind)) {
	if fn == nil {
		d.onDomainDirty.Store(nil)
		return
	}
	d.onDomainDirty.Store(&fn)
}

func (d *Database) notifyDomainDirty(mask protocol.SliceMask, stamps ...protocol.DomainStampKind) {
	if mask == 0 && len(stamps) == 0 {
		return
	}
	if fn := d.onDomainDirty.Load(); fn != nil && *fn != nil {
		(*fn)(mask, stamps)
	}
}

func (d *Database) markTxDirty(tx *Tx, mask protocol.SliceMask, stamps ...protocol.DomainStampKind) {
	if tx == nil || tx.raw == nil || (mask == 0 && len(stamps) == 0) {
		return
	}
	rawTx := tx.raw
	d.txDirtyMu.Lock()
	acc := d.txDirty[rawTx]
	if acc != nil {
		acc.add(mask, stamps...)
		d.txDirtyMu.Unlock()
		return
	}
	d.txDirtyMu.Unlock()
	cp := append([]protocol.DomainStampKind(nil), stamps...)
	rawTx.OnCommit(func() { d.notifyDomainDirty(mask, cp...) })
}

func (d *Database) runTrackedWriteTx(rawTx *db.Tx, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *Tx) error) error {
	acc := &txDirtyAcc{}
	acc.add(mask, stamps...)
	d.txDirtyMu.Lock()
	d.txDirty[rawTx] = acc
	d.txDirtyMu.Unlock()
	defer func() {
		d.txDirtyMu.Lock()
		delete(d.txDirty, rawTx)
		d.txDirtyMu.Unlock()
	}()
	if err := fn(&Tx{raw: rawTx}); err != nil {
		return err
	}
	d.txDirtyMu.Lock()
	finalMask := acc.mask
	finalStamps := append([]protocol.DomainStampKind(nil), acc.stamps...)
	d.txDirtyMu.Unlock()
	if finalMask != 0 || len(finalStamps) > 0 {
		rawTx.OnCommit(func() { d.notifyDomainDirty(finalMask, finalStamps...) })
	}
	return nil
}

// WriteTx executes fn inside a write transaction and emits the unioned dirty mask and deduplicated
// stamps via OnDomainDirty strictly once after Commit succeeds. Rolled-back transactions never fire.
func (d *Database) WriteTx(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *Tx) error) error {
	_, _, err := db.RunTx(ctx, d.pool, func(tx *db.Tx) (struct{}, error) {
		return struct{}{}, d.runTrackedWriteTx(tx, mask, stamps, fn)
	})
	return err
}

// WriteTxRetry executes fn inside a CAS revision-retry write transaction and emits the unioned dirty
// mask and deduplicated stamps via OnDomainDirty strictly once after the winning attempt commits.
func (d *Database) WriteTxRetry(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *Tx) error) error {
	_, _, err := db.RunTxRetry(ctx, d.pool, db.TxOptions{
		MaxAttempts: DefaultCASAttempts,
		IsRetryable: IsRevisionConflict,
	}, func(tx *db.Tx) (struct{}, error) {
		return struct{}{}, d.runTrackedWriteTx(tx, mask, stamps, fn)
	})
	return err
}

func (d *Database) beginReadTx(ctx context.Context) (*db.Tx, error) {
	tx, err := d.pool.BeginRead(ctx)
	if err != nil {
		return nil, wrapErr("begin read tx", err)
	}
	return tx, nil
}

// NextSeq atomically allocates the next monotonic counter value strictly above atLeast.
func (d *Database) NextSeq(ctx context.Context, name string, atLeast int64) (int64, error) {
	n, err := d.seq.NextSeq(ctx, name, atLeast)
	if err != nil {
		return 0, wrapErr("next seq", err)
	}
	return n, nil
}

// Close stops background optimization and cleanly closes read and write pools.
func (d *Database) Close() error {
	var err error
	d.closeOnce.Do(func() {
		if d.tasks != nil {
			d.tasks.Shutdown(5 * time.Second)
		}
		err = d.pool.Close()
	})
	return err
}
