//! Bounded sequence-numbered replay ring buffer paired with atomic live broadcast fan-out.

use std::collections::VecDeque;
use std::sync::Arc;

use tokio::sync::broadcast;

use crate::cache::IntoCapacity;
use crate::sync::Mutex;

/// Live receiver returned by [`ReplayHub::subscribe_from`] and [`ReplayHub::subscribe`].
pub type BroadcastReceiver<T> = broadcast::Receiver<T>;

/// Sequence-tagged item stored and broadcast by [`ReplayHub`].
pub type ReplayItem<T> = (u64, T);

struct ReplayState<T> {
    next_seq: u64,
    history: VecDeque<(u64, T)>,
    history_cap: usize,
    tx: broadcast::Sender<(u64, T)>,
}

/// Sequence-numbered event hub combining a bounded in-memory replay buffer with live broadcast fan-out.
///
/// Both [`ReplayHub::push`] and [`ReplayHub::subscribe_from`] coordinate under the same mutex so a
/// subscriber joining at `after_seq` observes every subsequent event with zero gaps and zero duplicates
/// across the replay-to-live handoff.
pub struct ReplayHub<T: Clone + Send + 'static> {
    inner: Arc<Mutex<ReplayState<T>>>,
}

impl<T: Clone + Send + 'static> Clone for ReplayHub<T> {
    fn clone(&self) -> Self {
        Self {
            inner: Arc::clone(&self.inner),
        }
    }
}

impl<T: Clone + Send + 'static> std::fmt::Debug for ReplayHub<T> {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        let state = self.inner.lock();
        f.debug_struct("ReplayHub")
            .field("latest_seq", &(state.next_seq - 1))
            .field("history_len", &state.history.len())
            .field("history_cap", &state.history_cap)
            .field("receivers", &state.tx.receiver_count())
            .finish()
    }
}

impl<T: Clone + Send + 'static> ReplayHub<T> {
    /// Creates a new replay hub retaining up to `history_cap` recent items and buffering up to
    /// `live_cap` unread items per live subscriber.
    pub fn new(history_cap: impl IntoCapacity, live_cap: impl IntoCapacity) -> Self {
        let history_cap = history_cap.into_capacity().get();
        let live_cap = live_cap.into_capacity().get();
        let (tx, _) = broadcast::channel(live_cap);
        Self {
            inner: Arc::new(Mutex::new(ReplayState {
                next_seq: 1,
                history: VecDeque::with_capacity(history_cap.min(1024)),
                history_cap,
                tx,
            })),
        }
    }

    /// Assigns the next monotonic 1-based sequence number, appends `(seq, item)` to the bounded
    /// ring buffer, and broadcasts it atomically under the hub lock.
    pub fn push(&self, item: T) -> u64 {
        let mut state = self.inner.lock();
        let seq = state.next_seq;
        state.next_seq = state.next_seq.saturating_add(1);
        if state.history.len() == state.history_cap {
            state.history.pop_front();
        }
        state.history.push_back((seq, item.clone()));
        let _ = state.tx.send((seq, item));
        seq
    }

    /// Atomically returns all buffered events with `seq > after_seq` together with a live
    /// [`BroadcastReceiver`] positioned immediately after the returned replay slice.
    pub fn subscribe_from(&self, after_seq: u64) -> (Vec<ReplayItem<T>>, BroadcastReceiver<ReplayItem<T>>) {
        let state = self.inner.lock();
        let replay = state.history.iter().filter(|(seq, _)| *seq > after_seq).cloned().collect();
        let rx = state.tx.subscribe();
        (replay, rx)
    }

    /// Subscribes to live events pushed after this call without replaying history.
    pub fn subscribe(&self) -> BroadcastReceiver<ReplayItem<T>> {
        self.inner.lock().tx.subscribe()
    }

    /// Returns a cloned snapshot of all currently buffered `(seq, item)` pairs in ascending order.
    pub fn snapshot(&self) -> Vec<ReplayItem<T>> {
        self.inner.lock().history.iter().cloned().collect()
    }

    /// Returns the most recently assigned sequence number (`0` before any item is pushed).
    pub fn latest_seq(&self) -> u64 {
        self.inner.lock().next_seq - 1
    }

    /// Empties the replay ring buffer while preserving monotonic sequence numbering.
    pub fn clear(&self) {
        self.inner.lock().history.clear();
    }

    /// Returns the number of active live broadcast subscribers.
    pub fn receiver_count(&self) -> usize {
        self.inner.lock().tx.receiver_count()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn push_assigns_monotonic_seq_bounds_history_and_replays_losslessly() {
        let hub = ReplayHub::<String>::new(3usize, 8usize);
        assert_eq!(hub.latest_seq(), 0);
        assert!(hub.snapshot().is_empty());

        assert_eq!(hub.push("e1".into()), 1);
        assert_eq!(hub.push("e2".into()), 2);
        assert_eq!(hub.push("e3".into()), 3);
        assert_eq!(hub.push("e4".into()), 4);
        assert_eq!(hub.latest_seq(), 4);

        // Ring buffer keeps the newest 3 items (seq 2..=4).
        assert_eq!(hub.snapshot(), vec![(2, "e2".to_owned()), (3, "e3".to_owned()), (4, "e4".to_owned())]);

        let (replay, mut rx) = hub.subscribe_from(2);
        assert_eq!(replay, vec![(3, "e3".to_owned()), (4, "e4".to_owned())]);
        assert_eq!(hub.receiver_count(), 1);

        assert_eq!(hub.push("e5".into()), 5);
        assert_eq!(rx.recv().await.unwrap(), (5, "e5".to_owned()));

        // Catching up from latest_seq returns empty replay and receives next live item.
        let (empty_replay, mut rx2) = hub.subscribe_from(hub.latest_seq());
        assert!(empty_replay.is_empty());
        assert_eq!(hub.push("e6".into()), 6);
        assert_eq!(rx2.recv().await.unwrap(), (6, "e6".to_owned()));
    }

    #[tokio::test]
    async fn clear_empties_history_and_preserves_monotonic_seq() {
        let hub = ReplayHub::<u32>::new(4usize, 4usize);
        assert_eq!(hub.push(10), 1);
        assert_eq!(hub.push(20), 2);
        hub.clear();
        assert!(hub.snapshot().is_empty());
        assert_eq!(hub.latest_seq(), 2);

        let (replay, mut rx) = hub.subscribe_from(0);
        assert!(replay.is_empty());
        assert_eq!(hub.push(30), 3);
        assert_eq!(rx.recv().await.unwrap(), (3, 30));
    }

    #[tokio::test]
    async fn concurrent_push_and_subscribe_from_has_zero_gaps_or_duplicates() {
        let hub = ReplayHub::<u64>::new(200usize, 200usize);
        let producer = hub.clone();
        let writer = tokio::spawn(async move {
            for i in 1..=100u64 {
                producer.push(i * 10);
                if i % 7 == 0 {
                    tokio::task::yield_now().await;
                }
            }
        });

        tokio::task::yield_now().await;
        let (replay, mut rx) = hub.subscribe_from(0);
        writer.await.unwrap();

        let mut seen = replay;
        while let Ok(item) = rx.try_recv() {
            seen.push(item);
        }

        let expected: Vec<(u64, u64)> = (1..=100u64).map(|i| (i, i * 10)).collect();
        assert_eq!(seen, expected);
    }
}
