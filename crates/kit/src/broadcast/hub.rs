use std::future::Future;
use std::pin::Pin;

use tokio::sync::{broadcast, mpsc};
use tracing::Instrument as _;

use crate::cache::IntoCapacity;
use crate::process::IntoCancelToken;
use crate::schedule::ScheduledHandle;
use crate::sync::CancellationToken;
use crate::task::TaskGroup;

/// Outcome of receiving from a [`Broadcaster`] subscription with structured lag logging.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RecvOutcome<T> {
    Item(T),
    Lagged(u64),
    Closed,
}

/// Runs a managed broadcast receive loop in-place with `biased` cancellation,
/// structured `tracing::warn!` on `RecvError::Lagged` (invoking `on_lagged`), and
/// clean exit on cancellation, `Closed`, or when `on_lagged` / `on_item` returns `false`.
pub async fn run_subscribe_loop<T, L, LFut, F, Fut>(
    channel_name: &'static str,
    mut rx: broadcast::Receiver<T>,
    cancel: CancellationToken,
    mut on_lagged: L,
    mut on_item: F,
) where
    T: Clone + Send + 'static,
    L: FnMut(u64) -> LFut,
    LFut: Future<Output = bool>,
    F: FnMut(T) -> Fut,
    Fut: Future<Output = bool>,
{
    loop {
        let recv_res = tokio::select! {
            biased;
            () = cancel.cancelled() => return,
            res = rx.recv() => res,
        };
        if cancel.is_cancelled() {
            return;
        }
        match recv_res {
            Ok(item) => {
                if !on_item(item).await {
                    return;
                }
            }
            Err(broadcast::error::RecvError::Lagged(skipped)) => {
                tracing::warn!(channel = channel_name, skipped, "kit.broadcast subscriber lagged");
                if !on_lagged(skipped).await {
                    return;
                }
            }
            Err(broadcast::error::RecvError::Closed) => return,
        }
    }
}

