use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use tokio::sync::Mutex as AsyncMutex;
use vibevalley_core::SliceMask;
use vibevalley_core::error::{LookIn, missing, refused};
use vibevalley_core::events::{OutboxCronDue, OutboxEvent};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ActorKind, ApiError, BizCode, Cron, CronRequest, Millis, NoticeLevel, Preview};

use crate::context::Context;
use crate::service::internal_db;

pub const DEFAULT_CHANNEL: &str = "general";

/// A cron job that became due and had its `last_run` durably advanced.
#[derive(Debug, Clone)]
pub struct DueCron {
    pub cron: Cron,
    pub words: String,
    pub prev_last_run: Option<Millis>,
    pub at: Millis,
}

/// `$TZ` when it names a zone, else the system's.
fn local_zone() -> String {
    std::env::var("TZ")
        .ok()
        .filter(|tz| !tz.is_empty() && vibevalley_core::cron::given_zone(tz).is_some())
        .or_else(|| jiff::tz::TimeZone::system().iana_name().map(String::from))
        .unwrap_or_else(|| "UTC".into())
}

/// Scheduled cron store and due-job evaluator backed directly by `ctx.service.cron` (no memory shadow).
pub struct Scheduler {
    ctx: Arc<Context>,
    /// Serializes mutations and due-job claiming across callers and the ticker.
    lock: AsyncMutex<()>,
    closed: AtomicBool,
}

impl Scheduler {
    /// Opens the scheduler and marks initial projection slices dirty if stored crons exist.
    pub async fn open(ctx: Arc<Context>) -> Result<Arc<Scheduler>, ApiError> {
        let stored = ctx.service.cron.list().await.map_err(internal_db)?;
        if !stored.is_empty() {
            let mut dirty = SliceMask::OPS;
            if stored.iter().any(|c| c.pending) {
                dirty |= SliceMask::INBOX;
            }
            ctx.mark_dirty(dirty);
        }
        Ok(Arc::new(Scheduler {
            ctx,
            lock: AsyncMutex::new(()),
            closed: AtomicBool::new(false),
        }))
    }

    pub fn is_closed(&self) -> bool {
        self.closed.load(Ordering::Relaxed)
    }

    /// Marks the scheduler closed.
    pub async fn close(&self) {
        self.closed.store(true, Ordering::Relaxed);
    }

    /// Reads all scheduled crons directly from persistent storage.
    pub async fn list(&self) -> Result<Vec<Cron>, ApiError> {
        self.ctx.service.cron.list().await.map_err(internal_db)
    }

    pub async fn issue_of(&self, cron_id: &str) -> Option<String> {
        self.ctx.service.cron.issue_of_cron(cron_id).await.ok().flatten()
    }

    pub async fn cron_of(&self, issue_id: &str) -> Option<String> {
        self.ctx.service.cron.cron_of_issue(issue_id).await.ok().flatten()
    }

    /// Persists `cron` with optimistic-locking verification (keeping its linked issue, if any)
    /// and marks dirty slices.
    async fn put_checked(&self, cron: &Cron, prev_pending: bool, expected_revision: Option<i64>) -> Result<(), ApiError> {
        let issue_id = if expected_revision.is_some() { self.issue_of(&cron.id).await } else { None };
        self.ctx
            .service
            .cron
            .upsert_checked(cron, issue_id.as_deref(), expected_revision)
            .await
            .map_err(ApiError::from)?;
        let mut dirty = SliceMask::OPS;
        if prev_pending || cron.pending {
            dirty |= SliceMask::INBOX;
        }
        self.ctx.mark_dirty(dirty);
        Ok(())
    }

    async fn advance_due(&self, due: &DueCron, prev_pending: bool) -> Result<(), ApiError> {
        let issue_id = self.issue_of(&due.cron.id).await;
        let event = OutboxEvent::CronDue(OutboxCronDue {
            cron: due.cron.clone(),
            words: due.words.clone(),
            prev_last_run: due.prev_last_run,
            at: due.at,
        });
        let ctx = &self.ctx;
        ctx.service
            .tx()
            .once(|tx| async move {
                ctx.service
                    .cron
                    .upsert_in_tx(tx.conn(), &due.cron, issue_id.as_deref())
                    .await
                    .map_err(internal_db)?;
                ctx.outbox.enqueue_event_in_tx_with_hooks(&tx, &event).await?;
                Ok::<_, ApiError>(())
            })
            .await?;
        let mut dirty = SliceMask::OPS;
        if prev_pending || due.cron.pending {
            dirty |= SliceMask::INBOX;
        }
        self.ctx.mark_dirty(dirty);
        Ok(())
    }

    /// Links (or unlinks) `cron_id` with `issue_id` and marks issue slices dirty.
    pub async fn link_issue(&self, cron_id: &str, issue_id: Option<&str>) -> Result<(), ApiError> {
        let prev = self.issue_of(cron_id).await;
        self.ctx.service.cron.set_issue(cron_id, issue_id).await.map_err(internal_db)?;
        if prev.as_deref() != issue_id {
            self.ctx.mark_dirty(SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM);
        }
        Ok(())
    }

    pub async fn find(&self, id: &str) -> Result<Cron, ApiError> {
        self.ctx
            .service
            .cron
            .get_with_revision(id)
            .await
            .map_err(internal_db)?
            .map(|(cron, _)| cron)
            .ok_or_else(|| missing(t("server.cron.noCron", &[("id", id.into())]), LookIn::Cron))
    }

