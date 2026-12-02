//! L4 issue execution orchestration (`orchestration::issue_execution`):
//! owns cross-domain runtime dispatch policies that live above the pure work-item
//! [`Board`] — readonly auto-reviewer dispatch, `@<agent>` readonly collaborator
//! dispatch, and event-driven [`IssueDispatchExecutor`] execution.

use std::path::PathBuf;
use std::sync::Arc;

use serde::{Deserialize, Serialize};
use vibevalley_agent::durable::BoxFuture;
use vibevalley_core::DispatchReason;
use vibevalley_protocol::{ApiError, BizCode, Deliverable, Issue, IssueStageKind as StageKind, IssueStatus, NoticeLevel, Outcome, Phase, RunTriggerKind};

use super::issue_dispatch::IssueDispatchExecutor;
use crate::context::Context;
use crate::issue::{Board, BoardError, IssueAfterRoundHook, Result};
use crate::runtime::{Hire, RunMode, Runtime, trigger_of};

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct AutoReviewDoc {
    #[serde(default)]
    rounds: i64,
    #[serde(default)]
    last_session_id: Option<String>,
    #[serde(default)]
    last_session_runs: i64,
}

async fn load_auto_review(board: &Board, issue_id: &str) -> AutoReviewDoc {
    match board.ctx().service.issue.get_auto_review(issue_id).await {
        Ok(Some(raw)) => serde_json::from_str::<AutoReviewDoc>(&raw).unwrap_or_else(|err| {
            tracing::error!(issue_id, error = %err, "orchestration.issue_execution failed to decode auto_review state");
            AutoReviewDoc::default()
        }),
        Ok(None) => AutoReviewDoc::default(),
        Err(err) => {
            tracing::error!(issue_id, error = %err, "orchestration.issue_execution failed to load auto_review state");
            AutoReviewDoc::default()
        }
    }
}

async fn save_auto_review(board: &Board, issue_id: &str, doc: &AutoReviewDoc) {
    match serde_json::to_string(doc) {
        Ok(raw) => {
            if let Err(err) = board.ctx().service.issue.set_auto_review(issue_id, Some(&raw)).await {
                tracing::warn!(issue_id, error = %err, "orchestration.issue_execution failed to persist auto_review state");
            }
        }
        Err(err) => {
            tracing::warn!(issue_id, error = %err, "orchestration.issue_execution failed to serialize auto_review state");
        }
    }
}

async fn readonly_issue_place(board: &Board, issue: &Issue, drive_is_local: bool) -> Option<PathBuf> {
    if let Some(worker) = board.on_board_async(issue).await
        && let Some(cwd) = worker.cwd.as_deref().filter(|c| !c.is_empty())
    {
        return Some(PathBuf::from(cwd));
    }
    board.resolve_issue_cwd_async(issue, drive_is_local).await
}

/// L4 after-round hook dispatching readonly auto-reviewers for settled `InReview` issues.
pub struct AutoReviewDispatcher {
    runtime: Arc<Runtime>,
}

impl AutoReviewDispatcher {
    pub fn new(runtime: Arc<Runtime>) -> Self {
        Self { runtime }
    }
}

impl IssueAfterRoundHook for AutoReviewDispatcher {
    fn after_round<'a>(&'a self, board: Arc<Board>) -> BoxFuture<'a, ()> {
        let runtime = self.runtime.clone();
        Box::pin(async move {
            dispatch_auto_reviews(&board, &runtime).await;
        })
    }
}

