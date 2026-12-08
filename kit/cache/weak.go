package cache

import (
	"runtime"
	"sync"
	"weak"
)

// WeakCache maps keys to GC-reclaimable pointers using Go's standard weak.Pointer[V].
// Values are automatically unlinked from the map when garbage-collected.
type WeakCache[K comparable, V any] struct {
	mu      sync.Mutex
	entries map[K]weak.Pointer[V]
}

// NewWeakCache creates an empty WeakCache.
func NewWeakCache[K comparable, V any]() *WeakCache[K, V] {
	return &WeakCache[K, V]{
		entries: make(map[K]weak.Pointer[V]),
	}
}

// Get retrieves a strong pointer to the cached value if still alive.
func (c *WeakCache[K, V]) Get(key K) (*V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	wp, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	v := wp.Value()
	if v == nil {
		delete(c.entries, key)
		return nil, false
	}
	return v, true
}

// Put stores a weak reference to val and registers a cleanup to prune the key on GC.
func (c *WeakCache[K, V]) Put(key K, val *V) {
	if val == nil {
		return
	}
	wp := weak.Make(val)
	c.mu.Lock()
	c.entries[key] = wp
	c.mu.Unlock()

	runtime.AddCleanup(val, func(k K) {
		c.mu.Lock()
		if cur, ok := c.entries[k]; ok && cur == wp {
			delete(c.entries, k)
		}
		c.mu.Unlock()
	}, key)
}

// Remove deletes key from the cache.
func (c *WeakCache[K, V]) Remove(key K) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

// Len returns the number of entries currently indexed (some may be pending cleanup).
func (c *WeakCache[K, V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
