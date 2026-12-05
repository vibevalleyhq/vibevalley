//! `v-core`: domain-agnostic application kernel and system primitives.
//!
//! Zero workspace business dependencies, zero ORM entities, zero mutable process globals:
//! - [`prelude`]: canonical single-line imports (`use v_core::prelude::*;`).
//! - [`app`]: `Application::configure`, `ServiceProvider`, and phased shutdown [`app::Lifecycle`].
//! - [`auth`]: stateless [`auth::Gate`], [`auth::Policy`], [`auth::Decision`], and [`auth::AuthDenied`].
//! - [`events`]: in-process `TypeId`-routed domain [`events::Event`] and [`events::EventBus`].
//! - [`broadcast`]: explicit-capacity [`broadcast::Broadcaster`], `BoundedSink`, `LagGuard`, and `DirtyMask`.
//! - [`queue`]: typed [`queue::Job`] + [`queue::QueueWorker`], `KeyedLane`, `BatchCoalescer`, and `MemoryOutbox`.
//! - [`schedule`]: fluent [`schedule::Schedule`] builder (`.every` / `.cron_in_zone`), `CronExpr`, `CronScheduler`, and `Ticker`.
//! - [`id`]: monotonic lexicographically time-sortable UUID v7 IDs and random UUID v4 tokens.
//! - [`cache`]: explicit-capacity `Cache`, `LruCache`, `ShardedLruCache`, `TtlCache`, and `ReadThrough`.
//! - [`fs`]: async filesystem facade with atomic-by-default `write`, `write_json`, and `RootedPath`.
//! - [`git`]: bounded Git subprocess, diff, status, and worktree primitives.
//! - [`process`]: bounded subprocess `command(prog)` runner enforcing `.kill_on_drop(true)`.
//! - [`storage`]: `StorageBackend` (Local/Memory), path/CAS guards, `StagingArea`, and `OrphanSweeper`.
//! - [`testing`]: deterministic `ManualClock`, `MemoryOutbox`, and `Kit::fake`.
//! - [`rt`], [`core`], [`sync`], [`task`], [`trace`]: low-level Tokio runtime, clock/secret/retry, `loom` locks, `TaskGroup`, and tracing.

pub mod app;
pub mod audio;
pub mod auth;
pub mod broadcast;
pub mod cache;
pub mod core;
pub mod crypt;
pub mod events;
pub mod fs;
pub mod geom;
pub mod git;
pub mod id;
pub mod prelude;
pub mod process;
pub mod queue;
pub mod rt;
pub mod schedule;
pub mod storage;
pub mod sync;
pub mod task;
pub mod testing;
pub mod time;
pub mod trace;

use std::sync::Arc;
use std::time::Duration;

use crate::app::Lifecycle;
use crate::core::time::{ManualClock, SharedClock, system_clock};
use crate::events::EventBus;
use crate::schedule::Schedule;
use crate::task::TaskGroup;

/// Composite application kernel handle carrying clock, structured task tree, typed event bus, and phased lifecycle.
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

    pub async fn close(&self, grace: Duration) -> bool {
        self.lifecycle.shutdown_all(&self.task, grace, grace).await
    }
}
