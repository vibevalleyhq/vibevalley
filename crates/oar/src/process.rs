//! Finding agent binaries and running them as async `tokio::process` line-oriented
//! child processes with kqueue-driven waits and process-group reaping.

use std::collections::VecDeque;
use std::fs::{File, OpenOptions};
use std::io::Write;
use std::os::unix::fs::OpenOptionsExt;
use std::path::{Path, PathBuf};
use std::process::{ExitStatus, Stdio};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::Duration;

use nix::errno::Errno;
use nix::sys::signal::{Signal, killpg};
use nix::unistd::Pid;
use serde_json::json;
use tempfile::{Builder, TempDir};
use tokio::io::{AsyncBufReadExt as _, AsyncReadExt as _, AsyncWriteExt as _, BufReader};
use tokio::process::{Child, ChildStdin, Command};
use tokio::sync::{Mutex as AsyncMutex, Notify, oneshot, watch};
use vibevalley_kit::sync::Mutex;

use crate::core::SessionCore;
use crate::{AgentError, EventKind, Installation, Result, SessionOptions, StopReason, Usage};

/// Shared abort-grace watchdog across subprocess-backed `oar` drivers.
/// Disarms immediately when the active turn finishes or the session exits;
/// otherwise kills the child process after `grace` and marks the exit as aborted.
#[derive(Default)]
pub(crate) struct AbortWatchdog {
    turns_finished: AtomicU64,
    abort_killed: AtomicBool,
    turn_done: Notify,
}

impl AbortWatchdog {
    pub(crate) fn new() -> Arc<Self> {
        Arc::new(Self::default())
    }

    pub(crate) fn on_turn_finished(&self) {
        self.turns_finished.fetch_add(1, Ordering::SeqCst);
        self.turn_done.notify_waiters();
    }

    pub(crate) fn wake(&self) {
        self.turn_done.notify_waiters();
    }

    pub(crate) fn arm(self: &Arc<Self>, grace: Duration, core: Arc<SessionCore>, child: Arc<LineChild>) {
        self.arm_with(grace, core, async move {
            child.kill().await;
        });
    }

    fn arm_with<F>(self: &Arc<Self>, grace: Duration, core: Arc<SessionCore>, on_timeout: F) -> tokio::task::JoinHandle<()>
    where
        F: std::future::Future<Output = ()> + Send + 'static,
    {
        let this = Arc::clone(self);
        let turn = this.turns_finished.load(Ordering::SeqCst);
        let tasks = core.tasks().clone();
        tasks.spawn_named("oar.abort_watchdog", async move {
            let deadline = tokio::time::Instant::now() + grace;
            loop {
                let notified = this.turn_done.notified();
                tokio::pin!(notified);
                notified.as_mut().enable();
                if this.turns_finished.load(Ordering::SeqCst) != turn || !core.turn_active() {
                    return;
                }
                tokio::select! {
                    biased;
                    _ = notified => {}
                    _ = tokio::time::sleep_until(deadline) => {
                        if this.turns_finished.load(Ordering::SeqCst) != turn || !core.turn_active() {
                            return;
                        }
                        this.abort_killed.store(true, Ordering::SeqCst);
                        on_timeout.await;
                        return;
                    }
                }
            }
        })
    }

    pub(crate) fn finish_on_exit(&self, core: &SessionCore, message: String) {
        if self.abort_killed.load(Ordering::SeqCst) && core.turn_active() {
            core.emit_root(EventKind::TurnFinished {
                reason: StopReason::Aborted,
                usage: Usage::default(),
            });
            core.finish(None);
        } else {
            core.finish(Some(message));
        }
        self.turn_done.notify_waiters();
    }
}

const KILL_GRACE: Duration = Duration::from_secs(2);
const STDOUT_EOF_EXIT_GRACE: Duration = Duration::from_secs(5);
const CAPTURE_KILL_GRACE: Duration = Duration::from_millis(200);
const GRANDCHILD_SETTLE: Duration = Duration::from_millis(50);

/// Where CLIs get installed. An app started from Finder has a minimal PATH,
/// so these are searched after it and handed to the child as well (most of
/// these agents are node scripts that need `node` on PATH).
fn extra_dirs() -> Vec<PathBuf> {
    let mut dirs = Vec::new();
    if let Some(home) = std::env::var_os("HOME").map(PathBuf::from) {
        for sub in [
            ".local/bin",
            ".claude/local",
            ".opencode/bin",
            ".bun/bin",
            ".npm-global/bin",
            ".volta/bin",
            ".cargo/bin",
            ".local/share/mise/shims",
        ] {
            dirs.push(home.join(sub));
        }
    }
    dirs.push(PathBuf::from("/opt/homebrew/bin"));
    dirs.push(PathBuf::from("/usr/local/bin"));
    dirs
}

fn search_dirs() -> Vec<PathBuf> {
    let mut dirs: Vec<PathBuf> = std::env::var_os("PATH").map(|p| std::env::split_paths(&p).collect()).unwrap_or_default();
    for dir in extra_dirs() {
        if !dirs.contains(&dir) {
            dirs.push(dir);
        }
    }
    dirs
}

fn is_executable(path: &Path) -> bool {
    use std::os::unix::fs::PermissionsExt;
    std::fs::metadata(path)
        .map(|m| m.is_file() && m.permissions().mode() & 0o111 != 0)
        .unwrap_or(false)
}

fn overrides() -> &'static Mutex<std::collections::HashMap<String, PathBuf>> {
    static MAP: std::sync::OnceLock<Mutex<std::collections::HashMap<String, PathBuf>>> = std::sync::OnceLock::new();
    MAP.get_or_init(Default::default)
}

