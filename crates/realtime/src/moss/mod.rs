//! MOSS Live (`wss://api.mosi.cn/v1/realtime`): typed realtime voice WebSocket client
//! and sans-IO session state machine.
//!
//! Callers interact only with this facade — wire types and framing stay internal.

mod connect;
mod error;
mod frame;
mod live;
mod model;
mod session;

pub use connect::{Closed, Incoming, LiveReader, LiveWriter, connect};
pub use error::{ApiError, Error, ErrorCode, Limit};
pub use frame::{pcm16_duration, pcm16_frames_duration, pcm16_to_wav};
pub use live::{LiveFrame, ToolCall, split_instruction_chunks};
pub use model::{LiveModel, UnknownModel};
pub use session::{Effect, SETUP_TIMEOUT, Session, SessionError, Setup};
