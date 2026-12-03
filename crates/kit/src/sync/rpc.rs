//! Correlated request/response pending table backed by `oneshot` channels with RAII drop cleanup.

use std::collections::HashMap;
use std::future::Future;
use std::hash::Hash;
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::task::{Context, Poll};
use std::time::Duration;

use tokio::sync::oneshot;

use crate::sync::{CancellationToken, IntoCancelToken, Mutex};

/// Error returned when awaiting a [`PendingRpcGuard`] does not yield a response value.
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
pub enum RpcWaitError {
    #[error("pending rpc closed before response")]
    Closed,
    #[error("pending rpc timed out after {}ms", .0.as_millis())]
    Timeout(Duration),
    #[error("pending rpc cancelled")]
    Cancelled,
}

impl RpcWaitError {
    pub fn is_closed(self) -> bool {
        matches!(self, Self::Closed)
    }

    pub fn is_timeout(self) -> bool {
        matches!(self, Self::Timeout(_))
    }

    pub fn is_cancelled(self) -> bool {
        matches!(self, Self::Cancelled)
    }
}

struct PendingEntry<V> {
    token: u64,
    tx: oneshot::Sender<V>,
}

struct TableInner<K, V> {
    next_token: AtomicU64,
    entries: Mutex<HashMap<K, PendingEntry<V>>>,
}

/// Thread-safe correlated request/response table mapping request keys `K` to `oneshot` waiters of `V`.
///
/// Cloning shares the underlying table. Call [`PendingRpcTable::register`] before sending the
/// outbound request so early responses cannot race ahead of registration; the returned
/// [`PendingRpcGuard`] automatically removes the entry on drop if the caller times out,
/// cancels, or unwinds before resolution.
pub struct PendingRpcTable<K, V> {
    inner: Arc<TableInner<K, V>>,
}

impl<K, V> Clone for PendingRpcTable<K, V> {
    fn clone(&self) -> Self {
        Self {
            inner: Arc::clone(&self.inner),
        }
    }
}

impl<K, V> std::fmt::Debug for PendingRpcTable<K, V> {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("PendingRpcTable").field("len", &self.inner.entries.lock().len()).finish()
    }
}

impl<K: Eq + Hash + Clone, V: Send> Default for PendingRpcTable<K, V> {
    fn default() -> Self {
        Self::new()
    }
}

impl<K: Eq + Hash + Clone, V: Send> PendingRpcTable<K, V> {
    pub fn new() -> Self {
        Self {
            inner: Arc::new(TableInner {
                next_token: AtomicU64::new(1),
                entries: Mutex::new(HashMap::new()),
            }),
        }
    }

    pub fn with_capacity(capacity: usize) -> Self {
        Self {
            inner: Arc::new(TableInner {
                next_token: AtomicU64::new(1),
                entries: Mutex::new(HashMap::with_capacity(capacity)),
            }),
        }
    }

    /// Registers a pending request under `key` and returns an RAII [`PendingRpcGuard`] that
    /// removes `key` on drop unless resolved first.
    ///
    /// If `key` was already registered, the previous waiter is replaced and observes [`RpcWaitError::Closed`].
    pub fn register(&self, key: K) -> PendingRpcGuard<K, V> {
        let token = self.inner.next_token.fetch_add(1, Ordering::Relaxed);
        let (tx, rx) = oneshot::channel();
        let prev = self.inner.entries.lock().insert(key.clone(), PendingEntry { token, tx });
        drop(prev);
        PendingRpcGuard {
            inner: Arc::clone(&self.inner),
            key,
            token,
            rx: Some(rx),
            armed: true,
        }
    }

    /// Resolves the pending waiter for `key` with `value`.
    ///
    /// Returns `true` if a waiter was registered and received the value, `false` otherwise.
    pub fn resolve(&self, key: &K, value: V) -> bool {
        let entry = self.inner.entries.lock().remove(key);
        entry.is_some_and(|e| e.tx.send(value).is_ok())
    }

