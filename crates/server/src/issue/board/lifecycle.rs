use std::collections::{HashMap, HashSet};
use std::path::Path;
use std::sync::{Arc, Weak};
use std::time::{Duration, Instant};

use tokio::sync::{Mutex as AsyncMutex, broadcast};
use vibevalley_core::IssueEvent;
use vibevalley_kit::sync::{KeyLock, Mutex};
use vibevalley_oar::Registry;
use vibevalley_protocol::{Issue, Outcome, SliceBundle};

use super::super::store::{BoardConfig, BoardError, IssueChange, IssueState, Opened, Result};
use super::super::types::{board_io, read_round};
use super::{Board, IssueThreadPort, TriageStore};
use crate::context::{AsyncRequestKeys, Context};
use crate::repo::Repo;
use crate::runtime::{DraftEnd, RoundEnd, Rounds, RunMode, Runtime, SessionEngine, combine_report_and_failure};
use crate::storage::Storage;

/// Bridges session round completions back onto [`Board`].
struct Heard(Weak<Board>);

impl Rounds for Heard {
    fn lookup_issue<'a>(&'a self, issue_id: &'a str) -> vibevalley_agent::durable::BoxFuture<'a, Option<Issue>> {
        let weak = self.0.clone();
        Box::pin(async move {
            let board = weak.upgrade()?;
            board.issue_async(issue_id).await.ok().flatten()
        })
    }

    fn round_ended(&self, end: RoundEnd) -> vibevalley_agent::durable::BoxFuture<'_, ()> {
        let weak = self.0.clone();
        Box::pin(async move {
            if let Some(board) = weak.upgrade() {
                board.finish_round_ended_async(end).await;
            }
        })
    }

    fn after(&self) -> vibevalley_agent::durable::BoxFuture<'_, ()> {
        let weak = self.0.clone();
        Box::pin(async move {
            if let Some(board) = weak.upgrade() {
                board.after_round_async().await;
            }
        })
    }
}

impl Board {
    /// The board as stored, without taking it: for reading while another
    /// process holds it. Working sessions show as they were last stored.
    pub async fn snapshot_async(path: &Path) -> Result<SliceBundle> {
        IssueState::snapshot_async(path).await
    }

    /// Returns issue ids that currently hold a persisted human pause so boot
    /// session recovery skips auto-resuming them.
    pub async fn paused_issue_ids_async(ctx: &Context) -> Result<HashSet<String>> {
        let issues = ctx.service.issue.all().await?;
        Ok(issues.into_iter().filter(|i| i.mandate.is_paused()).map(|i| i.id).collect())
    }

    /// Takes the board lock and wires issue workflow coordination onto an already-opened
    /// [`Runtime`]. Settles published deliveries, cancels lost issues, and dismisses
    /// cut-short drafts from `opened`. Call `refresh_queue_async` afterwards to send what waits.
    pub async fn open_async(ctx: Arc<Context>, runtime: Arc<Runtime>, opened: Opened, repos: Option<Arc<Repo>>) -> Result<Arc<Board>> {
        Self::with_storage(ctx, runtime, opened, repos, None).await
    }

    /// Takes the board lock with optional content-addressed [`Storage`] for resolving
    /// issue attachments and formatting their local CAS paths in agent prompts.
    pub async fn with_storage(
        ctx: Arc<Context>,
        runtime: Arc<Runtime>,
        opened: Opened,
        repos: Option<Arc<Repo>>,
        storage: Option<Arc<Storage>>,
    ) -> Result<Arc<Board>> {
        let config = runtime.config();
        tokio::fs::create_dir_all(config.data_dir.join("reports")).await.map_err(board_io)?;
        tokio::fs::create_dir_all(&config.records_dir).await.map_err(board_io)?;
        let lock_path = config.data_dir.join("board.lock");
        let file = tokio::fs::File::create(&lock_path).await.map_err(board_io)?.into_std().await;
        // A child process forked while the last holder had it open may hold
        // it a moment longer.
        let deadline = Instant::now() + Duration::from_secs(2);
        while file.try_lock().is_err() {
            if Instant::now() > deadline {
                return Err(BoardError::Busy(lock_path));
            }
            vibevalley_kit::task::sleep(Duration::from_millis(50)).await;
        }
        let state = Arc::new(IssueState::new(ctx.clone()));
        let triage_path = config.data_dir.join("triage.json");
        let triage_store: TriageStore = match tokio::fs::read_to_string(&triage_path).await {
            Ok(raw) => serde_json::from_str(&raw).unwrap_or_else(|err| {
                tracing::error!(path = %triage_path.display(), error = %err, "issue.board failed to decode triage.json");
                TriageStore::default()
            }),
            Err(_) => TriageStore::default(),
        };
        let clock = ctx.clock.clone();
        let board = Arc::new(Board {
            ctx,
            state,
            runtime,
            repos,
            storage,
            thread_port: vibevalley_kit::sync::RwLock::new(None),
            create_keys: AsyncRequestKeys::new(clock.clone()),
            status_keys: AsyncRequestKeys::new(clock),
            work: AsyncMutex::new(()),
            triage_path,
            triage: AsyncMutex::new(triage_store),
            issue_locks: KeyLock::new(),
            in_flight: Mutex::new(HashMap::new()),
            events: broadcast::channel(256).0,
            lock: Mutex::new(Some(tokio::fs::File::from_std(file))),
        });
        board.runtime.session_engine().on_rounds(Box::new(Heard(Arc::downgrade(&board))));
        // A draft cut short leaves its issue as it was.
        for draft in opened.drafts {
            board.runtime.session_engine().dismiss_async(&draft).await?;
        }
        board.hydrate_migrated_body_notes_async().await?;
        Ok(board)
    }

