//! Dual-backend persistence for transactional outbox rows (`outbox_item`) backed by
//! `vibevalley_kit::queue::outbox::SqlOutbox` (zero SeaORM entity).

use std::sync::Arc;

use sea_orm::{ConnectionTrait, DatabaseBackend, Statement};
use vibevalley_kit::db::DbBackendKind;
pub use vibevalley_kit::queue::outbox::OutboxItem;
use vibevalley_kit::queue::outbox::{DEFAULT_OUTBOX_TABLE, OutboxStore as _, enqueue_outbox_sql};
#[cfg(any(test, feature = "fake"))]
pub use vibevalley_kit::queue::outbox::{OUTBOX_STATUS_DONE, OUTBOX_STATUS_FAILED, OUTBOX_STATUS_PENDING};
use vibevalley_protocol::ApiError;

use crate::db::{Database, DbError, Tx};

/// Default crash-recovery lease duration for claimed `outbox_item` rows (5 minutes).
pub const DEFAULT_OUTBOX_LEASE_MS: i64 = 5 * 60 * 1000;

#[derive(Clone)]
pub struct OutboxService {
    db: Arc<Database>,
}

impl OutboxService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    /// Enqueues an outbox item standalone on the write pool.
    pub async fn enqueue(&self, topic: &str, payload_json: &str, now_ms: i64) -> Result<i64, ApiError> {
        self.db
            .sql_outbox()
            .enqueue(topic, payload_json, now_ms)
            .await
            .map_err(|e| DbError::from(e).into())
    }

    /// Enqueues an outbox item standalone scheduled for `available_at` (ms).
    pub async fn enqueue_at(&self, topic: &str, payload_json: &str, created_at: i64, available_at: i64) -> Result<i64, ApiError> {
        self.db
            .sql_outbox()
            .enqueue_at(topic, payload_json, created_at, available_at)
            .await
            .map_err(|e| DbError::from(e).into())
    }

    /// Single-roundtrip parameterized SQL enqueue inside an open SeaORM write transaction.
    pub async fn enqueue_in_tx(&self, tx: &Tx, topic: &str, payload_json: &str, now_ms: i64) -> Result<i64, ApiError> {
        let raw_backend = tx.get_database_backend();
        let kit_backend = match raw_backend {
            DatabaseBackend::Postgres => DbBackendKind::Postgres,
            _ => DbBackendKind::Sqlite,
        };
        let sql = enqueue_outbox_sql(kit_backend, DEFAULT_OUTBOX_TABLE).map_err(DbError::from)?;
        let stmt = Statement::from_sql_and_values(raw_backend, sql, [topic.into(), payload_json.into(), now_ms.into(), now_ms.into()]);
        let row = tx
            .query_one_raw(stmt)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::custom("outbox_item insert returned no row"))?;
        let id: i64 = row.try_get_by_index(0).map_err(DbError::from)?;
        Ok(id)
    }

    pub(in crate::service) async fn enqueue_event(&self, event: &vibevalley_core::events::OutboxEvent, now_ms: i64) -> Result<i64, ApiError> {
        let payload_json = event.serialize_payload_json()?;
        self.enqueue(event.topic(), &payload_json, now_ms).await
    }

    pub(in crate::service) async fn enqueue_event_in_tx(&self, tx: &Tx, event: &vibevalley_core::events::OutboxEvent, now_ms: i64) -> Result<i64, ApiError> {
        let payload_json = event.serialize_payload_json()?;
        self.enqueue_in_tx(tx, event.topic(), &payload_json, now_ms).await
    }

    /// Requeues any rows left in `processing` from an unclean shutdown back to `pending`.
    pub async fn recover_processing(&self, now_ms: i64) -> Result<u64, ApiError> {
        self.db.sql_outbox().recover_processing(now_ms).await.map_err(|e| DbError::from(e).into())
    }

    /// Requeues `processing` rows whose `locked_until` lease has expired (`<= now_ms`) back to `pending`.
    pub async fn reclaim_expired_leases(&self, now_ms: i64) -> Result<u64, ApiError> {
        self.db.sql_outbox().reclaim_expired_leases(now_ms).await.map_err(|e| DbError::from(e).into())
    }

    /// Atomically claims up to `limit` due `pending` outbox rows with [`DEFAULT_OUTBOX_LEASE_MS`],
    /// marking them `processing` and incrementing `attempts`.
    pub async fn claim_pending(&self, now_ms: i64, limit: u64) -> Result<Vec<OutboxItem>, ApiError> {
        self.db
            .sql_outbox()
            .claim_with_lease(now_ms, limit, Some(DEFAULT_OUTBOX_LEASE_MS))
            .await
            .map_err(|e| DbError::from(e).into())
    }

    /// Earliest `available_at` timestamp among `pending` items, if any.
    pub async fn next_pending_at(&self) -> Result<Option<i64>, ApiError> {
        self.db.sql_outbox().next_pending_at().await.map_err(|e| DbError::from(e).into())
    }

    /// Marks an outbox item delivered (`done`) and clears `last_error`.
    pub async fn complete(&self, id: i64) -> Result<(), ApiError> {
        self.db.sql_outbox().complete(id).await.map_err(|e| DbError::from(e).into())
    }

    /// Returns an outbox item to `pending` for retry at `available_at`, recording `error`.
    pub async fn reschedule(&self, id: i64, available_at: i64, error: &str) -> Result<(), ApiError> {
        self.db
            .sql_outbox()
            .reschedule(id, available_at, error)
            .await
            .map_err(|e| DbError::from(e).into())
    }

    /// Dead-letters an outbox item as `failed`, recording `error`.
    pub async fn fail(&self, id: i64, error: &str) -> Result<(), ApiError> {
        self.db.sql_outbox().fail(id, error).await.map_err(|e| DbError::from(e).into())
    }

    /// Lists dead-lettered (`failed`) outbox items newest first, up to `limit`.
    pub async fn list_failed(&self, limit: u64) -> Result<Vec<OutboxItem>, ApiError> {
        self.db.sql_outbox().list_failed(limit).await.map_err(|e| DbError::from(e).into())
    }

    /// Counts dead-lettered (`failed`) outbox items.
    pub async fn count_failed(&self) -> Result<u64, ApiError> {
        self.db.sql_outbox().count_failed().await.map_err(|e| DbError::from(e).into())
    }

    /// Requeues a single dead-lettered (`failed`) item back to `pending` with `attempts = 0`.
    pub async fn replay_failed(&self, id: i64, now_ms: i64) -> Result<bool, ApiError> {
        self.db.sql_outbox().replay_failed(id, now_ms).await.map_err(|e| DbError::from(e).into())
    }

    /// Requeues all dead-lettered (`failed`) items back to `pending` with `attempts = 0`.
    pub async fn replay_all_failed(&self, now_ms: i64) -> Result<u64, ApiError> {
        self.db.sql_outbox().replay_all_failed(now_ms).await.map_err(|e| DbError::from(e).into())
    }

    /// Deletes up to `limit` completed (`done`) outbox rows older than `before_ms`.
    pub async fn prune_done_batch(&self, before_ms: i64, limit: u64) -> Result<u64, ApiError> {
        self.db
            .sql_outbox()
            .prune_done_batch(before_ms, limit)
            .await
            .map_err(|e| DbError::from(e).into())
    }

    /// Lists all outbox items in insertion order.
    #[cfg(any(test, feature = "fake"))]
    pub async fn list(&self) -> Result<Vec<OutboxItem>, ApiError> {
        self.db.sql_outbox().list_all().await.map_err(|e| DbError::from(e).into())
    }
}
