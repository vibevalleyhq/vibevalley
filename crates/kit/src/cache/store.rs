use std::borrow::Borrow;
use std::convert::Infallible;
use std::future::Future;
use std::hash::Hash;
use std::num::NonZeroUsize;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Duration;

use parking_lot::Mutex;

use crate::cache::lru::{CacheStats, LruCache};
use crate::core::time::{SharedClock, system_clock};
use crate::sync::KeyLock;

#[derive(Debug, Clone)]
struct StoredEntry<V> {
    value: V,
    expires_at_ms: Option<i64>,
}

struct CacheInner<K, V> {
    entries: Mutex<LruCache<K, StoredEntry<V>>>,
    locks: KeyLock<K>,
    clock: SharedClock,
    default_ttl: Option<Duration>,
    generation: AtomicU64,
}

/// Converts a capacity (`NonZeroUsize` or `usize`, floored at `1`) into [`NonZeroUsize`].
pub trait IntoCapacity {
    fn into_capacity(self) -> NonZeroUsize;
}

impl IntoCapacity for NonZeroUsize {
    fn into_capacity(self) -> NonZeroUsize {
        self
    }
}

impl IntoCapacity for usize {
    fn into_capacity(self) -> NonZeroUsize {
        NonZeroUsize::new(self.max(1)).expect("non-zero capacity")
    }
}

/// Fluent builder constructing a bounded [`Cache`] (`laravel::cache` counterpart).
pub struct CacheBuilder {
    capacity: NonZeroUsize,
    ttl: Option<Duration>,
    clock: SharedClock,
}

/// Starts configuring a bounded [`Cache`] with explicit capacity.
pub fn builder(capacity: impl IntoCapacity) -> CacheBuilder {
    CacheBuilder {
        capacity: capacity.into_capacity(),
        ttl: None,
        clock: system_clock(),
    }
}

/// Constructs a bounded [`Cache`] with `capacity` and `ttl` backed by the system clock.
pub fn store<K: Eq + Hash, V>(capacity: impl IntoCapacity, ttl: Duration) -> Cache<K, V> {
    builder(capacity).ttl(ttl).build()
}

impl CacheBuilder {
    pub fn ttl(mut self, ttl: Duration) -> Self {
        self.ttl = Some(ttl);
        self
    }

    pub fn clock(mut self, clock: SharedClock) -> Self {
        self.clock = clock;
        self
    }

    pub fn build<K: Eq + Hash, V>(self) -> Cache<K, V> {
        Cache {
            inner: Arc::new(CacheInner {
                entries: Mutex::new(LruCache::new(self.capacity)),
                locks: KeyLock::new(),
                clock: self.clock,
                default_ttl: self.ttl,
                generation: AtomicU64::new(0),
            }),
        }
    }
}

/// Thread-safe bounded LRU + optional TTL cache with stampede-safe per-key `.remember(...)`.
///
/// Uses [`KeyLock`] and an atomic invalidation generation counter so caller error types `E`
/// remain per-call rather than baked into the cache type signature.
pub struct Cache<K, V> {
    inner: Arc<CacheInner<K, V>>,
}

impl<K, V> Clone for Cache<K, V> {
    fn clone(&self) -> Self {
        Self {
            inner: Arc::clone(&self.inner),
        }
    }
}

impl<K: Eq + Hash, V> Cache<K, V> {
    /// Constructs a bounded thread-safe LRU [`Cache`] with no default TTL.
    pub fn new(capacity: impl IntoCapacity) -> Self {
        builder(capacity).build()
    }

    /// Constructs a bounded thread-safe LRU [`Cache`] with a default `ttl` backed by the system clock.
    pub fn with_ttl(capacity: impl IntoCapacity, ttl: Duration) -> Self {
        store(capacity, ttl)
    }

    fn deadline(&self, ttl: Option<Duration>) -> Option<i64> {
        ttl.map(|dur| {
            let ttl_ms = i64::try_from(dur.as_millis()).unwrap_or(i64::MAX);
            self.inner.clock.now_ms().saturating_add(ttl_ms)
        })
    }

    /// Reads a cloned value if present and not expired on the injected [`SharedClock`].
    pub fn get<Q>(&self, key: &Q) -> Option<V>
    where
        K: Borrow<Q>,
        Q: Hash + Eq + ?Sized,
        V: Clone,
    {
        let now = self.inner.clock.now_ms();
        let mut entries = self.inner.entries.lock();
        let expired = entries.peek(key).is_some_and(|e| e.expires_at_ms.is_some_and(|exp| exp <= now));
        if expired {
            let _ = entries.remove(key);
            return None;
        }
        entries.get(key).map(|e| e.value.clone())
    }

    /// Inserts or overwrites `key` using the cache's configured default TTL (if any).
    pub fn put(&self, key: K, value: V) {
        let expires_at_ms = self.deadline(self.inner.default_ttl);
        let mut entries = self.inner.entries.lock();
        self.inner.generation.fetch_add(1, Ordering::AcqRel);
        let _ = entries.insert(key, StoredEntry { value, expires_at_ms });
    }

