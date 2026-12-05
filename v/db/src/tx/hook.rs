//! Post-commit callback queue, typed domain event staging, and accumulated [`DirtyMask`]
//! that only fire after a transaction commits successfully, and drop silently on rollback or error.

use std::any::{Any, TypeId};

use v_core::core::DirtyMask;
use v_core::events::{Event, EventBus};
use v_core::task::TaskGroup;

type CommitCallback = Box<dyn FnOnce() + Send + 'static>;
type ErasedEvent = (TypeId, Box<dyn Any + Send + 'static>);

/// Ergonomic alias for [`PostCommitHooks`].
pub type TxHooks = PostCommitHooks;

/// Collects dirty bitmasks, typed domain events, and side-effect callbacks during a database write transaction.
///
/// Modeled after Laravel's `ShouldDispatchAfterCommit`: side effects (e.g. `outbox.wake()`,
/// cache invalidation, feed notifications, domain events) MUST NOT run while a transaction is
/// uncommitted or after rollback. Call [`Self::fire`] or [`Self::fire_with_events`] only
/// immediately after `tx.commit().await` succeeds; dropping [`PostCommitHooks`] without
/// firing discards all queued callbacks and staged events without executing them.
#[derive(Default)]
pub struct PostCommitHooks {
    dirty: DirtyMask,
    callbacks: Vec<CommitCallback>,
    events: Vec<ErasedEvent>,
}

impl std::fmt::Debug for PostCommitHooks {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("PostCommitHooks")
            .field("dirty", &self.dirty)
            .field("callbacks", &self.callbacks.len())
            .field("events", &self.events.len())
            .finish()
    }
}

impl PostCommitHooks {
    pub fn new() -> Self {
        Self::default()
    }

    /// Accumulates `mask` into the transaction's dirty set.
    pub fn mark_dirty(&mut self, mask: DirtyMask) {
        self.dirty |= mask;
    }

    /// Schedules `cb` to run in FIFO order ONLY after the surrounding transaction commits.
    pub fn on_commit<F>(&mut self, cb: F)
    where
        F: FnOnce() + Send + 'static,
    {
        self.callbacks.push(Box::new(cb));
    }

    /// Records a typed domain event to be returned via [`Self::fire_with_events`] or
    /// [`Self::take_events`] ONLY after the surrounding transaction commits.
    pub fn emit<Ev: Send + 'static>(&mut self, event: Ev) {
        self.events.push((TypeId::of::<Ev>(), Box::new(event)));
    }

    /// Records multiple typed domain events in exact iteration order for post-commit delivery.
    pub fn emit_all<Ev: Send + 'static>(&mut self, events: impl IntoIterator<Item = Ev>) {
        let tid = TypeId::of::<Ev>();
        for event in events {
            self.events.push((tid, Box::new(event)));
        }
    }

    /// Schedules `event` to be emitted onto `bus` (tracked by `task`) ONLY after commit succeeds
    /// (Laravel `ShouldDispatchAfterCommit` counterpart).
    pub fn dispatch_after_commit<Ev: Event>(&mut self, bus: EventBus, task: TaskGroup, event: Ev) {
        self.on_commit(move || {
            bus.emit(&task, event);
        });
    }

    /// Returns the accumulated [`DirtyMask`] recorded so far.
    pub fn dirty_mask(&self) -> DirtyMask {
        self.dirty
    }

    /// Number of registered post-commit callbacks.
    pub fn callback_count(&self) -> usize {
        self.callbacks.len()
    }

    /// Total number of staged typed events across all event types.
    pub fn event_count(&self) -> usize {
        self.events.len()
    }

    /// Number of staged typed events of type `Ev`.
    pub fn event_count_of<Ev: 'static>(&self) -> usize {
        let target = TypeId::of::<Ev>();
        self.events.iter().filter(|(tid, _)| *tid == target).count()
    }

    /// Returns `true` when no dirty bits, callbacks, or typed events have been recorded.
    pub fn is_empty(&self) -> bool {
        self.dirty.is_empty() && self.callbacks.is_empty() && self.events.is_empty()
    }

    /// Extracts all staged events of type `Ev` in exact emission order, leaving other event types intact.
    pub fn take_events<Ev: Send + 'static>(&mut self) -> Vec<Ev> {
        let target = TypeId::of::<Ev>();
        let mut matched = Vec::new();
        let mut remaining = Vec::with_capacity(self.events.len());
        for (tid, boxed) in self.events.drain(..) {
            if tid == target {
                if let Ok(ev) = boxed.downcast::<Ev>() {
                    matched.push(*ev);
                }
            } else {
                remaining.push((tid, boxed));
            }
        }
        self.events = remaining;
        matched
    }

    /// Executes all queued callbacks in registration order and returns the accumulated [`DirtyMask`].
    ///
    /// Call this ONLY after the database transaction has committed successfully.
    pub fn fire(self) -> DirtyMask {
        let dirty = self.dirty;
        for cb in self.callbacks {
            cb();
        }
        dirty
    }

    /// Executes all queued callbacks in registration order and returns both the accumulated
    /// [`DirtyMask`] and all staged events of type `Ev` in exact emission order.
    ///
    /// Call this ONLY after the database transaction has committed successfully.
    pub fn fire_with_events<Ev: Send + 'static>(mut self) -> (DirtyMask, Vec<Ev>) {
        let events = self.take_events::<Ev>();
        let dirty = self.fire();
        (dirty, events)
    }

    /// Explicitly discards all queued callbacks and staged events without running them (rollback/error path).
    pub fn discard(self) {
        drop(self);
    }
}
