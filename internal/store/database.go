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

	// MigrationsTable records applied SQLite schema migrations (`0001_init`, `0002_...`).
	MigrationsTable = "schema_migrations"

	// InitMigrationVersion is the squashed initial schema migration version.
	InitMigrationVersion = "0001_init"

	legacySeaQLMigrationsTable = "seaql_server_migrations"
	legacySeaQLDurableTable    = "seaql_migrations"
	legacySquashAnchor         = "m20261216_000002_full_structural_upgrade"
	legacyDropBindingVersion   = "m20261217_000001_drop_channel_agent_binding"
	legacyVivianProfileVersion = "m20261219_000001_vivian_agent_profile"
)

var legacyKnownVersions = map[string]struct{}{
	"m20261203_000001_baseline":                         {},
	"m20261206_000001_split_issue_refining":             {},
	"m20261206_000002_platform_spine_and_session_inbox": {},
	"m20261206_000003_session_spine_cleanup":            {},
	"m20261207_000001_issue_comment_mentions":           {},
	"m20261208_000001_secondary_indexes_and_domain_kv":  {},
	"m20261209_000001_perf_partial_indexes":             {},
	"m20261210_000001_users_and_team_auth":              {},
	"m20261212_000001_note_comments":                    {},
	"m20261212_000002_channel_resident_agent":           {},
	"m20261215_000001_session_questions":                {},
	"m20261216_000001_structured_session_upgrade":       {},
	legacySquashAnchor:                                  {},
	legacyDropBindingVersion:                            {},
	legacyVivianProfileVersion:                          {},
}

// migrationHooks attaches optional in-transaction Go data-upgrade hooks keyed by
// migration version (e.g., "0004_example"). Keep empty unless SQL alone cannot express
// the upgrade (e.g., CRDT or structured JSON rewriting).
var migrationHooks = map[string]func(ctx context.Context, tx *db.Tx) error{}

func buildMigrations() []db.Migration {
	migs := sqlitedb.Migrations()
	for i := range migs {
		if hook, ok := migrationHooks[migs[i].Version]; ok {
			migs[i].After = hook
		}
	}
	return migs
}

// Migrations is the ordered list of forward-only SQLite migrations auto-discovered
// from internal/store/sqlite/migrations/*.up.sql.
var Migrations = buildMigrations()

// Database is the single shared SQLite database handle:
//   - Physically separated writePool (MaxOpenConns=1, _txlock=immediate, WAL)
//     and readPool (query_only=ON, max=6).
//   - Mechanism tables (`seq_counter`, `outbox_item`) run on kit/db SeqAllocator and SqlOutbox.
//   - Durable execution tables (6 `durable_*` tables) run on DurableStore.
type Database struct {
	config    db.DatabaseConfig
	pool      *db.SqlPool
	seq       *db.SeqAllocator
	outbox    *db.SqlOutbox
	durable   *DurableStore
	tasks     *core.TaskGroup
	onDirty   atomic.Pointer[func(protocol.SliceMask)]
	closeOnce sync.Once
}

