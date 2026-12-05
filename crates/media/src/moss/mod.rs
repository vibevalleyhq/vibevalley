//! Unified MOSS Live (`wss://api.mosi.cn/v1/realtime`) client:
//! - Typed realtime voice WebSocket transport (`connect`, `connect_live`, `attach_delegation`)
//! - Sans-IO audio/call session state machine (`Session`, `Setup`, `Effect`)
//! - Client-side delegation SDK (`DelegationBridge`, `TaskRunner`, `ProgressSink`, `testing`)
//!
//! Callers interact only with this facade — wire types and framing stay internal.

mod bridge;
mod connect;
mod delegation_protocol;
mod error;
mod frame;
mod live;
mod model;
mod progress;
mod session;
pub mod testing;

pub use bridge::{
    BoxFuture, BridgeStats, DelegationBridge, ErrorObserver, EventSender, FnRunner, ResultSummarizer, RunContext, RunLimits, RunnerOptions, TaskRunner,
    runner_fn, sender_fn,
};
pub use connect::{
    AttachedDelegation, Closed, ConnectOptions, Incoming, LiveConnection, LiveReader, LiveWriter, PassthroughFrame, SocketSender, attach_delegation,
    build_connect_url, connect, connect_live,
};
pub use delegation_protocol::{
    ContextLine, DelegationCreated, InboundEvent, MAX_CONTENT_CHARS, MAX_CONTEXT_CONTENT_CHARS, MAX_CONTEXT_LINES, MAX_CONTEXT_ROLE_BYTES,
    MAX_DELEGATION_ID_BYTES, OutboundFrame, Task, TaskPurpose, decode_inbound,
};
pub use error::{ApiError, Error, ErrorCode, Limit, LiveError, LiveErrorCode};
pub use frame::{pcm16_duration, pcm16_frames_duration, pcm16_to_wav};
pub use live::{AppendStatus, LiveFrame, MemoryScope, ToolCall, split_instruction_chunks};
pub use model::{LiveModel, UnknownModel};
pub use progress::{MAX_PROGRESS_BYTES, MarkedProgressParser, ProgressOptions, ProgressSink, normalize_progress_text};
pub use session::{Effect, SETUP_TIMEOUT, Session, SessionError, Setup};
