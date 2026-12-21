package db

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
)

const migrationSuffix = ".up.sql"

// Migration is a single forward-only SQLite migration.
// After, when non-nil, executes inside the same write transaction right after SQL.
type Migration struct {
	Version string
	SQL     string
	After   func(ctx context.Context, tx *Tx) error
}

// LoadMigrationsFS discovers `<digits>_<name>.up.sql` files in fsys/dir, validates
// unique positive numeric prefixes, and returns them ordered by numeric prefix ascending.
func LoadMigrationsFS(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations dir %q: %w", dir, err)
	}

	type parsed struct {
		num int
		mig Migration
	}
	seenNums := make(map[int]string)
	var items []parsed

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, migrationSuffix) {
			continue
		}
		version := strings.TrimSuffix(name, migrationSuffix)
		num, err := parseMigrationNumber(version)
		if err != nil {
			return nil, fmt.Errorf("invalid migration filename %q: %w", name, err)
		}
		if prev, dup := seenNums[num]; dup {
			return nil, fmt.Errorf("duplicate migration sequence %d: %q and %q", num, prev, name)
		}
		seenNums[num] = name

		raw, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", name, err)
		}
		items = append(items, parsed{
			num: num,
			mig: Migration{
				Version: version,
				SQL:     string(raw),
			},
		})
	}

	slices.SortFunc(items, func(a, b parsed) int {
		if a.num != b.num {
			if a.num < b.num {
				return -1
			}
			return 1
		}
		return strings.Compare(a.mig.Version, b.mig.Version)
	})

	out := make([]Migration, len(items))
	for i, it := range items {
		out[i] = it.mig
	}
	return out, nil
}

func parseMigrationNumber(version string) (int, error) {
	prefix, slug, ok := strings.Cut(version, "_")
	if !ok || prefix == "" || slug == "" {
		return 0, fmt.Errorf("expected <number>_<name>%s", migrationSuffix)
	}
	for i := range len(prefix) {
		if prefix[i] < '0' || prefix[i] > '9' {
			return 0, fmt.Errorf("non-digit prefix %q", prefix)
		}
	}
	num, err := strconv.Atoi(prefix)
	if err != nil || num <= 0 {
		return 0, fmt.Errorf("sequence number must be positive: %q", prefix)
	}
	return num, nil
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

// UnknownAppliedMigrations returns sorted versions recorded in historyTable that
// are not present in migrations (e.g., database migrated by a newer build).
func UnknownAppliedMigrations(ctx context.Context, pool *SqlPool, historyTable string, migrations []Migration) ([]string, error) {
	if err := ValidateIdent(historyTable); err != nil {
		return nil, err
	}
	exists, err := historyTableExists(ctx, pool, historyTable)
	if err != nil || !exists {
		return nil, err
	}
	applied, err := loadAppliedVersions(ctx, pool, historyTable)
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(migrations))
	for _, m := range migrations {
		known[m.Version] = struct{}{}
	}
	var unknown []string
	for v := range applied {
		if _, ok := known[v]; !ok {
			unknown = append(unknown, v)
		}
	}
	slices.Sort(unknown)
	return unknown, nil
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
// pending migration (SQL + optional After hook) inside a write transaction, recording (version, nowSec).
// Returns the versions applied during this call.
func RunMigrations(ctx context.Context, pool *SqlPool, historyTable string, migrations []Migration, nowSec int64) ([]string, error) {
	if err := ValidateIdent(historyTable); err != nil {
		return nil, err
	}
	createSQL := fmt.Sprintf(`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" INTEGER NOT NULL)`, historyTable)
	if err := pool.ExecScript(ctx, createSQL); err != nil {
		return nil, err
	}

	applied, err := loadAppliedVersions(ctx, pool, historyTable)
	if err != nil {
		return nil, err
	}

	var newlyApplied []string

	for _, m := range migrations {
		if _, ok := applied[m.Version]; ok {
			continue
		}
		tx, err := pool.BeginWrite(ctx)
		if err != nil {
			return newlyApplied, err
		}
		script := strings.TrimSpace(m.SQL)
		if script != "" {
			if err := tx.ExecScript(ctx, script); err != nil {
				_ = tx.Rollback()
				return newlyApplied, fmt.Errorf("migration %s failed: %w", m.Version, err)
			}
		}
		if m.After != nil {
			if err := m.After(ctx, tx); err != nil {
				_ = tx.Rollback()
				return newlyApplied, fmt.Errorf("migration %s post-hook failed: %w", m.Version, err)
			}
		}
		recSQL := fmt.Sprintf(`INSERT INTO "%s" ("version", "applied_at") VALUES (?, ?)`, historyTable)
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
