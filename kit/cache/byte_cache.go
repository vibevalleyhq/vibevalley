package cache

import (
	"crypto/sha256"
	"encoding/binary"
	"math/bits"
	"sync"
)

// ByteCacheStats combines entry-count and byte-budget diagnostics for ByteWeightedLRU.
type ByteCacheStats struct {
	Entries           int    `json:"entries"`
	MaxEntries        int    `json:"maxEntries"`
	CurrentBytes      int    `json:"currentBytes"`
	MaxBytes          int    `json:"maxBytes"`
	PeakBytes         int    `json:"peakBytes"`
	Hits              uint64 `json:"hits"`
	Misses            uint64 `json:"misses"`
	Evictions         uint64 `json:"evictions"`
	RejectedOversized uint64 `json:"rejectedOversized"`
}

// AsCacheStats projects ByteCacheStats into a generic CacheStats summary.
func (s ByteCacheStats) AsCacheStats() CacheStats {
	return CacheStats{
		Entries:   s.Entries,
		Capacity:  s.MaxEntries,
		Hits:      s.Hits,
		Misses:    s.Misses,
		Evictions: s.Evictions,
	}
}

// DigestKey is a fixed-size (byte_len, sha256) fingerprint so large source texts
// never need to be copied into cache keys.
type DigestKey struct {
	Len    int
	Digest [32]byte
}

// MakeDigestKey computes a DigestKey from input.
func MakeDigestKey(input string) DigestKey {
	return DigestKey{
		Len:    len(input),
		Digest: sha256.Sum256([]byte(input)),
	}
}

// DigestHash derives a 64-bit bucket hash from a (len, sha256) fingerprint matching v/cache::digest_hash.
func DigestHash(length int, digest [32]byte) uint64 {
	head := binary.LittleEndian.Uint64(digest[:8])
	return head ^ bits.RotateLeft64(uint64(length), 19)
}

type byteNode[K comparable, V any] struct {
	key         K
	value       V
	weightBytes int
	prev        *byteNode[K, V]
	next        *byteNode[K, V]
}

// ByteWeightedLRU is an O(1) LRU cache bounded simultaneously by maxEntries and maxBytes.
// Entries heavier than maxBytes are rejected without evicting existing warm entries.
type ByteWeightedLRU[K comparable, V any] struct {
	maxEntries        int
	maxBytes          int
	index             map[K]*byteNode[K, V]
	head              *byteNode[K, V]
	tail              *byteNode[K, V]
	currentBytes      int
	peakBytes         int
	hits              uint64
	misses            uint64
	evictions         uint64
	rejectedOversized uint64
}

// NewByteWeightedLRU creates a byte-weighted LRU cache with maxEntries >= 1 and maxBytes >= 1.
func NewByteWeightedLRU[K comparable, V any](maxEntries, maxBytes int) *ByteWeightedLRU[K, V] {
	if maxEntries < 1 {
		maxEntries = 1
	}
	if maxBytes < 1 {
		maxBytes = 1
	}
	initCap := maxEntries
	if initCap > 256 {
		initCap = 256
	}
	return &ByteWeightedLRU[K, V]{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		index:      make(map[K]*byteNode[K, V], initCap),
	}
}

// Len returns the number of cached entries.
func (c *ByteWeightedLRU[K, V]) Len() int { return len(c.index) }

// IsEmpty reports whether the cache holds zero entries.
func (c *ByteWeightedLRU[K, V]) IsEmpty() bool { return len(c.index) == 0 }

// CurrentBytes returns the current sum of cached entry byte weights.
func (c *ByteWeightedLRU[K, V]) CurrentBytes() int { return c.currentBytes }

// MaxBytes returns the configured byte budget.
func (c *ByteWeightedLRU[K, V]) MaxBytes() int { return c.maxBytes }

// Clear removes all entries and resets all statistics.
func (c *ByteWeightedLRU[K, V]) Clear() {
	clear(c.index)
	c.head = nil
	c.tail = nil
	c.currentBytes = 0
	c.peakBytes = 0
	c.hits = 0
	c.misses = 0
	c.evictions = 0
	c.rejectedOversized = 0
}

// ByteStats returns detailed byte-budget statistics.
func (c *ByteWeightedLRU[K, V]) ByteStats() ByteCacheStats {
	return ByteCacheStats{
		Entries:           len(c.index),
		MaxEntries:        c.maxEntries,
		CurrentBytes:      c.currentBytes,
		MaxBytes:          c.maxBytes,
		PeakBytes:         c.peakBytes,
		Hits:              c.hits,
		Misses:            c.misses,
		Evictions:         c.evictions,
		RejectedOversized: c.rejectedOversized,
	}
}

