//! VibeValley's L1 work collaboration domain crate: workspace repositories,
//! scheduled crons, external IM connectors, and channels/threads/mentions.

pub mod store_types;

pub mod channel;
pub mod connector;
pub mod cron;
pub mod repo;

pub(crate) fn now_ms() -> i64 {
    use v_core::core::Clock as _;
    v_core::core::time::SystemClock.now_ms()
}

#[cfg(test)]
pub(crate) static LOCALE_TEST_LOCK: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());
