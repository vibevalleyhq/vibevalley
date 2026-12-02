//! Server adapter for [`vibevalley_work::cron`], bridging [`Scheduler`] to
//! `Context` and [`SqlCronHost`].

use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, Millis, NoticeLevel};
pub use vibevalley_work::cron::*;

use crate::context::Context;
use crate::service::cron::{CronEnv, SqlCronHost};

struct ServerCronEnv {
    ctx: Arc<Context>,
}

impl CronEnv for ServerCronEnv {
    fn now(&self) -> Millis {
        self.ctx.now()
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn publish_notice(&self, at: Millis, level: NoticeLevel, message: String) {
        self.ctx.live.publish_notice(at, level, message);
    }

    fn wake_outbox(&self) {
        self.ctx.outbox.wake();
    }
}

/// Opens the cron [`Scheduler`] backed by `ctx.service`.
pub async fn open_scheduler_async(ctx: Arc<Context>) -> Result<Arc<Scheduler>, ApiError> {
    let service = ctx.service.clone();
    Scheduler::open_async(Arc::new(SqlCronHost::new(service, ServerCronEnv { ctx }))).await
}
