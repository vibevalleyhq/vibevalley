//! Lookahead frame prefetch buffer migrated from `dolly-core-rs`.

use std::collections::{HashMap, HashSet};

/// Lookahead depth and byte budget policy matching `PrefetchPolicy` in Dolly Studio.
pub struct PrefetchPolicy;

impl PrefetchPolicy {
    pub const MAX_PLAYING_FRAMES: usize = 6;
    pub const MAX_IDLE_FRAMES: usize = 2;
    pub const BYTE_BUDGET: usize = 96 << 20;

    /// Maximum lookahead frames to retain for a `width` x `height` frame in the given playback state.
    pub fn capacity(width: u32, height: u32, playing: bool) -> usize {
        let frame_bytes = (width.max(1) as usize).saturating_mul(height.max(1) as usize).saturating_mul(4);
        let by_memory = (Self::BYTE_BUDGET / frame_bytes).max(1);
        let ceiling = if playing { Self::MAX_PLAYING_FRAMES } else { Self::MAX_IDLE_FRAMES };
        ceiling.min(by_memory)
    }
}

/// Generation-tracked, bounded cache of upcoming frames keyed by frame index.
#[derive(Debug)]
pub struct PrefetchBuffer<T> {
    entries: HashMap<i64, T>,
    order: Vec<i64>,
    in_flight: HashSet<i64>,
    generation: u64,
    pub hits: u64,
    pub misses: u64,
}

impl<T> Default for PrefetchBuffer<T> {
    fn default() -> Self {
        Self::new()
    }
}

impl<T> PrefetchBuffer<T> {
    pub fn new() -> Self {
        Self {
            entries: HashMap::new(),
            order: Vec::new(),
            in_flight: HashSet::new(),
            generation: 0,
            hits: 0,
            misses: 0,
        }
    }

    pub fn generation(&self) -> u64 {
        self.generation
    }

    /// Advances the generation counter and drops all cached frames and in-flight claims
    /// so prefetches from an earlier revision are rejected on completion.
    pub fn invalidate(&mut self) {
        self.generation = self.generation.wrapping_add(1);
        self.entries.clear();
        self.order.clear();
        self.in_flight.clear();
    }

    pub fn contains(&self, index: i64) -> bool {
        self.entries.contains_key(&index)
    }

    pub fn get(&self, index: i64) -> Option<&T> {
        self.entries.get(&index)
    }

    /// Consumes and returns the cached frame for `index`, updating `hits`/`misses` counters.
    pub fn take(&mut self, index: i64) -> Option<T> {
        match self.entries.remove(&index) {
            Some(frame) => {
                self.hits += 1;
                if let Some(pos) = self.order.iter().position(|&k| k == index) {
                    self.order.remove(pos);
                }
                Some(frame)
            }
            None => {
                self.misses += 1;
                None
            }
        }
    }

    /// Claims the earliest index in `allowed` not yet cached or in-flight, returning `(frame, generation)`.
    pub fn claim_next(&mut self, allowed: &[i64]) -> Option<(i64, u64)> {
        let next = allowed
            .iter()
            .copied()
            .find(|index| !self.entries.contains_key(index) && !self.in_flight.contains(index))?;
        self.in_flight.insert(next);
        Some((next, self.generation))
    }

    /// Releases an in-flight claim on error or cancellation when `expected_gen` still matches the current generation.
    pub fn unclaim(&mut self, frame: i64, expected_gen: u64) {
        if expected_gen == self.generation {
            self.in_flight.remove(&frame);
        }
    }

    /// Stores `frame` for `index` only when `expected_gen` matches the current generation
    /// and `index` is in `allowed`, then trims entries outside `allowed`.
    pub fn store(&mut self, frame: T, index: i64, expected_gen: u64, allowed: &[i64]) -> bool {
        if expected_gen != self.generation {
            return false;
        }
        self.in_flight.remove(&index);
        if !allowed.contains(&index) {
            return false;
        }
        self.entries.insert(index, frame);
        self.trim(allowed);
        true
    }

    /// Drops every cached frame and in-flight claim whose index is not in `allowed`, ordering `indices()` by `allowed`.
    pub fn trim(&mut self, allowed: &[i64]) {
        if self.entries.is_empty() && self.in_flight.is_empty() {
            self.order.clear();
            return;
        }
        let keep: HashSet<i64> = allowed.iter().copied().collect();
        self.entries.retain(|k, _| keep.contains(k));
        self.in_flight.retain(|k| keep.contains(k));

        let mut next_order = Vec::with_capacity(self.entries.len());
        let mut seen = HashSet::with_capacity(self.entries.len());
        for &index in allowed {
            if self.entries.contains_key(&index) && seen.insert(index) {
                next_order.push(index);
            }
        }
        self.order = next_order;
    }

