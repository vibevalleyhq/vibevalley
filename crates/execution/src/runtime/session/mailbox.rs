//! Persistent dual-backend mailbox helpers for [`super::SessionEngine`],
//! delegating all database operations to [`crate::runtime::RuntimeHost`].

pub use crate::store_types::{MailboxEntry, MailboxSource, MailboxStatus};

use super::engine::SessionEngine;
use crate::runtime::{Result, RuntimeError};

impl SessionEngine {
    pub async fn enqueue_mailbox_async(
        &self,
        session_id: &str,
        idempotency_key: &str,
        source: MailboxSource,
        source_message_id: Option<&str>,
        payload: &str,
    ) -> Result<MailboxEntry> {
        let now = self.0.host.now();
        self.0
            .host
            .session_enqueue_mailbox(session_id, idempotency_key, source, source_message_id, payload, now)
            .await
            .map_err(RuntimeError::Store)
    }

    pub async fn withdraw_mailbox_async(&self, idempotency_key: &str) -> Result<bool> {
        let now = self.0.host.now();
        self.0.host.session_withdraw_mailbox(idempotency_key, now).await.map_err(RuntimeError::Store)
    }

    pub async fn withdraw_mailbox_by_message_async(&self, message_id: &str) -> Result<u64> {
        let now = self.0.host.now();
        self.0
            .host
            .session_withdraw_mailbox_by_message(message_id, now)
            .await
            .map_err(RuntimeError::Store)
    }

    pub async fn claim_next_mailbox_async(&self, session_id: &str) -> Result<Option<MailboxEntry>> {
        let now = self.0.host.now();
        self.0.host.session_claim_next_mailbox(session_id, now).await.map_err(RuntimeError::Store)
    }

    pub async fn claim_mailbox_by_key_async(&self, idempotency_key: &str) -> Result<bool> {
        let now = self.0.host.now();
        self.0
            .host
            .session_claim_mailbox_by_key(idempotency_key, now)
            .await
            .map_err(RuntimeError::Store)
    }

    pub async fn settle_mailbox_async(&self, id: i64, ok: bool, result: Option<&str>) -> Result<()> {
        let now = self.0.host.now();
        self.0.host.session_settle_mailbox(id, ok, result, now).await.map_err(RuntimeError::Store)
    }

    pub async fn mailbox_entries_async(&self, session_id: &str) -> Result<Vec<MailboxEntry>> {
        self.0.host.session_list_mailbox(session_id).await.map_err(RuntimeError::Store)
    }

    pub async fn drain_passive_context_async(&self, session_id: &str) -> Result<Vec<MailboxEntry>> {
        let now = self.0.host.now();
        self.0.host.session_drain_passive_context(session_id, now).await.map_err(RuntimeError::Store)
    }

    pub async fn has_pending_issue_comments_async(&self, session_id: &str) -> Result<bool> {
        self.0.host.session_has_pending_issue_comments(session_id).await.map_err(RuntimeError::Store)
    }

    pub async fn claim_pending_issue_comments_async(&self, session_id: &str) -> Result<Vec<MailboxEntry>> {
        let now = self.0.host.now();
        self.0
            .host
            .session_claim_pending_issue_comments(session_id, now)
            .await
            .map_err(RuntimeError::Store)
    }

    pub async fn requeue_claimed_mailboxes_async(&self, ids: &[i64]) -> Result<()> {
        let now = self.0.host.now();
        self.0.host.session_requeue_claimed_mailboxes(ids, now).await.map_err(RuntimeError::Store)
    }
}
