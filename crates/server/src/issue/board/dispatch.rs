use vibevalley_protocol::{ApiError, BizCode, Issue, IssueStatus, RunTriggerKind, Session};

use super::super::execution_port::{DispatchIssueRun, DispatchedRun};
use super::super::store::{BoardError, IssueChange, Result};
use super::helpers::{combine_words, effective_limits};
use super::{Board, Sent};

impl Board {
    /// A round for a session still on the board needs room now (the
    /// delivery is refused); a new session may wait in todo.
    pub(in crate::issue) async fn room_for_round(&self, issue: &Issue) -> Result<()> {
        let Some(session) = self.on_board(issue).await else { return Ok(()) };
        let (space, repo) = self.room(issue, &session.id).await;
        if space == 0 || repo == 0 {
            let sessions = self.sessions().await?;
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
    pub async fn refresh_queue(&self) -> Result<()> {
        self.refresh_queue_unlocked().await;
        self.retry_replies_unlocked().await;
        Ok(())
    }

    pub(crate) async fn refresh_queue_unlocked(&self) {
        if !self.execution.supports_direct_dispatch() {
            return;
        }
        let queued = {
            let _work = self.work.lock().await;
            match self.issues().await {
                Ok(issues) => issues
                    .into_iter()
                    .filter(|t| t.status == IssueStatus::Todo && t.queued_at.is_some() && !t.mandate.is_paused())
                    .map(|t| t.id)
                    .collect::<Vec<_>>(),
                Err(e) => {
                    tracing::warn!(error = %e, "failed to list queued issues");
                    return;
                }
            }
        };
        for id in queued {
            if let Err(e) = self.send_queued_unlocked(&id).await {
                // One that cannot go any more leaves the queue.
                tracing::warn!(issue_id = %id, error = %e, "issue.board queued issue could not be sent; unqueuing");
                let _work = self.work.lock().await;
                if let Err(err) = self.change(&id, IssueChange::Unqueued).await {
                    tracing::warn!(issue_id = %id, error = %err, "issue.board failed to persist Unqueued state");
                }
            }
        }
    }

    pub(in crate::issue) async fn refresh_queue_locked(&self) {
        if !self.execution.supports_direct_dispatch() {
            return;
        }
        let issues = match self.issues().await {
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
            if let Err(e) = self.send(&id, None, RunTriggerKind::Issue).await {
                // One that cannot go any more leaves the queue.
                tracing::warn!(issue_id = %id, error = %e, "issue.board queued issue could not be sent; unqueuing");
                if let Err(err) = self.change(&id, IssueChange::Unqueued).await {
                    tracing::warn!(issue_id = %id, error = %err, "issue.board failed to persist Unqueued state");
                }
            }
        }
    }

    /// Room left for one more session on `issue`: in the space, and in its repository.
    /// Direct workspace chat sessions do not count toward issue board concurrency limits.
    pub(in crate::issue) async fn room(&self, issue: &Issue, except: &str) -> (usize, usize) {
        // Snapshot in-flight reservations *before* querying persisted sessions/issues:
        // a concurrent dispatcher drops its `InFlightGuard` only after `dispatch_via_port`
        // has committed the new session to SQLite. Snapshotting first guarantees every
        // concurrent dispatch is observed either in `in_flight` or in `sessions()`.
        let in_flight: Vec<(String, Option<String>)> = self.in_flight.lock().iter().map(|(k, v)| (k.clone(), v.clone())).collect();
        let sessions = self.sessions().await.unwrap_or_default();
        let all_issues = self.issues().await.unwrap_or_default();
        let board_sessions: Vec<Session> = sessions.into_iter().filter(|h| h.is_board_worker()).collect();
        let (space_limit, per_repo) = effective_limits(self.config());
        let repo_str = issue.repo.as_deref().unwrap_or("");
        let room = vibevalley_core::rules::room_left(&board_sessions, repo_str, space_limit, per_repo, except);
        let mut farm = room.farm;
        let mut repo_room = room.repo.unwrap_or(usize::MAX);
        for (inflight_id, inflight_repo) in &in_flight {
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

    async fn stash_words(&self, issue: &Issue, session: Option<&Session>, words: Option<&str>) -> Result<()> {
        let Some(w) = words.map(str::trim).filter(|s| !s.is_empty()) else {
            return Ok(());
        };
        if let Some(s) = session {
            let key = format!("queued:{}:{}", issue.id, self.state.next("queued_msg", 0).await?);
            self.execution.enqueue_session_words(&s.id, &key, w).await?;
        } else {
            self.record_pre_hire_words(issue, w, None).await?;
        }
        Ok(())
    }

    async fn take_dispatch_words(&self, session: Option<&Session>, words: Option<String>) -> Result<(Option<String>, Vec<i64>, Vec<String>, Option<String>)> {
        let Some(s) = session else {
            return Ok((words.clone(), Vec::new(), Vec::new(), words));
        };
        let claimed = self.execution.claim_issue_comments(&s.id).await?;
        let combined = combine_words(claimed.parts, words.clone());
        Ok((combined, claimed.claimed_ids, claimed.heard_ids, words))
    }

    async fn settle_dispatch_words(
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
                if let Err(e) = self.stash_words(issue, session, explicit_words).await {
                    tracing::warn!(issue_id = %issue.id, error = %e, "issue.board failed to preserve retry words after dispatch error");
                }
                if let Err(e) = self.change(&issue.id, IssueChange::Unqueued).await {
                    tracing::warn!(issue_id = %issue.id, error = %e, "issue.board failed to unqueue issue after dispatch error");
                }
            }
        }
    }

    async fn send_queued_unlocked(&self, id: &str) -> Result<Option<Sent>> {
        let _issue_guard = self.issue_lock(id).await;
        // Re-check under the per-issue lock: another caller (e.g. `move_to`) may have
        // already dispatched or unqueued this issue between the queue snapshot and lock acquisition.
        let still_queued = {
            let _work = self.work.lock().await;
            let issue = self.stored(id).await?;
            issue.status == IssueStatus::Todo && issue.queued_at.is_some() && !issue.mandate.is_paused()
        };
        if !still_queued {
            return Ok(None);
        }
        self.send_for_issue(id, None, RunTriggerKind::Issue).await.map(Some)
    }

    /// Explicit primary-worker dispatch for an open issue (invoked by comment `@agent`
    /// and Chat UI `@#<number>` orchestration). Assigns `agent` if needed, clears any
    /// pause, transitions backlog/todo into queued work, and starts or continues the
    /// primary worker run with `words`.
    pub async fn dispatch_to_agent(&self, reference: &str, agent: &str, words: &str) -> Result<Sent> {
        let agent = agent.trim();
        let words = words.trim();
        let initial = self.stored(reference).await?;
        let _issue_guard = self.issue_lock(&initial.id).await;
        let issue_id = {
            let _work = self.work.lock().await;
            let issue = self.stored(&initial.id).await?;
            if issue.status.is_closed() {
                return Err(BoardError::Api(ApiError::new(
                    BizCode::IssueRefused,
                    vibevalley_core::i18n::t("server.issue.closedReopen", &[]),
                )));
            }
            self.execution.check_agent(agent)?;
            if issue.assigned_agent() != Some(agent) {
                if let Some(s) = self.on_board(&issue).await
                    && !s.phase.is_working()
                {
                    self.execution.dismiss_session(&s.id, None).await?;
                }
                self.change(&issue.id, IssueChange::Assigned(agent.to_string())).await?;
            }
            if issue.mandate.is_paused() {
                self.change(&issue.id, IssueChange::Resumed).await?;
            }
            if matches!(issue.status, IssueStatus::Backlog | IssueStatus::Todo) {
                self.change(&issue.id, IssueChange::Queued).await?;
            } else {
                self.room_for_round(&issue).await?;
                self.change(&issue.id, IssueChange::Reopened).await?;
            }
            issue.id
        };
        let prompt = (!words.is_empty()).then(|| words.to_string());
        let kind = if prompt.is_some() { RunTriggerKind::Comment } else { RunTriggerKind::Issue };
        self.send_for_issue(&issue_id, prompt, kind).await
    }

    pub(in crate::issue) fn send_for_issue<'a>(
        &'a self,
        id: &'a str,
        words: Option<String>,
        kind: RunTriggerKind,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Sent>> + Send + 'a>> {
        Box::pin(self.send_for_issue_inner(id, words, kind))
    }

    async fn prepare_dispatch(
        &self,
        id: &str,
        words: Option<String>,
    ) -> Result<std::result::Result<(Issue, Option<Session>, Option<String>, Vec<i64>, Vec<String>, Option<String>), Sent>> {
        let issue = self.stored(id).await?;
        if issue.mandate.is_paused() {
            return Err(BoardError::Api(ApiError::new(
                BizCode::IssueRefused,
                crate::issue::phrases::issue_phrases().paused_wait_resume.clone(),
            )));
        }
        let all_issues = self.issues().await?;
        let blocked = vibevalley_core::blocked_issues(&issue, &all_issues);
        let session = self.on_board(&issue).await;
        if !self.execution.supports_direct_dispatch() {
            self.stash_words(&issue, session.as_ref(), words.as_deref()).await?;
            return Ok(Err(Sent::Queued { blocked_by: blocked }));
        }
        let (space, repo) = self.room(&issue, session.as_ref().map(|s| s.id.as_str()).unwrap_or("")).await;
        if !blocked.is_empty() || space == 0 || repo == 0 {
            self.stash_words(&issue, session.as_ref(), words.as_deref()).await?;
            return Ok(Err(Sent::Queued { blocked_by: blocked }));
        }
        let (combined, claimed_ids, heard_ids, explicit_words) = self.take_dispatch_words(session.as_ref(), words).await?;
        Ok(Ok((issue, session, combined, claimed_ids, heard_ids, explicit_words)))
    }

    async fn send_for_issue_inner(&self, id: &str, words: Option<String>, kind: RunTriggerKind) -> Result<Sent> {
        let (issue, session, _slot_guard, combined, claimed_ids, heard_ids, explicit_words) = {
            let _work = self.work.lock().await;
            let (issue, session, combined, claimed_ids, heard_ids, explicit_words) = match self.prepare_dispatch(id, words).await? {
                Ok(ready) => ready,
                Err(queued) => return Ok(queued),
            };
            let slot_guard = self.reserve_in_flight(&issue);
            (issue, session, slot_guard, combined, claimed_ids, heard_ids, explicit_words)
        };
        let result = self.dispatch_via_port(&issue, session.clone(), combined, heard_ids, kind).await;
        drop(_slot_guard);
        match result {
            Ok(DispatchedRun { session_id, run_id }) => {
                self.settle_dispatch_words(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), run_id.as_deref(), None)
                    .await;
                Ok(Sent::Working { session: session_id })
            }
            Err(e) => {
                let _work = self.work.lock().await;
                self.settle_dispatch_words(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), None, Some(&e))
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
        let prompt_description = self.read_body_note_markdown(issue).await;
        let acceptance = self.acceptance_rows(issue).await;
        let (local_cwd, pre_hire_words) = if had_session {
            (None, Vec::new())
        } else {
            let local_cwd = self.resolve_issue_cwd(issue, true).await;
            let pre_hire_words = self
                .ctx
                .service
                .issue
                .list_comments(&issue.id, None, None)
                .await?
                .into_iter()
                .filter(|c| !c.send_key.as_deref().is_some_and(|k| k.starts_with("report:")))
                .map(|c| c.body.trim().to_string())
                .filter(|b| !b.is_empty())
                .collect();
            (local_cwd, pre_hire_words)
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
            let _ = self.change(&issue.id, IssueChange::Unqueued).await;
        }
        Ok(dispatched)
    }

    /// Starts (or continues) the issue's session when its blockers are done
    /// and there is room; else it waits in todo and `refresh_queue` sends
    /// it later. Holds `work`.
    pub(in crate::issue) fn send<'a>(
        &'a self,
        id: &'a str,
        words: Option<String>,
        kind: RunTriggerKind,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Sent>> + Send + 'a>> {
        Box::pin(async move {
            let (issue, session, combined, claimed_ids, heard_ids, explicit_words) = match self.prepare_dispatch(id, words).await? {
                Ok(ready) => ready,
                Err(queued) => return Ok(queued),
            };
            let result = self.dispatch_via_port(&issue, session.clone(), combined, heard_ids, kind).await;
            match result {
                Ok(DispatchedRun { session_id, run_id }) => {
                    self.settle_dispatch_words(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), run_id.as_deref(), None)
                        .await;
                    Ok(Sent::Working { session: session_id })
                }
                Err(e) => {
                    // Not sent: it leaves the queue, the words stay for the next try.
                    self.settle_dispatch_words(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), None, Some(&e))
                        .await;
                    Err(e)
                }
            }
        })
    }
}
