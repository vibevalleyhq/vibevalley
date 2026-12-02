//! Papertrails farm domain (`vibevalley-farm`): ledger folding, daily tasks,
//! shop catalog, plot state rules, and the host-decoupled [`Game`] service.
//!
//! Zero `SeaORM`, zero `&Tx`, and zero `Context` God-Object imports: host I/O
//! and live-state publication flow exclusively through the narrow [`FarmHost`] port.

use std::collections::BTreeMap;
use std::future::Future;
use std::num::NonZeroUsize;
use std::path::Path;
use std::pin::Pin;
use std::sync::Arc;

use tokio::sync::Notify;
use tokio::task::JoinHandle as TaskHandle;
use vibevalley_core::SliceMask;
use vibevalley_core::game::progress::{Folded, family_entry, progress_fold, progress_step};
pub use vibevalley_core::game::*;
use vibevalley_core::rules::farm_of;
use vibevalley_i18n::t;
use vibevalley_kit::queue::{BoundedSink, OverflowPolicy, bounded_stream};
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::sync::{Mutex, RwLock};
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{
    AchievementList, Actor, AgentRole, ApiError, BizCode, ChooseTitleRequest, CommitCount, Doing, FarmShopView, GameEffect, Issue, IssueStatus, IssueTemplate,
    LedgerEntry, LedgerEntryCalled, LedgerEntryCheckPassed, LedgerEntryConflicted, LedgerEntryDailySettled, LedgerEntryDelivered, LedgerEntryFailed,
    LedgerEntryHandoff, LedgerEntryHarvested, LedgerEntryHired, LedgerEntryLevel, LedgerEntryMoment, LedgerEntryPurchased, LedgerEntryReviewCompleted,
    LedgerEntryReviewed, LedgerEntryTitled, LedgerEntryTold, Millis, Outcome, Progress, ProjectCheckStatus, Repo, RepoStack, RepoTemplates, Session,
    SessionClose, SessionId, SessionPlay, ShopPurchaseRequest, TemplateKind,
};

pub type FarmBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// Narrow host port inverting runtime clock, live slice publication, git contribution
/// counting, and read-only issue queries out of [`Game`].
pub trait FarmHost: Send + Sync + 'static {
    fn now(&self) -> Millis;
    fn task_group(&self) -> &TaskGroup;
    fn commits_snapshot(&self) -> Option<CommitCount>;
    fn set_commits(&self, commits: Option<CommitCount>);
    fn set_progress(&self, progress: Option<Progress>);
    fn push_farm_effects(&self, effects: Vec<GameEffect>);
    fn mark_dirty(&self, mask: SliceMask);
    fn count_repo_contributions(&self, git_emails: Vec<String>) -> FarmBoxFuture<'_, Vec<Repo>>;
    fn all_issues(&self) -> FarmBoxFuture<'_, Vec<Issue>>;
    fn issue_for_session(&self, session_id: String) -> FarmBoxFuture<'_, Option<Issue>>;
}

const COUNT_EVERY: std::time::Duration = std::time::Duration::from_secs(120);
const COUNT_AFTER_RUN: std::time::Duration = std::time::Duration::from_secs(15);

/// The next session hired within this long goes to the planted station.
const WANT_STATION_FOR_MS: i64 = 10_000;
const LEDGER_QUEUE_CAP: NonZeroUsize = NonZeroUsize::new(4096).unwrap();

pub struct Game {
    host: Arc<dyn FarmHost>,
    folded: Mutex<Folded>,
    plays: RwLock<BTreeMap<SessionId, SessionPlay>>,
    wanted: Mutex<Option<(i64, i64)>>,
    soon: Arc<Notify>,
    counter: Mutex<Option<(CancellationToken, TaskHandle<()>)>>,
    writer_tx: Mutex<Option<BoundedSink<String>>>,
    writer_handle: Mutex<Option<TaskHandle<()>>>,
    asked: std::sync::atomic::AtomicU64,
}

/// The ledger's entries that still read as a `LedgerEntry`.
async fn read_ledger_async(file: &Path) -> Vec<LedgerEntry> {
    let Ok(body) = tokio::fs::read_to_string(file).await else { return vec![] };
    body.lines().filter_map(|line| serde_json::from_str::<LedgerEntry>(line).ok()).collect()
}

async fn run_commit_counter_loop<F, Fut>(soon: Arc<Notify>, cancel: CancellationToken, mut run_once: F)
where
    F: FnMut() -> Fut,
    Fut: Future<Output = bool>,
{
    if !run_once().await {
        return;
    }
    let mut next = tokio::time::Instant::now() + COUNT_EVERY;
    loop {
        enum Wake {
            Soon,
            Periodic,
            Stop,
        }
        let woke = tokio::select! {
            biased;
            _ = cancel.cancelled() => Wake::Stop,
            _ = soon.notified() => Wake::Soon,
            _ = tokio::time::sleep_until(next) => Wake::Periodic,
        };
        match woke {
            Wake::Stop => return,
            Wake::Soon => {
                let debounce = tokio::time::Instant::now() + COUNT_AFTER_RUN;
                loop {
                    tokio::select! {
                        biased;
                        _ = cancel.cancelled() => return,
                        _ = soon.notified() => continue,
                        _ = tokio::time::sleep_until(debounce) => break,
                    }
                }
            }
            Wake::Periodic => next = tokio::time::Instant::now() + COUNT_EVERY,
        }
        if !run_once().await {
            return;
        }
    }
}

