package note

import (
	"bytes"
	"sort"
	"sync"

	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/kit/crdt"
)

const (
	// DefaultCollabCacheCapacity is the default number of hot CollabDoc rooms kept resident in LRU.
	DefaultCollabCacheCapacity = 12
	// DefaultFlushAfterEdits is the default dirty edit count before a room becomes due for flush.
	DefaultFlushAfterEdits uint64 = 32
	// DefaultCompactAfterEdits is the default cumulative edit count before shallow compaction.
	DefaultCompactAfterEdits uint64 = 256
	// DefaultMaxDirtyAgeMS is the default max age (ms) a dirty room stays unflushed.
	DefaultMaxDirtyAgeMS int64 = 5_000
)

// CollabCacheConfig configures CollabRoomCache.
type CollabCacheConfig struct {
	Capacity          int
	FlushAfterEdits   uint64
	CompactAfterEdits uint64
	MaxDirtyAgeMS     int64
}

// DefaultCollabCacheConfig returns the canonical default tuning parameters.
func DefaultCollabCacheConfig() CollabCacheConfig {
	return CollabCacheConfig{
		Capacity:          DefaultCollabCacheCapacity,
		FlushAfterEdits:   DefaultFlushAfterEdits,
		CompactAfterEdits: DefaultCompactAfterEdits,
		MaxDirtyAgeMS:     DefaultMaxDirtyAgeMS,
	}
}

// FlushMode selects the export strategy used by CollabRoomCache.PrepareFlush.
type FlushMode int

const (
	// FlushModeIncremental exports only incremental CRDT updates since the last flushed VersionVector,
	// falling back to a full snapshot if no baseline exists or the doc is shallow behind it.
	FlushModeIncremental FlushMode = iota
	// FlushModeFullOrCompact exports a full snapshot (or shallow-compacted snapshot once CompactAfterEdits is hit).
	FlushModeFullOrCompact
	// FlushModeCompact forces shallow compaction at the document's current frontiers.
	FlushModeCompact
)

// FlushPayload holds snapshot/delta bytes prepared for persistence without holding cache locks.
type FlushPayload struct {
	NoteID            string
	Frontiers         crdt.Frontiers
	VersionVector     crdt.VersionVector
	IncrementalUpdate []byte
	Snapshot          []byte
	Compacted         bool
	DirtyEdits        uint64
}

// RoomDirtyState summarizes dirty/compaction thresholds returned by MarkDirty.
type RoomDirtyState struct {
	DirtyEdits        uint64
	EditsSinceCompact uint64
	ShouldFlush       bool
	ShouldCompact     bool
}

// CollabCacheStats combines LRU stats with dirty-flush and compaction metrics.
type CollabCacheStats struct {
	LRU               cache.CacheStats
	DirtyRooms        int
	EvictedDirtyRooms int
	TotalFlushes      uint64
	TotalCompactions  uint64
}

// FileSyncDelta is the minimal set of file writes/deletes required to sync projected note files to disk.
type FileSyncDelta struct {
	Upsert           map[string][]byte
	Delete           []string
	SkippedUnchanged int
}

// ComputeFileSyncDelta computes the exact subset of files that changed or were removed between
// previous and next, skipping byte-identical files to avoid redundant write + fsync I/O.
func ComputeFileSyncDelta(previous, next map[string][]byte) FileSyncDelta {
	delta := FileSyncDelta{
		Upsert: make(map[string][]byte),
	}
	for path, nextBytes := range next {
		if oldBytes, ok := previous[path]; ok && bytes.Equal(oldBytes, nextBytes) {
			delta.SkippedUnchanged++
			continue
		}
		delta.Upsert[path] = append([]byte(nil), nextBytes...)
	}
	for path := range previous {
		if _, exists := next[path]; !exists {
			delta.Delete = append(delta.Delete, path)
		}
	}
	sort.Strings(delta.Delete)
	return delta
}

type roomMeta struct {
	lastFlushedVV        crdt.VersionVector
	hasPersistedSnapshot bool
	dirty                bool
	dirtySinceMS         *int64
	dirtyEdits           uint64
	editsSinceCompact    uint64
	lastAccessedMS       int64
	lastFlushedMS        *int64
}

type hotRoom struct {
	doc  *CollabDoc
	mu   sync.Mutex
	meta roomMeta
}

