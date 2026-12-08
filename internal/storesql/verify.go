package storesql

import (
	"context"
	"fmt"

	"vibevalley.dev/vibevalley/kit/db"
)

var sqliteFTSPrefixes = []string{
	"channel_message_fts",
	"memory_fts",
	"attachment_fts",
}

func listAppliedServerMigrations(ctx context.Context, pool *db.SqlPool, existing map[string]struct{}) ([]string, error) {
	if _, ok := existing[ServerMigrationsTable]; !ok {
		return nil, nil
	}
	rows, err := pool.Reader().QueryVal(ctx, fmt.Sprintf(`SELECT version FROM "%s" ORDER BY version`, ServerMigrationsTable))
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

// VerifySchema performs boot-time full column-level verification across all 38 tables
// (30 business + 2 kit mechanism + 6 durable agent tables), rejecting any missing table,
// missing column, or unexpected NOT NULL column without default.
func VerifySchema(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	existing, err := db.ListExistingTables(ctx, pool, sqliteFTSPrefixes)
	if err != nil {
		return wrapErr("list existing tables", err)
	}
	applied, err := listAppliedServerMigrations(ctx, pool, existing)
	if err != nil {
		return wrapErr("list applied migrations", err)
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existing)
	if err != nil {
		return wrapErr("load actual columns", err)
	}
	expected := ExpectedFullSchema()
	drifts := db.CollectDrifts(expected, nil, existing, actualCols)
	if len(drifts) == 0 {
		return nil
	}
	report := &db.SchemaMismatchReport{
		Backend:           pool.Backend(),
		DBPath:            dbPath,
		MigrationsTable:   ServerMigrationsTable,
		LegacyUntracked:   false,
		AppliedMigrations: applied,
		Drifts:            drifts,
	}
	return errSchemaMismatch(report)
}
