//! Isolated runtime execution bridge (`issue/board/runtime_bridge.rs`):
//! implements [`IssueExecutionPort`] over [`crate::agent::runtime::Runtime`] and hosts the
//! legacy `Board` constructors/accessors kept for existing callers while #259
//! transitions work-item flows onto event-driven orchestration.

use std::sync::{Arc, Weak};

use v_agent::durable::BoxFuture;
use v_oar::{Registry, StopReason};
use vibevalley_protocol::{Issue, Outcome, Session, SessionClose};

use super::super::execution_port::{
    ClaimedIssueWords, DispatchIssueRun, DispatchedRun, IssueAgentInfo, IssueExecutionPort, IssueMessageDelivery, StartRefineRun, StartedRefinement,
};
use super::super::store::{BoardConfig, BoardError, IssueChange, IssueState, Opened, Result};
use super::super::types::read_round;
use super::Board;
use super::helpers::{brief, combine_words, default_words};
use crate::agent::runtime::{
    DraftEnd, Hire, MailboxSource, MailboxStatus, Report, RoundEnd, Rounds, RunMode, Runtime, SessionEngine, combine_report_and_failure, trigger_of,
};
use crate::context::Context;
use crate::repo::Repo;
use crate::storage::Storage;

/// Concrete [`IssueExecutionPort`] backed by [`Runtime`] and [`SessionEngine`].
pub struct RuntimeExecutionAdapter {
    runtime: Arc<Runtime>,
    state: Arc<IssueState>,
    storage: Option<Arc<Storage>>,
}

impl RuntimeExecutionAdapter {
    pub fn new(runtime: Arc<Runtime>, state: Arc<IssueState>, storage: Option<Arc<Storage>>) -> Self {
        Self { runtime, state, storage }
    }
}

impl IssueExecutionPort for RuntimeExecutionAdapter {
    fn check_agent(&self, agent: &str) -> Result<()> {
        self.runtime.driver().check(agent).map_err(BoardError::from)
    }

    fn resolve_agent_key(&self, raw: &str) -> String {
        self.runtime.driver().resolve_agent_key(raw)
    }

    fn profile_info(&self, id: &str) -> Option<IssueAgentInfo> {
        self.runtime.driver().profile_info(id).map(|p| IssueAgentInfo {
            name: p.name,
            is_external: p.is_external,
            is_orchestrator: p.is_orchestrator,
        })
    }

