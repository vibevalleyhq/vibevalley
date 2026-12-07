//! Domain-agnostic [`OutboxDispatcher`] driving claim, topic routing, exponential backoff,
//! dead-letter tracking, `Notify` wakeups, and [`TaskGroup`]-bound background execution.

use std::collections::HashMap;
use std::fmt::Display;
use std::future::Future;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Duration;

use parking_lot::RwLock;
use serde::de::DeserializeOwned;
use tokio::sync::Notify;

use super::{BoxFuture, OutboxDeadLetter, OutboxError, OutboxItem, OutboxRetryPolicy, OutboxStore};
use crate::core::time::{SharedClock, system_clock};
use crate::schedule::ScheduledHandle;
use crate::task::TaskGroup;

/// Default crash-recovery lease duration for claimed outbox rows (5 minutes).
pub const DEFAULT_OUTBOX_LEASE_MS: i64 = 5 * 60 * 1000;

/// Configuration governing [`OutboxDispatcher`] batch size, retry budget, lease, and poll timings.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OutboxDispatcherConfig {
    pub batch_size: u64,
    pub retry_policy: OutboxRetryPolicy,
    pub poll_interval: Duration,
    pub lease_ms: Option<i64>,
}

impl Default for OutboxDispatcherConfig {
    fn default() -> Self {
        Self {
            batch_size: 32,
            retry_policy: OutboxRetryPolicy::default(),
            poll_interval: Duration::from_secs(5),
            lease_ms: Some(DEFAULT_OUTBOX_LEASE_MS),
        }
    }
}

/// Claimed outbox item handed to a topic handler registered on [`OutboxDispatcher`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OutboxDelivery {
    pub id: i64,
    pub topic: String,
    pub payload_json: String,
    pub attempts: i64,
    pub created_at: i64,
}

impl OutboxDelivery {
    /// Decodes the delivery payload JSON into `T`.
    pub fn decode<T: DeserializeOwned>(&self) -> Result<T, serde_json::Error> {
        serde_json::from_str(&self.payload_json)
    }
}

struct OutboxHandlerFailure(String);

impl OutboxHandlerFailure {
    fn from_display(err: impl Display) -> Self {
        Self(err.to_string())
    }
}

impl std::fmt::Display for OutboxHandlerFailure {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.0)
    }
}

type OutboxHandler = Arc<dyn Fn(OutboxDelivery) -> BoxFuture<'static, Result<(), OutboxHandlerFailure>> + Send + Sync>;

/// Managed transactional outbox dispatcher backed by any [`OutboxStore`].
pub struct OutboxDispatcher {
    store: Arc<dyn OutboxStore>,
    config: OutboxDispatcherConfig,
    clock: SharedClock,
    handlers: RwLock<HashMap<String, OutboxHandler>>,
    notify: Notify,
    failed_count: AtomicU64,
}

impl OutboxDispatcher {
    pub fn new(store: Arc<dyn OutboxStore>) -> Self {
        Self::with_config(store, OutboxDispatcherConfig::default())
    }

    pub fn with_config(store: Arc<dyn OutboxStore>, config: OutboxDispatcherConfig) -> Self {
        Self {
            store,
            config,
            clock: system_clock(),
            handlers: RwLock::new(HashMap::new()),
            notify: Notify::new(),
            failed_count: AtomicU64::new(0),
        }
    }

    pub fn with_clock(mut self, clock: SharedClock) -> Self {
        self.clock = clock;
        self
    }

    pub fn clock(&self) -> &SharedClock {
        &self.clock
    }

    pub fn store(&self) -> &Arc<dyn OutboxStore> {
        &self.store
    }

    /// Returns the last observed dead-letter (`failed`) count without blocking on I/O.
    pub fn cached_failed_count(&self) -> u64 {
        self.failed_count.load(Ordering::Relaxed)
    }

    /// Queries the authoritative dead-letter (`failed`) count and refreshes the cached counter.
    pub async fn failed_count(&self) -> Result<u64, OutboxError> {
        let count = self.store.count_failed().await?;
        self.failed_count.store(count, Ordering::Relaxed);
        Ok(count)
    }

    /// Lists up to `limit` dead-lettered (`failed`) outbox items newest-first.
    pub async fn list_failed(&self, limit: u64) -> Result<Vec<OutboxDeadLetter>, OutboxError> {
        let rows = self.store.list_failed(limit).await?;
        Ok(rows.into_iter().map(OutboxDeadLetter::from).collect())
    }

    /// Replays a single dead-lettered (`failed`) item by ID, resetting its attempts and waking the dispatcher.
    pub async fn replay_failed(&self, id: i64) -> Result<bool, OutboxError> {
        let replayed = self.store.replay_failed(id, self.clock.now_ms()).await?;
        if replayed {
            let _ = self.failed_count().await;
            tracing::info!(outbox_id = id, "outbox dead-letter item replayed");
            self.wake();
        }
        Ok(replayed)
    }