    /// Inserts or overwrites `key` with an explicit per-entry `ttl`.
    pub fn put_with_ttl(&self, key: K, value: V, ttl: Duration) {
        let expires_at_ms = self.deadline(Some(ttl));
        let mut entries = self.inner.entries.lock();
        self.inner.generation.fetch_add(1, Ordering::AcqRel);
        let _ = entries.insert(key, StoredEntry { value, expires_at_ms });
    }

    /// Removes `key` from the cache and advances the invalidation generation.
    pub fn forget<Q>(&self, key: &Q) -> Option<V>
    where
        K: Borrow<Q>,
        Q: Hash + Eq + ?Sized,
    {
        let mut entries = self.inner.entries.lock();
        self.inner.generation.fetch_add(1, Ordering::AcqRel);
        entries.remove(key).map(|e| e.value)
    }

    /// Clears all cached entries and advances the invalidation generation.
    pub fn flush(&self) {
        let mut entries = self.inner.entries.lock();
        self.inner.generation.fetch_add(1, Ordering::AcqRel);
        entries.clear();
    }

    pub fn len(&self) -> usize {
        self.inner.entries.lock().len()
    }

    pub fn is_empty(&self) -> bool {
        self.inner.entries.lock().is_empty()
    }

    pub fn stats(&self) -> CacheStats {
        self.inner.entries.lock().stats()
    }

    /// Returns the cached value for `key`, or computes and caches it under per-key mutual exclusion.
    ///
    /// Concurrent misses for the same key serialize on [`KeyLock`] so `loader` runs once on hit,
    /// while errors of any type `E` propagate without caching or requiring `E: Clone`.
    pub async fn remember<F, Fut, E>(&self, key: K, loader: F) -> Result<V, E>
    where
        K: Clone,
        V: Clone,
        F: FnOnce() -> Fut,
        Fut: Future<Output = Result<V, E>>,
    {
        if let Some(hit) = self.get(&key) {
            return Ok(hit);
        }

        let _guard = self.inner.locks.lock(key.clone()).await;
        if let Some(hit) = self.get(&key) {
            return Ok(hit);
        }

        let start_gen = self.inner.generation.load(Ordering::Acquire);
        let loaded = loader().await?;

        let expires_at_ms = self.deadline(self.inner.default_ttl);
        let mut entries = self.inner.entries.lock();
        if self.inner.generation.load(Ordering::Acquire) == start_gen {
            entries.insert(
                key,
                StoredEntry {
                    value: loaded.clone(),
                    expires_at_ms,
                },
            );
        }
        Ok(loaded)
    }

    /// Infallible counterpart to [`Self::remember`].
    pub async fn remember_infallible<F, Fut>(&self, key: K, loader: F) -> V
    where
        K: Clone,
        V: Clone,
        F: FnOnce() -> Fut,
        Fut: Future<Output = V>,
    {
        match self.remember(key, || async { Ok::<V, Infallible>(loader().await) }).await {
            Ok(val) => val,
            Err(never) => match never {},
        }
    }

    /// Synchronous counterpart to [`Self::remember`]: returns the cached value for `key` if present
    /// and unexpired, or invokes `f` and caches the `Ok` value under the configured default TTL.
    pub fn remember_sync<E>(&self, key: K, f: impl FnOnce() -> Result<V, E>) -> Result<V, E>
    where
        V: Clone,
    {
        if let Some(hit) = self.get(&key) {
            return Ok(hit);
        }
        let start_gen = self.inner.generation.load(Ordering::Acquire);
        let loaded = f()?;
        let expires_at_ms = self.deadline(self.inner.default_ttl);
        let mut entries = self.inner.entries.lock();
        if self.inner.generation.load(Ordering::Acquire) == start_gen {
            let _ = entries.insert(
                key,
                StoredEntry {
                    value: loaded.clone(),
                    expires_at_ms,
                },
            );
        }
        Ok(loaded)
    }

    /// Infallible synchronous counterpart to [`Self::remember_sync`].
    pub fn remember_sync_infallible(&self, key: K, f: impl FnOnce() -> V) -> V
    where
        V: Clone,
    {
        match self.remember_sync(key, || Ok::<V, Infallible>(f())) {
            Ok(val) => val,
            Err(never) => match never {},
        }
    }

