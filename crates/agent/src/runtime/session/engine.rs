//! The board's sessions at work: hiring a helper on an issue, each round it
//! works, the words it is sent, its agent's events turned into live state and
//! persistent checkpoints, stopping it and letting it go.

use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use tokio::sync::{Mutex as AsyncMutex, broadcast, mpsc};
use tracing::Instrument as _;
use tracing::instrument::WithSubscriber as _;
use v_agent::durable::BoxFuture;
use v_core::broadcast::Broadcaster;
use v_core::core::OptionStrExt as _;
use v_core::sync::{CancellationToken, KeyLock, Mutex};
use v_oar::{ContentBlock, EventKind, McpServer, PermissionDecision, PermissionMode, SessionOptions, StopReason};
use vibevalley_core::error::{LookIn, missing};
use vibevalley_core::i18n::t;
use vibevalley_core::{LiveSessionSnapshot, SliceMask, overlay_sessions};
use vibevalley_protocol::{
    ApiError, Deliverable, Doing, ExecutionPolicy, Issue, IssueAnswer, IssueReportMemoryScope, LastRun, Millis, Outcome, Phase, PhaseDone, PhaseFailed,
    PhaseResting, PhaseWorking, Question, Run, RunTrigger, Session, SessionAction, SessionClose, SessionPermissionMode, SessionPermissionRequest,
    SessionSubagents, Spent,
};

use super::door::DoorRegistry;
use super::driver::{Drive, HelperPlace, Persona, RunMode, SessionDriver};
use super::gen_table::SessionGenerationTable;
use super::journal::Trajectory;
use super::report::{Report, ReportStatus};
use crate::runtime::{AtomicTxHook, FinishTurnCommit, Result, RuntimeConfig, RuntimeError, RuntimeHost, Step};
use crate::store_types::SessionExtra;

pub use vibevalley_core::{OUTBOX_SESSION_REPORTED, OutboxSessionReported};

/// Lifecycle notification for in-domain chat thread seating & dismissal.
#[derive(Debug, Clone)]
pub enum SessionLifecycleEvent {
    Changed(Box<Session>),
    Left {
        at: Millis,
        id: String,
        closed: Option<SessionClose>,
        merged_commits: Option<i64>,
    },
}

/// Out-of-band workspace permission lifecycle events for external push connectors.
#[derive(Debug, Clone)]
pub enum PermissionEvent {
    Requested {
        session_id: String,
        session_name: String,
        channel_id: Option<String>,
        request: SessionPermissionRequest,
        at: Millis,
    },
    Resolved {
        session_id: String,
        request_id: String,
    },
    ClearedSession {
        session_id: String,
    },
}

pub(super) fn ended_phase(outcome: Outcome) -> Phase {
    match outcome {
        Outcome::Completed => Phase::Done(PhaseDone {}),
        Outcome::Failed => Phase::Failed(PhaseFailed {}),
        Outcome::Interrupted => Phase::Resting(PhaseResting {}),
    }
}

/// Active vendor run snapshot returned to callers grading completed work.
pub struct ActiveRunSnapshot {
    pub session: Session,
    pub run: Run,
    pub report: Option<Report>,
}

/// A drafting round that ended: what the drafter said, for the issue
/// module to read the draft from.
pub struct DraftEnd {
    pub spent: Option<Spent>,
    pub session: Session,
    pub issue: Issue,
    pub reason: StopReason,
    pub said: String,
    pub asked: Vec<Question>,
}

/// An issue-bound round that ended: handed back to the issue domain so
/// `runtime/` never reads or mutates issue tables directly.
pub struct RoundEnd {
    pub session: Session,
    pub issue_id: String,
    pub refining: bool,
    pub reason: StopReason,
    pub spent: Option<Spent>,
    pub said: String,
    pub graded_output: Option<String>,
    pub asked: Vec<Question>,
    pub failure: Option<String>,
    pub failure_fix: Option<vibevalley_protocol::Missing>,
    pub report: Option<Report>,
    pub run_id: Option<String>,
}

/// What the issue domain provides when rounds start/recover/end.
pub trait Rounds: Send + Sync {
    /// Looks up the derived issue for `issue_id` when recovering or dismissing a session.
    fn lookup_issue<'a>(&'a self, issue_id: &'a str) -> BoxFuture<'a, Option<Issue>>;
    /// Settles an issue-bound session round (drafting or work) in the issue domain.
    fn round_ended(&self, end: RoundEnd) -> BoxFuture<'_, ()>;
    /// After every round: what waits may go now.
    fn after(&self) -> BoxFuture<'_, ()>;
}

/// Factory building an atomic DB hook once a newly allocated session id is known.
pub type AtomicTxHookFactory = Box<dyn FnOnce(&str) -> Box<dyn AtomicTxHook> + Send>;

/// A new session on an issue: who, optional working dir, and its first prompt.
pub struct Hire<'a> {
    pub issue: &'a Issue,
    pub drive: Drive,
    /// Optional local working directory; `None` starts a directoryless session.
    pub cwd: Option<PathBuf>,
    pub name: String,
    pub brief: String,
    pub drafting: bool,
    pub prompt: String,
    pub trigger: RunTrigger,
    /// Optional factory building an atomic DB hook once the new session id is allocated.
    pub on_start: Option<AtomicTxHookFactory>,
}

pub(super) fn text(s: &str) -> Vec<ContentBlock> {
    vec![ContentBlock::Text(s.to_string())]
}

/// Per-session runtime state consolidated into a single slot table so lifecycle
/// insertion and dismissal cannot drift across separate locks.
#[derive(Default)]
pub(super) struct SessionRuntimeSlot {
    pub extra: SessionExtra,
    pub workspace: Option<super::workspace::WorkspaceState>,
    pub issue_id: Option<String>,
    pub helper_mode: Option<RunMode>,
    pub cwd: Option<String>,
}

/// Execution policy mode distinguishing primary mutable issue turns from isolated readonly helpers.
enum TurnMode {
    Standard,
    ReadOnly(RunMode),
}

#[derive(Clone)]
pub struct SessionEngine(pub(super) Arc<Inner>);

pub(super) struct Inner {
    pub host: Arc<dyn RuntimeHost>,
    pub durable: Arc<v_agent::durable::Store>,
    pub write_lock: Arc<AsyncMutex<()>>,
    pub(super) extra_lock: AsyncMutex<()>,
    pub drivers: Arc<dyn SessionDriver>,
    pub config: Arc<RuntimeConfig>,
    pub trajectory: Option<Arc<Trajectory>>,
    events: Broadcaster<SessionLifecycleEvent>,
    doing_events: Broadcaster<(String, Millis, Doing)>,
    permission_events: Broadcaster<PermissionEvent>,
    pub(super) live: SessionGenerationTable<Arc<dyn v_oar::Session>>,
    pub(super) slots: Mutex<HashMap<String, SessionRuntimeSlot>>,
    door: DoorRegistry,
    rounds: OnceLock<Box<dyn Rounds>>,
    pub(super) recovering: Mutex<Vec<String>>,
    pub(super) listeners: Mutex<Vec<super::news::Listener>>,
    /// Held while a direct talk finds or hires its session.
    pub talking: KeyLock<(String, String)>,
}

/// Inputs for settling a finished session round via [`SessionEngine::settle_report`].
pub struct ReportSettlement {
    pub outcome: Outcome,
    pub summary: String,
    pub spent: Option<Spent>,
    pub answer: Option<IssueAnswer>,
    pub run_id: Option<String>,
    pub fix: Option<vibevalley_protocol::Missing>,
    pub tx_hook: Option<Box<dyn AtomicTxHook>>,
}

impl ReportSettlement {
    pub fn new(outcome: Outcome, summary: String, spent: Option<Spent>) -> Self {
        Self {
            outcome,
            summary,
            spent,
            answer: None,
            run_id: None,
            fix: None,
            tx_hook: None,
        }
    }
}

impl SessionEngine {
    pub async fn new(
        host: Arc<dyn RuntimeHost>,
        write_lock: Arc<AsyncMutex<()>>,
        drivers: Arc<dyn SessionDriver>,
        config: Arc<RuntimeConfig>,
        trajectory: Option<Arc<Trajectory>>,
    ) -> Result<SessionEngine> {
        let durable = host.durable_store().await.map_err(RuntimeError::Store)?;
        let (extras, configs, mode_tags, (issue_ids, _)) = tokio::try_join!(
            host.session_extras(),
            host.session_configs(),
            host.session_helper_modes(),
            host.session_issue_bootstrap(),
        )
        .map_err(RuntimeError::Store)?;
        let mut slots: HashMap<String, SessionRuntimeSlot> = HashMap::new();
        for (id, extra) in extras {
            slots.entry(id).or_default().extra = extra;
        }
        for (id, cfg) in configs {
            slots.entry(id).or_default().workspace = Some(super::workspace::WorkspaceState {
                meta: cfg.into(),
                ..Default::default()
            });
        }
        for (id, tag) in mode_tags {
            if let Some(mode) = RunMode::from_doc_tag(&tag) {
                slots.entry(id).or_default().helper_mode = Some(mode);
            }
        }
        for (id, issue_id) in issue_ids {
            slots.entry(id).or_default().issue_id = Some(issue_id);
        }
        Ok(SessionEngine(Arc::new(Inner {
            host,
            durable,
            write_lock,
            extra_lock: AsyncMutex::new(()),
            drivers,
            config,
            trajectory,
            events: Broadcaster::new(256usize),
            doing_events: Broadcaster::new(512usize),
            permission_events: Broadcaster::new(128usize),
            live: SessionGenerationTable::new(),
            slots: Mutex::new(slots),
            door: DoorRegistry::default(),
            rounds: OnceLock::new(),
            listeners: Mutex::new(Vec::new()),
            recovering: Default::default(),
            talking: KeyLock::new(),
        })))
    }