func newCleanRoom(doc *CollabDoc, nowMS int64) *hotRoom {
	vv := doc.VersionVector()
	flushed := nowMS
	return &hotRoom{
		doc: doc,
		meta: roomMeta{
			lastFlushedVV:        vv,
			hasPersistedSnapshot: true,
			dirty:                false,
			lastAccessedMS:       nowMS,
			lastFlushedMS:        &flushed,
		},
	}
}

func newDirtyRoom(doc *CollabDoc, nowMS int64) *hotRoom {
	since := nowMS
	return &hotRoom{
		doc: doc,
		meta: roomMeta{
			lastFlushedVV:        crdt.NewVersionVector(),
			hasPersistedSnapshot: false,
			dirty:                true,
			dirtySinceMS:         &since,
			dirtyEdits:           1,
			editsSinceCompact:    1,
			lastAccessedMS:       nowMS,
		},
	}
}

// CollabRoomCache is a bounded hot CollabDoc LRU cache with crash-safe two-phase dirty-flush tracking.
// Dirty rooms are pinned until MarkFlushed confirms durable persistence so LRU eviction never drops edits.
type CollabRoomCache struct {
	config           CollabCacheConfig
	mu               sync.Mutex
	lru              *cache.LRU[string, *hotRoom]
	dirty            map[string]*hotRoom
	totalFlushes     uint64
	totalCompactions uint64
}

// NewCollabRoomCache creates a bounded CollabRoomCache with config.
func NewCollabRoomCache(config CollabCacheConfig) *CollabRoomCache {
	if config.Capacity < 1 {
		config.Capacity = DefaultCollabCacheCapacity
	}
	return &CollabRoomCache{
		config: config,
		lru:    cache.NewLRU[string, *hotRoom](config.Capacity),
		dirty:  make(map[string]*hotRoom),
	}
}

// Config returns the active cache configuration.
func (c *CollabRoomCache) Config() CollabCacheConfig { return c.config }

// Get returns a hot CollabDoc handle, promoting it to MRU.
func (c *CollabRoomCache) Get(noteID string, nowMS int64) (*CollabDoc, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if room, ok := c.lru.Get(noteID); ok {
		room.mu.Lock()
		room.meta.lastAccessedMS = nowMS
		room.mu.Unlock()
		return room.doc, true
	}
	if room, ok := c.dirty[noteID]; ok {
		room.mu.Lock()
		room.meta.lastAccessedMS = nowMS
		room.mu.Unlock()
		c.lru.Insert(noteID, room)
		return room.doc, true
	}
	return nil, false
}

// Peek performs a non-promoting lookup for diagnostics or read-only inspection.
func (c *CollabRoomCache) Peek(noteID string) (*CollabDoc, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if room, ok := c.lru.Peek(noteID); ok {
		return room.doc, true
	}
	if room, ok := c.dirty[noteID]; ok {
		return room.doc, true
	}
	return nil, false
}

// Insert inserts a clean (already persisted) CollabDoc into the hot LRU cache.
func (c *CollabRoomCache) Insert(noteID string, doc *CollabDoc, nowMS int64) *CollabDoc {
	room := newCleanRoom(doc, nowMS)
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.dirty, noteID)
	c.lru.Insert(noteID, room)
	return room.doc
}

// InsertDirty inserts a newly bootstrapped or mutated CollabDoc that still requires persistence.
func (c *CollabRoomCache) InsertDirty(noteID string, doc *CollabDoc, nowMS int64) *CollabDoc {
	room := newDirtyRoom(doc, nowMS)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dirty[noteID] = room
	c.lru.Insert(noteID, room)
	return room.doc
}

// GetOrLoad returns a cached CollabDoc or loads one via load (returning doc, bootstrapped, err).
func (c *CollabRoomCache) GetOrLoad(
	noteID string,
	nowMS int64,
	load func() (*CollabDoc, bool, error),
) (*CollabDoc, bool, error) {
	if doc, ok := c.Get(noteID, nowMS); ok {
		return doc, false, nil
	}
	doc, bootstrapped, err := load()
	if err != nil {
		return nil, false, err
	}
	if bootstrapped {
		return c.InsertDirty(noteID, doc, nowMS), true, nil
	}
	return c.Insert(noteID, doc, nowMS), false, nil
}

