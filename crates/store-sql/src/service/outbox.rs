//! Dual-backend persistence for transactional outbox rows (`outbox_item`) backed by
//! `v_db::outbox::SqlOutbox`.

use std::sync::Arc;

pub use v_core::queue::outbox::OutboxItem;
use v_core::queue::outbox::OutboxStore as _;
#[cfg(any(test, feature = "fake"))]
pub use v_core::queue::outbox::{OUTBOX_STATUS_DONE, OUTBOX_STATUS_FAILED, OUTBOX_STATUS_PENDING};

use crate::db::{Database, DbError, DbResult, Tx};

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

    pub async fn enqueue(&self, topic: &str, payload_json: &str, now_ms: i64) -> DbResult<i64> {
        Ok(self.db.sql_outbox().enqueue(topic, payload_json, now_ms).await?)
    }

    pub async fn enqueue_at(&self, topic: &str, payload_json: &str, created_at: i64, available_at: i64) -> DbResult<i64> {
        Ok(self.db.sql_outbox().enqueue_at(topic, payload_json, created_at, available_at).await?)
    }

    /// Single-roundtrip parameterized SQL enqueue inside an open write transaction.
    pub async fn enqueue_in_tx(&self, tx: &Tx, topic: &str, payload_json: &str, now_ms: i64) -> DbResult<i64> {
        let mut guard = tx.lock().await;
        Ok(self.db.sql_outbox().enqueue_in_tx(&mut guard, topic, payload_json, now_ms, now_ms).await?)
    }

    pub async fn enqueue_event(&self, event: &vibevalley_core::events::OutboxEvent, now_ms: i64) -> DbResult<i64> {
        let payload_json = event.serialize_payload_json().map_err(|e| DbError::custom(e.message))?;
        self.enqueue(event.topic(), &payload_json, now_ms).await
    }

    pub async fn enqueue_event_in_tx(&self, tx: &Tx, event: &vibevalley_core::events::OutboxEvent, now_ms: i64) -> DbResult<i64> {
        let payload_json = event.serialize_payload_json().map_err(|e| DbError::custom(e.message))?;
        self.enqueue_in_tx(tx, event.topic(), &payload_json, now_ms).await
    }

    pub async fn recover_processing(&self, now_ms: i64) -> DbResult<u64> {
        Ok(self.db.sql_outbox().recover_processing(now_ms).await?)
    }

    pub async fn reclaim_expired_leases(&self, now_ms: i64) -> DbResult<u64> {
        Ok(self.db.sql_outbox().reclaim_expired_leases(now_ms).await?)
    }

    pub async fn claim_pending(&self, now_ms: i64, limit: u64) -> DbResult<Vec<OutboxItem>> {
        Ok(self.db.sql_outbox().claim_with_lease(now_ms, limit, Some(DEFAULT_OUTBOX_LEASE_MS)).await?)
    }

    pub async fn next_pending_at(&self) -> DbResult<Option<i64>> {
        Ok(self.db.sql_outbox().next_pending_at().await?)
    }

    pub async fn complete(&self, id: i64) -> DbResult<()> {
        Ok(self.db.sql_outbox().complete(id).await?)
    }

    pub async fn reschedule(&self, id: i64, available_at: i64, error: &str) -> DbResult<()> {
        Ok(self.db.sql_outbox().reschedule(id, available_at, error).await?)
    }

    pub async fn fail(&self, id: i64, error: &str) -> DbResult<()> {
        Ok(self.db.sql_outbox().fail(id, error).await?)
    }

    pub async fn list_failed(&self, limit: u64) -> DbResult<Vec<OutboxItem>> {
        Ok(self.db.sql_outbox().list_failed(limit).await?)
    }

    pub async fn count_failed(&self) -> DbResult<u64> {
        Ok(self.db.sql_outbox().count_failed().await?)
    }

    pub async fn replay_failed(&self, id: i64, now_ms: i64) -> DbResult<bool> {
        Ok(self.db.sql_outbox().replay_failed(id, now_ms).await?)
    }

    pub async fn replay_all_failed(&self, now_ms: i64) -> DbResult<u64> {
        Ok(self.db.sql_outbox().replay_all_failed(now_ms).await?)
    }

    pub async fn prune_done_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        Ok(self.db.sql_outbox().prune_done_batch(before_ms, limit).await?)
    }

    #[cfg(any(test, feature = "fake"))]
    pub async fn list(&self) -> DbResult<Vec<OutboxItem>> {
        Ok(self.db.sql_outbox().list_all().await?)
    }
}
