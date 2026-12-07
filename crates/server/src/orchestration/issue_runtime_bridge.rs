//! L4 runtime execution bridge (`orchestration::issue_runtime_bridge`):
//! implements [`IssueExecutionPort`] over [`Runtime`] / [`SessionEngine`] and
//! connects round-settlement callbacks back onto the pure work-item [`Board`].
//!
//! Living in L4 `orchestration/` guarantees that L2 `issue/` has zero direct
//! imports from `agent`, `runtime`, `v_agent`, or `v_oar`.

use std::sync::{Arc, Weak};

use v_oar::{Registry, StopReason};
use vibevalley_core::SliceMask;
use vibevalley_protocol::{Issue, Millis, Outcome, Session, SessionClose};

use crate::agent::runtime::{
    AtomicTxHook, DraftEnd, Hire, MailboxSource, MailboxStatus, Opened, RoundEnd, Rounds, RunMode, Runtime, RuntimeBoxFuture, RuntimeConfig, RuntimeError,
    SessionTx, combine_report_and_failure, read_round, trigger_of,
};
use crate::context::{BoxFuture, Context};
use crate::issue::board::{brief, combine_words, default_words};
use crate::issue::{
    Board, BoardConfig, BoardError, ClaimedIssueWords, DispatchIssueRun, DispatchedRun, IssueAgentInfo, IssueChange, IssueEnv, IssueExecutionPort,
    IssueMessageDelivery, IssueState, Result, StartRefineRun, StartedRefinement,
};
use crate::repo::Repo;
use crate::storage::Storage;

/// Projects the minimal work-item [`BoardConfig`] from a [`RuntimeConfig`].
pub fn board_config_from_runtime(config: &RuntimeConfig) -> BoardConfig {
    BoardConfig {
        data_dir: config.data_dir.clone(),
        records_dir: config.records_dir.clone(),
        repos_dir: config.repos_dir.clone(),
        space_limit: config.space_limit,
        per_repo: config.per_repo,
    }
}

/// Converts a [`RuntimeError`] into a [`BoardError`] at the L4 orchestration boundary.
pub fn runtime_error_to_board(err: RuntimeError) -> BoardError {
    match err {
        RuntimeError::Durable(e) => BoardError::Store(crate::service::DbError::custom(e.to_string())),
        RuntimeError::Agent(e) => BoardError::Other(e.to_string()),
        RuntimeError::Store(e) => BoardError::Store(crate::service::DbError::custom(e)),
        RuntimeError::Other(s) => BoardError::Other(s),
        RuntimeError::Api(e) => BoardError::Api(e),
    }
}

/// Atomic transaction hook folding an [`IssueChange`] inside a [`SessionEngine`] transaction.
struct FoldIssueChangeHook {
    issue_id: String,
    change: IssueChange,
}

impl AtomicTxHook for FoldIssueChangeHook {
    fn apply<'a>(self: Box<Self>, tx: &'a dyn SessionTx, at: Millis) -> RuntimeBoxFuture<'a, crate::agent::runtime::Result<SliceMask>> {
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

