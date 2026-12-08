//go:build team

package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// OpenPostgres connects to PostgreSQL using pgxpool (only compiled when `-tags team` is set).
func OpenPostgres(ctx context.Context, cfg PostgresConfig) (*SqlPool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, &EngineError{
			Kind:  EngineErrConfig,
			Msg:   fmt.Sprintf("parse postgres URL (%s)", RedactDBURL(cfg.URL)),
			Cause: err,
		}
	}
	poolCfg.MaxConns = cfg.ClampedMaxConnections()
	poolCfg.MinConns = cfg.ClampedMinConnections()
	if cfg.IdleTimeout > 0 {
		poolCfg.MaxConnIdleTime = cfg.IdleTimeout
	}
	if cfg.MaxLifetime > 0 {
		poolCfg.MaxConnLifetime = cfg.MaxLifetime
	}

	pgPool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, &EngineError{
			Kind:  EngineErrDriver,
			Msg:   fmt.Sprintf("connect postgres pool (%s)", RedactDBURL(cfg.URL)),
			Cause: err,
		}
	}
	if err := pgPool.Ping(ctx); err != nil {
		pgPool.Close()
		return nil, &EngineError{
			Kind:  EngineErrDriver,
			Msg:   fmt.Sprintf("ping postgres pool (%s)", RedactDBURL(cfg.URL)),
			Cause: err,
		}
	}

	sqlDB := stdlib.OpenDBFromPool(pgPool)
	return &SqlPool{
		backend: BackendPostgres,
		writeDB: sqlDB,
		readDB:  sqlDB,
		isSplit: false,
		metrics: NewQueryMetrics(cfg.SlowQueryThreshold),
		pgCloser: func() {
			pgPool.Close()
		},
		pgExecFn: func(ctx context.Context, script string) error {
			// pgx executes 0-argument Exec via PostgreSQL simple query protocol,
			// which natively supports multi-statement DDL scripts and DO $$ blocks.
			_, err := pgPool.Exec(ctx, script)
			return err
		},
		pgTxExecFn: func(ctx context.Context, tx *sql.Tx, script string) error {
			// Inside a database/sql tx backed by pgx/v5/stdlib, 0-arg ExecContext runs in simple protocol.
			_, err := tx.ExecContext(ctx, script)
			return err
		},
	}, nil
}