func sqliteHasTable(ctx context.Context, pool *db.SqlPool, table string) (bool, error) {
	var one int
	err := pool.Writer().QueryRowVal(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1`, db.TextVal(table)).Scan(&one)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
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
	slices.Sort(files)
	slices.Reverse(files)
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
	pending, err := HasPendingMigrations(ctx, pool)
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

// checkUnknownMigrations rejects databases whose migration history contains versions
// unknown to this binary (either in schema_migrations or legacy seaql_server_migrations).
func checkUnknownMigrations(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	if unknown, err := db.UnknownAppliedMigrations(ctx, pool, MigrationsTable, Migrations); err != nil {
		return wrapErr("check unknown migrations", err)
	} else if len(unknown) > 0 {
		applied, _ := listAppliedMigrations(ctx, pool, map[string]struct{}{MigrationsTable: {}})
		return errSchemaMismatch(&db.SchemaMismatchReport{
			Backend:           pool.Backend(),
			DBPath:            dbPath,
			MigrationsTable:   MigrationsTable,
			AppliedMigrations: applied,
			UnknownMigrations: unknown,
		})
	}
	hasNew, err := sqliteHasTable(ctx, pool, MigrationsTable)
	if err != nil || hasNew {
		return err
	}
	hasLegacy, err := sqliteHasTable(ctx, pool, legacySeaQLMigrationsTable)
	if err != nil || !hasLegacy {
		return err
	}
	rows, err := pool.Writer().QueryVal(ctx, fmt.Sprintf(`SELECT "version" FROM "%s" ORDER BY "version"`, legacySeaQLMigrationsTable))
	if err != nil {
		return wrapErr("list legacy migrations", err)
	}
	defer rows.Close()
	var applied, unknown []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return wrapErr("scan legacy migration", err)
		}
		applied = append(applied, v)
		if _, ok := legacyKnownVersions[v]; !ok {
			unknown = append(unknown, v)
		}
	}
	if err := rows.Err(); err != nil {
		return wrapErr("iterate legacy migrations", err)
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return errSchemaMismatch(&db.SchemaMismatchReport{
			Backend:           pool.Backend(),
			DBPath:            dbPath,
			MigrationsTable:   legacySeaQLMigrationsTable,
			AppliedMigrations: applied,
			UnknownMigrations: unknown,
		})
	}
	return nil
}

// adoptLegacySeaQLHistory seamlessly hands off pre-simplification alpha/dev databases
// that already reached the squashed 0014+ schema into `schema_migrations`,
// mapping any already-applied 0015/0016 versions so remaining forward SQL runs once.
func adoptLegacySeaQLHistory(ctx context.Context, pool *db.SqlPool, nowSec int64) error {
	hasNew, err := sqliteHasTable(ctx, pool, MigrationsTable)
	if err != nil || hasNew {
		return err
	}
	hasLegacy, err := sqliteHasTable(ctx, pool, legacySeaQLMigrationsTable)
	if err != nil || !hasLegacy {
		return err
	}

	rows, err := pool.Writer().QueryVal(ctx, fmt.Sprintf(`SELECT "version" FROM "%s"`, legacySeaQLMigrationsTable))
	if err != nil {
		return err
	}
	legacySet := make(map[string]struct{})
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return err
		}
		legacySet[v] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	if _, ok := legacySet[legacySquashAnchor]; !ok {
		return nil
	}

	adopted := []string{InitMigrationVersion}
	if _, ok := legacySet[legacyDropBindingVersion]; ok {
		adopted = append(adopted, "0002_drop_channel_agent_binding")
	}
	if _, ok := legacySet[legacyVivianProfileVersion]; ok {
		adopted = append(adopted, "0003_vivian_agent_profile")
	}

	_, _, err = db.RunTx(ctx, pool, func(tx *db.Tx) (struct{}, error) {
		initScript := fmt.Sprintf(
			`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" INTEGER NOT NULL);`+
				`DROP TABLE IF EXISTS "%s";`+
				`DROP TABLE IF EXISTS "%s";`,
			MigrationsTable, legacySeaQLMigrationsTable, legacySeaQLDurableTable,
		)
		if err := tx.ExecScript(ctx, initScript); err != nil {
			return struct{}{}, err
		}
		recSQL := fmt.Sprintf(`INSERT OR IGNORE INTO "%s" ("version", "applied_at") VALUES (?, ?)`, MigrationsTable)
		for _, v := range adopted {
			if _, err := tx.ExecVal(ctx, recSQL, db.TextVal(v), db.IntVal(nowSec)); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}

// PendingMigrations returns unapplied migration versions without mutating the database.
func PendingMigrations(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	return db.PendingMigrations(ctx, pool, MigrationsTable, Migrations)
}

// HasPendingMigrations reports whether any migration is pending.
func HasPendingMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, MigrationsTable, Migrations)
}

