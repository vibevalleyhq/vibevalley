//! Reliable MOSS Live client-delegation bridge (`DelegationBridge`) and `TaskRunner` contract.
//!
//! Direct Rust port of `@mossai/mosslive`'s `createDelegationBridge`:
//! - Lifetime tombstone deduplication & conflict detection per `delegation_id`.
//! - Bounded concurrency and queue with explicit failure delivery on overflow.
//! - Per-task execution timeout preserving failure delivery while stopping the runner.
//! - Serialized outbound frame delivery with per-event acknowledgement tracking and `ack_timeout`.
//! - Cancel grace watchdog (`CancellationUnconfirmed`) on task cancellation, timeout, or bridge close.
//! - Optional `summarize_result` hook when a runner's answer exceeds [`MAX_CONTENT_CHARS`].

use std::collections::{HashMap, VecDeque};
use std::future::Future;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use tokio::sync::{mpsc, oneshot, watch};
use tokio::task::JoinHandle;
use v_core::core::fault::{ErrorClass, Reportable};
use v_core::sync::{CancellationToken, Mutex};
use v_core::task::{sleep, spawn, timeout};

use super::delegation_protocol::{InboundEvent, MAX_CONTENT_CHARS, OutboundFrame, Task, decode_inbound, is_valid_content};
use super::error::{LiveError, LiveErrorCode};
use super::live::AppendStatus;
use super::progress::{MAX_PROGRESS_BYTES, ProgressOptions, ProgressSink};

/// Boxed `Send` future alias used across async runner/sender/summarizer boundaries.
pub type BoxFuture<T> = v_core::rt::BoxFuture<'static, T>;

const DEFAULT_MAX_CONCURRENCY: usize = 2;
const DEFAULT_MAX_QUEUE: usize = 8;
const DEFAULT_EXECUTION_TIMEOUT: Duration = Duration::from_secs(600);
const DEFAULT_CANCEL_GRACE: Duration = Duration::from_secs(5);
const DEFAULT_ACK_TIMEOUT: Duration = Duration::from_secs(15);
const DEFAULT_MAX_PENDING_WRITES: usize = 256;
const DEFAULT_MAX_TASK_RECORDS: usize = 4096;

/// Character and byte budgets communicated to a [`TaskRunner`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct RunLimits {
    pub max_progress_bytes: usize,
    pub max_result_chars: usize,
}

/// Execution context handed to [`TaskRunner::run`].
#[derive(Clone)]
pub struct RunContext {
    /// Triggered on user cancellation, execution timeout, disconnect, or bridge close.
    /// The runner must stop all owned work before its returned future settles.
    pub cancel: CancellationToken,
    /// Active progress byte cap and final result character cap.
    pub limits: RunLimits,
    /// Per-task progress reporter with sanitization and deduplication.
    pub progress: ProgressSink,
}

impl std::fmt::Debug for RunContext {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("RunContext")
            .field("cancelled", &self.cancel.is_cancelled())
            .field("limits", &self.limits)
            .finish_non_exhaustive()
    }
}

impl RunContext {
    /// Reports a silent progress milestone (`session.thinking.append`).
    pub fn report_progress(&self, text: &str) -> Result<bool, LiveError> {
        self.progress.report(text)
    }

    /// Reports a progress milestone with explicit [`ProgressOptions`].
    pub fn report_progress_with(&self, text: &str, options: ProgressOptions) -> Result<bool, LiveError> {
        self.progress.report_with(text, options)
    }
}

/// Typed error returned by a [`TaskRunner`] or [`ResultSummarizer`].
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum RunnerError {
    #[error("cancelled")]
    Cancelled,
    #[error("{0}")]
    Unavailable(String),
    #[error("{0}")]
    TimedOut(String),
    #[error("{0}")]
    Failed(String),
}

impl RunnerError {
    pub fn failed(message: impl Into<String>) -> Self {
        Self::Failed(message.into())
    }

