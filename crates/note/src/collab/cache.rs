//! Bounded hot `CollabDoc` LRU cache with two-phase incremental flush tracking
//! and automatic shallow-compaction hints for `NoteManager`.

use std::collections::{BTreeMap, HashMap};
use std::num::NonZeroUsize;
use std::sync::Arc;

use loro::{Frontiers, VersionVector};
use vibevalley_kit::cache::{CacheStats, LruCache};
use vibevalley_kit::sync::Mutex;

use crate::collab::{CollabDoc, CollabError};

/// Default number of hot `CollabDoc` rooms kept resident in the LRU cache.
pub const DEFAULT_COLLAB_CACHE_CAPACITY: usize = 64;
/// Default dirty edit count before a room becomes due for persistence flush.
pub const DEFAULT_FLUSH_AFTER_EDITS: u64 = 32;
/// Default cumulative edit count before recommending shallow snapshot compaction.
pub const DEFAULT_COMPACT_AFTER_EDITS: u64 = 256;
/// Default maximum age (ms) a dirty room stays unflushed before becoming due.
pub const DEFAULT_MAX_DIRTY_AGE_MS: i64 = 5_000;

/// Tuning parameters for [`CollabRoomCache`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CollabCacheConfig {
    pub capacity: NonZeroUsize,
    pub flush_after_edits: u64,
    pub compact_after_edits: u64,
    pub max_dirty_age_ms: i64,
}

impl Default for CollabCacheConfig {
    fn default() -> Self {
        Self {
            capacity: NonZeroUsize::new(DEFAULT_COLLAB_CACHE_CAPACITY).expect("default capacity > 0"),
            flush_after_edits: DEFAULT_FLUSH_AFTER_EDITS,
            compact_after_edits: DEFAULT_COMPACT_AFTER_EDITS,
            max_dirty_age_ms: DEFAULT_MAX_DIRTY_AGE_MS,
        }
    }
}

impl CollabCacheConfig {
    pub fn with_capacity(capacity: NonZeroUsize) -> Self {
        Self { capacity, ..Self::default() }
    }
}

/// Export strategy used by [`CollabRoomCache::prepare_flush`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FlushMode {
    /// Export only incremental Loro updates since the last flushed `VersionVector`,
    /// falling back to a full snapshot when no persisted baseline exists or the
    /// document is shallow behind the baseline.
    Incremental,
    /// Export a full snapshot (or a shallow-compacted snapshot once
    /// `compact_after_edits` has been reached) alongside any incremental delta.
    FullOrCompact,
    /// Force shallow compaction at the document's current frontiers.
    Compact,
}

/// Snapshot/delta payload prepared for async persistence without holding cache locks.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FlushPayload {
    pub note_id: String,
    pub frontiers: Frontiers,
    pub version_vector: VersionVector,
    /// Incremental Loro update bytes since the last flushed `VersionVector`.
    pub incremental_update: Vec<u8>,
    /// Full or shallow-compacted snapshot bytes when requested or required.
    pub snapshot: Option<Vec<u8>>,
    pub compacted: bool,
    pub dirty_edits: u64,
}

/// Dirty-state summary returned by [`CollabRoomCache::mark_dirty`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct RoomDirtyState {
    pub dirty_edits: u64,
    pub edits_since_compact: u64,
    pub should_flush: bool,
    pub should_compact: bool,
}

/// Combined LRU and dirty-flush diagnostics for [`CollabRoomCache`].
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct CollabCacheStats {
    pub lru: CacheStats,
    pub dirty_rooms: usize,
    pub evicted_dirty_rooms: usize,
    pub total_flushes: u64,
    pub total_compactions: u64,
}

/// Minimal directory file mutations required to sync projected note files to disk
/// without rewriting unchanged files or touching untouched binary assets.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct FileSyncDelta {
    pub upsert: BTreeMap<String, Vec<u8>>,
    pub delete: Vec<String>,
    pub skipped_unchanged: usize,
}

