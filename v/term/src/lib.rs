//! Terminal session orchestrator (`v-term`): composes [`v_pty`] (OS PTY,
//! process reaping, shell history & scoped hooks) with [`v_term_vt`] (pure VT
//! state machine, snapshots, ANSI input encoding, OSC marks, links, and status/title
//! heuristics) into the [`TermSession`] façade.
//!
//! CONTRACT: the items in this file are the public API other crates compile
//! against. The owner may add items; do not rename or remove existing ones.

use std::os::fd::AsRawFd;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::Ordering;

#[cfg(test)]
mod history_tests;
#[cfg(test)]
mod hooks_tests;
mod session;

pub use v_pty::history;
pub use v_pty::hooks;
pub use v_term_vt::links;
pub use v_term_vt::title;

pub mod status {
    pub use v_pty::hooks::{HookBadgeItem, HookToggleAction, TerminalHookStatus, classify_hook_toggle_action, hook_badge_label, hook_names_csv};
    pub use v_term_vt::status::*;
}

pub use v_pty::{
    ActiveHookInfo, BuiltinHookPreset, HookSource, PathShimSpec, ResolvedTerminalHooks, TabHookOverrides, TerminalHookTemplate, TerminalHooksConfig,
    WorkspaceHookConfig,
};
pub use v_term_vt::{
    CellStyle, CommandBlock, Cursor, CursorShape, Key, KeyInput, LinkMatch, LinkResolveContext, LinkSpan, LinkTarget, Mods, MouseButton, MouseInput, MouseKind,
    Point, Rgb, Row, Run, SelectionMode, Snapshot, TermEvent, TermSize, Theme, link_at, link_at_rows, link_at_rows_with, link_at_with,
};

use session::{Msg, Shared};

#[derive(Debug, thiserror::Error)]
pub enum TermError {
    #[error("failed to spawn pty: {0}")]
    Spawn(String),
    #[error("terminal backend error: {0}")]
    Backend(String),
    #[error("session has exited")]
    Exited,
}

impl From<v_pty::PtyError> for TermError {
    fn from(err: v_pty::PtyError) -> Self {
        match err {
            v_pty::PtyError::Spawn(msg) => Self::Spawn(msg),
        }
    }
}

pub type Result<T> = std::result::Result<T, TermError>;

#[derive(Debug, Clone)]
pub struct SpawnOptions {
    pub cwd: PathBuf,
    /// `None` = the user's login shell.
    pub program: Option<String>,
    pub args: Vec<String>,
    pub env: Vec<(String, String)>,
    pub size: TermSize,
    pub scrollback_lines: usize,
    pub theme: Theme,
}

pub(crate) fn to_pty_size(size: TermSize) -> v_pty::PtySize {
    v_pty::PtySize {
        cols: size.cols,
        rows: size.rows,
        cell_width_px: size.cell_width_px,
        cell_height_px: size.cell_height_px,
    }
}

/// Handle to a running terminal session. All methods are non-blocking: they
/// post a message to the session thread.
#[derive(Clone)]
pub struct TermSession {
    inner: Arc<Inner>,
}

struct Inner {
    tx: std::sync::Mutex<std::sync::mpsc::Sender<Msg>>,
    done: std::sync::Mutex<std::sync::mpsc::Receiver<()>>,
    shared: Arc<Shared>,
}

impl Drop for Inner {
    fn drop(&mut self) {
        if let Ok(tx) = self.tx.lock() {
            let _ = tx.send(Msg::Shutdown);
        }
    }
}

impl TermSession {
    /// Starts the PTY and the session thread. `on_event` is called on the
    /// session thread; it must be cheap and must not block.
    pub fn spawn(opts: SpawnOptions, on_event: impl Fn(TermEvent) + Send + 'static) -> Result<TermSession> {
        Self::spawn_with_hooks(opts, ResolvedTerminalHooks::default(), on_event)
    }

    /// Starts the PTY and the session thread with optional scoped hooks.
    pub fn spawn_with_hooks(opts: SpawnOptions, hooks: ResolvedTerminalHooks, on_event: impl Fn(TermEvent) + Send + 'static) -> Result<TermSession> {
        Self::spawn_with_history_and_hooks(opts, "", hooks, on_event)
    }