fn issue_change_hook(issue_id: String, change: IssueChange) -> Box<dyn AtomicTxHook> {
    Box::new(FoldIssueChangeHook { issue_id, change })
}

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
        self.runtime.driver().check(agent).map_err(runtime_error_to_board)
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
                Some(_) => self
                    .runtime
                    .session_engine()
                    .dismiss_with_close(session_id, close)
                    .await
                    .map_err(runtime_error_to_board)?,
                None => self.runtime.session_engine().dismiss(session_id).await.map_err(runtime_error_to_board)?,
            }
            Ok(())
        })
    }

    fn abort_turn<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            self.runtime.session_engine().abort_turn(session_id).await.map_err(runtime_error_to_board)?;
            Ok(())
        })
    }

    fn abort_if_working<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            let sessions = self.runtime.session_engine();
            if sessions.is_live(session_id) && sessions.session(session_id).await.is_some_and(|s| s.phase.is_working()) {
                sessions.abort_turn(session_id).await.map_err(runtime_error_to_board)?;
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
                .map(|res| res.map_err(runtime_error_to_board))
        })
    }

    fn enqueue_session_words<'a>(&'a self, session_id: &'a str, key: &'a str, words: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            self.runtime
                .session_engine()
                .enqueue_mailbox(session_id, key, MailboxSource::IssueComment, None, words)
                .await
                .map_err(runtime_error_to_board)?;
            Ok(())
        })
    }

    fn claim_issue_comments<'a>(&'a self, session_id: &'a str) -> BoxFuture<'a, Result<ClaimedIssueWords>> {
        Box::pin(async move {
            let claimed = self
                .runtime
                .session_engine()
                .claim_pending_issue_comments(session_id)
                .await
                .map_err(runtime_error_to_board)?;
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
                        tracing::warn!(mailbox_id = mid, error = %e, "orchestration.issue_runtime_bridge failed to settle claimed mailbox");
                    }
                }
            } else if let Err(e) = sessions.requeue_claimed_mailboxes(claimed_ids).await {
                tracing::warn!(error = %e, "orchestration.issue_runtime_bridge failed to requeue claimed mailbox");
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
                .await
                .map_err(runtime_error_to_board)?;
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
                return steered.map(|()| IssueMessageDelivery::Handled).map_err(runtime_error_to_board);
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
                    let live_hook = issue_change_hook(req.issue.id.clone(), IssueChange::Answered);
                    let is_worker = req.issue.refining.as_ref().map(|r| r.session.as_str()) != Some(s.id.as_str());
                    let reopen_hook = (!s.is_readonly_issue_helper()).then(|| {
                        issue_change_hook(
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
                        .await
                        .map_err(runtime_error_to_board)?;
                    Ok(DispatchedRun {
                        session_id: sid,
                        run_id: Some(run_id),
                    })
                }
                None => {
                    let drive = self
                        .runtime
                        .driver()
                        .drive(req.issue.assigned_agent(), &req.issue)
                        .await
                        .map_err(runtime_error_to_board)?;
                    let cwd = drive.is_local.then_some(req.local_cwd).flatten();
                    let name = format!("{} #{}", drive.name, req.issue.number);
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
                                issue_change_hook(
                                    issue_id,
                                    IssueChange::Started {
                                        session: sid.to_string(),
                                        drafting_name: None,
                                    },
                                )
                            })),
                        })
                        .await
                        .map_err(runtime_error_to_board)?;
                    Ok(DispatchedRun { session_id: sid, run_id: None })
                }
            }
        })
    }

    fn start_refinement<'a>(&'a self, req: StartRefineRun) -> BoxFuture<'a, Result<StartedRefinement>> {
        Box::pin(async move {
            let drive = self.runtime.driver().drafter(&req.issue).await.map_err(runtime_error_to_board)?;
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
                        issue_change_hook(
                            issue_id,
                            IssueChange::Started {
                                session: sid.to_string(),
                                drafting_name: Some(hook_name),
                            },
                        )
                    })),
                })
                .await
                .map_err(runtime_error_to_board)?;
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
struct Heard {
    board: Weak<Board>,
    runtime: Weak<Runtime>,
}

impl Rounds for Heard {
    fn lookup_issue<'a>(&'a self, issue_id: &'a str) -> BoxFuture<'a, Option<Issue>> {
        let weak = self.board.clone();
        Box::pin(async move {
            let board = weak.upgrade()?;
            board.issue(issue_id).await.ok().flatten()
        })
    }

    fn round_ended(&self, end: RoundEnd) -> BoxFuture<'_, ()> {
        let board = self.board.clone();
        let runtime = self.runtime.clone();
        Box::pin(async move {
            if let (Some(board), Some(runtime)) = (board.upgrade(), runtime.upgrade()) {
                finish_round_ended(&board, &runtime, end).await;
            }
        })
    }

    fn after(&self) -> BoxFuture<'_, ()> {
        let weak = self.board.clone();
        Box::pin(async move {
            if let Some(board) = weak.upgrade() {
                board.after_round(board.clone()).await;
            }
        })
    }
}

