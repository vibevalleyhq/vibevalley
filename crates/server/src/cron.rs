//! Server adapter for [`vibevalley_work::cron`], bridging [`Scheduler`] to
//! `Context` and `ctx.service.cron`.

use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, Cron, Millis, NoticeLevel};
pub use vibevalley_work::cron::*;

use crate::context::{Context, OutboxCronDue, OutboxEvent};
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

    fn advance_and_enqueue_due_async<'a>(&'a self, cron: &'a Cron, issue_id: Option<&'a str>, due: &'a DueCron) -> CronBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            let ctx = self.ctx.clone();
            let cron_owned = cron.clone();
            let issue_owned = issue_id.map(str::to_owned);
            let event = OutboxEvent::CronDue(OutboxCronDue {
                cron: due.cron.clone(),
                words: due.words.clone(),
                prev_last_run: due.prev_last_run,
                at: due.at,
            });
            self.ctx
                .service
                .write_with_hooks(move |tx, hooks| {
                    let ctx = ctx.clone();
                    let cron_owned = cron_owned.clone();
                    let issue_owned = issue_owned.clone();
                    let event = event.clone();
                    Box::pin(async move {
                        ctx.service
                            .cron
                            .upsert_in_tx(tx, &cron_owned, issue_owned.as_deref())
                            .await
                            .map_err(internal_db)?;
                        ctx.outbox.enqueue_event_in_tx_with_hooks(tx, hooks, &event).await?;
                        Ok(((), SliceMask::OPS))
                    })
                })
                .await
                .map(|_| ())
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
