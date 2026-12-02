//! Deterministic test doubles and virtual-clock helpers (`laravel::testing` counterpart).

use std::sync::Arc;

use crate::Kit;
pub use crate::core::time::ManualClock;
pub use crate::queue::outbox::MemoryOutbox;
#[cfg(any(feature = "storage-fs", feature = "storage-s3"))]
pub use crate::storage::MemoryStorage;

/// Constructs a deterministic [`Kit`] backed by a frozen [`ManualClock`] initialized to `start_ms`.
pub fn fake_kit(start_ms: i64) -> (Kit, Arc<ManualClock>) {
    Kit::fake(start_ms)
}
