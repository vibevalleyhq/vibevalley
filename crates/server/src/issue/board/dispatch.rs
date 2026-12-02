use std::sync::Weak;

use vibevalley_protocol::{ApiError, BizCode, Issue, IssueStatus, RunTriggerKind, Session};

use super::super::execution_port::{DispatchIssueRun, DispatchedRun};
use super::super::store::{BoardError, IssueChange, Result};
use super::helpers::{combine_words, effective_limits};
use super::{Board, Sent};

impl Board {
    /// A round for a session still on the board needs room now (the
    /// delivery is refused); a new session may wait in todo.
    pub(in crate::issue) async fn room_for_round_async(&self, issue: &Issue) -> Result<()> {
        let Some(session) = self.on_board_async(issue).await else { return Ok(()) };
        let (space, repo) = self.room_async(issue, &session.id).await;
        if space == 0 || repo == 0 {
            let sessions = self.sessions_async().await?;
            let busy = sessions.iter().filter(|s| s.phase.is_working()).count();
            let per_repo = self.config().per_repo;
            return Err(BoardError::NoRoom(format!(
                "{busy} sessions work in the space (limit {}), {} in this repository",
                self.config().space_limit,
                per_repo.saturating_sub(repo.min(per_repo))
            )));
        }
        Ok(())
    }

    /// Sends queued issues while there is room, in board order.
    pub async fn refresh_queue_async(&self) -> Result<()> {
        self.refresh_queue_unlocked_async().await;
        self.retry_replies_unlocked_async().await;
        Ok(())
    }

    pub(in crate::issue) async fn refresh_queue_unlocked_async(&self) {
        if !self.execution.supports_direct_dispatch() {
            return;
        }
        let queued = {
            let _work = self.work.lock().await;
            match self.issues_async().await {
                Ok(issues) => issues
                    .into_iter()
                    .filter(|t| t.status == IssueStatus::Todo && t.queued_at.is_some() && !t.mandate.is_paused())
                    .map(|t| t.id)
                    .collect::<Vec<_>>(),
                Err(e) => {
                    eprintln!("vibevalley: reading queued issues: {e}");
                    return;
                }
            }
        };
        for id in queued {
            if let Err(e) = self.send_queued_unlocked_async(&id).await {
                // One that cannot go any more leaves the queue.
                tracing::warn!(issue_id = %id, error = %e, "issue.board queued issue could not be sent; unqueuing");
                let _work = self.work.lock().await;
                if let Err(err) = self.change_async(&id, IssueChange::Unqueued).await {
                    tracing::warn!(issue_id = %id, error = %err, "issue.board failed to persist Unqueued state");
                }
            }
        }
    }

    pub(in crate::issue) async fn refresh_queue_locked_async(&self) {
        if !self.execution.supports_direct_dispatch() {
            return;
        }
        let issues = match self.issues_async().await {
            Ok(issues) => issues,
            Err(e) => {
                tracing::warn!(error = %e, "issue.board failed to read queued issues");
                return;
            }
        };
        let queued: Vec<String> = issues
            .iter()
            .filter(|t| t.status == IssueStatus::Todo && t.queued_at.is_some() && !t.mandate.is_paused())
            .map(|t| t.id.clone())
            .collect();
        for id in queued {
            if let Err(e) = self.send_async(&id, None, RunTriggerKind::Issue).await {
                // One that cannot go any more leaves the queue.
                tracing::warn!(issue_id = %id, error = %e, "issue.board queued issue could not be sent; unqueuing");
                if let Err(err) = self.change_async(&id, IssueChange::Unqueued).await {
                    tracing::warn!(issue_id = %id, error = %err, "issue.board failed to persist Unqueued state");
                }
            }
        }
    }

    /// Room left for one more session on `issue`: in the space, and in its repository.
    /// Direct workspace chat sessions do not count toward issue board concurrency limits.
    pub(in crate::issue) async fn room_async(&self, issue: &Issue, except: &str) -> (usize, usize) {
        let sessions = self.sessions_async().await.unwrap_or_default();
        let all_issues = self.issues_async().await.unwrap_or_default();
        let board_sessions: Vec<Session> = sessions.into_iter().filter(|h| h.is_board_worker()).collect();
        let (space_limit, per_repo) = effective_limits(self.config());
        let repo_str = issue.repo.as_deref().unwrap_or("");
        let room = vibevalley_core::rules::room_left(&board_sessions, repo_str, space_limit, per_repo, except);
        let mut farm = room.farm;
        let mut repo_room = room.repo.unwrap_or(usize::MAX);
        let in_flight = self.in_flight.lock();
        for (inflight_id, inflight_repo) in in_flight.iter() {
            if inflight_id == &issue.id {
                continue;
            }
            let materialized = board_sessions
                .iter()
                .any(|s| vibevalley_protocol::session_issue_id(&all_issues, &s.id) == Some(inflight_id.as_str()) && s.phase.is_working());
            if materialized {
                continue;
            }
            if space_limit > 0 {
                farm = farm.saturating_sub(1);
            }
            if per_repo > 0 && inflight_repo.as_deref().unwrap_or("") == repo_str {
                repo_room = repo_room.saturating_sub(1);
            }
        }
        (farm, repo_room)
    }

