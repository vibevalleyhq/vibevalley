//! Fluent transaction + per-key lock + bounded CAS retry builder (`kit::db::tx`).

use std::future::Future;
use std::hash::Hash;
use std::marker::PhantomData;
use std::sync::Arc;

use parking_lot::Mutex;

use super::hook::PostCommitHooks;
use v_core::core::DirtyMask;
use v_core::events::{Event, EventBus};
use v_core::sync::KeyLock;
use v_core::task::TaskGroup;

/// Owned, non-`Clone` transaction handle passed to [`TxBuilder::run`], [`TxBuilder::execute`],
/// and [`EventTxBuilder::run`].
///
/// Holding an owned `TxContext<Tx>` eliminates higher-ranked `'tx` lifetimes so `move |tx| async move { ... }`
/// closures are natively `Send` inside `tokio::spawn`, `async_trait`, and `Box::pin` without any `*_boxed`
/// shims. Do not move `TxContext` into a detached background task that outlives the transaction closure.
pub struct TxContext<Tx> {
    conn: Arc<Tx>,
    hooks: Arc<Mutex<PostCommitHooks>>,
}

impl<Tx> TxContext<Tx> {
    /// Returns a shared reference to the underlying database transaction connection.
    pub fn conn(&self) -> &Tx {
        &self.conn
    }

    /// Accumulates `mask` into the transaction's post-commit dirty set.
    pub fn mark_dirty(&self, mask: DirtyMask) {
        self.hooks.lock().mark_dirty(mask);
    }

    /// Schedules `cb` to run in FIFO order ONLY after the surrounding transaction commits.
    pub fn on_commit<F>(&self, cb: F)
    where
        F: FnOnce() + Send + 'static,
    {
        self.hooks.lock().on_commit(cb);
    }

    /// Records a typed domain event to be returned via [`EventTxBuilder::run`] ONLY after commit succeeds.
    pub fn emit<Ev: Send + 'static>(&self, event: Ev) {
        self.hooks.lock().emit(event);
    }

    /// Records multiple typed domain events in exact iteration order for post-commit delivery.
    pub fn emit_all<Ev: Send + 'static>(&self, events: impl IntoIterator<Item = Ev>) {
        self.hooks.lock().emit_all(events);
    }

    /// Schedules `event` to be emitted onto `bus` (tracked by `task`) ONLY after commit succeeds.
    pub fn dispatch_after_commit<Ev: Event>(&self, bus: EventBus, task: TaskGroup, event: Ev) {
        self.hooks.lock().dispatch_after_commit(bus, task, event);
    }
}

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
/// ```ignore
/// v_db::tx(&self.db)
///     .locked(&self.locks, key)
///     .attempts(5)
///     .retry_if(|e: &MyErr| e.is_conflict())
///     .run(move |tx| async move {
///         let row = repo.get_in_tx(tx.conn(), &id).await?;
///         tx.mark_dirty(DirtyMask::bit(0));
///         Ok(row)
///     })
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

    /// Collects typed post-commit domain events `Ev` recorded via `tx.emit(ev)` and returns
    /// them alongside `(value, dirty_mask, events)` ONLY after commit succeeds.
    pub fn with_events<Ev: Send + 'static>(self) -> EventTxBuilder<'a, B, Ev, K, P> {
        EventTxBuilder {
            inner: self,
            _event: PhantomData,
        }
    }
}