    pub fn host(&self) -> &Arc<dyn RuntimeHost> {
        &self.0.host
    }

    pub fn write_lock(&self) -> &Arc<AsyncMutex<()>> {
        &self.0.write_lock
    }

    pub fn driver(&self) -> &Arc<dyn SessionDriver> {
        &self.0.drivers
    }

    pub fn config(&self) -> &Arc<RuntimeConfig> {
        &self.0.config
    }

    /// Resolves a repository hint to a remote URL when available, otherwise keeps the hint verbatim.
    pub(super) async fn resolve_remote_repo_ref(&self, repo_ref: &str) -> String {
        if let Some(repo) = &self.0.config.repo
            && let Some(url) = repo.origin_url(repo_ref).await
        {
            return url;
        }
        repo_ref.to_string()
    }

    async fn house_rules(&self) -> String {
        if let Some(repo) = &self.0.config.repo {
            return repo.house_rules().await;
        }
        if let Some(repos_dir) = &self.0.config.repos_dir
            && let Some(work_root) = repos_dir.parent()
        {
            return tokio::fs::read_to_string(work_root.join("AGENTS.md"))
                .await
                .map(|s| s.trim().to_string())
                .unwrap_or_default();
        }
        String::new()
    }

    pub fn trajectory(&self) -> Option<&Arc<Trajectory>> {
        self.0.trajectory.as_ref()
    }

    /// Subscribes to in-domain session lifecycle events (`Changed`, `Left`).
    pub fn subscribe_events(&self) -> broadcast::Receiver<SessionLifecycleEvent> {
        self.0.events.subscribe()
    }

    /// Subscribes to in-domain working tool/action updates `(session_id, at, doing)`.
    pub fn subscribe_doing(&self) -> broadcast::Receiver<(String, Millis, Doing)> {
        self.0.doing_events.subscribe()
    }

    /// Subscribes to workspace permission request/resolution events.
    pub fn subscribe_permissions(&self) -> broadcast::Receiver<PermissionEvent> {
        self.0.permission_events.subscribe()
    }

    pub(super) fn emit_lifecycle(&self, event: SessionLifecycleEvent) {
        self.0.events.send(event);
    }

    pub(super) fn emit_permission(&self, event: PermissionEvent) {
        self.0.permission_events.send(event);
    }

    /// Who hears rounds end; set once.
    pub fn on_rounds(&self, rounds: Box<dyn Rounds>) {
        let _ = self.0.rounds.set(rounds);
    }

    /// Keeps a tool's images as attachments and records them on its result.
    async fn keep_tool_images(&self, session_id: &str, from: Vec<String>, call: String, images: Vec<v_oar::ImageData>) {
        use base64::Engine as _;
        let mut kept = Vec::new();
        for (i, image) in images.into_iter().enumerate() {
            let Ok(bytes) = base64::engine::general_purpose::STANDARD.decode(image.data.as_bytes()) else {
                continue;
            };
            let ext = image.media_type.rsplit('/').next().unwrap_or("png");
            match self.0.host.keep_tool_image(bytes, format!("{call}-{i}.{ext}"), image.media_type).await {
                Some(Ok(att_id)) => kept.push(att_id),
                Some(Err(e)) => tracing::warn!(session_id, error = %e, "could not keep a tool's image"),
                None => return,
            }
        }
        if !kept.is_empty() {
            self.record(session_id, Step::ToolImages { call, from, attachments: kept }).await;
        }
    }

    /// The agents this process drives stop; their rounds are recorded as
    /// interrupted when the board opens next.
    pub fn close(&self) {
        for agent in self.0.live.drain_all() {
            agent.signal_dispose();
        }
    }

    pub async fn session(&self, id: &str) -> Option<Session> {
        let stored = self.0.host.session_get(id).await.ok().flatten()?;
        match self.0.host.live_session_overlay(id) {
            Some(overlay) => {
                let overlays = std::collections::BTreeMap::from([(stored.id.clone(), overlay)]);
                overlay_sessions(&[stored], &overlays).into_iter().next()
            }
            None => Some(stored),
        }
    }

    pub(crate) async fn session_with_telemetry(&self, id: &str) -> Option<Session> {
        let mut stored = self.0.host.session_get(id).await.ok().flatten()?;
        if let Ok(Some(tel)) = self.0.host.session_telemetry_for_session(id).await {
            stored.telemetry = Some(tel);
        }
        match self.0.host.live_session_overlay(id) {
            Some(overlay) => {
                let overlays = std::collections::BTreeMap::from([(stored.id.clone(), overlay)]);
                overlay_sessions(&[stored], &overlays).into_iter().next()
            }
            None => Some(stored),
        }
    }

    pub(super) async fn session_cwd(&self, id: &str) -> String {
        if let Some(cwd) = self.0.slots.lock().get(id).and_then(|s| s.cwd.clone()) {
            return cwd;
        }
        let cwd = self.session(id).await.and_then(|s| s.cwd).unwrap_or_default();
        if self.is_live(id) {
            self.0.slots.lock().entry(id.to_owned()).or_default().cwd = Some(cwd.clone());
        }
        cwd
    }

    pub async fn get(&self, id: &str) -> Option<Session> {
        self.session(id).await
    }

    pub async fn past_session(&self, id: &str) -> Option<Session> {
        self.0.host.session_past(id).await.ok().flatten()
    }

    pub async fn sessions(&self) -> Result<Vec<Session>> {
        let stored = self.0.host.session_all().await.map_err(RuntimeError::Store)?;
        let overlays = self.0.host.live_core_session_overlays();
        Ok(overlay_sessions(&stored, &overlays))
    }

    pub(crate) async fn sessions_with_telemetry(&self) -> Result<Vec<Session>> {
        let (mut stored, mut telemetry_map) =
            tokio::try_join!(self.0.host.session_all(), self.0.host.session_telemetry_by_session(),).map_err(RuntimeError::Store)?;
        for s in &mut stored {
            if let Some(tel) = telemetry_map.remove(&s.id) {
                s.telemetry = Some(tel);
            }
        }
        let overlays = self.0.host.live_core_session_overlays();
        Ok(overlay_sessions(&stored, &overlays))
    }

    pub async fn list(&self) -> Vec<Session> {
        self.sessions().await.unwrap_or_default()
    }

    /// Whether this process drives the session now.
    pub fn is_live(&self, session: &str) -> bool {
        self.0.live.contains(session)
    }

    pub(super) fn live_agent(&self, session: &str) -> Option<Arc<dyn v_oar::Session>> {
        self.0.live.get(session)
    }

    /// The record file of a session's agent events.
    pub fn record_path(&self, session: &str) -> PathBuf {
        self.0.config.records_dir.join(format!("{session}.jsonl"))
    }

    pub fn report_path(&self, session: &str) -> PathBuf {
        self.0.config.data_dir.join("reports").join(format!("{session}.json"))
    }

    /// What the helper hands back at the end of its round (`issue_report`),
    /// read when the round ends.
    pub async fn report(&self, session: &str, report: &Report) -> Result<()> {
        let path = self.report_path(session);
        v_core::fs::write_json(&path, report)
            .await
            .map_err(|e| RuntimeError::Other(format!("the report for {session}: {e}")))
    }

    /// Where helpers reach the farm's MCP door (`http://<addr>/mcp`); a helper
    /// started before it is known gets no door.
    pub fn set_mcp_url(&self, url: String) {
        self.0.door.set_url(url);
        let ids = std::mem::take(&mut *self.0.recovering.lock());
        if !ids.is_empty() {
            let me = self.clone();
            let fut = async move {
                for id in ids {
                    if let Err(e) = me.restore_generation(&id).await {
                        tracing::warn!(session_id = %id, error = %e, "failed to restore session generation");
                        me.0.recovering.lock().push(id);
                    }
                }
            };
            self.0.host.spawn("session.recover", Box::pin(fut));
        }
    }

    pub fn mcp_url(&self) -> Option<String> {
        self.0.door.url()
    }

    /// The helper a bearer token names.
    pub fn who(&self, token: &str) -> Option<String> {
        self.0.door.who(token)
    }

    /// Snapshot of a session currently being opened before `go_live` commits it to the DB.
    pub fn opening_session(&self, session: &str) -> Option<Session> {
        self.0.door.opening_session(session)
    }

