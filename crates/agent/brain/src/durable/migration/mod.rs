//! Versioned SQL migrations for the durable runtime schema (SQLite + PostgreSQL).

pub mod m20261124_000001_create_durable_tables;

use vibevalley_kit::db::engine::SqlPool;
use vibevalley_kit::db::migrate::{self, SqlMigration};

use crate::durable::Result;

/// Preserves the legacy SeaORM migration history table so existing databases upgrade seamlessly.
pub const HISTORY_TABLE: &str = "seaql_migrations";

pub const MIGRATIONS: &[SqlMigration] = &[m20261124_000001_create_durable_tables::MIGRATION];

/// Applies all pending durable schema migrations in order.
pub async fn up(pool: &SqlPool) -> Result<()> {
    migrate::run_migrations(pool, HISTORY_TABLE, MIGRATIONS).await?;
    Ok(())
}

/// Non-mutating check returning `true` when at least one durable migration has not been recorded yet.
pub async fn has_pending_migrations(pool: &SqlPool) -> Result<bool> {
    Ok(migrate::has_pending_migrations(pool, HISTORY_TABLE, MIGRATIONS).await?)
}

#[cfg(test)]
mod tests {
    use vibevalley_kit::db::engine::{SqlitePoolConfig, connect_sqlite_pool};
    use vibevalley_kit::db::qb::{exec_raw_sql, query_scalar};

    use super::*;

    #[tokio::test]
    async fn fresh_db_migrates_and_existing_seaql_history_is_noop() -> Result<()> {
        let pool = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::in_memory()).await?);
        assert!(has_pending_migrations(&pool).await?);

        up(&pool).await?;
        assert!(!has_pending_migrations(&pool).await?);

        // Idempotent second call succeeds with no error.
        up(&pool).await?;
        assert!(!has_pending_migrations(&pool).await?);

        // Existing DB with pre-populated `seaql_migrations` skips re-running and preserves existing rows.
        let existing = SqlPool::Sqlite(connect_sqlite_pool(&SqlitePoolConfig::in_memory()).await?);
        exec_raw_sql(
            &existing,
            r#"
            CREATE TABLE "seaql_migrations" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" BIGINT NOT NULL);
            INSERT INTO "seaql_migrations" ("version", "applied_at") VALUES ('m20261124_000001_create_durable_tables', 1700000000);
            CREATE TABLE "durable_document" (
                "scope_kind" TEXT NOT NULL,
                "scope_id" TEXT NOT NULL,
                "doc_kind" TEXT NOT NULL,
                "rev" BIGINT NOT NULL,
                "state_json" TEXT NOT NULL,
                "updated_at_ms" BIGINT NOT NULL,
                PRIMARY KEY ("scope_kind", "scope_id", "doc_kind")
            );
            INSERT INTO "durable_document" VALUES ('global', 'keep', 'pi.test', 7, '{"ok":true}', 123);
            "#,
        )
        .await?;
        assert!(!has_pending_migrations(&existing).await?);
        up(&existing).await?;
        let rev: Option<i64> = query_scalar(&existing, r#"SELECT "rev" FROM "durable_document" WHERE "scope_id" = 'keep'"#).await?;
        assert_eq!(rev, Some(7));
        Ok(())
    }
}
