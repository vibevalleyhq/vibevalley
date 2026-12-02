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

/// Ergonomic duration constructors (`500.millis()`, `5.seconds()`, `2.minutes()`, `1.hours()`).
pub trait DurationExt {
    fn millis(self) -> Duration;
    fn seconds(self) -> Duration;
    fn minutes(self) -> Duration;
    fn hours(self) -> Duration;
}

impl DurationExt for u64 {
    fn millis(self) -> Duration {
        Duration::from_millis(self)
    }

    fn seconds(self) -> Duration {
        Duration::from_secs(self)
    }

    fn minutes(self) -> Duration {
        Duration::from_secs(self.saturating_mul(60))
    }

    fn hours(self) -> Duration {
        Duration::from_secs(self.saturating_mul(3_600))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn duration_ext_constructors() {
        assert_eq!(500.millis(), Duration::from_millis(500));
        assert_eq!(5.seconds(), Duration::from_secs(5));
        assert_eq!(2.minutes(), Duration::from_secs(120));
        assert_eq!(3.hours(), Duration::from_secs(10_800));
    }
}
