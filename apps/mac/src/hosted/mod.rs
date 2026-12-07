//! Hosted views: nsh `AppView`s running the TSX bundle from `ui/`, one
//! engine per view. Rust pushes frames, the view posts actions back.

pub mod adapters;
pub mod applet;
pub mod bridge;
pub mod connection;
pub mod frames;
pub mod remote;
pub mod serving;

mod bundle;
mod debug;
mod hub;
mod late;
mod view;

#[cfg(test)]
mod tests;

#[cfg(test)]
pub use bridge::Outbox;
pub use bridge::{Action, EncodedFrame, Panel};
pub use debug::{DebugCacheEntry, LONG_TASK_US, SEVERE_STALL_MS, SLOW_FRAME_US, ShellDebugHandle};
#[cfg(test)]
pub use debug::{MAX_DEBUG_FRAMES, MAX_DEBUG_VIEW_COMMITS};
#[cfg(test)]
pub use hub::ClientsProvider;
pub use hub::{
    BridgeHub, Replier, ServerStartup, StartupFailure, StartupFailureKind, TypedRpcError, call_server_op, call_server_typed, server_home, watch_typed_slice,
};
pub use view::{HostedEvent, HostedView, ensure_ui_sets};

/// Awaits the next value on an optional watch feed; drops the feed and yields `None` when closed,
/// and parks forever once absent so it can participate safely in `tokio::select!`.
pub(crate) async fn next_watch<T: Clone>(rx: &mut Option<tokio::sync::watch::Receiver<T>>) -> Option<T> {
    let Some(feed) = rx.as_mut() else {
        return std::future::pending().await;
    };
    if feed.changed().await.is_ok() {
        return Some(feed.borrow_and_update().clone());
    }
    *rx = None;
    None
}

/// Awaits the next item on an optional broadcast feed with structured lag logging; drops the feed
/// when closed and parks forever once absent.
pub(crate) async fn next_broadcast<T: Clone + Send + 'static>(rx: &mut Option<tokio::sync::broadcast::Receiver<T>>, channel: &'static str) -> Option<T> {
    let Some(feed) = rx.as_mut() else {
        return std::future::pending().await;
    };
    match v_core::broadcast::Broadcaster::recv_logged(feed, channel).await {
        v_core::broadcast::RecvOutcome::Item(item) => Some(item),
        v_core::broadcast::RecvOutcome::Lagged(_) => None,
        v_core::broadcast::RecvOutcome::Closed => {
            *rx = None;
            None
        }
    }
}
