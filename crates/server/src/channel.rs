//! Server adapter for [`vibevalley_work::channel`], bridging [`Chat`] to
//! `Context`, [`SqlChannelHost`], and `Storage`.

use std::path::PathBuf;
use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, CallState, NoticeLevel};
pub use vibevalley_work::channel::*;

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
pub async fn open_chat_async(ctx: Arc<Context>, storage: Arc<Storage>, embeds: bool) -> Result<Arc<Chat>, ApiError> {
    let service = ctx.service.clone();
    Chat::open_async(Arc::new(SqlChannelHost::new(service, ServerChannelEnv { ctx, storage })), embeds).await
}

#[cfg(test)]
#[path = "channel_tests.rs"]
mod tests;