/// Bridges a `broadcast::Receiver<T>` into a bounded `mpsc::Receiver<T>` with
/// disconnect-on-full slow-consumer backpressure, `biased` cancellation, and structured
/// lag telemetry.
pub fn bridge_to_mpsc<T>(channel_name: &'static str, rx: broadcast::Receiver<T>, cancel: CancellationToken, capacity: usize) -> mpsc::Receiver<T>
where
    T: Clone + Send + 'static,
{
    let cap = capacity.max(1);
    let (tx, out) = mpsc::channel(cap);
    crate::task::spawn(async move {
        let tx_send = tx.clone();
        tokio::select! {
            biased;
            () = tx.closed() => {}
            () = run_subscribe_loop(
                channel_name,
                rx,
                cancel,
                |_| std::future::ready(true),
                move |item| {
                    let keep_going = match tx_send.try_send(item) {
                        Ok(()) => true,
                        Err(mpsc::error::TrySendError::Full(_)) => {
                            tracing::warn!(channel = channel_name, capacity = cap, "kit.broadcast bridge full; disconnecting slow consumer");
                            false
                        }
                        Err(mpsc::error::TrySendError::Closed(_)) => false,
                    };
                    std::future::ready(keep_going)
                },
            ) => {}
        }
    });
    out
}

/// Spawns a managed broadcast subscriber loop onto `task_group` with `biased` cancellation,
/// structured `tracing::warn!` on `RecvError::Lagged`, and clean exit on `Closed` or when
/// `handler` returns `false`.
pub fn subscribe_loop<T, F, Fut>(task_group: &TaskGroup, channel_name: &'static str, rx: broadcast::Receiver<T>, handler: F) -> ScheduledHandle
where
    T: Clone + Send + 'static,
    F: FnMut(T) -> Fut + Send + 'static,
    Fut: Future<Output = bool> + Send + 'static,
{
    subscribe_loop_resync(task_group, channel_name, rx, || async { true }, handler)
}

/// Spawns a managed broadcast subscriber loop onto `task_group` that runs `resync` once at
/// startup and again whenever `RecvError::Lagged` occurs, stopping cleanly on cancellation,
/// `Closed`, or when `resync` or `handler` returns `false`.
pub fn subscribe_loop_resync<T, R, RFut, F, Fut>(
    task_group: &TaskGroup,
    channel_name: &'static str,
    rx: broadcast::Receiver<T>,
    mut resync: R,
    handler: F,
) -> ScheduledHandle
where
    T: Clone + Send + 'static,
    R: FnMut() -> RFut + Send + 'static,
    RFut: Future<Output = bool> + Send + 'static,
    F: FnMut(T) -> Fut + Send + 'static,
    Fut: Future<Output = bool> + Send + 'static,
{
    let cancel = task_group.child_token();
    let task_cancel = cancel.clone();
    let span = tracing::debug_span!("kit.broadcast.subscribe", channel = channel_name);
    let handle = task_group.spawn_named(
        channel_name,
        async move {
            if task_cancel.is_cancelled() || !resync().await {
                return;
            }
            run_subscribe_loop(channel_name, rx, task_cancel, |_skipped| resync(), handler).await;
        }
        .instrument(span),
    );
    ScheduledHandle::from_parts(cancel, handle)
}

type LagFuture<'a> = Pin<Box<dyn Future<Output = bool> + Send + 'a>>;
type LagHandler<'a> = Box<dyn FnMut(u64) -> LagFuture<'a> + Send + 'a>;

fn any_cancelled(tokens: &[CancellationToken]) -> bool {
    tokens.iter().any(CancellationToken::is_cancelled)
}

fn wait_any_cancelled_boxed(tokens: &[CancellationToken]) -> Pin<Box<dyn Future<Output = ()> + Send + '_>> {
    Box::pin(async move {
        match tokens {
            [] => std::future::pending::<()>().await,
            [a] => a.cancelled().await,
            [a, b] => tokio::select! {
                biased;
                () = a.cancelled() => {}
                () = b.cancelled() => {}
            },
            [a, b, c] => tokio::select! {
                biased;
                () = a.cancelled() => {}
                () = b.cancelled() => {}
                () = c.cancelled() => {}
            },
            many => {
                let (left, right) = many.split_at(many.len() / 2);
                tokio::select! {
                    biased;
                    () = wait_any_cancelled_boxed(left) => {}
                    () = wait_any_cancelled_boxed(right) => {}
                }
            }
        }
    })
}

async fn wait_any_cancelled(tokens: &[CancellationToken]) {
    match tokens {
        [] => std::future::pending::<()>().await,
        [a] => a.cancelled().await,
        [a, b] => tokio::select! {
            biased;
            () = a.cancelled() => {}
            () = b.cancelled() => {}
        },
        [a, b, c] => tokio::select! {
            biased;
            () = a.cancelled() => {}
            () = b.cancelled() => {}
            () = c.cancelled() => {}
        },
        many => wait_any_cancelled_boxed(many).await,
    }
}

/// Fluent subscriber builder returned by [`subscribe`].
///
/// Supports zero, one, or multiple cancellation tokens (`.cancel(...)` / `.cancel_any(...)`),
/// optional lag callbacks (`.on_lag(...)` / `.on_lag_sync(...)`, defaulting to warn-and-continue),
/// and both sync (`.run_sync`) and async (`.run` / `.spawn_on`) item handlers.
pub struct SubscribeLoop<'a, T: Clone + Send + 'static> {
    channel: &'static str,
    rx: broadcast::Receiver<T>,
    cancels: Vec<CancellationToken>,
    on_lag: Option<LagHandler<'a>>,
}

/// Starts configuring a fluent broadcast subscriber loop for `rx`.
pub fn subscribe<T: Clone + Send + 'static>(channel: &'static str, rx: broadcast::Receiver<T>) -> SubscribeLoop<'static, T> {
    SubscribeLoop {
        channel,
        rx,
        cancels: Vec::new(),
        on_lag: None,
    }
}

