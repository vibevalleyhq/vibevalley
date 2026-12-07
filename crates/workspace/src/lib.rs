//! UI-independent workbench state: open projects and their per-session 2-pane
//! layouts, the registry that keeps terminal sessions alive across switches,
//! and save/restore through `vibevalley-store`.
//!
//! Nothing here depends on GPUI. Plain state types (`Workspace`, `Layout`)
//! never block; persistence and terminal shutdown helpers are async on Tokio.

pub mod layout;
pub mod persist;
pub mod store;
pub mod util;
pub mod workspace;

#[cfg(test)]
mod testing;

pub use layout::{
    DEFAULT_SPLIT_RATIO, DiffSpec, Layout, MAX_SPLIT_RATIO, MIN_SPLIT_RATIO, PaneFocus, PaneKind, SessionWorkspace, Tab, TabHookOverrides, TabId, TabLocation,
    TerminalLink,
};
pub use persist::{Persistence, TERMINAL_HOOKS_SETTINGS_KEY, load_terminal_hooks, save_terminal_hooks};
pub use store::{Project, ProjectId, SavedTerminal, Store, StoreError};
pub use v_term::TerminalHooksConfig;
pub use workspace::{
    LoadedProject, OpenProject, RestoreCommand, SaveJob, TerminalEntry, TerminalHandle, Workspace, load_all, load_project, prune_missing_projects,
    restore_command,
};
