package core

import (
	"context"
	"reflect"
	"sync"
)

// Event is a strongly typed in-process domain event routed by concrete Go type.
type Event interface {
	EventName() string
}

type eventListener struct {
	name    string
	handler func(ctx context.Context, ev any)
}

// EventBus routes strongly typed events by reflect.Type without string-keyed maps.
type EventBus struct {
	mu        sync.RWMutex
	listeners map[reflect.Type][]eventListener
}

// NewEventBus creates an empty typed EventBus.
func NewEventBus() *EventBus {
	return &EventBus{
		listeners: make(map[reflect.Type][]eventListener),
	}
}

func eventTypeOf[E Event]() reflect.Type {
	return reflect.TypeFor[E]()
}

// Listen registers a context-aware listener for event type E.
func Listen[E Event](bus *EventBus, listenerName string, fn func(ctx context.Context, ev E)) {
	if bus == nil || fn == nil {
		return
	}
	t := eventTypeOf[E]()
	entry := eventListener{
		name: listenerName,
		handler: func(ctx context.Context, raw any) {
			ev, ok := raw.(E)
			if ok {
				fn(ctx, ev)
			}
		},
	}
	bus.mu.Lock()
	bus.listeners[t] = append(bus.listeners[t], entry)
	bus.mu.Unlock()
}

// ListenSync registers a synchronous listener for event type E.
func ListenSync[E Event](bus *EventBus, listenerName string, fn func(ev E)) {
	Listen(bus, listenerName, func(_ context.Context, ev E) {
		fn(ev)
	})
}

// ListenerCount returns the number of listeners registered for event type E.
func ListenerCount[E Event](bus *EventBus) int {
	if bus == nil {
		return 0
	}
	bus.mu.RLock()
	defer bus.mu.RUnlock()
	return len(bus.listeners[eventTypeOf[E]()])
}

// Dispatch invokes all listeners registered for E in registration order without holding the bus lock.
func Dispatch[E Event](ctx context.Context, bus *EventBus, ev E) {
	if bus == nil {
		return
	}
	t := eventTypeOf[E]()
	bus.mu.RLock()
	list := bus.listeners[t]
	if len(list) == 0 {
		bus.mu.RUnlock()
		return
	}
	snapshot := make([]eventListener, len(list))
	copy(snapshot, list)
	bus.mu.RUnlock()

	for _, entry := range snapshot {
		entry.handler(ctx, ev)
	}
}

// Emit dispatches ev asynchronously onto tasks so the caller returns immediately
// while graceful shutdown still drains delivery.
func Emit[E Event](bus *EventBus, tasks *TaskGroup, ev E) {
	if bus == nil || tasks == nil || ListenerCount[E](bus) == 0 {
		return
	}
	tasks.Go("event:"+ev.EventName(), func(ctx context.Context) {
		Dispatch(ctx, bus, ev)
	})
}