/// Opens a [`Board`] wired to an already-opened [`Runtime`] via [`RuntimeExecutionAdapter`],
/// hooks round settlement callbacks, and dismisses interrupted draft sessions.
pub async fn open_runtime_board(
    ctx: Arc<Context>,
    runtime: Arc<Runtime>,
    opened: Opened,
    repos: Option<Arc<Repo>>,
    storage: Option<Arc<Storage>>,
) -> Result<Arc<Board>> {
    let config = board_config_from_runtime(runtime.config());
    let env = Arc::new(IssueEnv::new(
        ctx.service.clone(),
        ctx.live.clone(),
        ctx.outbox.clone(),
        ctx.feed.clone(),
        ctx.clock.clone(),
    ));
    let state = Arc::new(IssueState::new(env.clone()));
    let execution: Arc<dyn IssueExecutionPort> = Arc::new(RuntimeExecutionAdapter::new(runtime.clone(), state.clone(), storage.clone()));
    let board = Board::open_with_state_and_port(env, state, config, execution, repos, storage).await?;
    runtime.session_engine().on_rounds(Box::new(Heard {
        board: Arc::downgrade(&board),
        runtime: Arc::downgrade(&runtime),
    }));
    // A draft cut short leaves its issue as it was.
    for draft in opened.drafts {
        runtime.session_engine().dismiss(&draft).await.map_err(runtime_error_to_board)?;
    }
    Ok(board)
}

/// Standalone convenience constructor opening a [`Runtime`] + [`Board`] pair backed by `registry`.
pub async fn open_standalone_board(ctx: Arc<Context>, registry: Arc<Registry>, config: RuntimeConfig) -> Result<(Arc<Board>, Arc<Runtime>)> {
    let paused = Board::paused_issue_ids(&ctx.service).await?;
    let drivers = Arc::new(crate::agent::runtime::RuntimeDriver {
        registry,
        model: config.model.clone(),
    });
    let (runtime, opened) = crate::agent::runtime::open_runtime_with_paused(ctx.clone(), None, drivers, config, &paused)
        .await
        .map_err(runtime_error_to_board)?;
    let board = open_runtime_board(ctx, runtime.clone(), opened, None, None).await?;
    Ok((board, runtime))
}

