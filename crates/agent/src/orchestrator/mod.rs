//! Domain-agnostic orchestrator kernel abstractions:
//! - Turn & event source classification ([`Source`], [`TurnEnvelope`], [`EvalEntry`])
//! - Prompt & situation delta framing ([`framing`])
//! - Durable `pi.inbox` projection ([`inbox`])
//! - Dual-loop dispatch facade ([`dispatch`]: [`TextLoop`] vs [`VoiceLoopHandle`])

pub mod dispatch;
pub mod framing;
pub mod inbox;
pub mod types;

pub use dispatch::{LoopDispatcher, LoopMode, TextLoop, TextLoopDispatchResult, VoiceLoopHandle};
pub use framing::{compose_turn_input, situation_delta};
pub use inbox::{INBOX_DOC_KIND, InboxAlert, InboxAlertKind, InboxProjection};
pub use types::{EvalEntry, ReplyReceiver, ReplySender, Source, TurnEnvelope, message_of_turn, reply_channel, told_before};