    pub fn unavailable(message: impl Into<String>) -> Self {
        Self::Unavailable(message.into())
    }

    pub fn timed_out(message: impl Into<String>) -> Self {
        Self::TimedOut(message.into())
    }
}

impl Reportable for RunnerError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Cancelled | Self::Unavailable(_) | Self::TimedOut(_) => ErrorClass::Unavailable,
            Self::Failed(_) => ErrorClass::Internal,
        }
    }
}

/// Unified client-side delegation executor contract (Rust counterpart to `TaskRunner`).
pub trait TaskRunner: Send + Sync + 'static {
    fn run(&self, task: Task, ctx: RunContext) -> BoxFuture<Result<String, RunnerError>>;
}

/// Wraps an async closure as a [`TaskRunner`].
pub struct FnRunner<F>(F);

impl<F, Fut> TaskRunner for FnRunner<F>
where
    F: Fn(Task, RunContext) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Result<String, RunnerError>> + Send + 'static,
{
    fn run(&self, task: Task, ctx: RunContext) -> BoxFuture<Result<String, RunnerError>> {
        Box::pin((self.0)(task, ctx))
    }
}

/// Helper to construct an [`Arc<dyn TaskRunner>`] from an async closure.
pub fn runner_fn<F, Fut>(f: F) -> Arc<dyn TaskRunner>
where
    F: Fn(Task, RunContext) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Result<String, RunnerError>> + Send + 'static,
{
    Arc::new(FnRunner(f))
}

/// Optional callback invoked when a runner's final answer exceeds [`MAX_CONTENT_CHARS`].
pub type ResultSummarizer = Arc<dyn Fn(String, Task, CancellationToken, usize) -> BoxFuture<Result<String, RunnerError>> + Send + Sync>;

/// Observer notified on fatal or executor-level [`LiveError`]s.
pub type ErrorObserver = Arc<dyn Fn(LiveError) + Send + Sync>;

/// Outbound frame delivery sink for [`DelegationBridge`].
pub type EventSender = Arc<dyn Fn(OutboundFrame) -> BoxFuture<Result<(), LiveError>> + Send + Sync>;

/// Helper to construct an [`EventSender`] from an async closure.
pub fn sender_fn<F, Fut>(f: F) -> EventSender
where
    F: Fn(OutboundFrame) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Result<(), LiveError>> + Send + 'static,
{
    Arc::new(move |frame| Box::pin(f(frame)))
}

/// Runtime configuration for [`DelegationBridge`] (mirrors `@mossai/mosslive`'s `RunnerOptions`).
#[derive(Clone)]
pub struct RunnerOptions {
    pub runner: Arc<dyn TaskRunner>,
    pub on_error: Option<ErrorObserver>,
    /// Positive integer; default `1`.
    pub max_concurrency: usize,
    /// Non-negative integer; default `8`.
    pub max_queue: usize,
    /// Default `600s`; `None` disables the execution deadline.
    pub execution_timeout: Option<Duration>,
    /// Default `600` UTF-8 bytes.
    pub max_progress_bytes: usize,
    /// Default `Some(256)`; `None` removes the pending-write cap.
    pub max_pending_writes: Option<usize>,
    /// Default `Some(4096)`; `None` removes the tombstone record cap.
    pub max_task_records: Option<usize>,
    /// Invoked only when a runner returns > 2000 Unicode chars.
    pub summarize_result: Option<ResultSummarizer>,
    /// Grace window for cancelled runners to settle; default `5s`.
    pub cancel_grace: Duration,
    /// Maximum wait for server `*.appended` acknowledgement; default `15s`.
    pub ack_timeout: Duration,
}

