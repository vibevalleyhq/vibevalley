//! Retry backoff policy and cancelable sleep helpers.

mod retry;

pub use retry::{ExponentialBackoff, MAX_RETRY_AFTER, RetryDecision, RetryError, RetryPolicy, parse_retry_after, sleep_cancelable};