    pub(super) async fn open_runtime_for_session(
        &self,
        runtime: &dyn v_oar::Runtime,
        session: &Session,
        opts: SessionOptions,
    ) -> Result<Arc<dyn v_oar::Session>> {
        self.0.door.begin_opening(session);
        match runtime.open(opts).await {
            Ok(agent) => Ok(agent),
            Err(e) => {
                self.0.door.finish_opening(&session.id);
                Err(e.into())
            }
        }
    }

    /// Mints (or reuses) the per-session MCP bearer token so remote sessions can
    /// authenticate over the WS MCP reverse tunnel even without a local HTTP MCP URL.
    pub(super) fn mcp_token_for(&self, session: &str) -> String {
        self.0.door.token_for(session)
    }

    /// The helper's door entry, minting its token once.
    pub(super) fn door_for(&self, session: &str) -> Option<McpServer> {
        self.0.door.server_for(session)
    }

    pub(super) fn extra(&self, session: &str) -> SessionExtra {
        self.0.slots.lock().get(session).map(|s| s.extra.clone()).unwrap_or_default()
    }

    pub(super) async fn set_extra(&self, session: &str, change: impl FnOnce(&mut SessionExtra)) -> Result<()> {
        let _guard = self.0.extra_lock.lock().await;
        let extra = {
            let mut slots = self.0.slots.lock();
            let extra = &mut slots.entry(session.to_string()).or_default().extra;
            change(extra);
            extra.clone()
        };
        self.0.host.session_put_extra(session, &extra).await.map_err(RuntimeError::Store)?;
        Ok(())
    }

    /// The branch a session's work forked from.
    pub fn base_branch(&self, session: &str) -> Option<String> {
        self.extra(session).base
    }

    pub(crate) async fn record_interrupted(&self, runs: Vec<(String, String)>) {
        for (session, run) in runs {
            self.record(
                &session,
                Step::RunEnded {
                    run,
                    outcome: Outcome::Interrupted,
                },
            )
            .await;
        }
    }

    /// Resolves the issue ID attached to `session_id` (worker, drafting, or readonly helper).
    pub async fn session_issue_id(&self, session_id: &str) -> Option<String> {
        if let Some(id) = self.0.slots.lock().get(session_id).and_then(|s| s.issue_id.clone()) {
            return Some(id);
        }
        let found = self.0.host.issue_id_for_session(session_id).await.ok().flatten();
        if let Some(ref id) = found {
            self.0.slots.lock().entry(session_id.to_owned()).or_default().issue_id = Some(id.clone());
        }
        found
    }

    /// Resolves the execution mode of `session`, consulting persisted helper-mode metadata before issue fallback.
    pub async fn helper_mode(&self, session: &Session, issue: Option<&Issue>) -> RunMode {
        if let Some(mode) = self.0.slots.lock().get(&session.id).and_then(|s| s.helper_mode) {
            return mode;
        }
        if let Ok(Some(tag)) = self.0.host.session_helper_mode(&session.id).await
            && let Some(mode) = RunMode::from_doc_tag(&tag)
        {
            self.0.slots.lock().entry(session.id.clone()).or_default().helper_mode = Some(mode);
            return mode;
        }
        RunMode::from_session_issue(session, issue)
    }

    /// A new session on an issue, its agent opened and its first prompt sent.
    pub async fn hire(&self, h: Hire<'_>) -> Result<String> {
        self.hire_with_mode(h, TurnMode::Standard).await
    }

    /// Dispatches an isolated readonly helper session (`ReadOnlyReview` or `ReadOnlyCollaborator`)
    /// bound to an issue without mutating primary assignments.
    pub async fn hire_readonly(&self, h: Hire<'_>, mode: RunMode) -> Result<String> {
        self.hire_with_mode(h, TurnMode::ReadOnly(mode)).await
    }

    async fn hire_with_mode(&self, h: Hire<'_>, mode: TurnMode) -> Result<String> {
        if let TurnMode::ReadOnly(m) = mode
            && !matches!(m, RunMode::ReadOnlyReview | RunMode::ReadOnlyCollaborator)
        {
            return Err(RuntimeError::Other(format!("expected readonly helper mode, got {}", m.label_zh())));
        }
        let number = {
            let _write = self.0.write_lock.lock().await;
            self.0.host.next_seq("session", 0).await.map_err(RuntimeError::Store)?
        };
        let id = format!("w{number}");
        let cwd_clean = h.cwd.filter(|p| !p.as_os_str().is_empty());
        let (policy, helper_mode, tx_hook) = match mode {
            TurnMode::Standard => {
                let policy = if h.issue.repo.is_some() || cwd_clean.is_some() {
                    ExecutionPolicy::DirectCwd {
                        repo: h.issue.repo.clone(),
                        permission_mode: SessionPermissionMode::Bypass,
                    }
                } else {
                    ExecutionPolicy::SandboxDir
                };
                (policy, h.drafting.then_some(RunMode::Drafting), h.on_start.map(|f| f(&id)))
            }
            TurnMode::ReadOnly(m) => (
                ExecutionPolicy::DirectCwd {
                    repo: h.issue.repo.clone(),
                    permission_mode: SessionPermissionMode::ReadOnly,
                },
                Some(m),
                None,
            ),
        };
        let mut session = Session::new(
            &id,
            vibevalley_protocol::SessionController::IssueBoard,
            h.name,
            h.drive.runtime_id.clone(),
            policy,
            self.0.host.now(),
        );
        session.profile = (!h.drive.agent.is_empty()).then(|| h.drive.agent.clone());
        session.machine = (!h.drive.is_local).then(|| h.drive.machine_id.clone());
        session.brief = h.brief;
        session.cwd = cwd_clean.map(|p| p.to_string_lossy().into_owned());
        {
            let mut slots = self.0.slots.lock();
            let slot = slots.entry(id.clone()).or_default();
            slot.issue_id = Some(h.issue.id.clone());
            slot.helper_mode = helper_mode;
        }
        let started = self.start_with_hook(h.drive, session, h.issue, h.prompt, false, h.trigger, tx_hook).await;
        if started.is_err() {
            self.0.slots.lock().remove(&id);
        }
        started
    }

    #[allow(clippy::too_many_arguments)]
    async fn start_with_hook(
        &self,
        drive: Drive,
        session: Session,
        issue: &Issue,
        prompt: String,
        resume: bool,
        trigger: RunTrigger,
        tx_hook: Option<Box<dyn AtomicTxHook>>,
    ) -> Result<String> {
        self.start_with_hook_with_heard(drive, session, issue, prompt, resume, trigger, Vec::new(), tx_hook)
            .await
            .map(|(sid, _)| sid)
    }

    #[allow(clippy::too_many_arguments)]
    async fn start_with_hook_with_heard(
        &self,
        drive: Drive,
        mut session: Session,
        issue: &Issue,
        prompt: String,
        resume: bool,
        trigger: RunTrigger,
        heard: Vec<String>,
        tx_hook: Option<Box<dyn AtomicTxHook>>,
    ) -> Result<(String, String)> {
        self.remove_report_file(&session.id).await;
        self.0.slots.lock().entry(session.id.clone()).or_default().issue_id = Some(issue.id.clone());
        let is_remote = !drive.is_local;
        let (agent, prompt) = self.open_for(drive, &session, issue, prompt, resume).await?;
        session.phase = Phase::working(self.0.host.now(), SessionAction::Thinking, "");
        self.go_live(agent.clone(), session.clone(), tx_hook).await?;
        let run = self.begin_run_with_heard(&session.id, trigger, heard).await?;
        let prompt = self.with_recall(&session, prompt).await;
        self.record(
            &session.id,
            Step::Asked {
                text: prompt.clone(),
                attachments: vec![],
                send_key: None,
            },
        )
        .await;
        if let Err(e) = Self::prompt_run(&agent, is_remote, &run, &prompt).await {
            if let Err(dismiss_err) = self.dismiss(&session.id).await {
                tracing::warn!(session_id = %session.id, error = %dismiss_err, "failed to dismiss session after prompt_run error");
            }
            return Err(e.into());
        }
        if let Some(pgid) = agent.process_group_id() {
            self.record_run_pgid(&run, pgid).await;
        }
        Ok((session.id, run))
    }

    async fn remove_report_file(&self, session_id: &str) {
        let path = self.report_path(session_id);
        if let Err(err) = tokio::fs::remove_file(&path).await
            && err.kind() != std::io::ErrorKind::NotFound
        {
            tracing::warn!(session_id, path = %path.display(), error = %err, "failed to remove stale session report file");
        }
    }

    async fn record_run_pgid(&self, run: &str, pgid: u32) {
        if let Err(err) = self.0.host.session_run_set_pgid(run, Some(pgid)).await {
            tracing::warn!(run, pgid, error = %err, "failed to persist session run process group id");
        }
    }

    async fn prompt_run(agent: &Arc<dyn v_oar::Session>, is_remote: bool, run: &str, prompt: &str) -> v_oar::Result<()> {
        if !is_remote && agent.runtime_id() != v_agent::runtime::ID {
            return agent.prompt(text(prompt)).await;
        }
        let key = format!("work:{run}");
        let outcome = agent.control(v_oar::ControlAction::Prompt, prompt, &key, &key).await?;
        if outcome.status != v_oar::ControlStatus::Accepted {
            return Err(v_oar::AgentError::Rejected(format!("{}: {}", outcome.code, outcome.reason)));
        }
        Ok(())
    }

