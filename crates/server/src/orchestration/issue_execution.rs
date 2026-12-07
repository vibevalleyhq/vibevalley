//! L4 issue execution orchestration (`orchestration::issue_execution`):
//! owns cross-domain runtime dispatch policies that live above the pure work-item
//! [`Board`] — readonly auto-reviewer dispatch and `@<agent>` readonly collaborator
//! dispatch.

use std::path::PathBuf;
use std::sync::{Arc, Weak};

use vibevalley_protocol::{ActorRef, ApiError, BizCode, Deliverable, Issue, IssueStageKind as StageKind, IssueStatus, Outcome, Phase, RunTriggerKind};
use vibevalley_store_sql::IssueAutoReviewState;

use crate::agent::runtime::{Hire, RunMode, Runtime, trigger_of};
use crate::context::{BoxFuture, Context, OUTBOX_ISSUE_ASSIGNED, OutboxIssueAssigned};
use crate::issue::{Board, BoardError, IssueAfterRoundHook, Result};

async fn load_auto_review(board: &Board, issue_id: &str) -> IssueAutoReviewState {
    match board.ctx().service.issue.get_auto_review(issue_id).await {
        Ok(Some(state)) => state,
        Ok(None) => IssueAutoReviewState::default(),
        Err(err) => {
            tracing::error!(issue_id, error = %err, "orchestration.issue_execution failed to load auto_review state");
            IssueAutoReviewState::default()
        }
    }
}

async fn save_auto_review(board: &Board, issue_id: &str, doc: &IssueAutoReviewState) {
    if let Err(err) = board.ctx().service.issue.set_auto_review(issue_id, Some(doc)).await {
        tracing::warn!(issue_id, error = %err, "orchestration.issue_execution failed to persist auto_review state");
    }
}

async fn readonly_issue_place(board: &Board, issue: &Issue, drive_is_local: bool) -> Option<PathBuf> {
    if let Some(worker) = board.on_board(issue).await
        && let Some(cwd) = worker.cwd.as_deref().filter(|c| !c.is_empty())
    {
        return Some(PathBuf::from(cwd));
    }
    board.resolve_issue_cwd(issue, drive_is_local).await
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
    let (issues, sessions) = match board.issues_and_sessions().await {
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
        let Some(fresh) = board.issue(&issue.id).await.ok().flatten() else {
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
        let Some(worker) = board.on_board(&fresh).await else {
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
                && runtime.session_engine().session_issue_id(&s.id).await.as_deref() == Some(fresh.id.as_str())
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
        let next_doc = IssueAutoReviewState {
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
        let rows = board.acceptance_rows(&fresh).await;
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
        if let Err(e) = runtime.session_engine().hire_readonly(hire, RunMode::ReadOnlyReview).await {
            save_auto_review(board, &fresh.id, &previous_doc).await;
            tracing::warn!(issue_id = %fresh.id, issue_number = fresh.number, error = %e, "auto-reviewer dispatch failed");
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
    let fresh = board.stored(issue_id).await?;
    if fresh.status.is_closed() {
        return Err(BoardError::Api(ApiError::new(
            BizCode::IssueRefused,
            vibevalley_core::i18n::t("server.issue.closed", &[]),
        )));
    }
    let drive = runtime
        .driver()
        .drive(Some(agent_id), &fresh)
        .await
        .map_err(super::issue_runtime_bridge::runtime_error_to_board)?;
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
    let sessions = board.sessions().await?;
    let engine = runtime.session_engine();
    for s in sessions {
        if s.is_readonly_issue_helper()
            && s.profile_id() == Some(agent_id)
            && !matches!(s.phase, Phase::Closed(_))
            && engine.session_issue_id(&s.id).await.as_deref() == Some(fresh.id.as_str())
            && engine.helper_mode(&s, Some(&fresh)).await == RunMode::ReadOnlyCollaborator
        {
            if let Some(steered) = engine.steer(&s, &prompt).await {
                return steered.map(|()| s.id).map_err(super::issue_runtime_bridge::runtime_error_to_board);
            }
            return engine
                .next_readonly_round(
                    &fresh,
                    &s,
                    prompt.clone(),
                    |_| prompt.clone(),
                    trigger_of(RunTriggerKind::Comment, Some(message_body.to_string())),
                )
                .await
                .map_err(super::issue_runtime_bridge::runtime_error_to_board);
        }
    }
    let cwd = readonly_issue_place(board, &fresh, drive.is_local).await;
    let name = format!("{} #{}", drive.name, fresh.number);
    engine
        .hire_readonly(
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
        .map_err(super::issue_runtime_bridge::runtime_error_to_board)
}

/// Registers the L4 orchestration policy handler for [`OUTBOX_ISSUE_ASSIGNED`]:
/// whenever an agent is assigned to an open queued/todo issue without a running worker,
/// nudges queue dispatch under the board's concurrency limits without coupling `issue/`
/// to runtime execution.
pub(crate) fn register_issue_assigned_outbox(ctx: &Context, board: Weak<Board>) {
    ctx.outbox.register(OUTBOX_ISSUE_ASSIGNED, move |delivery| {
        let board = board.clone();
        async move {
            let assigned: OutboxIssueAssigned = delivery.decode().map_err(vibevalley_core::error::internal)?;
            if !matches!(assigned.assignee, ActorRef::Agent { .. }) {
                return Ok::<(), ApiError>(());
            }
            let Some(board) = board.upgrade() else {
                return Ok(());
            };
            if let Ok(Some(issue)) = board.issue(&assigned.issue_id).await
                && issue.status == IssueStatus::Todo
                && !issue.mandate.is_paused()
                && issue.queued_at.is_some()
            {
                board.refresh_queue_unlocked().await;
            }
            Ok(())
        }
    });
}