// Stats returns the basic CacheStats projection.
func (c *ByteWeightedLRU[K, V]) Stats() CacheStats {
	return c.ByteStats().AsCacheStats()
}

// Get looks up key, promoting it to MRU on hit.
func (c *ByteWeightedLRU[K, V]) Get(key K) (V, bool) {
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

// Insert adds or updates (key, value) with byte weight weightBytes.
// Returns false if weightBytes > maxBytes, leaving warm entries untouched.
func (c *ByteWeightedLRU[K, V]) Insert(key K, value V, weightBytes int) bool {
	weight := weightBytes
	if weight < 1 {
		weight = 1
	}
	if weight > c.maxBytes {
		c.rejectedOversized++
		return false
	}

	if node, ok := c.index[key]; ok {
		c.moveToFront(node)
		oldWeight := node.weightBytes
		node.value = value
		node.weightBytes = weight
		c.currentBytes = c.currentBytes - oldWeight + weight
		c.evictUntil(c.maxBytes, c.maxEntries)
		if c.currentBytes > c.peakBytes {
			c.peakBytes = c.currentBytes
		}
		return true
	}

	byteRoom := c.maxBytes - weight
	entryRoom := c.maxEntries - 1
	c.evictUntil(byteRoom, entryRoom)

	node := &byteNode[K, V]{
		key:         key,
		value:       value,
		weightBytes: weight,
	}
	c.index[key] = node
	c.pushFront(node)
	c.currentBytes += weight
	if c.currentBytes > c.peakBytes {
		c.peakBytes = c.currentBytes
	}
	return true
}

// Remove deletes key if present, returning its value and true.
func (c *ByteWeightedLRU[K, V]) Remove(key K) (V, bool) {
	node, ok := c.index[key]
	if !ok {
		var zero V
		return zero, false
	}
	c.removeNode(node, false)
	return node.value, true
}

func (c *ByteWeightedLRU[K, V]) unlink(node *byteNode[K, V]) {
	if node.prev != nil {
		node.prev.next = node.next
	} else {
		c.head = node.next
	}
	if node.next != nil {
		node.next.prev = node.prev
	} else {
		c.tail = node.prev
	}
	node.prev = nil
	node.next = nil
}

func (c *ByteWeightedLRU[K, V]) pushFront(node *byteNode[K, V]) {
	node.prev = nil
	node.next = c.head
	if c.head != nil {
		c.head.prev = node
	} else {
		c.tail = node
	}
	c.head = node
}

func (c *ByteWeightedLRU[K, V]) moveToFront(node *byteNode[K, V]) {
	if c.head == node {
		return
	}
	c.unlink(node)
	c.pushFront(node)
}

func (c *ByteWeightedLRU[K, V]) removeNode(node *byteNode[K, V], countEviction bool) {
	c.unlink(node)
	delete(c.index, node.key)
	if node.weightBytes >= c.currentBytes {
		c.currentBytes = 0
	} else {
		c.currentBytes -= node.weightBytes
	}
	if countEviction {
		c.evictions++
	}
}

func (c *ByteWeightedLRU[K, V]) evictUntil(targetMaxBytes, targetMaxEntries int) {
	for (c.currentBytes > targetMaxBytes || len(c.index) > targetMaxEntries) && c.tail != nil {
		c.removeNode(c.tail, true)
	}
}

// SyncByteWeightedLRU is a mutex-guarded concurrent wrapper around ByteWeightedLRU.
type SyncByteWeightedLRU[K comparable, V any] struct {
	mu    sync.Mutex
	inner *ByteWeightedLRU[K, V]
}

// NewSyncByteWeightedLRU creates a concurrency-safe byte-weighted LRU cache.
func NewSyncByteWeightedLRU[K comparable, V any](maxEntries, maxBytes int) *SyncByteWeightedLRU[K, V] {
	return &SyncByteWeightedLRU[K, V]{
		inner: NewByteWeightedLRU[K, V](maxEntries, maxBytes),
	}
}

func (s *SyncByteWeightedLRU[K, V]) Get(key K) (V, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.Get(key)
}

func (s *SyncByteWeightedLRU[K, V]) Insert(key K, value V, weightBytes int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.Insert(key, value, weightBytes)
}

func (s *SyncByteWeightedLRU[K, V]) Remove(key K) (V, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.Remove(key)
}

func (s *SyncByteWeightedLRU[K, V]) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inner.Clear()
}

func (s *SyncByteWeightedLRU[K, V]) ByteStats() ByteCacheStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.ByteStats()
}

func (s *SyncByteWeightedLRU[K, V]) Stats() CacheStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.Stats()
}