impl RunnerOptions {
    pub fn new(runner: Arc<dyn TaskRunner>) -> Self {
        Self {
            runner,
            on_error: None,
            max_concurrency: DEFAULT_MAX_CONCURRENCY,
            max_queue: DEFAULT_MAX_QUEUE,
            execution_timeout: Some(DEFAULT_EXECUTION_TIMEOUT),
            max_progress_bytes: MAX_PROGRESS_BYTES,
            max_pending_writes: Some(DEFAULT_MAX_PENDING_WRITES),
            max_task_records: Some(DEFAULT_MAX_TASK_RECORDS),
            summarize_result: None,
            cancel_grace: DEFAULT_CANCEL_GRACE,
            ack_timeout: DEFAULT_ACK_TIMEOUT,
        }
    }

    pub fn with_on_error(mut self, observer: impl Fn(LiveError) + Send + Sync + 'static) -> Self {
        self.on_error = Some(Arc::new(observer));
        self
    }

    pub fn with_max_concurrency(mut self, max_concurrency: usize) -> Self {
        self.max_concurrency = max_concurrency;
        self
    }

    pub fn with_max_queue(mut self, max_queue: usize) -> Self {
        self.max_queue = max_queue;
        self
    }

    pub fn with_execution_timeout(mut self, timeout: Option<Duration>) -> Self {
        self.execution_timeout = timeout;
        self
    }

    pub fn with_max_progress_bytes(mut self, max_bytes: usize) -> Self {
        self.max_progress_bytes = max_bytes;
        self
    }

    pub fn with_max_pending_writes(mut self, cap: Option<usize>) -> Self {
        self.max_pending_writes = cap;
        self
    }

    pub fn with_max_task_records(mut self, cap: Option<usize>) -> Self {
        self.max_task_records = cap;
        self
    }

    pub fn with_summarizer<F, Fut>(mut self, f: F) -> Self
    where
        F: Fn(String, Task, CancellationToken, usize) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = Result<String, RunnerError>> + Send + 'static,
    {
        self.summarize_result = Some(Arc::new(move |result, task, cancel, max_chars| Box::pin(f(result, task, cancel, max_chars))));
        self
    }

    pub fn with_cancel_grace(mut self, grace: Duration) -> Self {
        self.cancel_grace = grace;
        self
    }

    pub fn with_ack_timeout(mut self, timeout: Duration) -> Self {
        self.ack_timeout = timeout;
        self
    }

    pub(crate) fn validate(&self) -> Result<(), LiveError> {
        if self.max_concurrency == 0 {
            return Err(LiveError::new(LiveErrorCode::InvalidConcurrency));
        }
        if let Some(timeout) = self.execution_timeout
            && timeout.is_zero()
        {
            return Err(LiveError::new(LiveErrorCode::InvalidTimeout));
        }
        if self.cancel_grace.is_zero() {
            return Err(LiveError::new(LiveErrorCode::InvalidCancelGrace));
        }
        if self.ack_timeout.is_zero() {
            return Err(LiveError::new(LiveErrorCode::InvalidAckTimeout));
        }
        if self.max_progress_bytes == 0 {
            return Err(LiveError::new(LiveErrorCode::InvalidProgressLimit));
        }
        if self.max_pending_writes == Some(0) {
            return Err(LiveError::new(LiveErrorCode::InvalidPendingCapacity));
        }
        if self.max_task_records == Some(0) {
            return Err(LiveError::new(LiveErrorCode::InvalidTaskCapacity));
        }
        Ok(())
    }
}

/// Snapshot of live bridge counters (mirrors `bridge.stats`).
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct BridgeStats {
    pub active: usize,
    pub queued: usize,
    pub pending: usize,
    pub tasks: usize,
}

struct TaskEntry {
    task: Task,
    cancel: CancellationToken,
    started: AtomicBool,
    settled: AtomicBool,
    /// True only on explicit cancellation or bridge shutdown (not execution timeout),
    /// so timeout failure delivery still flushes while the runner aborts.
    cancelled: AtomicBool,
    final_sent: AtomicBool,
    timers: Mutex<TaskTimers>,
}

#[derive(Default)]
struct TaskTimers {
    exec_timeout: Option<JoinHandle<()>>,
    cancel_grace: Option<JoinHandle<()>>,
}