impl Game {
    /// Opens the farm ledger under `home`, folds existing entries into `progress`,
    /// settles any completed today's daily tasks not yet settled, seeds host live state,
    /// and marks `SliceMask::FARM` dirty.
    pub async fn open_with_host_async(home: &Path, host: Arc<dyn FarmHost>) -> Arc<Self> {
        let file = home.join("ledger.jsonl");
        let mut folded = progress_fold(&read_ledger_async(&file).await);
        let at = host.now();
        let day = local_day(at);
        let mut pending_lines = Vec::new();
        for task in unsettled_daily_tasks(&folded.seen.daily, &day) {
            let settled = LedgerEntry::DailySettled(LedgerEntryDailySettled {
                at,
                day: day.clone(),
                task_id: task.id,
                task_kind: task.kind,
                coins: task.reward_coins,
            });
            if let Ok(line) = serde_json::to_string(&settled) {
                pending_lines.push(line);
                folded = progress_step(&folded, &settled).0;
            }
        }
        folded.progress.daily = Some(daily_board_for(&folded.seen.daily, &day));
        host.set_progress(Some(folded.progress.clone()));
        host.mark_dirty(SliceMask::FARM);
        let (writer_tx, mut writer_rx) = bounded_stream::<String>(LEDGER_QUEUE_CAP, OverflowPolicy::DropNewest);
        for line in pending_lines {
            let _ = writer_tx.try_send(line);
        }
        let writer_handle = host.task_group().spawn_named("game.ledger", async move {
            use tokio::io::AsyncWriteExt;
            let mut opened: Option<tokio::fs::File> = None;
            while let Some(line) = writer_rx.recv().await {
                if opened.is_none() {
                    opened = tokio::fs::OpenOptions::new().create(true).append(true).open(&file).await.ok();
                }
                if let Some(f) = opened.as_mut() {
                    let _ = f.write_all(line.as_bytes()).await;
                    let _ = f.write_all(b"\n").await;
                    if writer_rx.is_empty() {
                        let _ = f.flush().await;
                    }
                }
            }
            if let Some(f) = opened.as_mut() {
                let _ = f.flush().await;
            }
        });
        Arc::new(Self {
            host,
            folded: Mutex::new(folded),
            plays: RwLock::new(BTreeMap::new()),
            wanted: Mutex::new(None),
            soon: Arc::new(Notify::new()),
            counter: Mutex::new(None),
            writer_tx: Mutex::new(Some(writer_tx)),
            writer_handle: Mutex::new(Some(writer_handle)),
            asked: std::sync::atomic::AtomicU64::new(0),
        })
    }

    pub fn progress(&self) -> Progress {
        self.folded.lock().progress.clone()
    }

    /// Starts the background commit counter loop for the configured repositories.
    pub fn count_commits(self: &Arc<Self>, git_emails: Vec<String>) {
        let cancel = self.host.task_group().child_token();
        let task_cancel = cancel.clone();
        let soon = self.soon.clone();
        let g = Arc::downgrade(self);
        let handle = self.host.task_group().spawn_named(
            "game.commit_counter",
            run_commit_counter_loop(soon, task_cancel, move || {
                let g = g.clone();
                let emails = git_emails.clone();
                async move {
                    let Some(game) = g.upgrade() else { return false };
                    let counted = game.host.count_repo_contributions(emails).await;
                    game.set_commits(&counted);
                    true
                }
            }),
        );
        *self.counter.lock() = Some((cancel, handle));
    }

    pub async fn close_async(&self) {
        let counter = self.counter.lock().take();
        if let Some((cancel, handle)) = counter {
            cancel.cancel();
            let _ = handle.await;
        }
        if let Some(tx) = self.writer_tx.lock().take() {
            tx.close();
        }
        let handle = self.writer_handle.lock().take();
        if let Some(handle) = handle {
            let _ = handle.await;
        }
    }

    /// Updates live commit totals, pushes level-up farm effects, and marks `BOARD | FARM` dirty.
    pub fn set_commits(&self, repos: &[Repo]) {
        let total = repos.iter().map(|r| r.commits).sum();
        let next = CommitCount { total, repos: repos.to_vec() };
        let prev = self.host.commits_snapshot();
        let unchanged = match &prev {
            None => repos.is_empty(),
            Some(prev_commits) => prev_commits == &next,
        };
        if unchanged {
            return;
        }
        let prev_total = prev.as_ref().map(|c| c.total);
        self.host.set_commits(Some(next.clone()));
        self.refresh_daily();
        let (level, _) = level_for_commits(next.total);
        let known = self.folded.lock().progress.counts.get("farm_level").copied().unwrap_or(1);
        if level > known {
            self.record(LedgerEntry::Level(LedgerEntryLevel { at: 0, level }));
        }
        let effects = progress_effects(prev_total, None, None, Some(&next));
        if !effects.is_empty() {
            self.host.push_farm_effects(effects);
        }
        self.host.mark_dirty(SliceMask::BOARD | SliceMask::FARM);
    }

