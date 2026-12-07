//! Pure OS PTY process management (`v-pty`):
//! - PTY open/resize/read/write with bounded backpressure ([`Pty`], [`Budget`])
//! - Login shell command builder ([`command::CommandBuilder`])
//! - Isolated shell history environment ([`history`])
//! - Declarative scoped terminal hooks & PATH shims ([`hooks`])
//! - Two-stage graceful teardown (`SIGINT` -> `SIGHUP` -> `SIGKILL`) ([`shutdown`])
//! - Foreground process group & CWD inspection ([`foreground_pgid`], [`process_cwd`])
//!
//! Zero VT state machine or `alacritty_terminal` dependencies.

pub mod command;
pub mod history;
pub mod hooks;
pub mod pty;
pub mod shutdown;

use std::path::PathBuf;

pub use hooks::{
    ActiveHookInfo, BuiltinHookPreset, HookBadgeItem, HookSource, HookToggleAction, PathShimSpec, ResolvedTerminalHooks, TabHookOverrides, TerminalHookStatus,
    TerminalHookTemplate, TerminalHooksConfig, WorkspaceHookConfig, classify_hook_toggle_action, hook_badge_label, hook_names_csv,
};
pub use pty::{Budget, Pty, PtyEvent, foreground_pgid, process_cwd, signal, spawn};
pub use shutdown::{REAP_GRACE, ShutdownStage, force_kill, hangup};

#[derive(Debug, thiserror::Error)]
pub enum PtyError {
    #[error("failed to spawn pty: {0}")]
    Spawn(String),
}

pub type Result<T> = std::result::Result<T, PtyError>;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PtySize {
    pub cols: u16,
    pub rows: u16,
    pub cell_width_px: u16,
    pub cell_height_px: u16,
}

#[derive(Debug, Clone)]
pub struct PtySpawnOptions {
    pub cwd: PathBuf,
    /// `None` = the user's login shell.
    pub program: Option<String>,
    pub args: Vec<String>,
    pub env: Vec<(String, String)>,
    pub size: PtySize,
}
