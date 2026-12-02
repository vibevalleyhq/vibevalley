//! Strict byte-weighted O(1) LRU cache for bounded memory budgets.

use std::borrow::Borrow;
use std::collections::HashMap;
use std::collections::hash_map::RandomState;
use std::hash::{BuildHasher as _, Hash};

/// Diagnostics for [`ByteWeightedCache`].
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct ByteCacheStats {
    pub entries: usize,
    pub current_bytes: usize,
    pub max_bytes: usize,
    pub peak_bytes: usize,
    pub hits: u64,
    pub misses: u64,
    pub evictions: u64,
    pub rejected_oversized: u64,
}

/// Result of inserting an entry into [`ByteWeightedCache`].
#[derive(Debug, PartialEq, Eq)]
pub enum InsertOutcome<V> {
    Inserted {
        evicted_count: usize,
        evicted_bytes: usize,
    },
    Updated {
        previous: V,
        evicted_count: usize,
        evicted_bytes: usize,
    },
    /// Rejected because the single entry's weight exceeds `max_bytes`.
    ExceedsBudget(V),
}

struct Node<K, V> {
    hash: u64,
    key: K,
    value: V,
    weight_bytes: usize,
    prev: Option<usize>,
    next: Option<usize>,
}

/// O(1) LRU cache strictly bounded by a byte budget (`max_bytes`) and optional entry cap.
///
/// Unlike count-only LRU caches, evicts least-recently-used entries until
/// `current_bytes + weight_bytes <= max_bytes` and refuses single entries larger than
/// `max_bytes` so one oversized payload never wipes the warm working set.
pub struct ByteWeightedCache<K, V> {
    max_bytes: usize,
    max_entries: usize,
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

impl<K, V> ByteWeightedCache<K, V> {
    pub fn new(max_bytes: usize) -> Self {
        Self::with_limits(max_bytes, usize::MAX)
    }

