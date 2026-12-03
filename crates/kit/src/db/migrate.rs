//! Lightweight versioned SQL migration runner compatible with existing SeaORM history tables
//! (`seaql_migrations` / `seaql_server_migrations`).

use std::collections::HashSet;
use std::time::{SystemTime, UNIX_EPOCH};

use crate::db::engine::{DbBackendKind, SqlPool};
use crate::db::qb::{QbError, RawQuery, SqlTx, SqlVal, exec_raw_sql, query_all};
use crate::db::query::QueryBuildError;
use crate::db::schema::list_tables_sql;

/// A single versioned, idempotent SQL migration with optional SQLite vs PostgreSQL dialects.
#[derive(Debug, Clone, Copy)]
pub struct SqlMigration {
    pub version: &'static str,
    pub sqlite_sql: &'static str,
    pub postgres_sql: &'static str,
}

impl SqlMigration {
    /// Creates a migration whose ANSI SQL runs identically on SQLite and PostgreSQL.
    pub const fn shared(version: &'static str, sql: &'static str) -> Self {
        Self {
            version,
            sqlite_sql: sql,
            postgres_sql: sql,
        }
    }

    /// Creates a migration with separate SQLite and PostgreSQL scripts.
    pub const fn dialect(version: &'static str, sqlite_sql: &'static str, postgres_sql: &'static str) -> Self {
        Self {
            version,
            sqlite_sql,
            postgres_sql,
        }
    }

    pub const fn sql_for(&self, backend: DbBackendKind) -> &'static str {
        match backend {
            DbBackendKind::Sqlite => self.sqlite_sql,
            DbBackendKind::Postgres => self.postgres_sql,
        }
    }
}

fn validate_history_table(table: &'static str) -> Result<(), QbError> {
    if table.is_empty() || !table.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_') {
        return Err(QbError::Build(QueryBuildError::InvalidIdentifier(table)));
    }
    Ok(())
}

async fn history_table_exists(pool: &SqlPool, history_table: &'static str) -> Result<bool, QbError> {
    let rows = query_all(pool, list_tables_sql(pool.backend()), &[]).await?;
    for row in rows {
        let name: String = row.get_index(0)?;
        if name == history_table {
            return Ok(true);
        }
    }
    Ok(false)
}

async fn load_applied_versions(pool: &SqlPool, history_table: &'static str) -> Result<HashSet<String>, QbError> {
    let sql = format!("SELECT \"version\" FROM \"{history_table}\"");
    let rows = query_all(pool, &sql, &[]).await?;
    let mut applied = HashSet::with_capacity(rows.len());
    for row in rows {
        applied.insert(row.get_index::<String>(0)?);
    }
    Ok(applied)
}

/// Returns the ordered list of migration versions not yet recorded in `history_table`.
///
/// Pure read-only check: does not create `history_table` if missing, so callers can decide
/// whether to take a pre-migration backup before mutating the database.
pub async fn pending_migrations(
    pool: &SqlPool,
    history_table: &'static str,
    migrations: &[SqlMigration],
) -> Result<Vec<&'static str>, QbError> {
    validate_history_table(history_table)?;
    if !history_table_exists(pool, history_table).await? {
        return Ok(migrations.iter().map(|m| m.version).collect());
    }
    let applied = load_applied_versions(pool, history_table).await?;
    Ok(migrations
        .iter()
        .filter(|m| !applied.contains(m.version))
        .map(|m| m.version)
        .collect())
}

/// Non-mutating check returning `true` when at least one migration in `migrations` is unapplied.
pub async fn has_pending_migrations(
    pool: &SqlPool,
    history_table: &'static str,
    migrations: &[SqlMigration],
) -> Result<bool, QbError> {
    Ok(!pending_migrations(pool, history_table, migrations).await?.is_empty())
}

/// Ensures `history_table` exists, skips already-recorded versions, and applies each pending
/// migration inside a write transaction, recording `(version, unix_secs)`.
///
/// Returns the versions applied during this call (empty when already up to date).
pub async fn run_migrations(
    pool: &SqlPool,
    history_table: &'static str,
    migrations: &[SqlMigration],
) -> Result<Vec<&'static str>, QbError> {
    validate_history_table(history_table)?;
    let create_sql = format!(
        "CREATE TABLE IF NOT EXISTS \"{history_table}\" (\"version\" TEXT NOT NULL PRIMARY KEY, \"applied_at\" BIGINT NOT NULL)"
    );
    exec_raw_sql(pool, &create_sql).await?;

    let applied = load_applied_versions(pool, history_table).await?;
    let backend = pool.backend();
    let mut newly_applied = Vec::new();

    for migration in migrations {
        if applied.contains(migration.version) {
            continue;
        }
        let applied_at = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .unwrap_or_default()
            .as_secs() as i64;
        let mut tx = SqlTx::begin_write(pool).await?;
        let script = migration.sql_for(backend);
        if !script.trim().is_empty() {
            exec_raw_sql(&mut tx, script).await?;
        }
        let mut record = RawQuery::new(backend);
        record
            .sql("INSERT INTO \"")
            .sql(history_table)
            .sql("\" (\"version\", \"applied_at\") VALUES (")
            .bind(SqlVal::Text(migration.version.to_owned()))
            .sql(", ")
            .bind(SqlVal::Int(applied_at))
            .sql(")");
        record.exec(&mut tx).await?;
        tx.commit().await?;
        newly_applied.push(migration.version);
    }

    Ok(newly_applied)
}
