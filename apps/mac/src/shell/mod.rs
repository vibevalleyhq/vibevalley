//! The root view: projects on a rail, each with its layout of panes, a
//! hosted sidebar (rail, files, source control, agents), and the palette.
//!
//! All backend work runs on background threads (`Shell::bg`); results come
//! back to the UI thread and are pushed to the views as frames.

pub mod adapters;
mod host_bridge;
mod lifecycle;
mod menus;
pub mod overlays;
pub mod pane_entity;
mod pane_layout;
mod pane_menus;
mod panes;
mod projects;
mod render;
mod settings;
mod slots;
#[cfg(test)]
mod tests;
pub mod tray;

pub use menus::{Hide, HideOthers, Quit, ShowAll, bind_keys, update_menus};
pub use overlays::devtools_enabled;
pub use pane_layout::{numbered_titles, tab_title};
#[cfg(test)]
use slots::visible_pane_tabs;
pub use slots::{ActiveNativeSurface, ChatTabStatus, DioramaSlot, GitSummary, InspectorSlot, NativeRoute, Palette, PaneSlot, ProjectView, TerminalSlot};

use std::collections::{BTreeSet, HashMap};
use std::sync::Arc;

use gpui::{AnyWindowHandle, Entity, FocusHandle, Subscription};
use serde_json::Value;
use v_term::TermSession;
use v_vfs::FsChange;
use vibevalley_workspace::{ProjectId, Store, TabId, Workspace};

use crate::hosted::{HostedView, Panel};
use crate::platform::host::types::SplitBounds;

pub(super) const SETTINGS_KEY: &str = crate::platform::theme::SETTINGS_KEY;
pub(super) const ACTIVE_KEY: &str = "app.active_project";
pub(super) const SIDEBAR_MIN: f32 = 180.0;
pub(super) const SIDEBAR_MAX: f32 = 560.0;
pub(super) const INSPECTOR_MIN_VIEWPORT_WIDTH: f32 = 1040.0;

/// Project store, workspace layout, live terminal/pane slots, file watches, and git state.
pub struct WorkspaceProjects {
    pub store: Option<Arc<Store>>,
    pub(super) project_open: Option<gpui::Task<()>>,
    pub ws: Workspace<TermSession>,
    pub loaded: bool,
    pub(super) server_ready: bool,
    pub(super) workbench_ready: bool,
    pub(super) workbench_content_fallback: bool,
    pub(super) opening_finishing: bool,
    pub load_error: Option<String>,
    pub projects: HashMap<ProjectId, ProjectView>,
    /// Every project's branch and worktrees, read for the sidebar whether or
    /// not the project was opened (its full view is built on first open).
    pub git_summaries: HashMap<ProjectId, GitSummary>,
    pub terminals: HashMap<String, TerminalSlot>,
    pub(crate) terminal_notice: Option<String>,
    pub panes: HashMap<(ProjectId, TabId), PaneSlot>,
    pub chat_statuses: HashMap<(ProjectId, TabId), ChatTabStatus>,
    pub(super) latest_board: Option<Arc<vibevalley_protocol::BoardSlice>>,
    pub(super) latest_sessions: Option<Arc<vibevalley_protocol::SessionsSlice>>,
    pub(super) latest_inbox: Option<Arc<vibevalley_protocol::InboxSlice>>,
    pub chat_menu_group: Option<vibevalley_workspace::GroupId>,
    pub tab_list_menu_group: Option<vibevalley_workspace::GroupId>,
    pub tab_context_menu: Option<(vibevalley_workspace::GroupId, TabId, gpui::Point<gpui::Pixels>)>,
    pub tab_bar_scrolls: HashMap<vibevalley_workspace::GroupId, gpui::ScrollHandle>,
    pub terminal_hooks: v_term::TerminalHooksConfig,
    pub terminal_hooks_menu_group: Option<vibevalley_workspace::GroupId>,
    pub(super) save_pending: bool,
    pub(super) fs_tx: tokio::sync::mpsc::UnboundedSender<(ProjectId, Vec<FsChange>)>,
    pub(super) dir_refresh_pending: BTreeSet<ProjectId>,
    pub(super) git_refresh_pending: BTreeSet<ProjectId>,
    pub(super) summaries_gen: u64,
    pub(in crate::shell) pending_sidebar_topics: projects::SidebarTopics,
    pub(in crate::shell) sidebar_flush_scheduled: bool,
}

