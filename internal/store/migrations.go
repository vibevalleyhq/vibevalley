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
	"0005_projects_table":   upgradeMigration0005ProjectsFromKVInTx,
	"0006_bot_dual_mailbox": upgradeMigration0006BotAndMailboxInTx,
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

// migrations is the ordered list of forward-only SQLite migrations auto-discovered
// from internal/store/sqlite/migrations/*.up.sql.
var migrations = buildMigrations()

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
	if unknown, err := db.UnknownAppliedMigrations(ctx, pool, MigrationsTable, migrations); err != nil {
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

func pendingMigrations(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	return db.PendingMigrations(ctx, pool, MigrationsTable, migrations)
}

func hasPendingMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, MigrationsTable, migrations)
}

func migrationUp(ctx context.Context, pool *db.SqlPool, dbPath string) ([]string, error) {
	nowSec := time.Now().Unix()

	if err := checkUnknownMigrations(ctx, pool, dbPath); err != nil {
		return nil, err
	}
	if err := adoptLegacySeaQLHistory(ctx, pool, nowSec); err != nil {
		return nil, wrapErr("adopt legacy migration history", err)
	}
	applied, err := db.RunMigrations(ctx, pool, MigrationsTable, migrations, nowSec)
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

type legacyBotKVRow struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Style   string   `json:"style"`
	Avatar  string   `json:"avatar"`
	Runtime string   `json:"runtime"`
	Model   string   `json:"model"`
	Effort  string   `json:"effort"`
	Persona string   `json:"persona"`
	Prompt  string   `json:"prompt"`
	Skills  []string `json:"skills"`
	Enabled *bool    `json:"enabled"`
}

func upgradeMigration0006BotAndMailboxInTx(ctx context.Context, tx *db.Tx) error {
	if err := migrate0006AgentProfilesToBotInTx(ctx, tx); err != nil {
		return err
	}
	return migrate0006ChannelMachinesInTx(ctx, tx)
}

func migrate0006AgentProfilesToBotInTx(ctx context.Context, tx *db.Tx) error {
	rows, err := tx.QueryVal(ctx, `SELECT key, value_json, updated_at FROM domain_kv WHERE namespace = 'agent_profile'`)
	if err != nil {
		return err
	}
	type kvEntry struct {
		key       string
		raw       string
		updatedAt int64
	}
	var profiles []kvEntry
	for rows.Next() {
		var e kvEntry
		if scanErr := rows.Scan(&e.key, &e.raw, &e.updatedAt); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		profiles = append(profiles, e)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	for _, e := range profiles {
		if err := upsert0006LegacyBotProfileInTx(ctx, tx, e.key, e.raw, e.updatedAt); err != nil {
			return err
		}
	}
	_, delErr := tx.ExecVal(ctx, `DELETE FROM domain_kv WHERE namespace = 'agent_profile'`)
	return delErr
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func upsert0006LegacyBotProfileInTx(ctx context.Context, tx *db.Tx, key, raw string, updatedAt int64) error {
	p, decErr := db.DecodeJSON[legacyBotKVRow](raw)
	if decErr != nil {
		return nil
	}
	id := firstNonEmpty(p.ID, key)
	if id == "" || strings.EqualFold(id, "orchestrator") {
		return nil
	}
	name := firstNonEmpty(p.Name, id)
	avatar := firstNonEmpty(p.Avatar, p.Style)
	runtime := firstNonEmpty(p.Runtime, "claude")
	prompt := p.Prompt
	if prompt == "" {
		prompt = p.Persona
	}
	skillsJSON, encErr := db.EncodeJSON(protocol.NonNilSlice(p.Skills))
	if encErr != nil {
		return encErr
	}
	enabled := int64(1)
	if p.Enabled != nil && !*p.Enabled {
		enabled = 0
	}
	_, execErr := tx.ExecVal(
		ctx,
		`INSERT OR REPLACE INTO bot (id, name, avatar, runtime, model, effort, prompt, skills_json, enabled, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)`,
		db.TextVal(id),
		db.TextVal(name),
		db.TextVal(avatar),
		db.TextVal(runtime),
		db.TextVal(strings.TrimSpace(p.Model)),
		db.TextVal(strings.TrimSpace(p.Effort)),
		db.TextVal(prompt),
		db.TextVal(skillsJSON),
		db.IntVal(enabled),
		db.IntVal(updatedAt),
	)
	return execErr
}

func migrate0006ChannelMachinesInTx(ctx context.Context, tx *db.Tx) error {
	var machinesRaw string
	err := tx.QueryRowVal(ctx, `SELECT value_json FROM domain_kv WHERE namespace = 'channel' AND key = 'machines' LIMIT 1`).Scan(&machinesRaw)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if m, decErr := db.DecodeJSON[map[string]string](machinesRaw); decErr == nil && strings.TrimSpace(machinesRaw) != "" {
		for chID, machID := range m {
			cleanCh := strings.TrimSpace(chID)
			cleanMach := strings.TrimSpace(machID)
			if cleanCh == "" || cleanMach == "" || cleanMach == protocol.LocalMachineId {
				continue
			}
			if _, execErr := tx.ExecVal(ctx, `UPDATE channel SET machine_id = ?1 WHERE id = ?2`, db.TextVal(cleanMach), db.TextVal(cleanCh)); execErr != nil {
				return execErr
			}
		}
	}
	_, delErr := tx.ExecVal(ctx, `DELETE FROM domain_kv WHERE namespace = 'channel' AND key = 'machines'`)
	return delErr
}