    pub(crate) fn recover_on_connect(&self, ids: Vec<String>) {
        self.0.recovering.lock().extend(ids);
    }

    async fn restore_generation(&self, id: &str) -> Result<()> {
        let session = self.session(id).await.ok_or_else(|| RuntimeError::Other(format!("missing session {id}")))?;
        let issue_id = self
            .session_issue_id(id)
            .await
            .ok_or_else(|| RuntimeError::Other(format!("missing issue for {id}")))?;
        let rounds = self
            .0
            .rounds
            .get()
            .ok_or_else(|| RuntimeError::Other(format!("missing rounds handler for {id}")))?;
        let issue = rounds
            .lookup_issue(&issue_id)
            .await
            .ok_or_else(|| RuntimeError::Other(format!("missing issue for {id}")))?;
        let extra = self.extra(id);
        let run = extra.run.ok_or_else(|| RuntimeError::Other(format!("missing open run for {id}")))?;
        let vendor = extra.agent_session.ok_or_else(|| RuntimeError::Other(format!("missing driver id for {id}")))?;
        let conv = v_agent::harness::worker_conversation(&vendor);
        let req = format!("work:{run}");
        let sub = self
            .0
            .durable
            .read_with((conv.as_str(), req.as_str()), |tx, &(conv, req)| Box::pin(tx.submission_by_request(conv, req)))
            .await?
            .ok_or_else(|| RuntimeError::Other(format!("missing generation for {run}")))?;
        let is_remote = session.machine.is_some();
        let drive = self.0.drivers.drive(session.profile_id(), &issue).await?;
        let (agent, _) = self.open_for(drive, &session, &issue, String::new(), true).await?;
        let mut history = agent.events_with_history();
        let mut turn_attached = false;
        while let Ok(e) = history.try_recv() {
            if matches!(e.kind, EventKind::TurnStarted { .. }) {
                turn_attached = true;
            }
        }
        self.go_live(agent.clone(), session, None).await?;
        if !turn_attached {
            Self::prompt_run(&agent, is_remote, &run, sub.payload["text"].as_str().unwrap_or_default()).await?;
        }
        Ok(())
    }

    async fn open_for(&self, drive: Drive, session: &Session, issue: &Issue, prompt: String, resume: bool) -> Result<(Arc<dyn v_oar::Session>, String)> {
        let cwd = match session.cwd.trimmed_non_empty() {
            Some(dir) => PathBuf::from(dir),
            None if drive.is_local => std::env::temp_dir(),
            None => PathBuf::new(),
        };
        let mode = self.helper_mode(session, Some(issue)).await;
        let place = HelperPlace {
            repo: session.repo_name().unwrap_or("").to_string(),
            cwd: session.cwd.clone().unwrap_or_default(),
            id: session.id.clone(),
            pull_request: issue.deliver == Deliverable::PullRequest || !drive.is_local,
            house: self.house_rules().await,
        };
        let instructions = match mode {
            RunMode::Drafting => self.0.drivers.draft_rules(&place),
            RunMode::ReadOnlyReview => self.0.drivers.review_rules(&place, &issue.id, issue.number),
            RunMode::ReadOnlyCollaborator => self.0.drivers.collaborator_rules(&place, &issue.id, issue.number),
            RunMode::ReadOnlyAnswer | RunMode::Execution => self.0.drivers.rules(&place, issue.deliver),
        };
        let system_prompt = match &drive.persona {
            Some(Persona::Replace(persona)) => Some(persona.clone()),
            _ => None,
        };
        let (instructions, prompt) = match &drive.persona {
            Some(Persona::System(persona)) => (format!("{persona}\n\n{instructions}"), prompt),
            Some(Persona::Prompt(persona)) if !resume => (instructions, format!("{persona}\n\n---\n\n{prompt}")),
            _ => (instructions, prompt),
        };
        let mut mcp_servers: Vec<McpServer> = self.door_for(&session.id).into_iter().collect();
        mcp_servers.extend(drive.mcp_servers.iter().cloned());
        let (append_system_prompt, prompt) = drive.work_instructions(instructions, prompt);
        let env = drive.env.clone();
        let remote_dispatch = if drive.is_local {
            None
        } else {
            let repo_ref = match issue.repo.as_deref() {
                Some(r) => Some(self.resolve_remote_repo_ref(r).await),
                None => None,
            };
            Some(v_oar::RemoteDispatchMeta {
                session_id: Some(session.id.clone()),
                repo_ref,
                branch: None,
                base_ref: None,
                mcp_session_token: Some(self.mcp_token_for(&session.id)),
            })
        };
        let permission_mode = if mode.is_read_only() {
            PermissionMode::Plan
        } else {
            self.0.config.permission
        };
        let mut disallowed_tools = drive.disallowed_tools.clone();
        if mode.is_read_only() && !v_oar::runtime_refused_options(drive.runtime.id()).contains(&v_oar::RefusableOption::DisallowedTools) {
            for tool in [
                "write",
                "edit",
                "bash",
                "Write",
                "Edit",
                "MultiEdit",
                "NotebookEdit",
                "Bash",
                "WriteFile",
                "EditFile",
            ] {
                if !disallowed_tools.iter().any(|t| t == tool) {
                    disallowed_tools.push(tool.to_string());
                }
            }
        }
        let trace_id = Some(v_telemetry::current_trace_id().unwrap_or_else(vibevalley_protocol::new_trace_id));
        let opts = SessionOptions {
            cwd,
            model: drive.model.clone(),
            resume: if resume { self.extra(&session.id).agent_session } else { None },
            permission_mode,
            append_system_prompt,
            env,
            record_to: Some(self.record_path(&session.id)),
            effort: drive.effort.clone(),
            mcp_servers,
            disallowed_tools,
            system_prompt,
            remote_dispatch,
            trace_id,
            ..Default::default()
        };
        let agent = self.open_runtime_for_session(drive.runtime.as_ref(), session, opts).await?;
        Ok((agent, prompt))
    }

    /// `session` on the board, driven by `agent` from now on: its events
    /// pumped into live state and durable checkpoints. Optional `tx_hook` runs
    /// atomically inside the same database commit.
    #[doc(hidden)]
    pub async fn go_live(&self, agent: Arc<dyn v_oar::Session>, session: Session, tx_hook: Option<Box<dyn AtomicTxHook>>) -> Result<()> {
        let events = agent.events_with_history();
        let extra = {
            let mut slots = self.0.slots.lock();
            let entry = &mut slots.entry(session.id.clone()).or_default().extra;
            entry.agent_session = agent.resume_id();
            entry.clone()
        };
        let (generation, replaced) = self.0.live.install(session.id.clone(), agent.clone());
        if let Some(prev) = replaced
            && !Arc::ptr_eq(&prev, &agent)
        {
            prev.dispose().await;
        }
        let id = session.id.clone();
        self.0.door.finish_opening(&id);
        let previous = session
            .subagents
            .as_ref()
            .filter(|s| s.disconnected_at.is_some() && s.root_thread_id == agent.id())
            .cloned();
        let run_id = extra.run.clone();
        let seeded_telemetry = if session.telemetry.is_some() {
            session.telemetry.clone()
        } else {
            self.0.host.session_telemetry_for_session(&id).await.ok().flatten()
        };
        {
            let _write = self.0.write_lock.lock().await;
            let at = self.0.host.now();
            let s = session.clone();
            let e = extra.clone();
            let (helper_mode, helper_issue_id) = {
                let slots = self.0.slots.lock();
                slots.get(&id).map(|s| (s.helper_mode, s.issue_id.clone())).unwrap_or((None, None))
            };
            let helper_tag = helper_mode.and_then(|m| m.as_doc_tag()).map(str::to_owned);
            let link_readonly_helper = matches!(helper_mode, Some(RunMode::ReadOnlyReview | RunMode::ReadOnlyCollaborator))
                .then_some(helper_issue_id)
                .flatten();
            // Update the live overlay before committing so a concurrent `StateFeed` projection
            // can never combine newly committed domain changes with a stale `Idle` phase.
            let prev_live = self.0.host.live_session(&id);
            self.sync_live_snapshot(&session, run_id.as_deref(), seeded_telemetry);
            let write_res = self
                .0
                .host
                .tx_go_live(s, e, helper_tag, link_readonly_helper, at, tx_hook)
                .await
                .map_err(RuntimeError::Store);
            let written_dirty = match write_res {
                Ok(res) => res,
                Err(err) => {
                    match prev_live {
                        Some(snap) => self.0.host.live_set_session(id.clone(), snap),
                        None => {
                            self.0.host.live_remove_session(&id);
                        }
                    }
                    return Err(err);
                }
            };
            self.0.host.mark_dirty(written_dirty);
        }
        self.0.slots.lock().entry(id.clone()).or_default().cwd = Some(session.cwd.clone().unwrap_or_default());
        self.0.door.finish_opening(&id);
        self.emit_lifecycle(SessionLifecycleEvent::Changed(Box::new(session)));
        if let Some(before) = previous {
            let me = self.clone();
            let session_id = id.clone();
            let reconcile = async move {
                let mut after = before.clone();
                let changed = super::subagent::read_back(
                    &mut after,
                    |thread, turn| {
                        let agent = agent.clone();
                        Box::pin(async move { agent.read_subagent(thread, turn).await })
                    },
                    crate::now_ms,
                )
                .await;
                if changed
                    && me.current(&session_id, generation)
                    && let Err(err) = me.reconcile_subagents(&session_id, &before, after).await
                {
                    tracing::warn!(session_id = %session_id, error = %err, "failed to reconcile subagents");
                }
            };
            self.0.host.task().spawn(reconcile.in_current_span().with_current_subscriber());
        }
        let me = self.clone();
        let cancel = self.0.host.task().child_token();
        let pump = async move {
            me.pump(id, generation, events, cancel).await;
        };
        self.0.host.task().spawn(pump.in_current_span().with_current_subscriber());
        Ok(())
    }

