//! Bounded in-memory caches requiring explicit `NonZeroUsize` capacity.

pub mod loader;
pub mod lru;
pub mod store;
pub mod ttl;

pub use loader::ReadThrough;
pub use lru::{CacheStats, LruCache, ShardedLruCache, hash_str};
pub use store::{Cache, CacheBuilder, IntoCapacity, builder, store};
pub use ttl::TtlCache;
