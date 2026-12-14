// Package cache provides pure-sync generic bounded in-memory caches:
//   - LRU[K, V]: O(1) bounded LRU cache
//   - ShardedLRU[K, V]: concurrent sharded O(1) LRU cache
//   - ByteWeightedLRU[K, V] / SyncByteWeightedLRU[K, V]: entry- and byte-budgeted O(1) LRU cache
//   - WeakCache[K, V]: GC-reclaimable weak-pointer cache using Go's weak.Pointer
package cache

import (
	"hash/maphash"
	"sync"
)

// CacheStats reports runtime hit, miss, and eviction counters.
type CacheStats struct {
	Entries   int    `json:"entries"`
	Capacity  int    `json:"capacity"`
	Hits      uint64 `json:"hits"`
	Misses    uint64 `json:"misses"`
	Evictions uint64 `json:"evictions"`
}

// HashStr computes a fast 64-bit FNV-1a hash matching v/cache::hash_str.
func HashStr(s string) uint64 {
	var h uint64 = 0xcbf29ce484222325
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 0x00000100000001b3
	}
	return h
}

type lruNode[K comparable, V any] struct {
	key         K
	value       V
	weightBytes int
	prev        *lruNode[K, V]
	next        *lruNode[K, V]
}

type lruList[K comparable, V any] struct {
	head *lruNode[K, V]
	tail *lruNode[K, V]
}

func (l *lruList[K, V]) reset() {
	l.head = nil
	l.tail = nil
}

func (l *lruList[K, V]) unlink(node *lruNode[K, V]) {
	if node.prev != nil {
		node.prev.next = node.next
	} else {
		l.head = node.next
	}
	if node.next != nil {
		node.next.prev = node.prev
	} else {
		l.tail = node.prev
	}
	node.prev = nil
	node.next = nil
}

func (l *lruList[K, V]) pushFront(node *lruNode[K, V]) {
	node.prev = nil
	node.next = l.head
	if l.head != nil {
		l.head.prev = node
	} else {
		l.tail = node
	}
	l.head = node
}

func (l *lruList[K, V]) moveToFront(node *lruNode[K, V]) {
	if l.head == node {
		return
	}
	l.unlink(node)
	l.pushFront(node)
}

// LRU is a bounded O(1) least-recently-used cache (not concurrency-safe; wrap in a mutex or use ShardedLRU).
type LRU[K comparable, V any] struct {
	lruList[K, V]
	capacity  int
	index     map[K]*lruNode[K, V]
	hits      uint64
	misses    uint64
	evictions uint64
}

// NewLRU creates a bounded LRU cache with capacity >= 1.
func NewLRU[K comparable, V any](capacity int) *LRU[K, V] {
	if capacity < 1 {
		capacity = 1
	}
	initCap := min(capacity, 256)
	return &LRU[K, V]{
		capacity: capacity,
		index:    make(map[K]*lruNode[K, V], initCap),
	}
}

// Len returns the number of entries currently in the cache.
func (c *LRU[K, V]) Len() int { return len(c.index) }

// IsEmpty reports whether the cache holds zero entries.
func (c *LRU[K, V]) IsEmpty() bool { return len(c.index) == 0 }

// Cap returns the configured maximum entry capacity.
func (c *LRU[K, V]) Cap() int { return c.capacity }

// Clear removes all entries and resets statistics.
func (c *LRU[K, V]) Clear() {
	clear(c.index)
	c.reset()
	c.hits = 0
	c.misses = 0
	c.evictions = 0
}

// Stats returns a snapshot of cache counters.
func (c *LRU[K, V]) Stats() CacheStats {
	return CacheStats{
		Entries:   len(c.index),
		Capacity:  c.capacity,
		Hits:      c.hits,
		Misses:    c.misses,
		Evictions: c.evictions,
	}
}

// Get looks up key, promoting it to most-recently-used on hit.
func (c *LRU[K, V]) Get(key K) (V, bool) {
	node, ok := c.index[key]
	if !ok {
		c.misses++
		var zero V
		return zero, false
	}
	c.hits++
	c.moveToFront(node)
	return node.value, true
}