    /// Atomically reads, inserts, updates, or removes the entry for `key` under the internal lock.
    ///
    /// Passes `&mut Option<V>` (`None` if absent or expired, `Some(val)` if present and live) to `f`.
    /// When `f` leaves `Some(val)`, it is stored with the cache's configured default TTL; when `None`,
    /// the key remains absent.
    pub fn upsert_with<R>(&self, key: K, f: impl FnOnce(&mut Option<V>) -> R) -> R {
        let now = self.inner.clock.now_ms();
        let expires_at_ms = self.deadline(self.inner.default_ttl);
        let mut entries = self.inner.entries.lock();
        let existed = entries.peek(&key).is_some();
        let existing = entries.remove(&key).and_then(|entry| {
            if entry.expires_at_ms.is_some_and(|exp| exp <= now) {
                None
            } else {
                Some(entry.value)
            }
        });
        let mut slot = existing;
        let out = f(&mut slot);
        if let Some(value) = slot {
            self.inner.generation.fetch_add(1, Ordering::AcqRel);
            let _ = entries.insert(key, StoredEntry { value, expires_at_ms });
        } else if existed {
            self.inner.generation.fetch_add(1, Ordering::AcqRel);
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use tokio::sync::Notify;

    use super::*;
    use crate::core::time::ManualClock;

    #[tokio::test(start_paused = true)]
    async fn cache_remember_coalesces_misses_supports_distinct_error_types_and_expires_on_manual_clock() {
        let clock = Arc::new(ManualClock::new(5_000));
        let cache: Cache<String, usize> = builder(NonZeroUsize::new(8).unwrap()).ttl(Duration::from_secs(30)).clock(clock.clone()).build();
        let loads = Arc::new(AtomicUsize::new(0));

        // Error type 1 (`&'static str`) does not pollute Cache<K, V> and is not cached.
        let err = cache.remember("k1".to_owned(), || async { Err::<usize, &'static str>("boom") }).await;
        assert_eq!(err, Err("boom"));
        assert_eq!(cache.get("k1"), None);

        // Concurrent misses coalesce behind KeyLock; Error type 2 (`u32`) works on same cache.
        let c1 = cache.clone();
        let c2 = cache.clone();
        let l1 = Arc::clone(&loads);
        let l2 = Arc::clone(&loads);
        let (r1, r2) = tokio::join!(
            c1.remember("k1".to_owned(), || async move {
                tokio::time::sleep(Duration::from_secs(2)).await;
                Ok::<usize, u32>(l1.fetch_add(1, Ordering::SeqCst) + 10)
            }),
            c2.remember("k1".to_owned(), || async move { Ok::<usize, String>(l2.fetch_add(1, Ordering::SeqCst) + 99) }),
        );
        assert_eq!(r1, Ok(10));
        assert_eq!(r2, Ok(10));
        assert_eq!(loads.load(Ordering::SeqCst), 1);

        // TTL expiry via ManualClock triggers reload.
        clock.advance(Duration::from_secs(29));
        assert_eq!(cache.get("k1"), Some(10));
        clock.advance(Duration::from_secs(1));
        assert_eq!(cache.get("k1"), None);

        let v = cache.remember_infallible("k1".to_owned(), || async { 42usize }).await;
        assert_eq!(v, 42);
        assert_eq!(cache.forget("k1"), Some(42));
        assert_eq!(cache.get("k1"), None);
    }

    #[tokio::test(start_paused = true)]
    async fn cache_flush_during_inflight_remember_prevents_stale_population() {
        let cache = store::<String, &'static str>(NonZeroUsize::new(4).unwrap(), Duration::from_secs(60));
        let entered = Arc::new(Notify::new());
        let release = Arc::new(Notify::new());

        let c_bg = cache.clone();
        let entered_tx = Arc::clone(&entered);
        let release_rx = Arc::clone(&release);
        let task = tokio::spawn(async move {
            c_bg.remember_infallible("stale".to_owned(), || async move {
                entered_tx.notify_one();
                release_rx.notified().await;
                "old"
            })
            .await
        });

        entered.notified().await;
        cache.flush();
        release.notify_one();
        assert_eq!(task.await.unwrap(), "old");
        assert_eq!(cache.get("stale"), None, "flushed generation must block stale writeback");

        cache.put("fresh".to_owned(), "ok");
        assert_eq!(cache.get("fresh"), Some("ok"));
    }

    #[test]
    fn cache_new_remember_sync_and_upsert_with_work_without_caller_mutex() {
        let cache: Cache<String, u32> = Cache::new(4usize);
        let mut calls = 0usize;
        let v1 = cache
            .remember_sync("a".to_owned(), || {
                calls += 1;
                Ok::<u32, &'static str>(10)
            })
            .unwrap();
        let v2 = cache
            .remember_sync("a".to_owned(), || {
                calls += 1;
                Ok::<u32, &'static str>(99)
            })
            .unwrap();
        assert_eq!((v1, v2, calls), (10, 10, 1));

        let err = cache.remember_sync("bad".to_owned(), || Err::<u32, _>("nope"));
        assert_eq!(err, Err("nope"));
        assert_eq!(cache.get("bad"), None);

        let seq1 = cache.upsert_with("seq".to_owned(), |slot| {
            let next = slot.unwrap_or(0) + 1;
            *slot = Some(next);
            next
        });
        let seq2 = cache.upsert_with("seq".to_owned(), |slot| {
            let next = slot.unwrap_or(0) + 1;
            *slot = Some(next);
            next
        });
        assert_eq!((seq1, seq2), (1, 2));
        assert_eq!(cache.get("seq"), Some(2));

        // Clearing slot removes entry.
        cache.upsert_with("seq".to_owned(), |slot| {
            *slot = None;
        });
        assert_eq!(cache.get("seq"), None);
    }
}