    pub fn with_limits(max_bytes: usize, max_entries: usize) -> Self {
        Self {
            max_bytes,
            max_entries,
            hasher: RandomState::new(),
            buckets: HashMap::new(),
            nodes: Vec::new(),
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

    pub fn stats(&self) -> ByteCacheStats {
        ByteCacheStats {
            entries: self.entries,
            current_bytes: self.current_bytes,
            max_bytes: self.max_bytes,
            peak_bytes: self.peak_bytes,
            hits: self.hits,
            misses: self.misses,
            evictions: self.evictions,
            rejected_oversized: self.rejected_oversized,
        }
    }

    pub fn clear(&mut self) {
        self.buckets.clear();
        self.nodes.clear();
        self.free.clear();
        self.head = None;
        self.tail = None;
        self.entries = 0;
        self.current_bytes = 0;
    }

    fn find_slot(&self, hash: u64, mut matches: impl FnMut(&K) -> bool) -> Option<usize> {
        self.buckets.get(&hash).and_then(|slots| {
            slots
                .iter()
                .copied()
                .find(|&slot| self.nodes[slot].as_ref().is_some_and(|node| matches(&node.key)))
        })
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

    fn remove_slot(&mut self, slot: usize, count_eviction: bool) -> Option<(V, usize)> {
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
        Some((node.value, node.weight_bytes))
    }

    fn evict_until(&mut self, target_max_bytes: usize, target_max_entries: usize) -> (usize, usize) {
        let mut evicted_count = 0usize;
        let mut evicted_bytes = 0usize;
        while (self.current_bytes > target_max_bytes || self.entries > target_max_entries)
            && let Some(slot) = self.tail
        {
            if let Some((_v, bytes)) = self.remove_slot(slot, true) {
                evicted_count += 1;
                evicted_bytes += bytes;
            } else {
                break;
            }
        }
        (evicted_count, evicted_bytes)
    }
}

impl<K: Eq + Hash, V> ByteWeightedCache<K, V> {
    pub fn get<Q>(&mut self, key: &Q) -> Option<&V>
    where
        K: Borrow<Q>,
        Q: Hash + Eq + ?Sized,
    {
        let hash = self.hasher.hash_one(key);
        if let Some(slot) = self.find_slot(hash, |candidate| candidate.borrow() == key) {
            self.hits += 1;
            self.move_to_front(slot);
            self.nodes[slot].as_ref().map(|node| &node.value)
        } else {
            self.misses += 1;
            None
        }
    }

    pub fn peek<Q>(&self, key: &Q) -> Option<&V>
    where
        K: Borrow<Q>,
        Q: Hash + Eq + ?Sized,
    {
        let hash = self.hasher.hash_one(key);
        let slot = self.find_slot(hash, |candidate| candidate.borrow() == key)?;
        self.nodes[slot].as_ref().map(|node| &node.value)
    }

    pub fn insert(&mut self, key: K, value: V, weight_bytes: usize) -> InsertOutcome<V> {
        if weight_bytes > self.max_bytes || self.max_entries == 0 {
            self.rejected_oversized += 1;
            return InsertOutcome::ExceedsBudget(value);
        }

        let hash = self.hasher.hash_one(&key);
        if let Some(slot) = self.find_slot(hash, |candidate| candidate == &key) {
            self.move_to_front(slot);
            let (previous, old_weight) = {
                let node = self.nodes[slot].as_mut().expect("existing slot");
                let prev = std::mem::replace(&mut node.value, value);
                let old_w = std::mem::replace(&mut node.weight_bytes, weight_bytes);
                (prev, old_w)
            };
            self.current_bytes = self.current_bytes.saturating_sub(old_weight).saturating_add(weight_bytes);
            let (evicted_count, evicted_bytes) = self.evict_until(self.max_bytes, self.max_entries);
            self.peak_bytes = self.peak_bytes.max(self.current_bytes);
            return InsertOutcome::Updated {
                previous,
                evicted_count,
                evicted_bytes,
            };
        }

        let byte_room = self.max_bytes.saturating_sub(weight_bytes);
        let entry_room = self.max_entries.saturating_sub(1);
        let (evicted_count, evicted_bytes) = self.evict_until(byte_room, entry_room);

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
            weight_bytes,
            prev: None,
            next: None,
        });
        self.buckets.entry(hash).or_default().push(slot);
        self.entries += 1;
        self.current_bytes = self.current_bytes.saturating_add(weight_bytes);
        self.peak_bytes = self.peak_bytes.max(self.current_bytes);
        self.push_front(slot);

        InsertOutcome::Inserted { evicted_count, evicted_bytes }
    }

    pub fn remove<Q>(&mut self, key: &Q) -> Option<V>
    where
        K: Borrow<Q>,
        Q: Hash + Eq + ?Sized,
    {
        let hash = self.hasher.hash_one(key);
        let slot = self.find_slot(hash, |candidate| candidate.borrow() == key)?;
        self.remove_slot(slot, false).map(|(v, _)| v)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn byte_budget_evicts_lru_entries_and_never_exceeds_max_bytes() {
        let mut cache: ByteWeightedCache<String, Vec<u8>> = ByteWeightedCache::new(1_000);
        assert_eq!(
            cache.insert("a".into(), vec![1; 400], 400),
            InsertOutcome::Inserted {
                evicted_count: 0,
                evicted_bytes: 0
            }
        );
        assert_eq!(
            cache.insert("b".into(), vec![2; 400], 400),
            InsertOutcome::Inserted {
                evicted_count: 0,
                evicted_bytes: 0
            }
        );
        // Touch "a" so "b" becomes LRU.
        assert!(cache.get("a").is_some());

        // Inserting 500 bytes must evict "b" (400B) so total becomes 900B <= 1000B.
        assert_eq!(
            cache.insert("c".into(), vec![3; 500], 500),
            InsertOutcome::Inserted {
                evicted_count: 1,
                evicted_bytes: 400
            }
        );
        assert!(cache.get("b").is_none());
        assert!(cache.get("a").is_some());
        assert!(cache.get("c").is_some());
        assert_eq!(cache.current_bytes(), 900);
        assert!(cache.stats().peak_bytes <= 1_000);
    }

    #[test]
    fn oversized_entry_is_rejected_without_evicting_warm_entries() {
        let mut cache: ByteWeightedCache<String, usize> = ByteWeightedCache::new(1_024);
        cache.insert("warm".into(), 42, 512);
        let outcome = cache.insert("huge".into(), 99, 2_048);
        assert_eq!(outcome, InsertOutcome::ExceedsBudget(99));
        assert_eq!(cache.get("warm"), Some(&42));
        assert_eq!(cache.current_bytes(), 512);
        assert_eq!(cache.stats().rejected_oversized, 1);
        assert_eq!(cache.stats().evictions, 0);
    }

    #[test]
    fn updating_existing_key_grows_weight_and_evicts_older_entries() {
        let mut cache: ByteWeightedCache<String, u32> = ByteWeightedCache::new(1_000);
        cache.insert("old".into(), 1, 400);
        cache.insert("hot".into(), 2, 300);
        assert_eq!(cache.current_bytes(), 700);

        let res = cache.insert("hot".into(), 3, 800);
        assert_eq!(
            res,
            InsertOutcome::Updated {
                previous: 2,
                evicted_count: 1,
                evicted_bytes: 400
            }
        );
        assert!(cache.peek("old").is_none());
        assert_eq!(cache.get("hot"), Some(&3));
        assert_eq!(cache.current_bytes(), 800);
    }
}