/// Computes the exact subset of files that changed or were removed between `previous`
/// and `next`, skipping byte-identical files to avoid redundant write + `fsync` I/O.
pub fn compute_file_sync_delta(previous: &BTreeMap<String, Vec<u8>>, next: &BTreeMap<String, Vec<u8>>) -> FileSyncDelta {
    let mut delta = FileSyncDelta::default();
    for (path, bytes) in next {
        if previous.get(path).is_some_and(|old| old == bytes) {
            delta.skipped_unchanged += 1;
        } else {
            delta.upsert.insert(path.clone(), bytes.clone());
        }
    }
    for path in previous.keys() {
        if !next.contains_key(path) {
            delta.delete.push(path.clone());
        }
    }
    delta
}

struct RoomMeta {
    last_flushed_vv: VersionVector,
    has_persisted_snapshot: bool,
    dirty: bool,
    dirty_since_ms: Option<i64>,
    dirty_edits: u64,
    edits_since_compact: u64,
    last_accessed_ms: i64,
    last_flushed_ms: Option<i64>,
}

struct HotRoom {
    doc: Arc<CollabDoc>,
    meta: Mutex<RoomMeta>,
}

impl HotRoom {
    fn new_clean(doc: CollabDoc, now_ms: i64) -> Arc<Self> {
        let vv = doc.version_vector();
        Arc::new(Self {
            doc: Arc::new(doc),
            meta: Mutex::new(RoomMeta {
                last_flushed_vv: vv,
                has_persisted_snapshot: true,
                dirty: false,
                dirty_since_ms: None,
                dirty_edits: 0,
                edits_since_compact: 0,
                last_accessed_ms: now_ms,
                last_flushed_ms: Some(now_ms),
            }),
        })
    }

    fn new_dirty(doc: CollabDoc, now_ms: i64) -> Arc<Self> {
        Arc::new(Self {
            doc: Arc::new(doc),
            meta: Mutex::new(RoomMeta {
                last_flushed_vv: VersionVector::new(),
                has_persisted_snapshot: false,
                dirty: true,
                dirty_since_ms: Some(now_ms),
                dirty_edits: 1,
                edits_since_compact: 1,
                last_accessed_ms: now_ms,
                last_flushed_ms: None,
            }),
        })
    }
}

struct CacheInner {
    lru: LruCache<String, Arc<HotRoom>>,
    /// Pins dirty rooms until persisted so LRU eviction never drops unflushed edits.
    dirty: HashMap<String, Arc<HotRoom>>,
    total_flushes: u64,
    total_compactions: u64,
}

/// Bounded hot `CollabDoc` LRU cache with crash-safe two-phase dirty-flush tracking.
///
/// Reuses [`vibevalley_kit::cache::LruCache`] for O(1) hot-room eviction while
/// pinning dirty rooms until [`Self::mark_flushed`] confirms their `VersionVector`
/// has been durably persisted.
pub struct CollabRoomCache {
    config: CollabCacheConfig,
    inner: Mutex<CacheInner>,
}

impl Default for CollabRoomCache {
    fn default() -> Self {
        Self::new(CollabCacheConfig::default())
    }
}

impl CollabRoomCache {
    pub fn new(config: CollabCacheConfig) -> Self {
        Self {
            config,
            inner: Mutex::new(CacheInner {
                lru: LruCache::new(config.capacity),
                dirty: HashMap::new(),
                total_flushes: 0,
                total_compactions: 0,
            }),
        }
    }

    pub fn with_capacity(capacity: NonZeroUsize) -> Self {
        Self::new(CollabCacheConfig::with_capacity(capacity))
    }

    pub fn config(&self) -> CollabCacheConfig {
        self.config
    }

    /// Returns a hot `CollabDoc` handle, promoting it to MRU.
    ///
    /// If the room was evicted from the LRU while still awaiting flush in `dirty`,
    /// it is promoted back into the LRU so callers never reload stale bytes from storage.
    pub fn get(&self, note_id: &str, now_ms: i64) -> Option<Arc<CollabDoc>> {
        let mut inner = self.inner.lock();
        if let Some(room) = inner.lru.get(note_id).cloned() {
            room.meta.lock().last_accessed_ms = now_ms;
            return Some(Arc::clone(&room.doc));
        }
        if let Some(room) = inner.dirty.get(note_id).cloned() {
            room.meta.lock().last_accessed_ms = now_ms;
            inner.lru.insert(note_id.to_owned(), Arc::clone(&room));
            return Some(Arc::clone(&room.doc));
        }
        None
    }

