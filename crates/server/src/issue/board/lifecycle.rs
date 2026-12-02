use std::collections::{HashMap, HashSet};
use std::path::Path;
use std::sync::{Arc, Weak};
use std::time::{Duration, Instant};

use tokio::sync::{Mutex as AsyncMutex, broadcast};
use vibevalley_core::IssueEvent;
use vibevalley_kit::sync::{KeyLock, Mutex, RwLock};
use vibevalley_protocol::SliceBundle;

use super::super::execution_port::{IssueAfterRoundHook, IssueExecutionPort, NoopIssueExecutionPort};
use super::super::store::{BoardConfig, BoardError, IssueState, Result};
use super::super::types::board_io;
use super::{Board, IssueThreadPort, TriageStore};
use crate::context::{AsyncRequestKeys, Context};
use crate::repo::Repo;
use crate::storage::Storage;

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

    /// Opens a pure work-item [`Board`] backed by an arbitrary [`IssueExecutionPort`]
    /// without requiring a [`crate::runtime::Runtime`] or `SessionEngine`.
    pub async fn open_with_port(
        ctx: Arc<Context>,
        config: BoardConfig,
        execution: Arc<dyn IssueExecutionPort>,
        repos: Option<Arc<Repo>>,
        storage: Option<Arc<Storage>>,
    ) -> Result<Arc<Board>> {
        let state = Arc::new(IssueState::new(ctx.clone()));
        Self::open_inner(ctx, state, config, execution, None, repos, storage).await
    }

    /// Opens a pure work-item [`Board`] using [`NoopIssueExecutionPort`] (zero `Runtime`
    /// or `SessionEngine` dependency).
    pub async fn open_work_item_board(ctx: Arc<Context>, config: BoardConfig, repos: Option<Arc<Repo>>, storage: Option<Arc<Storage>>) -> Result<Arc<Board>> {
        Self::open_with_port(ctx, config, Arc::new(NoopIssueExecutionPort), repos, storage).await
    }

    pub(super) async fn open_inner(
        ctx: Arc<Context>,
        state: Arc<IssueState>,
        config: BoardConfig,
        execution: Arc<dyn IssueExecutionPort>,
        runtime: Option<Arc<crate::runtime::Runtime>>,
        repos: Option<Arc<Repo>>,
        storage: Option<Arc<Storage>>,
    ) -> Result<Arc<Board>> {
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
            config,
            execution,
            runtime,
            repos,
            storage,
            thread_port: RwLock::new(None),
            after_round_hooks: RwLock::new(Vec::new()),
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
        board.hydrate_migrated_body_notes_async().await?;
        Ok(board)
    }

    /// Lets the board go: active sessions stop via the execution port and the lock is released.
    pub async fn close_async(&self) {
        self.execution.close().await;
        self.lock.lock().take();
    }

    pub fn ctx(&self) -> &Arc<Context> {
        &self.ctx
    }

    pub fn config(&self) -> &BoardConfig {
        &self.config
    }

    pub fn state(&self) -> &Arc<IssueState> {
        &self.state
    }

    pub fn execution(&self) -> &Arc<dyn IssueExecutionPort> {
        &self.execution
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

    /// Registers an L4 orchestration hook invoked after each settled worker round
    /// (e.g. readonly auto-reviewer dispatch).
    pub fn register_after_round_hook(&self, hook: Arc<dyn IssueAfterRoundHook>) {
        self.after_round_hooks.write().push(hook);
    }

    /// Subscribes to typed [`IssueEvent`]s emitted when issues are assigned or move status.
    pub fn subscribe_events(&self) -> broadcast::Receiver<IssueEvent> {
        self.events.subscribe()
    }

    pub(in crate::issue) fn emit_event(&self, event: IssueEvent) {
        let _ = self.events.send(event);
    }

    /// After every round: send what waits, retry replies, and run L4 after-round hooks.
    pub(super) async fn after_round(&self, board: Arc<Board>) {
        self.refresh_queue_unlocked_async().await;
        self.retry_replies_unlocked_async().await;
        let hooks = self.after_round_hooks.read().clone();
        for hook in hooks {
            hook.after_round(board.clone()).await;
        }
    }
}