/// Dispatches a readonly auto-reviewer for `InReview` issues when an eligible
/// enabled reviewer profile applies and `mandate.max_bot_review_rounds` has remaining budget.
pub(crate) async fn dispatch_auto_reviews(board: &Board, runtime: &Runtime) {
    let Some(reviewer) = runtime.driver().reviewer_profile() else {
        return;
    };
    let (issues, sessions) = match tokio::try_join!(board.issues_async(), board.sessions_async()) {
        Ok(pair) => pair,
        Err(err) => {
            tracing::warn!(error = %err, "orchestration.issue_execution auto-review failed to load issues/sessions");
            return;
        }
    };
    for issue in issues {
        if issue.status != IssueStatus::InReview
            || issue.stage.state != StageKind::Reviewing
            || issue.parent.is_some()
            || issue.reviewed_at.is_some()
            || !issue.was_sent()
            || issue.mandate.is_paused()
            || issue.mandate.max_bot_review_rounds <= 0
            || issue.deliver == Deliverable::Answer
            || (issue.repo.is_none() && issue.acceptance.is_none_or(|p| p.total == 0))
            || issue.assigned_agent() == Some(reviewer.id.as_str())
        {
            continue;
        }
        let issue_guard = board.issue_lock(&issue.id).await;
        let Some(fresh) = board.issue_async(&issue.id).await.ok().flatten() else {
            continue;
        };
        if fresh.status != IssueStatus::InReview
            || fresh.stage.state != StageKind::Reviewing
            || fresh.reviewed_at.is_some()
            || fresh.mandate.is_paused()
            || fresh.mandate.max_bot_review_rounds <= 0
        {
            continue;
        }
        let Some(worker) = board.on_board_async(&fresh).await else {
            continue;
        };
        if worker.phase.is_working() || worker.last_run.as_ref().is_none_or(|r| r.outcome != Outcome::Completed) {
            continue;
        }
        let mut review_running = false;
        for s in &sessions {
            if s.is_readonly_issue_helper()
                && s.profile_id() == Some(reviewer.id.as_str())
                && s.phase.is_working()
                && runtime.session_engine().session_issue_id_async(&s.id).await.as_deref() == Some(fresh.id.as_str())
            {
                review_running = true;
                break;
            }
        }
        if review_running {
            continue;
        }
        let previous_doc = load_auto_review(board, &fresh.id).await;
        if previous_doc.rounds >= fresh.mandate.max_bot_review_rounds {
            continue;
        }
        if previous_doc.last_session_id.as_deref() == Some(worker.id.as_str()) && previous_doc.last_session_runs == worker.runs {
            continue;
        }
        let Ok(drive) = runtime.driver().drive(Some(&reviewer.id), &fresh).await else {
            continue;
        };
        let cwd = readonly_issue_place(board, &fresh, drive.is_local).await;
        let next_round = previous_doc.rounds + 1;
        let next_doc = AutoReviewDoc {
            rounds: next_round,
            last_session_id: Some(worker.id.clone()),
            last_session_runs: worker.runs,
        };
        save_auto_review(board, &fresh.id, &next_doc).await;
        drop(issue_guard);

        let summary = worker
            .last_run
            .as_ref()
            .map(|r| r.summary.trim())
            .filter(|s| !s.is_empty())
            .unwrap_or("(no summary provided)");
        let rows = board.acceptance_rows_async(&fresh).await;
        let acceptance = if rows.is_empty() {
            "- (none specified)".to_string()
        } else {
            vibevalley_core::prompts::acceptance_lines(&rows)
        };
        let prompt = format!(
            "Automated review round {next_round}/{} for issue #{} ({}): {}\n\n\
             Acceptance table (row id, kind, standard, current verdict):\n{acceptance}\n\n\
             Primary worker ({}) latest summary:\n{summary}\n\n\
             Inspect the acceptance table and git diff (`issue_diff_get`), never modify or commit any files, \
             and record your verdict via `issue_review(id=\"{}\", pass=true|false, findings=..., text=...)`.",
            fresh.mandate.max_bot_review_rounds, fresh.number, fresh.id, fresh.title, worker.name, fresh.id
        );
        let name = format!("{} #{}", reviewer.name, fresh.number);
        let hire = Hire {
            issue: &fresh,
            prompt,
            trigger: trigger_of(RunTriggerKind::Issue, None),
            drive,
            cwd,
            name,
            brief: format!("Review #{}: {}", fresh.number, fresh.title),
            drafting: false,
            on_start: None,
        };
        if let Err(e) = runtime.session_engine().hire_readonly_async(hire, RunMode::ReadOnlyReview).await {
            save_auto_review(board, &fresh.id, &previous_doc).await;
            eprintln!("vibevalley: auto-reviewer dispatch for #{}: {e}", fresh.number);
        }
    }
}

