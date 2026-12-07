use std::path::PathBuf;
use std::sync::Arc;

use v_term::{LinkMatch, LinkTarget, ResolvedTerminalHooks, Row, TermSession};

pub use v_term::status::{
    ACTIVE_OUTPUT_WINDOW, AgentTurnTracker, HookToggleAction, RunningState, TerminalHookStatus, TerminalStatus, agent_display_name, classify_busy_label,
    classify_hook_toggle_action, classify_terminal_status, coalesce_term_events, hook_badge_label, hook_names_csv, looks_like_shell_prompt,
};
#[cfg(test)]
pub(super) use v_term::status::{HookBadgeItem, detect_agent_token, detect_inline_agent};

pub fn hook_badge_tooltip(status: &TerminalHookStatus) -> String {
    if status.pending_restart {
        let names = if status.desired_hooks.is_empty() {
            crate::kit::strings::tr("desktop.terminal.hooks.sourceOff", "Off")
        } else {
            hook_names_csv(&status.desired_hooks)
        };
        let tmpl = crate::kit::strings::tr("desktop.terminal.hooks.tooltipPending", "Hooks (restart to apply): {hooks}");
        return tmpl.replace("{hooks}", &names);
    }
    if status.active_hooks.is_empty() {
        crate::kit::strings::tr("desktop.terminal.hooks.tooltipOff", "Terminal hooks: Off")
    } else {
        let names = hook_names_csv(&status.active_hooks);
        let tmpl = crate::kit::strings::tr("desktop.terminal.hooks.tooltipActive", "Active hooks: {hooks}");
        tmpl.replace("{hooks}", &names)
    }
}

#[derive(Debug, Clone)]
pub struct SpawnSpec {
    pub cwd: PathBuf,
    /// Owning workspace project root, used as fallback when resolving relative links.
    pub project_root: Option<PathBuf>,
    pub title: Option<String>,
    pub program: Option<String>,
    pub args: Vec<String>,
    pub env: Vec<(String, String)>,
    /// Saved output shown above the new shell's prompt (a restored terminal).
    pub history: Option<String>,
    /// Resolved scoped hooks to inject into this terminal's PTY (empty = zero overhead).
    pub hooks: ResolvedTerminalHooks,
}

impl SpawnSpec {
    pub fn shell(cwd: PathBuf) -> Self {
        SpawnSpec {
            cwd,
            project_root: None,
            title: None,
            program: None,
            args: Vec::new(),
            env: Vec::new(),
            history: None,
            hooks: ResolvedTerminalHooks::default(),
        }
    }
}

#[derive(Debug, Clone)]
pub enum TerminalEvent {
    /// The session exists now; the registry can adopt it.
    Spawned,
    SpawnFailed(String),
    TitleChanged,
    Bell,
    CommandFinished,
    /// An interactive coding agent finished a turn and settled back to its prompt.
    AgentTurnFinished {
        agent: String,
        label: String,
    },
    Exited,
    OpenLink(LinkTarget),
}

pub(super) enum Input {
    Key(v_term::KeyInput),
    Text(String),
    Paste(String),
}

impl Input {
    pub(super) fn is_submit(&self) -> bool {
        match self {
            Input::Key(key) => matches!(key.key, v_term::Key::Enter) && !key.mods.shift && !key.mods.alt,
            Input::Text(text) | Input::Paste(text) => text.contains('\n') || text.contains('\r'),
        }
    }

    pub(super) fn deliver(self, session: &TermSession) {
        session.scroll_to_bottom();
        match self {
            Input::Key(key) => {
                session.selection_clear();
                session.send_key(key);
            }
            Input::Text(text) => session.send_text(&text),
            Input::Paste(text) => session.paste(&text),
        }
    }
}

pub(super) enum State {
    /// Waiting for the first layout, which decides the grid size.
    Unsized,
    Spawning,
    Running(TermSession),
    Failed(String),
}

pub(super) struct HoveredLink {
    pub(super) link: LinkMatch,
    pub(super) snapshot_seq: u64,
    /// Rows that produced `link`, checked via `Arc::ptr_eq` on `Dirty` to drop
    /// stale underlines without running link resolution during output bursts.
    pub(super) row_refs: Vec<(u16, Arc<Row>)>,
}
