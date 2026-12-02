//! Canonical ergonomic imports for human authors and coding agents (`use vibevalley_kit::prelude::*;`).

pub use crate::Kit;
pub use crate::app::{
    Application, ApplicationBuilder, FnService, Lifecycle, ManagedService, ServiceProvider, ServiceState, ServiceStatus, ServiceSupervisor, ShutdownPhase,
    ShutdownReport, service,
};
pub use crate::auth::{AllOf, AnyOf, AuthDenied, Decision, Gate, Policy};
pub use crate::broadcast::{BoundedSink, BroadcastReceiver, Broadcaster, LagGuard, RecvOutcome, ReplayHub, SubscribeLoop, bridge_to_mpsc, subscribe};
pub use crate::cache::Cache;
pub use crate::core::{Clock, DirtyMask, ErrorClass, IntoBearer, OptionStrExt, RetryDecision, RetryError, RetryPolicy, Secret, SharedClock, sleep_cancelable};
#[cfg(feature = "db-sql")]
pub use crate::db::{EventTxBuilder, PostCommitHooks, TxBackend, TxBuilder, TxContext, TxHooks, tx};
pub use crate::events::{CommitEvents, Event, EventBus};
pub use crate::id;
pub use crate::queue::{Job, JobContext, KeyedLane, MemoryOutbox, OutboxDispatcher, OutboxStore, QueueWorker};
pub use crate::schedule::{CronExpr, Schedule, ScheduledHandle, Ticker, Zone};
#[cfg(any(feature = "storage-fs", feature = "storage-s3"))]
pub use crate::storage::StorageBackend;
pub use crate::sync::{
    CancellationToken, DropGuard, FlightGroup, IntoCancelToken, KeyLock, PendingRpcGuard, PendingRpcTable, RpcWaitError, Snapshot, WakeGate,
};
pub use crate::task::{TaskGroup, blocking, spawn, spawn_blocking, try_blocking};
pub use crate::time::{self, DurationExt};
#[cfg(feature = "net-web")]
pub use crate::web::{self, BoxFuture, Middleware, Next, Pipeline};