    pub(super) fn sync_live_snapshot(&self, session: &Session, run_id: Option<&str>, telemetry: Option<vibevalley_protocol::SessionTelemetry>) {
        self.0.host.live_set_session(
            session.id.clone(),
            LiveSessionSnapshot {
                run_id: run_id.map(str::to_string),
                phase: Some(session.phase.clone()),
                channel: Some(session.channel_id().map(str::to_string)),
                brief: (!session.brief.is_empty()).then(|| session.brief.clone()),
                spent: session.spent.clone(),
                tool_connections: session.tool_connections.clone(),
                subagents: session.subagents.clone(),
                telemetry,
                last_event_at: Some(self.0.host.now()),
            },
        );
    }

    /// `withRecall`: what the agent remembers, set apart before the input.
    pub(super) async fn with_recall(&self, session: &Session, input: String) -> String {
        let Some(profile) = session.profile_id() else { return input };
        let block = self.0.drivers.recall(profile, &session.id, session.repo_name().unwrap_or(""), &input).await;
        if block.is_empty() { input } else { format!("{block}\n\n---\n\n{input}") }
    }

    /// The next round for a session on the board: its agent if this process
    /// still drives it, else reopened (resumed when the runtime can, else
    /// told `again`). `on_live_turn` runs atomically when prompting a live agent;
    /// `on_reopen` runs atomically when reopening a cold session.
    #[allow(clippy::too_many_arguments)]
    pub async fn next_round(
        &self,
        issue: &Issue,
        session: &Session,
        words: String,
        again: impl FnOnce(&str) -> String,
        trigger: RunTrigger,
        heard: Vec<String>,
        on_live_turn: Option<Box<dyn AtomicTxHook>>,
        on_reopen: Option<Box<dyn AtomicTxHook>>,
    ) -> Result<(String, String)> {
        self.run_round(issue, session, words, again, trigger, heard, on_live_turn, on_reopen).await
    }

    /// Runs another turn on an existing readonly collaborator/reviewer session without mutating the bound issue.
    pub async fn next_readonly_round(
        &self,
        issue: &Issue,
        session: &Session,
        words: String,
        again: impl FnOnce(&str) -> String,
        trigger: RunTrigger,
    ) -> Result<String> {
        self.run_round(issue, session, words, again, trigger, Vec::new(), None, None)
            .await
            .map(|(sid, _)| sid)
    }

    #[allow(clippy::too_many_arguments)]
    async fn run_round(
        &self,
        issue: &Issue,
        session: &Session,
        words: String,
        again: impl FnOnce(&str) -> String,
        trigger: RunTrigger,
        heard: Vec<String>,
        on_live_turn: Option<Box<dyn AtomicTxHook>>,
        on_reopen: Option<Box<dyn AtomicTxHook>>,
    ) -> Result<(String, String)> {
        match self.0.live.get(&session.id) {
            Some(agent) => {
                self.remove_report_file(&session.id).await;
                // Working from now, not from when the pump reads the turn's
                // start: the room is counted by it. Apply caller hook atomically
                // so an `Asking` issue never flickers through `InReview`.
                let at = self.0.host.now();
                let phase = Phase::working(at, SessionAction::Thinking, "");
                let mut updated_session = session.clone();
                updated_session.phase = phase.clone();
                let sid = session.id.clone();
                {
                    let _write = self.0.write_lock.lock().await;
                    let s_for_tx = updated_session.clone();
                    // Update the live overlay before committing so a concurrent `StateFeed` projection
                    // can never see cleared questions overlaid with a stale `Idle` phase.
                    let prev_live = self.0.host.live_session(&sid);
                    self.0.host.live_update_session(
                        &sid,
                        Box::new(move |snap| {
                            snap.phase = Some(phase);
                            snap.last_event_at = Some(at);
                        }),
                    );
                    let write_res = self.0.host.tx_live_turn(s_for_tx, at, on_live_turn).await.map_err(RuntimeError::Store);
                    let written_dirty = match write_res {
                        Ok(res) => res,
                        Err(err) => {
                            match prev_live {
                                Some(snap) => self.0.host.live_set_session(sid.clone(), snap),
                                None => {
                                    self.0.host.live_remove_session(&sid);
                                }
                            }
                            return Err(err);
                        }
                    };
                    self.0.host.mark_dirty(written_dirty);
                }
                let run = self.begin_run_with_heard(&session.id, trigger, heard).await?;
                let words = self.with_recall(session, words).await;
                self.record(
                    &session.id,
                    Step::Asked {
                        text: words.clone(),
                        attachments: vec![],
                        send_key: None,
                    },
                )
                .await;
                Self::prompt_run(&agent, session.machine.is_some(), &run, &words).await?;
                if let Some(pgid) = agent.process_group_id() {
                    self.record_run_pgid(&run, pgid).await;
                }
                Ok((session.id.clone(), run))
            }
            None => {
                let drive = self.0.drivers.drive(session.profile_id().filter(|a| !a.is_empty()), issue).await?;
                let resume = drive.runtime.capabilities().resume && self.extra(&session.id).agent_session.is_some();
                let prompt = if resume { words } else { again(&words) };
                self.start_with_hook_with_heard(drive, session.clone(), issue, prompt, resume, trigger, heard, on_reopen)
                    .await
            }
        }
    }

    /// Words into the running turn of a working session this process
    /// drives (queued for after it when the runtime cannot steer); none when
    /// it is not working here.
    pub async fn steer(&self, session: &Session, words: &str) -> Option<Result<()>> {
        if !session.phase.is_working() {
            return None;
        }
        let agent = self.0.live.get(&session.id)?;
        self.record(
            &session.id,
            Step::Asked {
                text: words.to_string(),
                attachments: vec![],
                send_key: None,
            },
        )
        .await;
        Some(match agent.steer(text(words)).await {
            Ok(()) => Ok(()),
            Err(_) => agent.queue(text(words)).await.map_err(RuntimeError::from),
        })
    }

    /// Aborts the running turn of `session`.
    pub async fn abort_turn(&self, session: &str) -> Result<()> {
        let agent = self.0.live.get(session);
        let agent = agent.ok_or_else(|| RuntimeError::Other("nothing is running".into()))?;
        agent.abort().await?;
        Ok(())
    }

    /// Attaches a context reference to an existing session.
    pub async fn attach_binding(&self, input: vibevalley_protocol::SessionBindingInput) -> Result<Session> {
        let mut session = self
            .session(&input.id)
            .await
            .ok_or_else(|| RuntimeError::Api(missing(t("server.helperRef", &[("id", input.id.clone().into())]), LookIn::Session)))?;
        if session.attach_binding(input.binding) {
            self.persist_session_update(&session).await?;
        }
        Ok(self.session(&session.id).await.unwrap_or(session))
    }

    /// Detaches a context reference from an existing session.
    pub async fn detach_binding(&self, input: vibevalley_protocol::SessionBindingInput) -> Result<Session> {
        let mut session = self
            .session(&input.id)
            .await
            .ok_or_else(|| RuntimeError::Api(missing(t("server.helperRef", &[("id", input.id.clone().into())]), LookIn::Session)))?;
        if session.detach_binding(&input.binding) {
            self.persist_session_update(&session).await?;
        }
        Ok(self.session(&session.id).await.unwrap_or(session))
    }

    /// Upserts an orchestrator session row and updates live state.
    pub async fn upsert_orchestrator(&self, session: &Session) -> std::result::Result<(), ApiError> {
        self.persist_session_update(session).await.map_err(super::types::session_error)
    }