    /// Non-promoting lookup for diagnostics or read-only inspection.
    pub fn peek(&self, note_id: &str) -> Option<Arc<CollabDoc>> {
        let inner = self.inner.lock();
        inner.lru.peek(note_id).or_else(|| inner.dirty.get(note_id)).map(|room| Arc::clone(&room.doc))
    }

    /// Inserts a clean (already persisted) `CollabDoc` into the hot LRU cache.
    pub fn insert(&self, note_id: impl Into<String>, doc: CollabDoc, now_ms: i64) -> Arc<CollabDoc> {
        let note_id = note_id.into();
        let room = HotRoom::new_clean(doc, now_ms);
        let handle = Arc::clone(&room.doc);
        let mut inner = self.inner.lock();
        inner.dirty.remove(&note_id);
        inner.lru.insert(note_id, room);
        handle
    }

    /// Inserts a newly bootstrapped or mutated `CollabDoc` that still requires persistence.
    pub fn insert_dirty(&self, note_id: impl Into<String>, doc: CollabDoc, now_ms: i64) -> Arc<CollabDoc> {
        let note_id = note_id.into();
        let room = HotRoom::new_dirty(doc, now_ms);
        let handle = Arc::clone(&room.doc);
        let mut inner = self.inner.lock();
        inner.dirty.insert(note_id.clone(), Arc::clone(&room));
        inner.lru.insert(note_id, room);
        handle
    }

    /// Returns a cached `CollabDoc` or loads one via `load` (returning `(doc, bootstrapped)`).
    ///
    /// Returns `(doc, was_bootstrapped)` where `bootstrapped == true` inserts the room as dirty.
    pub fn get_or_try_insert_with<E>(
        &self,
        note_id: &str,
        now_ms: i64,
        load: impl FnOnce() -> Result<(CollabDoc, bool), E>,
    ) -> Result<(Arc<CollabDoc>, bool), E> {
        if let Some(doc) = self.get(note_id, now_ms) {
            return Ok((doc, false));
        }
        let (doc, bootstrapped) = load()?;
        let handle = if bootstrapped {
            self.insert_dirty(note_id.to_owned(), doc, now_ms)
        } else {
            self.insert(note_id.to_owned(), doc, now_ms)
        };
        Ok((handle, bootstrapped))
    }

    /// Records that a cached room was mutated in memory and pins it for flushing.
    ///
    /// Returns `None` if `note_id` is not currently resident in the cache.
    pub fn mark_dirty(&self, note_id: &str, now_ms: i64) -> Option<RoomDirtyState> {
        let mut inner = self.inner.lock();
        let room = inner.lru.get(note_id).cloned().or_else(|| inner.dirty.get(note_id).cloned())?;
        let state = {
            let mut meta = room.meta.lock();
            meta.dirty = true;
            if meta.dirty_since_ms.is_none() {
                meta.dirty_since_ms = Some(now_ms);
            }
            meta.dirty_edits = meta.dirty_edits.saturating_add(1);
            meta.edits_since_compact = meta.edits_since_compact.saturating_add(1);
            meta.last_accessed_ms = now_ms;
            RoomDirtyState {
                dirty_edits: meta.dirty_edits,
                edits_since_compact: meta.edits_since_compact,
                should_flush: self.config.flush_after_edits > 0 && meta.dirty_edits >= self.config.flush_after_edits,
                should_compact: self.config.compact_after_edits > 0 && meta.edits_since_compact >= self.config.compact_after_edits,
            }
        };
        inner.dirty.insert(note_id.to_owned(), room);
        Some(state)
    }

    /// Returns whether `note_id` currently has unflushed changes.
    pub fn is_dirty(&self, note_id: &str) -> bool {
        let inner = self.inner.lock();
        inner.dirty.contains_key(note_id)
    }

