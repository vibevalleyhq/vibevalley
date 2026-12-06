#![forbid(unsafe_code)]
//! Pure-sync bounded in-memory caches (`v-cache`).
//!
//! Zero async runtime, zero I/O, zero `v-core` dependencies. Provides:
//! - [`LruCache`] / [`ShardedLruCache`] / [`CacheStats`] / [`hash_str`]
//! - [`ByteWeightedLruCache`] / [`ByteCacheStats`] / [`digest_hash`] / [`digest_key`] / [`define_byte_cache!`]

pub mod byte_cache;
pub mod lru;

pub use byte_cache::{ByteCacheStats, ByteWeightedLruCache, digest_hash, digest_key};
pub use lru::{CacheStats, LruCache, ShardedLruCache, hash_str};