    #[doc(hidden)]
    pub async fn persist_session_update(&self, session: &Session) -> Result<()> {
        let _write = self.0.write_lock.lock().await;
        let dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
        let written_dirty = self.0.host.tx_put_session(session.clone(), dirty).await.map_err(RuntimeError::Store)?;
        let phase = session.phase.clone();
        let channel = session.channel_id().map(str::to_string);
        let brief = (!session.brief.is_empty()).then(|| session.brief.clone());
        let at = self.0.host.now();
        self.0.host.live_update_session(
            &session.id,
            Box::new(move |snap| {
                snap.phase = Some(phase);
                snap.channel = Some(channel);
                snap.brief = brief;
                snap.last_event_at = Some(at);
            }),
        );
        if self.is_live(&session.id) {
            self.0.slots.lock().entry(session.id.clone()).or_default().cwd = Some(session.cwd.clone().unwrap_or_default());
        }
        self.0.host.mark_dirty(written_dirty);
        self.emit_lifecycle(SessionLifecycleEvent::Changed(Box::new(session.clone())));
        Ok(())
    }

    /// Stops a session's live agent and drops it, keeping the session (its next launch resumes the conversation).
    pub(super) async fn retire_live_agent(&self, session_id: &str) {
        if let Some(agent) = self.0.live.remove_any(session_id) {
            agent.dispose().await;
        }
    }

    /// Lets a session go: stops its agent, ends any open round, and marks it departed.
    pub async fn dismiss(&self, session_id: &str) -> Result<()> {
        self.dismiss_with_close(session_id, None).await
    }

    /// Lets a session go with an explicit [`SessionClose`] reason for lifecycle events.
    pub async fn dismiss_with_close(&self, session_id: &str, closed: Option<SessionClose>) -> Result<()> {
        if let Some(agent) = self.0.live.remove_any(session_id) {
            if let Err(err) = agent.abort().await {
                tracing::warn!(session_id, error = %err, "failed to abort agent during dismiss");
            }
            agent.dispose().await;
        }
        let session = self.session(session_id).await;
        if session.as_ref().is_some_and(|s| s.phase.is_working()) {
            self.end_run(session_id, Outcome::Interrupted, "", None).await?;
        }
        self.remove_report_file(session_id).await;
        self.0.door.revoke_session(session_id);
        let at = self.0.host.now();
        if let Some(s) = session.clone() {
            {
                let _write = self.0.write_lock.lock().await;
                let dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
                let written_dirty = self.0.host.tx_dismiss_session(s, dirty).await.map_err(RuntimeError::Store)?;
                self.0.host.live_remove_session(session_id);
                self.0.host.mark_dirty(written_dirty);
            }
            self.emit_lifecycle(SessionLifecycleEvent::Left {
                at,
                id: session_id.to_string(),
                closed,
                merged_commits: None,
            });
        } else {
            self.0.host.session_remove_extra(session_id).await.map_err(RuntimeError::Store)?;
        }
        self.0.slots.lock().remove(session_id);
        if let Some(tr) = &self.0.trajectory {
            tr.finish(session_id).await;
        }
        Ok(())
    }

    fn current(&self, session: &str, generation: u64) -> bool {
        self.0.live.is_current(session, generation)
    }

    /// Turns the agent's events into live state and checkpoints until the session
    /// ends or leaves, without pinning an OS thread while idle between events.
    async fn pump(&self, session_id: String, generation: u64, mut events: mpsc::Receiver<v_oar::Event>, cancel: CancellationToken) {
        let span = tracing::debug_span!("session.pump", session_id = %session_id, generation);
        async move {
            let quiet_after = self.0.config.quiet_after;
            let tick = quiet_after.min(Duration::from_secs(5)).max(Duration::from_millis(20));
            let mut last_event = tokio::time::Instant::now();
            let is_user_controller = self
                .session(&session_id)
                .await
                .is_some_and(|s| s.controller == vibevalley_protocol::SessionController::User);
            let mut state = PumpState {
                is_user_controller,
                ..PumpState::default()
            };
            loop {
                let event = tokio::select! {
                    biased;
                    _ = cancel.cancelled() => return,
                    res = v_core::task::timeout(tick, events.recv()) => match res {
                        Ok(Some(event)) => event,
                        Ok(None) => break,
                        Err(_) => {
                            if !self.current(&session_id, generation) {
                                return;
                            }
                            if !state.is_quiet && last_event.elapsed() >= quiet_after {
                                self.set_quiet(&session_id, Some(self.0.host.now())).await;
                                state.is_quiet = true;
                            }
                            continue;
                        }
                    },
                };
                if cancel.is_cancelled() || !self.current(&session_id, generation) {
                    return;
                }
                last_event = tokio::time::Instant::now();
                let ended = self.handle_pump_event(&session_id, generation, event, &mut state).await;
                if ended {
                    break;
                }
            }
            if cancel.is_cancelled() {
                return;
            }
            if self.0.live.remove_if_current(&session_id, generation).is_some() {
                if !state.turn_settled && self.extra(&session_id).run.is_some() && !state.is_user_controller {
                    let fallback_disconnect = t("server.session.disconnect.unexpected", &[]);
                    let disconnect_error = state.failure.trimmed_non_empty().unwrap_or(&fallback_disconnect);
                    self.finish(
                        &session_id,
                        StopReason::Error,
                        None,
                        &state.said,
                        &state.asked,
                        Some(disconnect_error),
                        state.failure_fix,
                    )
                    .await;
                    if let Some(rounds) = self.0.rounds.get() {
                        rounds.after().await;
                    }
                } else {
                    self.on_workspace_pump_exited(&session_id).await;
                }
                if !self.is_live(&session_id)
                    && let Some(slot) = self.0.slots.lock().get_mut(&session_id)
                {
                    slot.cwd = None;
                }
            }
        }
        .instrument(span)
        .await
    }

    async fn handle_pump_event(&self, session_id: &str, generation: u64, event: v_oar::Event, state: &mut PumpState) -> bool {
        if !self.current(session_id, generation) {
            return true;
        }
        if state.is_quiet {
            self.set_quiet(session_id, None).await;
            state.is_quiet = false;
        }
        let root = event.agent_path.is_empty();
        if state.observed_run.is_none() || (root && matches!(event.kind, EventKind::TurnStarted { .. })) {
            state.observed_run = self.extra(session_id).run;
        }
        if let Some(run) = state.observed_run.as_deref()
            && super::subagent::relevant(&event)
            && let Err(error) = self.observe_subagents(session_id, generation, run, &event).await
        {
            tracing::warn!(session_id = %session_id, error = %error, "failed to record subagent progress");
        }
        if let EventKind::ToolImages { id, images } = event.kind {
            self.keep_tool_images(session_id, event.agent_path, id, images).await;
            return false;
        }
        if let EventKind::ToolCallStarted { id: call, name, input } = event.kind {
            let cwd = self.session_cwd(session_id).await;
            let action = super::journal::tool_action(&name, &input);
            let detail = super::journal::tool_detail(&input, &cwd);
            let serialized_input = match &input {
                serde_json::Value::Null => None,
                serde_json::Value::String(s) => Some(s.clone()),
                v => Some(v.to_string()),
            };
            self.record(
                session_id,
                Step::ToolStarted {
                    call,
                    name: name.clone(),
                    action,
                    detail: detail.clone(),
                    input: serialized_input,
                    from: event.agent_path,
                },
            )
            .await;
            if root {
                let label = if detail.is_empty() && action == vibevalley_protocol::ToolAction::Other {
                    name
                } else {
                    detail.chars().take(512).collect()
                };
                self.set_doing(session_id, Doing { action: action.into(), label }).await;
            }
            return false;
        }
        self.record(session_id, Step::Agent(event.clone())).await;
        match event.kind {
            EventKind::SessionStarted { session_id: vendor, model } if root => {
                if let Err(err) = self.set_extra(session_id, |e| e.agent_session = Some(vendor)).await {
                    tracing::warn!(session_id, error = %err, "failed to persist vendor agent_session id");
                }
                self.on_workspace_session_started(session_id, model).await;
            }
            EventKind::TurnStarted { .. } if root => {
                state.said.clear();
                state.asked.clear();
                state.failure = None;
                state.failure_fix = None;
                state.turn_settled = false;
                let phase = Phase::working(self.0.host.now(), SessionAction::Thinking, "");
                if let Err(err) = self.persist_phase_change(session_id, phase, None, None).await {
                    tracing::warn!(session_id, error = %err, "failed to persist Working phase on TurnStarted");
                }
            }
            EventKind::TextDelta { text } if root => state.said.push_str(&text),
            EventKind::Question { text } if root => {
                state.asked.push(Question {
                    question: text,
                    options: vec![],
                });
            }
            EventKind::PermissionRequested {
                request_id,
                tool,
                input,
                summary,
            } => {
                if state.is_user_controller
                    && let Some(session) = self.session(session_id).await
                {
                    self.on_workspace_permission_requested(&session, request_id, tool, input, summary);
                } else if !state.is_user_controller
                    && self.0.config.permission == PermissionMode::Bypass
                    && let Some(agent) = self.0.live.get_if_current(session_id, generation)
                    && let Err(err) = agent.respond_permission(&request_id, PermissionDecision::AllowOnce).await
                {
                    tracing::warn!(session_id, request_id = %request_id, error = %err, "failed to auto-allow permission in bypass mode");
                }
            }
            EventKind::PermissionResolved { request_id, .. } => {
                self.on_workspace_permission_resolved(session_id, &request_id);
            }
            EventKind::PlanProposed { request_id, plan } => {
                if state.is_user_controller
                    && let Some(session) = self.session(session_id).await
                {
                    self.on_workspace_plan_proposed(&session, request_id, plan);
                } else if !state.is_user_controller
                    && self.0.config.permission == PermissionMode::Bypass
                    && let Some(agent) = self.0.live.get_if_current(session_id, generation)
                    && let Err(err) = agent.respond_permission(&request_id, PermissionDecision::AllowOnce).await
                {
                    tracing::warn!(session_id, request_id = %request_id, error = %err, "failed to auto-allow plan in bypass mode");
                }
            }
            EventKind::PermissionModeChanged { mode } if root => {
                self.on_workspace_permission_mode_changed(session_id, mode).await;
            }
            EventKind::CommandsAvailable { commands } if root => self.on_workspace_commands(session_id, commands),
            EventKind::InteractionRequested {
                request_id,
                question,
                options,
                allow_custom,
                header,
                multi_select,
            } => {
                if state.is_user_controller {
                    self.on_workspace_interaction_requested(
                        session_id,
                        vibevalley_protocol::SessionInteractionRequest {
                            request_id,
                            question,
                            options: super::workspace::map_interaction_options(options),
                            allow_custom,
                            header,
                            multi_select,
                        },
                    );
                } else if root {
                    state.asked.push(Question {
                        question,
                        options: options.into_iter().map(|o| o.label).collect(),
                    });
                }
            }
            EventKind::InteractionResolved { request_id, .. } => {
                self.on_workspace_interaction_resolved(session_id, &request_id);
            }
            EventKind::Error { message, code } if root => {
                let (text, fix) = super::journal::localize_oar_error(&message, code);
                state.failure = Some(text);
                state.failure_fix = fix;
                let at = self.0.host.now();
                self.0.host.live_update_session(
                    session_id,
                    Box::new(move |snap| {
                        let tel = snap.telemetry.get_or_insert_with(Default::default);
                        tel.run_errors += 1;
                        snap.last_event_at = Some(at);
                    }),
                );
                self.0.host.mark_dirty(SliceMask::SESSIONS);
            }
            EventKind::TurnFinished { reason, usage } if root => {
                state.observed_run = None;
                state.turn_settled = true;
                let spent = reported_spent(&usage);
                if let Some(tokens) = super::journal::event_tokens_of(&usage) {
                    let spent_clone = spent.clone();
                    let at = self.0.host.now();
                    self.0.host.live_update_session(
                        session_id,
                        Box::new(move |snap| {
                            let tel = snap.telemetry.get_or_insert_with(Default::default);
                            vibevalley_core::merge_session_telemetry_usage(tel, &tokens);
                            if let Some(s) = &spent_clone {
                                snap.spent = Some(s.clone());
                            }
                            snap.last_event_at = Some(at);
                        }),
                    );
                    self.0.host.mark_dirty(SliceMask::SESSIONS);
                }
                let is_user = self
                    .session(session_id)
                    .await
                    .is_some_and(|s| s.controller == vibevalley_protocol::SessionController::User);
                if is_user {
                    self.on_workspace_turn_finished(session_id, &usage);
                }
                self.finish(
                    session_id,
                    reason,
                    spent,
                    &state.said,
                    &state.asked,
                    state.failure.as_deref(),
                    state.failure_fix,
                )
                .await;
                if !is_user && let Some(rounds) = self.0.rounds.get() {
                    rounds.after().await;
                }
            }
            EventKind::SessionEnded => return true,
            _ => {}
        }
        false
    }

