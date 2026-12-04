//! Byte-weighted O(1) LRU cache for rich rendering artifacts (`highlight`, `diagram`,
//! `chart`, `svg_stage`, `canvas`, `math`, `markdown_base`, and whiteboard `stickers`).

use std::borrow::Borrow;
use std::collections::HashMap;
use std::collections::hash_map::RandomState;
use std::hash::{BuildHasher as _, Hash};
use std::num::NonZeroUsize;

use vibevalley_kit::cache::CacheStats;
use vibevalley_kit::crypt::sha256_bytes;

/// Combined entry-count and byte-budget diagnostics for [`ByteWeightedLruCache`].
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct ByteCacheStats {
    pub entries: usize,
    pub max_entries: usize,
    pub current_bytes: usize,
    pub max_bytes: usize,
    pub peak_bytes: usize,
    pub hits: u64,
    pub misses: u64,
    pub evictions: u64,
    pub rejected_oversized: u64,
}

impl ByteCacheStats {
    pub fn as_cache_stats(self) -> CacheStats {
        CacheStats {
            entries: self.entries,
            capacity: self.max_entries,
            hits: self.hits,
            misses: self.misses,
            evictions: self.evictions,
        }
    }
}

/// Computes a fixed-size `(byte_len, sha256)` fingerprint so large source texts
/// never need to be cloned into cache keys.
#[inline]
pub fn digest_key(input: &str) -> (usize, [u8; 32]) {
    (input.len(), sha256_bytes(input.as_bytes()))
}

/// Derives a 64-bit bucket hash directly from a `(byte_len, sha256)` fingerprint.
#[inline]
pub fn digest_hash(len: usize, digest: &[u8; 32]) -> u64 {
    let head = u64::from_le_bytes(digest[..8].try_into().expect("32-byte digest"));
    head ^ (len as u64).rotate_left(19)
}

struct Node<K, V> {
    hash: u64,
    key: K,
    value: V,
    weight_bytes: usize,
    prev: Option<usize>,
    next: Option<usize>,
}

/// O(1) LRU cache bounded simultaneously by `max_entries` and a strict `max_bytes` budget.
///
/// Entries heavier than `max_bytes` are rejected without evicting existing warm entries.
pub struct ByteWeightedLruCache<K, V> {
    max_entries: usize,
    max_bytes: usize,
    hasher: RandomState,
    buckets: HashMap<u64, Vec<usize>>,
    nodes: Vec<Option<Node<K, V>>>,
    free: Vec<usize>,
    head: Option<usize>,
    tail: Option<usize>,
    entries: usize,
    current_bytes: usize,
    peak_bytes: usize,
    hits: u64,
    misses: u64,
    evictions: u64,
    rejected_oversized: u64,
}

impl<K, V> ByteWeightedLruCache<K, V> {
    pub fn new(max_entries: NonZeroUsize, max_bytes: NonZeroUsize) -> Self {
        let cap = max_entries.get();
        Self {
            max_entries: cap,
            max_bytes: max_bytes.get(),
            hasher: RandomState::new(),
            buckets: HashMap::with_capacity(cap.min(256)),
            nodes: Vec::with_capacity(cap.min(256)),
            free: Vec::new(),
            head: None,
            tail: None,
            entries: 0,
            current_bytes: 0,
            peak_bytes: 0,
            hits: 0,
            misses: 0,
            evictions: 0,
            rejected_oversized: 0,
        }
    }

    pub fn len(&self) -> usize {
        self.entries
    }

    pub fn is_empty(&self) -> bool {
        self.entries == 0
    }

    pub fn current_bytes(&self) -> usize {
        self.current_bytes
    }

    pub fn max_bytes(&self) -> usize {
        self.max_bytes
    }

    pub fn clear(&mut self) {
        self.buckets.clear();
        self.nodes.clear();
        self.free.clear();
        self.head = None;
        self.tail = None;
        self.entries = 0;
        self.current_bytes = 0;
        self.peak_bytes = 0;
        self.hits = 0;
        self.misses = 0;
        self.evictions = 0;
        self.rejected_oversized = 0;
    }