    fn dismiss_session<'a>(&'a self, session_id: &'a str, close: Option<SessionClose>) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            match close {
                Some(_) => self.runtime.session_engine().dismiss_with_close(session_id, close).await?,
                None => self.runtime.session_engine().dismiss(session_id).await?,
            }
            Ok(())
        })
    }

    fn abort_turn<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            self.runtime.session_engine().abort_turn(session_id).await?;
            Ok(())
        })
    }

    fn abort_if_working<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            let sessions = self.runtime.session_engine();
            if sessions.is_live(session_id) && sessions.session(session_id).await.is_some_and(|s| s.phase.is_working()) {
                sessions.abort_turn(session_id).await?;
            }
            Ok(())
        })
    }

    fn steer_session<'a>(&'a self, session: &'a Session, words: &'a str) -> BoxFuture<'a, Option<Result<()>>> {
        Box::pin(async move {
            self.runtime
                .session_engine()
                .steer(session, words)
                .await
                .map(|res| res.map_err(BoardError::from))
        })
    }

    fn enqueue_session_words<'a>(&'a self, session_id: &'a str, key: &'a str, words: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            self.runtime
                .session_engine()
                .enqueue_mailbox(session_id, key, MailboxSource::IssueComment, None, words)
                .await?;
            Ok(())
        })
    }

    fn claim_issue_comments<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<ClaimedIssueWords>> {
        Box::pin(async move {
            let claimed = self.runtime.session_engine().claim_pending_issue_comments(session_id).await?;
            let claimed_ids: Vec<i64> = claimed.iter().map(|m| m.id).collect();
            let heard_ids: Vec<String> = claimed.iter().filter_map(|m| m.source_message_id.clone()).collect();
            let parts: Vec<String> = claimed.into_iter().map(|m| m.payload).collect();
            Ok(ClaimedIssueWords { parts, claimed_ids, heard_ids })
        })
    }

    fn settle_mailboxes<'a>(&'a self, claimed_ids: &'a [i64], run_id: Option<&'a str>, ok: bool) -> BoxFuture<'a, ()> {
        Box::pin(async move {
            let sessions = self.runtime.session_engine();
            if ok {
                for &mid in claimed_ids {
                    if let Err(e) = sessions.settle_mailbox(mid, true, run_id).await {
                        tracing::warn!(mailbox_id = mid, error = %e, "issue.board failed to settle claimed mailbox");
                    }
                }
            } else if let Err(e) = sessions.requeue_claimed_mailboxes(claimed_ids).await {
                tracing::warn!(error = %e, "issue.board failed to requeue claimed mailbox");
            }
        })
    }

    fn deliver_issue_message<'a>(
        &'a self,
        worker_id: &'a str,
        issue_id: &'a str,
        key: &'a str,
        words: &'a str,
        board_session: Option<&'a Session>,
    ) -> BoxFuture<'a, Result<IssueMessageDelivery>> {
        Box::pin(async move {
            let sessions = self.runtime.session_engine();
            let mail_key = format!("issue:{issue_id}:{key}");
            let mail_entry = sessions
                .enqueue_mailbox(worker_id, &mail_key, MailboxSource::IssueComment, Some(key), words)
                .await?;
            match mail_entry.status {
                MailboxStatus::Done | MailboxStatus::Claimed | MailboxStatus::Withdrawn => return Ok(IssueMessageDelivery::Handled),
                MailboxStatus::Failed => {
                    return Err(BoardError::Other(mail_entry.result.unwrap_or_default()));
                }
                MailboxStatus::Pending => {}
            }
            if let Some(session) = board_session
                && session.phase.is_working()
                && sessions.is_live(&session.id)
                && let Some(steered) = sessions.steer(session, words).await
            {
                if steered.is_ok()
                    && let Err(err) = sessions.append_run_heard(&session.id, &[key.to_string()]).await
                {
                    tracing::warn!(issue_id, session_id = %session.id, error = %err, "issue.tell failed to record heard id on active run");
                }
                if let Err(err) = sessions.claim_mailbox_by_key(&mail_key).await {
                    tracing::warn!(issue_id, mail_key = %mail_key, error = %err, "issue.tell failed to claim active-run mailbox");
                }
                let active_run = sessions.active_run_id(&session.id);
                let steer_err = steered.as_ref().err().map(|e| e.to_string());
                let result_text = if steered.is_ok() { active_run.as_deref() } else { steer_err.as_deref() };
                if let Err(err) = sessions.settle_mailbox(mail_entry.id, steered.is_ok(), result_text).await {
                    tracing::warn!(issue_id, mailbox_id = mail_entry.id, error = %err, "issue.tell failed to settle steered mailbox");
                }
                return steered.map(|()| IssueMessageDelivery::Handled).map_err(BoardError::from);
            }
            Ok(IssueMessageDelivery::PendingDispatch)
        })
    }

    fn has_pending_issue_comments<'a>(&'a self, worker_id: &'a str) -> BoxFuture<'a, bool> {
        Box::pin(async move { self.runtime.session_engine().has_pending_issue_comments(worker_id).await.unwrap_or(false) })
    }

    fn dispatch_issue_run<'a>(&'a self, req: DispatchIssueRun) -> BoxFuture<'a, Result<DispatchedRun>> {
        Box::pin(async move {
            let mut issue_for_prompt = req.issue.clone();
            if !req.prompt_description.is_empty() {
                issue_for_prompt.description = req.prompt_description;
            }
            match req.session {
                Some(s) => {
                    let words = req.words.unwrap_or_else(|| default_words(&req.issue));
                    let trigger = trigger_of(req.kind, Some(words.clone()));
                    let storage = self.storage.as_deref();
                    let again = |words: &str| {
                        format!(
                            "{}\n\nYou are taking this issue up again; earlier work may exist in the workspace or your branch: \
                             check `git status` and `git log` first if working in a repo.",
                            brief(&issue_for_prompt, &req.acceptance, Some(words), storage)
                        )
                    };
                    let live_hook = self.state.issue_change_hook(req.issue.id.clone(), IssueChange::Answered);
                    let is_worker = req.issue.refining.as_ref().map(|r| r.session.as_str()) != Some(s.id.as_str());
                    let reopen_hook = (!s.is_readonly_issue_helper()).then(|| {
                        self.state.issue_change_hook(
                            req.issue.id.clone(),
                            IssueChange::Started {
                                session: s.id.clone(),
                                drafting_name: (!is_worker).then(|| s.name.clone()),
                            },
                        )
                    });
                    let (sid, run_id) = self
                        .runtime
                        .session_engine()
                        .next_round(&req.issue, &s, words, again, trigger, req.heard_ids, Some(live_hook), reopen_hook)
                        .await?;
                    Ok(DispatchedRun {
                        session_id: sid,
                        run_id: Some(run_id),
                    })
                }
                None => {
                    let drive = self.runtime.driver().drive(req.issue.assigned_agent(), &req.issue).await?;
                    let cwd = drive.is_local.then_some(req.local_cwd).flatten();
                    let name = format!("{} #{}", drive.name, req.issue.number);
                    let state = self.state.clone();
                    let issue_id = req.issue.id.clone();
                    let combined_words = combine_words(req.pre_hire_words, req.words);
                    let sid = self
                        .runtime
                        .session_engine()
                        .hire(Hire {
                            issue: &req.issue,
                            prompt: brief(&issue_for_prompt, &req.acceptance, combined_words.as_deref(), self.storage.as_deref()),
                            trigger: trigger_of(req.kind, combined_words),
                            drive,
                            cwd,
                            name,
                            brief: req.issue.title.clone(),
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
                    Ok(DispatchedRun { session_id: sid, run_id: None })
                }
            }
        })
    }

    fn start_refinement<'a>(&'a self, req: StartRefineRun) -> BoxFuture<'a, Result<StartedRefinement>> {
        Box::pin(async move {
            let drive = self.runtime.driver().drafter(&req.issue).await?;
            let cwd = drive.is_local.then_some(req.local_cwd).flatten();
            let assigned_agent = if req.issue.assigned_agent().is_none() && !drive.agent.is_empty() {
                Some(drive.agent.clone())
            } else {
                None
            };
            let issue = match &assigned_agent {
                Some(agent) => self.state.change(&req.issue.id, IssueChange::Assigned(agent.clone())).await?,
                None => req.issue,
            };
            let name = format!("{} (draft #{})", drive.name, issue.number);
            let hook_name = name.clone();
            let state = self.state.clone();
            let issue_id = issue.id.clone();
            let session_id = self
                .runtime
                .session_engine()
                .hire(Hire {
                    issue: &issue,
                    name,
                    brief: format!("Draft: {}", issue.title),
                    drive,
                    cwd,
                    drafting: true,
                    prompt: req.prompt,
                    trigger: trigger_of(vibevalley_protocol::RunTriggerKind::Refine, req.words),
                    on_start: Some(Box::new(move |sid| {
                        state.issue_change_hook(
                            issue_id,
                            IssueChange::Started {
                                session: sid.to_string(),
                                drafting_name: Some(hook_name),
                            },
                        )
                    })),
                })
                .await?;
            Ok(StartedRefinement { session_id, assigned_agent })
        })
    }

    fn close<'a>(&'a self) -> BoxFuture<'a, ()> {
        Box::pin(async move {
            self.runtime.close().await;
        })
    }
}