    /// How many runs' ends asked for a count.
    pub fn asked(&self) -> u64 {
        self.asked.load(std::sync::atomic::Ordering::Relaxed)
    }

    fn count_soon(&self) {
        self.asked.fetch_add(1, std::sync::atomic::Ordering::Relaxed);
        self.soon.notify_one();
    }

    /// Appends one ledger entry, folds it into `progress`, settles any newly
    /// completed daily tasks for the current calendar day, updates host live state,
    /// pushes progress burst effects, and marks `SliceMask::FARM` dirty.
    pub fn record(&self, entry: LedgerEntry) {
        let at = self.host.now();
        let entry = entry.with_at(at);
        let Ok(line) = serde_json::to_string(&entry) else { return };
        let day = local_day(at);
        let (progress, news) = {
            let mut folded = self.folded.lock();
            let guard = self.writer_tx.lock();
            let Some(tx) = guard.as_ref() else {
                return;
            };
            if !tx.try_send(line) {
                return;
            }
            let (mut next, mut news) = progress_step(&folded, &entry);
            for task in unsettled_daily_tasks(&next.seen.daily, &day) {
                let settled = LedgerEntry::DailySettled(LedgerEntryDailySettled {
                    at,
                    day: day.clone(),
                    task_id: task.id,
                    task_kind: task.kind,
                    coins: task.reward_coins,
                });
                if let Ok(settled_line) = serde_json::to_string(&settled)
                    && tx.try_send(settled_line)
                {
                    let (after, settled_news) = progress_step(&next, &settled);
                    next = after;
                    if let Some(c) = settled_news.coins {
                        news.coins = Some(news.coins.unwrap_or(0) + c);
                    }
                    news.unlocked.extend(settled_news.unlocked);
                }
            }
            next.progress.daily = Some(daily_board_for(&next.seen.daily, &day));
            let progress = next.progress.clone();
            *folded = next;
            (progress, news)
        };
        self.host.set_progress(Some(progress.clone()));
        let told = news.coins.unwrap_or(0) != 0 || !news.unlocked.is_empty();
        let effects = progress_effects(None, told.then_some(&news), Some(&progress), None);
        if !effects.is_empty() {
            self.host.push_farm_effects(effects);
        }
        self.host.mark_dirty(SliceMask::FARM);
    }

    /// Ensures `progress.daily` reflects the current calendar day from `host.now()`.
    pub fn refresh_daily(&self) {
        let day = local_day(self.host.now());
        let updated = {
            let mut folded = self.folded.lock();
            if folded.progress.daily.as_ref().map(|d| d.day.as_str()) == Some(day.as_str()) {
                return;
            }
            let board = daily_board_for(&folded.seen.daily, &day);
            folded.progress.daily = Some(board);
            folded.progress.clone()
        };
        self.host.set_progress(Some(updated));
        self.host.mark_dirty(SliceMask::FARM);
    }

    /// Returns a cloned snapshot of all farm plays for `SliceKind::Farm` projection.
    pub fn plays_snapshot(&self) -> BTreeMap<SessionId, SessionPlay> {
        self.plays.read().clone()
    }

    /// Seeds initial stations for reopened farm worker sessions at startup or after event lag.
    pub fn seed_sessions(&self, sessions: &[Session]) {
        let mut changed = false;
        for (idx, session) in sessions.iter().enumerate() {
            if vibevalley_core::status::is_farm_worker(session) {
                let others: Vec<&Session> = sessions.iter().take(idx).collect();
                changed |= self.ensure_play_station(session, &others, None);
            }
        }
        if changed {
            self.host.mark_dirty(SliceMask::FARM);
        }
    }

    /// Ensures a farm worker session has an assigned station and play state.
    pub fn ensure_play_station(&self, session: &Session, other_sessions: &[&Session], prefer: Option<i64>) -> bool {
        let mut plays = self.plays.write();
        if let Some(existing) = plays.get(&session.id)
            && prefer.is_none_or(|p| existing.station == p)
        {
            return false;
        }
        let current = play_of(Some(&plays), &session.id);
        let station = free_station(Some(&plays), other_sessions, farm_of(session), prefer);
        if prefer.is_some_and(|p| station != p) {
            return false;
        }
        plays.insert(session.id.clone(), SessionPlay { station, ..current });
        true
    }

    fn record_play_working(&self, session_id: &str, at: Millis, was_working: bool, doing: &Doing) {
        let mut plays = self.plays.write();
        let before = play_of(Some(&plays), session_id);
        let next = if was_working {
            played_doing(&before, at, doing.action, &doing.label)
        } else {
            played_run(&before, at)
        };
        plays.insert(session_id.to_owned(), next);
    }

    /// Removes farm play state when a session leaves.
    pub fn remove_play(&self, session_id: &str) {
        if self.plays.write().remove(session_id).is_some() {
            self.host.mark_dirty(SliceMask::FARM);
        }
    }

