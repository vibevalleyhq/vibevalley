//! Encapsulated GPUI terminal component backed by `v-term`.

mod element;
mod keys;
mod pointer;
mod preview;
mod status;
mod view;

#[cfg(test)]
mod tests;

#[cfg(test)]
pub use element::Geometry;
pub use element::prewarm_installed_fonts;
pub use status::{
    HookToggleAction, RunningState, SpawnSpec, TerminalEvent, TerminalHookStatus, TerminalStatus, agent_display_name, classify_hook_toggle_action,
    hook_badge_label, hook_badge_tooltip, hook_names_csv,
};
pub use view::TerminalView;

gpui::actions!(terminal, [Copy, Paste, Clear, ScrollPageUp, ScrollPageDown, ScrollToBottom]);
