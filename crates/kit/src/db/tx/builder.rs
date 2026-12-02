//! Fluent transaction + per-key lock + bounded CAS retry builder (`kit::db::tx`).

use std::future::Future;
use std::hash::Hash;

use super::hook::PostCommitHooks;
use crate::core::DirtyMask;
use crate::sync::KeyLock;

/// Backend adapter implementing transaction lifecycle hooks for [`tx`].
pub trait TxBackend {
    type Tx;
    type Error;

    fn begin(&self) -> impl Future<Output = Result<Self::Tx, Self::Error>> + Send;
    fn commit(&self, tx: Self::Tx) -> impl Future<Output = Result<(), Self::Error>> + Send;
    fn rollback(&self, tx: Self::Tx) -> impl Future<Output = Result<(), Self::Error>> + Send;

    /// Returns `true` when a backend error represents a retryable optimistic-concurrency conflict.
    fn is_conflict(&self, _err: &Self::Error) -> bool {
        false
    }
}

/// Strategy checking whether a domain error `E` should trigger a CAS retry.
pub trait ConflictCheck<E> {
    fn is_conflict(&self, err: &E) -> bool;
}

/// Default conflict checker that never retries on domain errors (backend `TxBackend::is_conflict` still applies).
#[derive(Debug, Clone, Copy, Default)]
pub struct NeverConflict;

impl<E> ConflictCheck<E> for NeverConflict {
    fn is_conflict(&self, _err: &E) -> bool {
        false
    }
}

/// Predicate-backed conflict checker created by [`TxBuilder::retry_if`].
pub struct FnConflict<F>(F);

impl<E, F: Fn(&E) -> bool> ConflictCheck<E> for FnConflict<F> {
    fn is_conflict(&self, err: &E) -> bool {
        (self.0)(err)
    }
}

/// Starts a fluent transaction builder bound to `backend`.
///
/// Unifies `run_with_hooks`, `retry_cas_locked`, and `run_cas_with_hooks` without `Box::pin`:
/// ```ignore
/// vibevalley_kit::db::tx(&self.db)
///     .locked(&self.locks, key)
///     .attempts(5)
///     .retry_if(|e: &MyErr| e.is_conflict())
///     .run(async |tx, hooks| { ... })
///     .await
/// ```
pub fn tx<B: TxBackend>(backend: &B) -> TxBuilder<'_, B> {
    TxBuilder {
        backend,
        lock: None,
        max_attempts: 1,
        conflict: NeverConflict,
    }
}

/// Fluent transaction + CAS retry builder returned by [`tx`].
pub struct TxBuilder<'a, B, K = (), P = NeverConflict> {
    backend: &'a B,
    lock: Option<(&'a KeyLock<K>, K)>,
    max_attempts: usize,
    conflict: P,
}

