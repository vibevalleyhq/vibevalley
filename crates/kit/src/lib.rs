//! Ring 0 batteries-included application kernel and primitives for VibeValley (`vibevalley-kit`).
//!
//! Organized along a Laravel-inspired primitive hierarchy with zero workspace dependencies,
//! zero ORM entities, and zero mutable process globals:
//! - [`prelude`]: canonical single-line imports (`use vibevalley_kit::prelude::*;`).
//! - [`app`]: `Application::configure`, `ServiceProvider`, and phased shutdown [`app::Lifecycle`].
//! - [`auth`]: stateless [`auth::Gate`], [`auth::Policy`], [`auth::Decision`], and [`auth::AuthDenied`].
//! - [`events`]: in-process `TypeId`-routed domain [`events::Event`] and [`events::EventBus`].
//! - [`broadcast`]: explicit-capacity [`broadcast::Broadcaster`], `BoundedSink`, `LagGuard`, and `DirtyMask`.
//! - [`queue`]: typed [`queue::Job`] + [`queue::QueueWorker`], `KeyedLane`, `BatchCoalescer`, and transactional `outbox`.
//! - [`schedule`]: fluent [`schedule::Schedule`] builder (`.every` / `.cron_in_zone`), `CronExpr`, `CronScheduler`, and `Ticker`.
//! - [`db`] (opt-in `db-sql` / `postgres`): SQLite/PostgreSQL pool builders, `QuerySpec` / `CursorPage` / `SqlQueryBuilder`, `PostCommitHooks`, fluent `tx` / `TxContext`, `SeqAllocator`, `SchemaVerifier`, and `QueryMetrics`.
//! - [`id`]: monotonic lexicographically time-sortable UUID v7 IDs (`new_v7`, `new_v7_prefixed`, `v7_timestamp_ms`) and random UUID v4 tokens (`new_v4_token`).
//! - [`cache`]: explicit-capacity `Cache`, `LruCache`, `ShardedLruCache`, `TtlCache`, and `ReadThrough`.
//! - [`fs`]: async filesystem facade with atomic-by-default `write`, `write_json`, and `WriteFile`.
//! - [`process`]: bounded subprocess `command(prog)` runner enforcing `.kill_on_drop(true)`.
//! - [`http`]: UTF-8-safe `SseDecoder` and (with `net-client`) pooled `Client`, bounded body readers, and SSE streams.
//! - [`storage`] (opt-in `storage-fs` / `storage-s3`): `StorageBackend` (Local/Memory/S3), path/CAS guards, `StagingArea`, and `OrphanSweeper`.
//! - [`net`] (opt-in `net-client` / `net-gateway`): SSRF-guarded HTTP client and gateway RPC/SSE/bridge/remote primitives.
//! - [`testing`]: deterministic `ManualClock`, `MemoryOutbox`, and `Kit::fake`.
//! - [`rt`], [`core`], [`sync`], [`task`], [`trace`]: low-level Tokio runtime, clock/secret/retry, `loom` locks, `TaskGroup` / `map_bounded`, and tracing.

pub mod app;
pub mod auth;
pub mod broadcast;
pub mod cache;
pub mod core;
pub mod crypt;
#[cfg(feature = "db-sql")]
pub mod db;
pub mod events;
pub mod fs;
pub mod http;
pub mod id;
pub mod net;
pub mod prelude;
pub mod process;
pub mod queue;
pub mod rt;
pub mod schedule;
#[cfg(any(feature = "storage-fs", feature = "storage-s3"))]
pub mod storage;
#[cfg(any(feature = "net-client", feature = "net-gateway", feature = "net-web", feature = "net-ws"))]
pub mod stream;
pub mod sync;
pub mod task;
pub mod testing;
pub mod time;
pub mod trace;
#[cfg(feature = "net-web")]
pub mod web;
#[cfg(feature = "net-ws")]
pub mod ws;

use std::sync::Arc;
use std::time::Duration;

use crate::app::Lifecycle;
use crate::core::time::{ManualClock, SharedClock, system_clock};
use crate::events::EventBus;
use crate::schedule::Schedule;
use crate::task::TaskGroup;

/// Composite Ring 0 kernel handle carrying clock, structured task tree, typed event bus, and phased lifecycle.
#[derive(Clone)]
pub struct Kit {
    pub clock: SharedClock,
    pub task: TaskGroup,
    pub events: EventBus,
    pub lifecycle: Lifecycle,
}

impl Default for Kit {
    fn default() -> Self {
        Self::new()
    }
}

impl Kit {
    pub fn new() -> Self {
        Self::with_clock(system_clock())
    }

    pub fn with_clock(clock: SharedClock) -> Self {
        Self::from_parts(clock, TaskGroup::new())
    }

    pub fn from_parts(clock: SharedClock, task: TaskGroup) -> Self {
        Self {
            clock,
            task,
            events: EventBus::new(),
            lifecycle: Lifecycle::new(),
        }
    }

    /// Creates a deterministic test [`Kit`] backed by a [`ManualClock`] starting at `start_ms`.
    pub fn fake(start_ms: i64) -> (Self, Arc<ManualClock>) {
        let clock = Arc::new(ManualClock::new(start_ms));
        (Self::with_clock(clock.clone()), clock)
    }

    /// Returns a fluent [`Schedule`] builder bound to this [`Kit`]'s clock and task tree.
    pub fn schedule(&self) -> Schedule {
        Schedule::new(self.clone())
    }

    pub async fn close_async(&self, grace: Duration) -> bool {
        self.lifecycle.shutdown_all(&self.task, grace, grace).await
    }
}