    /// Records a newly hired session on the farm, assigning its station (honouring
    /// any active `want` window for hired workers) and appending `LedgerEntry::Hired`.
    pub fn on_session_hired(&self, session: &Session, other_sessions: &[&Session]) {
        if !vibevalley_core::status::is_farm_worker(session) {
            return;
        }
        let hired = vibevalley_core::status::is_hired(session);
        let now_ms = self.host.now();
        let prefer = if hired {
            self.wanted.lock().take().and_then(|(station, until)| (until > now_ms).then_some(station))
        } else {
            None
        };
        self.ensure_play_station(session, other_sessions, prefer);
        if !hired {
            self.host.mark_dirty(SliceMask::FARM);
            return;
        }
        self.record(LedgerEntry::Hired(LedgerEntryHired {
            at: 0,
            session: session.id.clone(),
            agent: session.profile.clone().filter(|a| !a.is_empty()),
        }));
    }

    /// Ensures an already-known session has a station if a later update made it a farm worker.
    pub fn on_session_changed(&self, session: &Session, other_sessions: &[&Session]) {
        if vibevalley_core::status::is_farm_worker(session) && self.ensure_play_station(session, other_sessions, None) {
            self.host.mark_dirty(SliceMask::FARM);
        }
    }

    /// Records live farm working telemetry for an active farm worker session.
    pub fn on_session_working(&self, session: &Session, was_working: bool, doing: &Doing) {
        if !vibevalley_core::status::is_farm_worker(session) {
            return;
        }
        self.record_play_working(&session.id, self.host.now(), was_working, doing);
        self.host.mark_dirty(SliceMask::FARM);
    }

    /// Records one tool/action step for an active farm worker session at `at`.
    pub fn on_session_doing(&self, session: &Session, at: Millis, doing: &Doing) {
        if !vibevalley_core::status::is_farm_worker(session) {
            return;
        }
        self.record_play_working(&session.id, at, true, doing);
        self.host.mark_dirty(SliceMask::FARM);
    }

    /// Reacts to a finished worker round: debounces commit counting, records
    /// `LedgerEntry::Failed` + penalty effect when a hired worker fails, and
    /// marks `SliceMask::FARM` dirty.
    pub fn on_session_reported(&self, session: &Session, outcome: Outcome) {
        if !vibevalley_core::status::is_farm_worker(session) {
            return;
        }
        self.count_soon();
        if vibevalley_core::status::is_hired(session) {
            if let Some(penalty) = session_failed_penalty(session, outcome) {
                self.host.push_farm_effects(vec![penalty]);
            }
            if outcome == Outcome::Failed {
                self.record(LedgerEntry::Failed(LedgerEntryFailed {
                    at: 0,
                    session: session.id.clone(),
                    agent: session.profile.clone().filter(|a| !a.is_empty()),
                }));
                return;
            }
        }
        self.host.mark_dirty(SliceMask::FARM);
    }

    /// Cleans up a departed session's station and records `LedgerEntry::Harvested`
    /// when a hired worker merged commits.
    pub fn on_session_left(&self, session: &Session, closed: Option<SessionClose>, merged_commits: Option<i64>) {
        if !vibevalley_core::status::is_farm_worker(session) {
            return;
        }
        self.plays.write().remove(&session.id);
        if vibevalley_core::status::is_hired(session)
            && closed == Some(SessionClose::Merged)
            && let Some(commits) = merged_commits.filter(|m| *m > 0)
        {
            self.record(LedgerEntry::Harvested(LedgerEntryHarvested {
                at: 0,
                session: session.id.clone(),
                agent: session.profile.clone().filter(|a| !a.is_empty()),
                repo: session.repo_name().unwrap_or_default().to_string(),
                runtime: session.runtime.clone(),
                commits,
                cny: session.spent.as_ref().and_then(|s| s.cny),
                runs: session.runs,
            }));
            return;
        }
        self.host.mark_dirty(SliceMask::FARM);
    }

    pub fn on_call_live(&self) {
        self.record(LedgerEntry::Opened(LedgerEntryMoment { at: 0 }));
    }

    pub fn on_issue_conflicted(&self, session_id: impl Into<String>) {
        self.record(LedgerEntry::Conflicted(LedgerEntryConflicted {
            at: 0,
            session: session_id.into(),
        }));
    }

    pub fn on_issue_split(&self) {
        self.record(LedgerEntry::Split(LedgerEntryMoment { at: 0 }));
    }

    pub fn on_family_done(&self, parent_id: &str, children: &[&Issue]) {
        self.record(family_entry(parent_id, children));
    }

    /// Records ledger entries produced by user/worker channel messages (told/called/handoff).
    pub fn on_message_posted(&self, actor: &Actor, thread_worker_session_id: Option<&str>, mentioned_session_ids: &[String], has_answers: bool) {
        if matches!(actor, Actor::User { .. }) {
            if let Some(session_id) = thread_worker_session_id {
                self.record(LedgerEntry::Told(LedgerEntryTold {
                    at: 0,
                    session: session_id.to_string(),
                }));
            }
            for session_id in mentioned_session_ids {
                self.record(LedgerEntry::Called(LedgerEntryCalled {
                    at: 0,
                    session: session_id.clone(),
                }));
            }
        } else if vibevalley_core::rules::actor_role_of(actor) == Some(AgentRole::Worker) && has_answers {
            self.record(LedgerEntry::Handoff(LedgerEntryHandoff {
                at: 0,
                session: match actor {
                    Actor::Agent { id, .. } => id.clone(),
                    _ => String::new(),
                },
                to: String::new(),
            }));
        }
    }

