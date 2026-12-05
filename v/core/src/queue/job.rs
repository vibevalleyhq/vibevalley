use std::fmt::Display;
use std::future::Future;
use std::num::NonZeroUsize;
use std::pin::Pin;
use std::sync::Arc;

use tokio::sync::Semaphore;
use tokio::task::JoinHandle;
use tracing::Instrument as _;

use crate::Kit;
use crate::core::{RetryPolicy, sleep_cancelable};

/// Boxed `Send` future returned by [`Job::handle`].
pub type BoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// Execution context passed to [`Job::handle`], carrying [`Kit`] and the zero-based attempt counter.
#[derive(Clone)]
pub struct JobContext {
    pub kit: Kit,
    pub attempt: usize,
}

/// Asynchronous background job contract with declarative retry policy (`laravel::queue` counterpart).
pub trait Job: Send + Sync + 'static {
    const NAME: &'static str;
    type Error: Display + Send + 'static;

    fn retry_policy(&self) -> RetryPolicy {
        RetryPolicy::default()
    }

    fn handle<'a>(&'a self, ctx: &'a JobContext) -> BoxFuture<'a, Result<(), Self::Error>>;
}

/// Bounded-concurrency background job runner integrated with [`Kit`]'s `TaskGroup` and [`RetryPolicy`].
#[derive(Clone)]
pub struct QueueWorker {
    kit: Kit,
    name: &'static str,
    permits: Arc<Semaphore>,
}

impl QueueWorker {
    pub fn new(kit: Kit, name: &'static str, concurrency: NonZeroUsize) -> Self {
        Self {
            kit,
            name,
            permits: Arc::new(Semaphore::new(concurrency.get())),
        }
    }

    /// Executes `job` inline with bounded retries and cancellation-aware exponential backoff.
    pub async fn run_now<J: Job>(&self, job: &J) -> Result<(), J::Error> {
        let policy = job.retry_policy();
        let cancel = self.kit.task.token();
        let mut attempt = 0usize;
        loop {
            let ctx = JobContext {
                kit: self.kit.clone(),
                attempt,
            };
            let span = tracing::debug_span!("kit.job", worker = self.name, job = J::NAME, attempt);
            match job.handle(&ctx).instrument(span).await {
                Ok(()) => return Ok(()),
                Err(err) => {
                    if attempt >= policy.max_retries || cancel.is_cancelled() {
                        tracing::warn!(worker = self.name, job = J::NAME, attempt, error = %err, "kit.job failed");
                        return Err(err);
                    }
                    let delay = policy.delay_for(attempt, None);
                    if !sleep_cancelable(delay, &cancel).await {
                        return Err(err);
                    }
                    attempt += 1;
                }
            }
        }
    }

    /// Dispatches `job` onto [`Kit`]'s `TaskGroup` respecting worker concurrency; returns `None` if cancelled before acquiring a slot.
    pub fn dispatch<J: Job>(&self, job: J) -> JoinHandle<Option<Result<(), J::Error>>> {
        let worker = self.clone();
        let cancel = self.kit.task.token();
        let permits = self.permits.clone();
        self.kit.task.spawn_named(J::NAME, async move {
            let permit = tokio::select! {
                biased;
                _ = cancel.cancelled() => return None,
                res = permits.acquire_owned() => res.ok()?,
            };
            let out = worker.run_now(&job).await;
            drop(permit);
            Some(out)
        })
    }
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    use super::*;

    struct FlakyJob {
        succeed_on: usize,
        calls: Arc<AtomicUsize>,
    }

    impl Job for FlakyJob {
        const NAME: &'static str = "demo.flaky";
        type Error = &'static str;

        fn retry_policy(&self) -> RetryPolicy {
            RetryPolicy::new(3, Duration::from_millis(100), Duration::from_secs(1))
        }

        fn handle<'a>(&'a self, ctx: &'a JobContext) -> BoxFuture<'a, Result<(), Self::Error>> {
            Box::pin(async move {
                self.calls.fetch_add(1, Ordering::SeqCst);
                if ctx.attempt >= self.succeed_on { Ok(()) } else { Err("transient failure") }
            })
        }
    }

    #[tokio::test(start_paused = true)]
    async fn queue_worker_retries_with_backoff_and_respects_max_retries() {
        let kit = Kit::new();
        let worker = QueueWorker::new(kit.clone(), "default", NonZeroUsize::new(2).unwrap());

        let calls = Arc::new(AtomicUsize::new(0));
        let handle = worker.dispatch(FlakyJob {
            succeed_on: 2,
            calls: calls.clone(),
        });
        let outcome = handle.await.unwrap().unwrap();
        assert_eq!(outcome, Ok(()));
        assert_eq!(calls.load(Ordering::SeqCst), 3);

        let exhausted_calls = Arc::new(AtomicUsize::new(0));
        let failed = worker
            .run_now(&FlakyJob {
                succeed_on: 99,
                calls: exhausted_calls.clone(),
            })
            .await;
        assert_eq!(failed, Err("transient failure"));
        assert_eq!(exhausted_calls.load(Ordering::SeqCst), 4);
    }
}
