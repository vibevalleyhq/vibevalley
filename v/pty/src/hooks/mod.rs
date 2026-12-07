//! Declarative, opt-in scoped terminal hooks (all OFF by default).
//!
//! Hooks inject environment variables, scoped `PATH` shims, and/or isolated
//! `ZDOTDIR` zsh snippets strictly into the spawned PTY for tabs/workspaces
//! that opt in. Global dotfiles (`~/.zshrc`, `~/.bashrc`), global `PATH`, and
//! external system terminals are never mutated.

mod config;
mod runtime;

pub const ENV_ACTIVE_HOOKS: &str = "VV_ACTIVE_HOOKS";
pub const ENV_TERM_HOOK_ZSH: &str = "VV_TERM_HOOK_ZSH";
pub const ENV_IDEGRAPH_HOOK: &str = "IDEGRAPH_HOOK";
pub const ENV_IDEGRAPH_SCOPED: &str = "IDEGRAPH_SCOPED";
pub const ENV_IDEGRAPH_WORKSPACE: &str = "IDEGRAPH_WORKSPACE";
pub const ENV_HOOK_IDEGRAPH: &str = "VV_HOOK_IDEGRAPH";
pub const ENV_HOOK_IDEGRAPH_ZSH: &str = "VV_HOOK_IDEGRAPH_ZSH";

pub use config::{
    ActiveHookInfo, BuiltinHookPreset, HookSource, PathShimSpec, ResolvedTerminalHooks, TabHookOverrides, TerminalHookTemplate, TerminalHooksConfig,
    WorkspaceHookConfig, is_reserved_env_key, is_valid_shim_name, normalize_hook_id, normalize_workspace_key,
};
pub use runtime::{HookRuntime, apply_pty_hooks};

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HookBadgeItem {
    pub id: String,
    pub label: String,
    pub source: HookSource,
}

impl From<&ActiveHookInfo> for HookBadgeItem {
    fn from(info: &ActiveHookInfo) -> Self {
        Self {
            id: info.id.clone(),
            label: info.label.clone(),
            source: info.source,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct TerminalHookStatus {
    pub active_hooks: Vec<HookBadgeItem>,
    pub desired_hooks: Vec<HookBadgeItem>,
    pub pending_restart: bool,
}

impl TerminalHookStatus {
    pub fn from_resolved(active: &ResolvedTerminalHooks, desired: &ResolvedTerminalHooks) -> Self {
        let active_hooks: Vec<HookBadgeItem> = active.active.iter().map(HookBadgeItem::from).collect();
        let desired_hooks: Vec<HookBadgeItem> = desired.active.iter().map(HookBadgeItem::from).collect();
        let pending_restart = active.templates != desired.templates || active.workspace_root != desired.workspace_root;
        Self {
            active_hooks,
            desired_hooks,
            pending_restart,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum HookToggleAction {
    RespawnNow,
    PendingRestart,
}

pub fn classify_hook_toggle_action(alive: bool, has_foreground_process: bool) -> HookToggleAction {
    if alive && has_foreground_process {
        HookToggleAction::PendingRestart
    } else {
        HookToggleAction::RespawnNow
    }
}

pub fn hook_badge_label(status: &TerminalHookStatus) -> Option<String> {
    let items = if !status.active_hooks.is_empty() {
        &status.active_hooks
    } else if status.pending_restart && !status.desired_hooks.is_empty() {
        &status.desired_hooks
    } else {
        return None;
    };
    let first = items.first()?;
    if items.len() == 1 {
        Some(first.label.clone())
    } else {
        Some(format!("{} +{}", first.label, items.len() - 1))
    }
}

pub fn hook_names_csv(items: &[HookBadgeItem]) -> String {
    items.iter().map(|i| i.label.as_str()).collect::<Vec<_>>().join(", ")
}