pub(crate) fn set_binary(command: &str, path: Option<PathBuf>) {
    let mut map = overrides().lock();
    match path {
        Some(p) => map.insert(command.to_string(), p),
        None => map.remove(command),
    };
}

/// `OAR_<COMMAND>_BIN`, as VibeValley's oar reads it.
fn env_override(name: &str) -> Option<PathBuf> {
    let key = format!("OAR_{}_BIN", name.to_ascii_uppercase().replace(['-', ':', '.'], "_"));
    std::env::var_os(key).filter(|v| !v.is_empty()).map(PathBuf::from)
}

pub(crate) fn find_binary(name: &str) -> Option<PathBuf> {
    let chosen = overrides().lock().get(name).cloned().or_else(|| env_override(name));
    if let Some(path) = chosen {
        return is_executable(&path).then_some(path);
    }
    which::which_in(name, Some(child_path()), ".").ok()
}

fn child_path() -> std::ffi::OsString {
    std::env::join_paths(search_dirs()).unwrap_or_default()
}

fn pgid_of(pid: u32) -> Option<Pid> {
    i32::try_from(pid).ok().filter(|&p| p > 0).map(Pid::from_raw)
}

pub async fn reap_process_group(child: &mut Child, pid: u32, grace: Duration) -> Option<ExitStatus> {
    let Some(pgid) = pgid_of(pid) else {
        let _ = child.kill().await;
        return child.wait().await.ok();
    };
    let _ = killpg(pgid, Signal::SIGTERM);
    let leader_status = match vibevalley_kit::task::timeout(grace, child.wait()).await {
        Ok(res) => Some(res.ok()),
        Err(_) => None,
    };
    if let Some(status) = leader_status {
        if killpg(pgid, None) != Err(Errno::ESRCH) {
            vibevalley_kit::task::sleep(GRANDCHILD_SETTLE).await;
            if killpg(pgid, None) != Err(Errno::ESRCH) {
                let _ = killpg(pgid, Signal::SIGKILL);
            }
        }
        return status;
    }
    let _ = killpg(pgid, Signal::SIGKILL);
    child.wait().await.ok()
}

/// Spawns `command` in its own OS process group (`process_group(0)`) with
/// `kill_on_drop(true)`. Centralized here so workspace Clippy rules restrict
/// `process_group` to `oar::process`.
pub fn spawn_in_process_group(command: &mut Command) -> std::io::Result<Child> {
    #[allow(clippy::disallowed_methods, reason = "oar::process owns subprocess process-group isolation")]
    command.process_group(0).kill_on_drop(true).spawn()
}

/// Reaps a surviving orphan process group (`pgid`) left behind by a previous crashed
/// server instance: sends `SIGTERM`, waits up to `grace` polling `killpg(pgid, None)`,
/// and escalates to `SIGKILL` if any member remains alive. Returns `true` if the
/// process group was alive when checked.
pub async fn reap_orphan_process_group(pgid: u32, grace: Duration) -> bool {
    if pgid == std::process::id() {
        return false;
    }
    let Some(pgid) = pgid_of(pgid) else {
        return false;
    };
    if killpg(pgid, None) == Err(Errno::ESRCH) {
        return false;
    }
    let _ = killpg(pgid, Signal::SIGTERM);
    let deadline = tokio::time::Instant::now() + grace;
    loop {
        if killpg(pgid, None) == Err(Errno::ESRCH) {
            return true;
        }
        let now = tokio::time::Instant::now();
        if now >= deadline {
            break;
        }
        vibevalley_kit::task::sleep(Duration::from_millis(50).min(deadline - now)).await;
    }
    let _ = killpg(pgid, Signal::SIGKILL);
    true
}

/// Captured output of a bounded-timeout subprocess run.
#[derive(Debug, Clone)]
pub struct CommandOutput {
    pub status: Option<ExitStatus>,
    pub stdout: Vec<u8>,
    pub stderr: Vec<u8>,
    pub stdout_truncated: bool,
    pub stderr_truncated: bool,
    pub timed_out: bool,
}

impl CommandOutput {
    pub fn code(&self) -> Option<i32> {
        self.status.and_then(|s| s.code())
    }

    pub fn success(&self) -> bool {
        !self.timed_out && self.status.is_some_and(|s| s.success())
    }

    pub fn stdout_lossy(&self) -> String {
        let mut text = String::from_utf8_lossy(&self.stdout).into_owned();
        if self.stdout_truncated {
            text.push_str("\n[truncated]");
        }
        text
    }

    pub fn stderr_lossy(&self) -> String {
        let mut text = String::from_utf8_lossy(&self.stderr).into_owned();
        if self.stderr_truncated {
            text.push_str("\n[truncated]");
        }
        text
    }
}

async fn read_pipe_bounded<R: tokio::io::AsyncRead + Unpin>(mut pipe: R, max_bytes: Option<usize>) -> (Vec<u8>, bool) {
    let mut buf = Vec::new();
    let mut chunk = [0u8; 4096];
    let mut truncated = false;
    loop {
        match pipe.read(&mut chunk).await {
            Ok(0) | Err(_) => break,
            Ok(n) => match max_bytes {
                Some(cap) => {
                    let remaining = cap.saturating_sub(buf.len());
                    if remaining > 0 {
                        buf.extend_from_slice(&chunk[..n.min(remaining)]);
                    }
                    if n > remaining {
                        truncated = true;
                    }
                }
                None => buf.extend_from_slice(&chunk[..n]),
            },
        }
    }
    (buf, truncated)
}

async fn drain_pipe_task(mut task: tokio::task::JoinHandle<(Vec<u8>, bool)>, deadline: tokio::time::Instant) -> (Vec<u8>, bool) {
    match tokio::time::timeout_at(deadline, &mut task).await {
        Ok(Ok(res)) => res,
        _ => {
            task.abort();
            (Vec::new(), false)
        }
    }
}