// MigrationUp checks for ahead-of-binary migrations, hands off legacy SeaQL history if present,
// and applies all pending numbered `.up.sql` migrations atomically.
func MigrationUp(ctx context.Context, pool *db.SqlPool, dbPath string) ([]string, error) {
	nowSec := time.Now().Unix()

	if err := checkUnknownMigrations(ctx, pool, dbPath); err != nil {
		return nil, err
	}
	if err := adoptLegacySeaQLHistory(ctx, pool, nowSec); err != nil {
		return nil, wrapErr("adopt legacy migration history", err)
	}
	applied, err := db.RunMigrations(ctx, pool, MigrationsTable, Migrations, nowSec)
	if err != nil {
		return applied, wrapErr("run migrations", err)
	}
	return applied, nil
}

func runMigrationsAndVerify(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	if err := checkUnknownMigrations(ctx, pool, dbPath); err != nil {
		if rep := SchemaMismatch(err); rep != nil {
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

	if _, err := MigrationUp(ctx, pool, dbPath); err != nil {
		if rep := SchemaMismatch(err); rep != nil {
			slog.Error("database migration check failed",
				slog.String("backend", pool.Backend().String()),
				slog.String("detail", rep.FormatDetail()),
			)
		}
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
// and verifies all canonical tables at column level.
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

// OpenConfig opens a SQLite (split pools) database, runs all migrations, and verifies schema.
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

// SetOnDirty registers a post-commit callback fired whenever a repository writes domain state.
func (d *Database) SetOnDirty(fn func(protocol.SliceMask)) {
	if fn == nil {
		d.onDirty.Store(nil)
		return
	}
	d.onDirty.Store(&fn)
}

func (d *Database) notifyDirty(mask protocol.SliceMask) {
	if mask == 0 {
		return
	}
	if fn := d.onDirty.Load(); fn != nil && *fn != nil {
		(*fn)(mask)
	}
}

func (d *Database) markTxDirty(tx *db.Tx, mask protocol.SliceMask) {
	if tx == nil || mask == 0 {
		return
	}
	tx.OnCommit(func() { d.notifyDirty(mask) })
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

var (
	expectedSchemaOnce sync.Once
	expectedSchema     []db.ExpectedTable
)

// ExpectedFullSchema returns ExpectedTable descriptors for all canonical SQLite tables
// derived once from embedded internal/store/sqlite/schema.sql.
func ExpectedFullSchema() []db.ExpectedTable {
	expectedSchemaOnce.Do(func() {
		ctx := context.Background()
		pool, err := db.OpenSQLiteInMemory(ctx)
		if err != nil {
			panic(fmt.Sprintf("store: open in-memory sqlite for canonical schema: %v", err))
		}
		defer func() { _ = pool.Close() }()

		if err := pool.ExecScript(ctx, sqlitedb.CanonicalSchemaSQL); err != nil {
			panic(fmt.Sprintf("store: load canonical schema.sql: %v", err))
		}
		tables, err := db.ListExistingTables(ctx, pool, sqliteFTSPrefixes)
		if err != nil {
			panic(fmt.Sprintf("store: list canonical tables: %v", err))
		}
		colsByTable, err := db.LoadActualColumns(ctx, pool, tables)
		if err != nil {
			panic(fmt.Sprintf("store: load canonical columns: %v", err))
		}

		names := make([]string, 0, len(tables))
		for name := range tables {
			names = append(names, name)
		}
		slices.Sort(names)

		out := make([]db.ExpectedTable, 0, len(names))
		for _, name := range names {
			actual := colsByTable[name]
			colNames := make([]string, len(actual))
			for i, c := range actual {
				colNames[i] = c.Name
			}
			out = append(out, db.ExpectedTable{Name: name, Columns: colNames})
		}
		expectedSchema = out
	})
	return slices.Clone(expectedSchema)
}