impl TaskEntry {
    fn new(task: Task) -> Arc<Self> {
        Arc::new(Self {
            task,
            cancel: CancellationToken::new(),
            started: AtomicBool::new(false),
            settled: AtomicBool::new(false),
            cancelled: AtomicBool::new(false),
            final_sent: AtomicBool::new(false),
            timers: Mutex::new(TaskTimers::default()),
        })
    }

    fn clear_timers(&self) {
        let mut timers = self.timers.lock();
        if let Some(handle) = timers.exec_timeout.take() {
            handle.abort();
        }
        if let Some(handle) = timers.cancel_grace.take() {
            handle.abort();
        }
    }
}

struct PendingWrite {
    delegation_id: String,
    ack_timer: JoinHandle<()>,
}

enum WriteCmd {
    Send {
        event_id: String,
        entry: Arc<TaskEntry>,
        frame: OutboundFrame,
    },
    Flush(oneshot::Sender<()>),
}

struct BridgeState {
    session_id: Option<String>,
    closed: bool,
    closing: bool,
    active: usize,
    entries: HashMap<String, Arc<TaskEntry>>,
    queue: VecDeque<Arc<TaskEntry>>,
    pending: HashMap<String, PendingWrite>,
    close_result: Option<Result<(), LiveError>>,
}

struct BridgeInner {
    opts: RunnerOptions,
    limits: RunLimits,
    state: Mutex<BridgeState>,
    write_tx: mpsc::UnboundedSender<WriteCmd>,
    idle_tx: watch::Sender<(usize, usize)>,
    close_done_tx: watch::Sender<Option<Result<(), LiveError>>>,
}

impl BridgeInner {
    fn notify(&self, code: LiveErrorCode) {
        if let Some(observer) = &self.opts.on_error {
            observer(LiveError::new(code));
        }
    }

    fn update_idle(&self, state: &BridgeState) {
        self.idle_tx.send_replace((state.active, state.queue.len()));
    }

    fn clear_pending(state: &mut BridgeState) {
        for (_, pw) in state.pending.drain() {
            pw.ack_timer.abort();
        }
    }

    fn stop_entry(self: &Arc<Self>, state: &mut BridgeState, entry: &Arc<TaskEntry>) {
        if entry.cancelled.swap(true, Ordering::SeqCst) {
            return;
        }
        entry.cancel.cancel();
        let delegation_id = entry.task.delegation_id.as_str();
        let mut removed = Vec::new();
        for (id, pw) in &state.pending {
            if pw.delegation_id == delegation_id {
                removed.push(id.clone());
            }
        }
        for id in removed {
            if let Some(pw) = state.pending.remove(&id) {
                pw.ack_timer.abort();
            }
        }
        if entry.settled.load(Ordering::SeqCst) || !entry.started.load(Ordering::SeqCst) {
            entry.settled.store(true, Ordering::SeqCst);
            return;
        }
        self.arm_cancel_grace(entry);
    }

    fn arm_cancel_grace(self: &Arc<Self>, entry: &Arc<TaskEntry>) {
        let mut timers = entry.timers.lock();
        if timers.cancel_grace.is_some() {
            return;
        }
        let inner = self.clone();
        let entry_weak = Arc::downgrade(entry);
        let grace = self.opts.cancel_grace;
        timers.cancel_grace = Some(spawn(async move {
            sleep(grace).await;
            if let Some(entry) = entry_weak.upgrade()
                && !entry.settled.load(Ordering::SeqCst)
            {
                inner.fatal(LiveErrorCode::CancellationUnconfirmed);
            }
        }));
    }

    fn fatal(self: &Arc<Self>, code: LiveErrorCode) {
        let notify = {
            let mut state = self.state.lock();
            if state.closed {
                false
            } else {
                state.closed = true;
                Self::clear_pending(&mut state);
                let entries: Vec<Arc<TaskEntry>> = state.entries.values().cloned().collect();
                for entry in &entries {
                    self.stop_entry(&mut state, entry);
                }
                state.queue.clear();
                self.update_idle(&state);
                true
            }
        };
        if notify {
            self.notify(code);
        }
    }