/// Runs `command` in its own process group (`process_group(0)`) with a hard `timeout`,
/// capturing stdout and stderr asynchronously (optionally capped at `max_bytes` per stream)
/// and reaping the entire process group via [`reap_process_group`] on timeout.
///
/// Returns `Err(io::Error)` only when spawning or waiting fails (preserving `ErrorKind::NotFound`).
pub async fn run_output_with_timeout(mut command: Command, timeout: Duration, max_bytes: Option<usize>) -> std::io::Result<CommandOutput> {
    #[allow(clippy::disallowed_methods, reason = "oar::process owns subprocess process-group isolation")]
    command
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .process_group(0)
        .kill_on_drop(true);
    let mut child = command.spawn()?;
    let pid = child.id().unwrap_or(0);
    let stdout_task = child.stdout.take().map(|out| vibevalley_kit::task::spawn(read_pipe_bounded(out, max_bytes)));
    let stderr_task = child.stderr.take().map(|err| vibevalley_kit::task::spawn(read_pipe_bounded(err, max_bytes)));

    let deadline = tokio::time::Instant::now() + timeout;
    match tokio::time::timeout_at(deadline, child.wait()).await {
        Ok(Ok(status)) => {
            let drain_deadline = deadline.max(tokio::time::Instant::now() + CAPTURE_KILL_GRACE);
            let (stdout, stdout_truncated) = match stdout_task {
                Some(task) => drain_pipe_task(task, drain_deadline).await,
                None => (Vec::new(), false),
            };
            let (stderr, stderr_truncated) = match stderr_task {
                Some(task) => drain_pipe_task(task, drain_deadline).await,
                None => (Vec::new(), false),
            };
            Ok(CommandOutput {
                status: Some(status),
                stdout,
                stderr,
                stdout_truncated,
                stderr_truncated,
                timed_out: false,
            })
        }
        Ok(Err(err)) => {
            if let Some(task) = stdout_task {
                task.abort();
            }
            if let Some(task) = stderr_task {
                task.abort();
            }
            Err(err)
        }
        Err(_) => {
            let _ = reap_process_group(&mut child, pid, CAPTURE_KILL_GRACE).await;
            let drain_deadline = tokio::time::Instant::now() + CAPTURE_KILL_GRACE;
            let (stdout, stdout_truncated) = match stdout_task {
                Some(task) => drain_pipe_task(task, drain_deadline).await,
                None => (Vec::new(), false),
            };
            let (stderr, stderr_truncated) = match stderr_task {
                Some(task) => drain_pipe_task(task, drain_deadline).await,
                None => (Vec::new(), false),
            };
            Ok(CommandOutput {
                status: None,
                stdout,
                stderr,
                stdout_truncated,
                stderr_truncated,
                timed_out: true,
            })
        }
    }
}

/// Runs a short command and returns its stdout; `None` on failure or timeout.
pub(crate) async fn run_capture(binary: &Path, args: &[&str], timeout: Duration) -> Option<String> {
    run_capture_streams(binary, args, timeout, false)
        .await
        .and_then(|(ok, text)| ok.then_some(text))
}

/// Exit status and output; `with_stderr` appends stderr (some CLIs print
/// their status there). `None` when it could not run or timed out.
pub(crate) async fn run_capture_streams(binary: &Path, args: &[&str], timeout: Duration, with_stderr: bool) -> Option<(bool, String)> {
    let mut cmd = Command::new(binary);
    cmd.args(args).env("PATH", child_path());
    let output = run_output_with_timeout(cmd, timeout, None).await.ok()?;
    if output.timed_out {
        return None;
    }
    let mut text = String::from_utf8_lossy(&output.stdout).into_owned();
    if with_stderr {
        text.push_str(&String::from_utf8_lossy(&output.stderr));
    }
    Some((output.success(), text))
}

/// `--version` probe shared by the CLI runtimes.
/// How to ask a CLI whether it is logged in: the arguments, and a reading of
/// (exit status, stdout + stderr) that says yes.
pub(crate) struct LoginCheck {
    pub args: &'static [&'static str],
    pub status: fn(bool, &str) -> LoginStatus,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum LoginStatus {
    SignedIn,
    SignedOut,
    Unknown,
}

pub(crate) async fn probe_installation_with(name: &str, login: Option<&LoginCheck>) -> Installation {
    let Some(path) = find_binary(name) else {
        return Installation::NotInstalled;
    };
    let Some(output) = run_capture(&path, &["--version"], Duration::from_secs(15)).await else {
        return Installation::Unusable {
            reason: format!("`{} --version` failed", path.display()),
        };
    };
    let version = output.lines().map(str::trim).find(|l| !l.is_empty()).map(str::to_string);
    if let Some(check) = login {
        let status = run_capture_streams(&path, check.args, Duration::from_secs(15), true)
            .await
            .map_or(LoginStatus::Unknown, |(ok, text)| (check.status)(ok, &text));
        match status {
            LoginStatus::SignedIn => {}
            LoginStatus::SignedOut => return Installation::LoginRequired { path },
            LoginStatus::Unknown => {
                return Installation::Unusable {
                    reason: format!("could not determine login status: run `{name} {}` to inspect the result", check.args.join(" ")),
                };
            }
        }
    }
    Installation::Available { version, path }
}

pub(crate) fn require_binary(name: &str) -> Result<PathBuf> {
    find_binary(name).ok_or_else(|| AgentError::NotAvailable(format!("`{name}` was not found on PATH")))
}

