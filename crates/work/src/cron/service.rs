use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use parking_lot::Mutex;
use tokio::sync::Mutex as AsyncMutex;
use vibevalley_core::SliceMask;
use vibevalley_core::error::{LookIn, missing, refused};
use vibevalley_i18n::t;
use vibevalley_protocol::{ActorKind, ApiError, BizCode, Cron, CronRequest, Millis, NoticeLevel, Preview};

pub const DEFAULT_CHANNEL: &str = "general";

pub type CronBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// Narrow persistence and live-state port decoupling [`Scheduler`] from `Context` and SQL.
pub trait CronHost: Send + Sync + 'static {
    fn now(&self) -> Millis;
    fn mark_dirty(&self, mask: SliceMask);
    fn publish_notice(&self, at: Millis, level: NoticeLevel, message: String);
    fn list_crons_async(&self) -> CronBoxFuture<'_, Result<Vec<Cron>, ApiError>>;
    fn issue_of_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Option<String>>;
    fn cron_of_issue_async<'a>(&'a self, issue_id: &'a str) -> CronBoxFuture<'a, Option<String>>;
    fn upsert_cron_async<'a>(&'a self, cron: &'a Cron, issue_id: Option<&'a str>) -> CronBoxFuture<'a, Result<(), ApiError>>;
    /// Atomically persists the advanced cron `last_run` and enqueues its durable
    /// dispatch event in a single transaction.
    fn advance_and_enqueue_due_async<'a>(&'a self, cron: &'a Cron, issue_id: Option<&'a str>, due: &'a DueCron) -> CronBoxFuture<'a, Result<(), ApiError>> {
        let _ = due;
        self.upsert_cron_async(cron, issue_id)
    }
    fn set_cron_issue_async<'a>(&'a self, cron_id: &'a str, issue_id: Option<&'a str>) -> CronBoxFuture<'a, Result<(), ApiError>>;
    fn remove_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Result<(), ApiError>>;
}

/// `$TZ` when it names a zone, else the system's.
fn local_zone() -> String {
    std::env::var("TZ")
        .ok()
        .filter(|tz| !tz.is_empty() && vibevalley_core::cron::given_zone(tz).is_some())
        .or_else(|| jiff::tz::TimeZone::system().iana_name().map(String::from))
        .unwrap_or_else(|| "UTC".into())
}

/// A cron job that became due and had its `last_run` durably advanced.
#[derive(Debug, Clone)]
pub struct DueCron {
    pub cron: Cron,
    pub words: String,
    pub prev_last_run: Option<Millis>,
    pub at: Millis,
}

/// Pure scheduled cron store and due-job evaluator.
pub struct Scheduler {
    host: Arc<dyn CronHost>,
    crons: Mutex<Vec<Cron>>,
    /// Serializes mutations and due-job claiming across callers and the ticker.
    lock: AsyncMutex<()>,
    closed: AtomicBool,
}

impl Scheduler {
    /// Loads stored crons via [`CronHost`].
    pub async fn open_async(host: Arc<dyn CronHost>) -> Result<Arc<Scheduler>, ApiError> {
        let stored = host.list_crons_async().await?;
        let mut crons = Vec::with_capacity(stored.len());
        let mut has_pending = false;
        for cron in stored {
            has_pending |= cron.pending;
            crons.push(cron);
        }
        if !crons.is_empty() {
            let mut dirty = SliceMask::OPS;
            if has_pending {
                dirty |= SliceMask::INBOX;
            }
            host.mark_dirty(dirty);
        }
        Ok(Arc::new(Scheduler {
            host,
            crons: Mutex::new(crons),
            lock: AsyncMutex::new(()),
            closed: AtomicBool::new(false),
        }))
    }

    pub fn is_closed(&self) -> bool {
        self.closed.load(Ordering::Relaxed)
    }

    /// Marks the scheduler closed.
    pub async fn close_async(&self) {
        self.closed.store(true, Ordering::Relaxed);
    }

    pub fn list(&self) -> Vec<Cron> {
        self.crons.lock().clone()
    }

    pub async fn issue_of_async(&self, cron_id: &str) -> Option<String> {
        self.host.issue_of_cron_async(cron_id).await
    }

    pub async fn cron_of_async(&self, issue_id: &str) -> Option<String> {
        self.host.cron_of_issue_async(issue_id).await
    }

    /// Persists `cron` (keeping its linked issue, if any) and marks dirty slices.
    async fn put_async(&self, cron: Cron) -> Result<(), ApiError> {
        let issue_id = self.issue_of_async(&cron.id).await;
        self.host.upsert_cron_async(&cron, issue_id.as_deref()).await?;
        self.apply_local_cron(cron);
        Ok(())
    }

