package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DBTX matches sqlc's generated database/sql execution contract so SqlPool readers/writers
// and *Tx can be passed directly into pkg/db/{sqlite,postgres}/generated.New(exec) while
// preserving SQLite prepared-statement caching and QueryMetrics telemetry.
type DBTX interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	PrepareContext(context.Context, string) (*sql.Stmt, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Executor is the unified execution interface satisfied by SqlPool writers/readers and Tx.
type Executor interface {
	DBTX
	Backend() Backend
	ExecVal(ctx context.Context, query string, args ...Val) (sql.Result, error)
	QueryVal(ctx context.Context, query string, args ...Val) (*sql.Rows, error)
	QueryRowVal(ctx context.Context, query string, args ...Val) *sql.Row
	ExecScript(ctx context.Context, script string) error
}

// SqlPool is the unified dual-backend connection pool handle:
//   - On SQLite (always built-in, modernc.org/sqlite, CGO_ENABLED=0): supports physically
//     separated writePool (MaxOpenConns=1, _txlock=immediate, WAL) and readPool (query_only=ON,
//     multi-reader concurrency).
//   - On PostgreSQL (behind `//go:build team`, pgxpool): shared high-concurrency pool.
type SqlPool struct {
	backend    Backend
	writeDB    *sql.DB
	readDB     *sql.DB
	writeStmts *stmtCache
	readStmts  *stmtCache
	isSplit    bool
	path       string
	metrics    *QueryMetrics
	pgCloser   func()
	pgExecFn   func(ctx context.Context, script string) error
	pgTxExecFn func(ctx context.Context, tx *sql.Tx, script string) error
}

// Backend returns BackendSQLite or BackendPostgres.
func (p *SqlPool) Backend() Backend { return p.backend }

// Path returns the local SQLite file path, or empty string for in-memory / PostgreSQL pools.
func (p *SqlPool) Path() string { return p.path }

// WriteDB returns the underlying writer *sql.DB pool.
func (p *SqlPool) WriteDB() *sql.DB { return p.writeDB }

// ReadDB returns the underlying reader *sql.DB pool (same as WriteDB when not split).
func (p *SqlPool) ReadDB() *sql.DB { return p.readDB }

// IsSplit reports whether this pool uses physically separate write and read pools.
func (p *SqlPool) IsSplit() bool { return p.isSplit }

// Metrics returns the lock-free query latency metrics tracker.
func (p *SqlPool) Metrics() *QueryMetrics { return p.metrics }

// Writer returns an Executor targeting the write pool.
func (p *SqlPool) Writer() Executor {
	return &poolExec{pool: p, db: p.writeDB, stmts: p.writeStmts, op: "write"}
}

// Reader returns an Executor targeting the read pool.
func (p *SqlPool) Reader() Executor {
	return &poolExec{pool: p, db: p.readDB, stmts: p.readStmts, op: "read"}
}

// OpenConfig opens a SQLite (split read/write by default for files) or PostgreSQL SqlPool.
func OpenConfig(ctx context.Context, cfg DatabaseConfig) (*SqlPool, error) {
	switch cfg.Backend {
	case BackendSQLite:
		if cfg.Path == "" {
			return OpenSQLite(ctx, InMemorySQLiteConfig())
		}
		wCfg := WriterSQLiteConfig(cfg.Path).WithServerPragmas()
		rCfg := ReaderSQLiteConfig(cfg.Path, DefaultSQLiteReaderConns()).WithServerPragmas()
		return OpenSQLiteSplit(ctx, cfg.Path, wCfg, rCfg)
	case BackendPostgres:
		return OpenPostgres(ctx, cfg.Postgres)
	default:
		return nil, &EngineError{Kind: EngineErrConfig, Msg: fmt.Sprintf("unsupported backend %v", cfg.Backend)}
	}
}

// OpenURL parses a sqlite:/postgres:// URL and opens the corresponding SqlPool.
func OpenURL(ctx context.Context, rawURL string) (*SqlPool, error) {
	cfg, err := ParseDatabaseURL(rawURL)
	if err != nil {
		return nil, err
	}
	return OpenConfig(ctx, cfg)
}

// BeginWrite starts a write transaction. On SQLite, writeDB is configured with
// _txlock=immediate and MaxOpenConns(1), so writes serialize cleanly at BEGIN IMMEDIATE.
func (p *SqlPool) BeginWrite(ctx context.Context) (*Tx, error) {
	sqlTx, err := p.writeDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: false})
	if err != nil {
		return nil, err
	}
	return &Tx{
		tx:         sqlTx,
		backend:    p.backend,
		metrics:    p.metrics,
		hooks:      NewPostCommitHooks(),
		pgTxExecFn: p.pgTxExecFn,
	}, nil
}