    pub fn byte_stats(&self) -> ByteCacheStats {
        ByteCacheStats {
            entries: self.entries,
            max_entries: self.max_entries,
            current_bytes: self.current_bytes,
            max_bytes: self.max_bytes,
            peak_bytes: self.peak_bytes,
            hits: self.hits,
            misses: self.misses,
            evictions: self.evictions,
            rejected_oversized: self.rejected_oversized,
        }
    }

    pub fn stats(&self) -> CacheStats {
        self.byte_stats().as_cache_stats()
    }

    fn find_slot(&self, hash: u64, mut matches: impl FnMut(&K) -> bool) -> Option<usize> {
        self.buckets.get(&hash).and_then(|slots| {
            slots
                .iter()
                .copied()
                .find(|&slot| self.nodes[slot].as_ref().is_some_and(|node| matches(&node.key)))
        })
    }

    pub fn get_by_ref(&mut self, hash: u64, matches: impl FnMut(&K) -> bool) -> Option<&V> {
        if let Some(slot) = self.find_slot(hash, matches) {
            self.hits += 1;
            self.move_to_front(slot);
            self.nodes[slot].as_ref().map(|node| &node.value)
        } else {
            self.misses += 1;
            None
        }
    }

    /// Inserts or updates `(key, value)` with byte weight `weight_bytes`.
    ///
    /// Returns `false` if `weight_bytes > max_bytes` (leaving existing entries untouched).
    pub fn insert_by(&mut self, hash: u64, key: K, value: V, weight_bytes: usize, matches: impl FnMut(&K) -> bool) -> bool {
        let weight = weight_bytes.max(1);
        if weight > self.max_bytes {
            self.rejected_oversized += 1;
            return false;
        }

        if let Some(slot) = self.find_slot(hash, matches) {
            self.move_to_front(slot);
            let old_weight = {
                let node = self.nodes[slot].as_mut().expect("existing slot");
                node.value = value;
                std::mem::replace(&mut node.weight_bytes, weight)
            };
            self.current_bytes = self.current_bytes.saturating_sub(old_weight).saturating_add(weight);
            self.evict_until(self.max_bytes, self.max_entries);
            self.peak_bytes = self.peak_bytes.max(self.current_bytes);
            return true;
        }

        let byte_room = self.max_bytes.saturating_sub(weight);
        let entry_room = self.max_entries.saturating_sub(1);
        self.evict_until(byte_room, entry_room);

        let slot = match self.free.pop() {
            Some(idx) => idx,
            None => {
                let idx = self.nodes.len();
                self.nodes.push(None);
                idx
            }
        };
        self.nodes[slot] = Some(Node {
            hash,
            key,
            value,
            weight_bytes: weight,
            prev: None,
            next: None,
        });
        self.buckets.entry(hash).or_default().push(slot);
        self.entries += 1;
        self.current_bytes = self.current_bytes.saturating_add(weight);
        self.peak_bytes = self.peak_bytes.max(self.current_bytes);
        self.push_front(slot);
        true
    }

    fn unlink(&mut self, slot: usize) {
        let Some((prev, next)) = self.nodes[slot].as_mut().map(|node| {
            let links = (node.prev, node.next);
            node.prev = None;
            node.next = None;
            links
        }) else {
            return;
        };
        match prev {
            Some(p) => {
                if let Some(prev_node) = self.nodes[p].as_mut() {
                    prev_node.next = next;
                }
            }
            None => self.head = next,
        }
        match next {
            Some(n) => {
                if let Some(next_node) = self.nodes[n].as_mut() {
                    next_node.prev = prev;
                }
            }
            None => self.tail = prev,
        }
    }

    fn push_front(&mut self, slot: usize) {
        let old_head = self.head;
        if let Some(node) = self.nodes[slot].as_mut() {
            node.prev = None;
            node.next = old_head;
        }
        match old_head {
            Some(h) => {
                if let Some(head_node) = self.nodes[h].as_mut() {
                    head_node.prev = Some(slot);
                }
            }
            None => self.tail = Some(slot),
        }
        self.head = Some(slot);
    }

