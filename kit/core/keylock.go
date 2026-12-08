package core

import (
	"context"
	"sync"
	"sync/atomic"
)

type keyLockEntry struct {
	ch   chan struct{}
	refs int
}

// KeyLock provides leak-free per-key mutual exclusion with context cancellation support.
// Idle keys are automatically reclaimed when the last holder/waiter releases.
type KeyLock[K comparable] struct {
	mu    sync.Mutex
	slots map[K]*keyLockEntry
}

// NewKeyLock creates an empty KeyLock.
func NewKeyLock[K comparable]() *KeyLock[K] {
	return &KeyLock[K]{
		slots: make(map[K]*keyLockEntry),
	}
}

// Len returns the number of keys currently tracked (active holders or waiters).
func (l *KeyLock[K]) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.slots)
}

// IsEmpty reports whether no keys are currently active.
func (l *KeyLock[K]) IsEmpty() bool {
	return l.Len() == 0
}

// Lock acquires exclusive ownership for key, respecting ctx cancellation.
// The returned unlock function must be called exactly once (idempotent if called multiple times).
func (l *KeyLock[K]) Lock(ctx context.Context, key K) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	l.mu.Lock()
	entry, ok := l.slots[key]
	if !ok {
		entry = &keyLockEntry{ch: make(chan struct{}, 1)}
		l.slots[key] = entry
	}
	entry.refs++
	l.mu.Unlock()

	select {
	case entry.ch <- struct{}{}:
		var released atomic.Bool
		return func() {
			if !released.CompareAndSwap(false, true) {
				return
			}
			<-entry.ch
			l.releaseRef(key, entry)
		}, nil
	case <-ctx.Done():
		l.releaseRef(key, entry)
		return nil, ctx.Err()
	}
}

func (l *KeyLock[K]) releaseRef(key K, entry *keyLockEntry) {
	l.mu.Lock()
	entry.refs--
	if entry.refs == 0 && l.slots[key] == entry {
		delete(l.slots, key)
	}
	l.mu.Unlock()
}

// DirtyMask is a lock-free atomic 64-bit dirty bitmask for slice projection coalescing.
type DirtyMask struct {
	bits atomic.Uint64
}

// Mark sets all bits in mask and returns the previous bitmask.
func (m *DirtyMask) Mark(mask uint64) uint64 {
	return m.bits.Or(mask)
}

// Take atomically reads and clears all pending bits.
func (m *DirtyMask) Take() uint64 {
	return m.bits.Swap(0)
}

// Load returns the current pending bits without clearing.
func (m *DirtyMask) Load() uint64 {
	return m.bits.Load()
}

type sfCall[V any] struct {
	done chan struct{}
	val  V
	err  error
}

// SingleFlight suppresses duplicate concurrent executions for the same key.
type SingleFlight[K comparable, V any] struct {
	mu    sync.Mutex
	calls map[K]*sfCall[V]
}

// NewSingleFlight creates a SingleFlight group.
func NewSingleFlight[K comparable, V any]() *SingleFlight[K, V] {
	return &SingleFlight[K, V]{
		calls: make(map[K]*sfCall[V]),
	}
}

// Do executes fn once for concurrent callers sharing key, returning (val, err, shared).
func (g *SingleFlight[K, V]) Do(key K, fn func() (V, error)) (V, error, bool) {
	g.mu.Lock()
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		<-c.done
		return c.val, c.err, true
	}
	c := &sfCall[V]{done: make(chan struct{})}
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		close(c.done)
	}()

	c.val, c.err = fn()
	return c.val, c.err, false
}