    /// Records that the user inspected a live session's diff.
    pub fn reviewed(&self, session: impl Into<String>) {
        self.record(LedgerEntry::Reviewed(LedgerEntryReviewed {
            at: 0,
            session: session.into(),
        }));
    }

    /// The title the user wears; none of either is the plain title.
    pub fn choose_title(&self, achievement: Option<String>, tier: Option<i64>) {
        self.record(LedgerEntry::Titled(LedgerEntryTitled {
            at: 0,
            achievement: achievement.filter(|a| !a.is_empty()),
            tier: tier.filter(|t| *t != 0),
        }));
    }

    /// The next session hired within ten seconds goes to `station`.
    pub fn want(&self, station: i64) {
        *self.wanted.lock() = Some((station, self.host.now() + WANT_STATION_FOR_MS));
    }

    pub async fn achievements_async(&self) -> Result<AchievementList, ApiError> {
        let items = achievements().iter().map(achievement_in_words).collect();
        let progress = self.progress();
        let standings = standings_of(Some(&progress));
        Ok(AchievementList { items, standings })
    }

    pub async fn set_title_async(self: &Arc<Self>, req: ChooseTitleRequest) -> Result<(), ApiError> {
        let game = self.clone();
        self.host
            .task_group()
            .spawn_blocking(move || game.choose_title(req.achievement, req.tier))
            .await
            .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?;
        Ok(())
    }

    pub fn purchased_templates(&self, stack: Option<&RepoStack>) -> Vec<IssueTemplate> {
        let folded = self.folded.lock();
        purchased_issue_templates(&folded.progress.purchased, stack)
    }

    pub fn append_purchased_templates(&self, out: &mut RepoTemplates) {
        let purchased = self.purchased_templates(Some(&out.stack));
        if !purchased.is_empty() {
            out.kinds.push(TemplateKind {
                id: "purchased".into(),
                name: t("server.game.shop.purchasedKind", &[]),
                icon: "plot-flowering".into(),
                templates: purchased,
            });
        }
    }

    pub async fn record_issue_review_async(&self, issue: &Issue, pass: bool) {
        self.on_issue_reviewed(issue, pass);
        if pass && issue.status == IssueStatus::Done {
            self.on_issue_status_updated_async(&issue.id, issue.status).await;
        }
    }

    pub async fn on_issue_status_updated_async(&self, issue_id: &str, status: IssueStatus) {
        if status == IssueStatus::Done {
            let all = self.host.all_issues().await;
            if let Some(issue) = all.iter().find(|i| i.id == issue_id) {
                self.on_issue_delivered(issue, &all);
            }
        }
    }

    pub async fn record_session_report_async(&self, session: &Session, outcome: Outcome) {
        let issue = if outcome == Outcome::Completed {
            self.host.issue_for_session(session.id.clone()).await
        } else {
            None
        };
        self.on_session_reported_with_issue(session, outcome, issue.as_ref());
    }

    pub fn on_issue_check_passed(&self, key: &str) {
        let day = local_day(self.host.now());
        {
            let folded = self.folded.lock();
            if folded.seen.daily.get(&day).is_some_and(|a| a.tests_passed.contains(key)) {
                return;
            }
        }
        self.record(LedgerEntry::CheckPassed(LedgerEntryCheckPassed { at: 0, key: key.to_string() }));
    }

    pub fn on_issue_reviewed(&self, issue: &Issue, passed: bool) {
        let day = local_day(self.host.now());
        let review_key = format!("review:{}", issue.id);
        let already = {
            let folded = self.folded.lock();
            folded.seen.daily.get(&day).is_some_and(|a| a.reviews_completed.contains(&review_key))
        };
        if !already {
            self.record(LedgerEntry::ReviewCompleted(LedgerEntryReviewCompleted {
                at: 0,
                key: issue.id.clone(),
                passed,
            }));
        }
        if let Some(check) = issue.delivery_evidence.as_ref().and_then(|e| e.check.as_ref())
            && check.status == ProjectCheckStatus::Passed
        {
            self.on_issue_check_passed(&format!("{}:{}", issue.id, check.candidate_commit));
        }
    }

    pub fn on_issue_delivered(&self, issue: &Issue, all_issues: &[Issue]) {
        if let Some(check) = issue.delivery_evidence.as_ref().and_then(|e| e.check.as_ref())
            && check.status == ProjectCheckStatus::Passed
        {
            self.on_issue_check_passed(&format!("{}:{}", issue.id, check.candidate_commit));
        } else if issue.acceptance.is_some_and(all_passed) {
            self.on_issue_check_passed(&format!("{}:criteria", issue.id));
        }
        let day = local_day(self.host.now());
        let delivered_key = format!("delivered:{}", issue.id);
        let already = {
            let folded = self.folded.lock();
            folded.seen.daily.get(&day).is_some_and(|a| a.milestone_done.contains(&delivered_key))
        };
        if !already {
            self.record(LedgerEntry::Delivered(LedgerEntryDelivered {
                at: 0,
                issue: issue.id.clone(),
                clean: issue.findings.iter().all(|f| f.resolved),
            }));
        }
        let children: Vec<&Issue> = all_issues.iter().filter(|c| c.parent.as_deref() == Some(issue.id.as_str())).collect();
        if !children.is_empty() {
            self.on_family_done(&issue.id, &children);
        }
    }

