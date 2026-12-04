//! Domain-agnostic orchestrator kernel abstractions:
//! - Turn & event source classification ([`Source`], [`EvalEntry`])
//! - Prompt & situation delta framing ([`framing`])
//! - Durable `pi.inbox` projection ([`inbox`])

pub mod framing;
pub mod inbox;
pub mod types;

pub use framing::{compose_turn_input, situation_delta};
pub use inbox::{INBOX_DOC_KIND, InboxAlert, InboxAlertKind, InboxProjection};
pub use types::{EvalEntry, ReplyReceiver, ReplySender, Source, message_of_turn, reply_channel, told_before};