impl<'a, B, K, P> TxBuilder<'a, B, K, P>
where
    B: TxBackend,
    K: Eq + Hash + Clone,
{
    async fn run_inner<T, E, F, Fut>(self, mut body: F) -> Result<(T, PostCommitHooks), E>
    where
        E: From<B::Error>,
        P: ConflictCheck<E>,
        F: FnMut(TxContext<B::Tx>) -> Fut,
        Fut: Future<Output = Result<T, E>>,
    {
        let _guard = match self.lock {
            Some((locks, key)) => Some(locks.lock(key).await),
            None => None,
        };

        let limit = self.max_attempts.max(1);
        let mut attempt = 0usize;
        loop {
            let tx = match self.backend.begin().await {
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

            let tx_arc = Arc::new(tx);
            let hooks_arc = Arc::new(Mutex::new(PostCommitHooks::new()));
            let ctx = TxContext {
                conn: Arc::clone(&tx_arc),
                hooks: Arc::clone(&hooks_arc),
            };
            let body_res = body(ctx).await;
            let tx = Arc::try_unwrap(tx_arc).unwrap_or_else(|_| panic!("TxContext must not outlive its transaction closure"));
            let hooks = Arc::try_unwrap(hooks_arc)
                .unwrap_or_else(|_| panic!("TxContext must not outlive its transaction closure"))
                .into_inner();

            match body_res {
                Ok(value) => match self.backend.commit(tx).await {
                    Ok(()) => return Ok((value, hooks)),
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

    /// Runs `body` inside a transaction with [`TxContext`], retrying on conflict up to `attempts`.
    ///
    /// Hooks fire in FIFO order **only** after `commit` succeeds and are discarded on rollback or retry.
    pub async fn run<T, E, F, Fut>(self, body: F) -> Result<(T, DirtyMask), E>
    where
        E: From<B::Error>,
        P: ConflictCheck<E>,
        F: FnMut(TxContext<B::Tx>) -> Fut,
        Fut: Future<Output = Result<T, E>>,
    {
        let (value, hooks) = self.run_inner(body).await?;
        Ok((value, hooks.fire()))
    }

    /// Shorthand for transactions that do not need [`DirtyMask`] returned, returning `Result<T, E>` directly.
    pub async fn execute<T, E, F, Fut>(self, body: F) -> Result<T, E>
    where
        E: From<B::Error>,
        P: ConflictCheck<E>,
        F: FnMut(TxContext<B::Tx>) -> Fut,
        Fut: Future<Output = Result<T, E>>,
    {
        let (value, _) = self.run(body).await?;
        Ok(value)
    }
}

impl<'a, B, K> TxBuilder<'a, B, K, NeverConflict>
where
    B: TxBackend,
    K: Eq + Hash + Clone,
{
    /// Runs a single-attempt transaction (`FnOnce`) with full [`PostCommitHooks`] support.
    pub async fn run_once<T, E, F, Fut>(mut self, body: F) -> Result<(T, DirtyMask), E>
    where
        E: From<B::Error>,
        F: FnOnce(TxContext<B::Tx>) -> Fut,
        Fut: Future<Output = Result<T, E>>,
    {
        self.max_attempts = 1;
        let mut body = Some(body);
        self.run(move |ctx| (body.take().expect("single-attempt transaction invoked more than once"))(ctx))
            .await
    }

    /// Shorthand single-attempt transaction (`FnOnce`) returning `Result<T, E>` directly.
    pub async fn once<T, E, F, Fut>(self, body: F) -> Result<T, E>
    where
        E: From<B::Error>,
        F: FnOnce(TxContext<B::Tx>) -> Fut,
        Fut: Future<Output = Result<T, E>>,
    {
        let (value, _) = self.run_once(body).await?;
        Ok(value)
    }
}

/// Fluent transaction builder collecting typed post-commit domain events `Ev` via `tx.emit(ev)`.
pub struct EventTxBuilder<'a, B, Ev, K = (), P = NeverConflict> {
    inner: TxBuilder<'a, B, K, P>,
    _event: PhantomData<fn() -> Ev>,
}

impl<'a, B: TxBackend, Ev: Send + 'static, K, P> EventTxBuilder<'a, B, Ev, K, P> {
    /// Serializes execution under `locks.lock(key)` across all retry attempts.
    pub fn locked<K2: Eq + Hash + Clone>(self, locks: &'a KeyLock<K2>, key: K2) -> EventTxBuilder<'a, B, Ev, K2, P> {
        EventTxBuilder {
            inner: self.inner.locked(locks, key),
            _event: PhantomData,
        }
    }

    /// Sets the maximum number of attempts (clamped to `>= 1`).
    pub fn attempts(mut self, max_attempts: usize) -> Self {
        self.inner = self.inner.attempts(max_attempts);
        self
    }

    /// Configures a predicate identifying retryable domain errors.
    pub fn retry_if<E, F>(self, predicate: F) -> EventTxBuilder<'a, B, Ev, K, FnConflict<F>>
    where
        F: Fn(&E) -> bool,
    {
        EventTxBuilder {
            inner: self.inner.retry_if(predicate),
            _event: PhantomData,
        }
    }
}

impl<'a, B, Ev, K, P> EventTxBuilder<'a, B, Ev, K, P>
where
    B: TxBackend,
    Ev: Send + 'static,
    K: Eq + Hash + Clone,
{
    /// Runs `body` inside a transaction and returns `(value, dirty_mask, events)` ONLY after commit succeeds.
    ///
    /// Events emitted during rolled-back or retried attempts are automatically discarded and never leak.
    pub async fn run<T, E, F, Fut>(self, body: F) -> Result<(T, DirtyMask, Vec<Ev>), E>
    where
        E: From<B::Error>,
        P: ConflictCheck<E>,
        F: FnMut(TxContext<B::Tx>) -> Fut,
        Fut: Future<Output = Result<T, E>>,
    {
        let (value, hooks) = self.inner.run_inner(body).await?;
        let (dirty, events) = hooks.fire_with_events::<Ev>();
        Ok((value, dirty, events))
    }
}

#[cfg(test)]
mod tests {
    use std::pin::Pin;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    use parking_lot::Mutex;

    use super::*;
    use v_core::events::{Event, EventBus};
    use v_core::task::TaskGroup;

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

    #[derive(Debug, Clone, PartialEq, Eq)]
    enum DomainEvent {
        Attempt(usize),
        Finalized(&'static str),
    }

    impl Event for DomainEvent {
        const NAME: &'static str = "test.domain_event";
    }

    #[derive(Debug, Clone, PartialEq, Eq)]
    struct OtherEvent(u8);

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

    fn assert_send<F: Future + Send>(fut: F) -> F {
        fut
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
            .run(move |tx| {
                let br = br.clone();
                let hf = hf.clone();
                async move {
                    let n = br.fetch_add(1, Ordering::SeqCst);
                    tx.mark_dirty(DirtyMask::bit(2));
                    tx.on_commit(move || {
                        hf.fetch_add(1, Ordering::SeqCst);
                    });
                    if n == 0 {
                        return Err(DomainErr::DomainConflict);
                    }
                    Ok(n)
                }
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
        let tries = Arc::new(AtomicUsize::new(0));
        let tries_c = tries.clone();
        let err = tx(&backend)
            .attempts(4)
            .retry_if(|e: &DomainErr| matches!(e, DomainErr::DomainConflict))
            .execute(move |_tx| {
                let tries = tries_c.clone();
                async move {
                    tries.fetch_add(1, Ordering::SeqCst);
                    Err::<(), DomainErr>(DomainErr::Invalid)
                }
            })
            .await;
        assert_eq!(err, Err(DomainErr::Invalid));
        assert_eq!(tries.load(Ordering::SeqCst), 1);

        // Simple execute without lock/retry returns T directly.
        let simple: Result<usize, FakeDbErr> = tx(&backend).execute(move |tx| async move { Ok(*tx.conn() + 41) }).await;
        assert_eq!(simple, Ok(42));
    }

    #[tokio::test]
    async fn run_and_execute_are_natively_send_inside_spawn_and_box_pin() {
        let backend = Arc::new(FakeBackend::new(1));
        let locks = Arc::new(KeyLock::<String>::new());

        let b1 = Arc::clone(&backend);
        let l1 = Arc::clone(&locks);
        let (val, dirty) = tokio::spawn(async move {
            let tries = Arc::new(AtomicUsize::new(0));
            let fut = assert_send(
                tx(b1.as_ref())
                    .locked(l1.as_ref(), "issue-1".to_owned())
                    .attempts(4)
                    .retry_if(|e: &DomainErr| matches!(e, DomainErr::DomainConflict | DomainErr::Db(FakeDbErr::Conflict)))
                    .run(move |tx| {
                        let tries = Arc::clone(&tries);
                        async move {
                            let n = tries.fetch_add(1, Ordering::SeqCst);
                            tx.mark_dirty(DirtyMask::bit(0));
                            if n == 0 {
                                return Err(DomainErr::DomainConflict);
                            }
                            Ok(*tx.conn() + n)
                        }
                    }),
            );
            fut.await
        })
        .await
        .unwrap()
        .unwrap();

        assert_eq!(val, 3);
        assert_eq!(dirty, DirtyMask::bit(0));

        // Prove execute is also natively Send inside a Box::pin dyn-Send future.
        let b2 = Arc::clone(&backend);
        let l2 = Arc::clone(&locks);
        let boxed_dyn: Pin<Box<dyn Future<Output = Result<usize, FakeDbErr>> + Send>> = Box::pin(async move {
            assert_send(
                tx(b2.as_ref())
                    .locked(l2.as_ref(), "issue-2".to_owned())
                    .attempts(2)
                    .execute(move |tx| async move { Ok(*tx.conn() + 99) }),
            )
            .await
        });
        assert_eq!(boxed_dyn.await.unwrap(), 100);
    }

    #[tokio::test]
    async fn after_commit_events_never_leak_on_rollback_or_retry_and_preserve_order() {
        let backend = Arc::new(FakeBackend::new(1));
        let locks = Arc::new(KeyLock::<String>::new());
        let bus = EventBus::new();
        let tasks = TaskGroup::new();
        let bus_seen = Arc::new(Mutex::new(Vec::new()));

        let seen_c = Arc::clone(&bus_seen);
        bus.listen_sync::<DomainEvent, _>("capture", move |ev| {
            seen_c.lock().push(ev.clone());
        });

        let attempts = Arc::new(AtomicUsize::new(0));
        let (val, dirty, events) = assert_send(
            tx(backend.as_ref())
                .with_events::<DomainEvent>()
                .locked(locks.as_ref(), "note-42".to_owned())
                .attempts(5)
                .retry_if(|e: &DomainErr| matches!(e, DomainErr::DomainConflict | DomainErr::Db(FakeDbErr::Conflict)))
                .run({
                    let attempts = Arc::clone(&attempts);
                    let bus = bus.clone();
                    let tasks = tasks.clone();
                    move |tx| {
                        let attempts = Arc::clone(&attempts);
                        let bus = bus.clone();
                        let tasks = tasks.clone();
                        async move {
                            let n = attempts.fetch_add(1, Ordering::SeqCst);
                            tx.mark_dirty(DirtyMask::bit(3));
                            tx.emit(DomainEvent::Attempt(n));
                            tx.emit(OtherEvent(n as u8));
                            tx.dispatch_after_commit(bus, tasks, DomainEvent::Attempt(n));
                            if n == 0 {
                                // Domain rollback on attempt 0
                                return Err(DomainErr::DomainConflict);
                            }
                            tx.emit(DomainEvent::Finalized("ok"));
                            // Attempt 1 hits commit conflict (FakeBackend::new(1)), attempt 2 commits.
                            Ok(n)
                        }
                    }
                }),
        )
        .await
        .unwrap();

        assert_eq!(val, 2);
        assert_eq!(dirty, DirtyMask::bit(3));
        // Only events from winning attempt 2 are returned, in exact emission order.
        assert_eq!(events, vec![DomainEvent::Attempt(2), DomainEvent::Finalized("ok")]);

        // EventBus dispatch_after_commit only fired for winning attempt 2.
        assert!(tasks.shutdown(Duration::from_secs(2)).await);
        assert_eq!(*bus_seen.lock(), vec![DomainEvent::Attempt(2)]);

        // Rolled-back transaction returns Err and discards all staged events.
        let err = tx(backend.as_ref())
            .with_events::<DomainEvent>()
            .run(move |tx| async move {
                tx.emit(DomainEvent::Attempt(99));
                Err::<(), DomainErr>(DomainErr::Invalid)
            })
            .await;
        assert_eq!(err, Err(DomainErr::Invalid));
    }

    #[test]
    fn take_events_separates_event_types_and_preserves_order() {
        let mut hooks = PostCommitHooks::new();
        hooks.emit(DomainEvent::Attempt(1));
        hooks.emit(OtherEvent(7));
        hooks.emit(DomainEvent::Finalized("done"));
        hooks.emit(OtherEvent(8));

        assert_eq!(hooks.event_count(), 4);
        assert_eq!(hooks.event_count_of::<DomainEvent>(), 2);
        assert_eq!(hooks.event_count_of::<OtherEvent>(), 2);
        assert!(!hooks.is_empty());

        let domain = hooks.take_events::<DomainEvent>();
        assert_eq!(domain, vec![DomainEvent::Attempt(1), DomainEvent::Finalized("done")]);
        assert_eq!(hooks.event_count(), 2);

        let other = hooks.take_events::<OtherEvent>();
        assert_eq!(other, vec![OtherEvent(7), OtherEvent(8)]);
        assert!(hooks.is_empty());
    }
}
