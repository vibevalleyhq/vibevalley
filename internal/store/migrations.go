package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/db"
)

const (
	// MigrationsTable records applied SQLite schema migrations (`0001_init`, `0002_...`).
	MigrationsTable = "schema_migrations"

	// InitMigrationVersion is the squashed initial schema migration version.
	InitMigrationVersion = "0001_init"

	legacySeaQLMigrationsTable = "seaql_server_migrations"
	legacySeaQLDurableTable    = "seaql_migrations"
	legacySquashAnchor         = "m20261216_000002_full_structural_upgrade"
	legacyDropBindingVersion   = "m20261217_000001_drop_channel_agent_binding"
	legacyVivianProfileVersion = "m20261219_000001_vivian_agent_profile"
	legacyProjectsTableVersion = "m20261221_000001_projects_table"
)

var legacyKnownVersions = map[string]struct{}{
	"m20261203_000001_baseline":                         {},
	"m20261206_000001_split_issue_refining":             {},
	"m20261206_000002_platform_spine_and_session_inbox": {},
	"m20261206_000003_session_spine_cleanup":            {},
	"m20261207_000001_issue_comment_mentions":           {},
	"m20261208_000001_secondary_indexes_and_domain_kv":  {},
	"m20261209_000001_perf_partial_indexes":             {},
	"m20261210_000001_users_and_team_auth":              {},
	"m20261212_000001_note_comments":                    {},
	"m20261212_000002_channel_resident_agent":           {},
	"m20261215_000001_session_questions":                {},
	"m20261216_000001_structured_session_upgrade":       {},
	legacySquashAnchor:                                  {},
	legacyDropBindingVersion:                            {},
	legacyVivianProfileVersion:                          {},
	legacyProjectsTableVersion:                          {},
}

// migrationHooks attaches optional in-transaction Go data-upgrade hooks keyed by
// migration version (e.g., "0005_projects_table").
var migrationHooks = map[string]func(ctx context.Context, tx *db.Tx) error{
	"0005_projects_table": upgradeMigration0005ProjectsFromKVInTx,
}

func buildMigrations() []db.Migration {
	migs := sqlitedb.Migrations()
	for i := range migs {
		if hook, ok := migrationHooks[migs[i].Version]; ok {
			migs[i].After = hook
		}
	}
	return migs
}

// Migrations is the ordered list of forward-only SQLite migrations auto-discovered
// from internal/store/sqlite/migrations/*.up.sql.
var Migrations = buildMigrations()