impl<'a, T: Clone + Send + 'static> SubscribeLoop<'a, T> {
    /// Attaches a cancellation token (chainable to wait on multiple tokens).
    pub fn cancel(mut self, token: impl IntoCancelToken) -> Self {
        self.cancels.push(token.into_cancel_token());
        self
    }

    /// Attaches multiple cancellation tokens; cancelling any of them stops the loop.
    pub fn cancel_any(mut self, tokens: impl IntoIterator<Item = CancellationToken>) -> Self {
        self.cancels.extend(tokens);
        self
    }

    /// Registers a synchronous lag callback returning `true` to continue or `false` to stop.
    pub fn on_lag_sync<'b>(self, mut f: impl FnMut(u64) -> bool + Send + 'b) -> SubscribeLoop<'b, T> {
        SubscribeLoop {
            channel: self.channel,
            rx: self.rx,
            cancels: self.cancels,
            on_lag: Some(Box::new(move |skipped| Box::pin(std::future::ready(f(skipped))))),
        }
    }

    /// Registers an async lag callback returning `true` to continue or `false` to stop.
    pub fn on_lag<'b, F, Fut>(self, mut f: F) -> SubscribeLoop<'b, T>
    where
        F: FnMut(u64) -> Fut + Send + 'b,
        Fut: Future<Output = bool> + Send + 'b,
    {
        SubscribeLoop {
            channel: self.channel,
            rx: self.rx,
            cancels: self.cancels,
            on_lag: Some(Box::new(move |skipped| Box::pin(f(skipped)))),
        }
    }

    /// Runs the subscriber loop in-place with an async handler returning `true` to continue.
    pub async fn run<F, Fut>(mut self, mut on_item: F)
    where
        F: FnMut(T) -> Fut,
        Fut: Future<Output = bool>,
    {
        loop {
            if any_cancelled(&self.cancels) {
                return;
            }
            let recv_res = tokio::select! {
                biased;
                () = wait_any_cancelled(&self.cancels) => return,
                res = self.rx.recv() => res,
            };
            if any_cancelled(&self.cancels) {
                return;
            }
            match recv_res {
                Ok(item) => {
                    if !on_item(item).await {
                        return;
                    }
                }
                Err(broadcast::error::RecvError::Lagged(skipped)) => {
                    tracing::warn!(channel = self.channel, skipped, "kit.broadcast subscriber lagged");
                    if let Some(handler) = self.on_lag.as_mut()
                        && !handler(skipped).await
                    {
                        return;
                    }
                }
                Err(broadcast::error::RecvError::Closed) => return,
            }
        }
    }

    /// Runs the subscriber loop in-place with a synchronous handler returning `true` to continue.
    pub async fn run_sync(self, mut on_item: impl FnMut(T) -> bool) {
        self.run(move |item| std::future::ready(on_item(item))).await;
    }
}

impl<T: Clone + Send + 'static> SubscribeLoop<'static, T> {
    /// Spawns the configured subscriber loop onto `task_group`, returning a stoppable [`ScheduledHandle`].
    pub fn spawn_on<F, Fut>(mut self, task_group: &TaskGroup, on_item: F) -> ScheduledHandle
    where
        F: FnMut(T) -> Fut + Send + 'static,
        Fut: Future<Output = bool> + Send + 'static,
    {
        let cancel = task_group.child_token();
        self.cancels.push(cancel.clone());
        let channel = self.channel;
        let span = tracing::debug_span!("kit.broadcast.subscribe", channel);
        let handle = task_group.spawn_named(channel, self.run(on_item).instrument(span));
        ScheduledHandle::from_parts(cancel, handle)
    }
}

/// Explicit-capacity real-time fan-out channel (`laravel::broadcast` counterpart).
///
/// Sending when zero subscribers are attached is a no-op returning `0` rather than an error.
#[derive(Clone, Debug)]
pub struct Broadcaster<T: Clone + Send + 'static> {
    tx: broadcast::Sender<T>,
}

impl<T: Clone + Send + 'static> Broadcaster<T> {
    pub fn new(capacity: impl IntoCapacity) -> Self {
        let (tx, _) = broadcast::channel(capacity.into_capacity().get());
        Self { tx }
    }

    /// Broadcasts `item` to active receivers, returning the number of receivers that observed it (`0` if none).
    pub fn send(&self, item: T) -> usize {
        self.tx.send(item).unwrap_or(0)
    }

    pub fn subscribe(&self) -> broadcast::Receiver<T> {
        self.tx.subscribe()
    }

    pub fn receiver_count(&self) -> usize {
        self.tx.receiver_count()
    }

    /// Subscribes and spawns a managed subscriber loop onto `task_group`.
    pub fn subscribe_on<F, Fut>(&self, task_group: &TaskGroup, channel_name: &'static str, handler: F) -> ScheduledHandle
    where
        F: FnMut(T) -> Fut + Send + 'static,
        Fut: Future<Output = bool> + Send + 'static,
    {
        subscribe_loop(task_group, channel_name, self.subscribe(), handler)
    }

    /// Awaits the next broadcast frame, emitting a structured `tracing::warn!` if the receiver lagged.
    pub async fn recv_logged(rx: &mut broadcast::Receiver<T>, channel: &'static str) -> RecvOutcome<T> {
        match rx.recv().await {
            Ok(item) => RecvOutcome::Item(item),
            Err(broadcast::error::RecvError::Lagged(skipped)) => {
                tracing::warn!(channel, skipped, "kit.broadcast subscriber lagged");
                RecvOutcome::Lagged(skipped)
            }
            Err(broadcast::error::RecvError::Closed) => RecvOutcome::Closed,
        }
    }
}