    /// Standalone convenience constructor opening a [`Runtime`] backed by `registry`.
    pub async fn open_standalone_async(ctx: Arc<Context>, registry: Arc<Registry>, config: BoardConfig) -> Result<Arc<Board>> {
        let paused = Self::paused_issue_ids_async(&ctx).await?;
        let drivers = Arc::new(crate::runtime::RuntimeDriver {
            registry,
            model: config.model.clone(),
        });
        let (runtime, opened) = crate::runtime::open_runtime_with_paused_async(ctx.clone(), None, drivers, config, &paused).await?;
        Board::open_async(ctx, runtime, opened, None).await
    }

    /// Lets the board go: active sessions stop and the lock is released.
    pub async fn close_async(&self) {
        self.runtime.close_async().await;
        self.lock.lock().take();
    }

    pub fn ctx(&self) -> &Arc<Context> {
        &self.ctx
    }

    pub fn config(&self) -> &BoardConfig {
        self.runtime.config()
    }

    pub fn state(&self) -> &Arc<IssueState> {
        &self.state
    }

    pub fn runtime(&self) -> &Arc<Runtime> {
        &self.runtime
    }

    pub fn session_engine(&self) -> &SessionEngine {
        self.runtime.session_engine()
    }

    pub fn repos(&self) -> Option<&Arc<Repo>> {
        self.repos.as_ref()
    }

    pub fn storage(&self) -> Option<&Arc<Storage>> {
        self.storage.as_ref()
    }

    pub fn seq(&self) -> i64 {
        self.state.seq()
    }

    /// Wires the live channel bridge for pre-hire issue thread operations.
    pub fn set_thread_port(&self, port: Weak<dyn IssueThreadPort>) {
        *self.thread_port.write() = Some(port);
    }

    /// Subscribes to typed [`IssueEvent`]s emitted when issues are assigned or move status.
    pub fn subscribe_events(&self) -> broadcast::Receiver<IssueEvent> {
        self.events.subscribe()
    }

    pub(in crate::issue) fn emit_event(&self, event: IssueEvent) {
        let _ = self.events.send(event);
    }

    /// Settles an issue-bound session round reported by [`SessionEngine`].
    async fn finish_round_ended_async(&self, end: RoundEnd) {
        let Some(issue) = self.issue_async(&end.issue_id).await.ok().flatten() else {
            return;
        };
        if end.refining {
            self.finish_draft_async(DraftEnd {
                spent: end.spent,
                session: end.session,
                issue,
                reason: end.reason,
                said: end.said,
                asked: end.asked,
            })
            .await;
            return;
        }
        let failed = matches!(end.reason, vibevalley_oar::StopReason::Error | vibevalley_oar::StopReason::MaxTurns);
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
                    vibevalley_oar::StopReason::MaxTurns => "达到最大轮次",
                    _ => "会话连接异常断开",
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
        let sessions = self.session_engine();
        let mode = sessions.helper_mode_async(&end.session, Some(&issue)).await;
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
        sessions.finish_run_record_async(&end.session.id, end.run_id.as_deref(), outcome).await;
        if let Err(error) = sessions
            .settle_report_async(
                &end.session,
                outcome,
                round.summary,
                end.spent,
                round.answer,
                end.run_id,
                end.failure_fix,
                tx_hook,
            )
            .await
        {
            eprintln!("vibevalley: settling {}: {error}", end.session.id);
            return;
        }
        if let Some(r) = end.report.as_ref() {
            sessions.enqueue_remember_notes_async(&end.session, r).await;
        }
    }

    /// After every round: send what waits, retry replies, and dispatch auto-reviews.
    async fn after_round_async(&self) {
        self.refresh_queue_unlocked_async().await;
        self.retry_replies_unlocked_async().await;
        self.dispatch_auto_reviews_async().await;
    }
}