// Peek looks up key without updating recency or hit/miss counters.
func (c *LRU[K, V]) Peek(key K) (V, bool) {
	node, ok := c.index[key]
	if !ok {
		var zero V
		return zero, false
	}
	return node.value, true
}

// Insert adds or updates key. Returns the previous value and true if key was already present.
func (c *LRU[K, V]) Insert(key K, value V) (V, bool) {
	if node, ok := c.index[key]; ok {
		old := node.value
		node.value = value
		c.moveToFront(node)
		return old, true
	}
	if len(c.index) >= c.capacity {
		c.evictLRU()
	}
	node := &lruNode[K, V]{key: key, value: value}
	c.index[key] = node
	c.pushFront(node)
	var zero V
	return zero, false
}

// Remove deletes key if present, returning its value and true.
func (c *LRU[K, V]) Remove(key K) (V, bool) {
	node, ok := c.index[key]
	if !ok {
		var zero V
		return zero, false
	}
	c.unlink(node)
	delete(c.index, key)
	return node.value, true
}

// Retain keeps only entries for which predicate returns true.
func (c *LRU[K, V]) Retain(predicate func(K, V) bool) {
	for node := c.head; node != nil; {
		next := node.next
		if !predicate(node.key, node.value) {
			c.unlink(node)
			delete(c.index, node.key)
		}
		node = next
	}
}

func (c *LRU[K, V]) evictLRU() {
	if c.tail == nil {
		return
	}
	victim := c.tail
	c.unlink(victim)
	delete(c.index, victim.key)
	c.evictions++
}

type lruShard[K comparable, V any] struct {
	mu  sync.Mutex
	lru *LRU[K, V]
}

// ShardedLRU is a concurrency-safe sharded bounded LRU cache.
type ShardedLRU[K comparable, V any] struct {
	seed   maphash.Seed
	shards []lruShard[K, V]
}

// NewShardedLRU creates a sharded LRU with total capacity >= 1 and shardCount >= 1.
func NewShardedLRU[K comparable, V any](capacity, shardCount int) *ShardedLRU[K, V] {
	if capacity < 1 {
		capacity = 1
	}
	if shardCount < 1 {
		shardCount = 1
	}
	if shardCount > capacity {
		shardCount = capacity
	}
	base := capacity / shardCount
	rem := capacity % shardCount
	shards := make([]lruShard[K, V], shardCount)
	for i := range shards {
		shardCap := base
		if i < rem {
			shardCap++
		}
		shards[i].lru = NewLRU[K, V](shardCap)
	}
	return &ShardedLRU[K, V]{
		seed:   maphash.MakeSeed(),
		shards: shards,
	}
}

func (s *ShardedLRU[K, V]) shardFor(key K) *lruShard[K, V] {
	h := maphash.Comparable(s.seed, key)
	return &s.shards[h%uint64(len(s.shards))]
}

// Get returns the cached value for key if present.
func (s *ShardedLRU[K, V]) Get(key K) (V, bool) {
	sh := s.shardFor(key)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.lru.Get(key)
}

// Peek returns the cached value without altering recency or counters.
func (s *ShardedLRU[K, V]) Peek(key K) (V, bool) {
	sh := s.shardFor(key)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.lru.Peek(key)
}

// Insert stores key->value, returning any replaced value and true.
func (s *ShardedLRU[K, V]) Insert(key K, value V) (V, bool) {
	sh := s.shardFor(key)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.lru.Insert(key, value)
}

// Remove deletes key, returning any removed value and true.
func (s *ShardedLRU[K, V]) Remove(key K) (V, bool) {
	sh := s.shardFor(key)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.lru.Remove(key)
}

// Clear empties all shards and resets counters.
func (s *ShardedLRU[K, V]) Clear() {
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.Lock()
		sh.lru.Clear()
		sh.mu.Unlock()
	}
}

// Stats aggregates counters across all shards.
func (s *ShardedLRU[K, V]) Stats() CacheStats {
	var total CacheStats
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.Lock()
		st := sh.lru.Stats()
		sh.mu.Unlock()
		total.Entries += st.Entries
		total.Capacity += st.Capacity
		total.Hits += st.Hits
		total.Misses += st.Misses
		total.Evictions += st.Evictions
	}
	return total
}