    async fn stash_words_async(&self, issue: &Issue, session: Option<&Session>, words: Option<&str>) -> Result<()> {
        let Some(w) = words.map(str::trim).filter(|s| !s.is_empty()) else {
            return Ok(());
        };
        if let Some(s) = session {
            let key = format!("queued:{}:{}", issue.id, self.state.next_async("queued_msg", 0).await?);
            self.execution.enqueue_session_words(&s.id, &key, w).await?;
        } else {
            self.record_pre_hire_words_async(issue, w, None).await?;
        }
        Ok(())
    }

    async fn take_dispatch_words_async(
        &self,
        session: Option<&Session>,
        words: Option<String>,
    ) -> Result<(Option<String>, Vec<i64>, Vec<String>, Option<String>)> {
        let Some(s) = session else {
            return Ok((words.clone(), Vec::new(), Vec::new(), words));
        };
        let claimed = self.execution.claim_issue_comments(&s.id).await?;
        let combined = combine_words(claimed.parts, words.clone());
        Ok((combined, claimed.claimed_ids, claimed.heard_ids, words))
    }

    async fn settle_dispatch_words_async(
        &self,
        issue: &Issue,
        session: Option<&Session>,
        claimed_ids: &[i64],
        explicit_words: Option<&str>,
        run_id: Option<&str>,
        err: Option<&BoardError>,
    ) {
        match err {
            None => {
                self.execution.settle_mailboxes(claimed_ids, run_id, true).await;
            }
            Some(_) => {
                self.execution.settle_mailboxes(claimed_ids, None, false).await;
                if let Err(e) = self.stash_words_async(issue, session, explicit_words).await {
                    tracing::warn!(issue_id = %issue.id, error = %e, "issue.board failed to preserve retry words after dispatch error");
                }
                if let Err(e) = self.change_async(&issue.id, IssueChange::Unqueued).await {
                    tracing::warn!(issue_id = %issue.id, error = %e, "issue.board failed to unqueue issue after dispatch error");
                }
            }
        }
    }

    async fn send_queued_unlocked_async(&self, id: &str) -> Result<Option<Sent>> {
        let _issue_guard = self.issue_lock(id).await;
        // Re-check under the per-issue lock: another caller (e.g. `move_to_async`) may have
        // already dispatched or unqueued this issue between the queue snapshot and lock acquisition.
        let still_queued = {
            let _work = self.work.lock().await;
            let issue = self.stored_async(id).await?;
            issue.status == IssueStatus::Todo && issue.queued_at.is_some() && !issue.mandate.is_paused()
        };
        if !still_queued {
            return Ok(None);
        }
        self.send_for_issue_async(id, None, RunTriggerKind::Issue).await.map(Some)
    }

    /// Explicit L4 orchestration entry point for starting or continuing an issue run via
    /// [`crate::issue::IssueExecutionPort`] in response to a [`vibevalley_core::DispatchAction::StartRun`].
    pub(crate) async fn dispatch_from_orchestration(&self, id: &str, kind: RunTriggerKind) -> Result<Sent> {
        let _issue_guard = self.issue_lock(id).await;
        self.send_for_issue_inner(id, None, kind, true).await
    }

