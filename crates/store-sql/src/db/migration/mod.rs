//! Versioned SQL migrations for the VibeValley server schema (SQLite + PostgreSQL).
//!
//! Applied versions are tracked in `seaql_server_migrations` and verified on
//! startup by `db::verify::verify_schema`. Pre-release schema changes may squash
//! into the baseline migration (`just db-reset` resets dev DBs); post-release
//! changes must append forward-only `mYYYYMMDD_HHMMSS_<desc>` modules without
//! editing shipped migrations in place.

pub mod m20261203_000001_baseline;

use vibevalley_kit::db::{DbBackendKind, SqlMigration, SqlPool, exec_raw_sql};

use crate::db::DbResult;

pub const SERVER_MIGRATIONS_TABLE: &str = "seaql_server_migrations";
pub const BASELINE_MIGRATION_VERSION: &str = m20261203_000001_baseline::VERSION;

pub const MIGRATIONS: &[SqlMigration] = &[m20261203_000001_baseline::MIGRATION];

/// Non-mutating check returning the ordered list of unapplied server migration versions.
pub async fn pending_versions(pool: &SqlPool) -> DbResult<Vec<&'static str>> {
    Ok(vibevalley_kit::db::pending_migrations(pool, SERVER_MIGRATIONS_TABLE, MIGRATIONS).await?)
}

/// Non-mutating check returning `true` when at least one server migration is pending.
pub async fn has_pending_migrations(pool: &SqlPool) -> DbResult<bool> {
    Ok(vibevalley_kit::db::has_pending_migrations(pool, SERVER_MIGRATIONS_TABLE, MIGRATIONS).await?)
}

/// Applies all pending server migrations inside transactions and ensures best-effort
/// PostgreSQL `pg_trgm` search indexes outside the transaction.
pub async fn up(pool: &SqlPool) -> DbResult<Vec<&'static str>> {
    let applied = vibevalley_kit::db::run_migrations(pool, SERVER_MIGRATIONS_TABLE, MIGRATIONS).await?;
    if pool.backend() == DbBackendKind::Postgres
        && exec_raw_sql(pool, "CREATE EXTENSION IF NOT EXISTS pg_trgm").await.is_ok()
    {
        for sql in m20261203_000001_baseline::POSTGRES_PG_TRGM_INDEXES {
            exec_raw_sql(pool, sql).await?;
        }
    }
    Ok(applied)
}