    /// Replays all dead-lettered (`failed`) items, resetting their attempts and waking the dispatcher.
    pub async fn replay_all_failed(&self) -> Result<u64, OutboxError> {
        let replayed = self.store.replay_all_failed(self.clock.now_ms()).await?;
        if replayed > 0 {
            let _ = self.failed_count().await;
            tracing::info!(replayed, "outbox dead-letter items replayed");
            self.wake();
        }
        Ok(replayed)
    }

    /// Registers the sole async handler for `topic`, replacing any previous handler on that topic.
    pub fn register<F, Fut, E>(&self, topic: impl Into<String>, handler: F)
    where
        F: Fn(OutboxDelivery) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = Result<(), E>> + Send + 'static,
        E: Display + 'static,
    {
        let topic = topic.into();
        let wrapped: OutboxHandler = Arc::new(move |delivery| {
            let fut = handler(delivery);
            Box::pin(async move { fut.await.map_err(OutboxHandlerFailure::from_display) })
        });
        if self.handlers.write().insert(topic.clone(), wrapped).is_some() {
            tracing::debug!(topic = %topic, "outbox.register replacing existing topic handler");
        }
    }

    /// Wakes the background outbox dispatcher immediately.
    pub fn wake(&self) {
        self.notify.notify_one();
    }

    /// Starts the background outbox dispatcher bound to `task`'s lifecycle.
    pub fn start(self: &Arc<Self>, task: &TaskGroup) -> ScheduledHandle {
        let dispatcher = self.clone();
        let cancel = task.child_token();
        let task_cancel = cancel.clone();
        let handle = task.spawn_named("outbox.dispatch", async move {
            if let Err(err) = dispatcher.store.recover_processing(dispatcher.clock.now_ms()).await {
                tracing::warn!(error = %err, "outbox.recover_processing failed");
            }
            if let Ok(failed) = dispatcher.failed_count().await
                && failed > 0
            {
                tracing::warn!(failed_count = failed, "outbox started with existing dead-letter items");
            }

            loop {
                if task_cancel.is_cancelled() {
                    return;
                }

                let now_ms = dispatcher.clock.now_ms();
                let next = match dispatcher.store.next_pending_at().await {
                    Ok(next) => next,
                    Err(err) => {
                        tracing::warn!(error = %err, "outbox.next_pending_at failed");
                        tokio::select! {
                            biased;
                            () = task_cancel.cancelled() => return,
                            () = dispatcher.notify.notified() => {}
                            () = tokio::time::sleep(dispatcher.config.poll_interval) => {}
                        }
                        continue;
                    }
                };

                match next {
                    Some(available_at) if available_at <= now_ms => {
                        let drained = match dispatcher.drain_once(now_ms).await {
                            Ok(count) => count,
                            Err(err) => {
                                tracing::warn!(error = %err, "outbox.drain_once failed");
                                0
                            }
                        };

                        if task_cancel.is_cancelled() {
                            return;
                        }

                        if drained as u64 >= dispatcher.config.batch_size {
                            tokio::task::yield_now().await;
                        } else if drained == 0 {
                            tokio::select! {
                                biased;
                                () = task_cancel.cancelled() => return,
                                () = dispatcher.notify.notified() => {}
                                () = tokio::time::sleep(dispatcher.config.poll_interval) => {}
                            }
                        }
                    }
                    Some(available_at) => {
                        let wait = Duration::from_millis((available_at - now_ms) as u64).min(dispatcher.config.poll_interval);
                        tokio::select! {
                            biased;
                            () = task_cancel.cancelled() => return,
                            () = dispatcher.notify.notified() => {}
                            () = tokio::time::sleep(wait) => {}
                        }
                    }
                    None => {
                        tokio::select! {
                            biased;
                            () = task_cancel.cancelled() => return,
                            () = dispatcher.notify.notified() => {}
                        }
                    }
                }
            }
        });
        ScheduledHandle::from_parts(cancel, handle)
    }

    /// Claims and dispatches up to `config.batch_size` due rows at `current_ms`, reclaiming expired leases first.
    pub async fn drain_once(&self, current_ms: i64) -> Result<usize, OutboxError> {
        self.store.reclaim_expired_leases(current_ms).await?;
        let rows = self.store.claim_with_lease(current_ms, self.config.batch_size, self.config.lease_ms).await?;
        let count = rows.len();
        for row in rows {
            self.dispatch_row(row, current_ms).await?;
        }
        Ok(count)
    }

