//! Deterministic test doubles and virtual-clock helpers (`laravel::testing` counterpart).

use std::future::Future;
use std::sync::Arc;

use crate::Kit;
pub use crate::core::time::ManualClock;
pub use crate::queue::outbox::MemoryOutbox;
pub use crate::storage::MemoryStorage;

/// Constructs a deterministic [`Kit`] backed by a frozen [`ManualClock`] initialized to `start_ms`.
pub fn fake_kit(start_ms: i64) -> (Kit, Arc<ManualClock>) {
    Kit::fake(start_ms)
}

/// Runs an entire async test body once on the process-shared Tokio runtime (`v_core::rt`).
///
/// Prefer one top-level `async_test(async { ... })` per `#[test]` instead of scattering multiple
/// `block_on(...)` calls throughout a synchronous test function.
pub fn async_test<F: Future>(future: F) -> F::Output {
    crate::rt::block_on(future)
}
