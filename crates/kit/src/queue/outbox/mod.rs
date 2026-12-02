//! Domain-agnostic transactional outbox primitives (`OutboxStore`, `OutboxDispatcher`,
//! `MemoryOutbox`, `SqlOutbox`, dead-letter DTOs, retry policy, and conformance tests).

pub mod dead_letter;
pub mod dispatcher;
pub mod memory;
#[cfg(feature = "db-sql")]
pub mod sql;
mod store;

pub use dead_letter::{DeadLetterSummary, OutboxDeadLetter};
pub use dispatcher::{DEFAULT_OUTBOX_LEASE_MS, OutboxDelivery, OutboxDispatcher, OutboxDispatcherConfig};
pub use memory::MemoryOutbox;
#[cfg(feature = "db-sql")]
pub use sql::{DEFAULT_OUTBOX_TABLE, OutboxLeaseMode, SqlOutbox, enqueue_outbox_sql, ensure_outbox_table_sql};
pub use store::*;

#[cfg(test)]
mod conformance_tests {
    use super::*;

    #[tokio::test]
    async fn memory_outbox_satisfies_conformance_contract() {
        let store = MemoryOutbox::new();
        assert_outbox_conformance(&store).await;
    }

    #[cfg(feature = "db-sql")]
    #[tokio::test]
    async fn sql_outbox_sqlite_locked_until_and_compat_modes_satisfy_conformance_contract() {
        use crate::db::engine::{SqlPool, SqlitePoolConfig, connect_sqlite_pool};

        let pool1 = connect_sqlite_pool(&SqlitePoolConfig::in_memory()).await.unwrap();
        let store1 = SqlOutbox::new(SqlPool::Sqlite(pool1.clone()));
        store1.ensure_schema().await.unwrap();
        assert_outbox_conformance(&store1).await;
        pool1.close().await;

        let pool2 = connect_sqlite_pool(&SqlitePoolConfig::in_memory()).await.unwrap();
        sqlx::query(
            "CREATE TABLE outbox_item (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                topic TEXT NOT NULL,
                payload_json TEXT NOT NULL,
                status TEXT NOT NULL DEFAULT 'pending',
                attempts INTEGER NOT NULL DEFAULT 0,
                available_at INTEGER NOT NULL,
                created_at INTEGER NOT NULL,
                last_error TEXT
            )",
        )
        .execute(&pool2)
        .await
        .unwrap();
        let store2 = SqlOutbox::with_options(
            SqlPool::Sqlite(pool2.clone()),
            SqlPool::Sqlite(pool2.clone()),
            DEFAULT_OUTBOX_TABLE,
            OutboxLeaseMode::AvailableAtColumn,
        )
        .unwrap();
        assert_outbox_conformance(&store2).await;
        pool2.close().await;
    }
}
