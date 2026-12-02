//! Real-time pub/sub fan-out (`Broadcaster`), backpressure stream sinks, and dirty-slice masks.

mod hub;

pub use crate::cache::IntoCapacity;
pub use crate::core::DirtyMask;
pub use crate::queue::stream::{
    BoundedSink, BoundedStream, DEFAULT_SUBSCRIPTION_CAPACITY, LagGuard, OverflowPolicy, Sink, SinkStats, SubscriptionRx, bounded_stream,
};
pub use hub::{Broadcaster, RecvOutcome, SubscribeLoop, bridge_to_mpsc, run_subscribe_loop, subscribe, subscribe_loop, subscribe_loop_resync};