    /// Returns sorted note IDs that are currently dirty and due for persistence:
    /// - any dirty room evicted from the hot LRU (immediate backpressure flush),
    /// - any room whose `dirty_edits >= flush_after_edits`, or
    /// - any room whose `now_ms - dirty_since_ms >= max_dirty_age_ms`.
    pub fn dirty_rooms_due(&self, now_ms: i64) -> Vec<String> {
        let inner = self.inner.lock();
        let mut due = Vec::new();
        for (note_id, room) in &inner.dirty {
            let evicted = inner.lru.peek(note_id.as_str()).is_none();
            let meta = room.meta.lock();
            let edit_due = self.config.flush_after_edits > 0 && meta.dirty_edits >= self.config.flush_after_edits;
            let age_due = meta
                .dirty_since_ms
                .is_some_and(|since| now_ms.saturating_sub(since) >= self.config.max_dirty_age_ms.max(0));
            if evicted || edit_due || age_due {
                due.push(note_id.clone());
            }
        }
        due.sort();
        due
    }

    /// Returns all dirty note IDs in deterministic sorted order (e.g., for graceful shutdown).
    pub fn all_dirty_rooms(&self) -> Vec<String> {
        let inner = self.inner.lock();
        let mut ids: Vec<String> = inner.dirty.keys().cloned().collect();
        ids.sort();
        ids
    }

    /// Phase 1 of crash-safe persistence: exports incremental update and/or snapshot bytes
    /// for a dirty room without clearing its dirty flag.
    ///
    /// Returns `Ok(None)` when the room is absent or already clean.
    pub fn prepare_flush(&self, note_id: &str, mode: FlushMode) -> Result<Option<FlushPayload>, CollabError> {
        let room = {
            let inner = self.inner.lock();
            match inner.dirty.get(note_id).cloned() {
                Some(r) => r,
                None => return Ok(None),
            }
        };

        let (last_flushed_vv, has_persisted_snapshot, dirty_edits, edits_since_compact) = {
            let meta = room.meta.lock();
            if !meta.dirty {
                return Ok(None);
            }
            (
                meta.last_flushed_vv.clone(),
                meta.has_persisted_snapshot,
                meta.dirty_edits,
                meta.edits_since_compact,
            )
        };

        let version_vector = room.doc.version_vector();
        let frontiers = room.doc.frontiers();

        let (incremental_update, fallback_to_snapshot) = if has_persisted_snapshot {
            let sync = room.doc.export_sync_since(Some(&last_flushed_vv))?;
            if sync.is_snapshot {
                (Vec::new(), Some(sync.bytes))
            } else {
                (sync.bytes, None)
            }
        } else {
            (Vec::new(), None)
        };

        let auto_compact = self.config.compact_after_edits > 0 && edits_since_compact >= self.config.compact_after_edits;
        let (snapshot, compacted) = match mode {
            FlushMode::Compact => (Some(room.doc.compact_shallow_snapshot()?), true),
            FlushMode::FullOrCompact => {
                if auto_compact {
                    (Some(room.doc.compact_shallow_snapshot()?), true)
                } else {
                    (Some(room.doc.export_snapshot()?), false)
                }
            }
            FlushMode::Incremental => {
                if let Some(snap) = fallback_to_snapshot {
                    (Some(snap), false)
                } else if !has_persisted_snapshot {
                    (Some(room.doc.export_snapshot()?), false)
                } else {
                    (None, false)
                }
            }
        };

        Ok(Some(FlushPayload {
            note_id: note_id.to_owned(),
            frontiers,
            version_vector,
            incremental_update,
            snapshot,
            compacted,
            dirty_edits,
        }))
    }