async fn finish_round_ended(board: &Board, runtime: &Runtime, end: RoundEnd) {
    let Some(issue) = board.issue(&end.issue_id).await.ok().flatten() else {
        return;
    };
    if end.refining {
        finish_draft(
            board,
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
        Some(issue_change_hook(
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
        tracing::warn!(session_id = %end.session.id, error = %error, "failed to settle session round");
        return;
    }
    if let Some(r) = end.report.as_ref() {
        sessions.enqueue_remember_notes(&end.session, r).await;
    }
}

async fn finish_draft(board: &Board, runtime: &Runtime, end: DraftEnd) {
    let DraftEnd {
        spent,
        session,
        issue,
        reason,
        said,
        asked,
    } = end;
    let read = if reason == StopReason::Completed {
        match vibevalley_core::refine::parse_refinement(&said) {
            Ok(draft) => Ok(draft),
            Err(err) => Err(err.to_string()),
        }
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
        tracing::warn!(issue_id = %issue.id, session_id = %session.id, error = %e, "failed to dismiss draft session");
    }
    board.apply_draft_outcome(&issue, drafted_standards.as_deref(), final_change).await;
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use v_oar::Registry;
    use vibevalley_protocol::{Issue, IssueUpdate, Landing, Priority};

    use super::open_standalone_board;
    use crate::agent::runtime::RuntimeConfig;
    use crate::context::Context;
    use crate::issue::{IssueChange, NewIssue};

    #[tokio::test]
    async fn issue_state_decoupled_from_runtime_write_lock_and_uses_targeted_derivation() {
        let dir = tempfile::tempdir().unwrap();
        let ctx = Context::test_in(dir.path()).await;
        let (board, runtime) = open_standalone_board(ctx.clone(), Arc::new(Registry::new()), RuntimeConfig::under(dir.path()))
            .await
            .unwrap();

        // 1. Seed 120 archived closed issues + 1 parent + 1 open child to verify board window & local derivation.
        let mut archived = Vec::with_capacity(120);
        for n in 1..=120i64 {
            let mut item = Issue::new(format!("arch-{n}"), n, format!("Archived #{n}"), 1_000 + n);
            item.delivered = Some(Landing::Merged);
            item.closed_at = Some(2_000 + n);
            archived.push(item);
        }
        board.state().put_issues(&archived).await.unwrap();

        let parent = board
            .create(NewIssue {
                title: "Parent feature".into(),
                ..Default::default()
            })
            .await
            .unwrap();
        let child = board
            .create(NewIssue {
                title: "Child task".into(),
                parent: Some(parent.id.clone()),
                ..Default::default()
            })
            .await
            .unwrap();
        let sibling = board
            .create(NewIssue {
                title: "Independent task".into(),
                ..Default::default()
            })
            .await
            .unwrap();

        let window = board.raw_issues_for_board(&[]).await.unwrap();
        assert_eq!(window.len(), 50 + 3, "board window must prune archived history beyond top 50 closed");

        let full = board.issues().await.unwrap();
        let full_parent = full.iter().find(|i| i.id == parent.id).unwrap();
        assert_eq!(board.issue(&parent.id).await.unwrap().unwrap(), *full_parent);
        assert_eq!(board.issue(&format!("#{}", parent.number)).await.unwrap().unwrap(), *full_parent);
        assert_eq!(board.issue(&parent.number.to_string()).await.unwrap().unwrap(), *full_parent);

        // 2. Hold `runtime.write_lock()` exclusively (simulating an active SessionEngine turn commit).
        //    Unrelated IssueState edits MUST proceed immediately without blocking on runtime.write_lock().
        let _held_session_lock = runtime.write_lock().lock().await;
        let drafted = v_core::task::timeout(
            Duration::from_secs(2),
            board.state().change(
                &sibling.id,
                IssueChange::Drafted {
                    title: "Drafted while session write_lock held".into(),
                    description: "Targeted single-issue write".into(),
                    questions: vec![],
                },
            ),
        )
        .await
        .expect("IssueState::change must never block on SessionEngine write_lock")
        .unwrap();
        assert_eq!(drafted.title, "Drafted while session write_lock held");

        let edited = v_core::task::timeout(
            Duration::from_secs(2),
            board.edit(
                &sibling.id,
                &IssueUpdate {
                    priority: Some(Priority::High),
                    ..Default::default()
                },
            ),
        )
        .await
        .expect("Board::edit must never block on SessionEngine write_lock")
        .unwrap();
        assert_eq!(edited.priority, Priority::High);

        // 3. Concurrent changes on two different issues succeed cleanly while runtime.write_lock() is held.
        let (r1, r2) = tokio::join!(
            board.state().change(
                &child.id,
                IssueChange::Drafted {
                    title: "Child updated".into(),
                    description: String::new(),
                    questions: vec![],
                },
            ),
            board.state().change(
                &sibling.id,
                IssueChange::Drafted {
                    title: "Sibling updated".into(),
                    description: String::new(),
                    questions: vec![],
                },
            ),
        );
        assert_eq!(r1.unwrap().title, "Child updated");
        assert_eq!(r2.unwrap().title, "Sibling updated");

        drop(_held_session_lock);
        board.close().await;
        let _ = ctx.shutdown(Duration::from_secs(1)).await;
    }
}
