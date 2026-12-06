//! Issue state coordination (`IssueState`): serializes issue read-modify-write
//! transitions through `ctx.service.issue` and `ctx.service.session`, overlays
//! live session state, and marks dirty slices on `ctx.feed`.

use std::collections::{BTreeSet, HashSet};
use std::path::Path;
use std::sync::Arc;

use v_core::sync::{KeyLock, KeyLockGuard};
use vibevalley_core::{
    BOARD_KEEP_CLOSED_ISSUES, BoardInput, LiveSnapshot, SessionInput, SliceMask, derive_issues, derive_single_issue, overlay_sessions, project_board,
    project_sessions,
};
use vibevalley_protocol::{Issue, Millis, Session, SliceBundle};

pub use super::types::{BoardConfig, BoardError, IssueChange, IssueEnv, Result};
pub(crate) use super::types::{best_pulls_by_issue, derive_all_issues, find_issue};
use crate::agent::runtime::{AtomicTxHook, SessionTx};
pub use crate::agent::runtime::{Opened, RuntimeBoxFuture, Step};
use crate::service::{DatabaseConfig, Service};

/// Atomic transaction hook folding an [`IssueChange`] inside a [`crate::agent::runtime::SessionEngine`] transaction.
struct FoldIssueChangeHook {
    issue_id: String,
    change: IssueChange,
}

impl AtomicTxHook for FoldIssueChangeHook {
    fn apply<'a>(self: Box<Self>, tx: &'a dyn SessionTx, at: Millis) -> RuntimeBoxFuture<'a, std::result::Result<SliceMask, String>> {
        Box::pin(async move {
            let dirty = self.change.dirty_mask();
            if let Some(mut item) = tx.get_issue(&self.issue_id).await? {
                self.change.fold(&mut item, at);
                tx.put_issue(&item).await?;
            }
            Ok(dirty)
        })
    }
}

/// Lightweight issue/session state coordinator backed by narrow [`IssueEnv`] and [`Service`].
///
/// Uses per-issue sharded async locks (completely decoupled from `SessionEngine`'s lock)
/// so unrelated issue edits and session turns never serialize against each other.
pub struct IssueState {
    ctx: Arc<IssueEnv>,
    issue_locks: KeyLock<String>,
}

impl IssueState {
    pub fn new(ctx: Arc<IssueEnv>) -> Self {
        Self {
            ctx,
            issue_locks: KeyLock::new(),
        }
    }

    pub(crate) fn issue_change_hook(&self, issue_id: String, change: IssueChange) -> Box<dyn AtomicTxHook> {
        Box::new(FoldIssueChangeHook { issue_id, change })
    }

