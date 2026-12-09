// Package postgresdb embeds versioned PostgreSQL `.up.sql` migrations and the canonical schema.
package postgresdb

import (
	"embed"
	"fmt"
)

//go:embed migrations/*.up.sql
var migrationsFS embed.FS

//go:embed schema.sql
var CanonicalSchemaSQL string

// MigrationFile describes one embedded PostgreSQL `.up.sql` migration file.
type MigrationFile struct {
	Version  string
	Filename string
	SQL      string
}

var serverMigrationSpecs = []struct {
	version  string
	filename string
}{
	{"m20261203_000001_baseline", "0001_baseline.up.sql"},
	{"m20261206_000001_split_issue_refining", "0002_split_issue_refining.up.sql"},
	{"m20261206_000002_platform_spine_and_session_inbox", "0003_platform_spine_and_session_inbox.up.sql"},
	{"m20261206_000003_session_spine_cleanup", "0004_session_spine_cleanup.up.sql"},
	{"m20261207_000001_issue_comment_mentions", "0005_issue_comment_mentions.up.sql"},
	{"m20261208_000001_secondary_indexes_and_domain_kv", "0006_secondary_indexes_and_domain_kv.up.sql"},
	{"m20261209_000001_perf_partial_indexes", "0007_perf_partial_indexes.up.sql"},
	{"m20261210_000001_users_and_team_auth", "0009_users_and_team_auth.up.sql"},
}

var durableMigrationSpecs = []struct {
	version  string
	filename string
}{
	{"m20261124_000001_create_durable_tables", "0008_create_durable_tables.up.sql"},
}

func loadSpecs(specs []struct {
	version  string
	filename string
}) []MigrationFile {
	out := make([]MigrationFile, len(specs))
	for i, s := range specs {
		raw, err := migrationsFS.ReadFile("migrations/" + s.filename)
		if err != nil {
			panic(fmt.Sprintf("postgresdb: missing embedded migration %s: %v", s.filename, err))
		}
		out[i] = MigrationFile{
			Version:  s.version,
			Filename: s.filename,
			SQL:      string(raw),
		}
	}
	return out
}

// ServerMigrations returns the ordered list of PostgreSQL server `.up.sql` migrations.
func ServerMigrations() []MigrationFile {
	return loadSpecs(serverMigrationSpecs)
}

// DurableMigrations returns the ordered list of PostgreSQL durable-agent `.up.sql` migrations.
func DurableMigrations() []MigrationFile {
	return loadSpecs(durableMigrationSpecs)
}

// PgTrgmIndexes returns optional PostgreSQL pg_trgm GIN index statements run outside transactions.
func PgTrgmIndexes() []string {
	return []string{
		"CREATE INDEX IF NOT EXISTS channel_message_body_trgm_idx ON channel_message USING gin (LOWER(body) gin_trgm_ops)",
		"CREATE INDEX IF NOT EXISTS memory_text_trgm_idx ON memory USING gin (LOWER(COALESCE(title, '') || ' ' || body) gin_trgm_ops)",
		"CREATE INDEX IF NOT EXISTS attachment_name_trgm_idx ON attachment USING gin (LOWER(name) gin_trgm_ops)",
	}
}
