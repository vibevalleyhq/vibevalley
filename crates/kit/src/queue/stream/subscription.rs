use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use serde::Serialize;
use serde_json::Value;
use tokio::sync::mpsc;
use tokio_util::sync::CancellationToken;

/// Default bounded capacity for an active subscription [`Sink`].
pub const DEFAULT_SUBSCRIPTION_CAPACITY: usize = 256;

/// Bounded receiver carrying serialized JSON events for one subscription.
pub type SubscriptionRx = mpsc::Receiver<Value>;

/// Where a subscription's events go; ends when the subscriber stops (`stopped`),
/// the consumer falls behind the bounded buffer, or the opener drops it.
pub struct Sink {
    pub events: mpsc::Sender<Value>,
    /// Cancelled once the subscriber has stopped or was disconnected for backpressure.
    pub stop: CancellationToken,
    capacity: usize,
    slow_disconnects: Arc<AtomicU64>,
}

impl Sink {
    /// Creates a bounded subscription sink and its matching receiver.
    pub fn new(capacity: usize, stop: CancellationToken) -> (Self, SubscriptionRx) {
        let cap = capacity.max(1);
        let (events, rx) = mpsc::channel(cap);
        (
            Self {
                events,
                stop,
                capacity: cap,
                slow_disconnects: Arc::new(AtomicU64::new(0)),
            },
            rx,
        )
    }

    /// Creates a subscription sink with [`DEFAULT_SUBSCRIPTION_CAPACITY`].
    pub fn with_default_capacity(stop: CancellationToken) -> (Self, SubscriptionRx) {
        Self::new(DEFAULT_SUBSCRIPTION_CAPACITY, stop)
    }

    pub fn stopped(&self) -> bool {
        self.stop.is_cancelled()
    }

    /// Count of slow-consumer overflow disconnects observed on this sink.
    pub fn slow_disconnects(&self) -> u64 {
        self.slow_disconnects.load(Ordering::Acquire)
    }

    /// Sends one serialized event without blocking; returns `false` once nobody
    /// listens or when the bounded buffer fills (cancelling `stop` so the slow
    /// consumer disconnects and reconnects cleanly).
    pub fn send<T: Serialize>(&self, event: &T) -> bool {
        if self.stopped() {
            return false;
        }
        let Ok(value) = serde_json::to_value(event) else {
            return false;
        };
        match self.events.try_send(value) {
            Ok(()) => true,
            Err(mpsc::error::TrySendError::Full(_)) => {
                self.slow_disconnects.fetch_add(1, Ordering::AcqRel);
                tracing::warn!(capacity = self.capacity, "subscription sink full; disconnecting slow consumer");
                self.stop.cancel();
                false
            }
            Err(mpsc::error::TrySendError::Closed(_)) => {
                self.stop.cancel();
                false
            }
        }
    }
}