    fn append_locked(
        self: &Arc<Self>,
        state: &mut BridgeState,
        entry: &Arc<TaskEntry>,
        content: String,
        status: AppendStatus,
        spoken: bool,
    ) -> Result<(bool, Option<LiveErrorCode>), LiveError> {
        if state.closed || entry.cancelled.load(Ordering::SeqCst) || entry.final_sent.load(Ordering::SeqCst) {
            return Ok((false, None));
        }
        if !is_valid_content(&content) {
            return Err(LiveError::new(LiveErrorCode::OutputMustBe1To2000Characters));
        }
        if let Some(cap) = self.opts.max_pending_writes
            && state.pending.len() >= cap
        {
            return Ok((false, Some(LiveErrorCode::DeliveryCapacity)));
        }
        if status != AppendStatus::InProgress {
            entry.final_sent.store(true, Ordering::SeqCst);
        }
        let event_id = v_core::id::new_v7();
        let delegation_id = entry.task.delegation_id.clone();
        let frame = if spoken {
            OutboundFrame::CommentaryAppend {
                event_id: event_id.clone(),
                delegation_id: delegation_id.clone(),
                content,
                status,
            }
        } else {
            OutboundFrame::ThinkingAppend {
                event_id: event_id.clone(),
                delegation_id: delegation_id.clone(),
                content,
                status,
            }
        };

        let inner = self.clone();
        let ack_timeout = self.opts.ack_timeout;
        let pending_id = event_id.clone();
        let ack_timer = spawn(async move {
            sleep(ack_timeout).await;
            let still_pending = inner.state.lock().pending.contains_key(&pending_id);
            if still_pending {
                inner.fatal(LiveErrorCode::DeliveryUnconfirmed);
            }
        });
        state.pending.insert(event_id.clone(), PendingWrite { delegation_id, ack_timer });
        let _ = self.write_tx.send(WriteCmd::Send {
            event_id,
            entry: entry.clone(),
            frame,
        });
        Ok((true, None))
    }

    fn append(self: &Arc<Self>, entry: &Arc<TaskEntry>, content: String, status: AppendStatus, spoken: bool) -> Result<bool, LiveError> {
        let (accepted, fatal_code) = {
            let mut state = self.state.lock();
            self.append_locked(&mut state, entry, content, status, spoken)?
        };
        if let Some(code) = fatal_code {
            self.fatal(code);
        }
        Ok(accepted)
    }

    fn pump(self: &Arc<Self>) {
        let to_spawn = {
            let mut state = self.state.lock();
            let mut batch = Vec::new();
            while !state.closed && state.active < self.opts.max_concurrency {
                let Some(entry) = state.queue.pop_front() else {
                    break;
                };
                if entry.cancelled.load(Ordering::SeqCst) {
                    continue;
                }
                state.active += 1;
                entry.started.store(true, Ordering::SeqCst);
                batch.push(entry);
            }
            self.update_idle(&state);
            batch
        };

        for entry in to_spawn {
            self.spawn_entry(entry);
        }
    }

