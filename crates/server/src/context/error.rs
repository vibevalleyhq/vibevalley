//! Shared API refusal helpers (`LookIn`, `missing`, `refused`, `internal`) and
//! idempotent request keys (`AsyncRequestKeys`).

use std::collections::HashMap;
use std::future::Future;

use tokio::sync::Mutex as AsyncMutex;
pub use vibevalley_core::error::{ApiResultExt, LookIn, internal, internal_ctx, missing, refused, refused_t};
use vibevalley_i18n::t;
use vibevalley_kit::core::fault::Reportable;
use vibevalley_kit::time::{Clock, SharedClock, system_clock};
use vibevalley_protocol::{ApiError, BizCode};

/// Maps a [`Reportable`] error into an [`ApiError`], emitting a `tracing::warn!`
/// when [`Reportable::should_report`] indicates a server/operational fault.
pub fn report_to_api<E: Reportable>(err: E) -> ApiError {
    let class = err.error_class();
    if err.should_report() {
        tracing::warn!(error_class = ?class, error = %err, "reporting operational error");
    }
    let code = match class.http_status() {
        400 => BizCode::InvalidInput,
        401 => BizCode::Unauthorized,
        403 => BizCode::Forbidden,
        404 => BizCode::NotFound,
        409 => BizCode::Refused,
        429 | 503 => BizCode::ServiceUnavailable,
        _ => BizCode::InternalError,
    };
    ApiError::new(code, err.client_message().into_owned())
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
/// for five minutes; failures are not cached.
pub struct AsyncRequestKeys<T> {
    seen: AsyncMutex<Answered<T>>,
    clock: SharedClock,
}

/// The keys oldest first, and each key's expiry and cached answer.
type Answered<T> = (Vec<String>, HashMap<String, (i64, T)>);

impl<T> AsyncRequestKeys<T> {
    pub fn new(clock: SharedClock) -> Self {
        AsyncRequestKeys {
            seen: AsyncMutex::default(),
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

fn cached_answer<T: Clone>(seen: &Answered<T>, clock: &dyn Clock, key: &str) -> Option<T> {
    seen.1.get(key).filter(|(expires, _)| *expires > clock.now_ms()).map(|(_, done)| done.clone())
}

fn record_answer<T: Clone>(seen: &mut Answered<T>, clock: &dyn Clock, key: &str, done: &T) {
    seen.0.retain(|k| k != key);
    seen.0.push(key.to_string());
    seen.1.insert(key.to_string(), (clock.now_ms() + REQUEST_KEY_TTL_MS, done.clone()));
    while seen.0.len() > REQUEST_KEYS_KEPT {
        let old = seen.0.remove(0);
        seen.1.remove(&old);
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
            // Held while working: a duplicate waits for the first answer.
            let mut seen = self.seen.lock().await;
            if let Some(done) = cached_answer(&seen, &*self.clock, &key) {
                return Ok(done);
            }
            let done = work.await?;
            record_answer(&mut seen, &*self.clock, &key, &done);
            Ok(done)
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use vibevalley_kit::time::ManualClock;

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

    #[test]
    fn report_to_api_maps_error_classes() {
        let not_found = report_to_api(crate::service::DbError::not_found("missing row"));
        assert_eq!(not_found.biz_code, BizCode::NotFound);

        let invalid: Result<(), vibevalley_kit::task::CronError> = Err(vibevalley_kit::task::CronError::WrongFieldCount);
        let mapped = invalid.report_api().unwrap_err();
        assert_eq!(mapped.biz_code, BizCode::InvalidInput);
    }
}