/// Dispatches or re-engages a readonly `@<agent>` collaborator session for `issue_id`
/// without acquiring write ownership or disturbing the issue's primary worker.
pub(crate) async fn dispatch_collaborator(
    board: &Board,
    runtime: &Runtime,
    issue_id: &str,
    agent_id: &str,
    message_body: &str,
    _message_id: &str,
) -> Result<String> {
    let fresh = board.stored_async(issue_id).await?;
    if fresh.status.is_closed() {
        return Err(BoardError::Api(ApiError::new(
            BizCode::IssueRefused,
            vibevalley_i18n::t("server.issue.closed", &[]),
        )));
    }
    let drive = runtime.driver().drive(Some(agent_id), &fresh).await?;
    let prompt = format!(
        "You were @mentioned in the discussion thread of issue #{} ({}): \"{}\"\n\n\
         Comment:\n{}\n\n\
         Inspect the issue, diff (`issue_diff_get`), and workspace read-only without modifying any files or changing issue status, \
         and provide a helpful review/answer in your report.",
        fresh.number,
        fresh.id,
        fresh.title,
        message_body.trim()
    );
    let sessions = board.sessions_async().await?;
    let engine = runtime.session_engine();
    for s in sessions {
        if s.is_readonly_issue_helper()
            && s.profile_id() == Some(agent_id)
            && !matches!(s.phase, Phase::Closed(_))
            && engine.session_issue_id_async(&s.id).await.as_deref() == Some(fresh.id.as_str())
            && engine.helper_mode_async(&s, Some(&fresh)).await == RunMode::ReadOnlyCollaborator
        {
            if let Some(steered) = engine.steer_async(&s, &prompt).await {
                return steered.map(|()| s.id).map_err(Into::into);
            }
            return engine
                .next_readonly_round_async(
                    &fresh,
                    &s,
                    prompt.clone(),
                    |_| prompt.clone(),
                    trigger_of(RunTriggerKind::Comment, Some(message_body.to_string())),
                )
                .await
                .map_err(Into::into);
        }
    }
    let cwd = readonly_issue_place(board, &fresh, drive.is_local).await;
    let name = format!("{} #{}", drive.name, fresh.number);
    engine
        .hire_readonly_async(
            Hire {
                issue: &fresh,
                prompt,
                trigger: trigger_of(RunTriggerKind::Comment, Some(message_body.to_string())),
                drive,
                cwd,
                name,
                brief: format!("Collaborate #{}: {}", fresh.number, fresh.title),
                drafting: false,
                on_start: None,
            },
            RunMode::ReadOnlyCollaborator,
        )
        .await
        .map_err(Into::into)
}

/// Default L4 [`IssueDispatchExecutor`] bridging evaluated [`vibevalley_core::DispatchAction`]s
/// onto [`Board::dispatch_from_orchestration`] and user live notifications.
pub struct BoardIssueDispatchExecutor {
    ctx: Arc<Context>,
    board: Arc<Board>,
}

impl BoardIssueDispatchExecutor {
    pub fn new(ctx: Arc<Context>, board: Arc<Board>) -> Self {
        Self { ctx, board }
    }
}

fn trigger_kind_for(reason: DispatchReason) -> RunTriggerKind {
    match reason {
        DispatchReason::Assigned | DispatchReason::BecameReady => RunTriggerKind::Issue,
        DispatchReason::Reopened | DispatchReason::Commented => RunTriggerKind::Comment,
    }
}

impl IssueDispatchExecutor for BoardIssueDispatchExecutor {
    fn start_run<'a>(&'a self, issue_id: &'a str, agent_id: &'a str, reason: DispatchReason) -> BoxFuture<'a, std::result::Result<(), String>> {
        Box::pin(async move {
            let Some(issue) = self.board.issue_async(issue_id).await.map_err(|e| e.to_string())? else {
                return Ok(());
            };
            if issue.status.is_closed() || issue.mandate.is_paused() || self.board.assigned_external(&issue) {
                return Ok(());
            }
            if issue.assigned_agent() != Some(agent_id) {
                return Ok(());
            }
            if self.board.on_board_async(&issue).await.is_some_and(|s| s.phase.is_working()) {
                return Ok(());
            }
            self.board
                .dispatch_from_orchestration(issue_id, trigger_kind_for(reason))
                .await
                .map(|_| ())
                .map_err(|e| e.to_string())
        })
    }

    fn notify_user<'a>(&'a self, issue_id: &'a str, user_id: &'a str, reason: DispatchReason) -> BoxFuture<'a, ()> {
        Box::pin(async move {
            tracing::debug!(issue_id, user_id, ?reason, "orchestration.issue_dispatch notifying user");
            if let Ok(Some(issue)) = self.board.issue_async(issue_id).await {
                let message = format!("Issue #{} ({}) needs attention ({reason:?})", issue.number, issue.title);
                self.ctx.live.publish_notice(self.ctx.now(), NoticeLevel::Info, message);
            }
        })
    }
}
