use std::sync::Weak;

use vibevalley_protocol::{ApiError, BizCode, Issue, IssueStatus, RunTriggerKind, Session};

use super::super::store::{BoardError, IssueChange, Result};
use super::helpers::{brief, combine_words, default_words, effective_limits};
use super::{Board, Sent};
use crate::runtime::{Hire, MailboxSource, trigger_of};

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
            self.session_engine()
                .enqueue_mailbox_async(&s.id, &key, MailboxSource::IssueComment, None, w)
                .await?;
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
        let claimed = self.session_engine().claim_pending_issue_comments_async(&s.id).await?;
        let claimed_ids: Vec<i64> = claimed.iter().map(|m| m.id).collect();
        let heard_ids: Vec<String> = claimed.iter().filter_map(|m| m.source_message_id.clone()).collect();
        let parts: Vec<String> = claimed.into_iter().map(|m| m.payload).collect();
        let combined = combine_words(parts, words.clone());
        Ok((combined, claimed_ids, heard_ids, words))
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
        let sessions = self.session_engine();
        match err {
            None => {
                for &mid in claimed_ids {
                    if let Err(e) = sessions.settle_mailbox_async(mid, true, run_id).await {
                        tracing::warn!(issue_id = %issue.id, mailbox_id = mid, error = %e, "issue.board failed to settle claimed mailbox");
                    }
                }
            }
            Some(_) => {
                if let Err(e) = sessions.requeue_claimed_mailboxes_async(claimed_ids).await {
                    tracing::warn!(issue_id = %issue.id, error = %e, "issue.board failed to requeue claimed mailbox");
                }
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

    pub(in crate::issue) fn send_for_issue_async<'a>(
        &'a self,
        id: &'a str,
        words: Option<String>,
        kind: RunTriggerKind,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Sent>> + Send + 'a>> {
        Box::pin(async move {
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
                let (space, repo) = self.room_async(&issue, session.as_ref().map(|s| s.id.as_str()).unwrap_or("")).await;
                if !blocked.is_empty() || space == 0 || repo == 0 {
                    self.stash_words_async(&issue, session.as_ref(), words.as_deref()).await?;
                    return Ok(Sent::Queued { blocked_by: blocked });
                }
                let slot_guard = self.reserve_in_flight(&issue);
                let (combined, claimed_ids, heard_ids, explicit_words) = self.take_dispatch_words_async(session.as_ref(), words).await?;
                (issue, session, slot_guard, combined, claimed_ids, heard_ids, explicit_words)
            };
            let result = self.dispatch_session_async(&issue, session.clone(), combined, heard_ids, kind).await;
            drop(_slot_guard);
            match result {
                Ok((sid, run_id)) => {
                    self.settle_dispatch_words_async(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), run_id.as_deref(), None)
                        .await;
                    Ok(Sent::Working { session: sid })
                }
                Err(e) => {
                    let _work = self.work.lock().await;
                    self.settle_dispatch_words_async(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), None, Some(&e))
                        .await;
                    Err(e)
                }
            }
        })
    }

    async fn dispatch_session_async(
        &self,
        issue: &Issue,
        session: Option<Session>,
        words: Option<String>,
        heard_ids: Vec<String>,
        kind: RunTriggerKind,
    ) -> Result<(String, Option<String>)> {
        match session {
            Some(s) => {
                let words = words.unwrap_or_else(|| default_words(issue));
                let trigger = trigger_of(kind, Some(words.clone()));
                let storage = self.storage.as_deref();
                let mut issue_for_prompt = issue.clone();
                let full_desc = self.read_body_note_markdown_async(issue).await;
                if !full_desc.is_empty() {
                    issue_for_prompt.description = full_desc;
                }
                let acceptance = self.acceptance_rows_async(issue).await;
                let again = |words: &str| {
                    format!(
                        "{}\n\nYou are taking this issue up again; earlier work may exist in the workspace or your branch: \
                         check `git status` and `git log` first if working in a repo.",
                        brief(&issue_for_prompt, &acceptance, Some(words), storage)
                    )
                };
                let live_hook = self.state.issue_change_hook(issue.id.clone(), IssueChange::Answered);
                let is_worker = issue.refining.as_ref().map(|r| r.session.as_str()) != Some(s.id.as_str());
                let reopen_hook = (!s.is_readonly_issue_helper()).then(|| {
                    self.state.issue_change_hook(
                        issue.id.clone(),
                        IssueChange::Started {
                            session: s.id.clone(),
                            drafting_name: (!is_worker).then(|| s.name.clone()),
                        },
                    )
                });
                let (sid, run_id) = self
                    .session_engine()
                    .next_round_async(issue, &s, words, again, trigger, heard_ids, Some(live_hook), reopen_hook)
                    .await?;
                let _ = self.change_async(&issue.id, IssueChange::Unqueued).await;
                Ok((sid, Some(run_id)))
            }
            None => self.hire_async(issue, words, kind).await.map(|sid| (sid, None)),
        }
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
            let (space, repo) = self.room_async(&issue, session.as_ref().map(|s| s.id.as_str()).unwrap_or("")).await;
            if !blocked.is_empty() || space == 0 || repo == 0 {
                self.stash_words_async(&issue, session.as_ref(), words.as_deref()).await?;
                return Ok(Sent::Queued { blocked_by: blocked });
            }
            let (combined, claimed_ids, heard_ids, explicit_words) = self.take_dispatch_words_async(session.as_ref(), words).await?;
            let result = self.dispatch_session_async(&issue, session.clone(), combined, heard_ids, kind).await;
            match result {
                Ok((sid, run_id)) => {
                    self.settle_dispatch_words_async(&issue, session.as_ref(), &claimed_ids, explicit_words.as_deref(), run_id.as_deref(), None)
                        .await;
                    Ok(Sent::Working { session: sid })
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

    async fn hire_async(&self, issue: &Issue, words: Option<String>, kind: RunTriggerKind) -> Result<String> {
        let drive = self.runtime.driver().drive(issue.assigned_agent(), issue).await?;
        let cwd = self.resolve_issue_cwd_async(issue, drive.is_local).await;
        let name = format!("{} #{}", drive.name, issue.number);
        let state = self.state.clone();
        let issue_id = issue.id.clone();
        let pre_hire = self.ctx.service.channel.pre_hire_thread_words(&issue.id).await?;
        let (thread_meta, thread_bodies) = match pre_hire {
            Some((tid, latest, bodies)) => (Some((tid, latest)), bodies),
            None => (None, Vec::new()),
        };
        let combined_words = combine_words(thread_bodies, words);
        let mut issue_for_prompt = issue.clone();
        let full_desc = self.read_body_note_markdown_async(issue).await;
        if !full_desc.is_empty() {
            issue_for_prompt.description = full_desc;
        }
        let acceptance = self.acceptance_rows_async(issue).await;
        let sid = self
            .session_engine()
            .hire_async(Hire {
                issue,
                prompt: brief(&issue_for_prompt, &acceptance, combined_words.as_deref(), self.storage.as_deref()),
                trigger: trigger_of(kind, combined_words),
                drive,
                cwd,
                name,
                brief: issue.title.clone(),
                drafting: false,
                on_start: Some(Box::new(move |sid| {
                    state.issue_change_hook(
                        issue_id,
                        IssueChange::Started {
                            session: sid.to_string(),
                            drafting_name: None,
                        },
                    )
                })),
            })
            .await?;
        if let Some((thread_id, latest)) = thread_meta
            && latest > 0
        {
            let port = self.thread_port.read().as_ref().and_then(Weak::upgrade);
            if let Some(port) = port {
                port.seat_worker_caught_up(&issue.id, &sid, latest).await;
            } else if let Err(err) = self.ctx.service.channel.set_read_cursor(&sid, &thread_id, latest, self.ctx.now()).await {
                tracing::warn!(issue_id = %issue.id, session_id = %sid, error = %err, "issue.hire failed to seat worker cursor");
            }
        }
        Ok(sid)
    }
}
