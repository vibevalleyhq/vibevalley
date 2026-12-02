use std::num::NonZeroUsize;

use tokio::sync::broadcast;

/// Outcome of receiving from a [`Broadcaster`] subscription with structured lag logging.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RecvOutcome<T> {
    Item(T),
    Lagged(u64),
    Closed,
}

/// Explicit-capacity real-time fan-out channel (`laravel::broadcast` counterpart).
///
/// Sending when zero subscribers are attached is a no-op returning `0` rather than an error.
#[derive(Clone, Debug)]
pub struct Broadcaster<T: Clone + Send + 'static> {
    tx: broadcast::Sender<T>,
}

impl<T: Clone + Send + 'static> Broadcaster<T> {
    pub fn new(capacity: NonZeroUsize) -> Self {
        let (tx, _) = broadcast::channel(capacity.get());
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
}
