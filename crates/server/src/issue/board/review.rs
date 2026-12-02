use std::path::PathBuf;

use serde::{Deserialize, Serialize};
use vibevalley_protocol::{ApiError, BizCode, Deliverable, Issue, IssueStageKind as StageKind, IssueStatus, Outcome, Phase, RunTriggerKind};

use super::super::store::{BoardError, Result};
use super::super::types::read_round;
use super::Board;
use crate::runtime::{Hire, Report, RunMode, trigger_of};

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

impl Board {
    /// Evaluates whether an active built-in worker run has criteria ready for grading.
    pub async fn review_work_async(&self, vendor: &str, run_id: &str, candidate: &str) -> Result<Option<(Issue, Report)>> {
        let Some(snap) = self.runtime.active_run_snapshot_async(vendor, run_id).await? else {
            return Ok(None);
        };
        let Some(issue_id) = self.session_engine().session_issue_id_async(&snap.session.id).await else {
            return Ok(None);
        };
        let Some(issue) = self.issue_async(&issue_id).await? else {
            return Ok(None);
        };
        if issue.acceptance.is_none_or(|p| p.total == 0) {
            return Ok(None);
        }
        let round = read_round(&issue, vibevalley_oar::StopReason::Completed, snap.report.as_ref(), candidate, &[]);
        if round.outcome != Outcome::Completed || !round.questions.is_empty() {
            return Ok(None);
        }
        Ok(Some((
            issue,
            Report {
                summary: round.summary,
                answer: round.answer,
                ..Report::default()
            },
        )))
    }

    async fn load_auto_review_async(&self, issue_id: &str) -> AutoReviewDoc {
        match self.ctx.service.issue.get_auto_review(issue_id).await {
            Ok(Some(raw)) => serde_json::from_str::<AutoReviewDoc>(&raw).unwrap_or_else(|err| {
                tracing::error!(issue_id, error = %err, "issue.board failed to decode auto_review state");
                AutoReviewDoc::default()
            }),
            Ok(None) => AutoReviewDoc::default(),
            Err(err) => {
                tracing::error!(issue_id, error = %err, "issue.board failed to load auto_review state");
                AutoReviewDoc::default()
            }
        }
    }

    async fn save_auto_review_async(&self, issue_id: &str, doc: &AutoReviewDoc) {
        match serde_json::to_string(doc) {
            Ok(raw) => {
                if let Err(err) = self.ctx.service.issue.set_auto_review(issue_id, Some(&raw)).await {
                    tracing::warn!(issue_id, error = %err, "issue.board failed to persist auto_review state");
                }
            }
            Err(err) => {
                tracing::warn!(issue_id, error = %err, "issue.board failed to serialize auto_review state");
            }
        }
    }

    async fn readonly_issue_place_async(&self, issue: &Issue, drive_is_local: bool) -> Option<PathBuf> {
        if let Some(worker) = self.on_board_async(issue).await
            && let Some(cwd) = worker.cwd.as_deref().filter(|c| !c.is_empty())
        {
            return Some(PathBuf::from(cwd));
        }
        self.resolve_issue_cwd_async(issue, drive_is_local).await
    }

    /// Dispatches a readonly auto-reviewer for `InReview` issues when an eligible
    /// enabled reviewer profile applies and `mandate.max_bot_review_rounds` has remaining budget.
    pub(in crate::issue) async fn dispatch_auto_reviews_async(&self) {
        let Some(reviewer) = self.runtime.driver().reviewer_profile() else {
            return;
        };
        let (issues, sessions) = match tokio::try_join!(self.issues_async(), self.sessions_async()) {
            Ok(pair) => pair,
            Err(err) => {
                tracing::warn!(error = %err, "issue.board auto-review dispatch failed to load issues/sessions");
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
            let issue_guard = self.issue_lock(&issue.id).await;
            let Some(fresh) = self.issue_async(&issue.id).await.ok().flatten() else {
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
            let Some(worker) = self.on_board_async(&fresh).await else {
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
                    && self.session_engine().session_issue_id_async(&s.id).await.as_deref() == Some(fresh.id.as_str())
                {
                    review_running = true;
                    break;
                }
            }
            if review_running {
                continue;
            }
            let previous_doc = self.load_auto_review_async(&fresh.id).await;
            if previous_doc.rounds >= fresh.mandate.max_bot_review_rounds {
                continue;
            }
            if previous_doc.last_session_id.as_deref() == Some(worker.id.as_str()) && previous_doc.last_session_runs == worker.runs {
                continue;
            }
            let Ok(drive) = self.runtime.driver().drive(Some(&reviewer.id), &fresh).await else {
                continue;
            };
            let cwd = self.readonly_issue_place_async(&fresh, drive.is_local).await;
            let next_round = previous_doc.rounds + 1;
            let next_doc = AutoReviewDoc {
                rounds: next_round,
                last_session_id: Some(worker.id.clone()),
                last_session_runs: worker.runs,
            };
            self.save_auto_review_async(&fresh.id, &next_doc).await;
            drop(issue_guard);

            let summary = worker
                .last_run
                .as_ref()
                .map(|r| r.summary.trim())
                .filter(|s| !s.is_empty())
                .unwrap_or("(no summary provided)");
            let rows = self.acceptance_rows_async(&fresh).await;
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
            if let Err(e) = self.session_engine().hire_readonly_async(hire, RunMode::ReadOnlyReview).await {
                self.save_auto_review_async(&fresh.id, &previous_doc).await;
                eprintln!("vibevalley: auto-reviewer dispatch for #{}: {e}", fresh.number);
            }
        }
    }

    /// Dispatches or re-engages a readonly `@<agent>` collaborator session for `issue_id`
    /// without acquiring write ownership or disturbing the issue's primary worker.
    pub(crate) async fn dispatch_collaborator_async(&self, issue_id: &str, agent_id: &str, message_body: &str, _message_id: &str) -> Result<String> {
        let fresh = self.stored_async(issue_id).await?;
        if fresh.status.is_closed() {
            return Err(BoardError::Api(ApiError::new(
                BizCode::IssueRefused,
                vibevalley_i18n::t("server.issue.closed", &[]),
            )));
        }
        let drive = self.runtime.driver().drive(Some(agent_id), &fresh).await?;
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
        let sessions = self.sessions_async().await?;
        for s in sessions {
            if s.is_readonly_issue_helper()
                && s.profile_id() == Some(agent_id)
                && !matches!(s.phase, Phase::Closed(_))
                && self.session_engine().session_issue_id_async(&s.id).await.as_deref() == Some(fresh.id.as_str())
                && self.session_engine().helper_mode_async(&s, Some(&fresh)).await == RunMode::ReadOnlyCollaborator
            {
                if let Some(steered) = self.session_engine().steer_async(&s, &prompt).await {
                    return steered.map(|()| s.id).map_err(Into::into);
                }
                return self
                    .session_engine()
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
        let cwd = self.readonly_issue_place_async(&fresh, drive.is_local).await;
        let name = format!("{} #{}", drive.name, fresh.number);
        self.session_engine()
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
}