    async fn find_with_revision(&self, id: &str) -> Result<(Cron, i64), ApiError> {
        self.ctx
            .service
            .cron
            .get_with_revision(id)
            .await
            .map_err(internal_db)?
            .ok_or_else(|| missing(t("server.cron.noCron", &[("id", id.into())]), LookIn::Cron))
    }

    /// Creates a cron job using pre-resolved channel metadata and agent id.
    pub async fn add_resolved(
        &self,
        req: CronRequest,
        by: ActorKind,
        channel: String,
        channel_name: String,
        channel_repo: String,
        agent: Option<String>,
    ) -> Result<Cron, ApiError> {
        let _l = self.lock.lock().await;
        let at = self.ctx.now();
        let rules = vibevalley_core::cron_request_to_rules(&req);
        let problem = vibevalley_core::cron::cron_problem(&rules, at);
        if !problem.is_empty() {
            return Err(refused(BizCode::CronRefused, problem));
        }
        let repo = req.repo.as_deref().unwrap_or("").trim().to_string();
        if agent.is_some() && repo.is_empty() && channel_repo.is_empty() {
            return Err(refused(BizCode::CronRefused, t("server.cron.noRepo", &[("channel", channel_name.into())])));
        }
        let pending = vibevalley_core::cron::needs_ok(&rules, by == ActorKind::User);
        let cron = Cron {
            id: uuid::Uuid::now_v7().to_string(),
            name: req.name.trim().into(),
            text: req.text.trim().into(),
            channel,
            agent,
            repo: Some(repo).filter(|r| !r.is_empty()),
            when: req.when,
            tz: req.tz.unwrap_or_else(local_zone),
            enabled: !pending,
            created: at,
            last_run: None,
            by,
            pending,
        };
        self.put_checked(&cron, false, None).await?;
        Ok(cron)
    }

    /// Turned on is the user's yes; switched back on, it counts from now.
    pub async fn set_enabled(&self, id: &str, enabled: bool) -> Result<Cron, ApiError> {
        let _l = self.lock.lock().await;
        let (was, rev) = self.find_with_revision(id).await?;
        let mut cron = Cron {
            enabled,
            pending: was.pending && !enabled,
            ..was.clone()
        };
        if enabled && !was.enabled && !matches!(was.when, vibevalley_protocol::CronWhen::Once(_)) {
            cron.last_run = Some(self.ctx.now());
        }
        self.put_checked(&cron, was.pending, Some(rev)).await?;
        Ok(cron)
    }

    pub async fn remove(&self, id: &str) -> Result<Cron, ApiError> {
        let _l = self.lock.lock().await;
        let was = self.find(id).await?;
        let prev_issue = self.issue_of(id).await;
        self.ctx.service.cron.remove(id).await.map_err(internal_db)?;
        let mut dirty = SliceMask::OPS;
        if was.pending {
            dirty |= SliceMask::INBOX;
        }
        if prev_issue.is_some() {
            dirty |= SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM;
        }
        self.ctx.mark_dirty(dirty);
        Ok(was)
    }

    pub async fn preview_remove(&self, id: &str) -> Result<Preview, ApiError> {
        let was = self.find(id).await?;
        let rules = vibevalley_core::cron_to_rules(&was);
        Ok(Preview {
            does: vec![t(
                "server.cron.removeWhen",
                &[
                    ("name", was.name.clone().into()),
                    ("when", vibevalley_core::cron::when_text(&rules.when, &rules.tz).into()),
                ],
            )],
        })
    }

    /// Advances `last_run` for every cron due now and returns the claimed runs for
    /// orchestration dispatch.
    pub async fn take_due(&self) -> Vec<DueCron> {
        let _l = self.lock.lock().await;
        let at = self.ctx.now();
        let all = match self.list().await {
            Ok(all) => all,
            Err(e) => {
                self.ctx
                    .live
                    .publish_notice(self.ctx.now(), NoticeLevel::Warn, format!("cron list: {}", e.message));
                return Vec::new();
            }
        };
        let rules: Vec<vibevalley_core::cron::Cron> = all.iter().map(vibevalley_core::cron_to_rules).collect();
        let due_runs: Vec<_> = vibevalley_core::cron::due_crons(&rules, at)
            .into_iter()
            .map(|due| {
                let prev_last_run = due.last_run;
                let missed = vibevalley_core::cron::is_missed(due, at);
                let after = vibevalley_core::cron_from_rules(vibevalley_core::cron::after_run(due, at));
                let words = vibevalley_core::cron::due_text(due, missed);
                (after, words, prev_last_run)
            })
            .collect();
        let mut claimed = Vec::with_capacity(due_runs.len());
        for (after, words, prev_last_run) in due_runs {
            let prev_pending = match self.find_with_revision(&after.id).await {
                Ok((was, _rev)) => was.pending,
                Err(_) => continue,
            };
            let due = DueCron {
                cron: after,
                words,
                prev_last_run,
                at,
            };
            if let Err(e) = self.advance_due(&due, prev_pending).await {
                // Not kept: due again at the next tick.
                self.ctx
                    .live
                    .publish_notice(self.ctx.now(), NoticeLevel::Warn, format!("cron {}: {}", due.cron.id, e.message));
                continue;
            }
            claimed.push(due);
        }
        claimed
    }

    pub async fn update_endpoint(&self, id: &str, enabled: Option<bool>) -> Result<(), ApiError> {
        match enabled {
            Some(enabled) => {
                self.set_enabled(id, enabled).await?;
            }
            None => {
                self.find(id).await?;
            }
        }
        Ok(())
    }
}
