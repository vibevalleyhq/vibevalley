package core

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// PanicHandler is invoked whenever a goroutine managed by TaskGroup recovers from a panic.
type PanicHandler func(taskName string, recovered any, stack []byte)

// TaskGroup manages structured goroutines with cooperative context cancellation,
// panic recovery, periodic tickers, wake signals, and graceful drain on shutdown.
type TaskGroup struct {
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	active     atomic.Int64
	closed     atomic.Bool
	mu         sync.Mutex
	onPanic    PanicHandler
	wakeSeq    atomic.Uint64
	wakeMu     sync.Mutex
	wakeSubs   map[chan uint64]struct{}
}

// NewTaskGroup creates a TaskGroup rooted at parent (or context.Background() if nil).
func NewTaskGroup(parent context.Context) *TaskGroup {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &TaskGroup{
		ctx:      ctx,
		cancel:   cancel,
		wakeSubs: make(map[chan uint64]struct{}),
	}
}

// Context returns the root context of the TaskGroup.
func (g *TaskGroup) Context() context.Context {
	return g.ctx
}

// ChildContext returns a cancellable child context linked to the TaskGroup root.
func (g *TaskGroup) ChildContext() (context.Context, context.CancelFunc) {
	return context.WithCancel(g.ctx)
}

// IsCancelled reports whether shutdown cancellation has been requested.
func (g *TaskGroup) IsCancelled() bool {
	return g.ctx.Err() != nil
}

// TaskCount returns the number of currently active managed goroutines.
func (g *TaskGroup) TaskCount() int64 {
	return g.active.Load()
}

// SetPanicHandler registers a custom callback for recovered task panics.
func (g *TaskGroup) SetPanicHandler(h PanicHandler) {
	g.mu.Lock()
	g.onPanic = h
	g.mu.Unlock()
}

// Go spawns a tracked, panic-safe goroutine receiving the group's root context.
// Returns false if the group has already entered Shutdown.
func (g *TaskGroup) Go(name string, fn func(ctx context.Context)) bool {
	if g.closed.Load() {
		return false
	}
	g.wg.Add(1)
	g.active.Add(1)
	go func() { //ward:allow bare-go
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				g.mu.Lock()
				handler := g.onPanic
				g.mu.Unlock()
				if handler != nil {
					handler(name, r, stack)
				} else {
					slog.Error("kit.core task panic recovered",
						slog.String("task", name),
						slog.String("panic", fmt.Sprint(r)),
						slog.String("stack", string(stack)),
					)
				}
			}
			g.active.Add(-1)
			g.wg.Done()
		}()
		fn(g.ctx)
	}()
	return true
}

// Ticker is a handle to a periodic task spawned via TaskGroup.Every or EveryImmediate.
type Ticker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Cancel signals the ticker to stop without waiting for an in-flight tick.
func (t *Ticker) Cancel() {
	if t != nil && t.cancel != nil {
		t.cancel()
	}
}

// Stop cancels the ticker and waits for its goroutine to exit.
func (t *Ticker) Stop() {
	if t == nil {
		return
	}
	if t.cancel != nil {
		t.cancel()
	}
	if t.done != nil {
		<-t.done
	}
}

// Every spawns a periodic task waiting interval before the first tick.
// Returning false from tick stops the ticker.
func (g *TaskGroup) Every(name string, interval time.Duration, tick func(ctx context.Context) bool) *Ticker {
	return g.spawnTicker(name, interval, false, tick)
}

// EveryImmediate spawns a periodic task that fires immediately and then every interval.
// Returning false from tick stops the ticker.
func (g *TaskGroup) EveryImmediate(name string, interval time.Duration, tick func(ctx context.Context) bool) *Ticker {
	return g.spawnTicker(name, interval, true, tick)
}

func (g *TaskGroup) spawnTicker(name string, interval time.Duration, immediate bool, tick func(ctx context.Context) bool) *Ticker {
	if interval <= 0 {
		interval = time.Millisecond
	}
	tCtx, cancel := context.WithCancel(g.ctx)
	done := make(chan struct{})
	started := g.Go(name, func(_ context.Context) {
		defer close(done)
		if immediate {
			if tCtx.Err() != nil || !tick(tCtx) {
				return
			}
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-tCtx.Done():
				return
			case <-ticker.C:
				if tCtx.Err() != nil || !tick(tCtx) {
					return
				}
			}
		}
	})
	if !started {
		cancel()
		close(done)
	}
	return &Ticker{cancel: cancel, done: done}
}

// NotifyWake advances the monotonic wake counter and notifies all wake subscribers non-blockingly.
func (g *TaskGroup) NotifyWake() uint64 {
	seq := g.wakeSeq.Add(1)
	g.wakeMu.Lock()
	for ch := range g.wakeSubs {
		select {
		case ch <- seq:
		default:
			// Drop stale unread value and send latest seq.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- seq:
			default:
			}
		}
	}
	g.wakeMu.Unlock()
	return seq
}

// WakeCount returns the current monotonic wake sequence number.
func (g *TaskGroup) WakeCount() uint64 {
	return g.wakeSeq.Load()
}

// SubscribeWake returns a buffered channel receiving wake sequences and an unsubscribe function.
func (g *TaskGroup) SubscribeWake() (<-chan uint64, func()) {
	ch := make(chan uint64, 1)
	g.wakeMu.Lock()
	g.wakeSubs[ch] = struct{}{}
	g.wakeMu.Unlock()
	return ch, func() {
		g.wakeMu.Lock()
		delete(g.wakeSubs, ch)
		g.wakeMu.Unlock()
	}
}

// Shutdown cancels the root context, rejects new tasks, and waits up to grace for all tracked
// tasks to exit. Returns true if all tasks drained within grace.
func (g *TaskGroup) Shutdown(grace time.Duration) bool {
	g.closed.Store(true)
	g.cancel()

	done := make(chan struct{})
	go func() { //ward:allow bare-go
		g.wg.Wait()
		close(done)
	}()

	if grace <= 0 {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		slog.Warn("kit.core taskgroup shutdown timed out",
			slog.Int64("remaining", g.active.Load()),
			slog.Int64("timeout_ms", grace.Milliseconds()),
		)
		return false
	}
}