impl SessionOptions {
    pub(crate) fn binary(&self, name: &str) -> Result<PathBuf> {
        self.bin_path.clone().map_or_else(|| require_binary(name), Ok)
    }
}

pub(crate) fn private_dir(prefix: &str) -> Result<TempDir> {
    Builder::new()
        .prefix(prefix)
        .permissions(std::os::unix::fs::PermissionsExt::from_mode(0o700))
        .tempdir()
        .map_err(|e| AgentError::Io(e.to_string()))
}

pub(crate) fn secret(dir: &Path, name: &str, data: &[u8]) -> Result<String> {
    let path = dir.join(name);
    let mut file = OpenOptions::new()
        .write(true)
        .create_new(true)
        .mode(0o600)
        .open(&path)
        .map_err(|e| AgentError::Io(e.to_string()))?;
    file.write_all(data).map_err(|e| AgentError::Io(e.to_string()))?;
    Ok(path.to_string_lossy().into_owned())
}

const MAX_WIRE_TRACE_SESSIONS: usize = 8;
const MAX_WIRE_TRACE_LINES_PER_SESSION: usize = 400;
const MAX_WIRE_TRACE_BYTES_PER_SESSION: usize = 128 * 1024;

/// A single captured wire line sent to or received from an oar subprocess.
#[derive(Debug, Clone, serde::Serialize, PartialEq, Eq)]
pub struct WireTraceEntry {
    pub dir: String,
    pub line: String,
}

/// Snapshot of recent redacted wire traffic for one oar subprocess session.
#[derive(Debug, Clone, serde::Serialize)]
pub struct WireTraceSnapshot {
    pub label: String,
    pub pid: u32,
    pub entries: Vec<WireTraceEntry>,
}

struct SessionWireBuffer {
    label: String,
    pid: u32,
    bytes: usize,
    entries: VecDeque<WireTraceEntry>,
}

impl SessionWireBuffer {
    fn new(label: String, pid: u32) -> Self {
        Self {
            label,
            pid,
            bytes: 0,
            entries: VecDeque::new(),
        }
    }

    fn push(&mut self, dir: &str, line: String) {
        let entry_bytes = dir.len() + line.len();
        self.entries.push_back(WireTraceEntry { dir: dir.to_owned(), line });
        self.bytes = self.bytes.saturating_add(entry_bytes);
        while self.entries.len() > MAX_WIRE_TRACE_LINES_PER_SESSION || (self.bytes > MAX_WIRE_TRACE_BYTES_PER_SESSION && self.entries.len() > 1) {
            if let Some(evicted) = self.entries.pop_front() {
                self.bytes = self.bytes.saturating_sub(evicted.dir.len() + evicted.line.len());
            }
        }
    }

    fn snapshot(&self) -> WireTraceSnapshot {
        WireTraceSnapshot {
            label: self.label.clone(),
            pid: self.pid,
            entries: self.entries.iter().cloned().collect(),
        }
    }
}

struct WireTraceRing {
    max_sessions: usize,
    sessions: VecDeque<Arc<Mutex<SessionWireBuffer>>>,
}

impl WireTraceRing {
    fn new(max_sessions: usize) -> Self {
        Self {
            max_sessions: max_sessions.max(1),
            sessions: VecDeque::with_capacity(max_sessions),
        }
    }

    fn register(&mut self, label: &str, pid: u32) -> Arc<Mutex<SessionWireBuffer>> {
        let buf = Arc::new(Mutex::new(SessionWireBuffer::new(label.to_owned(), pid)));
        if self.sessions.len() >= self.max_sessions {
            self.sessions.pop_front();
        }
        self.sessions.push_back(buf.clone());
        buf
    }

    fn snapshots(&self) -> Vec<WireTraceSnapshot> {
        self.sessions.iter().map(|s| s.lock().snapshot()).collect()
    }
}

static WIRE_RING: std::sync::OnceLock<Mutex<WireTraceRing>> = std::sync::OnceLock::new();

fn wire_ring() -> &'static Mutex<WireTraceRing> {
    WIRE_RING.get_or_init(|| Mutex::new(WireTraceRing::new(MAX_WIRE_TRACE_SESSIONS)))
}

/// Returns bounded, redacted wire-traffic snapshots for the most recent oar sessions
/// (enabled by default for diagnostic bundles even without `VIBEVALLEY_AGENTS_TRACE`).
pub fn recent_wire_traces() -> Vec<WireTraceSnapshot> {
    wire_ring().lock().snapshots()
}

/// Raw wire capture for debugging and diagnostics: always records into a bounded
/// in-memory ring of the last [`MAX_WIRE_TRACE_SESSIONS`] sessions (redacted via
/// `vibevalley_kit::core::secret::global_redactor`), and when `VIBEVALLEY_AGENTS_TRACE=<dir>`
/// is set also appends to `<dir>/<label>-<pid>.jsonl`.
pub(crate) struct Trace {
    file: Option<Mutex<File>>,
    ring_slot: Arc<Mutex<SessionWireBuffer>>,
    trace_id: Option<String>,
}

impl Trace {
    fn open(label: &str, pid: u32, trace_id: Option<String>) -> Self {
        let file = std::env::var_os("VIBEVALLEY_AGENTS_TRACE").and_then(|dir| {
            let dir = PathBuf::from(dir);
            std::fs::create_dir_all(&dir).ok()?;
            File::create(dir.join(format!("{}-{pid}.jsonl", label.replace([':', '/'], "-")))).ok()
        });
        let ring_slot = wire_ring().lock().register(label, pid);
        Self {
            file: file.map(Mutex::new),
            ring_slot,
            trace_id: crate::voyage::normalize_trace_id(trace_id),
        }
    }