    pub(in crate::issue) fn send_for_issue_async<'a>(
        &'a self,
        id: &'a str,
        words: Option<String>,
        kind: RunTriggerKind,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Sent>> + Send + 'a>> {
        Box::pin(self.send_for_issue_inner(id, words, kind, false))
    }

    async fn send_for_issue_inner(&self, id: &str, words: Option<String>, kind: RunTriggerKind, force_dispatch: bool) -> Result<Sent> {
        let (issue, session, _slot_guard, combined, claimed_ids, heard_ids, explicit_words) = {
            let _work = self.work.lock().await;
            let issue = self.stored_async(id).await?;
            if issue.mandate.is_paused() {
                return Err(BoardError::Api(ApiError::new(
                    BizCode::IssueRefused,
                    "工单已由人工暂停，等待用户明确恢复".to_string(),
                )));
            }
            let all_issues = self.issues_async().await?;
            let blocked = vibevalley_core::blocked_issues(&issue, &all_issues);
            let session = self.on_board_async(&issue).await;
            if !force_dispatch && !self.execution.supports_direct_dispatch() {
                self.stash_words_async(&issue, session.as_ref(), words.as_deref()).await?;
                return Ok(Sent::Queued { blocked_by: blocked });
            }
            let (space, repo) = self.room_async(&issue, session.as_ref().map(|s| s.id.as_str()).unwrap_or("")).await;
            if !blocked.is_empty() || space == 0 || repo == 0 {
                self.stash_words_async(&issue, session.as_ref(), words.as_deref()).await?;
                return Ok(Sent::Queued { blocked_by: blocked });
            }
            let slot_guard = self.reserve_in_flight(&issue);
            let (combined, claimed_ids, heard_ids, explicit_words) = self.take_dispatch_words_async(session.as_ref(), words).await?;
            (issue, session, slot_guard, combined, claimed_ids, heard_ids, explicit_words)
        };
        let result = self.dispatch_via_port(&issue, session.clone(), combined, heard_ids, kind).await;
        drop(_slot_guard);
        match result {
            Ok(DispatchedRun { session_id, run_id }) => {
                self.settle_dispatch_words_async(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), run_id.as_deref(), None)
                    .await;
                Ok(Sent::Working { session: session_id })
            }
            Err(e) => {
                let _work = self.work.lock().await;
                self.settle_dispatch_words_async(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), None, Some(&e))
                    .await;
                Err(e)
            }
        }
    }

    async fn dispatch_via_port(
        &self,
        issue: &Issue,
        session: Option<Session>,
        words: Option<String>,
        heard_ids: Vec<String>,
        kind: RunTriggerKind,
    ) -> Result<DispatchedRun> {
        let had_session = session.is_some();
        let prompt_description = self.read_body_note_markdown_async(issue).await;
        let acceptance = self.acceptance_rows_async(issue).await;
        let (local_cwd, thread_meta, pre_hire_words) = if had_session {
            (None, None, Vec::new())
        } else {
            let local_cwd = self.resolve_issue_cwd_async(issue, true).await;
            let pre_hire = self.ctx.service.channel.pre_hire_thread_words(&issue.id).await?;
            let (thread_meta, thread_bodies) = match pre_hire {
                Some((tid, latest, bodies)) => (Some((tid, latest)), bodies),
                None => (None, Vec::new()),
            };
            (local_cwd, thread_meta, thread_bodies)
        };
        let dispatched = self
            .execution
            .dispatch_issue_run(DispatchIssueRun {
                issue: issue.clone(),
                session,
                words,
                prompt_description,
                acceptance,
                heard_ids,
                kind,
                local_cwd,
                pre_hire_words,
            })
            .await?;
        if had_session {
            let _ = self.change_async(&issue.id, IssueChange::Unqueued).await;
        } else if let Some((thread_id, latest)) = thread_meta
            && latest > 0
        {
            let port = self.thread_port.read().as_ref().and_then(Weak::upgrade);
            if let Some(port) = port {
                port.seat_worker_caught_up(&issue.id, &dispatched.session_id, latest).await;
            } else if let Err(err) = self
                .ctx
                .service
                .channel
                .set_read_cursor(&dispatched.session_id, &thread_id, latest, self.ctx.now())
                .await
            {
                tracing::warn!(issue_id = %issue.id, session_id = %dispatched.session_id, error = %err, "issue.hire failed to seat worker cursor");
            }
        }
        Ok(dispatched)
    }

    /// Starts (or continues) the issue's session when its blockers are done
    /// and there is room; else it waits in todo and `refresh_queue_async` sends
    /// it later. Holds `work`.
    pub(in crate::issue) fn send_async<'a>(
        &'a self,
        id: &'a str,
        words: Option<String>,
        kind: RunTriggerKind,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Sent>> + Send + 'a>> {
        Box::pin(async move {
            let issue = self.stored_async(id).await?;
            if issue.mandate.is_paused() {
                return Err(BoardError::Api(ApiError::new(
                    BizCode::IssueRefused,
                    "工单已由人工暂停，等待用户明确恢复".to_string(),
                )));
            }
            let all_issues = self.issues_async().await?;
            let blocked = vibevalley_core::blocked_issues(&issue, &all_issues);
            let session = self.on_board_async(&issue).await;
            if !self.execution.supports_direct_dispatch() {
                self.stash_words_async(&issue, session.as_ref(), words.as_deref()).await?;
                return Ok(Sent::Queued { blocked_by: blocked });
            }
            let (space, repo) = self.room_async(&issue, session.as_ref().map(|s| s.id.as_str()).unwrap_or("")).await;
            if !blocked.is_empty() || space == 0 || repo == 0 {
                self.stash_words_async(&issue, session.as_ref(), words.as_deref()).await?;
                return Ok(Sent::Queued { blocked_by: blocked });
            }
            let (combined, claimed_ids, heard_ids, explicit_words) = self.take_dispatch_words_async(session.as_ref(), words).await?;
            let result = self.dispatch_via_port(&issue, session.clone(), combined, heard_ids, kind).await;
            match result {
                Ok(DispatchedRun { session_id, run_id }) => {
                    self.settle_dispatch_words_async(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), run_id.as_deref(), None)
                        .await;
                    Ok(Sent::Working { session: session_id })
                }
                Err(e) => {
                    // Not sent: it leaves the queue, the words stay for the next try.
                    self.settle_dispatch_words_async(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), None, Some(&e))
                        .await;
                    Err(e)
                }
            }
        })
    }
}