    async fn advance_due_async(&self, due: &DueCron) -> Result<(), ApiError> {
        let issue_id = self.issue_of_async(&due.cron.id).await;
        self.host.advance_and_enqueue_due_async(&due.cron, issue_id.as_deref(), due).await?;
        self.apply_local_cron(due.cron.clone());
        Ok(())
    }

    fn apply_local_cron(&self, cron: Cron) {
        let (changed, was_pending, is_pending) = {
            let mut list = self.crons.lock();
            let pending_after = cron.pending;
            match list.iter_mut().find(|c| c.id == cron.id) {
                Some(existing) if *existing == cron => (false, existing.pending, pending_after),
                Some(existing) => {
                    let prev = existing.pending;
                    *existing = cron;
                    (true, prev, pending_after)
                }
                None => {
                    list.push(cron);
                    (true, false, pending_after)
                }
            }
        };
        if changed {
            let mut dirty = SliceMask::OPS;
            if was_pending || is_pending {
                dirty |= SliceMask::INBOX;
            }
            self.host.mark_dirty(dirty);
        }
    }

    /// Links (or unlinks) `cron_id` with `issue_id` and marks issue slices dirty.
    pub async fn link_issue_async(&self, cron_id: &str, issue_id: Option<&str>) -> Result<(), ApiError> {
        let prev = self.issue_of_async(cron_id).await;
        self.host.set_cron_issue_async(cron_id, issue_id).await?;
        if prev.as_deref() != issue_id {
            self.host.mark_dirty(SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM);
        }
        Ok(())
    }

    pub fn find(&self, id: &str) -> Result<Cron, ApiError> {
        self.list()
            .into_iter()
            .find(|c| c.id == id)
            .ok_or_else(|| missing(t("server.cron.noCron", &[("id", id.into())]), LookIn::Cron))
    }

    /// Creates a cron job using pre-resolved channel metadata and agent id.
    pub async fn add_resolved_async(
        &self,
        req: CronRequest,
        by: ActorKind,
        channel: String,
        channel_name: String,
        channel_repo: String,
        agent: Option<String>,
    ) -> Result<Cron, ApiError> {
        let _l = self.lock.lock().await;
        let at = self.host.now();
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
        self.put_async(cron.clone()).await?;
        Ok(cron)
    }

    /// Turned on is the user's yes; switched back on, it counts from now.
    pub async fn set_enabled_async(&self, id: &str, enabled: bool) -> Result<Cron, ApiError> {
        let _l = self.lock.lock().await;
        let was = self.find(id)?;
        let mut cron = Cron {
            enabled,
            pending: was.pending && !enabled,
            ..was.clone()
        };
        if enabled && !was.enabled && !matches!(was.when, vibevalley_protocol::CronWhen::Once(_)) {
            cron.last_run = Some(self.host.now());
        }
        self.put_async(cron.clone()).await?;
        Ok(cron)
    }

    pub async fn remove_async(&self, id: &str) -> Result<Cron, ApiError> {
        let _l = self.lock.lock().await;
        let was = self.find(id)?;
        let prev_issue = self.issue_of_async(id).await;
        self.host.remove_cron_async(id).await?;
        self.crons.lock().retain(|c| c.id != id);
        let mut dirty = SliceMask::OPS;
        if was.pending {
            dirty |= SliceMask::INBOX;
        }
        if prev_issue.is_some() {
            dirty |= SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM;
        }
        self.host.mark_dirty(dirty);
        Ok(was)
    }

    pub fn preview_remove(&self, id: &str) -> Result<Preview, ApiError> {
        let was = self.find(id)?;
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
    pub async fn take_due_async(&self) -> Vec<DueCron> {
        let _l = self.lock.lock().await;
        let at = self.host.now();
        let all = self.list();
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
            let due = DueCron {
                cron: after,
                words,
                prev_last_run,
                at,
            };
            if let Err(e) = self.advance_due_async(&due).await {
                // Not kept: due again at the next tick.
                self.host
                    .publish_notice(self.host.now(), NoticeLevel::Warn, format!("cron {}: {}", due.cron.id, e.message));
                continue;
            }
            claimed.push(due);
        }
        claimed
    }

    pub async fn list_endpoint_async(&self) -> Result<Vec<Cron>, ApiError> {
        Ok(self.list())
    }

    pub async fn update_endpoint_async(&self, id: &str, enabled: Option<bool>) -> Result<(), ApiError> {
        match enabled {
            Some(enabled) => {
                self.set_enabled_async(id, enabled).await?;
            }
            None => {
                self.find(id)?;
            }
        }
        Ok(())
    }

    pub async fn delete_endpoint_async(&self, id: &str) -> Result<(), ApiError> {
        self.remove_async(id).await.map(|_| ())
    }

    pub async fn preview_delete_endpoint_async(&self, id: &str) -> Result<Preview, ApiError> {
        self.preview_remove(id)
    }
}