    pub(crate) fn log(&self, direction: &str, line: &str) {
        let mut count = 0u32;
        let clean = vibevalley_kit::core::secret::global_redactor().redact_str(line, &mut count);
        self.ring_slot.lock().push(direction, clean);
        if let Some(file) = &self.file {
            let parsed = serde_json::from_str::<serde_json::Value>(line).unwrap_or_else(|_| json!(line));
            let mut file = file.lock();
            if let Some(trace_id) = &self.trace_id {
                let _ = writeln!(file, "{}", json!({ "dir": direction, "traceId": trace_id, "line": parsed }));
            } else {
                let _ = writeln!(file, "{}", json!({ "dir": direction, "line": parsed }));
            }
        }
    }
}

pub(crate) struct Spawn<'a> {
    pub label: &'a str,
    pub binary: &'a Path,
    pub args: Vec<String>,
    pub cwd: &'a Path,
    pub env: &'a [(String, String)],
    pub options: Option<&'a crate::SessionOptions>,
    pub env_remove: &'a [&'a str],
}

struct LineChildInner {
    stdin: AsyncMutex<Option<ChildStdin>>,
    stderr_tail: Mutex<VecDeque<String>>,
    exit_status: Mutex<Option<ExitStatus>>,
    pid: u32,
    exited: AtomicBool,
    killed: AtomicBool,
    kill_notify: Notify,
    exit_rx: watch::Receiver<Option<Option<ExitStatus>>>,
    tasks: vibevalley_kit::task::TaskGroup,
}

impl LineChildInner {
    fn stderr_text(&self) -> String {
        let tail = self.stderr_tail.lock();
        tail.iter().cloned().collect::<Vec<_>>().join("\n")
    }

    fn signal_kill(&self) {
        if let Some(pgid) = pgid_of(self.pid) {
            let _ = killpg(pgid, Signal::SIGTERM);
        }
        if let Ok(mut stdin) = self.stdin.try_lock() {
            stdin.take();
        }
        self.kill_notify.notify_one();
    }
}

/// A child process spoken to in lines, driven by `tokio::process` on the shared
/// async runtime. `on_exit` runs exactly once, after the last stdout line.
/// Dropping the last `Arc<LineChild>` triggers graceful PGID cleanup so no
/// orphan subprocesses survive crashes or aborts.
pub(crate) struct LineChild {
    inner: Arc<LineChildInner>,
    pub(crate) trace: Arc<Trace>,
}

impl Drop for LineChild {
    fn drop(&mut self) {
        if !self.inner.exited.load(Ordering::SeqCst) && !self.inner.killed.swap(true, Ordering::SeqCst) {
            self.inner.signal_kill();
        }
    }
}

impl LineChild {
    pub(crate) fn pid(&self) -> u32 {
        self.inner.pid
    }