/// Hosted chrome surfaces, layout visibility/widths, active route, and drag/resize tracking.
pub struct HostChrome {
    pub main_window: AnyWindowHandle,
    pub sidebar: Entity<HostedView>,
    pub(super) sidebar_sub: Option<Subscription>,
    pub(super) sidebar_start_scheduled: bool,
    pub(super) sidebar_retention: overlays::inspector::SurfaceRetention,
    pub inspector: Option<InspectorSlot>,
    pub(super) inspector_retention: overlays::inspector::SurfaceRetention,
    pub workbench: Entity<HostedView>,
    pub native_route: NativeRoute,
    pub code_viewport_registry: adapters::ViewportRegistry,
    pub native_diorama: Option<DioramaSlot>,
    pub modal_overlay: bool,
    pub global_rail_width: f32,
    pub panel: Panel,
    pub inspector_open: bool,
    pub inspector_width: f32,
    pub last_route: Option<String>,
    pub(super) explicit_route: bool,
    pub sidebar_width: f32,
    pub sidebar_visible: bool,
    pub(super) resizing_sidebar: bool,
    pub(super) resizing_inspector: bool,
    pub split_bounds: SplitBounds,
    pub dragging_split: Option<(u64, usize)>,
    pub window_drag_origin: Option<(f32, f32)>,
}

/// Transient overlays, companion processes (island/tray), and host-reported diagnostics.
pub struct NativeOverlays {
    pub(super) island: Option<crate::platform::island::Island>,
    /// VibeValley's opening over the window until the projects are in (`VIBEVALLEY_NO_OPENING=1` skips it).
    pub launch: Option<Entity<crate::shell::overlays::OpeningView>>,
    pub(super) startup: overlays::startup_error::StartupUiState,
    pub palette: Option<Palette>,
    pub devtools: overlays::devtools::DevtoolsSlot,
    /// Last `host.tray` summary and `host.locale` from the views.
    pub tray: Option<Value>,
    pub locale: Option<String>,
    pub probe: Option<Value>,
}

pub struct Shell {
    pub workspace: WorkspaceProjects,
    pub chrome: HostChrome,
    pub overlays: NativeOverlays,
    pub(super) focus: FocusHandle,
    pub(super) _subs: Vec<Subscription>,
}

pub(super) fn should_mount_inspector(native_workspace: bool, inspector_open: bool, viewport_width: f32) -> bool {
    native_workspace && inspector_open && viewport_width >= INSPECTOR_MIN_VIEWPORT_WIDTH
}

/// The workspace sidebar is created lazily when shown in `/workspace` and released after staying hidden.
pub(super) fn should_start_sidebar(native_workspace: bool, sidebar_visible: bool) -> bool {
    native_workspace && sidebar_visible
}

/// Workspace pane entities (chat/hosted JS views, terminals, viewers) are only created once `/workspace` is shown.
pub(super) fn should_ensure_workspace_panes(native_workspace: bool) -> bool {
    native_workspace
}

/// Workspace file watchers, `FileIndex` builds, and git rail summaries are deferred until `/workspace` or `/code` is shown (#240).
pub(super) fn should_warm_workspace_projects(native_workspace: bool) -> bool {
    native_workspace
}

pub(super) fn should_raise_workbench_overlay(modal_overlay: bool, native_workspace: bool, has_diorama: bool) -> bool {
    modal_overlay && (native_workspace || has_diorama)
}
