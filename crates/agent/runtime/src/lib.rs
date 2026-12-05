//! VibeValley's L1 agent execution domain crate: profiles, memory,
//! machines, and session runtime.

pub mod store_types;

pub mod machine;
pub mod memory;
pub mod profile;
pub mod runtime;

pub(crate) fn now_ms() -> i64 {
    use v_core::core::Clock as _;
    v_core::core::time::SystemClock.now_ms()
}
