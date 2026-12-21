// Package store implements VibeValley's L2 SQLite persistence adapter.
//
// Canonical schema definitions live in embedded internal/store/sqlite/schema.sql.
package store

import (
	"context"
	"fmt"
	"slices"
	"sync"

	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/db"
)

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
