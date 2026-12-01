use std::future::Future;

use tokio::task::JoinHandle;
use tracing::Instrument as _;
use tracing::instrument::WithSubscriber as _;

tokio::task_local! {
    static CURRENT_TRACE_ID: String;
}

/// Runs `f` with `trace_id` bound to the current Tokio task-local trace context.
pub async fn with_trace_id<F: Future>(trace_id: String, f: F) -> F::Output {
    CURRENT_TRACE_ID.scope(trace_id, f).await
}

/// Returns the active task-local trace id if running inside [`with_trace_id`].
pub fn current_trace_id() -> Option<String> {
    CURRENT_TRACE_ID.try_with(Clone::clone).ok().filter(|s| !s.is_empty())
}

/// Spawns an async future on the ambient Tokio runtime (or shared `vibevalley-io` fallback),
/// preserving the active [`tracing::Span`], subscriber, and task-local trace id.
pub fn spawn_traced<F>(f: F) -> JoinHandle<F::Output>
where
    F: Future + Send + 'static,
    F::Output: Send + 'static,
{
    let trace_id = current_trace_id();
    let traced = async move {
        match trace_id {
            Some(id) => with_trace_id(id, f).await,
            None => f.await,
        }
    };
    crate::rt::current_or_global_handle().spawn(traced.in_current_span().with_current_subscriber())
}

/// Spawns a blocking closure on the ambient Tokio runtime (or shared `vibevalley-io` fallback),
/// preserving the active [`tracing::Span`] and subscriber.
pub fn spawn_blocking_traced<F, R>(f: F) -> JoinHandle<R>
where
    F: FnOnce() -> R + Send + 'static,
    R: Send + 'static,
{
    let dispatch = tracing::dispatcher::get_default(|d| d.clone());
    let span = tracing::Span::current();
    crate::rt::current_or_global_handle().spawn_blocking(move || tracing::dispatcher::with_default(&dispatch, || span.in_scope(f)))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn traced_spawns_complete_and_return_values() {
        let a = spawn_traced(async { 21usize }).await.unwrap();
        let b = spawn_blocking_traced(|| 21usize).await.unwrap();
        assert_eq!(a + b, 42);
    }
}
