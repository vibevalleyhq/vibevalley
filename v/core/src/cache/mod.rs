//! Bounded in-memory caches requiring explicit `NonZeroUsize` capacity.
//!
//! Pure-sync LRU & byte-weighted cache primitives live in [`v_cache`]; this module adds
//! clock-aware [`TtlCache`], async [`Cache`], and singleflight [`ReadThrough`].

#[cfg(feature = "rt")]
pub mod loader;
#[cfg(feature = "rt")]
pub mod store;
pub mod ttl;

#[cfg(feature = "rt")]
pub use loader::ReadThrough;
#[cfg(feature = "rt")]
pub use store::{Cache, CacheBuilder, IntoCapacity, builder, store};
pub use ttl::TtlCache;
pub use v_cache::{ByteCacheStats, ByteWeightedLruCache, CacheStats, LruCache, ShardedLruCache, digest_hash, digest_key, hash_str, lru};
