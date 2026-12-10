package store

import (
	"context"
	"fmt"
	"time"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
)

const (
	ServerMigrationsTable    = "seaql_server_migrations"
	DurableMigrationsTable   = "seaql_migrations"
	BaselineMigrationVersion = "m20261203_000001_baseline"

	migSplitIssueRefining       = "m20261206_000001_split_issue_refining"
	migPlatformSpineInbox       = "m20261206_000002_platform_spine_and_session_inbox"
	migSessionSpineCleanup      = "m20261206_000003_session_spine_cleanup"
	migIssueCommentMentions     = "m20261207_000001_issue_comment_mentions"
	migSecondaryIndexesDomainKV = "m20261208_000001_secondary_indexes_and_domain_kv"
	migPerfPartialIndexes       = "m20261209_000001_perf_partial_indexes"
	migCreateDurableTables      = "m20261124_000001_create_durable_tables"
)

func buildDialectMigrations(sqliteFiles []sqlitedb.MigrationFile, pgByVersion map[string]string) []db.Migration {
	out := make([]db.Migration, len(sqliteFiles))
	for i := range sqliteFiles {
		pgSQL := ""
		if pgByVersion != nil {
			s, ok := pgByVersion[sqliteFiles[i].Version]
			if !ok {
				panic(fmt.Sprintf("store: missing postgres migration for version %s", sqliteFiles[i].Version))
			}
			pgSQL = s
		}
		out[i] = db.DialectMigration(sqliteFiles[i].Version, sqliteFiles[i].SQL, pgSQL)
	}
	return out
}

// ServerMigrations is the ordered list of forward-only server schema migrations loaded from
// pkg/db/{sqlite,postgres}/migrations/*.up.sql.
var ServerMigrations = buildDialectMigrations(sqlitedb.ServerMigrations(), pgServerMigrationSQLs())

// DurableMigrations is the ordered list of durable execution table migrations loaded from
// pkg/db/{sqlite,postgres}/migrations/0008_create_durable_tables.up.sql.
var DurableMigrations = buildDialectMigrations(sqlitedb.DurableMigrations(), pgDurableMigrationSQLs())

func sqliteHasColumn(ctx context.Context, pool *db.SqlPool, table, column string) (bool, error) {
	rows, err := pool.Writer().QueryVal(ctx, db.SQLiteTableInfoSQL(table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int64
		var name, colType string
		var notNull int64
		var dflt *string
		var pk int64
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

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

func markSQLiteMigrationApplied(ctx context.Context, pool *db.SqlPool, version string, nowSec int64) error {
	script := fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" BIGINT NOT NULL);`+
			`INSERT OR IGNORE INTO "%s" ("version", "applied_at") VALUES ('%s', %d);`,
		ServerMigrationsTable, ServerMigrationsTable, version, nowSec,
	)
	return pool.ExecScript(ctx, script)
}

// PendingServerMigrations returns unapplied server migration versions without mutating the database.
func PendingServerMigrations(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	return db.PendingMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations)
}

// HasPendingServerMigrations reports whether any server migration is pending.
func HasPendingServerMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations)
}

// HasPendingDurableMigrations reports whether any durable agent migration is pending.
func HasPendingDurableMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, DurableMigrationsTable, DurableMigrations)
}

// MigrationUp applies all pending server migrations (30 business + 2 kit tables + FTS5/GIN)
// and durable agent migrations (6 durable tables).
func MigrationUp(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	nowSec := time.Now().Unix()

	// 1. Apply baseline first so fresh SQLite databases materialize baseline tables before
	// checking which forward migrations are already satisfied by the squashed baseline DDL.
	applied, err := db.RunMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations[:1], nowSec)
	if err != nil {
		return applied, wrapErr("run baseline migration", err)
	}

	// SQLite lacks ALTER TABLE ADD COLUMN IF NOT EXISTS; mark forward migrations as already
	// applied when a fresh baseline or pre-squash history reset already has the target shape.
	if pool.Backend() == db.BackendSQLite {
		if has, err := sqliteHasColumn(ctx, pool, "issue", "refining"); err != nil {
			return applied, wrapErr("check issue.refining", err)
		} else if has {
			if err := markSQLiteMigrationApplied(ctx, pool, migSplitIssueRefining, nowSec); err != nil {
				return applied, wrapErr("mark split_issue_refining", err)
			}
		}

		hasOwner, err := sqliteHasColumn(ctx, pool, "session", "owner_type")
		if err != nil {
			return applied, wrapErr("check session.owner_type", err)
		}
		hasAvail, err := sqliteHasColumn(ctx, pool, "connector_outbox", "available_at")
		if err != nil {
			return applied, wrapErr("check connector_outbox.available_at", err)
		}
		hasInbox, err := sqliteHasTable(ctx, pool, "session_inbox")
		if err != nil {
			return applied, wrapErr("check session_inbox", err)
		}
		hasOldDeliv, err := sqliteHasTable(ctx, pool, "channel_delivery")
		if err != nil {
			return applied, wrapErr("check channel_delivery", err)
		}
		hasOldMailbox, err := sqliteHasTable(ctx, pool, "session_mailbox")
		if err != nil {
			return applied, wrapErr("check session_mailbox", err)
		}
		if hasOwner && hasAvail && hasInbox && !hasOldDeliv && !hasOldMailbox {
			if err := markSQLiteMigrationApplied(ctx, pool, migPlatformSpineInbox, nowSec); err != nil {
				return applied, wrapErr("mark platform_spine_and_session_inbox", err)
			}
		}

		hasMode, err := sqliteHasColumn(ctx, pool, "session", "mode")
		if err != nil {
			return applied, wrapErr("check session.mode", err)
		}
		hasOldHelper, err := sqliteHasColumn(ctx, pool, "session", "helper_mode")
		if err != nil {
			return applied, wrapErr("check session.helper_mode", err)
		}
		hasOldBase, err := sqliteHasColumn(ctx, pool, "session", "base")
		if err != nil {
			return applied, wrapErr("check session.base", err)
		}
		if hasMode && !hasOldHelper && !hasOldBase {
			if err := markSQLiteMigrationApplied(ctx, pool, migSessionSpineCleanup, nowSec); err != nil {
				return applied, wrapErr("mark session_spine_cleanup", err)
			}
		}

		if hasMentions, err := sqliteHasColumn(ctx, pool, "issue_comment", "mentions"); err != nil {
			return applied, wrapErr("check issue_comment.mentions", err)
		} else if hasMentions {
			if err := markSQLiteMigrationApplied(ctx, pool, migIssueCommentMentions, nowSec); err != nil {
				return applied, wrapErr("mark issue_comment_mentions", err)
			}
		}
	}

	more, err := db.RunMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations[1:], nowSec)
	if err != nil {
		return applied, wrapErr("run forward server migrations", err)
	}
	applied = append(applied, more...)

	// Best-effort PostgreSQL pg_trgm indexes outside transaction.
	if pool.Backend() == db.BackendPostgres {
		if err := pool.ExecScript(ctx, "CREATE EXTENSION IF NOT EXISTS pg_trgm"); err == nil {
			for _, idxSQL := range pgTrgmIndexSQLs() {
				if err := pool.ExecScript(ctx, idxSQL); err != nil {
					return applied, wrapErr("create pg_trgm index", err)
				}
			}
		}
	}

	// 2. Apply durable agent migrations (6 tables).
	durableApplied, err := db.RunMigrations(ctx, pool, DurableMigrationsTable, DurableMigrations, nowSec)
	if err != nil {
		return applied, wrapErr("run durable migrations", err)
	}
	applied = append(applied, durableApplied...)

	return applied, nil
}
