//go:build team

package store

import postgresdb "vibevalley.dev/vibevalley/internal/store/postgres"

func pgServerMigrationSQLs() map[string]string {
	files := postgresdb.ServerMigrations()
	out := make(map[string]string, len(files))
	for _, f := range files {
		out[f.Version] = f.SQL
	}
	return out
}

func pgDurableMigrationSQLs() map[string]string {
	files := postgresdb.DurableMigrations()
	out := make(map[string]string, len(files))
	for _, f := range files {
		out[f.Version] = f.SQL
	}
	return out
}

func pgTrgmIndexSQLs() []string {
	return postgresdb.PgTrgmIndexes()
}
