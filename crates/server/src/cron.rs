//! Server adapter for [`vibevalley_work::cron`], bridging [`Scheduler`] to
//! `Context` and `ctx.service.cron`.

use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, Cron, Millis, NoticeLevel};
pub use vibevalley_work::cron::*;

use crate::context::Context;
use crate::service::internal_db;

struct ServerCronHost {
    ctx: Arc<Context>,
}

impl CronHost for ServerCronHost {
    fn now(&self) -> Millis {
        self.ctx.now()
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn publish_notice(&self, at: Millis, level: NoticeLevel, message: String) {
        self.ctx.live.publish_notice(at, level, message);
    }

    fn list_crons_async(&self) -> CronBoxFuture<'_, Result<Vec<Cron>, ApiError>> {
        Box::pin(async { self.ctx.service.cron.list().await.map_err(internal_db) })
    }

    fn get_cron_with_revision_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Result<Option<(Cron, i64)>, ApiError>> {
        Box::pin(async move { self.ctx.service.cron.get_with_revision(cron_id).await.map_err(internal_db) })
    }

    fn issue_of_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Option<String>> {
        Box::pin(async move { self.ctx.service.cron.issue_of_cron(cron_id).await.ok().flatten() })
    }

    fn cron_of_issue_async<'a>(&'a self, issue_id: &'a str) -> CronBoxFuture<'a, Option<String>> {
        Box::pin(async move { self.ctx.service.cron.cron_of_issue(issue_id).await.ok().flatten() })
    }

    fn upsert_cron_checked_async<'a>(
        &'a self,
        cron: &'a Cron,
        issue_id: Option<&'a str>,
        expected_revision: Option<i64>,
    ) -> CronBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .cron
                .upsert_checked(cron, issue_id, expected_revision)
                .await
                .map_err(ApiError::from)
        })
    }

    fn set_cron_issue_async<'a>(&'a self, cron_id: &'a str, issue_id: Option<&'a str>) -> CronBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.cron.set_issue(cron_id, issue_id).await.map_err(internal_db) })
    }

    fn remove_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.cron.remove(cron_id).await.map_err(internal_db) })
    }
}

/// Opens the cron [`Scheduler`] backed by `ctx.service.cron`.
pub async fn open_scheduler_async(ctx: Arc<Context>) -> Result<Arc<Scheduler>, ApiError> {
    Scheduler::open_async(Arc::new(ServerCronHost { ctx })).await
}
