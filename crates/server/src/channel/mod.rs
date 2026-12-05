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

use std::path::PathBuf;
use std::sync::Arc;

pub use host::{ChannelBoxFuture, ChannelHost, ChannelWriteTx, MessageLocation, MessageReceipt, PrimaryThreadLink, ReadReport};
pub use model::Inner;
pub use service::{Chat, ChatProjectionBundle};
pub use types::{
    AddressedMessage, CATCH_UP_MAX, ChannelDispatched, ChannelEvent, ChannelMessageEvent, Committed, FileAt, HeldBy, Info, KEEP_CHANNELS, Made, Meta, Note,
    NoteRef, Noticing, Picked, Place, Posting, QueuedDelivery, ReadOptions, ReadResult, Reason, Saying, Seat, Speaking, Spoken, ThreadSubject, actor_of,
    agent_seat_id, line_of, local_user_id, meta_of, meta_text, to_message,
};
use v_core::task::TaskGroup;
use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, CallState, NoticeLevel};

use crate::context::Context;
use crate::service::channel::{ChannelEnv, SqlChannelHost};
use crate::storage::Storage;

struct ServerChannelEnv {
    ctx: Arc<Context>,
    storage: Arc<Storage>,
}

impl ChannelEnv for ServerChannelEnv {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn call_is_live(&self) -> bool {
        self.ctx.live.call_snapshot().0 == CallState::Live
    }

    fn activate_live_call(&self) -> bool {
        self.ctx.live.set_call(CallState::Live, String::new())
    }

    fn publish_notice(&self, at: i64, level: NoticeLevel, message: String) {
        self.ctx.live.publish_notice(at, level, message);
    }

    fn attachment_path_of(&self, id: &str) -> PathBuf {
        self.storage.path_of(id)
    }
}

/// Opens the [`Chat`] domain service backed by `ctx` and `storage`.
pub async fn open_chat(ctx: Arc<Context>, storage: Arc<Storage>, embeds: bool) -> Result<Arc<Chat>, ApiError> {
    let service = ctx.service.clone();
    Chat::open(Arc::new(SqlChannelHost::new(service, ServerChannelEnv { ctx, storage })), embeds).await
}
