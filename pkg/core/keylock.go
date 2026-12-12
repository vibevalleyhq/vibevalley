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