/// Bridges session round completions from [`SessionEngine`] back onto [`Board`].
struct Heard(Weak<Board>);

impl Rounds for Heard {
    fn lookup_issue<'a>(&'a self, issue_id: &'a str) -> BoxFuture<'a, Option<Issue>> {
        let weak = self.0.clone();
        Box::pin(async move {
            let board = weak.upgrade()?;
            board.issue(issue_id).await.ok().flatten()
        })
    }

    fn round_ended(&self, end: RoundEnd) -> BoxFuture<'_, ()> {
        let weak = self.0.clone();
        Box::pin(async move {
            if let Some(board) = weak.upgrade() {
                board.finish_round_ended(end).await;
            }
        })
    }

    fn after(&self) -> BoxFuture<'_, ()> {
        let weak = self.0.clone();
        Box::pin(async move {
            if let Some(board) = weak.upgrade() {
                board.after_round(board.clone()).await;
            }
        })
    }
}

impl Board {
    /// Takes the board lock and wires issue workflow coordination onto an already-opened
    /// [`Runtime`]. Call `refresh_queue` afterwards to send what waits.
    pub async fn open(ctx: Arc<Context>, runtime: Arc<Runtime>, opened: Opened, repos: Option<Arc<Repo>>) -> Result<Arc<Board>> {
        Self::with_storage(ctx, runtime, opened, repos, None).await
    }

