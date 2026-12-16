package db

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	_ "modernc.org/sqlite"
)

// DefaultSQLiteReaderConns returns max(4, runtime.NumCPU()), capped cleanly for SQLite WAL readers.
func DefaultSQLiteReaderConns() int {
	n := runtime.NumCPU()
	if n < 4 {
		return 4
	}
	return n
}

func isGoTestBinary() bool {
	return flag.Lookup("test.v") != nil
}

// buildSQLiteDSN builds a modernc.org/sqlite DSN with explicit _txlock and _pragma query params.
func buildSQLiteDSN(cfg SQLiteConfig) string {
	var base string
	if cfg.Path == "" {
		base = ":memory:"
	} else {
		// Use file: URI so paths with special characters and query params parse unambiguously.
		clean := filepath.ToSlash(cfg.Path)
		u := &url.URL{
			Scheme: "file",
			Path:   clean,
		}
		base = u.String()
	}

	var params []string
	busyMs := cfg.BusyTimeout.Milliseconds()
	if busyMs <= 0 {
		busyMs = DefaultSQLiteBusyTimeout.Milliseconds()
	}
	params = append(params, fmt.Sprintf("_pragma=busy_timeout(%d)", busyMs))

	if cfg.ReadOnly {
		params = append(params, "_pragma=query_only(ON)")
		if cfg.Path != "" {
			params = append(params, "mode=ro")
		}
	} else {
		params = append(params, "_txlock=immediate")
		if cfg.Path != "" {
			if cfg.CreateIfMissing {
				params = append(params, "mode=rwc")
			} else {
				params = append(params, "mode=rw")
			}
		}
		if cfg.WALMode && cfg.Path != "" {
			syncPragma := "_pragma=synchronous(NORMAL)"
			if isGoTestBinary() {
				syncPragma = "_pragma=synchronous(OFF)"
			}
			params = append(params,
				"_pragma=journal_mode(WAL)",
				syncPragma,
				fmt.Sprintf("_pragma=journal_size_limit(%s)", DefaultSQLiteJournalSizeLimitBytes),
			)
		}
		if cfg.ForeignKeys {
			params = append(params, "_pragma=foreign_keys(ON)")
		}
	}

	if cfg.CacheSizeKiB != "" {
		params = append(params, fmt.Sprintf("_pragma=cache_size(%s)", cfg.CacheSizeKiB))
	}
	if cfg.TempStore != "" {
		params = append(params, fmt.Sprintf("_pragma=temp_store(%s)", cfg.TempStore))
	}
	if cfg.MmapSizeBytes != "" {
		params = append(params, fmt.Sprintf("_pragma=mmap_size(%s)", cfg.MmapSizeBytes))
	}

	return base + "?" + strings.Join(params, "&")
}

func openSingleSQLiteDB(ctx context.Context, cfg SQLiteConfig) (*sql.DB, error) {
	if !cfg.ReadOnly && cfg.CreateIfMissing && cfg.Path != "" {
		dir := filepath.Dir(cfg.Path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, &EngineError{Kind: EngineErrIO, Msg: "create sqlite parent directory", Cause: err}
			}
		}
	}

	dsn := buildSQLiteDSN(cfg)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, &EngineError{Kind: EngineErrDriver, Msg: "open sqlite driver", Cause: err}
	}

	maxConns := max(cfg.MaxConnections, 1)
	if !cfg.ReadOnly {
		// Enforce single-writer invariant at the Go pool layer to prevent SQLITE_BUSY lock upgrades.
		maxConns = 1
	}
	sqlDB.SetMaxOpenConns(maxConns)
	if cfg.MinConnections > 0 && cfg.MinConnections <= maxConns {
		sqlDB.SetMaxIdleConns(cfg.MinConnections)
	} else {
		sqlDB.SetMaxIdleConns(maxConns)
	}
	if cfg.KeepAlive || cfg.Path == "" {
		sqlDB.SetConnMaxIdleTime(0)
		sqlDB.SetConnMaxLifetime(0)
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, &EngineError{Kind: EngineErrDriver, Msg: "ping sqlite connection", Cause: err}
	}
	return sqlDB, nil
}

// OpenSQLite opens a single SQLite pool according to cfg (ideal for :memory: or local state.db).
func OpenSQLite(ctx context.Context, cfg SQLiteConfig) (*SqlPool, error) {
	sqlDB, err := openSingleSQLiteDB(ctx, cfg)
	if err != nil {
		return nil, err
	}
	stmts := newStmtCache()
	return &SqlPool{
		backend:    BackendSQLite,
		writeDB:    sqlDB,
		readDB:     sqlDB,
		writeStmts: stmts,
		readStmts:  stmts,
		isSplit:    false,
		path:       cfg.Path,
		metrics:    NewQueryMetrics(cfg.SlowQueryThreshold),
	}, nil
}

// OpenSQLiteFile opens a single-writer WAL-mode local SQLite file (default local store for CLI, machine node, desktop state.db).
func OpenSQLiteFile(ctx context.Context, path string) (*SqlPool, error) {
	cfg := WriterSQLiteConfig(path).WithServerPragmas()
	cfg.SlowQueryThreshold = 0
	return OpenSQLite(ctx, cfg)
}

// OpenSQLiteInMemory opens a single-connection in-memory SQLite pool with foreign keys enabled.
func OpenSQLiteInMemory(ctx context.Context) (*SqlPool, error) {
	return OpenSQLite(ctx, InMemorySQLiteConfig())
}

// OpenSQLiteSplit opens physically separated SQLite writePool (MaxOpenConns=1, _txlock=immediate, WAL,
// busy_timeout=5000, foreign_keys=ON) and readPool (query_only=ON, multi-reader concurrency).
// The writer pool is opened and initialized first so the database file and WAL journal exist before readers connect.
func OpenSQLiteSplit(ctx context.Context, path string, writeCfg SQLiteConfig, readCfg SQLiteConfig) (*SqlPool, error) {
	if path == "" {
		return nil, &EngineError{Kind: EngineErrConfig, Msg: "split SQLite pools require a non-empty file path"}
	}
	writeCfg.Path = path
	writeCfg.ReadOnly = false
	writeCfg.MaxConnections = 1

	writeDB, err := openSingleSQLiteDB(ctx, writeCfg)
	if err != nil {
		return nil, err
	}
	// Ensure the DB file & WAL header are materialized on disk before read-only connections open it.
	if _, err := writeDB.ExecContext(ctx, "PRAGMA journal_mode=WAL;"); err != nil {
		_ = writeDB.Close()
		return nil, &EngineError{Kind: EngineErrDriver, Msg: "initialize sqlite WAL mode", Cause: err}
	}

	readCfg.Path = path
	readCfg.ReadOnly = true
	readCfg.CreateIfMissing = false
	if readCfg.MaxConnections < 1 {
		readCfg.MaxConnections = DefaultSQLiteReaderConns()
	}

	readDB, err := openSingleSQLiteDB(ctx, readCfg)
	if err != nil {
		_ = writeDB.Close()
		return nil, err
	}

	return &SqlPool{
		backend:    BackendSQLite,
		writeDB:    writeDB,
		readDB:     readDB,
		writeStmts: newStmtCache(),
		readStmts:  newStmtCache(),
		isSplit:    true,
		path:       path,
		metrics:    NewQueryMetrics(writeCfg.SlowQueryThreshold),
	}, nil
}
