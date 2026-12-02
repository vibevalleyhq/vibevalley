//! Fine-grained concurrency primitives, lock-free snapshots, non-poisoning sync locks,
//! Tokio async sync re-exports, and `loom` verification shims.

pub mod gate;
pub mod key_lock;
pub mod loom;
pub mod rpc;
pub mod singleflight;
pub mod snapshot;

#[cfg(feature = "loom")]
pub use gate::TeardownGate;
pub use gate::{AsyncTeardownGate, WakeGate};
pub use key_lock::{KeyLock, KeyLockGuard};
pub use parking_lot::{Mutex, MutexGuard, RwLock, RwLockReadGuard, RwLockWriteGuard};
pub use rpc::{PendingRpcGuard, PendingRpcTable, RpcWaitError};
pub use singleflight::FlightGroup;
pub use snapshot::{Snapshot, SnapshotGuard};
pub use tokio::sync::{Mutex as AsyncMutex, Notify, OwnedSemaphorePermit, RwLock as AsyncRwLock, Semaphore, broadcast, mpsc, oneshot, watch};
pub use tokio_util::sync::{CancellationToken, DropGuard};

/// Accepts a [`CancellationToken`], `&CancellationToken`, `Option<CancellationToken>`,
/// `Option<&CancellationToken>`, or `()` (no cancellation) in builder and helper methods.
pub trait IntoCancelToken {
    fn into_cancel_token(self) -> Option<CancellationToken>;
}

impl IntoCancelToken for CancellationToken {
    fn into_cancel_token(self) -> Option<CancellationToken> {
        Some(self)
    }
}

impl IntoCancelToken for &CancellationToken {
    fn into_cancel_token(self) -> Option<CancellationToken> {
        Some(self.clone())
    }
}

impl IntoCancelToken for Option<CancellationToken> {
    fn into_cancel_token(self) -> Option<CancellationToken> {
        self
    }
}

impl IntoCancelToken for Option<&CancellationToken> {
    fn into_cancel_token(self) -> Option<CancellationToken> {
        self.cloned()
    }
}

impl IntoCancelToken for () {
    fn into_cancel_token(self) -> Option<CancellationToken> {
        None
    }
}