// BeginRead starts a read-only snapshot transaction on the read pool.
func (p *SqlPool) BeginRead(ctx context.Context) (*Tx, error) {
	sqlTx, err := p.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return &Tx{
		tx:         sqlTx,
		backend:    p.backend,
		metrics:    p.metrics,
		hooks:      NewPostCommitHooks(),
		pgTxExecFn: p.pgTxExecFn,
	}, nil
}

// ExecScript executes a multi-statement SQL script on the write pool.
func (p *SqlPool) ExecScript(ctx context.Context, script string) error {
	return p.Writer().ExecScript(ctx, script)
}

// Close shuts down read and write pools cleanly (running WAL checkpoint on SQLite).
func (p *SqlPool) Close() error {
	p.closeStmts()
	var errs []error
	if p.isSplit && p.readDB != nil && p.readDB != p.writeDB {
		if err := p.readDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if p.backend == BackendSQLite && p.writeDB != nil && p.path != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _ = p.writeDB.ExecContext(ctx, "PRAGMA optimize; PRAGMA wal_checkpoint(TRUNCATE);")
		cancel()
	}
	if p.writeDB != nil {
		if err := p.writeDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if p.pgCloser != nil {
		p.pgCloser()
	}
	return errors.Join(errs...)
}

type poolExec struct {
	pool  *SqlPool
	db    *sql.DB
	stmts *stmtCache
	op    string
}

func (p *SqlPool) invalidateStmts() {
	if p.writeStmts != nil {
		p.writeStmts.invalidate()
	}
	if p.readStmts != nil && p.readStmts != p.writeStmts {
		p.readStmts.invalidate()
	}
}

func (p *SqlPool) closeStmts() {
	if p.readStmts != nil && p.readStmts != p.writeStmts {
		p.readStmts.closeAll()
	}
	if p.writeStmts != nil {
		p.writeStmts.closeAll()
	}
}

func (e *poolExec) Backend() Backend { return e.pool.backend }

func (e *poolExec) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return e.db.PrepareContext(ctx, query)
}

func (e *poolExec) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	start := time.Now()
	var (
		res sql.Result
		err error
	)
	if stmt, ok := e.stmts.getOrPrepare(ctx, e.db, query); ok {
		res, err = stmt.ExecContext(ctx, args...)
	} else {
		res, err = e.db.ExecContext(ctx, query, args...)
	}
	e.pool.metrics.Record(e.op+".exec", query, time.Since(start))
	return res, err
}

func (e *poolExec) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	var (
		rows *sql.Rows
		err  error
	)
	if stmt, ok := e.stmts.getOrPrepare(ctx, e.db, query); ok {
		rows, err = stmt.QueryContext(ctx, args...)
	} else {
		rows, err = e.db.QueryContext(ctx, query, args...)
	}
	e.pool.metrics.Record(e.op+".query", query, time.Since(start))
	return rows, err
}

func (e *poolExec) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	start := time.Now()
	var row *sql.Row
	if stmt, ok := e.stmts.getOrPrepare(ctx, e.db, query); ok {
		row = stmt.QueryRowContext(ctx, args...)
	} else {
		row = e.db.QueryRowContext(ctx, query, args...)
	}
	e.pool.metrics.Record(e.op+".query_row", query, time.Since(start))
	return row
}

func (e *poolExec) ExecVal(ctx context.Context, query string, args ...Val) (sql.Result, error) {
	return e.ExecContext(ctx, query, valsToDriverArgs(args)...)
}

func (e *poolExec) QueryVal(ctx context.Context, query string, args ...Val) (*sql.Rows, error) {
	return e.QueryContext(ctx, query, valsToDriverArgs(args)...)
}

func (e *poolExec) QueryRowVal(ctx context.Context, query string, args ...Val) *sql.Row {
	return e.QueryRowContext(ctx, query, valsToDriverArgs(args)...)
}

func (e *poolExec) ExecScript(ctx context.Context, script string) error {
	start := time.Now()
	var err error
	if e.pool.backend == BackendPostgres && e.pool.pgExecFn != nil {
		err = e.pool.pgExecFn(ctx, script)
	} else {
		_, err = e.db.ExecContext(ctx, script)
		e.pool.invalidateStmts()
	}
	e.pool.metrics.Record(e.op+".script", script, time.Since(start))
	return err
}
