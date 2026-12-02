use std::time::Duration;

pub use backon::ExponentialBackoff;
use backon::{BackoffBuilder as _, ExponentialBuilder};
use tokio_util::sync::CancellationToken;

use crate::process::IntoCancelToken;

/// Upper cap honored for server-supplied `Retry-After` hints.
pub const MAX_RETRY_AFTER: Duration = Duration::from_secs(60);

/// Decision returned by a retry classifier passed to [`RetryPolicy::run`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RetryDecision {
    Retry { after: Option<Duration> },
    Stop,
}

impl RetryDecision {
    pub const fn retry() -> Self {
        Self::Retry { after: None }
    }

    pub const fn retry_after(after: Option<Duration>) -> Self {
        Self::Retry { after }
    }

    pub const fn stop() -> Self {
        Self::Stop
    }
}

/// Error returned by [`RetryPolicy::run`] when an operation is cancelled or exhausts retries.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum RetryError<E> {
    #[error("operation cancelled")]
    Cancelled,
    #[error("{0}")]
    Inner(E),
}

impl<E> RetryError<E> {
    pub fn is_cancelled(&self) -> bool {
        matches!(self, Self::Cancelled)
    }

    pub fn into_inner(self) -> Option<E> {
        match self {
            Self::Cancelled => None,
            Self::Inner(err) => Some(err),
        }
    }
}

/// Exponential backoff retry policy with optional jitter and `Retry-After` cap.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct RetryPolicy {
    pub max_retries: usize,
    pub initial_backoff: Duration,
    pub max_backoff: Duration,
    pub jitter: bool,
}

impl Default for RetryPolicy {
    fn default() -> Self {
        Self {
            max_retries: 3,
            initial_backoff: Duration::from_millis(250),
            max_backoff: Duration::from_secs(4),
            jitter: false,
        }
    }
}

impl RetryPolicy {
    pub const fn new(max_retries: usize, initial_backoff: Duration, max_backoff: Duration) -> Self {
        Self {
            max_retries,
            initial_backoff,
            max_backoff,
            jitter: false,
        }
    }

    pub const fn none() -> Self {
        Self {
            max_retries: 0,
            initial_backoff: Duration::ZERO,
            max_backoff: Duration::ZERO,
            jitter: false,
        }
    }

    pub const fn with_jitter(mut self, jitter: bool) -> Self {
        self.jitter = jitter;
        self
    }

    pub const fn is_retryable_status(status: u16) -> bool {
        matches!(status, 408 | 429 | 500 | 502 | 503 | 504)
    }

    #[allow(clippy::disallowed_methods, reason = "kit RetryPolicy is the single approved wrapper around backon")]
    fn builder(&self) -> ExponentialBuilder {
        let mut builder = ExponentialBuilder::new()
            .with_factor(2.0)
            .with_min_delay(self.initial_backoff.min(self.max_backoff))
            .with_max_delay(self.max_backoff);
        if self.jitter {
            builder = builder.with_jitter();
        }
        builder
    }

    /// Builds a bounded `ExponentialBackoff` iterator yielding up to `max_retries` delays.
    pub fn backoff(&self) -> ExponentialBackoff {
        self.builder().with_max_times(self.max_retries).build()
    }

    /// Builds an unbounded `ExponentialBackoff` iterator (for reconnect/retry loops that stop on cancel).
    pub fn unbounded_backoff(&self) -> ExponentialBackoff {
        self.builder().without_max_times().build()
    }

    /// Computes the backoff delay for zero-based `attempt`, honoring capped `retry_after` when present.
    pub fn delay_for(&self, attempt: usize, retry_after: Option<Duration>) -> Duration {
        if let Some(after) = retry_after {
            return after.min(MAX_RETRY_AFTER);
        }
        let mut backoff = self.builder().without_max_times().build();
        backoff.nth(attempt.min(32)).unwrap_or(self.max_backoff).min(self.max_backoff)
    }

    /// Selects a capped `retry_after` duration if provided, else falls back to `backoff_delay`.
    pub fn resolve_delay(backoff_delay: Duration, retry_after: Option<Duration>) -> Duration {
        retry_after.map(|after| after.min(MAX_RETRY_AFTER)).unwrap_or(backoff_delay)
    }

    /// Runs `op` with exponential backoff, honoring `cancel` and `classify` decisions.
    pub async fn run<T, E>(
        &self,
        cancel: impl IntoCancelToken,
        classify: impl Fn(&E) -> RetryDecision,
        mut op: impl AsyncFnMut(usize) -> Result<T, E>,
    ) -> Result<T, RetryError<E>> {
        let cancel = cancel.into_cancel_token();
        let mut backoff = self.backoff();
        let mut attempt = 0usize;
        loop {
            if cancel.is_cancelled() {
                return Err(RetryError::Cancelled);
            }
            match op(attempt).await {
                Ok(val) => return Ok(val),
                Err(err) => {
                    if cancel.is_cancelled() {
                        return Err(RetryError::Cancelled);
                    }
                    match classify(&err) {
                        RetryDecision::Retry { after } => {
                            let Some(base_delay) = backoff.next() else {
                                return Err(RetryError::Inner(err));
                            };
                            let delay = Self::resolve_delay(base_delay, after);
                            if !sleep_cancelable(delay, &cancel).await {
                                return Err(RetryError::Cancelled);
                            }
                            attempt += 1;
                        }
                        RetryDecision::Stop => return Err(RetryError::Inner(err)),
                    }
                }
            }
        }
    }