    /// Removes and drops the pending waiter for `key` without sending a value.
    pub fn remove(&self, key: &K) -> bool {
        self.inner.entries.lock().remove(key).is_some()
    }

    /// Drops all pending senders so every active waiter immediately observes [`RpcWaitError::Closed`].
    pub fn fail_all(&self) {
        let drained: Vec<_> = self.inner.entries.lock().drain().collect();
        drop(drained);
    }

    /// Alias for [`PendingRpcTable::fail_all`].
    pub fn clear(&self) {
        self.fail_all();
    }

    /// Resolves every pending entry using `make_value`, returning the count of waiters notified.
    pub fn resolve_all_with(&self, mut make_value: impl FnMut(&K) -> V) -> usize {
        let drained: Vec<_> = self.inner.entries.lock().drain().collect();
        let mut notified = 0;
        for (key, entry) in drained {
            if entry.tx.send(make_value(&key)).is_ok() {
                notified += 1;
            }
        }
        notified
    }

    pub fn len(&self) -> usize {
        self.inner.entries.lock().len()
    }

    pub fn is_empty(&self) -> bool {
        self.inner.entries.lock().is_empty()
    }
}

/// RAII handle returned by [`PendingRpcTable::register`].
///
/// Automatically removes its entry from the table on drop if the caller cancels, times out,
/// or drops the future before [`PendingRpcTable::resolve`] completes.
pub struct PendingRpcGuard<K: Eq + Hash + Clone, V: Send> {
    inner: Arc<TableInner<K, V>>,
    key: K,
    token: u64,
    rx: Option<oneshot::Receiver<V>>,
    armed: bool,
}

impl<K: Eq + Hash + Clone, V: Send> PendingRpcGuard<K, V> {
    pub fn key(&self) -> &K {
        &self.key
    }

    /// Awaits the response with optional cancellation and timeout.
    ///
    /// On cancellation or timeout, the guard drops and removes the key from the table.
    pub async fn wait(mut self, cancel: impl IntoCancelToken, timeout: Option<Duration>) -> Result<V, RpcWaitError> {
        let cancel = cancel.into_cancel_token();
        if cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Err(RpcWaitError::Cancelled);
        }

        let Some(rx) = self.rx.as_mut() else {
            self.armed = false;
            return Err(RpcWaitError::Closed);
        };

        let res = match (cancel.as_ref(), timeout) {
            (Some(tok), Some(dur)) => tokio::select! {
                biased;
                () = tok.cancelled() => return Err(RpcWaitError::Cancelled),
                out = tokio::time::timeout(dur, rx) => match out {
                    Ok(inner) => inner,
                    Err(_) => return Err(RpcWaitError::Timeout(dur)),
                },
            },
            (Some(tok), None) => tokio::select! {
                biased;
                () = tok.cancelled() => return Err(RpcWaitError::Cancelled),
                out = rx => out,
            },
            (None, Some(dur)) => match tokio::time::timeout(dur, rx).await {
                Ok(inner) => inner,
                Err(_) => return Err(RpcWaitError::Timeout(dur)),
            },
            (None, None) => rx.await,
        };

        self.armed = false;
        res.map_err(|_| RpcWaitError::Closed)
    }

    /// Consumes the guard and returns the underlying [`oneshot::Receiver`], disabling automatic
    /// drop-cleanup so the caller can manage the receiver manually.
    pub fn into_receiver(mut self) -> oneshot::Receiver<V> {
        self.armed = false;
        self.rx.take().expect("PendingRpcGuard receiver already taken")
    }
}

impl<K: Eq + Hash + Clone + Unpin, V: Send> Future for PendingRpcGuard<K, V> {
    type Output = Result<V, RpcWaitError>;

