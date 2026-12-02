//! Clock and virtual-time-compatible instant facade (`vibevalley_kit::time`).
//!
//! Business crates should obtain wall-clock timestamps through [`Clock`] / [`now_ms`] and
//! async deadlines through [`Instant`] (re-exported from `tokio::time::Instant` so tests
//! running with `#[tokio::test(start_paused = true)]` advance deterministically).

pub use std::time::Duration;

pub use tokio::time::Instant;

pub use crate::core::time::{Clock, ManualClock, SharedClock, SystemClock, system_clock};

/// Returns the current wall-clock timestamp in Unix milliseconds via [`system_clock`].
pub fn now_ms() -> i64 {
    system_clock().now_ms()
}
