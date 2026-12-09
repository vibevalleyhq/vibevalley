package db

import (
	"context"
	"fmt"
	"strings"
)

// Migration is a single versioned, idempotent SQL migration with optional SQLite vs PostgreSQL dialects.
type Migration struct {
	Version     string
	SQLiteSQL   string
	PostgresSQL string
}

// SharedMigration creates a migration whose ANSI SQL runs identically on SQLite and PostgreSQL.
func SharedMigration(version, sqlScript string) Migration {
	return Migration{Version: version, SQLiteSQL: sqlScript, PostgresSQL: sqlScript}
}

// DialectMigration creates a migration with separate SQLite and PostgreSQL scripts.
func DialectMigration(version, sqliteSQL, postgresSQL string) Migration {
	return Migration{Version: version, SQLiteSQL: sqliteSQL, PostgresSQL: postgresSQL}
}

// SQLFor returns the script for backend.
func (m Migration) SQLFor(backend Backend) string {
	if backend == BackendPostgres {
		return m.PostgresSQL
	}
	return m.SQLiteSQL
}

func historyTableExists(ctx context.Context, pool *SqlPool, historyTable string) (bool, error) {
	rows, err := pool.Writer().QueryVal(ctx, ListTablesSQL(pool.Backend()))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return false, err
		}
		if name == historyTable {
			return true, nil
		}
	}
	return false, rows.Err()
}

func loadAppliedVersions(ctx context.Context, pool *SqlPool, historyTable string) (map[string]struct{}, error) {
	sqlStr := fmt.Sprintf(`SELECT "version" FROM "%s"`, historyTable)
	rows, err := pool.Writer().QueryVal(ctx, sqlStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := make(map[string]struct{})
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		applied[v] = struct{}{}
	}
	return applied, rows.Err()
}

// PendingMigrations returns the ordered list of migration versions not yet recorded in historyTable.
// Pure read-only check: does not create historyTable if missing.
func PendingMigrations(ctx context.Context, pool *SqlPool, historyTable string, migrations []Migration) ([]string, error) {
	if err := ValidateIdent(historyTable); err != nil {
		return nil, err
	}
	exists, err := historyTableExists(ctx, pool, historyTable)
	if err != nil {
		return nil, err
	}
	if !exists {
		pending := make([]string, len(migrations))
		for i, m := range migrations {
			pending[i] = m.Version
		}
		return pending, nil
	}
	applied, err := loadAppliedVersions(ctx, pool, historyTable)
	if err != nil {
		return nil, err
	}
	var pending []string
	for _, m := range migrations {
		if _, ok := applied[m.Version]; !ok {
			pending = append(pending, m.Version)
		}
	}
	return pending, nil
}

// HasPendingMigrations reports whether at least one migration in migrations is unapplied.
func HasPendingMigrations(ctx context.Context, pool *SqlPool, historyTable string, migrations []Migration) (bool, error) {
	pending, err := PendingMigrations(ctx, pool, historyTable, migrations)
	if err != nil {
		return false, err
	}
	return len(pending) > 0, nil
}

// RunMigrations ensures historyTable exists, skips already-recorded versions, and applies each
// pending migration inside a write transaction, recording (version, nowSec).
// Returns the versions applied during this call.
func RunMigrations(ctx context.Context, pool *SqlPool, historyTable string, migrations []Migration, nowSec int64) ([]string, error) {
	if err := ValidateIdent(historyTable); err != nil {
		return nil, err
	}
	createSQL := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" BIGINT NOT NULL)`, historyTable)
	if err := pool.ExecScript(ctx, createSQL); err != nil {
		return nil, err
	}

	applied, err := loadAppliedVersions(ctx, pool, historyTable)
	if err != nil {
		return nil, err
	}

	backend := pool.Backend()
	var newlyApplied []string

	for _, m := range migrations {
		if _, ok := applied[m.Version]; ok {
			continue
		}
		tx, err := pool.BeginWrite(ctx)
		if err != nil {
			return newlyApplied, err
		}
		script := strings.TrimSpace(m.SQLFor(backend))
		if script != "" {
			if err := tx.ExecScript(ctx, script); err != nil {
				_ = tx.Rollback()
				return newlyApplied, fmt.Errorf("migration %s failed: %w", m.Version, err)
			}
		}
		recSQL := fmt.Sprintf(`INSERT INTO "%s" ("version", "applied_at") VALUES (?, ?)`, historyTable)
		if backend == BackendPostgres {
			recSQL = fmt.Sprintf(`INSERT INTO "%s" ("version", "applied_at") VALUES ($1, $2)`, historyTable)
		}
		if _, err := tx.ExecVal(ctx, recSQL, TextVal(m.Version), IntVal(nowSec)); err != nil {
			_ = tx.Rollback()
			return newlyApplied, fmt.Errorf("record migration %s: %w", m.Version, err)
		}
		if _, err := tx.Commit(); err != nil {
			return newlyApplied, fmt.Errorf("commit migration %s: %w", m.Version, err)
		}
		applied[m.Version] = struct{}{}
		newlyApplied = append(newlyApplied, m.Version)
	}

	return newlyApplied, nil
}