    async fn lock_issue(&self, id: &str) -> KeyLockGuard<'_, String> {
        self.issue_locks.lock(id.to_owned()).await
    }

    async fn lock_issues_sorted(&self, ids: impl IntoIterator<Item = String>) -> Vec<KeyLockGuard<'_, String>> {
        let sorted: BTreeSet<String> = ids.into_iter().collect();
        let mut guards = Vec::with_capacity(sorted.len());
        for id in sorted {
            guards.push(self.lock_issue(&id).await);
        }
        guards
    }

    /// Reads the board as stored without taking its lock, for inspection while
    /// another process holds it.
    pub async fn snapshot(path: &Path) -> Result<SliceBundle> {
        let service = Service::open_config(&DatabaseConfig::Sqlite { path: path.to_path_buf() }).await?;
        let stored_sessions = service.session.all().await?;
        let stored_issues = service.issue.all().await?;
        service.close().await;
        let derived_issues = derive_issues(&stored_issues, &stored_sessions);
        let live = LiveSnapshot::default();
        let board = project_board(
            &BoardInput {
                issues: derived_issues.clone(),
                sessions: stored_sessions.clone(),
                ..Default::default()
            },
            &live,
            0,
        );
        let sessions_slice = project_sessions(
            &SessionInput {
                sessions: stored_sessions,
                issues: derived_issues,
                ..Default::default()
            },
            &live,
            0,
        );
        let empty = vibevalley_core::empty_slice_bundle(0);
        Ok(SliceBundle {
            seq: 0,
            board,
            sessions: sessions_slice,
            collab: empty.collab,
            inbox: empty.inbox,
            ops: empty.ops,
            farm: empty.farm,
        })
    }

    pub fn ctx(&self) -> &Arc<IssueEnv> {
        &self.ctx
    }

    pub fn seq(&self) -> i64 {
        self.ctx.feed.seq()
    }

    pub fn mark_dirty(&self, dirty: SliceMask) -> i64 {
        self.ctx.mark_dirty(dirty)
    }

    /// Marks board/inbox/farm slices dirty so derived projections refresh.
    pub async fn refresh_issue(&self, _id: &str) {
        self.ctx.mark_dirty(SliceMask::BOARD | SliceMask::INBOX | SliceMask::FARM);
    }

    pub async fn raw_issues(&self) -> Result<Vec<Issue>> {
        Ok(self.ctx.service.issue.all().await?)
    }

    /// Loads only the active board window (open issues + latest closed window + active session issues)
    /// for slice projections, avoiding full-table reads of archived closed issues.
    pub async fn raw_issues_for_board(&self, include_ids: &[String]) -> Result<Vec<Issue>> {
        Ok(self.ctx.service.issue.list_board_window(BOARD_KEEP_CLOSED_ISSUES, include_ids).await?)
    }

    /// Loads active sessions and the board issue window from a single consistent read transaction.
    pub async fn projection_snapshot(&self) -> Result<(Vec<Session>, Vec<Issue>)> {
        Ok(self
            .ctx
            .service
            .issue
            .board_projection_snapshot(&self.ctx.service.session, BOARD_KEEP_CLOSED_ISSUES)
            .await?)
    }

    pub async fn sessions(&self) -> Result<Vec<Session>> {
        let stored = self.ctx.service.session.all().await?;
        let overlays = self.ctx.live.core_session_overlays();
        Ok(overlay_sessions(&stored, &overlays))
    }

    pub async fn issues_and_sessions(&self) -> Result<(Vec<Issue>, Vec<Session>)> {
        let (raw_issues, sessions, pulls) = tokio::try_join!(self.raw_issues(), self.sessions(), async {
            self.ctx.service.pull.list().await.map_err(BoardError::from)
        })?;
        let pulls_by_issue = best_pulls_by_issue(&pulls);
        let mut derived = derive_all_issues(&raw_issues, &sessions);
        for issue in &mut derived {
            if let Some(pr) = pulls_by_issue.get(&issue.id) {
                issue.pull_request = Some(pr.clone());
            }
        }
        Ok((derived, sessions))
    }

    pub async fn issues(&self) -> Result<Vec<Issue>> {
        self.issues_and_sessions().await.map(|(issues, _)| issues)
    }

    async fn derive_single_issue(&self, target: Issue) -> Result<Issue> {
        let descendants = self.ctx.service.issue.list_descendants(&target.id).await?;
        let mut session_ids: HashSet<String> = HashSet::new();
        let mut issue_ids: Vec<String> = Vec::with_capacity(1 + descendants.len());
        issue_ids.push(target.id.clone());
        if let Some(sid) = target.latest_session_id() {
            session_ids.insert(sid.clone());
        }
        for child in &descendants {
            issue_ids.push(child.id.clone());
            if let Some(sid) = child.latest_session_id() {
                session_ids.insert(sid.clone());
            }
        }
        let sid_vec: Vec<String> = session_ids.into_iter().collect();
        let (stored_sessions, pull) = tokio::try_join!(
            self.ctx.service.sessions_for_issues(&sid_vec, &issue_ids),
            self.ctx.service.pull.for_issue(&target.id),
        )?;
        let overlays = self.ctx.live.core_session_overlays();
        let sessions = overlay_sessions(&stored_sessions, &overlays);
        let mut derived = derive_single_issue(&target, &descendants, &sessions);
        derived.pull_request = pull;
        Ok(derived)
    }

    /// By id, number or `#number`. Uses indexed lookup + local subtree derivation (no full-table scan).
    pub async fn issue(&self, reference: &str) -> Result<Option<Issue>> {
        let Some(target) = self.ctx.service.issue.get_by_ref(reference).await? else {
            return Ok(None);
        };
        Ok(Some(self.derive_single_issue(target).await?))
    }

    pub async fn session(&self, id: &str) -> Result<Option<Session>> {
        let Some(stored) = self.ctx.service.session.get(id).await? else {
            return Ok(None);
        };
        let overlays = self.ctx.live.core_session_overlays();
        Ok(overlay_sessions(&[stored], &overlays).into_iter().next())
    }

    /// A session that left the board, as it was when it did.
    pub async fn past_session(&self, id: &str) -> Option<Session> {
        self.ctx.service.session.past(id).await.ok().flatten()
    }

    /// Applies `change` to issue `id` under a per-issue sharded lock (no full-table scan, no
    /// cross-issue or cross-session lock contention) and returns the locally derived issue.
    pub async fn change(&self, id: &str, change: IssueChange) -> Result<Issue> {
        let dirty = change.dirty_mask();
        let record_episode = matches!(change, IssueChange::Delivered(..));
        let resolved_id = self.ctx.service.issue.get_by_ref(id).await?.ok_or_else(|| BoardError::NoIssue(id.into()))?.id;

        let id_owned = id.to_owned();
        let (saved_issue, _) = v_db::tx(self.ctx.service.as_ref())
            .locked(&self.issue_locks, resolved_id.clone())
            .attempts(5)
            .retry_if(|err: &BoardError| matches!(err, BoardError::Store(e) if e.is_revision_conflict()))
            .run({
                let ctx = self.ctx.clone();
                let change = change.clone();
                let resolved_id = resolved_id.clone();
                let id_owned = id_owned.clone();
                move |tx| {
                    let ctx = ctx.clone();
                    let change = change.clone();
                    let resolved_id = resolved_id.clone();
                    let id_owned = id_owned.clone();
                    async move {
                        let (mut issue, expected_rev) = ctx
                            .service
                            .issue
                            .get_with_revision_in_tx(tx.conn(), &resolved_id)
                            .await?
                            .ok_or_else(|| BoardError::NoIssue(id_owned))?;
                        let session = if record_episode && let Some(sid) = issue.latest_session_id() {
                            match ctx.service.session.get(sid).await.ok().flatten() {
                                Some(s) => Some(s),
                                None => ctx.service.session.past(sid).await.ok().flatten(),
                            }
                        } else {
                            None
                        };
                        let was_closed = issue.status.is_closed();
                        let at = ctx.now();
                        change.fold(&mut issue, at);
                        let settled = (!was_closed && issue.status.is_closed()).then(|| {
                            crate::context::OutboxEvent::IssueSettled(crate::context::OutboxIssueSettled {
                                issue_id: issue.id.clone(),
                                status: issue.status,
                                at,
                            })
                        });
                        let episode = record_episode.then(|| {
                            let agent = issue
                                .assigned_agent()
                                .map(str::to_string)
                                .or_else(|| session.as_ref().and_then(|s| s.profile.clone()))
                                .unwrap_or_else(|| vibevalley_protocol::DEFAULT_ORCHESTRATOR.to_string());
                            let title_text = vibevalley_core::text::clip(&issue.title, 120);
                            let title = format!("#{} {title_text}", issue.number);
                            let summary = session
                                .as_ref()
                                .and_then(|s| s.last_run.as_ref())
                                .map(|r| r.summary.as_str())
                                .filter(|s| !s.trim().is_empty())
                                .or_else(|| issue.answer.as_ref().map(|a| a.conclusion.as_str()).filter(|s| !s.trim().is_empty()))
                                .or_else(|| (!issue.description.trim().is_empty()).then_some(issue.description.as_str()));
                            let text = match summary {
                                Some(s) => format!("{title}：{}", vibevalley_core::text::clip(s, 600)),
                                None => title.clone(),
                            };
                            crate::context::OutboxEvent::IssueEpisode {
                                agent,
                                title: Some(title),
                                text,
                                repo: issue.repo.clone(),
                                session: issue.latest_session_id().cloned(),
                            }
                        });
                        ctx.service.issue.put_checked_in_tx(tx.conn(), &issue, expected_rev).await?;
                        let has_outbox = episode.is_some() || settled.is_some();
                        if let Some(ev) = episode {
                            ctx.outbox.enqueue_event_in_tx(tx.conn(), &ev).await.map_err(BoardError::Api)?;
                        }
                        if let Some(ev) = settled {
                            ctx.outbox.enqueue_event_in_tx(tx.conn(), &ev).await.map_err(BoardError::Api)?;
                        }
                        tx.on_commit(move || {
                            ctx.mark_dirty(dirty);
                            if has_outbox {
                                ctx.outbox.wake();
                            }
                        });
                        Ok(issue)
                    }
                }
            })
            .await?;
        self.derive_single_issue(saved_issue).await
    }

    pub async fn put_issues(&self, issues: &[Issue]) -> Result<()> {
        let _guards = self.lock_issues_sorted(issues.iter().map(|i| i.id.clone())).await;
        let dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
        self.ctx.service.issue.put_batch(issues).await?;
        self.ctx.mark_dirty(dirty);
        Ok(())
    }

    pub async fn remove_issue(&self, id: &str) -> Result<()> {
        let _guard = self.lock_issue(id).await;
        let dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
        self.ctx.service.issue.remove(id).await?;
        self.ctx.mark_dirty(dirty);
        Ok(())
    }

    /// The next sequence number for `counter`, strictly above `at_least`.
    /// Serialized atomically by the database `seq_counter` UPSERT (no global process lock).
    pub async fn next(&self, counter: &str, at_least: i64) -> Result<i64> {
        Ok(self.ctx.service.next_seq(counter, at_least).await?)
    }
}