    fn move_to_front(&mut self, slot: usize) {
        if self.head == Some(slot) {
            return;
        }
        self.unlink(slot);
        self.push_front(slot);
    }

    fn remove_slot(&mut self, slot: usize, count_eviction: bool) -> Option<V> {
        self.unlink(slot);
        let node = self.nodes[slot].take()?;
        if let Some(slots) = self.buckets.get_mut(&node.hash) {
            if let Some(pos) = slots.iter().position(|&s| s == slot) {
                slots.swap_remove(pos);
            }
            if slots.is_empty() {
                self.buckets.remove(&node.hash);
            }
        }
        self.free.push(slot);
        self.entries = self.entries.saturating_sub(1);
        self.current_bytes = self.current_bytes.saturating_sub(node.weight_bytes);
        if count_eviction {
            self.evictions += 1;
        }
        Some(node.value)
    }

    fn evict_until(&mut self, target_max_bytes: usize, target_max_entries: usize) {
        while (self.current_bytes > target_max_bytes || self.entries > target_max_entries)
            && let Some(slot) = self.tail
        {
            if self.remove_slot(slot, true).is_none() {
                break;
            }
        }
    }
}

impl<K, V: Clone> ByteWeightedLruCache<K, V> {
    pub fn get_by(&mut self, hash: u64, matches: impl FnMut(&K) -> bool) -> Option<V> {
        self.get_by_ref(hash, matches).cloned()
    }
}

impl<K: Eq + Hash, V> ByteWeightedLruCache<K, V> {
    pub fn get<Q>(&mut self, key: &Q) -> Option<&V>
    where
        K: Borrow<Q>,
        Q: Hash + Eq + ?Sized,
    {
        let hash = self.hasher.hash_one(key);
        self.get_by_ref(hash, |candidate| candidate.borrow() == key)
    }

    pub fn insert(&mut self, key: K, value: V, weight_bytes: usize) -> bool {
        let hash = self.hasher.hash_one(&key);
        if let Some(slot) = self.find_slot(hash, |candidate| candidate == &key) {
            let weight = weight_bytes.max(1);
            if weight > self.max_bytes {
                self.rejected_oversized += 1;
                return false;
            }
            self.move_to_front(slot);
            let old_weight = {
                let node = self.nodes[slot].as_mut().expect("existing slot");
                node.value = value;
                std::mem::replace(&mut node.weight_bytes, weight)
            };
            self.current_bytes = self.current_bytes.saturating_sub(old_weight).saturating_add(weight);
            self.evict_until(self.max_bytes, self.max_entries);
            self.peak_bytes = self.peak_bytes.max(self.current_bytes);
            return true;
        }
        self.insert_by(hash, key, value, weight_bytes, |_| false)
    }
}

/// Declares a process-wide `OnceLock<Mutex<ByteWeightedLruCache<K, V>>>` along with its
/// public `stats`, `byte_stats`, and `clear` helpers.
#[macro_export]
macro_rules! define_byte_cache {
    (
        cache: $cache_fn:ident($key:ty, $val:ty, $cap:expr, $max_bytes:expr),
        stats: $stats_fn:ident,
        byte_stats: $byte_stats_fn:ident,
        clear: $clear_fn:ident $(,)?
    ) => {
        fn $cache_fn() -> &'static std::sync::Mutex<$crate::engine::byte_cache::ByteWeightedLruCache<$key, $val>> {
            static CACHE: std::sync::OnceLock<std::sync::Mutex<$crate::engine::byte_cache::ByteWeightedLruCache<$key, $val>>> = std::sync::OnceLock::new();
            CACHE.get_or_init(|| {
                std::sync::Mutex::new($crate::engine::byte_cache::ByteWeightedLruCache::new(
                    std::num::NonZeroUsize::new($cap).expect("non-zero capacity"),
                    std::num::NonZeroUsize::new($max_bytes).expect("non-zero byte budget"),
                ))
            })
        }

        pub fn $stats_fn() -> vibevalley_kit::cache::CacheStats {
            $cache_fn().lock().unwrap_or_else(|p| p.into_inner()).stats()
        }

        pub fn $byte_stats_fn() -> $crate::engine::byte_cache::ByteCacheStats {
            $cache_fn().lock().unwrap_or_else(|p| p.into_inner()).byte_stats()
        }

        pub fn $clear_fn() {
            $cache_fn().lock().unwrap_or_else(|p| p.into_inner()).clear();
        }
    };
}