    /// Takes the board lock with optional content-addressed [`Storage`] and wires a
    /// [`RuntimeExecutionAdapter`] onto the board.
    pub async fn with_storage(
        ctx: Arc<Context>,
        runtime: Arc<Runtime>,
        opened: Opened,
        repos: Option<Arc<Repo>>,
        storage: Option<Arc<Storage>>,
    ) -> Result<Arc<Board>> {
        let config = runtime.config().clone();
        let env = Arc::new(super::super::types::IssueEnv::new(
            ctx.service.clone(),
            ctx.live.clone(),
            ctx.outbox.clone(),
            ctx.feed.clone(),
            ctx.clock.clone(),
        ));
        let state = Arc::new(IssueState::new(env.clone()));
        let execution: Arc<dyn IssueExecutionPort> = Arc::new(RuntimeExecutionAdapter::new(runtime.clone(), state.clone(), storage.clone()));
        let board = Self::open_inner(env, state, config, execution, Some(runtime.clone()), repos, storage).await?;
        runtime.session_engine().on_rounds(Box::new(Heard(Arc::downgrade(&board))));
        // A draft cut short leaves its issue as it was.
        for draft in opened.drafts {
            runtime.session_engine().dismiss(&draft).await?;
        }
        Ok(board)
    }

    /// Standalone convenience constructor opening a [`Runtime`] backed by `registry`.
    pub async fn open_standalone(ctx: Arc<Context>, registry: Arc<Registry>, config: BoardConfig) -> Result<Arc<Board>> {
        let paused = Self::paused_issue_ids(&ctx.service).await?;
        let drivers = Arc::new(crate::agent::runtime::RuntimeDriver {
            registry,
            model: config.model.clone(),
        });
        let (runtime, opened) = crate::agent::runtime::open_runtime_with_paused(ctx.clone(), None, drivers, config, &paused).await?;
        Board::open(ctx, runtime, opened, None).await
    }

    /// Legacy accessor returning the attached [`Runtime`]. Panics on a pure work-item board
    /// opened via [`Board::open_work_item_board`].
    pub fn runtime(&self) -> &Arc<Runtime> {
        self.runtime
            .as_ref()
            .expect("Board::runtime() called on a work-item board opened without a Runtime")
    }

    /// Legacy accessor returning the attached [`SessionEngine`]. Panics on a pure work-item
    /// board opened via [`Board::open_work_item_board`].
    pub fn session_engine(&self) -> &SessionEngine {
        self.runtime().session_engine()
    }

