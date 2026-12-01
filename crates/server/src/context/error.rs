//! Shared API refusal helpers (`LookIn`, `missing`, `refused`, `internal`) and
//! idempotent request keys (`AsyncRequestKeys`).

use std::collections::HashMap;
use std::future::Future;

use tokio::sync::Mutex as AsyncMutex;
pub use vibevalley_core::error::{ApiResultExt, LookIn, internal, internal_ctx, missing, refused, refused_t};
use vibevalley_i18n::t;
use vibevalley_protocol::{ApiError, BizCode};

const REQUEST_KEY_MAX: usize = 64;
const REQUEST_KEYS_KEPT: usize = 500;
const REQUEST_KEY_TTL_MS: i64 = 5 * 60_000;

/// Async idempotency gate: a retry with the same key receives the first answer
/// for five minutes; failures are not cached.
pub struct AsyncRequestKeys<T> {
    seen: AsyncMutex<Answered<T>>,
}

/// The keys oldest first, and each key's expiry and cached answer.
type Answered<T> = (Vec<String>, HashMap<String, (i64, T)>);

impl<T> Default for AsyncRequestKeys<T> {
    fn default() -> Self {
        AsyncRequestKeys { seen: AsyncMutex::default() }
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

fn cached_answer<T: Clone>(seen: &Answered<T>, key: &str) -> Option<T> {
    seen.1
        .get(key)
        .filter(|(expires, _)| *expires > vibevalley_kit::core::time::system_clock().now_ms())
        .map(|(_, done)| done.clone())
}

fn record_answer<T: Clone>(seen: &mut Answered<T>, key: &str, done: &T) {
    seen.0.retain(|k| k != key);
    seen.0.push(key.to_string());
    seen.1.insert(
        key.to_string(),
        (vibevalley_kit::core::time::system_clock().now_ms() + REQUEST_KEY_TTL_MS, done.clone()),
    );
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
            if let Some(done) = cached_answer(&seen, &key) {
                return Ok(done);
            }
            let done = work.await?;
            record_answer(&mut seen, &key, &done);
            Ok(done)
        }
    }
}