    async fn observe_subagents(&self, session_id: &str, generation: u64, run: &str, event: &v_oar::Event) -> Result<()> {
        if !self.current(session_id, generation) {
            return Ok(());
        }
        let Some(root) = self.extra(session_id).agent_session else { return Ok(()) };
        let _write = self.0.write_lock.lock().await;
        let Some(current_session) = self.session(session_id).await else {
            return Ok(());
        };
        let Some(summary) = super::subagent::observe(&current_session, run, &root, event) else {
            return Ok(());
        };
        let current = self
            .0
            .host
            .tx_observe_subagents(&self.0.durable, session_id.to_string(), run.to_string(), root, summary.clone())
            .await
            .map_err(RuntimeError::Store)?;
        if current {
            self.0.host.live_update_session(
                session_id,
                Box::new(move |snap| {
                    snap.subagents = Some(summary);
                }),
            );
            self.0
                .host
                .mark_dirty(SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM);
        }
        Ok(())
    }

    async fn reconcile_subagents(&self, session: &str, before: &SessionSubagents, after: SessionSubagents) -> Result<()> {
        let _write = self.0.write_lock.lock().await;
        let stored = self.0.host.session_run(&before.run).await.map_err(RuntimeError::Store)?;
        if !stored.is_some_and(|r| r.session == session && r.subagents.as_ref() == Some(before)) {
            return Ok(());
        }
        let matches_live = self.session(session).await.is_some_and(|s| s.subagents.as_ref() == Some(before));
        self.0
            .host
            .tx_reconcile_subagents(&self.0.durable, after.clone())
            .await
            .map_err(RuntimeError::Store)?;
        if matches_live {
            self.0.host.live_update_session(
                session,
                Box::new(move |snap| {
                    snap.subagents = Some(after);
                }),
            );
            self.0
                .host
                .mark_dirty(SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM);
        }
        Ok(())
    }

    /// Persists a lifecycle phase transition on `session` and updates `LiveState`.
    pub(super) async fn persist_phase_change(&self, id: &str, phase: Phase, brief: Option<String>, spent: Option<Spent>) -> Result<()> {
        let at = self.0.host.now();
        let updated = {
            let _write = self.0.write_lock.lock().await;
            let has_brief = brief.is_some();
            let has_spent = spent.is_some();
            let dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
            let (updated, written_dirty) = self
                .0
                .host
                .tx_persist_phase_change(id.to_string(), phase, brief, spent, dirty)
                .await
                .map_err(RuntimeError::Store)?;
            if let Some(session) = &updated {
                let phase_clone = session.phase.clone();
                let brief_clone = has_brief.then(|| session.brief.clone());
                let spent_clone = if has_spent { session.spent.clone() } else { None };
                self.0.host.live_update_session(
                    &session.id,
                    Box::new(move |snap| {
                        snap.phase = Some(phase_clone);
                        if let Some(b) = brief_clone {
                            snap.brief = Some(b);
                        }
                        if has_spent {
                            snap.spent = spent_clone;
                        }
                        snap.last_event_at = Some(at);
                    }),
                );
            }
            self.0.host.mark_dirty(written_dirty);
            updated
        };
        if let Some(session) = updated {
            self.emit_lifecycle(SessionLifecycleEvent::Changed(Box::new(session)));
        }
        Ok(())
    }

    async fn working(&self, session_id: &str) -> Option<PhaseWorking> {
        if let Some(phase) = self.0.host.live_session_phase(session_id) {
            return match phase {
                Phase::Working(p) => Some(p),
                _ => None,
            };
        }
        self.session(session_id).await.and_then(|s| match s.phase {
            Phase::Working(p) => Some(p),
            _ => None,
        })
    }

    async fn set_doing(&self, session_id: &str, doing: Doing) {
        let Some(p) = self.working(session_id).await else { return };
        let at = self.0.host.now();
        let phase = Phase::Working(PhaseWorking {
            doing: doing.clone(),
            quiet_since: None,
            ..p
        });
        self.0.host.live_update_session(
            session_id,
            Box::new(move |snap| {
                snap.phase = Some(phase);
                snap.last_event_at = Some(at);
            }),
        );
        self.0.doing_events.send((session_id.to_string(), at, doing));
        self.0.host.mark_dirty(SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM);
    }

    async fn set_quiet(&self, session_id: &str, quiet: Option<Millis>) {
        let Some(p) = self.working(session_id).await else { return };
        if p.quiet_since.is_some() == quiet.is_some() {
            return;
        }
        tracing::debug!(quiet = quiet.is_some(), "session quiet state updated");
        let phase = Phase::Working(PhaseWorking { quiet_since: quiet, ..p });
        self.0.host.live_update_session(
            session_id,
            Box::new(move |snap| {
                snap.phase = Some(phase);
            }),
        );
        self.0.host.mark_dirty(SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM);
    }

    /// Returns the active built-in vendor session/run/report snapshot for grading without
    /// querying issue tables directly.
    pub async fn active_run_snapshot(&self, vendor: &str, run_id: &str) -> Result<Option<ActiveRunSnapshot>> {
        let Some(run) = self.0.host.session_run(run_id).await.map_err(RuntimeError::Store)? else {
            return Ok(None);
        };
        let Some(session) = self.session(&run.session).await else {
            return Ok(None);
        };
        let extra = self.extra(&run.session);
        let drafting = matches!(self.helper_mode(&session, None).await, RunMode::Drafting);
        if drafting
            || run.outcome.is_some()
            || session.runtime != v_agent::runtime::ID
            || extra.run.as_deref() != Some(run_id)
            || extra.agent_session.as_deref() != Some(vendor)
        {
            return Ok(None);
        }
        let report = Report::read(&self.report_path(&run.session)).await;
        Ok(Some(ActiveRunSnapshot { session, run, report }))
    }

