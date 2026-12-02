//! Lock-free read-mostly snapshot cell (`Snapshot<T>`), hiding `arc-swap` behind a narrow API.

use std::fmt;
use std::sync::Arc;

use arc_swap::{ArcSwap, Guard};

/// Zero-refcount borrow guard returned by [`Snapshot::load`].
pub type SnapshotGuard<T> = Guard<Arc<T>>;

/// Lock-free read-mostly snapshot of an immutable value `T`, updated via atomic swap or RCU.
pub struct Snapshot<T>(ArcSwap<T>);

impl<T> Snapshot<T> {
    /// Creates a new snapshot holding `value`.
    pub fn new(value: T) -> Self {
        Self(ArcSwap::from_pointee(value))
    }

    /// Creates a new snapshot from an existing `Arc<T>`.
    pub fn from_arc(arc: Arc<T>) -> Self {
        Self(ArcSwap::from(arc))
    }

    /// Returns a cloned `Arc<T>` of the current snapshot without locking.
    pub fn get(&self) -> Arc<T> {
        self.0.load_full()
    }

    /// Borrows the current snapshot without incrementing the reference count.
    pub fn load(&self) -> SnapshotGuard<T> {
        self.0.load()
    }

    /// Replaces the current snapshot with `value`.
    pub fn set(&self, value: T) {
        self.0.store(Arc::new(value));
    }

    /// Replaces the current snapshot with an already-allocated `Arc<T>`.
    pub fn set_arc(&self, arc: Arc<T>) {
        self.0.store(arc);
    }

    /// Atomically replaces the current snapshot with `value` and returns the previous snapshot.
    pub fn swap(&self, value: T) -> Arc<T> {
        self.0.swap(Arc::new(value))
    }

    /// Atomically updates the snapshot using a read-copy-update closure and returns the previous snapshot.
    pub fn rcu<F>(&self, mut f: F) -> Arc<T>
    where
        F: FnMut(&Arc<T>) -> T,
    {
        self.0.rcu(|current| Arc::new(f(current)))
    }
}

impl<T: Default> Default for Snapshot<T> {
    fn default() -> Self {
        Self::new(T::default())
    }
}

impl<T: fmt::Debug> fmt::Debug for Snapshot<T> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_tuple("Snapshot").field(&**self.load()).finish()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn snapshot_supports_get_load_set_swap_and_rcu() {
        let snap = Snapshot::new(vec![1u32, 2]);
        assert_eq!(*snap.get(), vec![1, 2]);
        assert_eq!(**snap.load(), vec![1, 2]);

        snap.set(vec![3]);
        assert_eq!(*snap.get(), vec![3]);

        let prev = snap.swap(vec![4, 5]);
        assert_eq!(*prev, vec![3]);
        assert_eq!(*snap.get(), vec![4, 5]);

        let before_rcu = snap.rcu(|cur| {
            let mut next = (**cur).clone();
            next.push(6);
            next
        });
        assert_eq!(*before_rcu, vec![4, 5]);
        assert_eq!(*snap.get(), vec![4, 5, 6]);
    }
}
