//! Transactional outbox adapter: atomic enqueue inside [`crate::service::Tx`]
//! transactions via [`crate::service::Service`], typed [`OutboxEvent`] payloads,
//! and background dispatch delegated to [`vibevalley_kit::queue::outbox::OutboxDispatcher`].

use std::fmt::Display;
use std::future::Future;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use serde::Deserialize;
use serde::de::DeserializeOwned;
pub use vibevalley_core::events::{
    OUTBOX_CONNECTOR_NOTIFY, OUTBOX_CRON_DUE, OUTBOX_ISSUE_EPISODE, OUTBOX_SESSION_REMEMBER, OUTBOX_SESSION_REPORTED, OutboxConnectorNotify, OutboxCronDue,
    OutboxEvent, OutboxSessionReported,
};
use vibevalley_kit::app::{FnService, service as managed_service};
use vibevalley_kit::core::time::SharedClock;
pub use vibevalley_kit::queue::outbox::OutboxDeadLetter;
use vibevalley_kit::queue::outbox::{
    BoxFuture as KitBoxFuture, OutboxDelivery as KitOutboxDelivery, OutboxDispatcher, OutboxDispatcherConfig, OutboxError, OutboxItem, OutboxStore,
};
#[cfg(test)]
use vibevalley_kit::queue::outbox::{DEFAULT_OUTBOX_LEASE_MS, OutboxRetryPolicy};
use vibevalley_protocol::{ApiError, BizCode};

use super::task::TaskGroup;
use crate::service::{Service, Tx, TxContext};

fn from_kit_err(err: OutboxError) -> ApiError {
    match err {
        OutboxError::Store(message) => ApiError::new(BizCode::InternalError, message),
        other => ApiError::new(BizCode::InternalError, other.to_string()),
    }
}

fn to_kit_err(err: ApiError) -> OutboxError {
    OutboxError::Store(err.message)
}

#[derive(Clone)]
struct ServiceOutboxStore(Arc<Service>);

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
struct OutboxConfig {
    batch_size: u64,
    max_attempts: i64,
    base_backoff: Duration,
    max_backoff: Duration,
    poll_interval: Duration,
}

#[cfg(test)]
impl Default for OutboxConfig {
    fn default() -> Self {
        let defaults = OutboxDispatcherConfig::default();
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
            OUTBOX_CONNECTOR_NOTIFY => Ok(OutboxEvent::ConnectorNotify(serde_json::from_str(&self.payload_json)?)),
            OUTBOX_CRON_DUE => Ok(OutboxEvent::CronDue(serde_json::from_str(&self.payload_json)?)),
            _ => Err(serde::de::Error::custom(format!("unknown outbox topic `{}`", self.topic))),
        }
    }
}

/// Transactional outbox adapter backed by [`Service::outbox`] and [`OutboxDispatcher`].
pub struct Outbox {
    service: Arc<Service>,
    config: OutboxDispatcherConfig,
    dispatcher: Arc<OutboxDispatcher>,
    started: AtomicBool,
}

impl Outbox {
    /// Creates an [`Outbox`] dispatcher with default retry and poll configuration.
    pub fn new(service: Arc<Service>) -> Self {
        Self::with_dispatcher_config(service, OutboxDispatcherConfig::default())
    }

    fn with_dispatcher_config(service: Arc<Service>, config: OutboxDispatcherConfig) -> Self {
        let store: Arc<dyn OutboxStore> = Arc::new(ServiceOutboxStore(service.clone()));
        let dispatcher = Arc::new(OutboxDispatcher::with_config(store, config.clone()));
        Self {
            service,
            config,
            dispatcher,
            started: AtomicBool::new(false),
        }
    }

    #[cfg(test)]
    fn with_config(service: Arc<Service>, config: OutboxConfig) -> Self {
        Self::with_dispatcher_config(
            service,
            OutboxDispatcherConfig {
                batch_size: config.batch_size,
                retry_policy: OutboxRetryPolicy::new(config.max_attempts, config.base_backoff, config.max_backoff),
                poll_interval: config.poll_interval,
                lease_ms: Some(DEFAULT_OUTBOX_LEASE_MS),
            },
        )
    }

