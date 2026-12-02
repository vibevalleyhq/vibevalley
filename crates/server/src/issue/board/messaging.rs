use std::sync::Weak;

use vibevalley_protocol::{ApiError, BizCode, HumanPause, HumanPauseSource, Issue, IssueStatus, ResumeCondition, RunTriggerKind};

use super::super::store::{BoardError, IssueChange, Result};
use super::{Board, Sent};
use crate::runtime::{MailboxSource, MailboxStatus};

impl Board {
    pub(super) async fn record_pre_hire_words_async(&self, issue: &Issue, words: &str, send_key: Option<&str>) -> Result<()> {
        let trimmed = words.trim();
        if trimmed.is_empty() {
            return Ok(());
        }
        let port = self.thread_port.read().as_ref().and_then(Weak::upgrade);
        if let Some(port) = port {
            port.record_pre_hire_words(&issue.id, &issue.title, trimmed, send_key)
                .await
                .map_err(BoardError::Other)?;
            return Ok(());
        }
        self.ctx
            .service
            .channel
            .append_standalone_issue_thread_word(&issue.id, &issue.title, trimmed, send_key, self.ctx.now())
            .await?;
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
                let session = self.on_board_async(&issue).await;
                (issue, session)
            };
            if let Some(session) = board_session
                && let Some(steered) = self.session_engine().steer_async(&session, words).await
            {
                return steered.map_err(BoardError::from);
            }
            match issue.status {
                IssueStatus::Backlog | IssueStatus::Todo => {
                    let _work = self.work.lock().await;
                    self.record_pre_hire_words_async(&issue, words, None).await
                }
                _ => {
                    {
                        let _work = self.work.lock().await;
                        self.room_for_round_async(&issue).await?;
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
        self.tell_message_inner_async(reference, words, key, false, false).await
    }

    /// Delivers a message that is NOT yet persisted in the issue thread (e.g. external PR/CI webhook);
    /// when no session exists yet, records it via `record_pre_hire_words_async`.
    pub async fn tell_message_from_async(&self, reference: &str, words: &str, key: &str, from_user: bool) -> Result<()> {
        self.tell_message_inner_async(reference, words, key, from_user, false).await
    }

    /// Delivers a message that already lives in the issue's thread channel (`channel_message`),
    /// so it must never be re-appended via `record_pre_hire_words_async` when no session exists yet.
    pub async fn tell_thread_message_async(&self, reference: &str, words: &str, key: &str, from_user: bool) -> Result<()> {
        self.tell_message_inner_async(reference, words, key, from_user, true).await
    }

    async fn tell_message_inner_async(&self, reference: &str, words: &str, key: &str, from_user: bool, already_in_thread: bool) -> Result<()> {
        if key.trim().is_empty() || words.trim().is_empty() {
            return Err(BoardError::WordsRequired);
        }
        let initial = self.stored_async(reference).await?;
        let _issue_guard = self.issue_lock(&initial.id).await;
        let mut issue = self.stored_async(&initial.id).await?;
        if issue.mandate.is_paused() && !from_user {
            return Err(BoardError::Api(ApiError::new(
                BizCode::IssueRefused,
                "工单已由人工暂停，仅用户明确回复或恢复后才能继续".to_string(),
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
        let sessions = self.session_engine();
        let board_session = self.on_board_async(&issue).await;
        if let Some(worker_id) = issue.latest_session_id().cloned() {
            let mail_key = format!("issue:{}:{key}", issue.id);
            let mail_entry = sessions
                .enqueue_mailbox_async(&worker_id, &mail_key, MailboxSource::IssueComment, Some(key), words)
                .await?;
            match mail_entry.status {
                MailboxStatus::Done | MailboxStatus::Claimed | MailboxStatus::Withdrawn => return Ok(()),
                MailboxStatus::Failed => {
                    return Err(BoardError::Other(mail_entry.result.unwrap_or_default()));
                }
                MailboxStatus::Pending => {}
            }
            if let Some(session) = board_session
                && session.phase.is_working()
                && sessions.is_live(&session.id)
                && let Some(steered) = sessions.steer_async(&session, words).await
            {
                if steered.is_ok()
                    && let Err(err) = sessions.append_run_heard_async(&session.id, &[key.to_string()]).await
                {
                    tracing::warn!(issue_id = %issue.id, session_id = %session.id, error = %err, "issue.tell failed to record heard id on active run");
                }
                if let Err(err) = sessions.claim_mailbox_by_key_async(&mail_key).await {
                    tracing::warn!(issue_id = %issue.id, mail_key = %mail_key, error = %err, "issue.tell failed to claim active-run mailbox");
                }
                let active_run = sessions.active_run_id(&session.id);
                let steer_err = steered.as_ref().err().map(|e| e.to_string());
                let result_text = if steered.is_ok() { active_run.as_deref() } else { steer_err.as_deref() };
                if let Err(err) = sessions.settle_mailbox_async(mail_entry.id, steered.is_ok(), result_text).await {
                    tracing::warn!(issue_id = %issue.id, mailbox_id = mail_entry.id, error = %err, "issue.tell failed to settle steered mailbox");
                }
                return steered.map_err(BoardError::from);
            }
            if matches!(issue.status, IssueStatus::Backlog | IssueStatus::Todo) {
                return Ok(());
            }
            return self.dispatch_replies_for_issue_async(&issue).await;
        }
        if !already_in_thread {
            self.record_pre_hire_words_async(&issue, words, Some(key)).await?;
        }
        if matches!(issue.status, IssueStatus::Backlog | IssueStatus::Todo) {
            return Ok(());
        }
        self.dispatch_replies_for_issue_async(&issue).await
    }

    async fn dispatch_replies_for_issue_async(&self, issue: &Issue) -> Result<()> {
        if issue.mandate.is_paused() {
            return Ok(());
        }
        {
            let _work = self.work.lock().await;
            if self.room_for_round_async(issue).await.is_err() {
                return Ok(());
            }
        }
        if matches!(self.send_for_issue_async(&issue.id, None, RunTriggerKind::Comment).await?, Sent::Queued { .. }) {
            let _work = self.work.lock().await;
            self.change_async(&issue.id, IssueChange::Answered).await?;
        }
        Ok(())
    }

    pub(super) async fn retry_replies_unlocked_async(&self) {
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
            if self.on_board_async(&fresh).await.is_some_and(|s| s.phase.is_working()) {
                continue;
            }
            if let Some(worker_id) = fresh.latest_session_id()
                && self.session_engine().has_pending_issue_comments_async(worker_id).await.unwrap_or(false)
                && let Err(e) = self.dispatch_replies_for_issue_async(&fresh).await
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
        if let Some(sid) = session
            && self.session_engine().is_live(&sid)
            && self.session_engine().session_async(&sid).await.is_some_and(|s| s.phase.is_working())
        {
            self.session_engine().abort_turn_async(&sid).await?;
        }
        Ok(())
    }
}