    pub fn on_session_reported_with_issue(&self, session: &Session, outcome: Outcome, issue: Option<&Issue>) {
        self.on_session_reported(session, outcome);
        if outcome != Outcome::Completed {
            return;
        }
        let Some(issue) = issue else { return };
        if let Some(check) = issue.delivery_evidence.as_ref().and_then(|e| e.check.as_ref())
            && check.status == ProjectCheckStatus::Passed
        {
            self.on_issue_check_passed(&format!("{}:{}", issue.id, check.candidate_commit));
        } else if issue.acceptance.is_some_and(all_passed) {
            self.on_issue_check_passed(&format!("{}:checks", issue.id));
        }
    }

    pub async fn shop_list_async(&self) -> Result<FarmShopView, ApiError> {
        self.refresh_daily();
        let day = local_day(self.host.now());
        let folded = self.folded.lock();
        Ok(FarmShopView {
            coins: folded.progress.coins,
            items: shop_items_view(&folded.progress.purchased, None),
            daily: daily_board_for(&folded.seen.daily, &day),
        })
    }

    pub async fn shop_buy_async(&self, req: &ShopPurchaseRequest) -> Result<FarmShopView, ApiError> {
        let Some(spec) = shop_item(&req.id) else {
            return Err(ApiError::new(
                BizCode::NotFound,
                t("server.game.shop.notFound", &[("id", req.id.clone().into())]),
            ));
        };
        let at = self.host.now();
        let day = local_day(at);
        let (progress, view) = {
            let mut folded = self.folded.lock();
            if folded.progress.purchased.iter().any(|id| id == spec.id) {
                return Err(ApiError::new(BizCode::Refused, t("server.game.shop.alreadyOwned", &[])));
            }
            if folded.progress.coins < spec.price {
                return Err(ApiError::new(
                    BizCode::Refused,
                    t(
                        "server.game.shop.notEnoughCoins",
                        &[("need", spec.price.into()), ("have", folded.progress.coins.into())],
                    ),
                ));
            }
            let entry = LedgerEntry::Purchased(LedgerEntryPurchased {
                at,
                item_id: spec.id.to_string(),
                item_kind: spec.kind,
                price: spec.price,
            });
            let line = serde_json::to_string(&entry).map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?;
            let guard = self.writer_tx.lock();
            let Some(tx) = guard.as_ref() else {
                return Err(ApiError::new(BizCode::ServiceUnavailable, "game ledger closed"));
            };
            if !tx.try_send(line) {
                return Err(ApiError::new(BizCode::InternalError, "ledger write failed: queue full or closed"));
            }
            let (mut next, _) = progress_step(&folded, &entry);
            let daily = daily_board_for(&next.seen.daily, &day);
            next.progress.daily = Some(daily.clone());
            let progress = next.progress.clone();
            let view = FarmShopView {
                coins: progress.coins,
                items: shop_items_view(&progress.purchased, None),
                daily,
            };
            *folded = next;
            (progress, view)
        };
        self.host.set_progress(Some(progress));
        self.host.mark_dirty(SliceMask::FARM);
        Ok(view)
    }
}

/// Every row of the acceptance table passed or does not apply, and there is at least one.
fn all_passed(p: vibevalley_protocol::AcceptanceProgress) -> bool {
    p.total > 0 && p.failed == 0 && p.pending == 0
}

#[cfg(test)]
mod tests {
    use std::time::{Duration, Instant};

    use vibevalley_kit::core::time::{ManualClock, SharedClock, system_clock};
    use vibevalley_protocol::{ExecutionPolicy, Phase, PhaseWorking, SessionAction, SessionController, SessionPermissionMode};

    use super::*;

    struct FakeFarmHost {
        clock: SharedClock,
        tasks: TaskGroup,
        commits: Mutex<Option<CommitCount>>,
        progress: Mutex<Option<Progress>>,
        effects: Mutex<Vec<GameEffect>>,
        dirty: Mutex<SliceMask>,
    }

    impl FakeFarmHost {
        fn new(clock: SharedClock) -> Arc<Self> {
            Arc::new(Self {
                clock,
                tasks: TaskGroup::new(),
                commits: Mutex::new(None),
                progress: Mutex::new(None),
                effects: Mutex::new(Vec::new()),
                dirty: Mutex::new(SliceMask::NONE),
            })
        }

        fn effect_count(&self) -> usize {
            self.effects.lock().len()
        }

        async fn shutdown(&self) {
            self.tasks.shutdown(Duration::from_secs(2)).await;
        }
    }

    impl FarmHost for FakeFarmHost {
        fn now(&self) -> Millis {
            self.clock.now_ms()
        }

        fn task_group(&self) -> &TaskGroup {
            &self.tasks
        }

        fn commits_snapshot(&self) -> Option<CommitCount> {
            self.commits.lock().clone()
        }

        fn set_commits(&self, commits: Option<CommitCount>) {
            *self.commits.lock() = commits;
        }

        fn set_progress(&self, progress: Option<Progress>) {
            *self.progress.lock() = progress;
        }

        fn push_farm_effects(&self, effects: Vec<GameEffect>) {
            self.effects.lock().extend(effects);
        }

        fn mark_dirty(&self, mask: SliceMask) {
            *self.dirty.lock() |= mask;
        }