    /// Returns the earliest index in `allowed` not yet cached, or `None` if full.
    pub fn next_missing(&self, allowed: &[i64]) -> Option<i64> {
        allowed.iter().copied().find(|index| !self.entries.contains_key(index))
    }

    pub fn len(&self) -> usize {
        self.entries.len()
    }

    pub fn is_empty(&self) -> bool {
        self.entries.is_empty()
    }

    pub fn indices(&self) -> Vec<i64> {
        self.order.clone()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn policy_scales_capacity_between_1080p_and_4k() {
        assert_eq!(PrefetchPolicy::capacity(1920, 1080, true), 6);
        assert_eq!(PrefetchPolicy::capacity(1920, 1080, false), 2);
        assert_eq!(PrefetchPolicy::capacity(2560, 1440, true), 6);
        assert_eq!(PrefetchPolicy::capacity(3840, 2160, true), 3);
        assert_eq!(PrefetchPolicy::capacity(3840, 2160, false), 2);
    }

    #[test]
    fn generation_invalidation_rejects_stale_stores() {
        let mut buf = PrefetchBuffer::new();
        let gen0 = buf.generation();
        assert!(buf.store("f1", 1, gen0, &[1, 2, 3]));
        assert!(buf.contains(1));

        buf.invalidate();
        let gen1 = buf.generation();
        assert_ne!(gen0, gen1);
        assert!(buf.is_empty());
        assert!(!buf.store("stale", 2, gen0, &[1, 2, 3]));
        assert!(buf.store("fresh", 2, gen1, &[1, 2, 3]));
        assert_eq!(buf.get(2), Some(&"fresh"));
    }

    #[test]
    fn trim_and_take_preserve_window_order_and_track_hits_misses() {
        let mut buf = PrefetchBuffer::new();
        let g = buf.generation();
        let window = [10, 11, 12, 13];
        assert!(buf.store("a", 12, g, &window));
        assert!(buf.store("b", 10, g, &window));
        assert!(buf.store("c", 11, g, &window));
        assert!(!buf.store("outside", 99, g, &window));
        assert_eq!(buf.indices(), vec![10, 11, 12]);
        assert_eq!(buf.next_missing(&window), Some(13));

        buf.trim(&[11, 12, 13]);
        assert_eq!(buf.len(), 2);
        assert!(!buf.contains(10));
        assert_eq!(buf.indices(), vec![11, 12]);

        assert_eq!(buf.take(999), None);
        assert_eq!(buf.take(11), Some("c"));
        assert_eq!(buf.hits, 1);
        assert_eq!(buf.misses, 1);
        assert_eq!(buf.indices(), vec![12]);
    }

    #[test]
    fn claim_next_and_unclaim_prevent_duplicate_worker_renders() {
        let mut buf = PrefetchBuffer::new();
        let window = [5, 6, 7];

        let c1 = buf.claim_next(&window).expect("worker 1 claims 5");
        let c2 = buf.claim_next(&window).expect("worker 2 claims 6");
        let c3 = buf.claim_next(&window).expect("worker 3 claims 7");
        assert_eq!(c1.0, 5);
        assert_eq!(c2.0, 6);
        assert_eq!(c3.0, 7);
        assert_eq!(buf.claim_next(&window), None);

        buf.unclaim(6, c2.1);
        assert_eq!(buf.claim_next(&window), Some((6, c2.1)));

        assert!(buf.store("f5", 5, c1.1, &window));
        assert!(!buf.in_flight.contains(&5));
        assert_eq!(buf.claim_next(&window), None);

        buf.trim(&[6, 7, 8]);
        assert!(buf.in_flight.contains(&6));
        assert!(buf.in_flight.contains(&7));
        assert_eq!(buf.claim_next(&[6, 7, 8]), Some((8, c1.1)));

        buf.invalidate();
        let c_fresh = buf.claim_next(&[6]).expect("reclaim after invalidate");
        assert_ne!(c_fresh.1, c2.1);
        buf.unclaim(6, c2.1);
        assert_eq!(buf.claim_next(&[6]), None);
    }
}