// MarkDirty records that a cached room was mutated in memory and pins it for flushing.
func (c *CollabRoomCache) MarkDirty(noteID string, nowMS int64) (RoomDirtyState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	room, ok := c.lru.Get(noteID)
	if !ok {
		room, ok = c.dirty[noteID]
		if !ok {
			return RoomDirtyState{}, false
		}
	}
	room.mu.Lock()
	room.meta.dirty = true
	if room.meta.dirtySinceMS == nil {
		since := nowMS
		room.meta.dirtySinceMS = &since
	}
	room.meta.dirtyEdits++
	room.meta.editsSinceCompact++
	room.meta.lastAccessedMS = nowMS
	state := RoomDirtyState{
		DirtyEdits:        room.meta.dirtyEdits,
		EditsSinceCompact: room.meta.editsSinceCompact,
		ShouldFlush:       c.config.FlushAfterEdits > 0 && room.meta.dirtyEdits >= c.config.FlushAfterEdits,
		ShouldCompact:     c.config.CompactAfterEdits > 0 && room.meta.editsSinceCompact >= c.config.CompactAfterEdits,
	}
	room.mu.Unlock()
	c.dirty[noteID] = room
	return state, true
}

// IsDirty reports whether noteID currently has unflushed changes.
func (c *CollabRoomCache) IsDirty(noteID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.dirty[noteID]
	return ok
}

// DirtyRoomsDue returns sorted note IDs that are due for persistence.
func (c *CollabRoomCache) DirtyRoomsDue(nowMS int64) []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	var due []string
	maxAge := c.config.MaxDirtyAgeMS
	if maxAge < 0 {
		maxAge = 0
	}
	for noteID, room := range c.dirty {
		_, inLRU := c.lru.Peek(noteID)
		evicted := !inLRU
		room.mu.Lock()
		editDue := c.config.FlushAfterEdits > 0 && room.meta.dirtyEdits >= c.config.FlushAfterEdits
		ageDue := room.meta.dirtySinceMS != nil && (nowMS-*room.meta.dirtySinceMS) >= maxAge
		room.mu.Unlock()
		if evicted || editDue || ageDue {
			due = append(due, noteID)
		}
	}
	sort.Strings(due)
	return due
}

