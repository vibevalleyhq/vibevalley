// Package sqlitedb embeds versioned SQLite `.up.sql` migrations and the canonical schema.
package sqlitedb

import (
	"embed"
	"fmt"
)

//go:embed migrations/*.up.sql
var migrationsFS embed.FS

//go:embed schema.sql
var CanonicalSchemaSQL string

// MigrationFile describes one embedded SQLite `.up.sql` migration file.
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
	{"m20261212_000001_note_comments", "0010_note_comments.up.sql"},
	{"m20261212_000002_channel_resident_agent", "0011_channel_resident_agent.up.sql"},
	{"m20261215_000001_session_questions", "0012_session_questions.up.sql"},
	{"m20261216_000001_structured_session_upgrade", "0013_structured_session_upgrade.up.sql"},
	{"m20261216_000002_full_structural_upgrade", "0014_full_structural_upgrade.up.sql"},
	{"m20261217_000001_drop_channel_agent_binding", "0015_drop_channel_agent_binding.up.sql"},
	{"m20261219_000001_vivian_agent_profile", "0016_vivian_agent_profile.up.sql"},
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
			panic(fmt.Sprintf("sqlitedb: missing embedded migration %s: %v", s.filename, err))
		}
		out[i] = MigrationFile{
			Version:  s.version,
			Filename: s.filename,
			SQL:      string(raw),
		}
	}
	return out
}

// ServerMigrations returns the ordered list of SQLite server `.up.sql` migrations.
func ServerMigrations() []MigrationFile {
	return loadSpecs(serverMigrationSpecs)
}

// DurableMigrations returns the ordered list of SQLite durable-agent `.up.sql` migrations.
func DurableMigrations() []MigrationFile {
	return loadSpecs(durableMigrationSpecs)
}
