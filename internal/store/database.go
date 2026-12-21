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
//   - Durable execution tables (6 `durable_*` tables) run on DurableStore.
type Database struct {
	config        db.DatabaseConfig
	pool          *db.SqlPool
	seq           *db.SeqAllocator
	outbox        *db.SqlOutbox
	durable       *DurableStore
	tasks         *core.TaskGroup
	onDomainDirty atomic.Pointer[func(protocol.SliceMask, []protocol.DomainStampKind)]
	closeOnce     sync.Once
}

func hasPreSquashServerMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	const existsSQL = `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'seaql_server_migrations' LIMIT 1`
	var one int
	err := pool.Writer().QueryRowVal(ctx, existsSQL).Scan(&one)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	rows, err := pool.Writer().QueryVal(ctx, fmt.Sprintf(`SELECT version FROM "%s"`, ServerMigrationsTable))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	hasAny := false
	for rows.Next() {
		hasAny = true
		var v string
		if err := rows.Scan(&v); err != nil {
			return false, err
		}
		if v == BaselineMigrationVersion {
			return false, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return hasAny, nil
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

func backupSQLiteBeforeMigration(ctx context.Context, pool *db.SqlPool, dbPath string, forceBackup bool) (string, error) {
	if dbPath == "" {
		return "", nil
	}
	hasTables, err := sqliteHasUserTables(ctx, pool)
	if err != nil || !hasTables {
		return "", err
	}
	if !forceBackup {
		srvPending, err := HasPendingServerMigrations(ctx, pool)
		if err != nil {
			return "", err
		}
		durPending, err := HasPendingDurableMigrations(ctx, pool)
		if err != nil {
			return "", err
		}
		if !srvPending && !durPending {
			return "", nil
		}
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
	preSquash, err := hasPreSquashServerMigrations(ctx, pool)
	if err != nil {
		return wrapErr("check pre-squash migrations", err)
	}
	if pool.Backend() == db.BackendSQLite && dbPath != "" {
		if _, err := backupSQLiteBeforeMigration(ctx, pool, dbPath, preSquash); err != nil {
			return err
		}
	}
	if preSquash {
		slog.Info("clearing pre-squash server migration history before applying baseline",
			slog.String("backend", pool.Backend().String()),
			slog.String("baseline", BaselineMigrationVersion),
		)
		if err := pool.ExecScript(ctx, fmt.Sprintf(`DELETE FROM "%s";`, ServerMigrationsTable)); err != nil {
			return wrapErr("clear pre-squash history", err)
		}
	}

	if _, err := MigrationUp(ctx, pool); err != nil {
		return err
	}
	if err := VerifySchema(ctx, pool, dbPath); err != nil {
		if rep := SchemaMismatch(err); rep != nil {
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
	return OpenConfig(ctx, db.SQLiteDatabaseConfig(path))
}

// OpenURL opens a SQLite database from a URL (`sqlite:...`).
func OpenURL(ctx context.Context, rawURL string) (*Database, error) {
	cfg, err := db.ParseDatabaseURL(rawURL)
	if err != nil {
		return nil, wrapErr("parse database url", err)
	}
	return OpenConfig(ctx, cfg)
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
	_, _ = h.Write([]byte("vv-store-tpl-v1\n"))
	for _, m := range sqlitedb.ServerMigrations() {
		_, _ = h.Write([]byte(m.Version))
		_, _ = h.Write([]byte(m.Filename))
		_, _ = h.Write([]byte(m.SQL))
	}
	for _, m := range sqlitedb.DurableMigrations() {
		_, _ = h.Write([]byte(m.Version))
		_, _ = h.Write([]byte(m.Filename))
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

// OpenConfig opens a SQLite (split pools) database, runs all migrations, and verifies all 38 tables.
func OpenConfig(ctx context.Context, cfg db.DatabaseConfig) (*Database, error) {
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
		durable: NewDurableStore(pool),
		tasks:   core.NewTaskGroup(context.Background()),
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

func (d *Database) Pool() *db.SqlPool         { return d.pool }
func (d *Database) Backend() db.Backend       { return d.pool.Backend() }
func (d *Database) Config() db.DatabaseConfig { return d.config }
func (d *Database) Path() string              { return d.pool.Path() }
func (d *Database) Metrics() *db.QueryMetrics { return d.pool.Metrics() }
func (d *Database) Durable() *DurableStore    { return d.durable }

func (d *Database) writer() db.Executor { return d.pool.Writer() }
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

func (d *Database) markTxDirty(tx *db.Tx, mask protocol.SliceMask, stamps ...protocol.DomainStampKind) {
	if tx == nil || (mask == 0 && len(stamps) == 0) {
		return
	}
	cp := append([]protocol.DomainStampKind(nil), stamps...)
	tx.OnCommit(func() { d.notifyDomainDirty(mask, cp...) })
}

// WriteTx executes fn inside a write transaction and emits (mask, stamps) via OnDomainDirty
// strictly after Commit succeeds. Rolled-back transactions never fire the dirty hook.
func (d *Database) WriteTx(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *db.Tx) error) error {
	_, _, err := db.RunTx(ctx, d.pool, func(tx *db.Tx) (struct{}, error) {
		if err := fn(tx); err != nil {
			return struct{}{}, err
		}
		d.markTxDirty(tx, mask, stamps...)
		return struct{}{}, nil
	})
	return err
}

// WriteTxRetry executes fn inside a CAS revision-retry write transaction and emits (mask, stamps)
// via OnDomainDirty strictly once after the winning attempt commits.
func (d *Database) WriteTxRetry(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *db.Tx) error) error {
	_, _, err := db.RunTxRetry(ctx, d.pool, db.TxOptions{
		MaxAttempts: DefaultCASAttempts,
		IsRetryable: IsRevisionConflict,
	}, func(tx *db.Tx) (struct{}, error) {
		if err := fn(tx); err != nil {
			return struct{}{}, err
		}
		d.markTxDirty(tx, mask, stamps...)
		return struct{}{}, nil
	})
	return err
}

// EnqueueOutboxInTx enqueues a transactional outbox item inside an active WriteTx.
func (d *Database) EnqueueOutboxInTx(ctx context.Context, tx *db.Tx, topic, payloadJSON string, nowMs int64) (int64, error) {
	id, err := d.outbox.EnqueueInTx(ctx, tx, topic, payloadJSON, nowMs, nowMs)
	return id, wrapErr("database.enqueue_outbox_in_tx", err)
}

// BeginTx starts an explicit write transaction (`BEGIN IMMEDIATE` on SQLite).
func (d *Database) BeginTx(ctx context.Context) (*db.Tx, error) {
	tx, err := d.pool.BeginWrite(ctx)
	if err != nil {
		return nil, wrapErr("begin write tx", err)
	}
	return tx, nil
}

// BeginReadTx starts a consistent read-only snapshot transaction on the read pool.
func (d *Database) BeginReadTx(ctx context.Context) (*db.Tx, error) {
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

// NextSeqInTx atomically allocates the next monotonic counter value strictly above atLeast inside tx.
func (d *Database) NextSeqInTx(ctx context.Context, tx *db.Tx, name string, atLeast int64) (int64, error) {
	n, err := d.seq.NextSeqInTx(ctx, tx, name, atLeast)
	if err != nil {
		return 0, wrapErr("next seq in tx", err)
	}
	return n, nil
}

// RunPragmaOptimize executes PRAGMA optimize on SQLite.
func (d *Database) RunPragmaOptimize(ctx context.Context) error {
	return wrapErr("pragma optimize", d.pool.ExecScript(ctx, "PRAGMA optimize;"))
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
