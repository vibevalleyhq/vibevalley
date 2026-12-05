//! Scheduled cron capability (`cron/`): schedule evaluation, persistence,
//! cron-to-issue link storage, and due-job claiming (`take_due`).
//!
//! Zero direct dependency on `issue/`, `channel/`, `connector/`, or `agent/`.
//! Cross-domain cron execution lives in `orchestration/`.

mod service;

use std::sync::Arc;

pub use service::{CronBoxFuture, CronHost, DEFAULT_CHANNEL, DueCron, Scheduler};
use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, Millis, NoticeLevel};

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
pub async fn open_scheduler(ctx: Arc<Context>) -> Result<Arc<Scheduler>, ApiError> {
    let service = ctx.service.clone();
    Scheduler::open(Arc::new(SqlCronHost::new(service, ServerCronEnv { ctx }))).await
}
