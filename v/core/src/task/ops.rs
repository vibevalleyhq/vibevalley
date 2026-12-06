use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use tokio::sync::Semaphore;
use tokio::task::{JoinHandle, JoinSet};
use tokio::time::error::Elapsed;
use tracing::Instrument as _;
use tracing::instrument::WithSubscriber as _;

/// Sleeps for `duration` on the active Tokio timer driver (virtual-clock aware in tests).
pub async fn sleep(duration: Duration) {
    tokio::time::sleep(duration).await;
}

/// Yields execution back to the Tokio scheduler once.
pub async fn yield_now() {
    tokio::task::yield_now().await;
}

/// Awaits `future` for at most `duration`, returning `Err(Elapsed)` on timeout.
pub async fn timeout<F: Future>(duration: Duration, future: F) -> Result<F::Output, Elapsed> {
    tokio::time::timeout(duration, future).await
}

/// Spawns an async task on the ambient Tokio runtime (or shared `vibevalley-io` fallback),
/// propagating the active `tracing::Span`, subscriber, and task-local `trace_id`.
pub fn spawn<F>(future: F) -> JoinHandle<F::Output>
where
    F: Future + Send + 'static,
    F::Output: Send + 'static,
{
    super::trace_id::spawn_traced(future)
}

/// Runs blocking closure `f` on the ambient Tokio blocking pool (or shared `vibevalley-io` fallback),
/// propagating the active `tracing::Span` and subscriber.
pub fn spawn_blocking<F, R>(f: F) -> JoinHandle<R>
where
    F: FnOnce() -> R + Send + 'static,
    R: Send + 'static,
{
    super::trace_id::spawn_blocking_traced(f)
}

/// Runs blocking closure `f` on the Tokio blocking pool and returns its output directly,
/// propagating panics cleanly (matching [`map_bounded`]) without `JoinError` ceremony.
pub async fn blocking<F, R>(f: F) -> R
where
    F: FnOnce() -> R + Send + 'static,
    R: Send + 'static,
{
    match spawn_blocking(f).await {
        Ok(val) => val,
        Err(err) if err.is_panic() => std::panic::resume_unwind(err.into_panic()),
        Err(err) => panic!("blocking task cancelled unexpectedly: {err}"),
    }
}

/// Fallible counterpart to [`blocking`]: propagates panics, forwards `Result<R, E>` from `f`,
/// and maps unexpected runtime-shutdown cancellation through `on_shutdown`.
pub async fn try_blocking<F, R, E>(f: F, on_shutdown: impl FnOnce() -> E) -> Result<R, E>
where
    F: FnOnce() -> Result<R, E> + Send + 'static,
    R: Send + 'static,
    E: Send + 'static,
{
    match spawn_blocking(f).await {
        Ok(res) => res,
        Err(err) if err.is_panic() => std::panic::resume_unwind(err.into_panic()),
        Err(_) => Err(on_shutdown()),
    }
}

/// Maps `items` concurrently with at most `concurrency` tasks running at once on
/// [`crate::rt::current_or_global_handle`], preserving input order and active tracing spans.
pub async fn map_bounded<I, T, F, Fut, R>(concurrency: usize, items: I, mut f: F) -> Vec<R>
where
    I: IntoIterator<Item = T>,
    T: Send + 'static,
    F: FnMut(T) -> Fut,
    Fut: Future<Output = R> + Send + 'static,
    R: Send + 'static,
{
    let collected: Vec<T> = items.into_iter().collect();
    if collected.is_empty() {
        return Vec::new();
    }
    let sem = Arc::new(Semaphore::new(concurrency.max(1)));
    let handle = crate::rt::current_or_global_handle();
    let mut set = JoinSet::new();
    for (idx, item) in collected.into_iter().enumerate() {
        let sem = Arc::clone(&sem);
        let fut = f(item);
        set.spawn_on(
            async move {
                let _permit = sem.acquire_owned().await.expect("map_bounded semaphore never closed");
                (idx, fut.await)
            }
            .in_current_span()
            .with_current_subscriber(),
            &handle,
        );
    }

    let mut indexed = Vec::with_capacity(set.len());
    while let Some(joined) = set.join_next().await {
        match joined {
            Ok(pair) => indexed.push(pair),
            Err(err) if err.is_panic() => std::panic::resume_unwind(err.into_panic()),
            Err(_) => {}
        }
    }
    indexed.sort_by_key(|(idx, _)| *idx);
    indexed.into_iter().map(|(_, val)| val).collect()
}

