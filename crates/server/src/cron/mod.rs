//! Scheduled cron capability (`cron/`): schedule evaluation, persistence,
//! cron-to-issue link storage, and due-job claiming (`take_due`).
//!
//! Zero direct dependency on `issue/`, `channel/`, `connector/`, or `agent/`.
//! Cross-domain cron execution lives in `orchestration/`.

mod service;

use std::sync::Arc;

pub use service::{DEFAULT_CHANNEL, DueCron, Scheduler};
use vibevalley_protocol::ApiError;

use crate::context::Context;

/// Opens the cron [`Scheduler`] backed directly by `ctx.service.cron` and `ctx.outbox`.
pub async fn open_scheduler(ctx: Arc<Context>) -> Result<Arc<Scheduler>, ApiError> {
    Scheduler::open(ctx).await
}
