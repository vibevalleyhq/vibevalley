//! Shared API refusal helpers (`LookIn`, `missing`, `refused`, `internal`) and
//! idempotent request keys (`AsyncRequestKeys`).

use std::collections::HashMap;
use std::future::Future;
use std::sync::Arc;

use tokio::sync::Notify;
use v_core::core::fault::{ErrorClass, Reportable};
use v_core::sync::Mutex;
use v_core::time::{Clock, SharedClock, system_clock};
pub use vibevalley_core::error::{ApiResultExt, LookIn, internal, internal_ctx, missing, refused, refused_t};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, BizCode};

v_core::mirror_enum!(
    fn error_class_to_biz_code(ErrorClass) -> BizCode {
        InvalidInput, Unauthorized, Forbidden, NotFound
    }
    extra {
        ErrorClass::Conflict => BizCode::Refused,
        ErrorClass::RateLimited | ErrorClass::Unavailable => BizCode::ServiceUnavailable,
        ErrorClass::Internal => BizCode::InternalError,
    }
);

/// Maps a [`Reportable`] error into an [`ApiError`], emitting a `tracing::warn!`
/// when [`Reportable::should_report`] indicates a server/operational fault.
pub fn report_to_api<E: Reportable>(err: E) -> ApiError {
    let class = err.error_class();
    if err.should_report() {
        tracing::warn!(error_class = ?class, error = %err, "reporting operational error");
    }
    ApiError::new(error_class_to_biz_code(class), err.client_message().into_owned())
}

/// Extension methods turning `Result<T, E: Reportable>` into `Result<T, ApiError>`.
pub trait ReportResultExt<T> {
    fn report_api(self) -> Result<T, ApiError>;
}

impl<T, E: Reportable> ReportResultExt<T> for Result<T, E> {
    fn report_api(self) -> Result<T, ApiError> {
        self.map_err(report_to_api)
    }
}

const REQUEST_KEY_MAX: usize = 64;
const REQUEST_KEYS_KEPT: usize = 500;
const REQUEST_KEY_TTL_MS: i64 = 5 * 60_000;

/// Async idempotency gate: a retry with the same key receives the first answer
/// for five minutes; failures are not cached. Distinct keys execute concurrently
/// without holding a mutex across `.await`, while concurrent identical keys wait
/// on a per-key `Notify`.
pub struct AsyncRequestKeys<T> {
    state: Mutex<RequestKeysState<T>>,
    clock: SharedClock,
}

struct RequestKeysState<T> {
    order: Vec<String>,
    done: HashMap<String, (i64, T)>,
    inflight: HashMap<String, Arc<Notify>>,
}

impl<T> Default for RequestKeysState<T> {
    fn default() -> Self {
        Self {
            order: Vec::new(),
            done: HashMap::new(),
            inflight: HashMap::new(),
        }
    }
}

impl<T> AsyncRequestKeys<T> {
    pub fn new(clock: SharedClock) -> Self {
        AsyncRequestKeys {
            state: Mutex::default(),
            clock,
        }
    }
}

impl<T> Default for AsyncRequestKeys<T> {
    fn default() -> Self {
        Self::new(system_clock())
    }
}

fn validate_key(key: &str) -> Result<(), ApiError> {
    if key.chars().count() > REQUEST_KEY_MAX {
        return Err(ApiError::new(
            BizCode::RequestKeyTooLong,
            t("server.base.requestKeyLong", &[("max", REQUEST_KEY_MAX.into())]),
        ));
    }
    Ok(())
}

fn cached_answer<T: Clone>(state: &RequestKeysState<T>, clock: &dyn Clock, key: &str) -> Option<T> {
    state
        .done
        .get(key)
        .filter(|(expires, _)| *expires > clock.now_ms())
        .map(|(_, done)| done.clone())
}

fn record_answer<T: Clone>(state: &mut RequestKeysState<T>, clock: &dyn Clock, key: &str, done: &T) {
    state.order.retain(|k| k != key);
    state.order.push(key.to_string());
    state.done.insert(key.to_string(), (clock.now_ms() + REQUEST_KEY_TTL_MS, done.clone()));
    while state.order.len() > REQUEST_KEYS_KEPT {
        let old = state.order.remove(0);
        state.done.remove(&old);
    }
}

struct InflightGuard<'a, T> {
    state: &'a Mutex<RequestKeysState<T>>,
    key: String,
    notify: Arc<Notify>,
}

impl<T> Drop for InflightGuard<'_, T> {
    fn drop(&mut self) {
        let mut st = self.state.lock();
        if st.inflight.get(&self.key).is_some_and(|n| Arc::ptr_eq(n, &self.notify)) {
            st.inflight.remove(&self.key);
        }
        drop(st);
        self.notify.notify_waiters();
    }
}