#[cfg(test)]
mod tests {
    use super::*;

    fn nz(n: usize) -> NonZeroUsize {
        NonZeroUsize::new(n).expect("non-zero")
    }

    #[test]
    fn byte_budget_evicts_lru_before_entry_cap_and_tracks_peak_bytes() {
        let mut cache: ByteWeightedLruCache<String, usize> = ByteWeightedLruCache::new(nz(64), nz(1_000));
        assert!(cache.insert("a".into(), 1, 450));
        assert!(cache.insert("b".into(), 2, 450));
        assert_eq!(cache.current_bytes(), 900);
        // Touch "a" so "b" becomes LRU.
        assert_eq!(cache.get("a"), Some(&1));

        // Adding 400B exceeds 1000B budget -> evicts "b" (450B), keeping "a" + "c" = 850B.
        assert!(cache.insert("c".into(), 3, 400));
        assert_eq!(cache.get("b"), None);
        assert_eq!(cache.get("a"), Some(&1));
        assert_eq!(cache.get("c"), Some(&3));
        assert_eq!(cache.current_bytes(), 850);

        let st = cache.byte_stats();
        assert_eq!(st.entries, 2);
        assert_eq!(st.evictions, 1);
        assert_eq!(st.peak_bytes, 900);
        assert_eq!(st.hits, 3);
        assert_eq!(st.misses, 1);
    }

    #[test]
    fn oversized_entry_rejected_without_evicting_warm_set() {
        let mut cache: ByteWeightedLruCache<String, usize> = ByteWeightedLruCache::new(nz(8), nz(1_024));
        assert!(cache.insert("warm".into(), 7, 512));
        assert!(!cache.insert("giant".into(), 99, 2_048));
        assert_eq!(cache.get("warm"), Some(&7));
        assert_eq!(cache.current_bytes(), 512);
        assert_eq!(cache.byte_stats().rejected_oversized, 1);
        assert_eq!(cache.byte_stats().evictions, 0);
    }

    #[test]
    fn update_growth_evicts_older_entries_to_respect_budget() {
        let mut cache: ByteWeightedLruCache<String, usize> = ByteWeightedLruCache::new(nz(8), nz(1_000));
        assert!(cache.insert("old".into(), 1, 400));
        assert!(cache.insert("hot".into(), 2, 300));
        assert!(cache.insert("hot".into(), 22, 800));
        assert_eq!(cache.get("old"), None);
        assert_eq!(cache.get("hot"), Some(&22));
        assert_eq!(cache.current_bytes(), 800);
        assert_eq!(cache.byte_stats().evictions, 1);
    }

    #[test]
    fn digest_key_distinguishes_distinct_sources() {
        let (l1, d1) = digest_key("alpha");
        let (l2, d2) = digest_key("beta");
        assert_ne!((l1, d1), (l2, d2));
        assert_ne!(digest_hash(l1, &d1), digest_hash(l2, &d2));
    }

    #[test]
    fn entry_cap_evicts_even_when_byte_budget_has_headroom_and_clear_resets() {
        let mut cache: ByteWeightedLruCache<u32, u32> = ByteWeightedLruCache::new(nz(2), nz(100_000));
        assert!(cache.insert(1, 10, 100));
        assert!(cache.insert(2, 20, 100));
        assert!(cache.insert(3, 30, 100));
        assert_eq!(cache.len(), 2);
        assert_eq!(cache.current_bytes(), 200);
        assert_eq!(cache.get(&1), None);
        assert_eq!(cache.get(&2), Some(&20));
        assert_eq!(cache.get(&3), Some(&30));

        cache.clear();
        assert!(cache.is_empty());
        assert_eq!(cache.current_bytes(), 0);
        assert_eq!(cache.byte_stats().peak_bytes, 0);
        assert_eq!(cache.byte_stats().evictions, 0);
    }
}
