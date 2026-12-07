//! Storage adapter and delivery decoder for [`super::Outbox`].

use std::sync::Arc;

use serde::Deserialize;
use serde::de::DeserializeOwned;
use v_core::queue::outbox::{BoxFuture as KitBoxFuture, OutboxDelivery as KitOutboxDelivery, OutboxError, OutboxItem, OutboxStore};
use vibevalley_core::events::{
    OUTBOX_CRON_DUE, OUTBOX_ISSUE_ASSIGNED, OUTBOX_ISSUE_COMMENTED, OUTBOX_ISSUE_EPISODE, OUTBOX_ISSUE_SETTLED, OUTBOX_SESSION_REMEMBER,
    OUTBOX_SESSION_REPORTED, OutboxEvent,
};
use vibevalley_protocol::{ApiError, BizCode};

use crate::service::Service;

pub(super) fn from_kit_err(err: OutboxError) -> ApiError {
    match err {
        OutboxError::Store(message) => ApiError::new(BizCode::InternalError, message),
        other => ApiError::new(BizCode::InternalError, other.to_string()),
    }
}

fn to_kit_err(err: crate::service::DbError) -> OutboxError {
    OutboxError::Store(err.to_string())
}

#[derive(Clone)]
pub(super) struct ServiceOutboxStore(pub(super) Arc<Service>);

impl OutboxStore for ServiceOutboxStore {
    fn enqueue_at<'a>(&'a self, topic: &'a str, payload_json: &'a str, created_at: i64, available_at: i64) -> KitBoxFuture<'a, Result<i64, OutboxError>> {
        Box::pin(async move {
            self.0
                .outbox
                .enqueue_at(topic, payload_json, created_at, available_at)
                .await
                .map_err(to_kit_err)
        })
    }

    fn claim_with_lease<'a>(&'a self, now_ms: i64, limit: u64, _lease_ms: Option<i64>) -> KitBoxFuture<'a, Result<Vec<OutboxItem>, OutboxError>> {
        Box::pin(async move { self.0.outbox.claim_pending(now_ms, limit).await.map_err(to_kit_err) })
    }

    fn recover_processing<'a>(&'a self, now_ms: i64) -> KitBoxFuture<'a, Result<u64, OutboxError>> {
        Box::pin(async move { self.0.outbox.recover_processing(now_ms).await.map_err(to_kit_err) })
    }

    fn reclaim_expired_leases<'a>(&'a self, now_ms: i64) -> KitBoxFuture<'a, Result<u64, OutboxError>> {
        Box::pin(async move { self.0.outbox.reclaim_expired_leases(now_ms).await.map_err(to_kit_err) })
    }

    fn next_pending_at(&self) -> KitBoxFuture<'_, Result<Option<i64>, OutboxError>> {
        Box::pin(async move { self.0.outbox.next_pending_at().await.map_err(to_kit_err) })
    }

    fn complete(&self, id: i64) -> KitBoxFuture<'_, Result<(), OutboxError>> {
        Box::pin(async move { self.0.outbox.complete(id).await.map_err(to_kit_err) })
    }

    fn reschedule<'a>(&'a self, id: i64, available_at: i64, error: &'a str) -> KitBoxFuture<'a, Result<(), OutboxError>> {
        Box::pin(async move { self.0.outbox.reschedule(id, available_at, error).await.map_err(to_kit_err) })
    }

    fn fail<'a>(&'a self, id: i64, error: &'a str) -> KitBoxFuture<'a, Result<(), OutboxError>> {
        Box::pin(async move { self.0.outbox.fail(id, error).await.map_err(to_kit_err) })
    }

    fn list_failed(&self, limit: u64) -> KitBoxFuture<'_, Result<Vec<OutboxItem>, OutboxError>> {
        Box::pin(async move { self.0.outbox.list_failed(limit).await.map_err(to_kit_err) })
    }

    fn count_failed(&self) -> KitBoxFuture<'_, Result<u64, OutboxError>> {
        Box::pin(async move { self.0.outbox.count_failed().await.map_err(to_kit_err) })
    }

    fn replay_failed(&self, id: i64, now_ms: i64) -> KitBoxFuture<'_, Result<bool, OutboxError>> {
        Box::pin(async move { self.0.outbox.replay_failed(id, now_ms).await.map_err(to_kit_err) })
    }

    fn replay_all_failed(&self, now_ms: i64) -> KitBoxFuture<'_, Result<u64, OutboxError>> {
        Box::pin(async move { self.0.outbox.replay_all_failed(now_ms).await.map_err(to_kit_err) })
    }

    fn prune_done_batch(&self, before_ms: i64, limit: u64) -> KitBoxFuture<'_, Result<u64, OutboxError>> {
        Box::pin(async move { self.0.outbox.prune_done_batch(before_ms, limit).await.map_err(to_kit_err) })
    }

    fn list_all(&self) -> KitBoxFuture<'_, Result<Vec<OutboxItem>, OutboxError>> {
        Box::pin(async move {
            #[cfg(any(test, feature = "fake"))]
            {
                self.0.outbox.list().await.map_err(to_kit_err)
            }
            #[cfg(not(any(test, feature = "fake")))]
            {
                Ok(Vec::new())
            }
        })
    }
}

