use vibevalley_core::SliceMask;
use vibevalley_protocol::{ActorRef, ApiError, BizCode, HumanPause, HumanPauseSource, Issue, IssueStatus, ResumeCondition, RunTriggerKind};

use super::super::execution_port::IssueMessageDelivery;
use super::super::store::{BoardError, IssueChange, Result};
use super::{Board, Sent};
use crate::service::issue::NewIssueComment;

impl Board {
    pub(super) async fn record_pre_hire_words_async(&self, issue: &Issue, words: &str, send_key: Option<&str>) -> Result<()> {
        let trimmed = words.trim();
        if trimmed.is_empty() {
            return Ok(());
        }
        let (_, inserted) = self
            .ctx
            .service
            .issue
            .create_comment(NewIssueComment {
                id: format!("ic_{}", uuid::Uuid::now_v7()),
                issue_id: issue.id.clone(),
                author: ActorRef::self_user(),
                body: trimmed.to_string(),
                attachments: Vec::new(),
                send_key: send_key.map(str::to_owned),
                created_at: self.ctx.now(),
            })
            .await?;
        if inserted {
            self.ctx.mark_dirty(SliceMask::BOARD);
        }
        Ok(())
    }

    /// Words to the issue's session: an answer to its question, or a note.
    /// Steers the running turn when the runtime can; otherwise the next
    /// round starts with them. Words for an issue not sent yet wait for it.
    pub fn tell_async<'a>(&'a self, reference: &'a str, words: &'a str) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<()>> + Send + 'a>> {
        Box::pin(async move {
            let words = words.trim();
            if words.is_empty() {
                return Err(BoardError::WordsRequired);
            }
            let initial = self.stored_async(reference).await?;
            let _issue_guard = self.issue_lock(&initial.id).await;
            let (issue, board_session) = {
                let _work = self.work.lock().await;
                let mut issue = self.stored_async(&initial.id).await?;
                if issue.status.is_closed() {
                    return Err(BoardError::Api(ApiError::new(
                        BizCode::IssueRefused,
                        vibevalley_i18n::t("server.issue.closedReopen", &[]),
                    )));
                }
                if issue.mandate.is_paused() {
                    issue = self.change_async(&issue.id, IssueChange::Resumed).await?;
                }
                let session = self.on_board(&issue).await;
                (issue, session)
            };
            if let Some(session) = board_session
                && let Some(steered) = self.execution.steer_session(&session, words).await
            {
                return steered;
            }
            match issue.status {
                IssueStatus::Backlog | IssueStatus::Todo => {
                    let _work = self.work.lock().await;
                    self.record_pre_hire_words_async(&issue, words, None).await
                }
                _ => {
                    {
                        let _work = self.work.lock().await;
                        self.room_for_round(&issue).await?;
                    }
                    if matches!(
                        self.send_for_issue_async(&issue.id, Some(words.to_string()), RunTriggerKind::Comment).await?,
                        Sent::Queued { .. }
                    ) {
                        let _work = self.work.lock().await;
                        self.change_async(&issue.id, IssueChange::Answered).await?;
                    }
                    Ok(())
                }
            }
        })
    }

    pub async fn tell_message_async(&self, reference: &str, words: &str, key: &str) -> Result<()> {
        self.tell_message_inner(reference, words, key, false, false).await
    }

    /// Delivers a message that is NOT yet persisted in the issue thread (e.g. external PR/CI webhook);
    /// when no session exists yet, records it via `record_pre_hire_words_async`.
    pub async fn tell_message_from_async(&self, reference: &str, words: &str, key: &str, from_user: bool) -> Result<()> {
        self.tell_message_inner(reference, words, key, from_user, false).await
    }

    /// Delivers a standalone comment (or channel wake) that is already persisted outside
    /// pre-hire storage, so it must never be re-appended as a duplicate `issue_comment`
    /// when no session exists yet.
    pub async fn tell_comment(&self, reference: &str, words: &str, key: &str, from_user: bool) -> Result<()> {
        self.tell_message_inner(reference, words, key, from_user, true).await
    }

    /// Enqueues a persisted comment into the issue worker's durable mailbox without
    /// starting a new run (used when routing is draining during shutdown).
    pub(crate) async fn queue_comment_mailbox(&self, reference: &str, words: &str, key: &str) -> Result<()> {
        if key.trim().is_empty() || words.trim().is_empty() {
            return Ok(());
        }
        let issue = self.stored_async(reference).await?;
        if let Some(worker_id) = issue.latest_session_id() {
            let _ = self.execution.deliver_issue_message(worker_id, &issue.id, key, words, None).await?;
        }
        Ok(())
    }

    async fn tell_message_inner(&self, reference: &str, words: &str, key: &str, from_user: bool, already_persisted: bool) -> Result<()> {
        if key.trim().is_empty() || words.trim().is_empty() {
            return Err(BoardError::WordsRequired);
        }
        let initial = self.stored_async(reference).await?;
        let _issue_guard = self.issue_lock(&initial.id).await;
        let mut issue = self.stored_async(&initial.id).await?;
        if issue.mandate.is_paused() && !from_user {
            return Err(BoardError::Api(ApiError::new(
                BizCode::IssueRefused,
                crate::issue::phrases::issue_phrases().paused_user_only.clone(),
            )));
        }
        if issue.status.is_closed() {
            return Err(BoardError::Api(ApiError::new(
                BizCode::IssueRefused,
                vibevalley_i18n::t("server.issue.closedReopen", &[]),
            )));
        }
        if issue.mandate.is_paused() && from_user {
            let _work = self.work.lock().await;
            issue = self.change_async(&issue.id, IssueChange::Resumed).await?;
        }
        let board_session = self.on_board(&issue).await;
        if let Some(worker_id) = issue.latest_session_id().cloned() {
            let outcome = self
                .execution
                .deliver_issue_message(&worker_id, &issue.id, key, words, board_session.as_ref())
                .await?;
            if outcome == IssueMessageDelivery::Handled || matches!(issue.status, IssueStatus::Backlog | IssueStatus::Todo) {
                return Ok(());
            }
            return self.dispatch_replies_for_issue(&issue).await;
        }
        if !already_persisted {
            self.record_pre_hire_words_async(&issue, words, Some(key)).await?;
        }
        if matches!(issue.status, IssueStatus::Backlog | IssueStatus::Todo) {
            return Ok(());
        }
        self.dispatch_replies_for_issue(&issue).await
    }

    async fn dispatch_replies_for_issue(&self, issue: &Issue) -> Result<()> {
        if issue.mandate.is_paused() {
            return Ok(());
        }
        {
            let _work = self.work.lock().await;
            if self.room_for_round(issue).await.is_err() {
                return Ok(());
            }
        }
        if matches!(self.send_for_issue_async(&issue.id, None, RunTriggerKind::Comment).await?, Sent::Queued { .. }) {
            let _work = self.work.lock().await;
            self.change_async(&issue.id, IssueChange::Answered).await?;
        }
        Ok(())
    }

    pub(super) async fn retry_replies_unlocked(&self) {
        if !self.execution.supports_direct_dispatch() {
            return;
        }
        let issues = match self.issues_async().await {
            Ok(issues) => issues,
            Err(e) => {
                eprintln!("vibevalley: reading reply issues: {e}");
                return;
            }
        };
        for issue in issues
            .into_iter()
            .filter(|i| matches!(i.status, IssueStatus::InReview | IssueStatus::InProgress) && !i.mandate.is_paused())
        {
            let _issue_guard = self.issue_lock(&issue.id).await;
            let Some(fresh) = self.issue_async(&issue.id).await.ok().flatten() else {
                continue;
            };
            if fresh.mandate.is_paused() {
                continue;
            }
            if self.on_board(&fresh).await.is_some_and(|s| s.phase.is_working()) {
                continue;
            }
            if let Some(worker_id) = fresh.latest_session_id()
                && self.execution.has_pending_issue_comments(worker_id).await
                && let Err(e) = self.dispatch_replies_for_issue(&fresh).await
            {
                eprintln!("vibevalley: queued replies for {}: {e}", fresh.id);
            }
        }
    }

    /// Records an explicit human pause on an issue without touching its runtime session.
    pub async fn mark_human_pause_async(&self, issue_id: &str, source: HumanPauseSource, session_id: Option<String>) -> Result<Issue> {
        let pause = HumanPause {
            source,
            clear_condition: ResumeCondition::ExplicitUserResume,
            paused_at: self.ctx.now(),
            session_id,
            note: None,
        };
        let _issue_guard = self.issue_lock(issue_id).await;
        let _work = self.work.lock().await;
        self.change_async(issue_id, IssueChange::Paused(pause)).await
    }

    /// Stops the running turn of the issue's session (its drafter's while
    /// it is drafted) and records a persistent human pause.
    pub async fn stop_async(&self, reference: &str) -> Result<()> {
        self.stop_with_pause_async(reference, HumanPauseSource::UserStop).await
    }

    /// Stops/pauses an issue on behalf of a human (`source`), persisting the pause
    /// across restarts until explicitly resumed by a user action.
    pub async fn stop_with_pause_async(&self, reference: &str, source: HumanPauseSource) -> Result<()> {
        let issue = self.stored_async(reference).await?;
        if issue.status.is_closed() {
            return Err(BoardError::Other("closed issue cannot be paused".into()));
        }
        let refining = issue.refining.as_ref().map(|r| r.session.clone());
        let session = refining.or_else(|| issue.latest_session_id().cloned());
        let pause = HumanPause {
            source,
            clear_condition: ResumeCondition::ExplicitUserResume,
            paused_at: self.ctx.now(),
            session_id: session.clone(),
            note: None,
        };
        {
            let _work = self.work.lock().await;
            self.change_async(&issue.id, IssueChange::Paused(pause)).await?;
        }
        if let Some(sid) = session {
            self.execution.abort_if_working(&sid).await?;
        }
        Ok(())
    }
}