    pub(crate) fn spawn<FL, FE>(
        spec: Spawn<'_>,
        mut on_line: impl FnMut(String) -> FL + Send + 'static,
        on_exit: impl FnOnce(Option<i32>, String) -> FE + Send + 'static,
    ) -> Result<Arc<Self>>
    where
        FL: std::future::Future<Output = ()> + Send + 'static,
        FE: std::future::Future<Output = ()> + Send + 'static,
    {
        let mut command = Command::new(spec.binary);
        #[allow(clippy::disallowed_methods, reason = "oar::process owns subprocess process-group isolation")]
        command
            .args(&spec.args)
            .current_dir(spec.cwd)
            .env("PATH", child_path())
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            // Its own group, so stopping it reaches the tools it started.
            .process_group(0)
            .kill_on_drop(true);
        if let Some(opts) = spec.options {
            if let Some(base) = &opts.base_env {
                command.env_clear().envs(base.iter().map(|(k, v)| (k, v)));
            }
            for name in &opts.unset_env {
                command.env_remove(name);
            }
        }
        for name in spec.env_remove {
            command.env_remove(name);
        }
        for (name, value) in spec.env {
            command.env(name, value);
        }

        let rt = vibevalley_kit::rt::current_or_global_handle();
        // Enter the active Tokio runtime so `tokio::process::Command` registers its pipes and SIGCHLD driver.
        let mut child = {
            let _enter = rt.enter();
            command
                .spawn()
                .map_err(|e| AgentError::NotAvailable(format!("cannot start {}: {e}", spec.binary.display())))?
        };
        let pid = child.id().ok_or_else(|| AgentError::Io("spawned child has no pid".into()))?;
        let stdin = child.stdin.take();
        let stdout = child.stdout.take().ok_or_else(|| AgentError::Io("child has no stdout".into()))?;
        let stderr = child.stderr.take();
        let trace_id = spec.options.and_then(|o| o.trace_id.clone());
        let trace = Arc::new(Trace::open(spec.label, pid, trace_id.clone()));
        tracing::info!(label = spec.label, pid, trace_id = trace_id.as_deref().unwrap_or(""), "oar.child.spawned");
        let (exit_tx, exit_rx) = watch::channel(None);
        let (stdout_eof_tx, stdout_eof_rx) = oneshot::channel::<()>();

        let inner = Arc::new(LineChildInner {
            stdin: AsyncMutex::new(stdin),
            stderr_tail: Mutex::new(VecDeque::new()),
            exit_status: Mutex::new(None),
            pid,
            exited: AtomicBool::new(false),
            killed: AtomicBool::new(false),
            kill_notify: Notify::new(),
            exit_rx,
            tasks: vibevalley_kit::task::TaskGroup::new(),
        });

        let this = Arc::new(Self {
            inner: inner.clone(),
            trace: trace.clone(),
        });

        // Task A: exclusively owns `Child` and reaps the process group on exit, kill, or stdout EOF.
        let reaper_inner = inner.clone();
        inner.tasks.spawn_named("oar.child.reaper", async move {
            let status = tokio::select! {
                res = child.wait() => {
                    let status = res.ok();
                    if reaper_inner.killed.load(Ordering::SeqCst)
                        && let Some(pgid) = pgid_of(pid)
                        && killpg(pgid, None) != Err(Errno::ESRCH)
                    {
                        vibevalley_kit::task::sleep(GRANDCHILD_SETTLE).await;
                        if killpg(pgid, None) != Err(Errno::ESRCH) {
                            let _ = killpg(pgid, Signal::SIGKILL);
                        }
                    }
                    status
                }
                _ = reaper_inner.kill_notify.notified() => {
                    let status = reap_process_group(&mut child, pid, KILL_GRACE).await;
                    reaper_inner.stdin.lock().await.take();
                    status
                }
                _ = stdout_eof_rx => {
                    // stdout closed: wait for natural exit, an explicit kill, or a 5s grace cutoff.
                    tokio::select! {
                        res = child.wait() => res.ok(),
                        _ = reaper_inner.kill_notify.notified() => {
                            let status = reap_process_group(&mut child, pid, KILL_GRACE).await;
                            reaper_inner.stdin.lock().await.take();
                            status
                        }
                        _ = vibevalley_kit::task::sleep(STDOUT_EOF_EXIT_GRACE) => {
                            let status = reap_process_group(&mut child, pid, Duration::from_millis(500)).await;
                            reaper_inner.stdin.lock().await.take();
                            status
                        }
                    }
                }
            };
            *reaper_inner.exit_status.lock() = status;
            reaper_inner.exited.store(true, Ordering::SeqCst);
            let _ = exit_tx.send(Some(status));
        });

        // Task B: captures the rolling 40-line stderr tail asynchronously.
        let stderr_task = stderr.map(|stderr| {
            let stderr_inner = inner.clone();
            inner.tasks.spawn_named("oar.child.stderr", async move {
                let mut lines = BufReader::new(stderr).lines();
                while let Ok(Some(line)) = lines.next_line().await {
                    let mut tail = stderr_inner.stderr_tail.lock();
                    if tail.len() == 40 {
                        tail.pop_front();
                    }
                    tail.push_back(line);
                }
            })
        });

        // Task C: streams stdout lines into `on_line`, then waits for exit + stderr before `on_exit`.
        let reader_inner = inner.clone();
        inner.tasks.spawn_named("oar.child.stdout", async move {
            let mut lines = BufReader::new(stdout);
            let mut buffer = Vec::new();
            loop {
                buffer.clear();
                match lines.read_until(b'\n', &mut buffer).await {
                    Ok(0) | Err(_) => break,
                    Ok(_) => {
                        let line = String::from_utf8_lossy(&buffer);
                        let line = line.trim();
                        if !line.is_empty() {
                            trace.log("recv", line);
                            on_line(line.to_owned()).await;
                        }
                    }
                }
            }
            let _ = stdout_eof_tx.send(());
            let mut wait_rx = reader_inner.exit_rx.clone();
            let status = wait_rx.wait_for(Option::is_some).await.ok().and_then(|v| *v).flatten();
            if let Some(task) = stderr_task {
                let _ = task.await;
            }
            let stderr_text = reader_inner.stderr_text();
            on_exit(status.and_then(|s| s.code()), stderr_text).await;
        });

        Ok(this)
    }

    pub(crate) async fn write_line(&self, line: &str) -> Result<()> {
        let mut stdin = self.inner.stdin.lock().await;
        let Some(pipe) = stdin.as_mut() else {
            return Err(AgentError::Io("the runtime's stdin is closed".into()));
        };
        self.trace.log("send", line);
        pipe.write_all(line.as_bytes())
            .await
            .map_err(|e| AgentError::Io(format!("write to runtime failed: {e}")))?;
        pipe.write_all(b"\n")
            .await
            .map_err(|e| AgentError::Io(format!("write to runtime failed: {e}")))?;
        pipe.flush().await.map_err(|e| AgentError::Io(format!("write to runtime failed: {e}")))
    }

    pub(crate) async fn write_json(&self, value: &serde_json::Value) -> Result<()> {
        self.write_line(&value.to_string()).await
    }

    pub(crate) fn stderr_text(&self) -> String {
        self.inner.stderr_text()
    }

    /// The group may outlive its leader while a tool still has our pipes open.
    pub(crate) fn status(&self) -> Option<(i32, String)> {
        use std::os::unix::process::ExitStatusExt;
        let status = (*self.inner.exit_status.lock())?;
        let signal = status.signal().unwrap_or(0);
        let reason = match signal {
            0 => String::new(),
            2 => "interrupt".into(),
            9 => "killed".into(),
            15 => "terminated".into(),
            n => nix::sys::signal::Signal::try_from(n).map_or_else(|_| format!("signal {n}"), |s| s.as_str().to_string()),
        };
        Some((status.code().unwrap_or(128 + signal), reason))
    }

    /// Non-blocking signal to start PGID termination (for `Drop` paths).
    pub(crate) fn signal_kill(&self) {
        if !self.inner.killed.swap(true, Ordering::SeqCst) {
            self.inner.signal_kill();
        }
    }

    pub(crate) async fn kill(self: &Arc<Self>) {
        if !self.inner.killed.swap(true, Ordering::SeqCst) {
            self.inner.signal_kill();
        }
        let mut rx = self.inner.exit_rx.clone();
        let _ = rx.wait_for(Option::is_some).await;
    }
}

#[cfg(test)]
mod tests {
    use tokio::sync::mpsc;

    use super::*;

