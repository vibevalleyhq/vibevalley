//! VibeValley's L1 agent execution domain crate: profiles, memory,
//! machines, and session runtime.

pub mod store_types;

#[cfg(feature = "service")]
pub mod machine;
#[cfg(feature = "service")]
pub mod memory;
#[cfg(feature = "service")]
pub mod profile;
#[cfg(feature = "service")]
pub mod runtime;

#[cfg(feature = "service")]
pub(crate) fn now_ms() -> i64 {
    use vibevalley_kit::core::Clock as _;
    vibevalley_kit::core::time::SystemClock.now_ms()
}