    /// Evaluates whether an active built-in worker run has criteria ready for grading.
    pub async fn review_work(&self, vendor: &str, run_id: &str, candidate: &str) -> Result<Option<(Issue, Report)>> {
        let Some(runtime) = &self.runtime else {
            return Ok(None);
        };
        let Some(snap) = runtime.active_run_snapshot(vendor, run_id).await? else {
            return Ok(None);
        };
        let issue_id = match snap.session.issue_id() {
            Some(id) => id.to_owned(),
            None => {
                let Some(id) = runtime.session_engine().session_issue_id(&snap.session.id).await else {
                    return Ok(None);
                };
                id
            }
        };
        let Some(issue) = self.issue(&issue_id).await? else {
            return Ok(None);
        };
        if issue.acceptance.is_none_or(|p| p.total == 0) {
            return Ok(None);
        }
        let round = read_round(&issue, StopReason::Completed, snap.report.as_ref(), candidate, &[]);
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

    /// Settles an issue-bound session round reported by [`SessionEngine`].
    async fn finish_round_ended(&self, end: RoundEnd) {
        let Some(runtime) = &self.runtime else {
            return;
        };
        let Some(issue) = self.issue(&end.issue_id).await.ok().flatten() else {
            return;
        };
        if end.refining {
            self.finish_draft(
                runtime,
                DraftEnd {
                    spent: end.spent,
                    session: end.session,
                    issue,
                    reason: end.reason,
                    said: end.said,
                    asked: end.asked,
                },
            )
            .await;
            return;
        }
        let failed = matches!(end.reason, StopReason::Error | StopReason::MaxTurns);
        let mut round = read_round(
            &issue,
            end.reason.clone(),
            end.report.as_ref(),
            end.graded_output.as_deref().unwrap_or(&end.said),
            &end.asked,
        );
        if failed {
            let error_fact = end.failure.as_deref().map(str::trim).filter(|e| !e.is_empty()).or_else(|| {
                end.report.as_ref().map(|_| match end.reason {
                    StopReason::MaxTurns => crate::issue::phrases::issue_phrases().max_turns.as_str(),
                    _ => crate::issue::phrases::issue_phrases().connection_lost.as_str(),
                })
            });
            if let Some(error) = error_fact {
                round.summary = combine_report_and_failure(end.report.as_ref(), error);
            }
        } else if let Some(error) = end.failure.as_deref().map(str::trim).filter(|e| !e.is_empty())
            && round.outcome == Outcome::Interrupted
        {
            round.summary = combine_report_and_failure(end.report.as_ref(), error);
        }
        let outcome = round.outcome;
        let sessions = runtime.session_engine();
        let mode = sessions.helper_mode(&end.session, Some(&issue));
        let tx_hook = if matches!(mode, RunMode::ReadOnlyReview | RunMode::ReadOnlyCollaborator) {
            None
        } else {
            Some(self.state.issue_change_hook(
                issue.id.clone(),
                IssueChange::Reported {
                    questions: (round.outcome != Outcome::Interrupted).then_some(round.questions),
                    answer: round.answer.clone(),
                    delivery_receipt: round.delivery_receipt,
                },
            ))
        };
        sessions.finish_run_record(&end.session.id, end.run_id.as_deref(), outcome).await;
        if let Err(error) = sessions
            .settle_report(
                &end.session,
                crate::agent::runtime::session::ReportSettlement {
                    outcome,
                    summary: round.summary,
                    spent: end.spent,
                    answer: round.answer,
                    run_id: end.run_id,
                    fix: end.failure_fix,
                    tx_hook,
                },
            )
            .await
        {
            eprintln!("vibevalley: settling {}: {error}", end.session.id);
            return;
        }
        if let Some(r) = end.report.as_ref() {
            sessions.enqueue_remember_notes(&end.session, r).await;
        }
    }

    async fn finish_draft(&self, runtime: &Runtime, end: DraftEnd) {
        let DraftEnd {
            spent,
            session,
            issue,
            reason,
            said,
            asked,
        } = end;
        let read = if reason == StopReason::Completed {
            vibevalley_core::refine::parse_refinement(&said)
        } else {
            Err(format!("the draft did not finish ({reason:?})"))
        };
        let (outcome, said_back) = match &read {
            Ok(draft) => (Outcome::Completed, draft.title.clone()),
            Err(problem) => (
                if reason == StopReason::Aborted {
                    Outcome::Interrupted
                } else {
                    Outcome::Failed
                },
                problem.clone(),
            ),
        };
        let sessions = runtime.session_engine();
        if let Err(err) = sessions.end_run(&session.id, outcome, &said_back, spent.clone()).await {
            tracing::warn!(issue_id = %issue.id, session_id = %session.id, error = %err, "issue.refine failed to record run end");
        }
        let name = |key: &str, extra: (&str, String)| vibevalley_core::i18n::t(key, &[("name", session.name.clone().into()), (extra.0, extra.1.into())]);
        let mut drafted_standards: Option<Vec<String>> = None;
        let (told, final_change) = match read {
            Ok(draft) => {
                let mut questions = vibevalley_core::text::questions_from_text(&said);
                questions.extend(asked.iter().cloned());
                let questions = vibevalley_core::refine::open_questions(&questions);
                let description = vibevalley_core::refine::refinement_description(&draft);
                let standards = vibevalley_core::refine::kept(&draft.acceptance);
                let mut parts = vec![draft.title.clone(), description.clone()];
                parts.extend(standards.iter().cloned());
                drafted_standards = Some(standards);
                parts.extend(questions.iter().map(|q| {
                    std::iter::once(q.question.clone())
                        .chain(q.options.iter().cloned())
                        .collect::<Vec<_>>()
                        .join("\n")
                }));
                let drafted = IssueChange::Drafted {
                    title: draft.title.clone(),
                    description,
                    questions,
                };
                (parts.join("\n\n"), drafted)
            }
            Err(problem) if reason == StopReason::Completed => (name("server.issue.refinement.unread", ("problem", problem)), IssueChange::DraftCleared),
            Err(_) => (
                name("server.issue.refinement.unfinished", ("summary", vibevalley_core::text::summary_of(&said))),
                IssueChange::DraftCleared,
            ),
        };
        if let Err(err) = sessions
            .settle_report(&session, crate::agent::runtime::session::ReportSettlement::new(outcome, told, spent))
            .await
        {
            tracing::warn!(issue_id = %issue.id, session_id = %session.id, error = %err, "issue.refine failed to settle report");
        }
        if let Err(e) = sessions.dismiss(&session.id).await {
            eprintln!("vibevalley: draft session {}: {e}", session.id);
        }
        self.apply_draft_outcome(&issue, drafted_standards.as_deref(), final_change).await;
    }
}