    async fn wait_until_dead(pid: i32, timeout: Duration) {
        vibevalley_kit::task::timeout(timeout, async {
            while nix::sys::signal::kill(Pid::from_raw(pid), None) != Err(Errno::ESRCH) {
                vibevalley_kit::task::sleep(Duration::from_millis(10)).await;
            }
        })
        .await
        .unwrap_or_else(|_| panic!("process {pid} still alive after {timeout:?}"));
    }

    #[tokio::test]
    async fn line_child_streams_lines_stderr_and_exit_status() {
        let (line_tx, mut line_rx) = mpsc::unbounded_channel();
        let (exit_tx, exit_rx) = oneshot::channel();
        let child = LineChild::spawn(
            Spawn {
                label: "test-stream",
                binary: Path::new("/bin/sh"),
                args: vec!["-c".into(), "echo first; echo errline >&2; echo second; exit 7".into()],
                cwd: Path::new("/tmp"),
                env: &[],
                options: None,
                env_remove: &[],
            },
            move |line| {
                let line_tx = line_tx.clone();
                async move {
                    let _ = line_tx.send(line);
                }
            },
            move |code, stderr| async move {
                let _ = exit_tx.send((code, stderr));
            },
        )
        .unwrap();

        let (code, stderr) = vibevalley_kit::task::timeout(Duration::from_secs(5), exit_rx).await.unwrap().unwrap();
        let mut lines = Vec::new();
        while let Ok(line) = line_rx.try_recv() {
            lines.push(line);
        }
        assert_eq!(lines, vec!["first", "second"]);
        assert_eq!(code, Some(7));
        assert!(stderr.contains("errline"), "{stderr}");
        assert_eq!(child.status(), Some((7, String::new())));
    }

    #[tokio::test]
    async fn line_child_kill_and_drop_reap_grandchild_process_groups() {
        // Explicit kill() reaps a grandchild even when SIGTERM is ignored by the shell.
        let (pid_tx, mut pid_rx) = mpsc::unbounded_channel();
        let child = LineChild::spawn(
            Spawn {
                label: "test-kill-pgid",
                binary: Path::new("/bin/sh"),
                args: vec!["-c".into(), "sleep 30 & echo $!; wait".into()],
                cwd: Path::new("/tmp"),
                env: &[],
                options: None,
                env_remove: &[],
            },
            move |line| {
                let pid_tx = pid_tx.clone();
                async move {
                    if let Ok(pid) = line.parse::<i32>() {
                        let _ = pid_tx.send(pid);
                    }
                }
            },
            |_, _| async {},
        )
        .unwrap();
        let grandchild_pid = vibevalley_kit::task::timeout(Duration::from_secs(5), pid_rx.recv()).await.unwrap().unwrap();
        child.kill().await;
        wait_until_dead(grandchild_pid, Duration::from_secs(2)).await;

        // Dropping the last Arc<LineChild> without calling kill() also reaps the process group.
        let (drop_tx, mut drop_rx) = mpsc::unbounded_channel();
        let orphan = LineChild::spawn(
            Spawn {
                label: "test-drop-pgid",
                binary: Path::new("/bin/sh"),
                args: vec!["-c".into(), "sleep 30 & echo $!; wait".into()],
                cwd: Path::new("/tmp"),
                env: &[],
                options: None,
                env_remove: &[],
            },
            move |line| {
                let drop_tx = drop_tx.clone();
                async move {
                    if let Ok(pid) = line.parse::<i32>() {
                        let _ = drop_tx.send(pid);
                    }
                }
            },
            |_, _| async {},
        )
        .unwrap();
        let orphan_grandchild = vibevalley_kit::task::timeout(Duration::from_secs(5), drop_rx.recv()).await.unwrap().unwrap();
        drop(orphan);
        wait_until_dead(orphan_grandchild, Duration::from_secs(4)).await;
    }

    #[tokio::test]
    async fn run_capture_streams_times_out_and_reaps_process_group() {
        let dir = tempfile::tempdir().unwrap();
        let pid_file = dir.path().join("probe.pid");
        let script = format!("sleep 30 & echo $! > {}; wait", pid_file.display());
        let res = run_capture_streams(Path::new("/bin/sh"), &["-c", &script], Duration::from_millis(150), true).await;
        assert!(res.is_none());
        if let Ok(raw) = std::fs::read_to_string(&pid_file)
            && let Ok(pid) = raw.trim().parse::<i32>()
        {
            wait_until_dead(pid, Duration::from_secs(2)).await;
        }
    }

    #[tokio::test]
    async fn run_output_with_timeout_captures_truncates_and_reaps_pgid() {
        let mut ok_cmd = Command::new("/bin/sh");
        ok_cmd.args(["-c", "printf 'hello-out'; printf 'hello-err' >&2; exit 3"]);
        let out = run_output_with_timeout(ok_cmd, Duration::from_secs(5), None).await.unwrap();
        assert!(!out.timed_out);
        assert!(!out.success());
        assert_eq!(out.code(), Some(3));
        assert_eq!(out.stdout_lossy(), "hello-out");
        assert_eq!(out.stderr_lossy(), "hello-err");

        let mut trunc_cmd = Command::new("/bin/sh");
        trunc_cmd.args(["-c", "printf '0123456789abcdef'"]);
        let trunc = run_output_with_timeout(trunc_cmd, Duration::from_secs(5), Some(6)).await.unwrap();
        assert!(trunc.success());
        assert!(trunc.stdout_truncated);
        assert_eq!(trunc.stdout_lossy(), "012345\n[truncated]");

        let dir = tempfile::tempdir().unwrap();
        let pid_file = dir.path().join("child.pid");
        let mut timeout_cmd = Command::new("/bin/sh");
        timeout_cmd.args(["-c", &format!("echo partial; sleep 30 & echo $! > {}; wait", pid_file.display())]);
        let timed = run_output_with_timeout(timeout_cmd, Duration::from_millis(150), Some(1024)).await.unwrap();
        assert!(timed.timed_out);
        assert!(!timed.success());
        assert!(timed.stdout_lossy().contains("partial"), "{}", timed.stdout_lossy());
        if let Ok(raw) = std::fs::read_to_string(&pid_file)
            && let Ok(pid) = raw.trim().parse::<i32>()
        {
            wait_until_dead(pid, Duration::from_secs(2)).await;
        }

        let missing = run_output_with_timeout(Command::new("/definitely/missing/vibevalley-binary"), Duration::from_secs(1), None)
            .await
            .unwrap_err();
        assert_eq!(missing.kind(), std::io::ErrorKind::NotFound);
    }