func sqliteHasTable(ctx context.Context, pool *db.SqlPool, table string) (bool, error) {
	var one int
	err := pool.Writer().QueryRowVal(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1`, db.TextVal(table)).Scan(&one)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// checkUnknownMigrations rejects databases whose migration history contains versions
// unknown to this binary (either in schema_migrations or legacy seaql_server_migrations).
func checkUnknownMigrations(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	if unknown, err := db.UnknownAppliedMigrations(ctx, pool, MigrationsTable, Migrations); err != nil {
		return wrapErr("check unknown migrations", err)
	} else if len(unknown) > 0 {
		applied, _ := listAppliedMigrations(ctx, pool, map[string]struct{}{MigrationsTable: {}})
		return errSchemaMismatch(&db.SchemaMismatchReport{
			Backend:           pool.Backend(),
			DBPath:            dbPath,
			MigrationsTable:   MigrationsTable,
			AppliedMigrations: applied,
			UnknownMigrations: unknown,
		})
	}
	hasNew, err := sqliteHasTable(ctx, pool, MigrationsTable)
	if err != nil || hasNew {
		return err
	}
	hasLegacy, err := sqliteHasTable(ctx, pool, legacySeaQLMigrationsTable)
	if err != nil || !hasLegacy {
		return err
	}
	rows, err := pool.Writer().QueryVal(ctx, fmt.Sprintf(`SELECT "version" FROM "%s" ORDER BY "version"`, legacySeaQLMigrationsTable))
	if err != nil {
		return wrapErr("list legacy migrations", err)
	}
	defer rows.Close()
	var applied, unknown []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return wrapErr("scan legacy migration", err)
		}
		applied = append(applied, v)
		if _, ok := legacyKnownVersions[v]; !ok {
			unknown = append(unknown, v)
		}
	}
	if err := rows.Err(); err != nil {
		return wrapErr("iterate legacy migrations", err)
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return errSchemaMismatch(&db.SchemaMismatchReport{
			Backend:           pool.Backend(),
			DBPath:            dbPath,
			MigrationsTable:   legacySeaQLMigrationsTable,
			AppliedMigrations: applied,
			UnknownMigrations: unknown,
		})
	}
	return nil
}

// adoptLegacySeaQLHistory seamlessly hands off pre-simplification alpha/dev databases
// that already reached the squashed 0014+ schema into `schema_migrations`,
// mapping any already-applied versions so remaining forward SQL runs once.
func adoptLegacySeaQLHistory(ctx context.Context, pool *db.SqlPool, nowSec int64) error {
	hasNew, err := sqliteHasTable(ctx, pool, MigrationsTable)
	if err != nil || hasNew {
		return err
	}
	hasLegacy, err := sqliteHasTable(ctx, pool, legacySeaQLMigrationsTable)
	if err != nil || !hasLegacy {
		return err
	}

	rows, err := pool.Writer().QueryVal(ctx, fmt.Sprintf(`SELECT "version" FROM "%s"`, legacySeaQLMigrationsTable))
	if err != nil {
		return err
	}
	legacySet := make(map[string]struct{})
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return err
		}
		legacySet[v] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	if _, ok := legacySet[legacySquashAnchor]; !ok {
		return nil
	}

	adopted := []string{InitMigrationVersion}
	if _, ok := legacySet[legacyDropBindingVersion]; ok {
		adopted = append(adopted, "0002_drop_channel_agent_binding")
	}
	if _, ok := legacySet[legacyVivianProfileVersion]; ok {
		adopted = append(adopted, "0003_vivian_agent_profile")
	}
	if _, ok := legacySet[legacyProjectsTableVersion]; ok {
		adopted = append(adopted, "0005_projects_table")
	}

	_, _, err = db.RunTx(ctx, pool, func(tx *db.Tx) (struct{}, error) {
		initScript := fmt.Sprintf(
			`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" INTEGER NOT NULL);`+
				`DROP TABLE IF EXISTS "%s";`+
				`DROP TABLE IF EXISTS "%s";`,
			MigrationsTable, legacySeaQLMigrationsTable, legacySeaQLDurableTable,
		)
		if err := tx.ExecScript(ctx, initScript); err != nil {
			return struct{}{}, err
		}
		recSQL := fmt.Sprintf(`INSERT OR IGNORE INTO "%s" ("version", "applied_at") VALUES (?, ?)`, MigrationsTable)
		for _, v := range adopted {
			if _, err := tx.ExecVal(ctx, recSQL, db.TextVal(v), db.IntVal(nowSec)); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}

// PendingMigrations returns unapplied migration versions without mutating the database.
func PendingMigrations(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	return db.PendingMigrations(ctx, pool, MigrationsTable, Migrations)
}

// HasPendingMigrations reports whether any migration is pending.
func HasPendingMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, MigrationsTable, Migrations)
}

// MigrationUp checks for ahead-of-binary migrations, hands off legacy SeaQL history if present,
// and applies all pending numbered `.up.sql` migrations atomically.
func MigrationUp(ctx context.Context, pool *db.SqlPool, dbPath string) ([]string, error) {
	nowSec := time.Now().Unix()

	if err := checkUnknownMigrations(ctx, pool, dbPath); err != nil {
		return nil, err
	}
	if err := adoptLegacySeaQLHistory(ctx, pool, nowSec); err != nil {
		return nil, wrapErr("adopt legacy migration history", err)
	}
	applied, err := db.RunMigrations(ctx, pool, MigrationsTable, Migrations, nowSec)
	if err != nil {
		return applied, wrapErr("run migrations", err)
	}
	return applied, nil
}

func upgradeMigration0005ProjectsFromKVInTx(ctx context.Context, tx *db.Tx) error {
	var raw string
	err := tx.QueryRowVal(
		ctx,
		`SELECT value_json FROM domain_kv WHERE namespace = 'project' AND key = 'registry' LIMIT 1`,
	).Scan(&raw)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	list, err := db.DecodeJSON[[]protocol.Project](raw)
	if err != nil {
		return nil
	}
	for _, proj := range list {
		id := strings.TrimSpace(proj.Id)
		if id == "" {
			continue
		}
		reposJSON, encErr := db.EncodeJSON(protocol.NonNilSlice(proj.Repositories))
		if encErr != nil {
			return encErr
		}
		defRepo := db.NullVal()
		if proj.DefaultRepository != nil {
			defRepo = db.TextVal(*proj.DefaultRepository)
		}
		archived := int64(0)
		if proj.Archived {
			archived = 1
		}
		if _, execErr := tx.ExecVal(
			ctx,
			`INSERT OR IGNORE INTO project (id, name, description, repositories_json, default_repository, archived, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)`,
			db.TextVal(id),
			db.TextVal(proj.Name),
			db.TextVal(proj.Description),
			db.TextVal(reposJSON),
			defRepo,
			db.IntVal(archived),
			db.IntVal(proj.CreatedAt),
			db.IntVal(proj.UpdatedAt),
		); execErr != nil {
			return execErr
		}
	}
	if _, delErr := tx.ExecVal(ctx, `DELETE FROM domain_kv WHERE namespace = 'project' AND key = 'registry'`); delErr != nil {
		return delErr
	}
	return nil
}
