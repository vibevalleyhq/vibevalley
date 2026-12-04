//! Internal Rust port of `@mossai/mosslive`: MOSS Live client-side delegation SDK.
//!
//! Provides the typed [`DelegationBridge`], [`TaskRunner`] executor contract,
//! progress sanitization/deduplication ([`ProgressSink`], [`MarkedProgressParser`]),
//! WebSocket helpers ([`attach_delegation`], [`connect_live`]), and adapter contract
//! verification utilities ([`testing`]).

mod bridge;
mod connect;
mod error;
mod progress;
mod protocol;
pub mod testing;

pub use bridge::{
    BoxFuture, BridgeStats, DelegationBridge, ErrorObserver, EventSender, FnRunner, ResultSummarizer, RunContext, RunLimits, RunnerOptions, TaskRunner,
    runner_fn, sender_fn,
};
pub use connect::{AttachedDelegation, ConnectOptions, LiveConnection, PassthroughFrame, SocketSender, attach_delegation, build_connect_url, connect_live};
pub use error::{LiveError, LiveErrorCode};
pub use progress::{MAX_PROGRESS_BYTES, MarkedProgressParser, ProgressOptions, ProgressSink, normalize_progress_text};
pub use protocol::{
    AppendStatus, ContextLine, DelegationCreated, InboundEvent, MAX_CONTENT_CHARS, MAX_CONTEXT_CONTENT_CHARS, MAX_CONTEXT_LINES, MAX_CONTEXT_ROLE_BYTES,
    MAX_DELEGATION_ID_BYTES, MemoryScope, OutboundFrame, Task, TaskPurpose, decode_inbound,
};