        fn count_repo_contributions(&self, _git_emails: Vec<String>) -> FarmBoxFuture<'_, Vec<Repo>> {
            Box::pin(async { Vec::new() })
        }

        fn all_issues(&self) -> FarmBoxFuture<'_, Vec<Issue>> {
            Box::pin(async { Vec::new() })
        }

        fn issue_for_session(&self, _session_id: String) -> FarmBoxFuture<'_, Option<Issue>> {
            Box::pin(async { None })
        }
    }

    fn working_phase(since: i64) -> Phase {
        Phase::Working(PhaseWorking {
            since,
            quiet_since: None,
            retry: None,
            doing: Doing {
                action: SessionAction::None,
                label: String::new(),
            },
        })
    }

    fn workspace_session(id: &str, working: bool) -> Session {
        let mut s = Session::new(
            id,
            SessionController::User,
            format!("chat-{id}"),
            "antigravity",
            ExecutionPolicy::DirectCwd {
                repo: None,
                permission_mode: SessionPermissionMode::AcceptEdits,
            },
            1,
        );
        s.profile = Some("antigravity".into());
        if working {
            s.phase = working_phase(1);
        }
        s
    }

    fn issue_worker(id: &str, _issue: &str, working: bool, at: i64) -> Session {
        let mut s = Session::new(
            id,
            SessionController::IssueBoard,
            format!("worker-{id}"),
            "scripted",
            ExecutionPolicy::DirectCwd {
                repo: Some("demo".into()),
                permission_mode: SessionPermissionMode::Bypass,
            },
            at,
        );
        s.profile = Some("backend".into());
        if working {
            s.phase = working_phase(at);
        }
        s
    }

    #[tokio::test]
    async fn workspace_sessions_are_filtered_from_station_agents_streak_and_full_house() {
        let home = tempfile::tempdir().unwrap();
        let host = FakeFarmHost::new(system_clock());
        let game = Game::open_with_host_async(home.path(), host.clone()).await;

        game.record(LedgerEntry::Harvested(LedgerEntryHarvested {
            at: 0,
            session: "h0".into(),
            agent: Some("backend".into()),
            repo: "demo".into(),
            runtime: "scripted".into(),
            commits: 1,
            cny: None,
            runs: 1,
        }));
        game.want(4);

        let mut ws_list = Vec::new();
        let idle_doing = Doing {
            action: SessionAction::None,
            label: String::new(),
        };
        for i in 1..=6 {
            let ws = workspace_session(&format!("ws{i}"), true);
            game.on_session_hired(&ws, &[]);
            game.on_session_working(&ws, false, &idle_doing);
            ws_list.push(ws);
        }
        game.on_session_reported(&ws_list[0], Outcome::Failed);

        let real = issue_worker("w1", "i1", false, 10);
        let others: Vec<&Session> = ws_list.iter().collect();
        game.on_session_hired(&real, &others);
        game.on_session_working(&real, false, &idle_doing);

        assert_eq!(game.plays_snapshot().get("w1").map(|p| p.station), Some(4));
        let progress = game.progress();
        assert_eq!(progress.agents.get("backend").map(|t| t.hired), Some(1));
        assert!(
            !progress.agents.contains_key("antigravity"),
            "workspace session leaked into agents: {:?}",
            progress.agents
        );
        assert_eq!(progress.streak, 1, "workspace failure reset streak");
        assert_eq!(progress.counts.get("full_house"), None, "workspace sessions triggered FULL_HOUSE");
        assert_eq!(game.asked(), 0, "workspace report triggered commit count");

        let effects_before = host.effect_count();
        game.on_session_reported(&real, Outcome::Failed);
        let progress = game.progress();
        assert_eq!(progress.streak, 0);
        assert_eq!(progress.agents.get("backend").map(|t| t.failed), Some(1));
        assert_eq!(game.asked(), 1);
        assert!(host.effect_count() > effects_before);

        game.close_async().await;
        host.shutdown().await;
    }

    #[tokio::test(start_paused = true)]
    async fn commit_counter_loop_debounces_bursts_and_ticks_periodically_on_virtual_clock() {
        use std::sync::atomic::{AtomicUsize, Ordering};

        let soon = Arc::new(Notify::new());
        let cancel = CancellationToken::new();
        let runs = Arc::new(AtomicUsize::new(0));
        let wall_start = Instant::now();

        let task = vibevalley_kit::task::spawn({
            let soon = soon.clone();
            let cancel = cancel.clone();
            let runs = runs.clone();
            async move {
                run_commit_counter_loop(soon, cancel, move || {
                    let runs = runs.clone();
                    async move {
                        runs.fetch_add(1, Ordering::SeqCst);
                        true
                    }
                })
                .await;
            }
        });

        tokio::task::yield_now().await;
        assert_eq!(runs.load(Ordering::SeqCst), 1);

        soon.notify_one();
        tokio::task::yield_now().await;
        tokio::time::advance(Duration::from_secs(5)).await;
        soon.notify_one();
        tokio::task::yield_now().await;
        tokio::time::advance(COUNT_AFTER_RUN - Duration::from_secs(5) - Duration::from_millis(1)).await;
        tokio::task::yield_now().await;
        assert_eq!(runs.load(Ordering::SeqCst), 1, "debounced count must not fire before 15s");

        tokio::time::advance(Duration::from_millis(1)).await;
        tokio::task::yield_now().await;
        assert_eq!(runs.load(Ordering::SeqCst), 2, "debounced count must fire at 15s");

        tokio::time::advance(COUNT_EVERY - COUNT_AFTER_RUN - Duration::from_millis(1)).await;
        tokio::task::yield_now().await;
        assert_eq!(runs.load(Ordering::SeqCst), 2, "periodic count must not fire before 120s");

        tokio::time::advance(Duration::from_millis(1)).await;
        tokio::task::yield_now().await;
        assert_eq!(runs.load(Ordering::SeqCst), 3, "periodic count must fire at 120s");

        cancel.cancel();
        task.await.unwrap();
        assert!(
            wall_start.elapsed() < Duration::from_secs(1),
            "120s virtual-clock schedule must finish instantaneously, took {:?}",
            wall_start.elapsed()
        );
    }

    #[tokio::test]
    async fn want_station_window_uses_injected_clock_without_sleeping() {
        let home = tempfile::tempdir().unwrap();
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let host = FakeFarmHost::new(clock.clone());
        let game = Game::open_with_host_async(home.path(), host.clone()).await;

        game.want(4);
        let at_inside = clock.advance(Duration::from_millis((WANT_STATION_FOR_MS - 1) as u64));
        let w_in = issue_worker("w-in", "i1", false, at_inside);
        game.on_session_hired(&w_in, &[]);
        assert_eq!(game.plays_snapshot().get("w-in").map(|p| p.station), Some(4));

        game.want(5);
        let at_expired = clock.advance(Duration::from_millis(WANT_STATION_FOR_MS as u64));
        let w_out = issue_worker("w-out", "i2", false, at_expired);
        game.on_session_hired(&w_out, &[&w_in]);
        assert_eq!(game.progress().agents.get("backend").map(|t| t.hired), Some(2));
        assert_ne!(
            game.plays_snapshot().get("w-out").map(|p| p.station),
            Some(5),
            "expired station wish must not be applied"
        );

        game.close_async().await;
        host.shutdown().await;
    }

    #[tokio::test]
    async fn seed_doing_and_leave_manage_farm_plays_inside_game() {
        let home = tempfile::tempdir().unwrap();
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let host = FakeFarmHost::new(clock);
        let game = Game::open_with_host_async(home.path(), host.clone()).await;

        let w1 = issue_worker("w1", "i1", true, 100);
        let w2 = issue_worker("w2", "i2", false, 101);
        let ws = workspace_session("ws1", true);
        game.seed_sessions(&[w1.clone(), ws.clone(), w2.clone()]);

        let plays = game.plays_snapshot();
        assert_eq!(plays.get("w1").map(|p| p.station), Some(0));
        assert_eq!(plays.get("w2").map(|p| p.station), Some(1));
        assert!(!plays.contains_key("ws1"));

        game.on_session_doing(
            &w1,
            250,
            &Doing {
                action: SessionAction::EditFile,
                label: "src/lib.rs".into(),
            },
        );
        game.on_session_doing(
            &ws,
            260,
            &Doing {
                action: SessionAction::ReadFile,
                label: "README.md".into(),
            },
        );
        let plays = game.plays_snapshot();
        assert_eq!(plays.get("w1").map(|p| p.tools_this_run), Some(1));
        assert_eq!(plays.get("w1").map(|p| p.files.as_slice()), Some(&["src/lib.rs".to_string()][..]));
        assert!(!plays.contains_key("ws1"));

        game.on_session_left(&w1, None, None);
        assert!(!game.plays_snapshot().contains_key("w1"));
        assert!(game.plays_snapshot().contains_key("w2"));

        game.close_async().await;
        host.shutdown().await;
    }

    #[tokio::test]
    async fn on_session_left_records_harvested_only_for_merged_hired_workers_with_commits() {
        let home = tempfile::tempdir().unwrap();
        let clock = Arc::new(ManualClock::new(1_700_000_000_000));
        let host = FakeFarmHost::new(clock);
        let game = Game::open_with_host_async(home.path(), host.clone()).await;

        let w1 = issue_worker("w1", "i1", false, 100);
        let w2 = issue_worker("w2", "i2", false, 101);
        let w3 = issue_worker("w3", "i3", false, 102);
        game.seed_sessions(&[w1.clone(), w2.clone(), w3.clone()]);

        game.on_session_left(&w2, Some(SessionClose::Completed), None);
        game.on_session_left(&w3, Some(SessionClose::Merged), Some(0));
        assert!(!game.plays_snapshot().contains_key("w2"));
        assert!(!game.plays_snapshot().contains_key("w3"));
        assert_eq!(game.progress().counts.get("harvests"), None);
        assert_eq!(game.progress().coins, 0);

        game.on_session_left(&w1, Some(SessionClose::Merged), Some(2));
        assert!(!game.plays_snapshot().contains_key("w1"));
        let progress = game.progress();
        assert_eq!(progress.counts.get("harvests"), Some(&1));
        assert_eq!(progress.streak, 1);
        assert!(progress.coins >= progress::harvest_coins(2, 1));
        assert_eq!(progress.agents.get("backend").map(|t| t.harvested), Some(1));

        game.close_async().await;
        host.shutdown().await;
    }
}