    /// Overrides the clock used for enqueue timestamps, recovery, and retry scheduling.
    pub fn with_clock(mut self, clock: SharedClock) -> Self {
        let store: Arc<dyn OutboxStore> = Arc::new(ServiceOutboxStore(self.service.clone()));
        self.dispatcher = Arc::new(OutboxDispatcher::with_config(store, self.config.clone()).with_clock(clock));
        self
    }

    fn now_ms(&self) -> i64 {
        self.dispatcher.clock().now_ms()
    }

    /// Returns the last observed dead-letter (`failed`) count without blocking on I/O.
    pub fn cached_failed_count(&self) -> u64 {
        self.dispatcher.cached_failed_count()
    }

    /// Queries the authoritative dead-letter (`failed`) count and refreshes the cached counter.
    pub async fn failed_count_async(&self) -> Result<u64, ApiError> {
        self.dispatcher.failed_count().await.map_err(from_kit_err)
    }

    /// Lists up to `limit` dead-lettered (`failed`) outbox items newest-first.
    pub async fn list_failed_async(&self, limit: u64) -> Result<Vec<OutboxDeadLetter>, ApiError> {
        self.dispatcher.list_failed(limit).await.map_err(from_kit_err)
    }

    /// Replays a single dead-lettered (`failed`) item by ID, resetting its attempts and waking the dispatcher.
    pub async fn replay_failed_async(&self, id: i64) -> Result<bool, ApiError> {
        self.dispatcher.replay_failed(id).await.map_err(from_kit_err)
    }

    /// Replays all dead-lettered (`failed`) items, resetting their attempts and waking the dispatcher.
    pub async fn replay_all_failed_async(&self) -> Result<u64, ApiError> {
        self.dispatcher.replay_all_failed().await.map_err(from_kit_err)
    }

    /// Enqueues a typed [`OutboxEvent`] standalone on the write pool using the configured clock.
    pub async fn enqueue_event(&self, event: &OutboxEvent) -> Result<i64, ApiError> {
        let payload_json = event.serialize_payload_json()?;
        let id = self.service.outbox.enqueue(event.topic(), &payload_json, self.now_ms()).await?;
        self.wake();
        Ok(id)
    }

    /// Enqueues a typed [`OutboxEvent`] standalone scheduled for `available_at` (ms).
    pub async fn enqueue_event_at(&self, event: &OutboxEvent, available_at: i64) -> Result<i64, ApiError> {
        let payload_json = event.serialize_payload_json()?;
        let id = self
            .service
            .outbox
            .enqueue_at(event.topic(), &payload_json, self.now_ms(), available_at)
            .await?;
        self.wake();
        Ok(id)
    }

    /// Enqueues a typed [`OutboxEvent`] inside an open write transaction using the configured clock.
    pub async fn enqueue_event_in_tx(&self, tx: &Tx, event: &OutboxEvent) -> Result<i64, ApiError> {
        self.enqueue_event_in_tx_at(tx, event, self.now_ms()).await
    }

    /// Enqueues a typed [`OutboxEvent`] inside `tx` and registers a post-commit hook
    /// so [`Self::wake`] fires automatically ONLY after the transaction commits.
    pub async fn enqueue_event_in_tx_with_hooks(self: &Arc<Self>, tx: &TxContext<Tx>, event: &OutboxEvent) -> Result<i64, ApiError> {
        let id = self.enqueue_event_in_tx(tx.conn(), event).await?;
        let outbox = self.clone();
        tx.on_commit(move || outbox.wake());
        Ok(id)
    }

    async fn enqueue_event_in_tx_at(&self, tx: &Tx, event: &OutboxEvent, now_ms: i64) -> Result<i64, ApiError> {
        let payload_json = event.serialize_payload_json()?;
        self.service.outbox.enqueue_in_tx(tx, event.topic(), &payload_json, now_ms).await
    }

    #[cfg(test)]
    async fn enqueue_in_tx(&self, tx: &Tx, topic: &str, payload_json: &str) -> Result<i64, ApiError> {
        self.enqueue_in_tx_at(tx, topic, payload_json, self.now_ms()).await
    }

    #[cfg(test)]
    async fn enqueue_in_tx_at(&self, tx: &Tx, topic: &str, payload_json: &str, now_ms: i64) -> Result<i64, ApiError> {
        self.service.outbox.enqueue_in_tx(tx, topic, payload_json, now_ms).await
    }

