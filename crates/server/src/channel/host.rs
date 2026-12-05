//! Narrow persistence, transaction, and runtime host ports (`ChannelHost`, `ChannelWriteTx`)
//! decoupling [`crate::channel::Chat`] from `Context`, `SeaORM`, `Tx`, and `Storage`.

use std::collections::HashMap;
use std::future::Future;

use tokio::sync::Mutex as AsyncMutex;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, BizCode};

pub use crate::service::channel::{ChannelBoxFuture, ChannelHost, ChannelWriteTx, MessageLocation, MessageReceipt, PrimaryThreadLink, ReadReport};

/// Deferred post-commit side-effects fired only after [`ChannelWriteTx::commit`] succeeds.
#[derive(Default)]
pub(super) struct PostCommitHooks {
    hooks: Vec<Box<dyn FnOnce() + Send>>,
}

impl PostCommitHooks {
    pub(super) fn new() -> Self {
        Self::default()
    }

    pub(super) fn on_commit(&mut self, hook: impl FnOnce() + Send + 'static) {
        self.hooks.push(Box::new(hook));
    }

    pub(super) fn fire(self) {
        for hook in self.hooks {
            hook();
        }
    }
}

const REQUEST_KEY_MAX: usize = 64;
const REQUEST_KEYS_KEPT: usize = 500;
const REQUEST_KEY_TTL_MS: i64 = 5 * 60_000;

type Answered<T> = (Vec<String>, HashMap<String, (i64, T)>);

/// Async idempotency gate for `channel.thread.create` (`request_key`).
pub(super) struct AsyncRequestKeys<T> {
    seen: AsyncMutex<Answered<T>>,
}

impl<T> Default for AsyncRequestKeys<T> {
    fn default() -> Self {
        Self { seen: AsyncMutex::default() }
    }
}

impl<T: Clone + Send> AsyncRequestKeys<T> {
    pub(super) fn once<'a>(
        &'a self,
        key: Option<&str>,
        now_ms: impl Fn() -> i64 + Send + Sync + 'a,
        work: impl Future<Output = Result<T, ApiError>> + Send + 'a,
    ) -> impl Future<Output = Result<T, ApiError>> + Send + 'a {
        let key = key.filter(|k| !k.is_empty()).map(str::to_owned);
        async move {
            let Some(key) = key else { return work.await };
            if key.chars().count() > REQUEST_KEY_MAX {
                return Err(ApiError::new(
                    BizCode::RequestKeyTooLong,
                    t("server.base.requestKeyLong", &[("max", REQUEST_KEY_MAX.into())]),
                ));
            }
            let mut seen = self.seen.lock().await;
            let now = now_ms();
            if let Some(done) = seen.1.get(&key).filter(|(expires, _)| *expires > now).map(|(_, done)| done.clone()) {
                return Ok(done);
            }
            let done = work.await?;
            seen.0.retain(|k| k != &key);
            seen.0.push(key.clone());
            seen.1.insert(key, (now_ms() + REQUEST_KEY_TTL_MS, done.clone()));
            while seen.0.len() > REQUEST_KEYS_KEPT {
                let old = seen.0.remove(0);
                seen.1.remove(&old);
            }
            Ok(done)
        }
    }
}
