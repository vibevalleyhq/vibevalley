//! The root view: projects on a rail, each with its layout of panes, a
//! hosted sidebar (rail, files, source control, agents), and the palette.
//!
//! All backend work runs on background threads (`Shell::bg`); results come
//! back to the UI thread and are pushed to the views as frames.

mod devtools;
mod host_bridge;
mod inspector;
mod lifecycle;
mod menus;
mod palette;
mod pane_layout;
mod panes;
mod projects;
mod render;
mod settings;
mod slots;
mod startup_error;
#[cfg(test)]
mod tests;

pub use devtools::devtools_enabled;
pub use menus::{Hide, HideOthers, Quit, ShowAll, bind_keys, update_menus};
pub use pane_layout::{numbered_titles, tab_title};
pub use slots::{ChatTabStatus, CodeViewportSlot, DioramaSlot, GitSummary, InspectorSlot, Palette, PaneSlot, ProjectView, TerminalSlot};

use std::collections::{BTreeSet, HashMap};
use std::sync::Arc;

use gpui::{AnyWindowHandle, Entity, FocusHandle, Subscription};
use serde_json::Value;
use vibevalley_files::FsChange;
use vibevalley_terminal::TermSession;
use vibevalley_workspace::{ProjectId, Store, TabId, Workspace};

use crate::host_types::SplitBounds;
use crate::hosted::{HostedView, Panel};

pub(super) const SETTINGS_KEY: &str = crate::theme::SETTINGS_KEY;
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
    pub load_error: Option<String>,
    pub projects: HashMap<ProjectId, ProjectView>,
    /// Every project's branch and worktrees, read for the sidebar whether or
    /// not the project was opened (its full view is built on first open).
    pub git_summaries: HashMap<ProjectId, GitSummary>,
    pub terminals: HashMap<String, TerminalSlot>,
    pub(crate) terminal_notice: Option<String>,
    pub panes: HashMap<(ProjectId, TabId), PaneSlot>,
    pub chat_statuses: HashMap<(ProjectId, TabId), ChatTabStatus>,
    pub(super) chat_watches: HashMap<String, (u64, gpui::Task<()>)>,
    pub chat_menu_group: Option<vibevalley_workspace::GroupId>,
    pub terminal_hooks: vibevalley_terminal::TerminalHooksConfig,
    pub terminal_hooks_menu_group: Option<vibevalley_workspace::GroupId>,
    pub(super) save_pending: bool,
    pub(super) fs_tx: tokio::sync::mpsc::UnboundedSender<(ProjectId, Vec<FsChange>)>,
    pub(super) dir_refresh_pending: BTreeSet<ProjectId>,
    pub(super) git_refresh_pending: BTreeSet<ProjectId>,
    pub(super) summaries_gen: u64,
}

/// Hosted chrome surfaces, layout visibility/widths, active route, and drag/resize tracking.
pub struct HostChrome {
    pub main_window: AnyWindowHandle,
    pub sidebar: Entity<HostedView>,
    pub(super) sidebar_sub: Option<Subscription>,
    pub(super) sidebar_retention: inspector::SurfaceRetention,
    pub inspector: Option<InspectorSlot>,
    pub(super) inspector_retention: inspector::SurfaceRetention,
    pub workbench: Entity<HostedView>,
    pub native_workspace: bool,
    pub native_code: bool,
    pub code_viewport: CodeViewportSlot,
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
    pub(super) island: Option<crate::island::Island>,
    /// VibeValley's opening over the window until the projects are in (`VIBEVALLEY_NO_OPENING=1` skips it).
    pub launch: Option<Entity<crate::diorama::OpeningView>>,
    pub(super) startup: startup_error::StartupUiState,
    pub palette: Option<Palette>,
    pub devtools: devtools::DevtoolsSlot,
    /// Last `host.tray` summary, `host.locale` and `host.opening` from the views.
    pub tray: Option<Value>,
    pub locale: Option<String>,
    pub opening: Option<Value>,
    pub probe: Option<Value>,
}

pub struct Shell {
    pub workspace: WorkspaceProjects,
    pub chrome: HostChrome,
    pub overlays: NativeOverlays,
    pub(super) focus: FocusHandle,
    pub(super) _subs: Vec<Subscription>,
}

impl Shell {
    /// The sidebar view while the native workspace sidebar is shown; when hidden it stays briefly before resetting to deferred.
    pub(super) fn shown_sidebar(&self) -> Option<&Entity<HostedView>> {
        should_start_sidebar(self.chrome.native_workspace, self.chrome.sidebar_visible).then_some(&self.chrome.sidebar)
    }

    /// The inspector slot while the inspector is mounted in the native workspace; a hidden one may still be kept alive briefly.
    pub(super) fn shown_inspector(&self) -> Option<&InspectorSlot> {
        self.chrome
            .inspector
            .as_ref()
            .filter(|_| self.chrome.native_workspace && self.chrome.inspector_open)
    }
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

/// The panes drawn this frame: the active tab of every group in the active project, and only while the workspace layer is on screen.
pub(super) fn visible_pane_tabs(
    layout: Option<&vibevalley_workspace::Layout>,
    workspace_shown: bool,
) -> std::collections::HashSet<vibevalley_workspace::TabId> {
    let mut out = std::collections::HashSet::new();
    if !workspace_shown {
        return out;
    }
    if let Some(layout) = layout {
        for group in layout.groups() {
            if let Some(tab) = group.tabs.get(group.active) {
                out.insert(tab.id);
            }
        }
    }
    out
}

impl Shell {
    /// Native web views in HTML previews ignore GPUI's draw order, so every file viewer that is not drawn this frame is told to hide.
    pub(super) fn sync_file_viewer_occlusion(&self, workspace_shown: bool, cx: &mut gpui::Context<Self>) {
        let active = self.workspace.ws.active();
        let active_pid = active.map(|p| p.id());
        let visible = visible_pane_tabs(active.map(|p| &p.layout), workspace_shown);
        let viewers: Vec<_> = self
            .workspace
            .panes
            .iter()
            .filter_map(|((pid, tab), slot)| match &slot.entity {
                crate::panes::PaneEntity::File(v) => Some((v.clone(), Some(*pid) == active_pid && visible.contains(tab))),
                _ => None,
            })
            .collect();
        for (viewer, shown) in viewers {
            viewer.update(cx, |v, cx| v.set_occluded(!shown, cx));
        }
    }
}

pub(super) fn should_raise_workbench_overlay(modal_overlay: bool, native_workspace: bool, has_diorama: bool) -> bool {
    modal_overlay && (native_workspace || has_diorama)
}
