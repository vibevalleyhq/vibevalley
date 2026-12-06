//! Bounded in-memory caches requiring explicit `NonZeroUsize` capacity.

#[cfg(feature = "rt")]
pub mod loader;
pub mod lru;
#[cfg(feature = "rt")]
pub mod store;
pub mod ttl;

#[cfg(feature = "rt")]
pub use loader::ReadThrough;
pub use lru::{CacheStats, LruCache, ShardedLruCache, hash_str};
#[cfg(feature = "rt")]
pub use store::{Cache, CacheBuilder, IntoCapacity, builder, store};
pub use ttl::TtlCache;