    fn spawn_entry(self: &Arc<Self>, entry: Arc<TaskEntry>) {
        if let Some(exec_timeout) = self.opts.execution_timeout {
            let inner = self.clone();
            let entry_for_timer = entry.clone();
            let handle = spawn(async move {
                sleep(exec_timeout).await;
                if entry_for_timer.cancelled.load(Ordering::SeqCst) || entry_for_timer.settled.load(Ordering::SeqCst) {
                    return;
                }
                let _ = inner.append(
                    &entry_for_timer,
                    "Task exceeded the execution time limit.".to_owned(),
                    AppendStatus::Failed,
                    true,
                );
                // Preserve failure delivery while signalling cancellation to the runner.
                entry_for_timer.cancel.cancel();
                inner.arm_cancel_grace(&entry_for_timer);
            });
            entry.timers.lock().exec_timeout = Some(handle);
        }

        let inner = self.clone();
        spawn(async move {
            let progress = {
                let inner_rep = inner.clone();
                let entry_rep = entry.clone();
                let inner_act = inner.clone();
                let entry_act = entry.clone();
                ProgressSink::new(
                    move |text, opts| inner_rep.append(&entry_rep, text, AppendStatus::InProgress, opts.spoken).unwrap_or(false),
                    move || !entry_act.cancel.is_cancelled() && !entry_act.settled.load(Ordering::SeqCst) && !inner_act.state.lock().closed,
                    inner.limits.max_progress_bytes,
                )
                .expect("validated max_progress_bytes")
            };

            let ctx = RunContext {
                cancel: entry.cancel.clone(),
                limits: inner.limits,
                progress,
            };

            let outcome = if entry.cancel.is_cancelled() {
                Err(RunnerError::Cancelled)
            } else {
                inner.opts.runner.run(entry.task.clone(), ctx).await
            };

            if !entry.cancel.is_cancelled() {
                match outcome {
                    Ok(result) => {
                        let final_result = if result.chars().count() > MAX_CONTENT_CHARS {
                            if let Some(summarizer) = &inner.opts.summarize_result {
                                summarizer(result, entry.task.clone(), entry.cancel.clone(), MAX_CONTENT_CHARS).await.ok()
                            } else {
                                None
                            }
                        } else {
                            Some(result)
                        };

                        if !entry.cancel.is_cancelled() {
                            match final_result {
                                Some(text) => {
                                    if inner.append(&entry, text, AppendStatus::Completed, true).is_err() {
                                        inner.notify(LiveErrorCode::ExecutorFailed);
                                        let _ = inner.append(&entry, "Task execution failed.".to_owned(), AppendStatus::Failed, true);
                                    }
                                }
                                None => {
                                    inner.notify(LiveErrorCode::ExecutorFailed);
                                    let _ = inner.append(&entry, "Task execution failed.".to_owned(), AppendStatus::Failed, true);
                                }
                            }
                        }
                    }
                    Err(_) => {
                        inner.notify(LiveErrorCode::ExecutorFailed);
                        let _ = inner.append(&entry, "Task execution failed.".to_owned(), AppendStatus::Failed, true);
                    }
                }
            }

            entry.settled.store(true, Ordering::SeqCst);
            entry.clear_timers();
            {
                let mut state = inner.state.lock();
                state.active = state.active.saturating_sub(1);
                inner.update_idle(&state);
            }
            inner.pump();
        });
    }
}

/// Manages `delegation: { type: "client" }` tasks for one MOSS Live session.
///
/// One bridge belongs to one live session and never opens or reconnects sockets itself.
#[derive(Clone)]
pub struct DelegationBridge {
    inner: Arc<BridgeInner>,
}

impl DelegationBridge {
    /// Creates a new delegation bridge bound to an outbound [`EventSender`].
    pub fn new(options: RunnerOptions, session_id: Option<String>, sender: EventSender) -> Result<Self, LiveError> {
        options.validate()?;
        let (write_tx, mut write_rx) = mpsc::unbounded_channel::<WriteCmd>();
        let (idle_tx, _) = watch::channel((0usize, 0usize));
        let (close_done_tx, _) = watch::channel(None);
        let limits = RunLimits {
            max_progress_bytes: options.max_progress_bytes,
            max_result_chars: MAX_CONTENT_CHARS,
        };
        let inner = Arc::new(BridgeInner {
            opts: options,
            limits,
            state: Mutex::new(BridgeState {
                session_id,
                closed: false,
                closing: false,
                active: 0,
                entries: HashMap::new(),
                queue: VecDeque::new(),
                pending: HashMap::new(),
                close_result: None,
            }),
            write_tx,
            idle_tx,
            close_done_tx,
        });

        let writer_inner = inner.clone();
        spawn(async move {
            while let Some(cmd) = write_rx.recv().await {
                match cmd {
                    WriteCmd::Send { event_id, entry, frame } => {
                        let skip = {
                            let mut state = writer_inner.state.lock();
                            if state.closed || entry.cancelled.load(Ordering::SeqCst) {
                                if let Some(pw) = state.pending.remove(&event_id) {
                                    pw.ack_timer.abort();
                                }
                                true
                            } else {
                                false
                            }
                        };
                        if skip {
                            continue;
                        }
                        if sender(frame).await.is_err() {
                            writer_inner.fatal(LiveErrorCode::DeliveryFailed);
                        }
                    }
                    WriteCmd::Flush(done) => {
                        let _ = done.send(());
                    }
                }
            }
        });

        Ok(Self { inner })
    }

