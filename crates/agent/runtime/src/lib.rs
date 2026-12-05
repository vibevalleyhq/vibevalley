//! VibeValley's L1 agent execution domain crate: profiles, memory,
//! machines, and session runtime.

pub mod store_types;

pub mod machine;
pub mod memory;
pub mod profile;
pub mod runtime;

pub(crate) fn now_ms() -> i64 {
    use vibevalley_kit::core::Clock as _;
    vibevalley_kit::core::time::SystemClock.now_ms()
}
