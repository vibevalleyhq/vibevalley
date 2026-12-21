package store

import (
	"context"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/db"
)

var sqliteFTSPrefixes = []string{
	"channel_message_fts",
	"memory_fts",
	"attachment_fts",
}

func listAppliedMigrations(ctx context.Context, pool *db.SqlPool, existing map[string]struct{}) ([]string, error) {
	if _, ok := existing[MigrationsTable]; !ok {
		return nil, nil
	}
	rows, err := pool.Reader().QueryVal(ctx, fmt.Sprintf(`SELECT version FROM "%s" ORDER BY version`, MigrationsTable))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

// VerifySchema performs boot-time full column-level verification across all tables
// declared in internal/store/sqlite/schema.sql, rejecting unknown ahead-of-binary
// migrations, missing tables, missing columns, or unexpected NOT NULL columns without defaults.
func VerifySchema(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	existing, err := db.ListExistingTables(ctx, pool, sqliteFTSPrefixes)
	if err != nil {
		return wrapErr("list existing tables", err)
	}
	applied, err := listAppliedMigrations(ctx, pool, existing)
	if err != nil {
		return wrapErr("list applied migrations", err)
	}
	if unknown, err := db.UnknownAppliedMigrations(ctx, pool, MigrationsTable, Migrations); err != nil {
		return wrapErr("check unknown migrations", err)
	} else if len(unknown) > 0 {
		return errSchemaMismatch(&db.SchemaMismatchReport{
			Backend:           pool.Backend(),
			DBPath:            dbPath,
			MigrationsTable:   MigrationsTable,
			AppliedMigrations: applied,
			UnknownMigrations: unknown,
		})
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existing)
	if err != nil {
		return wrapErr("load actual columns", err)
	}
	drifts := db.CollectDrifts(ExpectedFullSchema(), nil, existing, actualCols)
	if len(drifts) == 0 {
		return nil
	}
	return errSchemaMismatch(&db.SchemaMismatchReport{
		Backend:           pool.Backend(),
		DBPath:            dbPath,
		MigrationsTable:   MigrationsTable,
		AppliedMigrations: applied,
		Drifts:            drifts,
	})
}
