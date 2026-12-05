//! Channels, threads, direct messages, numbered messages, members, read cursors,
//! pure audience/loop-guard dispatch policy, and durable pending deliveries
//! (`channel_delivery`) persisted via [`host::ChannelHost`] with an atomic
//! in-memory [`model::ChatModel`] snapshot.

pub mod dispatch;
pub mod host;
mod message;
pub mod model;
pub mod ops;
mod room;
mod service;
#[cfg(test)]
mod tests;
mod types;
pub mod words;

use std::sync::Arc;

pub use host::{ChannelHost, ChannelWriteTx, MessageLocation, MessageReceipt, PrimaryThreadLink};
pub use model::Inner;
pub use service::{Chat, ChatProjectionBundle};
pub use types::{
    AddressedMessage, CATCH_UP_MAX, ChannelDispatched, ChannelEvent, ChannelMessageEvent, Committed, FileAt, HeldBy, Info, KEEP_CHANNELS, Made, Meta, Note,
    NoteRef, Noticing, Picked, Place, Posting, QueuedDelivery, ReadOptions, ReadResult, Reason, Saying, Seat, Speaking, Spoken, ThreadSubject, actor_of,
    agent_seat_id, line_of, local_user_id, meta_of, meta_text, to_message,
};
use vibevalley_protocol::ApiError;

use crate::context::Context;
use crate::storage::Storage;

/// Opens the [`Chat`] domain service backed by `ctx` and `storage`.
pub async fn open_chat(ctx: Arc<Context>, storage: Arc<Storage>, embeds: bool) -> Result<Arc<Chat>, ApiError> {
    Chat::open(Arc::new(ChannelHost::new(ctx, storage)), embeds).await
}
