use super::{Event, EventBus};
use crate::task::TaskGroup;

/// Ordered buffer of typed domain events staged for post-commit delivery
/// (Laravel `ShouldDispatchAfterCommit` counterpart).
///
/// Dropping or calling [`Self::clear`] discards all staged events without dispatching them.
#[derive(Debug, Clone)]
pub struct CommitEvents<E> {
    events: Vec<E>,
}

impl<E> Default for CommitEvents<E> {
    fn default() -> Self {
        Self::new()
    }
}

impl<E> CommitEvents<E> {
    pub fn new() -> Self {
        Self { events: Vec::new() }
    }

    /// Stages `event` to be delivered after commit in FIFO emission order.
    pub fn push(&mut self, event: E) {
        self.events.push(event);
    }

    /// Stages all `events` in iteration order.
    pub fn extend(&mut self, events: impl IntoIterator<Item = E>) {
        self.events.extend(events);
    }

    pub fn len(&self) -> usize {
        self.events.len()
    }

    pub fn is_empty(&self) -> bool {
        self.events.is_empty()
    }

    /// Discards all staged events (rollback / retry path).
    pub fn clear(&mut self) {
        self.events.clear();
    }

    /// Drains and returns all staged events in exact emission order.
    pub fn take(&mut self) -> Vec<E> {
        std::mem::take(&mut self.events)
    }

    /// Consumes the buffer and returns all staged events in exact emission order.
    pub fn into_vec(self) -> Vec<E> {
        self.events
    }
}

impl<E: Event> CommitEvents<E> {
    /// Drains and awaits delivery of every staged event on `bus` in exact emission order.
    pub async fn dispatch_to(&mut self, bus: &EventBus) {
        let events = self.take();
        bus.dispatch_all(&events).await;
    }

    /// Drains and emits every staged event onto `task` via `bus` in exact emission order.
    pub fn emit_to(&mut self, bus: &EventBus, task: &TaskGroup) {
        let events = self.take();
        bus.emit_all(task, events);
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use parking_lot::Mutex;

    use super::*;

    #[derive(Clone, Debug, PartialEq, Eq)]
    struct ItemChanged(u32);

    impl Event for ItemChanged {
        const NAME: &'static str = "item.changed";
    }

    #[tokio::test]
    async fn commit_events_preserve_order_and_clear_on_rollback() {
        let mut staged = CommitEvents::new();
        staged.push(ItemChanged(1));
        staged.push(ItemChanged(2));
        assert_eq!(staged.len(), 2);

        // Simulated rollback clears staged events.
        staged.clear();
        assert!(staged.is_empty());

        staged.extend([ItemChanged(10), ItemChanged(20), ItemChanged(30)]);
        let bus = EventBus::new();
        let seen = Arc::new(Mutex::new(Vec::new()));
        let s = seen.clone();
        bus.listen_sync::<ItemChanged, _>("record", move |ev| {
            s.lock().push(ev.0);
        });

        staged.dispatch_to(&bus).await;
        assert!(staged.is_empty());
        assert_eq!(*seen.lock(), vec![10, 20, 30]);

        staged.push(ItemChanged(99));
        let tasks = TaskGroup::new();
        staged.emit_to(&bus, &tasks);
        assert!(tasks.shutdown(Duration::from_secs(1)).await);
        assert_eq!(*seen.lock(), vec![10, 20, 30, 99]);
    }
}