    /// Registers the sole async handler for `topic`, replacing any previous handler on that topic.
    pub fn register<F, Fut, E>(&self, topic: impl Into<String>, handler: F)
    where
        F: Fn(OutboxDelivery) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = Result<(), E>> + Send + 'static,
        E: Display + 'static,
    {
        self.dispatcher.register(topic, move |d| handler(OutboxDelivery::from(d)));
    }

    /// Wakes the background outbox dispatcher (call after committing a transaction that enqueued items).
    pub fn wake(&self) {
        self.dispatcher.wake();
    }

    /// Starts the background outbox dispatcher bound to `task`'s lifecycle.
    ///
    /// No-ops when already started by [`Self::managed_service`] under `ServiceSupervisor`.
    pub fn start(self: &Arc<Self>, task: &TaskGroup) {
        if !self.started.swap(true, Ordering::AcqRel) {
            let _ = self.dispatcher.start(task);
        }
    }

    /// Returns a [`FnService`] adapter that runs the background outbox dispatcher
    /// inside `kit::app::ServiceSupervisor`.
    pub fn managed_service(self: &Arc<Self>) -> FnService {
        let ready_outbox = self.clone();
        let run_outbox = self.clone();
        managed_service("outbox.dispatch", move |cancel| async move {
            let tasks = TaskGroup::new();
            let handle = run_outbox.dispatcher.start(&tasks);
            cancel.cancelled().await;
            handle.stop().await;
            let _ = tasks.shutdown(Duration::from_secs(2)).await;
            run_outbox.started.store(false, Ordering::Release);
        })
        .ready(move || async move {
            if ready_outbox.started.swap(true, Ordering::AcqRel) {
                return Err("outbox dispatcher already started".into());
            }
            Ok(())
        })
    }

    /// Drains due outbox rows at the current clock timestamp.
    pub(crate) async fn drain_once_now(&self) -> Result<usize, ApiError> {
        self.dispatcher.drain_once_now().await.map_err(from_kit_err)
    }

