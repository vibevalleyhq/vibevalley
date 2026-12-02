//! Canonical ergonomic imports for human authors and coding agents (`use vibevalley_kit::prelude::*;`).

pub use crate::Kit;
pub use crate::app::{
    Application, ApplicationBuilder, Lifecycle, ManagedService, ServiceProvider, ServiceState, ServiceStatus, ServiceSupervisor, ShutdownPhase, ShutdownReport,
};
pub use crate::broadcast::{
    BoundedSink, Broadcaster, LagGuard, RecvOutcome, SubscribeLoop, bridge_to_mpsc, run_subscribe_loop, subscribe, subscribe_loop, subscribe_loop_resync,
};
pub use crate::cache::Cache;
pub use crate::core::{Clock, DirtyMask, ErrorClass, RetryDecision, RetryError, RetryPolicy, Secret, SharedClock, sleep_cancelable};
#[cfg(feature = "db-sql")]
pub use crate::db::{EventTxBuilder, PostCommitHooks, TxBackend, TxBoxFuture, TxBuilder, TxHooks, retry_cas_locked, run_cas_with_hooks, run_with_hooks, tx};
pub use crate::events::{CommitEvents, Event, EventBus};
pub use crate::id;
pub use crate::queue::{Job, JobContext, KeyedLane, MemoryOutbox, OutboxDispatcher, OutboxStore, QueueWorker};
pub use crate::schedule::{CronExpr, Schedule, ScheduledHandle, Ticker, Zone};
#[cfg(any(feature = "storage-fs", feature = "storage-s3"))]
pub use crate::storage::StorageBackend;
pub use crate::sync::{CancellationToken, DropGuard, FlightGroup, KeyLock, Snapshot, WakeGate};
pub use crate::task::{TaskGroup, blocking, spawn, spawn_blocking, try_blocking};
pub use crate::time::{self, DurationExt};
#[cfg(feature = "net-web")]
pub use crate::web;