#[cfg(test)]
mod tests {
    use std::num::NonZeroUsize;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use tokio::sync::Notify;

    use super::*;

    #[tokio::test]
    async fn broadcaster_handles_zero_subscribers_fanout_and_lag() {
        let hub = Broadcaster::<u32>::new(NonZeroUsize::new(2).unwrap());
        assert_eq!(hub.send(1), 0);

        let mut rx1 = hub.subscribe();
        let mut rx2 = hub.subscribe();
        assert_eq!(hub.receiver_count(), 2);
        assert_eq!(hub.send(10), 2);
        assert_eq!(Broadcaster::recv_logged(&mut rx1, "demo").await, RecvOutcome::Item(10));
        assert_eq!(Broadcaster::recv_logged(&mut rx2, "demo").await, RecvOutcome::Item(10));

        hub.send(20);
        hub.send(30);
        hub.send(40);
        assert_eq!(Broadcaster::recv_logged(&mut rx1, "demo").await, RecvOutcome::Lagged(1));
        assert_eq!(Broadcaster::recv_logged(&mut rx1, "demo").await, RecvOutcome::Item(30));
    }

    #[tokio::test]
    async fn subscribe_loop_resync_handles_boot_lag_and_stop() {
        let tasks = TaskGroup::new();
        let hub = Broadcaster::<u32>::new(NonZeroUsize::new(2).unwrap());
        let rx = hub.subscribe();

        // Overflow the 2-slot buffer before the task starts polling rx.
        hub.send(1);
        hub.send(2);
        hub.send(3);

        let resyncs = Arc::new(AtomicUsize::new(0));
        let seen = Arc::new(AtomicUsize::new(0));
        let done = Arc::new(Notify::new());

        let r_cnt = resyncs.clone();
        let s_cnt = seen.clone();
        let done_tx = done.clone();

        let sub = subscribe_loop_resync(
            &tasks,
            "demo.resync",
            rx,
            move || {
                let r_cnt = r_cnt.clone();
                async move {
                    r_cnt.fetch_add(1, Ordering::SeqCst);
                    true
                }
            },
            move |val| {
                let s_cnt = s_cnt.clone();
                let done_tx = done_tx.clone();
                async move {
                    s_cnt.fetch_add(val as usize, Ordering::SeqCst);
                    if val == 3 {
                        done_tx.notify_one();
                    }
                    true
                }
            },
        );

        done.notified().await;
        sub.stop().await;
        // 1 boot resync + 1 lag resync; items 2 + 3 = 5.
        assert_eq!(resyncs.load(Ordering::SeqCst), 2);
        assert_eq!(seen.load(Ordering::SeqCst), 5);
    }

    #[tokio::test]
    async fn fluent_subscribe_supports_into_capacity_multi_cancel_lag_and_sync_handler() {
        let hub = Broadcaster::<u32>::new(2usize);
        let rx = hub.subscribe();
        hub.send(1);
        hub.send(2);
        hub.send(3); // causes lag of 1

        let c1 = CancellationToken::new();
        let c2 = CancellationToken::new();
        let mut lagged = 0u64;
        let mut items = Vec::new();

        let c2_trigger = c2.clone();
        subscribe("demo.fluent", rx)
            .cancel(&c1)
            .cancel(&c2)
            .on_lag_sync(|skipped| {
                lagged += skipped;
                true
            })
            .run_sync(|item| {
                items.push(item);
                if item == 3 {
                    c2_trigger.cancel();
                }
                true
            })
            .await;

        assert_eq!(lagged, 1);
        assert_eq!(items, vec![2, 3]);
    }
}
