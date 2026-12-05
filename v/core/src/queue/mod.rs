//! Bounded in-memory concurrency queues and durable transactional outbox primitives.

pub mod batch;
pub mod job;
pub mod lane;
pub mod outbox;
pub mod stream;

pub use batch::{BatchCoalescer, BatchConfig, ThrottleGate};
pub use job::{Job, JobContext, QueueWorker};
pub use lane::{KeyedLane, LaneConfig, LaneError};
pub use outbox::{
    DEFAULT_OUTBOX_LEASE_MS, DeadLetterSummary, MemoryOutbox, OUTBOX_STATUS_DONE, OUTBOX_STATUS_FAILED, OUTBOX_STATUS_PENDING, OUTBOX_STATUS_PROCESSING,
    OutboxDeadLetter, OutboxDelivery, OutboxDispatcher, OutboxDispatcherConfig, OutboxError, OutboxItem, OutboxRetryPolicy, OutboxStatus, OutboxStore,
};
pub use stream::{BoundedSink, BoundedStream, DEFAULT_SUBSCRIPTION_CAPACITY, LagGuard, OverflowPolicy, Sink, SinkStats, SubscriptionRx, bounded_stream};