impl<'a, B: TxBackend, K, P> TxBuilder<'a, B, K, P> {
    /// Serializes execution under `locks.lock(key)` across all retry attempts.
    pub fn locked<K2: Eq + Hash + Clone>(self, locks: &'a KeyLock<K2>, key: K2) -> TxBuilder<'a, B, K2, P> {
        TxBuilder {
            backend: self.backend,
            lock: Some((locks, key)),
            max_attempts: self.max_attempts,
            conflict: self.conflict,
        }
    }

    /// Sets the maximum number of attempts (clamped to `>= 1`).
    pub fn attempts(mut self, max_attempts: usize) -> Self {
        self.max_attempts = max_attempts.max(1);
        self
    }

    /// Configures a predicate identifying retryable domain errors.
    pub fn retry_if<E, F>(self, predicate: F) -> TxBuilder<'a, B, K, FnConflict<F>>
    where
        F: Fn(&E) -> bool,
    {
        TxBuilder {
            backend: self.backend,
            lock: self.lock,
            max_attempts: self.max_attempts,
            conflict: FnConflict(predicate),
        }
    }
}

impl<'a, B, K, P> TxBuilder<'a, B, K, P>
where
    B: TxBackend,
    K: Eq + Hash + Clone,
{
    /// Runs `body` inside a transaction with [`PostCommitHooks`], retrying on conflict up to `attempts`.
    ///
    /// Hooks fire in FIFO order **only** after `commit` succeeds and are discarded on rollback or retry.
    pub async fn run<T, E>(self, mut body: impl AsyncFnMut(&mut B::Tx, &mut PostCommitHooks) -> Result<T, E>) -> Result<(T, DirtyMask), E>
    where
        E: From<B::Error>,
        P: ConflictCheck<E>,
    {
        let _guard = match self.lock {
            Some((locks, key)) => Some(locks.lock(key).await),
            None => None,
        };

        let limit = self.max_attempts.max(1);
        let mut attempt = 0usize;
        loop {
            let mut tx = match self.backend.begin().await {
                Ok(tx) => tx,
                Err(db_err) => {
                    let backend_conflict = self.backend.is_conflict(&db_err);
                    let err = E::from(db_err);
                    if attempt + 1 < limit && (backend_conflict || self.conflict.is_conflict(&err)) {
                        attempt += 1;
                        continue;
                    }
                    return Err(err);
                }
            };

            let mut hooks = PostCommitHooks::new();
            match body(&mut tx, &mut hooks).await {
                Ok(value) => match self.backend.commit(tx).await {
                    Ok(()) => {
                        let dirty = hooks.fire();
                        return Ok((value, dirty));
                    }
                    Err(db_err) => {
                        hooks.discard();
                        let backend_conflict = self.backend.is_conflict(&db_err);
                        let err = E::from(db_err);
                        if attempt + 1 < limit && (backend_conflict || self.conflict.is_conflict(&err)) {
                            attempt += 1;
                            continue;
                        }
                        return Err(err);
                    }
                },
                Err(err) => {
                    hooks.discard();
                    let _ = self.backend.rollback(tx).await;
                    if attempt + 1 < limit && self.conflict.is_conflict(&err) {
                        attempt += 1;
                        continue;
                    }
                    return Err(err);
                }
            }
        }
    }

    /// Shorthand for transactions that do not need [`PostCommitHooks`], returning `Result<T, E>` directly.
    pub async fn execute<T, E>(self, mut body: impl AsyncFnMut(&mut B::Tx) -> Result<T, E>) -> Result<T, E>
    where
        E: From<B::Error>,
        P: ConflictCheck<E>,
    {
        let (value, _) = self.run(async |tx, _hooks| body(tx).await).await?;
        Ok(value)
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use super::*;

    #[derive(Debug, PartialEq, Eq)]
    enum FakeDbErr {
        Conflict,
    }

    #[derive(Debug, PartialEq, Eq)]
    enum DomainErr {
        Db(FakeDbErr),
        DomainConflict,
        Invalid,
    }

    impl From<FakeDbErr> for DomainErr {
        fn from(value: FakeDbErr) -> Self {
            Self::Db(value)
        }
    }

    struct FakeBackend {
        commits: AtomicUsize,
        rollbacks: AtomicUsize,
        fail_commits: AtomicUsize,
    }

    impl FakeBackend {
        fn new(fail_commits: usize) -> Self {
            Self {
                commits: AtomicUsize::new(0),
                rollbacks: AtomicUsize::new(0),
                fail_commits: AtomicUsize::new(fail_commits),
            }
        }
    }

    impl TxBackend for FakeBackend {
        type Tx = usize;
        type Error = FakeDbErr;

        async fn begin(&self) -> Result<Self::Tx, Self::Error> {
            Ok(1)
        }

        async fn commit(&self, _tx: Self::Tx) -> Result<(), Self::Error> {
            let rem = self.fail_commits.load(Ordering::SeqCst);
            if rem > 0 {
                self.fail_commits.fetch_sub(1, Ordering::SeqCst);
                return Err(FakeDbErr::Conflict);
            }
            self.commits.fetch_add(1, Ordering::SeqCst);
            Ok(())
        }

        async fn rollback(&self, _tx: Self::Tx) -> Result<(), Self::Error> {
            self.rollbacks.fetch_add(1, Ordering::SeqCst);
            Ok(())
        }

        fn is_conflict(&self, err: &Self::Error) -> bool {
            *err == FakeDbErr::Conflict
        }
    }

    #[tokio::test]
    async fn tx_builder_handles_locked_cas_retry_hooks_and_execute() {
        let backend = FakeBackend::new(1);
        let locks: KeyLock<String> = KeyLock::new();
        let hook_fires = Arc::new(AtomicUsize::new(0));
        let body_runs = Arc::new(AtomicUsize::new(0));

        let hf = hook_fires.clone();
        let br = body_runs.clone();
        let (val, dirty) = tx(&backend)
            .locked(&locks, "note-1".to_owned())
            .attempts(5)
            .retry_if(|e: &DomainErr| matches!(e, DomainErr::DomainConflict | DomainErr::Db(FakeDbErr::Conflict)))
            .run(async |_tx, hooks| {
                let n = br.fetch_add(1, Ordering::SeqCst);
                let h = hf.clone();
                hooks.mark_dirty(DirtyMask::bit(2));
                hooks.on_commit(move || {
                    h.fetch_add(1, Ordering::SeqCst);
                });
                if n == 0 {
                    return Err(DomainErr::DomainConflict);
                }
                Ok(n)
            })
            .await
            .unwrap();

        // Attempt 0: DomainConflict -> rollback; Attempt 1: commit conflict -> retry; Attempt 2: succeeds.
        assert_eq!(val, 2);
        assert_eq!(dirty, DirtyMask::bit(2));
        assert_eq!(body_runs.load(Ordering::SeqCst), 3);
        assert_eq!(backend.rollbacks.load(Ordering::SeqCst), 1);
        assert_eq!(backend.commits.load(Ordering::SeqCst), 1);
        assert_eq!(hook_fires.load(Ordering::SeqCst), 1);

        // Non-conflict error stops immediately without retrying.
        let mut tries = 0usize;
        let err = tx(&backend)
            .attempts(4)
            .retry_if(|e: &DomainErr| matches!(e, DomainErr::DomainConflict))
            .execute(async |_tx| {
                tries += 1;
                Err::<(), DomainErr>(DomainErr::Invalid)
            })
            .await;
        assert_eq!(err, Err(DomainErr::Invalid));
        assert_eq!(tries, 1);

        // Simple execute without lock/retry returns T directly.
        let simple: Result<usize, FakeDbErr> = tx(&backend).execute(async |tx_val| Ok(*tx_val + 41)).await;
        assert_eq!(simple, Ok(42));
    }
}