// AllDirtyRooms returns all dirty note IDs in deterministic sorted order.
func (c *CollabRoomCache) AllDirtyRooms() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	ids := make([]string, 0, len(c.dirty))
	for id := range c.dirty {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// PrepareFlush (Phase 1) exports incremental update and/or snapshot bytes for a dirty room
// without clearing its dirty flag or holding the cache mutex during export.
func (c *CollabRoomCache) PrepareFlush(noteID string, mode FlushMode) (*FlushPayload, error) {
	c.mu.Lock()
	room, ok := c.dirty[noteID]
	c.mu.Unlock()
	if !ok {
		return nil, nil
	}

	room.mu.Lock()
	if !room.meta.dirty {
		room.mu.Unlock()
		return nil, nil
	}
	lastFlushedVV := room.meta.lastFlushedVV.Clone()
	hasPersistedSnapshot := room.meta.hasPersistedSnapshot
	dirtyEdits := room.meta.dirtyEdits
	editsSinceCompact := room.meta.editsSinceCompact
	room.mu.Unlock()

	vv := room.doc.VersionVector()
	frontiers := room.doc.Frontiers()

	var incrementalUpdate []byte
	var fallbackSnapshot []byte
	if hasPersistedSnapshot {
		syncExp, err := room.doc.ExportSyncSince(&lastFlushedVV)
		if err != nil {
			return nil, err
		}
		if syncExp.IsSnapshot {
			fallbackSnapshot = syncExp.Bytes
		} else {
			incrementalUpdate = syncExp.Bytes
		}
	}

	autoCompact := c.config.CompactAfterEdits > 0 && editsSinceCompact >= c.config.CompactAfterEdits
	var snapshot []byte
	compacted := false
	switch mode {
	case FlushModeCompact:
		var err error
		snapshot, err = room.doc.CompactShallowSnapshot()
		if err != nil {
			return nil, err
		}
		compacted = true
	case FlushModeFullOrCompact:
		var err error
		if autoCompact {
			snapshot, err = room.doc.CompactShallowSnapshot()
			compacted = true
		} else {
			snapshot, err = room.doc.ExportSnapshot()
		}
		if err != nil {
			return nil, err
		}
	case FlushModeIncremental:
		if len(fallbackSnapshot) > 0 {
			snapshot = fallbackSnapshot
		} else if !hasPersistedSnapshot {
			var err error
			snapshot, err = room.doc.ExportSnapshot()
			if err != nil {
				return nil, err
			}
		}
	}

	return &FlushPayload{
		NoteID:            noteID,
		Frontiers:         frontiers,
		VersionVector:     vv,
		IncrementalUpdate: incrementalUpdate,
		Snapshot:          snapshot,
		Compacted:         compacted,
		DirtyEdits:        dirtyEdits,
	}, nil
}

// MarkFlushed (Phase 2) marks flushedVV as durably written. Returns true when clean & unpinned.
func (c *CollabRoomCache) MarkFlushed(noteID string, flushedVV crdt.VersionVector, compacted bool, nowMS int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	room, ok := c.dirty[noteID]
	if !ok {
		room, ok = c.lru.Peek(noteID)
		if !ok {
			return false
		}
	}
	currentVV := room.doc.VersionVector()
	room.mu.Lock()
	room.meta.lastFlushedVV = flushedVV.Clone()
	room.meta.hasPersistedSnapshot = true
	flushed := nowMS
	room.meta.lastFlushedMS = &flushed
	if compacted {
		room.meta.editsSinceCompact = 0
	}
	nowClean := currentVV.Equal(flushedVV)
	if nowClean {
		room.meta.dirty = false
		room.meta.dirtyEdits = 0
		room.meta.dirtySinceMS = nil
	} else {
		room.meta.dirty = true
		if room.meta.dirtyEdits < 1 {
			room.meta.dirtyEdits = 1
		}
		since := nowMS
		room.meta.dirtySinceMS = &since
	}
	room.mu.Unlock()

	c.totalFlushes++
	if compacted {
		c.totalCompactions++
	}
	if nowClean {
		delete(c.dirty, noteID)
	}
	return nowClean
}

// MarkFlushedAndShrink marks a shallow-compacted flush durable AND swaps the resident CollabDoc
// to the compacted shallow snapshot when no concurrent edits landed after flushedVV.
func (c *CollabRoomCache) MarkFlushedAndShrink(
	noteID string,
	flushedVV crdt.VersionVector,
	compactedSnapshot []byte,
	nowMS int64,
) (bool, error) {
	compactedDoc, err := CollabDocFromSnapshot(compactedSnapshot)
	if err != nil {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	room, ok := c.dirty[noteID]
	if !ok {
		room, ok = c.lru.Peek(noteID)
		if !ok {
			return false, nil
		}
	}
	currentVV := room.doc.VersionVector()
	c.totalFlushes++
	c.totalCompactions++

	if currentVV.Equal(flushedVV) {
		delete(c.dirty, noteID)
		if _, inLRU := c.lru.Peek(noteID); inLRU {
			c.lru.Insert(noteID, newCleanRoom(compactedDoc, nowMS))
		}
		return true, nil
	}

	room.mu.Lock()
	room.meta.lastFlushedVV = flushedVV.Clone()
	room.meta.hasPersistedSnapshot = true
	flushed := nowMS
	room.meta.lastFlushedMS = &flushed
	room.meta.editsSinceCompact = 0
	room.meta.dirty = true
	if room.meta.dirtyEdits < 1 {
		room.meta.dirtyEdits = 1
	}
	since := nowMS
	room.meta.dirtySinceMS = &since
	room.mu.Unlock()
	return false, nil
}

// Invalidate removes noteID from both the hot LRU and dirty tracking.
func (c *CollabRoomCache) Invalidate(noteID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, remLRU := c.lru.Remove(noteID)
	_, remDirty := c.dirty[noteID]
	delete(c.dirty, noteID)
	return remLRU || remDirty
}

// Clear drops all hot and dirty rooms from memory.
func (c *CollabRoomCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lru.Clear()
	clear(c.dirty)
}

// Stats returns current LRU and dirty-flush metrics.
func (c *CollabRoomCache) Stats() CollabCacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	evictedDirty := 0
	for id := range c.dirty {
		if _, inLRU := c.lru.Peek(id); !inLRU {
			evictedDirty++
		}
	}
	return CollabCacheStats{
		LRU:               c.lru.Stats(),
		DirtyRooms:        len(c.dirty),
		EvictedDirtyRooms: evictedDirty,
		TotalFlushes:      c.totalFlushes,
		TotalCompactions:  c.totalCompactions,
	}
}