    #[tokio::test(start_paused = true)]
    async fn abort_watchdog_kills_after_grace_and_marks_exit_aborted() {
        let wall = std::time::Instant::now();
        let core = SessionCore::new("claude", "wd-timeout", None);
        let mut events = core.subscribe(true);
        core.begin_turn("slow work").unwrap();

        let watchdog = AbortWatchdog::new();
        let killed = Arc::new(AtomicBool::new(false));
        let killed_flag = Arc::clone(&killed);
        let handle = watchdog.arm_with(Duration::from_secs(10), core.clone(), async move {
            killed_flag.store(true, Ordering::SeqCst);
        });

        tokio::time::advance(Duration::from_secs(9)).await;
        tokio::task::yield_now().await;
        assert!(!killed.load(Ordering::SeqCst), "watchdog fired before grace elapsed");

        tokio::time::advance(Duration::from_secs(1)).await;
        handle.await.unwrap();
        assert!(killed.load(Ordering::SeqCst), "watchdog should fire once grace expires");

        watchdog.finish_on_exit(&core, "process exited with status 143".into());
        let mut collected = Vec::new();
        while let Ok(ev) = events.try_recv() {
            collected.push(ev);
        }
        assert!(
            collected.iter().any(|e| matches!(
                e.kind,
                EventKind::TurnFinished {
                    reason: StopReason::Aborted,
                    ..
                }
            )),
            "expected Aborted TurnFinished, got: {collected:?}"
        );
        assert!(
            !collected.iter().any(|e| matches!(e.kind, EventKind::Error { .. })),
            "abort-killed exit should not emit Error: {collected:?}"
        );
        assert!(
            collected.iter().any(|e| matches!(e.kind, EventKind::SessionEnded)),
            "expected SessionEnded, got: {collected:?}"
        );
        assert!(wall.elapsed() < Duration::from_secs(1), "virtual clock took {:?}", wall.elapsed());
    }

    #[tokio::test(start_paused = true)]
    async fn abort_watchdog_disarms_when_turn_finishes_within_grace() {
        let wall = std::time::Instant::now();
        let core = SessionCore::new("codex", "wd-disarm", None);
        let mut events = core.subscribe(true);
        core.begin_turn("interruptible work").unwrap();

        let watchdog = AbortWatchdog::new();
        let killed = Arc::new(AtomicBool::new(false));
        let killed_flag = Arc::clone(&killed);
        let handle = watchdog.arm_with(Duration::from_secs(10), core.clone(), async move {
            killed_flag.store(true, Ordering::SeqCst);
        });

        tokio::time::advance(Duration::from_secs(4)).await;
        tokio::task::yield_now().await;
        watchdog.on_turn_finished();
        core.emit_root(EventKind::TurnFinished {
            reason: StopReason::Aborted,
            usage: Usage::default(),
        });

        handle.await.unwrap();
        tokio::time::advance(Duration::from_secs(20)).await;
        tokio::task::yield_now().await;
        assert!(!killed.load(Ordering::SeqCst), "disarmed watchdog must not kill child");

        watchdog.finish_on_exit(&core, "unexpected crash".into());
        let mut collected = Vec::new();
        while let Ok(ev) = events.try_recv() {
            collected.push(ev);
        }
        assert!(
            collected
                .iter()
                .any(|e| matches!(&e.kind, EventKind::Error { message, .. } if message == "unexpected crash")),
            "non-abort-killed exit should emit Error: {collected:?}"
        );
        assert!(wall.elapsed() < Duration::from_secs(1), "virtual clock took {:?}", wall.elapsed());
    }

    #[test]
    fn wire_trace_ring_captures_bounded_redacted_sessions_by_default() {
        let mut ring = WireTraceRing::new(2);
        let s1 = ring.register("claude", 101);
        s1.lock().push("send", "hello-1".into());
        let s2 = ring.register("codex", 102);
        s2.lock().push("recv", "hello-2".into());
        let s3 = ring.register("acp", 103);
        s3.lock().push("send", "hello-3".into());

        let snaps = ring.snapshots();
        assert_eq!(snaps.len(), 2);
        assert_eq!(snaps[0].pid, 102);
        assert_eq!(snaps[1].pid, 103);

        // Verify Trace::open + Trace::log writes redacted lines into the global ring by default.
        let trace = Trace::open("test-wire-redact", 99999, None);
        trace.log("send", r#"{"apiKey":"sk-fake-wire-secret-1234"}"#);
        let global = recent_wire_traces();
        let entry = global
            .iter()
            .find(|s| s.label == "test-wire-redact" && s.pid == 99999)
            .expect("wire trace session recorded by default");
        let text = &entry.entries.last().expect("entry").line;
        assert!(text.contains("[REDACTED]"), "expected redaction in: {text}");
        assert!(!text.contains("sk-fake-wire-secret-1234"), "secret leaked: {text}");
    }
}