    /// Phase 2 of crash-safe persistence: marks `flushed_vv` as durably written.
    ///
    /// If concurrent edits advanced the document beyond `flushed_vv` while I/O was
    /// in flight, `last_flushed_vv` advances to `flushed_vv` and the room stays dirty
    /// (returning `false`) so subsequent edits are never lost.
    ///
    /// Returns `true` when the room is now completely clean and unpinned from `dirty`.
    pub fn mark_flushed(&self, note_id: &str, flushed_vv: &VersionVector, compacted: bool, now_ms: i64) -> bool {
        let mut inner = self.inner.lock();
        let Some(room) = inner.dirty.get(note_id).cloned().or_else(|| inner.lru.peek(note_id).cloned()) else {
            return false;
        };
        let current_vv = room.doc.version_vector();
        let now_clean = {
            let mut meta = room.meta.lock();
            meta.last_flushed_vv = flushed_vv.clone();
            meta.has_persisted_snapshot = true;
            meta.last_flushed_ms = Some(now_ms);
            if compacted {
                meta.edits_since_compact = 0;
            }
            if current_vv == *flushed_vv {
                meta.dirty = false;
                meta.dirty_edits = 0;
                meta.dirty_since_ms = None;
                true
            } else {
                meta.dirty = true;
                meta.dirty_edits = meta.dirty_edits.max(1);
                meta.dirty_since_ms = Some(now_ms);
                false
            }
        };
        inner.total_flushes = inner.total_flushes.saturating_add(1);
        if compacted {
            inner.total_compactions = inner.total_compactions.saturating_add(1);
        }
        if now_clean {
            inner.dirty.remove(note_id);
        }
        now_clean
    }

    /// Marks a shallow-compacted flush durable AND swaps the resident `CollabDoc` to the
    /// compacted shallow snapshot when no concurrent edits landed after `flushed_vv`,
    /// reclaiming in-memory Loro oplog growth.
    pub fn mark_flushed_and_shrink(&self, note_id: &str, flushed_vv: &VersionVector, compacted_snapshot: &[u8], now_ms: i64) -> Result<bool, CollabError> {
        let compacted_doc = CollabDoc::from_snapshot(compacted_snapshot)?;
        let mut inner = self.inner.lock();
        let Some(room) = inner.dirty.get(note_id).cloned().or_else(|| inner.lru.peek(note_id).cloned()) else {
            return Ok(false);
        };
        let current_vv = room.doc.version_vector();
        inner.total_flushes = inner.total_flushes.saturating_add(1);
        inner.total_compactions = inner.total_compactions.saturating_add(1);

        if current_vv == *flushed_vv {
            inner.dirty.remove(note_id);
            if inner.lru.peek(note_id).is_some() {
                let shrunk = HotRoom::new_clean(compacted_doc, now_ms);
                inner.lru.insert(note_id.to_owned(), shrunk);
            }
            Ok(true)
        } else {
            let mut meta = room.meta.lock();
            meta.last_flushed_vv = flushed_vv.clone();
            meta.has_persisted_snapshot = true;
            meta.last_flushed_ms = Some(now_ms);
            meta.edits_since_compact = 0;
            meta.dirty = true;
            meta.dirty_edits = meta.dirty_edits.max(1);
            meta.dirty_since_ms = Some(now_ms);
            Ok(false)
        }
    }

    /// Removes a note from both the hot LRU and dirty tracking (e.g. on delete or restore).
    pub fn invalidate(&self, note_id: &str) -> bool {
        let mut inner = self.inner.lock();
        let removed_lru = inner.lru.remove(note_id).is_some();
        let removed_dirty = inner.dirty.remove(note_id).is_some();
        removed_lru || removed_dirty
    }

    /// Clears all hot and dirty rooms from memory.
    pub fn clear(&self) {
        let mut inner = self.inner.lock();
        inner.lru.clear();
        inner.dirty.clear();
    }

