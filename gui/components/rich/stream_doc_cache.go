package rich

import (
	"container/list"
	"sync"
)

const defaultStreamDocCacheSize = 256

type streamDocCacheEntry struct {
	key    string
	engine *StreamDocEngine
}

// StreamDocEngineCache is a thread-safe bounded LRU cache of *StreamDocEngine
// instances keyed by message/event identity so completed turns parse once and
// streaming turns parse only the appended O(delta) tail.
type StreamDocEngineCache struct {
	mu      sync.Mutex
	maxSize int
	ll      *list.List
	entries map[string]*list.Element
}

// NewStreamDocEngineCache allocates a bounded LRU cache of StreamDocEngine instances.
func NewStreamDocEngineCache(maxSize int) *StreamDocEngineCache {
	if maxSize <= 0 {
		maxSize = defaultStreamDocCacheSize
	}
	return &StreamDocEngineCache{
		maxSize: maxSize,
		ll:      list.New(),
		entries: make(map[string]*list.Element, min(maxSize, 64)),
	}
}

// Get returns the cached *StreamDocEngine for key, creating one if absent and
// evicting the least-recently-used entry when capacity is exceeded.
func (c *StreamDocEngineCache) Get(key string, mentions, allowGenUI bool) *StreamDocEngine {
	if key == "" {
		return NewStreamDocEngine(mentions, allowGenUI)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		c.ll.MoveToFront(elem)
		eng := elem.Value.(*streamDocCacheEntry).engine
		eng.Configure(mentions, allowGenUI)
		return eng
	}
	eng := NewStreamDocEngine(mentions, allowGenUI)
	elem := c.ll.PushFront(&streamDocCacheEntry{key: key, engine: eng})
	c.entries[key] = elem
	for c.ll.Len() > c.maxSize {
		oldest := c.ll.Back()
		if oldest == nil {
			break
		}
		c.ll.Remove(oldest)
		delete(c.entries, oldest.Value.(*streamDocCacheEntry).key)
	}
	return eng
}

// Len returns the current number of cached engines.
func (c *StreamDocEngineCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

// Clear drops all cached engines.
func (c *StreamDocEngineCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	clear(c.entries)
}

var defaultStreamDocCache = NewStreamDocEngineCache(defaultStreamDocCacheSize)

// CachedStreamEngine returns a cached *StreamDocEngine from the default bounded LRU cache.
func CachedStreamEngine(key string, mentions, allowGenUI bool) *StreamDocEngine {
	return defaultStreamDocCache.Get(key, mentions, allowGenUI)
}