    pub async fn finish_run_record(&self, session_id: &str, run_id: Option<&str>, outcome: Outcome) {
        if let Some(id) = run_id {
            if let Some(slot) = self.0.slots.lock().get_mut(session_id)
                && slot.extra.run.as_deref() == Some(id)
            {
                slot.extra.run = None;
            }
            self.record(session_id, Step::RunEnded { run: id.to_owned(), outcome }).await;
        }
    }

    pub async fn enqueue_remember_notes(&self, session: &Session, report: &Report) {
        if report.remember.is_empty() {
            return;
        }
        let Some(agent) = session.profile.clone() else {
            return;
        };
        let repo_name = session.repo_name().unwrap_or_default().to_string();
        let mut enqueued = false;
        for m in &report.remember {
            let repo = match m.scope {
                IssueReportMemoryScope::Repo => (!repo_name.is_empty()).then(|| repo_name.clone()),
                IssueReportMemoryScope::All => None,
            };
            if let Err(e) = self.0.host.outbox_enqueue_session_remember(agent.clone(), m.text.clone(), repo).await {
                tracing::warn!(session_id = %session.id, error = %e, "failed to enqueue report memory note");
            } else {
                enqueued = true;
            }
        }
        if enqueued {
            self.0.host.outbox_wake();
        }
    }

    pub async fn settle_report(&self, session: &Session, settlement: ReportSettlement) -> Result<()> {
        let ReportSettlement {
            outcome,
            summary,
            spent,
            answer,
            run_id,
            fix,
            tx_hook,
        } = settlement;
        let at = self.0.host.now();
        let next_runs = session.runs + 1;
        let next_phase = ended_phase(outcome);
        let session_id = session.id.clone();
        let next_last_run = LastRun {
            needs_reconciliation: false,
            outcome,
            summary: summary.clone(),
            at,
            spent: spent.clone(),
            answer: answer.clone(),
            fix,
        };
        let dirty = SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM;
        let outbox_payload = OutboxSessionReported {
            id: session_id.clone(),
            at,
            outcome,
            summary: summary.clone(),
            spent: spent.clone(),
            run: run_id.clone(),
        };

        let updated = {
            let _write = self.0.write_lock.lock().await;
            let updated = self
                .0
                .host
                .tx_finish_turn(
                    &self.0.durable,
                    FinishTurnCommit {
                        session_id,
                        at,
                        outcome,
                        summary,
                        spent,
                        run_id,
                        next_runs,
                        next_phase,
                        next_last_run,
                        outbox_payload,
                        tx_hook,
                    },
                )
                .await
                .map_err(RuntimeError::Store)?;
            if let Some(updated_session) = &updated {
                let phase = updated_session.phase.clone();
                let spent_clone = updated_session.spent.clone();
                self.0.host.live_update_session(
                    &updated_session.id,
                    Box::new(move |snap| {
                        snap.phase = Some(phase);
                        snap.spent = spent_clone;
                        snap.last_event_at = Some(at);
                    }),
                );
            }
            self.0.host.mark_dirty(dirty);
            if updated.is_some() {
                self.0.host.outbox_wake();
            }
            updated
        };
        if let Some(updated_session) = updated {
            self.emit_lifecycle(SessionLifecycleEvent::Changed(Box::new(updated_session)));
        }
        Ok(())
    }

    /// A round's end: a workspace turn, a talk's answer, or an issue-bound round
    /// delegated to [`Rounds::round_ended`].
    #[allow(clippy::too_many_arguments)]
    async fn finish(
        &self,
        session_id: &str,
        reason: StopReason,
        spent: Option<Spent>,
        said: &str,
        asked: &[Question],
        failure: Option<&str>,
        failure_fix: Option<vibevalley_protocol::Missing>,
    ) {
        let Some(session) = self.session(session_id).await else { return };
        if session.controller == vibevalley_protocol::SessionController::User && !session.is_board_worker() {
            self.finish_workspace(&session, reason, spent, said, failure).await;
            return;
        }
        if session.is_direct_talker() {
            self.finish_talk(&session, reason, said, spent).await;
            return;
        }
        let issue_id = self.session_issue_id(session_id).await;
        if issue_id.is_none() && self.0.rounds.get().is_some() {
            if session.controller == vibevalley_protocol::SessionController::User {
                self.finish_workspace(&session, reason, spent, said, failure).await;
            }
            return;
        }
        let extra = self.extra(session_id);
        let refining = matches!(self.helper_mode(&session, None).await, RunMode::Drafting);
        let graded_output = if refining {
            None
        } else {
            match self.graded_output(&session, &extra).await {
                Ok(output) => output,
                Err(e) => {
                    tracing::warn!(session_id = %session_id, error = %e, "failed to read session outcome");
                    return;
                }
            }
        };
        let report = (!refining).then(|| self.report_path(session_id));
        let report = match report {
            Some(path) => Report::read(&path).await,
            None => None,
        };
        let run_id = extra.run;
        if let (Some(rounds), Some(issue_id)) = (self.0.rounds.get(), issue_id) {
            rounds
                .round_ended(RoundEnd {
                    session,
                    issue_id,
                    refining,
                    reason,
                    spent,
                    said: said.to_string(),
                    graded_output,
                    asked: asked.to_vec(),
                    failure: failure.map(str::to_owned),
                    failure_fix,
                    report,
                    run_id,
                })
                .await;
            return;
        }
        // Fallback when running standalone `SessionEngine` without an attached `issue::Board`.
        let outcome = match (&reason, report.as_ref()) {
            (StopReason::Aborted, _) => Outcome::Interrupted,
            (StopReason::Error | StopReason::MaxTurns, _) => Outcome::Failed,
            (StopReason::Completed, Some(r)) if r.status == ReportStatus::Failed => Outcome::Failed,
            (StopReason::Completed, _) => Outcome::Completed,
        };
        let base_said = graded_output.as_deref().unwrap_or(said);
        let mut summary = report
            .as_ref()
            .map(|r| r.summary.trim().to_string())
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| {
                let read = vibevalley_core::text::summary_of(base_said);
                if !read.is_empty() {
                    read
                } else if outcome == Outcome::Completed {
                    "Done.".into()
                } else {
                    "Did not finish.".into()
                }
            });
        let failed = matches!(reason, StopReason::Error | StopReason::MaxTurns);
        if failed {
            let error_fact = failure.trimmed_non_empty().map(str::to_owned).or_else(|| {
                report.as_ref().map(|_| match reason {
                    StopReason::MaxTurns => t("server.session.disconnect.maxTurns", &[]),
                    _ => t("server.session.disconnect.abnormal", &[]),
                })
            });
            if let Some(error) = error_fact.as_deref() {
                summary = combine_report_and_failure(report.as_ref(), error);
            }
        } else if let Some(error) = failure.trimmed_non_empty()
            && outcome == Outcome::Interrupted
        {
            summary = combine_report_and_failure(report.as_ref(), error);
        }
        self.finish_run_record(session_id, run_id.as_deref(), outcome).await;
        if let Err(error) = self
            .settle_report(
                &session,
                ReportSettlement {
                    run_id,
                    fix: failure_fix,
                    ..ReportSettlement::new(outcome, summary, spent)
                },
            )
            .await
        {
            tracing::warn!(session_id = %session_id, error = %error, "failed to settle session report");
            return;
        }
        if let Some(r) = report.as_ref() {
            self.enqueue_remember_notes(&session, r).await;
        }
    }
}

#[derive(Default)]
struct PumpState {
    is_user_controller: bool,
    is_quiet: bool,
    observed_run: Option<String>,
    said: String,
    asked: Vec<Question>,
    failure: Option<String>,
    failure_fix: Option<vibevalley_protocol::Missing>,
    turn_settled: bool,
}

pub fn combine_report_and_failure(report: Option<&Report>, error: &str) -> String {
    let error = error.trim();
    if let Some(rep_summary) = report.map(|r| r.summary.trim()).filter(|s| !s.is_empty()) {
        if error.is_empty() {
            return vibevalley_core::text::clip(rep_summary, 400);
        }
        let joined = t(
            "server.session.disconnect.withError",
            &[("summary", rep_summary.into()), ("error", error.into())],
        );
        if joined.encode_utf16().count() <= 400 {
            joined
        } else {
            let clipped_summary = vibevalley_core::text::clip(rep_summary, 240);
            let clipped_error = vibevalley_core::text::clip(error, 140);
            t(
                "server.session.disconnect.withError",
                &[("summary", clipped_summary.as_str().into()), ("error", clipped_error.as_str().into())],
            )
        }
    } else {
        vibevalley_core::text::clip(error, 400)
    }
}

fn reported_spent(usage: &v_oar::Usage) -> Option<Spent> {
    let tokens = usage.input_tokens?.checked_add(usage.output_tokens?)?;
    Some(Spent {
        tokens: i64::try_from(tokens).ok()?,
        cny: None,
    })
}