    pub fn session_id(&self) -> Option<String> {
        self.inner.state.lock().session_id.clone()
    }

    pub fn is_closed(&self) -> bool {
        self.inner.state.lock().closed
    }

    pub fn stats(&self) -> BridgeStats {
        let state = self.inner.state.lock();
        BridgeStats {
            active: state.active,
            queued: state.queue.len(),
            pending: state.pending.len(),
            tasks: state.entries.len(),
        }
    }

    /// Decodes one raw WebSocket text frame and routes it through [`Self::handle`].
    ///
    /// Returns `Ok(true)` if handled by the bridge, `Ok(false)` if unrelated (e.g. audio/transcript).
    pub fn handle_text(&self, raw: &str) -> Result<bool, LiveError> {
        if self.inner.state.lock().closed {
            return Ok(false);
        }
        let event = decode_inbound(raw)?;
        self.handle(event)
    }

    /// Processes a pre-decoded [`InboundEvent`].
    pub fn handle(&self, event: InboundEvent) -> Result<bool, LiveError> {
        if self.inner.state.lock().closed {
            return Ok(false);
        }
        match event {
            InboundEvent::SessionAttached { session_id, delegation, .. } => {
                if session_id.is_empty() || delegation != "client" {
                    return Err(LiveError::new(LiveErrorCode::ClientDelegationRequired));
                }
                let mut state = self.inner.state.lock();
                if let Some(existing) = &state.session_id
                    && existing != &session_id
                {
                    return Err(LiveError::new(LiveErrorCode::SessionChanged));
                }
                state.session_id = Some(session_id);
                Ok(true)
            }
            InboundEvent::DelegationCreated(created) => {
                let mut fatal_code: Option<LiveErrorCode> = None;
                let mut should_pump = false;
                {
                    let mut state = self.inner.state.lock();
                    let Some(session_id) = state.session_id.clone() else {
                        return Err(LiveError::new(LiveErrorCode::SessionNotAttached));
                    };
                    let task = Task {
                        session_id,
                        delegation_id: created.delegation_id,
                        objective: created.objective,
                        purpose: created.purpose,
                        context: created.context,
                    };
                    if let Some(old) = state.entries.get(&task.delegation_id) {
                        if old.task != task {
                            return Err(LiveError::new(LiveErrorCode::DelegationConflict));
                        }
                        return Ok(true);
                    }
                    if let Some(cap) = self.inner.opts.max_task_records
                        && state.entries.len() >= cap
                    {
                        fatal_code = Some(LiveErrorCode::SessionTaskCapacity);
                    } else {
                        let entry = TaskEntry::new(task);
                        state.entries.insert(entry.task.delegation_id.clone(), entry.clone());
                        if state.active >= self.inner.opts.max_concurrency && state.queue.len() >= self.inner.opts.max_queue {
                            let (_, cap_err) = self
                                .inner
                                .append_locked(&mut state, &entry, "Task queue is full.".to_owned(), AppendStatus::Failed, true)?;
                            entry.settled.store(true, Ordering::SeqCst);
                            fatal_code = cap_err;
                        } else {
                            state.queue.push_back(entry);
                            self.inner.update_idle(&state);
                            should_pump = true;
                        }
                    }
                }
                if let Some(code) = fatal_code {
                    self.inner.fatal(code);
                } else if should_pump {
                    self.inner.pump();
                }
                Ok(true)
            }
            InboundEvent::DelegationCancelled { delegation_id, .. } => {
                {
                    let mut state = self.inner.state.lock();
                    if let Some(entry) = state.entries.get(&delegation_id).cloned() {
                        self.inner.stop_entry(&mut state, &entry);
                    }
                    state.queue.retain(|e| !e.cancelled.load(Ordering::SeqCst));
                    self.inner.update_idle(&state);
                }
                self.inner.pump();
                Ok(true)
            }
            InboundEvent::ThinkingAppended { client_event_id, .. }
            | InboundEvent::CommentaryAppended { client_event_id, .. }
            | InboundEvent::InstructionsAppended { client_event_id, .. } => {
                let Some(id) = client_event_id else {
                    return Ok(false);
                };
                let matched = {
                    let mut state = self.inner.state.lock();
                    state.pending.remove(&id)
                };
                if let Some(pw) = matched {
                    pw.ack_timer.abort();
                    Ok(true)
                } else {
                    Ok(false)
                }
            }
            InboundEvent::Error { client_event_id, .. } => {
                let Some(id) = client_event_id else {
                    return Ok(false);
                };
                let matched = {
                    let mut state = self.inner.state.lock();
                    state.pending.remove(&id)
                };
                if let Some(pw) = matched {
                    pw.ack_timer.abort();
                    self.inner.fatal(LiveErrorCode::DeliveryRejected);
                    Ok(true)
                } else {
                    Ok(false)
                }
            }
            InboundEvent::Other => Ok(false),
        }
    }

