use std::any::{Any, TypeId};
use std::collections::HashMap;
use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;

use parking_lot::RwLock;
use tracing::Instrument as _;

use crate::task::TaskGroup;

type BoxEventFuture = Pin<Box<dyn Future<Output = ()> + Send>>;
type ErasedHandler = Arc<dyn Fn(&(dyn Any + Send + Sync)) -> BoxEventFuture + Send + Sync>;

struct ListenerEntry {
    name: &'static str,
    handler: ErasedHandler,
}

/// Strongly typed in-process domain event routed by [`TypeId`] (`laravel::events` counterpart).
pub trait Event: Clone + Send + Sync + 'static {
    const NAME: &'static str;
}

/// Cloneable in-process typed event bus supporting sync and async listeners without string routing.
#[derive(Clone, Default)]
pub struct EventBus {
    listeners: Arc<RwLock<HashMap<TypeId, Vec<ListenerEntry>>>>,
}

impl EventBus {
    pub fn new() -> Self {
        Self::default()
    }

    /// Registers an async listener invoked whenever `E` is dispatched.
    pub fn listen<E, F, Fut>(&self, listener_name: &'static str, f: F)
    where
        E: Event,
        F: Fn(E) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = ()> + Send + 'static,
    {
        let f = Arc::new(f);
        let erased: ErasedHandler = Arc::new(move |raw| {
            let ev = raw.downcast_ref::<E>().expect("EventBus TypeId matched E").clone();
            let cb = f.clone();
            Box::pin(async move { cb(ev).await })
        });
        self.listeners.write().entry(TypeId::of::<E>()).or_default().push(ListenerEntry {
            name: listener_name,
            handler: erased,
        });
    }

    /// Registers a synchronous listener invoked inline whenever `E` is dispatched.
    pub fn listen_sync<E, F>(&self, listener_name: &'static str, f: F)
    where
        E: Event,
        F: Fn(&E) + Send + Sync + 'static,
    {
        let erased: ErasedHandler = Arc::new(move |raw| {
            let ev = raw.downcast_ref::<E>().expect("EventBus TypeId matched E");
            f(ev);
            Box::pin(async {})
        });
        self.listeners.write().entry(TypeId::of::<E>()).or_default().push(ListenerEntry {
            name: listener_name,
            handler: erased,
        });
    }

    /// Number of listeners currently registered for event type `E`.
    pub fn listener_count<E: Event>(&self) -> usize {
        self.listeners.read().get(&TypeId::of::<E>()).map_or(0, Vec::len)
    }

    /// Awaits all listeners registered for `E` in registration order without holding the registry lock.
    pub async fn dispatch<E: Event>(&self, event: &E) {
        let entries: Vec<(ErasedHandler, &'static str)> = {
            let guard = self.listeners.read();
            let Some(list) = guard.get(&TypeId::of::<E>()) else {
                return;
            };
            list.iter().map(|e| (e.handler.clone(), e.name)).collect()
        };
        for (handler, listener_name) in entries {
            let span = tracing::debug_span!("kit.event", event = E::NAME, listener = listener_name);
            handler(event).instrument(span).await;
        }
    }

    /// Dispatches `event` asynchronously onto `task` so the caller returns immediately while shutdown still drains it.
    pub fn emit<E: Event>(&self, task: &TaskGroup, event: E) {
        if self.listener_count::<E>() == 0 {
            return;
        }
        let bus = self.clone();
        task.spawn_named(E::NAME, async move {
            bus.dispatch(&event).await;
        });
    }

    /// Awaits delivery of every event in `events` in slice order.
    pub async fn dispatch_all<E: Event>(&self, events: &[E]) {
        for event in events {
            self.dispatch(event).await;
        }
    }

    /// Emits every event in `events` onto `task` in iteration order.
    pub fn emit_all<E: Event>(&self, task: &TaskGroup, events: impl IntoIterator<Item = E>) {
        if self.listener_count::<E>() == 0 {
            return;
        }
        for event in events {
            self.emit(task, event);
        }
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use parking_lot::Mutex;

    use super::*;

    #[derive(Clone)]
    struct OrderPlaced(u64);
    impl Event for OrderPlaced {
        const NAME: &'static str = "order.placed";
    }

    #[derive(Clone)]
    struct UnrelatedEvent;
    impl Event for UnrelatedEvent {
        const NAME: &'static str = "unrelated";
    }

    #[tokio::test]
    async fn event_bus_routes_by_type_id_and_drains_emitted_tasks() {
        let bus = EventBus::new();
        let seen = Arc::new(Mutex::new(Vec::new()));

        let s1 = seen.clone();
        bus.listen_sync::<OrderPlaced, _>("audit", move |ev| {
            s1.lock().push(format!("sync:{}", ev.0));
        });

        let s2 = seen.clone();
        bus.listen::<OrderPlaced, _, _>("notify", move |ev| {
            let s2 = s2.clone();
            async move {
                s2.lock().push(format!("async:{}", ev.0));
            }
        });

        assert_eq!(bus.listener_count::<OrderPlaced>(), 2);
        assert_eq!(bus.listener_count::<UnrelatedEvent>(), 0);

        bus.dispatch(&OrderPlaced(7)).await;
        bus.dispatch(&UnrelatedEvent).await;
        assert_eq!(*seen.lock(), vec!["sync:7", "async:7"]);

        let tasks = TaskGroup::new();
        bus.emit(&tasks, OrderPlaced(42));
        assert!(tasks.shutdown(Duration::from_secs(2)).await);
        assert_eq!(*seen.lock(), vec!["sync:7", "async:7", "sync:42", "async:42"]);
    }
}
