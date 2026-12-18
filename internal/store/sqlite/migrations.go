// Package sqlitedb embeds versioned SQLite `.up.sql` migrations and the canonical schema.
package sqlitedb

import (
	"embed"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/db"
)

//go:embed migrations/*.up.sql
var migrationsFS embed.FS

//go:embed schema.sql
var CanonicalSchemaSQL string

// Migrations returns the ordered list of embedded SQLite `.up.sql` migrations.
func Migrations() []db.Migration {
	migs, err := db.LoadMigrationsFS(migrationsFS, "migrations")
	if err != nil {
		panic(fmt.Sprintf("sqlitedb: load embedded migrations: %v", err))
	}
	return migs
}