    /// Like `spawn`, but first writes `history` (plain text, `\n` line
    /// ends) into the terminal, so a restored session shows its earlier
    /// output above the new shell's prompt.
    pub fn spawn_with_history(opts: SpawnOptions, history: &str, on_event: impl Fn(TermEvent) + Send + 'static) -> Result<TermSession> {
        Self::spawn_with_history_and_hooks(opts, history, ResolvedTerminalHooks::default(), on_event)
    }

    /// Like `spawn_with_history`, additionally injecting scoped terminal hooks when non-empty.
    pub fn spawn_with_history_and_hooks(
        opts: SpawnOptions,
        history: &str,
        hooks: ResolvedTerminalHooks,
        on_event: impl Fn(TermEvent) + Send + 'static,
    ) -> Result<TermSession> {
        let (tx, rx) = std::sync::mpsc::channel();
        let (done_tx, done) = std::sync::mpsc::sync_channel(1);
        let pty_opts = v_pty::PtySpawnOptions {
            cwd: opts.cwd.clone(),
            program: opts.program.clone(),
            args: opts.args.clone(),
            env: opts.env.clone(),
            size: to_pty_size(opts.size),
        };
        let pty_tx = tx.clone();
        let (pty, master_fd) = v_pty::spawn(&pty_opts, &hooks, move |ev| {
            let msg = match ev {
                v_pty::PtyEvent::Data(bytes) => Msg::Pty(bytes),
                v_pty::PtyEvent::Eof => Msg::PtyEof,
                v_pty::PtyEvent::ChildExited(code) => Msg::ChildExited(code),
            };
            pty_tx.send(msg).is_ok()
        })?;
        let shared = Arc::new(Shared::new(opts.size, master_fd, pty.pid));
        let (ready_tx, ready_rx) = std::sync::mpsc::sync_channel(1);
        let thread_shared = shared.clone();
        let history = history.to_string();
        std::thread::Builder::new()
            .name("v-terminal".to_string())
            .spawn(move || {
                session::run_with_history(opts, &history, pty, thread_shared, rx, Box::new(on_event), ready_tx);
                let _ = done_tx.send(());
            })
            .map_err(|e| TermError::Spawn(e.to_string()))?;
        ready_rx
            .recv()
            .map_err(|_| TermError::Backend("session thread stopped during startup".into()))??;
        Ok(TermSession {
            inner: Arc::new(Inner {
                tx: std::sync::Mutex::new(tx),
                done: std::sync::Mutex::new(done),
                shared,
            }),
        })
    }

    fn post(&self, msg: Msg) {
        if let Ok(tx) = self.inner.tx.lock() {
            let _ = tx.send(msg);
        }
    }

    fn ask<T>(&self, msg: impl FnOnce(std::sync::mpsc::SyncSender<T>) -> Msg) -> Option<T> {
        let (tx, rx) = std::sync::mpsc::sync_channel(1);
        self.post(msg(tx));
        rx.recv().ok()
    }

    /// Latest snapshot. Cheap; safe to call every frame.
    pub fn snapshot(&self) -> Arc<Snapshot> {
        self.inner.shared.dirty_pending.store(false, Ordering::Release);
        self.inner.shared.snapshot.lock().unwrap_or_else(|e| e.into_inner()).clone()
    }

    pub fn send_key(&self, key: KeyInput) {
        self.post(Msg::Key(key));
    }

    /// Committed IME text or other plain typed text.
    pub fn send_text(&self, text: &str) {
        self.post(Msg::Text(text.to_string()));
    }

    /// Paste; uses bracketed paste when the program enabled it.
    pub fn paste(&self, text: &str) {
        self.post(Msg::Paste(text.to_string()));
    }

    /// Forwards to the program when it enabled mouse reporting.
    pub fn send_mouse(&self, mouse: MouseInput) {
        self.post(Msg::Mouse(mouse));
    }

    pub fn resize(&self, size: TermSize) {
        self.post(Msg::Resize(size));
    }

    /// Positive = towards older output. On the alternate screen (no
    /// scrollback) this sends cursor-key presses to the program instead,
    /// unless the program reads the mouse itself.
    pub fn scroll_lines(&self, delta: i32) {
        self.post(Msg::ScrollLines(delta));
    }

    pub fn scroll_to_bottom(&self) {
        self.post(Msg::ScrollToBottom);
    }

    pub fn selection_start(&self, at: Point, mode: SelectionMode) {
        self.post(Msg::SelectionStart(at, mode));
    }

    pub fn selection_extend(&self, at: Point) {
        self.post(Msg::SelectionExtend(at));
    }

    pub fn selection_clear(&self) {
        self.post(Msg::SelectionClear);
    }

