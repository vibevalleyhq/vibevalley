//! Process-wide tracing initialization, span propagation helpers, and RPC invocation observer.

pub mod observer;
pub mod span;

use std::path::PathBuf;

pub use observer::*;
pub use span::*;
pub use vibevalley_kit::trace::{LogInitError, LogProfile, LogTarget};

/// Builds the server logging profile rooted at `<home>/logs/server.log`.
pub fn profile(home: PathBuf, verbose: bool) -> LogProfile {
    LogProfile::server(home, verbose)
}

/// Initializes the unified global `tracing_subscriber` writing redacted logs to stderr
/// and `<home>/logs/server.log` with live size/day rotation.
pub fn init(home: PathBuf, verbose: bool) -> Result<(), LogInitError> {
    vibevalley_kit::trace::init(profile(home, verbose))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn server_log_uses_unified_kit_profile_and_default_filter() {
        let p = profile(PathBuf::from("/tmp/vv-home"), false);
        assert_eq!(p.target, LogTarget::Server);
        assert_eq!(p.log_path(), PathBuf::from("/tmp/vv-home/logs/server.log"));
        assert_eq!(p.default_filter(), vibevalley_kit::trace::DEFAULT_LOG_FILTER);
    }
}