    /// Drains due outbox rows at the current clock timestamp.
    pub async fn drain_once_now(&self) -> Result<usize, OutboxError> {
        self.drain_once(self.clock.now_ms()).await
    }

    async fn dispatch_row(&self, row: OutboxItem, current_ms: i64) -> Result<(), OutboxError> {
        if let Err(err) = serde_json::from_str::<serde_json::Value>(&row.payload_json) {
            let msg = format!("invalid outbox payload json: {err}");
            tracing::error!(
                outbox_id = row.id,
                topic = %row.topic,
                attempts = row.attempts,
                error = %msg,
                "outbox item dead-lettered due to invalid payload json"
            );
            self.store.fail(row.id, &msg).await?;
            self.failed_count.fetch_add(1, Ordering::Relaxed);
            return Ok(());
        }

        let handler = self.handlers.read().get(&row.topic).cloned();
        let Some(handler) = handler else {
            let msg = format!("no outbox handler registered for topic `{}`", row.topic);
            self.handle_failure(row.id, &row.topic, row.attempts, current_ms, &msg).await?;
            return Ok(());
        };

        let topic = row.topic.clone();
        let delivery = OutboxDelivery {
            id: row.id,
            topic: row.topic,
            payload_json: row.payload_json,
            attempts: row.attempts,
            created_at: row.created_at,
        };
        match handler(delivery).await {
            Ok(()) => self.store.complete(row.id).await,
            Err(err) => self.handle_failure(row.id, &topic, row.attempts, current_ms, &err.0).await,
        }
    }

    async fn handle_failure(&self, id: i64, topic: &str, attempts: i64, current_ms: i64, err: &str) -> Result<(), OutboxError> {
        let policy = self.config.retry_policy;
        if policy.is_exhausted(attempts) {
            tracing::error!(
                outbox_id = id,
                topic = %topic,
                attempts,
                max_attempts = policy.max_attempts,
                error = %err,
                "outbox item exhausted retries and entered dead-letter (failed) state"
            );
            self.store.fail(id, err).await?;
            self.failed_count.fetch_add(1, Ordering::Relaxed);
            Ok(())
        } else {
            let next_at = policy.next_available_at(current_ms, attempts);
            self.store.reschedule(id, next_at, err).await
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicBool, AtomicUsize};

    use super::*;
    use crate::core::time::ManualClock;
    use crate::queue::outbox::MemoryOutbox;

    #[tokio::test(start_paused = true)]
    async fn dispatcher_retries_dead_letters_replays_and_stops_cleanly() {
        let store = Arc::new(MemoryOutbox::new());
        let clock = Arc::new(ManualClock::new(1_000));
        let dispatcher = Arc::new(
            OutboxDispatcher::with_config(
                store.clone(),
                OutboxDispatcherConfig {
                    batch_size: 8,
                    retry_policy: OutboxRetryPolicy::new(2, Duration::from_millis(100), Duration::from_millis(200)),
                    poll_interval: Duration::from_secs(10),
                    lease_ms: Some(5_000),
                },
            )
            .with_clock(clock.clone()),
        );

        let fail_mode = Arc::new(AtomicBool::new(true));
        let ok_count = Arc::new(AtomicUsize::new(0));
        let fm = fail_mode.clone();
        let oc = ok_count.clone();
        dispatcher.register("demo.topic", move |d| {
            let fm = fm.clone();
            let oc = oc.clone();
            async move {
                let val: serde_json::Value = d.decode().map_err(|e| e.to_string())?;
                assert_eq!(val["k"], 7);
                if fm.load(Ordering::SeqCst) {
                    Err("boom".to_owned())
                } else {
                    oc.fetch_add(1, Ordering::SeqCst);
                    Ok(())
                }
            }
        });

        let id = store.enqueue("demo.topic", r#"{"k":7}"#, 1_000).await.unwrap();
        assert_eq!(dispatcher.drain_once(1_000).await.unwrap(), 1);
        assert_eq!(dispatcher.drain_once(1_099).await.unwrap(), 0);
        assert_eq!(dispatcher.drain_once(1_100).await.unwrap(), 1);
        assert_eq!(dispatcher.cached_failed_count(), 1);

        fail_mode.store(false, Ordering::SeqCst);
        clock.set(2_000);
        let tasks = TaskGroup::new();
        let handle = dispatcher.start(&tasks);
        assert!(dispatcher.replay_failed(id).await.unwrap());
        tokio::task::yield_now().await;
        tokio::time::advance(Duration::from_millis(10)).await;
        tokio::task::yield_now().await;
        assert_eq!(ok_count.load(Ordering::SeqCst), 1);
        assert_eq!(dispatcher.failed_count().await.unwrap(), 0);
        handle.stop().await;
    }
}
