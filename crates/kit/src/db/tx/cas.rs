//! Optimistic-concurrency Unit-of-Work helpers combining sharded [`KeyLock`] serialization,
//! bounded CAS conflict retry, and commit-only [`PostCommitHooks`].

use std::future::Future;
use std::hash::Hash;

use super::hook::PostCommitHooks;
use super::runner::run_with_hooks;
use crate::core::DirtyMask;
use crate::sync::KeyLock;

/// Acquires `locks.lock(key)` once and retries `attempt_fn` up to `max_attempts` (clamped to `>= 1`)
/// whenever `attempt_fn` returns an `Err(e)` satisfying `is_conflict(&e)`.
///
/// Uses `FnMut(usize) -> Fut` rather than `AsyncFnMut` so callers inside `Box::pin(async move { ... })`
/// preserve concrete `Send` lifetimes across `.await` points.
pub async fn retry_cas_locked<K, T, E, F, Fut>(
    locks: &KeyLock<K>,
    key: K,
    max_attempts: usize,
    is_conflict: impl Fn(&E) -> bool,
    mut attempt_fn: F,
) -> Result<T, E>
where
    K: Eq + Hash + Clone,
    F: FnMut(usize) -> Fut,
    Fut: Future<Output = Result<T, E>>,
{
    let limit = max_attempts.max(1);
    let _guard = locks.lock(key).await;
    let mut attempt = 0usize;
    loop {
        match attempt_fn(attempt).await {
            Ok(val) => return Ok(val),
            Err(err) if attempt + 1 < limit && is_conflict(&err) => {
                attempt += 1;
            }
            Err(err) => return Err(err),
        }
    }
}

/// Executes a per-key locked transaction with automatic CAS retry and commit-only [`PostCommitHooks`].
#[allow(clippy::too_many_arguments)]
pub async fn run_cas_with_hooks<K, Tx, T, E, BeginFut, CommitFut, RollbackFut>(
    locks: &KeyLock<K>,
    key: K,
    max_attempts: usize,
    is_conflict: impl Fn(&E) -> bool,
    mut begin: impl FnMut() -> BeginFut,
    mut commit: impl FnMut(Tx) -> CommitFut,
    mut rollback: impl FnMut(Tx) -> RollbackFut,
    mut body: impl AsyncFnMut(&mut Tx, &mut PostCommitHooks) -> Result<T, E>,
) -> Result<(T, DirtyMask), E>
where
    K: Eq + Hash + Clone,
    BeginFut: Future<Output = Result<Tx, E>>,
    CommitFut: Future<Output = Result<(), E>>,
    RollbackFut: Future<Output = Result<(), E>>,
{
    let limit = max_attempts.max(1);
    let _guard = locks.lock(key).await;
    let mut attempt = 0usize;
    loop {
        match run_with_hooks(&mut begin, &mut commit, &mut rollback, &mut body).await {
            Ok(out) => return Ok(out),
            Err(err) if attempt + 1 < limit && is_conflict(&err) => {
                attempt += 1;
            }
            Err(err) => return Err(err),
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use super::*;

    #[derive(Debug, PartialEq, Eq)]
    enum DemoErr {
        Conflict,
        Fatal,
    }

    #[tokio::test]
    async fn run_cas_with_hooks_retries_conflicts_and_fires_hooks_once_on_commit() {
        let locks: KeyLock<String> = KeyLock::new();
        let tries = Arc::new(AtomicUsize::new(0));
        let hooks_fired = Arc::new(AtomicUsize::new(0));

        let t_ref = tries.clone();
        let h_ref = hooks_fired.clone();
        let (val, dirty) = run_cas_with_hooks(
            &locks,
            "issue-1".to_owned(),
            4,
            |e| *e == DemoErr::Conflict,
            || async { Ok::<_, DemoErr>(()) },
            |()| async { Ok(()) },
            |()| async { Ok(()) },
            async move |(), hooks| {
                let n = t_ref.fetch_add(1, Ordering::SeqCst);
                let h = h_ref.clone();
                hooks.mark_dirty(DirtyMask::bit(1));
                hooks.on_commit(move || {
                    h.fetch_add(1, Ordering::SeqCst);
                });
                if n < 2 { Err(DemoErr::Conflict) } else { Ok(n) }
            },
        )
        .await
        .unwrap();

        assert_eq!(val, 2);
        assert_eq!(dirty, DirtyMask::bit(1));
        assert_eq!(tries.load(Ordering::SeqCst), 3);
        assert_eq!(hooks_fired.load(Ordering::SeqCst), 1);

        let fatal_tries = Arc::new(AtomicUsize::new(0));
        let ft = fatal_tries.clone();
        let res = retry_cas_locked(
            &locks,
            "issue-1".to_owned(),
            5,
            |e| *e == DemoErr::Conflict,
            |_| {
                let ft = ft.clone();
                async move {
                    ft.fetch_add(1, Ordering::SeqCst);
                    Err::<(), _>(DemoErr::Fatal)
                }
            },
        )
        .await;
        assert_eq!(res, Err(DemoErr::Fatal));
        assert_eq!(fatal_tries.load(Ordering::SeqCst), 1);
    }
}
