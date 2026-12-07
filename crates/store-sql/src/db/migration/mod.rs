//! Versioned SQL migrations for the VibeValley server schema (SQLite + PostgreSQL).
//!
//! Applied versions are tracked in `seaql_server_migrations` and verified on
//! startup by `db::verify::verify_schema`. Pre-release schema changes may squash
//! into the baseline migration (`just db-reset` resets dev DBs); post-release
//! changes must append forward-only `mYYYYMMDD_HHMMSS_<desc>` modules without
//! editing shipped migrations in place.

pub mod m20261203_000001_baseline;
pub mod m20261206_000001_split_issue_refining;
pub mod m20261206_000002_platform_spine_and_session_inbox;
pub mod m20261206_000003_session_spine_cleanup;
pub mod m20261207_000001_issue_comment_mentions;

use v_db::{DbBackendKind, SqlMigration, SqlPool, exec_raw_sql};

use crate::db::DbResult;

pub const SERVER_MIGRATIONS_TABLE: &str = "seaql_server_migrations";
pub const BASELINE_MIGRATION_VERSION: &str = m20261203_000001_baseline::VERSION;

pub const MIGRATIONS: &[SqlMigration] = &[
    m20261203_000001_baseline::MIGRATION,
    m20261206_000001_split_issue_refining::MIGRATION,
    m20261206_000002_platform_spine_and_session_inbox::MIGRATION,
    m20261206_000003_session_spine_cleanup::MIGRATION,
    m20261207_000001_issue_comment_mentions::MIGRATION,
];

async fn sqlite_has_column(pool: &SqlPool, table: &str, column: &str) -> DbResult<bool> {
    let cols = v_db::query_all(pool, &format!("PRAGMA table_info(\"{table}\")"), &[]).await?;
    Ok(cols.iter().filter_map(|row| row.get_index::<String>(1).ok()).any(|name| name == column))
}

async fn sqlite_has_table(pool: &SqlPool, table: &str) -> DbResult<bool> {
    let found = v_db::query_optional(
        pool,
        &format!("SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = '{table}' LIMIT 1"),
        &[],
    )
    .await?;
    Ok(found.is_some())
}

async fn mark_sqlite_migration_applied(pool: &SqlPool, version: &str) -> DbResult<()> {
    exec_raw_sql(
        pool,
        &format!(
            "CREATE TABLE IF NOT EXISTS \"{SERVER_MIGRATIONS_TABLE}\" (\"version\" TEXT NOT NULL PRIMARY KEY, \"applied_at\" BIGINT NOT NULL);
             INSERT OR IGNORE INTO \"{SERVER_MIGRATIONS_TABLE}\" (\"version\", \"applied_at\") VALUES ('{version}', {});",
            v_core::time::now_ms() / 1000
        ),
    )
    .await?;
    Ok(())
}

/// Non-mutating check returning the ordered list of unapplied server migration versions.
pub async fn pending_versions(pool: &SqlPool) -> DbResult<Vec<&'static str>> {
    Ok(v_db::pending_migrations(pool, SERVER_MIGRATIONS_TABLE, MIGRATIONS).await?)
}

/// Non-mutating check returning `true` when at least one server migration is pending.
pub async fn has_pending_migrations(pool: &SqlPool) -> DbResult<bool> {
    Ok(v_db::has_pending_migrations(pool, SERVER_MIGRATIONS_TABLE, MIGRATIONS).await?)
}

/// Applies all pending server migrations inside transactions and ensures best-effort
/// PostgreSQL `pg_trgm` search indexes outside the transaction.
pub async fn up(pool: &SqlPool) -> DbResult<Vec<&'static str>> {
    // Apply baseline first so fresh SQLite databases materialize baseline tables before we
    // check which forward migrations are already satisfied by the squashed baseline DDL.
    let mut applied = v_db::run_migrations(pool, SERVER_MIGRATIONS_TABLE, &MIGRATIONS[..1]).await?;

    // SQLite lacks `ALTER TABLE ADD COLUMN IF NOT EXISTS`; mark forward migrations as already
    // applied when a fresh baseline or pre-squash history reset already has the target shape.
    if pool.backend() == DbBackendKind::Sqlite {
        if sqlite_has_column(pool, "issue", "refining").await? {
            mark_sqlite_migration_applied(pool, m20261206_000001_split_issue_refining::VERSION).await?;
        }
        let spine_ready = sqlite_has_column(pool, "session", "owner_type").await?
            && sqlite_has_column(pool, "connector_outbox", "available_at").await?
            && sqlite_has_table(pool, "session_inbox").await?
            && !sqlite_has_table(pool, "channel_delivery").await?
            && !sqlite_has_table(pool, "session_mailbox").await?;
        if spine_ready {
            mark_sqlite_migration_applied(pool, m20261206_000002_platform_spine_and_session_inbox::VERSION).await?;
        }
        let session_cleanup_ready = sqlite_has_column(pool, "session", "mode").await?
            && !sqlite_has_column(pool, "session", "helper_mode").await?
            && !sqlite_has_column(pool, "session", "base").await?;
        if session_cleanup_ready {
            mark_sqlite_migration_applied(pool, m20261206_000003_session_spine_cleanup::VERSION).await?;
        }
        if sqlite_has_column(pool, "issue_comment", "mentions").await? {
            mark_sqlite_migration_applied(pool, m20261207_000001_issue_comment_mentions::VERSION).await?;
        }
    }

    applied.extend(v_db::run_migrations(pool, SERVER_MIGRATIONS_TABLE, &MIGRATIONS[1..]).await?);
    if pool.backend() == DbBackendKind::Postgres && exec_raw_sql(pool, "CREATE EXTENSION IF NOT EXISTS pg_trgm").await.is_ok() {
        for sql in m20261203_000001_baseline::POSTGRES_PG_TRGM_INDEXES {
            exec_raw_sql(pool, sql).await?;
        }
    }
    Ok(applied)
}