    /// Waits for all previously queued outbound writes to finish invoking `sender`.
    /// Server acknowledgement is tracked separately via [`Self::stats`].
    pub async fn flush(&self) {
        let (tx, rx) = oneshot::channel();
        if self.inner.write_tx.send(WriteCmd::Flush(tx)).is_ok() {
            let _ = rx.await;
        }
    }

    /// Waits until no local tasks are active or queued (does not wait for server acks).
    pub async fn when_idle(&self) {
        let mut rx = self.inner.idle_tx.subscribe();
        if *rx.borrow() == (0, 0) {
            return;
        }
        let _ = rx.wait_for(|&(active, queued)| active == 0 && queued == 0).await;
    }

    /// Cancels all active/queued tasks, clears pending acks, and awaits local settlement
    /// up to `cancel_grace`. Returns `Err(CancellationUnconfirmed)` if runners do not settle in time.
    pub async fn close(&self) -> Result<(), LiveError> {
        let already_closing = {
            let mut state = self.inner.state.lock();
            if let Some(res) = state.close_result.clone() {
                return res;
            }
            if state.closing {
                true
            } else {
                state.closing = true;
                state.closed = true;
                BridgeInner::clear_pending(&mut state);
                let entries: Vec<Arc<TaskEntry>> = state.entries.values().cloned().collect();
                for entry in &entries {
                    self.inner.stop_entry(&mut state, entry);
                }
                state.queue.clear();
                self.inner.update_idle(&state);
                false
            }
        };

        if already_closing {
            let mut rx = self.inner.close_done_tx.subscribe();
            let res = rx.wait_for(Option::is_some).await.ok().and_then(|v| v.clone());
            return res.unwrap_or(Ok(()));
        }

        let grace = self.inner.opts.cancel_grace;
        let outcome = match timeout(grace, self.when_idle()).await {
            Ok(()) => Ok(()),
            Err(_) => {
                self.inner.notify(LiveErrorCode::CancellationUnconfirmed);
                Err(LiveError::new(LiveErrorCode::CancellationUnconfirmed))
            }
        };

        self.inner.state.lock().close_result = Some(outcome.clone());
        self.inner.close_done_tx.send_replace(Some(outcome.clone()));
        outcome
    }
}