    fn poll(self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<Self::Output> {
        let this = self.get_mut();
        let Some(rx) = this.rx.as_mut() else {
            this.armed = false;
            return Poll::Ready(Err(RpcWaitError::Closed));
        };
        match Pin::new(rx).poll(cx) {
            Poll::Pending => Poll::Pending,
            Poll::Ready(Ok(val)) => {
                this.armed = false;
                Poll::Ready(Ok(val))
            }
            Poll::Ready(Err(_)) => {
                this.armed = false;
                Poll::Ready(Err(RpcWaitError::Closed))
            }
        }
    }
}

impl<K: Eq + Hash + Clone, V: Send> Drop for PendingRpcGuard<K, V> {
    fn drop(&mut self) {
        if !self.armed {
            return;
        }
        let mut entries = self.inner.entries.lock();
        if entries.get(&self.key).is_some_and(|e| e.token == self.token) {
            entries.remove(&self.key);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test(start_paused = true)]
    async fn register_resolve_and_await() {
        let table = PendingRpcTable::<String, u32>::with_capacity(4);
        assert!(table.is_empty());

        let guard = table.register("req-1".to_owned());
        assert_eq!(guard.key(), "req-1");
        assert_eq!(table.len(), 1);
        assert!(!table.is_empty());

        assert!(table.resolve(&"req-1".to_owned(), 42));
        assert!(table.is_empty());
        assert!(!table.resolve(&"req-1".to_owned(), 99));

        assert_eq!(guard.await, Ok(42));
    }

    #[tokio::test(start_paused = true)]
    async fn drop_timeout_and_cancel_auto_remove_entry() {
        let table = PendingRpcTable::<u64, String>::new();

        // Direct drop cleans up immediately.
        {
            let _guard = table.register(1);
            assert_eq!(table.len(), 1);
        }
        assert!(table.is_empty());

        // Timeout cleans up automatically.
        let guard = table.register(2);
        assert_eq!(table.len(), 1);
        let err = guard.wait((), Some(Duration::from_millis(15))).await.unwrap_err();
        assert!(err.is_timeout());
        assert!(table.is_empty());

        // Pre-cancelled token cleans up automatically.
        let cancel = CancellationToken::new();
        cancel.cancel();
        let guard = table.register(3);
        let err = guard.wait(&cancel, Some(Duration::from_secs(5))).await.unwrap_err();
        assert!(err.is_cancelled());
        assert!(table.is_empty());

        // Live cancellation cleans up automatically.
        let cancel = CancellationToken::new();
        let guard = table.register(4);
        let cancel_bg = cancel.clone();
        tokio::spawn(async move {
            tokio::time::sleep(Duration::from_millis(10)).await;
            cancel_bg.cancel();
        });
        let err = guard.wait(&cancel, None).await.unwrap_err();
        assert!(err.is_cancelled());
        assert!(table.is_empty());
    }

    #[tokio::test(start_paused = true)]
    async fn fail_all_and_duplicate_key_replacement() {
        let table = PendingRpcTable::<String, &'static str>::new();
        let g1 = table.register("a".into());
        let g2 = table.register("b".into());
        assert_eq!(table.len(), 2);

        table.fail_all();
        assert!(table.is_empty());
        assert_eq!(g1.wait((), None).await, Err(RpcWaitError::Closed));
        assert_eq!(g2.await, Err(RpcWaitError::Closed));

        // Duplicate key replaces old waiter without old guard drop removing new entry.
        let old = table.register("dup".into());
        let current = table.register("dup".into());
        assert_eq!(old.await, Err(RpcWaitError::Closed));
        assert_eq!(table.len(), 1);
        assert!(table.resolve(&"dup".into(), "fresh"));
        assert_eq!(current.await, Ok("fresh"));
    }

    #[tokio::test(start_paused = true)]
    async fn resolve_all_with_and_into_receiver() {
        let table = PendingRpcTable::<String, String>::new();
        let g1 = table.register("k1".into());
        let rx2 = table.register("k2".into()).into_receiver();
        assert_eq!(table.len(), 2);

        let count = table.resolve_all_with(|k| format!("disc:{k}"));
        assert_eq!(count, 2);
        assert!(table.is_empty());
        assert_eq!(g1.await, Ok("disc:k1".into()));
        assert_eq!(rx2.await, Ok("disc:k2".into()));
    }
}