    /// Blocking round-trip to the session thread.
    pub fn selection_text(&self) -> Option<String> {
        self.ask(Msg::SelectionText).flatten()
    }

    pub fn set_theme(&self, theme: Theme) {
        self.post(Msg::SetTheme(theme));
    }

    /// Whether Alt (macOS Option) acts as Meta, i.e. Alt+key sends ESC-prefixed
    /// input instead of the character the platform composed. Default: true.
    pub fn set_option_as_alt(&self, enabled: bool) {
        self.post(Msg::OptionAsAlt(enabled));
    }

    /// The directory the shell reported (OSC 7), else the working directory
    /// of the PTY's foreground process.
    pub fn cwd(&self) -> Option<PathBuf> {
        self.inner
            .shared
            .cwd
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .clone()
            .or_else(|| self.local_cwd())
    }

    /// Where a new local shell can start, even if the running program never sends OSC 7.
    pub fn local_cwd(&self) -> Option<PathBuf> {
        let shared = &self.inner.shared;
        let foreground = shared
            .master_fd
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .as_ref()
            .and_then(|fd| v_pty::foreground_pgid(fd.as_raw_fd()));
        foreground
            .and_then(v_pty::process_cwd)
            .or_else(|| self.is_alive().then_some(shared.shell_pid?).and_then(v_pty::process_cwd))
    }

    /// Plain text of the last `max_lines` lines of scrollback plus screen,
    /// used to persist and restore a session. Blocking round-trip.
    pub fn scrollback_text(&self, max_lines: usize) -> String {
        self.ask(|reply| Msg::ScrollbackText(max_lines, reply)).unwrap_or_default()
    }

    /// Plain-text output of a finished command block. Blocking round-trip.
    pub fn command_output(&self, block_id: u64) -> Option<String> {
        self.ask(|reply| Msg::CommandOutput(block_id, reply)).flatten()
    }

    /// True when something other than the shell is in the foreground.
    pub fn has_foreground_process(&self) -> bool {
        let shared = &self.inner.shared;
        if !self.is_alive() {
            return false;
        }
        let foreground = shared
            .master_fd
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .as_ref()
            .and_then(|fd| v_pty::foreground_pgid(fd.as_raw_fd()));
        matches!((foreground, shared.shell_pid), (Some(fg), Some(shell)) if fg != shell)
    }

    pub fn is_alive(&self) -> bool {
        self.inner.shared.alive.load(Ordering::Acquire)
    }

    pub fn kill(&self) {
        self.post(Msg::Kill);
    }

    /// Initiates graceful session shutdown without waiting for exit.
    pub fn begin_shutdown(&self) {
        self.post(Msg::Shutdown);
    }

    /// Waits up to `timeout` for a previously initiated shutdown to finish.
    pub fn wait_shutdown(&self, timeout: std::time::Duration) -> bool {
        let Ok(done) = self.inner.done.lock() else { return false };
        matches!(done.recv_timeout(timeout), Ok(()) | Err(std::sync::mpsc::RecvTimeoutError::Disconnected))
    }

    /// Stops the session thread, reaps its PTY child, and waits up to `timeout`
    /// for teardown to finish.
    pub fn shutdown_and_wait(&self, timeout: std::time::Duration) {
        self.begin_shutdown();
        let _ = self.wait_shutdown(timeout);
    }
}

#[cfg(test)]
mod shutdown_tests {
    use super::*;
    use std::time::Duration;

    #[test]
    fn shutdown_and_wait_reaps_child_and_marks_session_stopped() {
        let session = TermSession::spawn(
            SpawnOptions {
                cwd: std::env::temp_dir(),
                program: Some("/bin/sh".into()),
                args: vec!["-c".into(), "sleep 30".into()],
                env: Vec::new(),
                size: TermSize {
                    cols: 80,
                    rows: 24,
                    cell_width_px: 8,
                    cell_height_px: 16,
                },
                scrollback_lines: 100,
                theme: Theme {
                    foreground: Rgb(220, 220, 220),
                    background: Rgb(20, 20, 20),
                    cursor: Rgb(255, 255, 255),
                    selection: Rgb(60, 80, 120),
                    ansi: [Rgb(0, 0, 0); 16],
                },
            },
            |_| {},
        )
        .expect("spawn sleep session");
        assert!(session.is_alive());
        session.shutdown_and_wait(Duration::from_secs(3));
        assert!(!session.is_alive());
    }
}