    #[cfg(test)]
    pub(crate) async fn drain_once(&self, current_ms: i64) -> Result<usize, ApiError> {
        self.dispatcher.drain_once(current_ms).await.map_err(from_kit_err)
    }
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicUsize, Ordering};

    use tokio::sync::Notify;
    use vibevalley_core::SliceMask;

    use super::*;
    use crate::service::outbox::{OUTBOX_STATUS_DONE, OUTBOX_STATUS_FAILED, OUTBOX_STATUS_PENDING};

    async fn test_service() -> (tempfile::TempDir, Arc<Service>) {
        let dir = tempfile::tempdir().unwrap();
        let service = Service::open(dir.path()).await.unwrap();
        (dir, service)
    }

    #[tokio::test]
    async fn transactional_enqueue_commits_and_rolls_back_atomically_with_write_dirty() {
        let (_dir, service) = test_service().await;
        let outbox = Arc::new(Outbox::new(service.clone()));

        let outbox_c = outbox.clone();
        let aborted: Result<((), SliceMask), ApiError> = service
            .write_dirty(move |tx| {
                Box::pin(async move {
                    outbox_c.enqueue_in_tx_at(tx, "channel.deliver", r#"{"id":"never"}"#, 1_000).await?;
                    Err(ApiError::new(vibevalley_protocol::BizCode::InternalError, "abort tx"))
                })
            })
            .await;
        assert!(aborted.is_err());
        assert!(service.outbox.list().await.unwrap().is_empty());

        let outbox_c = outbox.clone();
        let (item_id, dirty): (i64, SliceMask) = service
            .write_dirty(move |tx| {
                Box::pin(async move {
                    let id = outbox_c.enqueue_in_tx_at(tx, "channel.deliver", r#"{"id":"ok"}"#, 1_000).await?;
                    Ok::<_, ApiError>((id, SliceMask::COLLAB))
                })
            })
            .await
            .unwrap();
        assert_eq!(dirty, SliceMask::COLLAB);

        let rows = service.outbox.list().await.unwrap();
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].id, item_id);
        assert_eq!(rows[0].topic, "channel.deliver");
        assert_eq!(rows[0].status, OUTBOX_STATUS_PENDING);
        assert_eq!(rows[0].attempts, 0);

        service.close().await;
    }

    #[tokio::test]
    async fn handler_failure_retries_with_exponential_backoff_and_succeeds_or_fails() {
        let (_dir, service) = test_service().await;
        let outbox = Arc::new(Outbox::with_config(
            service.clone(),
            OutboxConfig {
                batch_size: 10,
                max_attempts: 3,
                base_backoff: Duration::from_millis(100),
                max_backoff: Duration::from_millis(250),
                poll_interval: Duration::from_secs(1),
            },
        ));

        let seen_attempts = Arc::new(AtomicUsize::new(0));
        let counter = seen_attempts.clone();
        outbox.register("retry.then.ok", move |delivery| {
            let counter = counter.clone();
            async move {
                let n = counter.fetch_add(1, Ordering::SeqCst) + 1;
                if n < 3 {
                    Err(format!("transient failure #{n} (attempts={})", delivery.attempts))
                } else {
                    Ok(())
                }
            }
        });

        outbox.register("always.fail", |_delivery| async move { Err::<(), _>("permanent boom") });

        let outbox_c = outbox.clone();
        let (ok_id, fail_id) = service
            .write_dirty(move |tx| {
                Box::pin(async move {
                    let a = outbox_c.enqueue_in_tx_at(tx, "retry.then.ok", r#"{"n":1}"#, 1_000).await?;
                    let b = outbox_c.enqueue_in_tx_at(tx, "always.fail", r#"{"n":2}"#, 1_000).await?;
                    Ok::<_, ApiError>(((a, b), SliceMask::NONE))
                })
            })
            .await
            .unwrap()
            .0;

        assert_eq!(outbox.drain_once(1_000).await.unwrap(), 2);
        let rows = service.outbox.list().await.unwrap();
        assert_eq!(rows[0].id, ok_id);
        assert_eq!(rows[0].status, OUTBOX_STATUS_PENDING);
        assert_eq!(rows[0].attempts, 1);
        assert_eq!(rows[0].available_at, 1_100);
        assert!(rows[0].last_error.as_deref().unwrap().contains("transient failure #1"));

        assert_eq!(outbox.drain_once(1_099).await.unwrap(), 0);

        assert_eq!(outbox.drain_once(1_100).await.unwrap(), 2);
        let rows = service.outbox.list().await.unwrap();
        assert_eq!(rows[0].attempts, 2);
        assert_eq!(rows[0].available_at, 1_300);

        assert_eq!(outbox.drain_once(1_300).await.unwrap(), 2);
        let rows = service.outbox.list().await.unwrap();
        assert_eq!(rows[0].id, ok_id);
        assert_eq!(rows[0].status, OUTBOX_STATUS_DONE);
        assert_eq!(rows[0].last_error, None);
        assert_eq!(rows[1].id, fail_id);
        assert_eq!(rows[1].status, OUTBOX_STATUS_FAILED);
        assert_eq!(rows[1].attempts, 3);
        assert_eq!(rows[1].last_error.as_deref(), Some("permanent boom"));

        service.close().await;
    }

    #[tokio::test]
    async fn task_group_bound_worker_recovers_processing_rows_dispatches_and_shuts_down() {
        let (_dir, service) = test_service().await;
        let outbox = Arc::new(Outbox::with_config(
            service.clone(),
            OutboxConfig {
                poll_interval: Duration::from_secs(30),
                ..Default::default()
            },
        ));

        let outbox_c = outbox.clone();
        let (id, _) = service
            .write_dirty(move |tx| {
                Box::pin(async move {
                    let id = outbox_c.enqueue_in_tx_at(tx, "job.run", r#"{"hello":"world"}"#, 500).await?;
                    Ok::<_, ApiError>((id, SliceMask::OPS))
                })
            })
            .await
            .unwrap();
        let claimed = service.outbox.claim_pending(500, 10).await.unwrap();
        assert_eq!(claimed.len(), 1);
        assert_eq!(claimed[0].id, id);

        let task = TaskGroup::new();
        let done_notify = Arc::new(Notify::new());
        let done_tx = done_notify.clone();
        outbox.register("job.run", move |delivery| {
            let done_tx = done_tx.clone();
            async move {
                assert_eq!(delivery.payload_json, r#"{"hello":"world"}"#);
                done_tx.notify_one();
                Ok::<_, String>(())
            }
        });

        outbox.start(&task);
        vibevalley_kit::task::timeout(Duration::from_secs(2), done_notify.notified()).await.unwrap();

        let delivered2 = Arc::new(Notify::new());
        let delivered2_tx = delivered2.clone();
        outbox.register("job.two", move |_| {
            let delivered2_tx = delivered2_tx.clone();
            async move {
                delivered2_tx.notify_one();
                Ok::<_, String>(())
            }
        });
        let outbox_c = outbox.clone();
        service
            .write_dirty(move |tx| {
                Box::pin(async move {
                    outbox_c.enqueue_in_tx(tx, "job.two", r#"{"two":true}"#).await?;
                    Ok::<_, ApiError>(((), SliceMask::NONE))
                })
            })
            .await
            .unwrap();
        outbox.wake();
        vibevalley_kit::task::timeout(Duration::from_secs(2), delivered2.notified()).await.unwrap();

        assert!(task.shutdown(Duration::from_secs(2)).await);
        let rows = service.outbox.list().await.unwrap();
        assert_eq!(rows.len(), 2);
        assert!(rows.iter().all(|r| r.status == OUTBOX_STATUS_DONE));

        service.close().await;
    }

    #[tokio::test]
    async fn with_clock_timestamps_enqueues_and_register_replaces_existing_handler() {
        let (_dir, service) = test_service().await;
        let clock = Arc::new(vibevalley_kit::core::time::ManualClock::new(42_000));
        let outbox = Arc::new(Outbox::new(service.clone()).with_clock(clock.clone()));

        let first_calls = Arc::new(AtomicUsize::new(0));
        let second_calls = Arc::new(AtomicUsize::new(0));

        let c1 = first_calls.clone();
        outbox.register("dup.topic", move |_| {
            let c1 = c1.clone();
            async move {
                c1.fetch_add(1, Ordering::SeqCst);
                Ok::<_, String>(())
            }
        });
        let c2 = second_calls.clone();
        outbox.register("dup.topic", move |_| {
            let c2 = c2.clone();
            async move {
                c2.fetch_add(1, Ordering::SeqCst);
                Ok::<_, String>(())
            }
        });

        let outbox_c = outbox.clone();
        service
            .write_dirty(move |tx| {
                Box::pin(async move {
                    outbox_c.enqueue_in_tx(tx, "dup.topic", r#"{"ok":true}"#).await?;
                    Ok::<_, ApiError>(((), SliceMask::NONE))
                })
            })
            .await
            .unwrap();

        let rows = service.outbox.list().await.unwrap();
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].created_at, 42_000);
        assert_eq!(rows[0].available_at, 42_000);

        assert_eq!(outbox.drain_once(42_000).await.unwrap(), 1);
        assert_eq!(first_calls.load(Ordering::SeqCst), 0);
        assert_eq!(second_calls.load(Ordering::SeqCst), 1);

        service.close().await;
    }

    #[tokio::test]
    async fn dead_letter_observability_and_replay_recovers_failed_items() {
        use std::sync::atomic::AtomicBool;

        let (_dir, service) = test_service().await;
        let clock = Arc::new(vibevalley_kit::core::time::ManualClock::new(10_000));
        let outbox = Arc::new(
            Outbox::with_config(
                service.clone(),
                OutboxConfig {
                    batch_size: 10,
                    max_attempts: 2,
                    base_backoff: Duration::from_millis(100),
                    max_backoff: Duration::from_millis(200),
                    poll_interval: Duration::from_secs(5),
                },
            )
            .with_clock(clock.clone()),
        );

        let should_fail = Arc::new(AtomicBool::new(true));
        let delivered = Arc::new(AtomicUsize::new(0));
        let fail_flag = should_fail.clone();
        let delivered_c = delivered.clone();
        outbox.register("dlq.topic", move |_delivery| {
            let fail_flag = fail_flag.clone();
            let delivered_c = delivered_c.clone();
            async move {
                if fail_flag.load(Ordering::SeqCst) {
                    Err("downstream 503".to_owned())
                } else {
                    delivered_c.fetch_add(1, Ordering::SeqCst);
                    Ok(())
                }
            }
        });

        let outbox_c = outbox.clone();
        let (id1, id2) = service
            .write_dirty(move |tx| {
                Box::pin(async move {
                    let a = outbox_c.enqueue_in_tx_at(tx, "dlq.topic", r#"{"n":1}"#, 10_000).await?;
                    let b = outbox_c.enqueue_in_tx_at(tx, "dlq.topic", r#"{"n":2}"#, 10_000).await?;
                    Ok::<_, ApiError>(((a, b), SliceMask::NONE))
                })
            })
            .await
            .unwrap()
            .0;

        assert_eq!(outbox.drain_once(10_000).await.unwrap(), 2);
        assert_eq!(outbox.failed_count_async().await.unwrap(), 0);

        // Second attempt exhausts `max_attempts = 2` -> both enter dead-letter (`failed`) state.
        assert_eq!(outbox.drain_once(10_100).await.unwrap(), 2);
        assert_eq!(outbox.cached_failed_count(), 2);
        assert_eq!(outbox.failed_count_async().await.unwrap(), 2);

        let failed_items = outbox.list_failed_async(10).await.unwrap();
        assert_eq!(failed_items.len(), 2);
        assert_eq!(failed_items[0].id, id2);
        assert_eq!(failed_items[1].id, id1);
        assert_eq!(failed_items[0].last_error.as_deref(), Some("downstream 503"));

        // Fix downstream handler and replay a single dead-letter item by ID.
        should_fail.store(false, Ordering::SeqCst);
        clock.set(20_000);
        assert!(outbox.replay_failed_async(id1).await.unwrap());
        assert!(!outbox.replay_failed_async(id1).await.unwrap(), "replaying non-failed row returns false");
        assert_eq!(outbox.cached_failed_count(), 1);
        assert_eq!(outbox.drain_once(20_000).await.unwrap(), 1);
        assert_eq!(delivered.load(Ordering::SeqCst), 1);

        // Replay remaining dead-letter items in bulk.
        assert_eq!(outbox.replay_all_failed_async().await.unwrap(), 1);
        assert_eq!(outbox.cached_failed_count(), 0);
        assert_eq!(outbox.drain_once(20_000).await.unwrap(), 1);
        assert_eq!(delivered.load(Ordering::SeqCst), 2);
        assert_eq!(outbox.failed_count_async().await.unwrap(), 0);

        service.close().await;
    }

    #[tokio::test]
    async fn post_commit_hooks_wakes_outbox_only_after_commit_and_suppresses_on_rollback() {
        let (_dir, service) = test_service().await;
        let outbox = Arc::new(Outbox::with_config(
            service.clone(),
            OutboxConfig {
                poll_interval: Duration::from_secs(60),
                ..Default::default()
            },
        ));
        let delivered = Arc::new(Notify::new());
        let delivered_c = delivered.clone();
        outbox.register(OUTBOX_SESSION_REMEMBER, move |_| {
            let delivered_c = delivered_c.clone();
            async move {
                delivered_c.notify_one();
                Ok::<_, String>(())
            }
        });

        let task = TaskGroup::new();
        outbox.start(&task);

        // Rolled-back transaction must NOT commit row or deliver event.
        let rb: Result<((), vibevalley_kit::core::DirtyMask), ApiError> = vibevalley_kit::db::tx(service.as_ref())
            .run({
                let outbox = outbox.clone();
                move |tx| {
                    let outbox = outbox.clone();
                    async move {
                        let ev = OutboxEvent::SessionRemember {
                            agent: "a1".into(),
                            text: "rolled back".into(),
                            repo: None,
                        };
                        outbox.enqueue_event_in_tx_with_hooks(&tx, &ev).await?;
                        Err(ApiError::new(vibevalley_protocol::BizCode::InternalError, "rollback"))
                    }
                }
            })
            .await;
        assert!(rb.is_err());
        assert!(service.outbox.list().await.unwrap().is_empty());

        // Committed transaction enqueues row AND fires post-commit `outbox.wake()` immediately.
        let (id, _) = vibevalley_kit::db::tx(service.as_ref())
            .run({
                let outbox = outbox.clone();
                move |tx| {
                    let outbox = outbox.clone();
                    async move {
                        let ev = OutboxEvent::SessionRemember {
                            agent: "a1".into(),
                            text: "committed".into(),
                            repo: None,
                        };
                        outbox.enqueue_event_in_tx_with_hooks(&tx, &ev).await
                    }
                }
            })
            .await
            .unwrap();
        assert!(id > 0);
        vibevalley_kit::task::timeout(Duration::from_secs(2), delivered.notified()).await.unwrap();
        assert!(task.shutdown(Duration::from_secs(2)).await);
        service.close().await;
    }
}
