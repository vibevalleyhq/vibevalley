//! VibeValley's L1 work collaboration domain crate: workspace repositories,
//! scheduled crons, external IM connectors, and channels/threads/mentions.

pub mod store_types;

#[cfg(feature = "service")]
pub mod channel;
#[cfg(feature = "service")]
pub mod connector;
#[cfg(feature = "service")]
pub mod cron;
#[cfg(feature = "service")]
pub mod repo;

#[cfg(feature = "service")]
pub(crate) fn now_ms() -> i64 {
    use vibevalley_kit::core::Clock as _;
    vibevalley_kit::core::time::SystemClock.now_ms()
}

#[cfg(all(test, feature = "service"))]
pub(crate) static LOCALE_TEST_LOCK: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());