impl<T: Clone + Send> AsyncRequestKeys<T> {
    pub fn once<'a>(
        &'a self,
        key: Option<&str>,
        work: impl Future<Output = Result<T, ApiError>> + Send + 'a,
    ) -> impl Future<Output = Result<T, ApiError>> + Send + 'a {
        let key = key.filter(|k| !k.is_empty()).map(str::to_owned);
        async move {
            let Some(key) = key else { return work.await };
            validate_key(&key)?;
            let guard = loop {
                let wait = {
                    let mut st = self.state.lock();
                    if let Some(done) = cached_answer(&st, &*self.clock, &key) {
                        return Ok(done);
                    }
                    if let Some(notify) = st.inflight.get(&key).cloned() {
                        Some(notify.notified_owned())
                    } else {
                        let notify = Arc::new(Notify::new());
                        st.inflight.insert(key.clone(), notify.clone());
                        drop(st);
                        break InflightGuard {
                            state: &self.state,
                            key: key.clone(),
                            notify,
                        };
                    }
                };
                if let Some(notified) = wait {
                    notified.await;
                }
            };
            let done = work.await?;
            {
                let mut st = self.state.lock();
                record_answer(&mut st, &*self.clock, &key, &done);
                if st.inflight.get(&key).is_some_and(|n| Arc::ptr_eq(n, &guard.notify)) {
                    st.inflight.remove(&key);
                }
            }
            drop(guard);
            Ok(done)
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use v_core::time::ManualClock;

    use super::*;

    #[tokio::test]
    async fn request_keys_expire_deterministically_with_manual_clock() {
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let keys = AsyncRequestKeys::<usize>::new(clock.clone());
        let calls = AtomicUsize::new(0);

        let first = keys.once(Some("k1"), async { Ok(calls.fetch_add(1, Ordering::SeqCst) + 1) }).await.unwrap();
        let cached = keys.once(Some("k1"), async { Ok(calls.fetch_add(1, Ordering::SeqCst) + 1) }).await.unwrap();
        assert_eq!(first, 1);
        assert_eq!(cached, 1);

        clock.advance(std::time::Duration::from_millis((REQUEST_KEY_TTL_MS + 1) as u64));
        let after_ttl = keys.once(Some("k1"), async { Ok(calls.fetch_add(1, Ordering::SeqCst) + 1) }).await.unwrap();
        assert_eq!(after_ttl, 2);
    }

    #[tokio::test]
    async fn request_keys_coalesce_identical_keys_without_blocking_distinct_keys() {
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let keys = Arc::new(AsyncRequestKeys::<usize>::new(clock));
        let gate = Arc::new(tokio::sync::Notify::new());
        let entered = Arc::new(tokio::sync::Notify::new());
        let calls = Arc::new(AtomicUsize::new(0));

        let k1_a = {
            let keys = keys.clone();
            let gate = gate.clone();
            let entered = entered.clone();
            let calls = calls.clone();
            tokio::spawn(async move {
                keys.once(Some("same"), async move {
                    let n = calls.fetch_add(1, Ordering::SeqCst) + 1;
                    entered.notify_one();
                    gate.notified().await;
                    Ok(n)
                })
                .await
            })
        };
        entered.notified().await;

        // Distinct key must complete immediately while "same" is still in flight.
        let distinct = keys.once(Some("other"), async { Ok(99) }).await.unwrap();
        assert_eq!(distinct, 99);

        // Duplicate of "same" coalesces onto the first call's result without re-running.
        let k1_b = {
            let keys = keys.clone();
            let calls = calls.clone();
            tokio::spawn(async move { keys.once(Some("same"), async move { Ok(calls.fetch_add(1, Ordering::SeqCst) + 100) }).await })
        };
        tokio::task::yield_now().await;
        gate.notify_waiters();

        assert_eq!(k1_a.await.unwrap().unwrap(), 1);
        assert_eq!(k1_b.await.unwrap().unwrap(), 1);
        assert_eq!(calls.load(Ordering::SeqCst), 1);
    }

    #[test]
    fn report_to_api_maps_error_classes() {
        let not_found = report_to_api(crate::service::DbError::not_found("missing row"));
        assert_eq!(not_found.biz_code, BizCode::NotFound);

        let invalid: Result<(), v_core::task::CronError> = Err(v_core::task::CronError::WrongFieldCount);
        let mapped = invalid.report_api().unwrap_err();
        assert_eq!(mapped.biz_code, BizCode::InvalidInput);
    }
}