/// Configuration governing outbox batch size, retry budget, and backoff timings.
#[cfg(test)]
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct OutboxConfig {
    pub(super) batch_size: u64,
    pub(super) max_attempts: i64,
    pub(super) base_backoff: std::time::Duration,
    pub(super) max_backoff: std::time::Duration,
    pub(super) poll_interval: std::time::Duration,
}

#[cfg(test)]
impl Default for OutboxConfig {
    fn default() -> Self {
        let defaults = v_core::queue::outbox::OutboxDispatcherConfig::default();
        Self {
            batch_size: defaults.batch_size,
            max_attempts: defaults.retry_policy.max_attempts,
            base_backoff: defaults.retry_policy.base_backoff,
            max_backoff: defaults.retry_policy.max_backoff,
            poll_interval: defaults.poll_interval,
        }
    }
}

/// Claimed outbox item handed to a registered topic handler.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OutboxDelivery {
    pub id: i64,
    pub topic: String,
    pub payload_json: String,
    pub attempts: i64,
    pub created_at: i64,
}

impl From<KitOutboxDelivery> for OutboxDelivery {
    fn from(d: KitOutboxDelivery) -> Self {
        Self {
            id: d.id,
            topic: d.topic,
            payload_json: d.payload_json,
            attempts: d.attempts,
            created_at: d.created_at,
        }
    }
}

impl OutboxDelivery {
    /// Decodes the delivery payload JSON into `T`.
    pub fn decode<T: DeserializeOwned>(&self) -> Result<T, serde_json::Error> {
        serde_json::from_str(&self.payload_json)
    }

    /// Decodes the delivery envelope as a typed [`OutboxEvent`].
    pub fn decode_event(&self) -> Result<OutboxEvent, serde_json::Error> {
        match self.topic.as_str() {
            OUTBOX_SESSION_REPORTED => Ok(OutboxEvent::SessionReported(serde_json::from_str(&self.payload_json)?)),
            OUTBOX_SESSION_REMEMBER => {
                #[derive(Deserialize)]
                struct OwnedRemember {
                    agent: String,
                    text: String,
                    repo: Option<String>,
                }
                let p: OwnedRemember = serde_json::from_str(&self.payload_json)?;
                Ok(OutboxEvent::SessionRemember {
                    agent: p.agent,
                    text: p.text,
                    repo: p.repo,
                })
            }
            OUTBOX_ISSUE_EPISODE => {
                #[derive(Deserialize)]
                struct OwnedEpisode {
                    agent: String,
                    title: Option<String>,
                    text: String,
                    repo: Option<String>,
                    session: Option<String>,
                }
                let p: OwnedEpisode = serde_json::from_str(&self.payload_json)?;
                Ok(OutboxEvent::IssueEpisode {
                    agent: p.agent,
                    title: p.title,
                    text: p.text,
                    repo: p.repo,
                    session: p.session,
                })
            }
            OUTBOX_ISSUE_SETTLED => Ok(OutboxEvent::IssueSettled(serde_json::from_str(&self.payload_json)?)),
            OUTBOX_ISSUE_ASSIGNED => Ok(OutboxEvent::IssueAssigned(serde_json::from_str(&self.payload_json)?)),
            OUTBOX_ISSUE_COMMENTED => Ok(OutboxEvent::IssueCommented(serde_json::from_str(&self.payload_json)?)),
            OUTBOX_CRON_DUE => Ok(OutboxEvent::CronDue(serde_json::from_str(&self.payload_json)?)),
            _ => Err(serde::de::Error::custom(format!("unknown outbox topic `{}`", self.topic))),
        }
    }
}