    /// Runs `op` with exponential backoff without a cancellation token.
    pub async fn run_without_cancel<T, E>(&self, classify: impl Fn(&E) -> RetryDecision, mut op: impl AsyncFnMut(usize) -> Result<T, E>) -> Result<T, E> {
        let mut backoff = self.backoff();
        let mut attempt = 0usize;
        loop {
            match op(attempt).await {
                Ok(val) => return Ok(val),
                Err(err) => match classify(&err) {
                    RetryDecision::Retry { after } => {
                        let Some(base_delay) = backoff.next() else {
                            return Err(err);
                        };
                        let delay = Self::resolve_delay(base_delay, after);
                        if !delay.is_zero() {
                            tokio::time::sleep(delay).await;
                        }
                        attempt += 1;
                    }
                    RetryDecision::Stop => return Err(err),
                },
            }
        }
    }
}

/// Parses an integer seconds `Retry-After` header value.
pub fn parse_retry_after(value: &str) -> Option<Duration> {
    let secs: u64 = value.trim().parse().ok()?;
    Some(Duration::from_secs(secs))
}

/// Sleeps for `duration`, waking immediately with `false` if `cancel` is triggered.
pub async fn sleep_cancelable(duration: Duration, cancel: &CancellationToken) -> bool {
    if cancel.is_cancelled() {
        return false;
    }
    if duration.is_zero() {
        return true;
    }
    tokio::select! {
        biased;
        () = cancel.cancelled() => false,
        () = tokio::time::sleep(duration) => true,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn retry_policy_backoff_and_retry_after_caps() {
        let policy = RetryPolicy::default();
        assert_eq!(policy.delay_for(0, None), Duration::from_millis(250));
        assert_eq!(policy.delay_for(1, None), Duration::from_millis(500));
        assert_eq!(policy.delay_for(2, None), Duration::from_secs(1));
        assert_eq!(policy.delay_for(10, None), Duration::from_secs(4));
        assert_eq!(policy.delay_for(0, Some(Duration::from_secs(120))), MAX_RETRY_AFTER);
        assert_eq!(RetryPolicy::none().backoff().next(), None);
        assert_eq!(parse_retry_after(" 15 "), Some(Duration::from_secs(15)));
        assert_eq!(parse_retry_after("invalid"), None);
    }

    #[tokio::test(start_paused = true)]
    async fn sleep_cancelable_completes_and_cancels_on_virtual_clock() {
        let token = CancellationToken::new();
        let t0 = tokio::time::Instant::now();
        assert!(sleep_cancelable(Duration::from_secs(10), &token).await);
        assert_eq!(t0.elapsed(), Duration::from_secs(10));

        let child = token.child_token();
        let waiter = tokio::spawn(async move { sleep_cancelable(Duration::from_secs(60), &child).await });
        tokio::task::yield_now().await;
        tokio::time::advance(Duration::from_secs(3)).await;
        token.cancel();
        assert!(!waiter.await.unwrap());
        assert_eq!(t0.elapsed(), Duration::from_secs(13));
    }

    #[tokio::test(start_paused = true)]
    async fn retry_policy_run_retries_honors_retry_after_stops_and_cancels() {
        let policy = RetryPolicy::new(3, Duration::from_millis(100), Duration::from_secs(1));
        let cancel = CancellationToken::new();

        // Succeeds on 3rd attempt (attempt index 2), honoring Retry-After on attempt 0.
        let t0 = tokio::time::Instant::now();
        let mut seen = Vec::new();
        let out = policy
            .run(
                &cancel,
                |err: &&str| {
                    if *err == "rate_limited" {
                        RetryDecision::Retry {
                            after: Some(Duration::from_millis(250)),
                        }
                    } else if *err == "transient" {
                        RetryDecision::retry()
                    } else {
                        RetryDecision::Stop
                    }
                },
                async |attempt| {
                    seen.push(attempt);
                    match attempt {
                        0 => Err("rate_limited"),
                        1 => Err("transient"),
                        _ => Ok("ok"),
                    }
                },
            )
            .await;
        assert_eq!(out, Ok("ok"));
        assert_eq!(seen, vec![0, 1, 2]);
        // Attempt 0 backoff overridden by 250ms Retry-After; attempt 1 backoff = 200ms.
        let elapsed = t0.elapsed();
        assert!(
            elapsed >= Duration::from_millis(450) && elapsed <= Duration::from_millis(460),
            "unexpected elapsed: {elapsed:?}"
        );

        // Non-retryable error stops immediately.
        let mut tries = 0usize;
        let stopped = policy
            .run(
                &cancel,
                |_| RetryDecision::Stop,
                async |_| {
                    tries += 1;
                    Err::<(), _>("fatal")
                },
            )
            .await;
        assert_eq!(stopped, Err(RetryError::Inner("fatal")));
        assert_eq!(tries, 1);

        // Pre-cancelled token returns Cancelled before running op.
        let pre = CancellationToken::new();
        pre.cancel();
        let mut ran = false;
        let cancelled = policy
            .run(
                &pre,
                |_| RetryDecision::retry(),
                async |_| {
                    ran = true;
                    Ok::<_, ()>(())
                },
            )
            .await;
        assert_eq!(cancelled, Err(RetryError::Cancelled));
        assert!(!ran);

        // Exhausting retries returns inner error.
        let mut exhaust_tries = 0usize;
        let exhausted = policy
            .run_without_cancel(
                |_: &&str| RetryDecision::retry(),
                async |_| {
                    exhaust_tries += 1;
                    Err::<(), _>("still_failing")
                },
            )
            .await;
        assert_eq!(exhausted, Err("still_failing"));
        assert_eq!(exhaust_tries, 4); // 1 initial + 3 retries
    }
}