/// Fallible counterpart to [`map_bounded`]: runs up to `concurrency` tasks at once, preserves
/// input order on success, and aborts remaining in-flight tasks on the first `Err`.
pub async fn try_map_bounded<I, T, F, Fut, R, E>(concurrency: usize, items: I, mut f: F) -> Result<Vec<R>, E>
where
    I: IntoIterator<Item = T>,
    T: Send + 'static,
    F: FnMut(T) -> Fut,
    Fut: Future<Output = Result<R, E>> + Send + 'static,
    R: Send + 'static,
    E: Send + 'static,
{
    let collected: Vec<T> = items.into_iter().collect();
    if collected.is_empty() {
        return Ok(Vec::new());
    }
    let sem = Arc::new(Semaphore::new(concurrency.max(1)));
    let handle = crate::rt::current_or_global_handle();
    let mut set = JoinSet::new();
    for (idx, item) in collected.into_iter().enumerate() {
        let sem = Arc::clone(&sem);
        let fut = f(item);
        set.spawn_on(
            async move {
                let _permit = sem.acquire_owned().await.expect("try_map_bounded semaphore never closed");
                (idx, fut.await)
            }
            .in_current_span()
            .with_current_subscriber(),
            &handle,
        );
    }

    let mut indexed = Vec::with_capacity(set.len());
    while let Some(joined) = set.join_next().await {
        match joined {
            Ok((idx, Ok(val))) => indexed.push((idx, val)),
            Ok((_, Err(err))) => {
                set.abort_all();
                return Err(err);
            }
            Err(err) if err.is_panic() => std::panic::resume_unwind(err.into_panic()),
            Err(_) => {}
        }
    }
    indexed.sort_by_key(|(idx, _)| *idx);
    Ok(indexed.into_iter().map(|(_, val)| val).collect())
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    use super::*;

    #[tokio::test(start_paused = true)]
    async fn map_bounded_caps_concurrency_and_preserves_input_order() {
        let active = Arc::new(AtomicUsize::new(0));
        let max_active = Arc::new(AtomicUsize::new(0));

        let out = map_bounded(2, 0..6usize, |idx| {
            let active = Arc::clone(&active);
            let max_active = Arc::clone(&max_active);
            async move {
                let now = active.fetch_add(1, Ordering::SeqCst) + 1;
                max_active.fetch_max(now, Ordering::SeqCst);
                sleep(Duration::from_secs((6 - idx) as u64)).await;
                active.fetch_sub(1, Ordering::SeqCst);
                idx * 10
            }
        })
        .await;

        assert_eq!(max_active.load(Ordering::SeqCst), 2);
        assert_eq!(out, vec![0, 10, 20, 30, 40, 50]);
    }

    #[tokio::test(start_paused = true)]
    async fn try_map_bounded_orders_ok_results_and_short_circuits_on_err() {
        let ok = try_map_bounded(3, [3usize, 1, 2], |n| async move {
            sleep(Duration::from_millis((n as u64) * 10)).await;
            Ok::<usize, &'static str>(n * 2)
        })
        .await
        .unwrap();
        assert_eq!(ok, vec![6, 2, 4]);

        let err = try_map_bounded(2, 0..5usize, |n| async move {
            if n == 2 {
                Err("boom")
            } else {
                sleep(Duration::from_secs(10)).await;
                Ok(n)
            }
        })
        .await;
        assert_eq!(err, Err("boom"));
    }

    #[tokio::test(start_paused = true)]
    async fn timeout_and_spawn_execute_cleanly() {
        let a = spawn(async { 21usize }).await.unwrap();
        let b = spawn_blocking(|| 21usize).await.unwrap();
        assert_eq!(a + b, 42);

        let timed_out = timeout(Duration::from_secs(1), sleep(Duration::from_secs(5))).await;
        assert!(timed_out.is_err());
    }

    #[tokio::test(start_paused = true)]
    async fn blocking_and_try_blocking_return_values_and_errors() {
        let sum = blocking(|| 20usize + 22).await;
        assert_eq!(sum, 42);

        let ok = try_blocking(|| Ok::<usize, &'static str>(7), || "shutdown").await;
        assert_eq!(ok, Ok(7));

        let err = try_blocking(|| Err::<usize, &'static str>("bad"), || "shutdown").await;
        assert_eq!(err, Err("bad"));
    }
}