    /// Returns current LRU and dirty-flush metrics.
    pub fn stats(&self) -> CollabCacheStats {
        let inner = self.inner.lock();
        let evicted_dirty_rooms = inner.dirty.keys().filter(|id| inner.lru.peek(id.as_str()).is_none()).count();
        CollabCacheStats {
            lru: inner.lru.stats(),
            dirty_rooms: inner.dirty.len(),
            evicted_dirty_rooms,
            total_flushes: inner.total_flushes,
            total_compactions: inner.total_compactions,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::collab::CommitMeta;

    fn nz(n: usize) -> NonZeroUsize {
        NonZeroUsize::new(n).expect("non-zero test capacity")
    }

    fn doc_with_text(key: &str, text: &str, at: i64) -> CollabDoc {
        let doc = CollabDoc::new();
        doc.text_update_diff(key, text).unwrap();
        doc.commit(&CommitMeta::user("user", None, at)).unwrap();
        doc
    }

    #[test]
    fn collab_room_cache_is_send_and_sync() {
        fn assert_send_sync<T: Send + Sync>() {}
        assert_send_sync::<CollabRoomCache>();
        assert_send_sync::<Arc<CollabDoc>>();
    }

    #[test]
    fn lru_evicts_clean_rooms_at_capacity_and_tracks_hits_misses() {
        let cache = CollabRoomCache::with_capacity(nz(2));
        cache.insert("n1", doc_with_text("body", "one", 1_000), 1_000);
        cache.insert("n2", doc_with_text("body", "two", 1_010), 1_010);

        // Touch n1 so n2 becomes least recently used.
        let n1 = cache.get("n1", 1_020).expect("n1 cached");
        assert_eq!(n1.text_get("body").as_deref(), Some("one"));

        // Inserting n3 evicts n2.
        cache.insert("n3", doc_with_text("body", "three", 1_030), 1_030);
        assert!(cache.get("n2", 1_040).is_none());
        assert!(cache.get("n1", 1_050).is_some());
        assert!(cache.get("n3", 1_060).is_some());

        let stats = cache.stats();
        assert_eq!(stats.lru.capacity, 2);
        assert_eq!(stats.lru.entries, 2);
        assert_eq!(stats.lru.evictions, 1);
        assert_eq!(stats.lru.hits, 3);
        assert_eq!(stats.lru.misses, 1);
        assert_eq!(stats.dirty_rooms, 0);
        assert_eq!(stats.evicted_dirty_rooms, 0);
    }

    #[test]
    fn dirty_room_evicted_from_lru_is_pinned_and_due_immediately() {
        let cache = CollabRoomCache::new(CollabCacheConfig {
            capacity: nz(2),
            flush_after_edits: 10,
            compact_after_edits: 100,
            max_dirty_age_ms: 60_000,
        });

        let d1 = cache.insert("n1", doc_with_text("body", "v1", 1_000), 1_000);
        d1.text_update_diff("body", "v2").unwrap();
        d1.commit(&CommitMeta::user("user", None, 1_010)).unwrap();
        let dirty = cache.mark_dirty("n1", 1_010).expect("n1 is cached");
        assert_eq!(dirty.dirty_edits, 1);
        assert!(!dirty.should_flush);

        // Not due yet by count or age.
        assert!(cache.dirty_rooms_due(1_020).is_empty());

        // Fill capacity with two other rooms -> n1 is evicted from LRU, but pinned in dirty!
        cache.insert("n2", doc_with_text("body", "two", 1_020), 1_020);
        cache.insert("n3", doc_with_text("body", "three", 1_030), 1_030);

        let stats = cache.stats();
        assert_eq!(stats.lru.entries, 2);
        assert_eq!(stats.dirty_rooms, 1);
        assert_eq!(stats.evicted_dirty_rooms, 1);
        assert_eq!(cache.dirty_rooms_due(1_035), vec!["n1".to_string()]);

        // Reading n1 before flush still returns the in-memory mutated doc (never stale!).
        let recovered = cache.get("n1", 1_040).expect("pinned dirty room must remain readable");
        assert_eq!(recovered.text_get("body").as_deref(), Some("v2"));
    }

    #[test]
    fn two_phase_incremental_flush_preserves_concurrent_edits() {
        let cache = CollabRoomCache::new(CollabCacheConfig {
            capacity: nz(4),
            flush_after_edits: 2,
            compact_after_edits: 10,
            max_dirty_age_ms: 1_000,
        });

        let baseline = doc_with_text("structure/doc.json", "hello", 1_000);
        let baseline_snap = baseline.export_snapshot().unwrap();
        let hot = cache.insert("note_a", baseline, 1_000);

        // Apply first edit.
        hot.text_update_diff("structure/doc.json", "hello world").unwrap();
        hot.commit(&CommitMeta::user("user", None, 1_100)).unwrap();
        let st1 = cache.mark_dirty("note_a", 1_100).unwrap();
        assert!(!st1.should_flush);

        // Apply second edit -> hits flush_after_edits threshold.
        hot.text_update_diff("structure/doc.json", "hello world!").unwrap();
        hot.commit(&CommitMeta::user("user", None, 1_200)).unwrap();
        let st2 = cache.mark_dirty("note_a", 1_200).unwrap();
        assert!(st2.should_flush);
        assert_eq!(cache.dirty_rooms_due(1_200), vec!["note_a".to_string()]);

        // Phase 1: prepare incremental flush.
        let payload = cache.prepare_flush("note_a", FlushMode::Incremental).unwrap().expect("dirty payload");
        assert!(!payload.incremental_update.is_empty());
        assert!(payload.snapshot.is_none());
        assert!(!payload.compacted);

        // Verify incremental delta replays cleanly onto persisted baseline.
        let replica = CollabDoc::from_snapshot(&baseline_snap).unwrap();
        replica.import_bytes(&payload.incremental_update).unwrap();
        assert_eq!(replica.text_get("structure/doc.json").as_deref(), Some("hello world!"));

        // Simulate concurrent edit arriving while DB write is in flight.
        hot.text_update_diff("structure/doc.json", "hello world! +concurrent").unwrap();
        hot.commit(&CommitMeta::user("user", None, 1_250)).unwrap();
        cache.mark_dirty("note_a", 1_250).unwrap();

        // Phase 2 completes for the earlier `payload.version_vector`: room MUST remain dirty!
        let clean = cache.mark_flushed("note_a", &payload.version_vector, false, 1_260);
        assert!(!clean, "concurrent edit must keep room dirty");
        assert!(cache.is_dirty("note_a"));

        // Next incremental flush carries ONLY the concurrent edit.
        let payload2 = cache.prepare_flush("note_a", FlushMode::Incremental).unwrap().expect("second delta");
        replica.import_bytes(&payload2.incremental_update).unwrap();
        assert_eq!(replica.text_get("structure/doc.json").as_deref(), Some("hello world! +concurrent"));

        let clean2 = cache.mark_flushed("note_a", &payload2.version_vector, false, 1_300);
        assert!(clean2);
        assert!(!cache.is_dirty("note_a"));
        assert!(cache.all_dirty_rooms().is_empty());
    }

    #[test]
    fn age_threshold_and_auto_compaction_shrink_oplog() {
        let cache = CollabRoomCache::new(CollabCacheConfig {
            capacity: nz(4),
            flush_after_edits: 100,
            compact_after_edits: 3,
            max_dirty_age_ms: 500,
        });

        let (doc, bootstrapped) = cache
            .get_or_try_insert_with::<()>("note_c", 1_000, || Ok((doc_with_text("body", "init", 1_000), true)))
            .unwrap();
        assert!(bootstrapped);
        assert!(cache.is_dirty("note_c"));

        // Not due before max_dirty_age_ms, due at >= 1500.
        assert!(cache.dirty_rooms_due(1_499).is_empty());
        assert_eq!(cache.dirty_rooms_due(1_500), vec!["note_c".to_string()]);

        // Two more edits reach compact_after_edits == 3 (1 from insert_dirty + 2 from mark_dirty).
        for i in 1..=2 {
            doc.text_update_diff("body", &format!("rev-{i}")).unwrap();
            doc.commit(&CommitMeta::user("user", None, 1_500 + i)).unwrap();
            let st = cache.mark_dirty("note_c", 1_500 + i).unwrap();
            assert_eq!(st.should_compact, i == 2);
        }

        let payload = cache.prepare_flush("note_c", FlushMode::FullOrCompact).unwrap().expect("compacted payload");
        assert!(payload.compacted);
        let snap = payload.snapshot.as_ref().expect("compacted snapshot bytes");

        let clean = cache.mark_flushed_and_shrink("note_c", &payload.version_vector, snap, 1_600).unwrap();
        assert!(clean);
        assert!(!cache.is_dirty("note_c"));

        let shrunk = cache.get("note_c", 1_610).expect("shrunk doc resident");
        assert!(shrunk.is_shallow(), "resident hot doc should now be compacted shallow snapshot");
        assert_eq!(shrunk.text_get("body").as_deref(), Some("rev-2"));
        assert_eq!(cache.stats().total_compactions, 1);
    }

    #[test]
    fn compute_file_sync_delta_skips_unchanged_and_tracks_deletes() {
        let mut prev = BTreeMap::new();
        prev.insert("manifest.json".into(), b"{\"v\":1}".to_vec());
        prev.insert("structure/doc.json".into(), b"old".to_vec());
        prev.insert("asset/hero.png".into(), vec![0x89, 0x50, 0x4e, 0x47]);
        prev.insert("structure/obsolete.json".into(), b"{}".to_vec());

        let mut next = BTreeMap::new();
        next.insert("manifest.json".into(), b"{\"v\":1}".to_vec());
        next.insert("structure/doc.json".into(), b"new".to_vec());
        next.insert("asset/hero.png".into(), vec![0x89, 0x50, 0x4e, 0x47]);
        next.insert("structure/extra.json".into(), b"[]".to_vec());

        let delta = compute_file_sync_delta(&prev, &next);
        assert_eq!(delta.skipped_unchanged, 2);
        assert_eq!(delta.upsert.len(), 2);
        assert_eq!(delta.upsert.get("structure/doc.json").map(Vec::as_slice), Some(b"new".as_slice()));
        assert_eq!(delta.upsert.get("structure/extra.json").map(Vec::as_slice), Some(b"[]".as_slice()));
        assert!(!delta.upsert.contains_key("asset/hero.png"));
        assert_eq!(delta.delete, vec!["structure/obsolete.json".to_string()]);
    }

    #[test]
    fn evicted_dirty_room_is_reclaimed_after_clean_flush_and_invalidate_clears_state() {
        let cache = CollabRoomCache::with_capacity(nz(1));
        let d1 = cache.insert("n1", doc_with_text("body", "v1", 1_000), 1_000);
        d1.text_update_diff("body", "v2").unwrap();
        d1.commit(&CommitMeta::user("user", None, 1_010)).unwrap();
        cache.mark_dirty("n1", 1_010).unwrap();

        // Evict n1 from LRU by inserting n2; n1 remains pinned in dirty.
        cache.insert("n2", doc_with_text("body", "other", 1_020), 1_020);
        assert_eq!(cache.stats().evicted_dirty_rooms, 1);

        let payload = cache.prepare_flush("n1", FlushMode::FullOrCompact).unwrap().unwrap();
        assert!(cache.mark_flushed("n1", &payload.version_vector, payload.compacted, 1_030));
        // Once cleanly flushed, the evicted room is completely released from memory.
        assert!(cache.peek("n1").is_none());
        assert_eq!(cache.stats().dirty_rooms, 0);
        assert_eq!(cache.stats().evicted_dirty_rooms, 0);

        // Invalidate removes resident & dirty state.
        assert!(cache.invalidate("n2"));
        assert!(!cache.invalidate("n2"));
        assert!(cache.prepare_flush("n2", FlushMode::Incremental).unwrap().is_none());
    }

    #[test]
    fn mark_flushed_and_shrink_preserves_concurrent_edits_when_vv_advances() {
        let cache = CollabRoomCache::with_capacity(nz(4));
        let doc = cache.insert_dirty("n1", doc_with_text("body", "v1", 1_000), 1_000);
        let payload = cache.prepare_flush("n1", FlushMode::Compact).unwrap().unwrap();
        let snap = payload.snapshot.as_ref().expect("compacted snapshot");

        // Concurrent edit arrives after prepare_flush.
        doc.text_update_diff("body", "v2-concurrent").unwrap();
        doc.commit(&CommitMeta::user("user", None, 1_050)).unwrap();
        cache.mark_dirty("n1", 1_050).unwrap();

        let clean = cache.mark_flushed_and_shrink("n1", &payload.version_vector, snap, 1_060).unwrap();
        assert!(!clean, "must stay dirty when concurrent edits landed");
        assert!(cache.is_dirty("n1"));
        assert_eq!(cache.get("n1", 1_070).unwrap().text_get("body").as_deref(), Some("v2-concurrent"));
    }
}
