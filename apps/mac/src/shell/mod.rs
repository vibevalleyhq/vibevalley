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
pub use slots::{
    ChatTabStatus, CodeViewportSlot, DioramaSlot, GitSummary, InspectorSlot, Palette, PaneSlot, ProjectView, TerminalSlot, WhiteboardViewportSlot,
};

use std::collections::{BTreeSet, HashMap};
use std::sync::Arc;

use gpui::{AnyWindowHandle, Entity, FocusHandle, Subscription};
use serde_json::Value;
use v_term::TermSession;
use v_vfs::FsChange;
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
}

/// Which route currently owns the native GPUI overlay slot above the hosted workbench.
/// Enforces mutual exclusion so leaving a route can never leave a stale native surface behind.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum NativeRoute {
    #[default]
    None,
    Workspace,
    Code,
    Notes,
    Farm,
}

impl NativeRoute {
    pub fn from_path(path: &str) -> Self {
        if path == "/workspace" {
            Self::Workspace
        } else if path == "/code" || path.starts_with("/code/") {
            Self::Code
        } else if path == "/notes" || path.starts_with("/notes/") {
            Self::Notes
        } else if path == "/farm" || path.starts_with("/farm/") {
            Self::Farm
        } else {
            Self::None
        }
    }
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
    pub native_route: NativeRoute,
    pub code_viewport: CodeViewportSlot,
    pub whiteboard_viewport: WhiteboardViewportSlot,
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

/// The single native GPUI surface (if any) rendered above the hosted workbench on this frame.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ActiveNativeSurface {
    None,
    Workspace,
    Code,
    Whiteboard,
    Farm,
}

impl HostChrome {
    pub fn is_workspace(&self) -> bool {
        self.native_route == NativeRoute::Workspace
    }

    pub fn is_code(&self) -> bool {
        self.native_route == NativeRoute::Code
    }

    /// Resolves the single active native GPUI surface for this frame.
    pub fn active_native_surface(&self) -> ActiveNativeSurface {
        match self.native_route {
            NativeRoute::None => ActiveNativeSurface::None,
            NativeRoute::Workspace => ActiveNativeSurface::Workspace,
            NativeRoute::Code if self.code_viewport.has_view() => ActiveNativeSurface::Code,
            NativeRoute::Notes if self.whiteboard_viewport.has_view() => ActiveNativeSurface::Whiteboard,
            NativeRoute::Farm if self.native_diorama.is_some() => ActiveNativeSurface::Farm,
            _ => ActiveNativeSurface::None,
        }
    }

    /// Returns true if `(x, y)` falls inside the active native GPUI surface (outside the global rail).
    pub fn point_in_native_surface(&self, x: f32, y: f32) -> bool {
        if x < self.global_rail_width {
            return false;
        }
        match self.active_native_surface() {
            ActiveNativeSurface::None => false,
            ActiveNativeSurface::Workspace | ActiveNativeSurface::Farm => true,
            ActiveNativeSurface::Code => x >= self.code_viewport.left && y >= self.code_viewport.top,
            ActiveNativeSurface::Whiteboard => self.whiteboard_viewport.contains_point(x, y),
        }
    }

    /// Switches `native_route` and eagerly deactivates any native GPUI slot that does not belong to it.
    /// Returns `true` if a whiteboard or code viewport slot was cleared.
    pub fn set_native_route(&mut self, next: NativeRoute) -> bool {
        self.native_route = next;
        let mut cleared = false;
        if next != NativeRoute::Notes && (self.whiteboard_viewport.active || self.whiteboard_viewport.view.is_some()) {
            self.whiteboard_viewport.active = false;
            self.whiteboard_viewport.view = None;
            self.whiteboard_viewport._sub = None;
            self.whiteboard_viewport.loaded = None;
            cleared = true;
        }
        if next != NativeRoute::Code && (self.code_viewport.active || self.code_viewport.diff.is_some() || self.code_viewport.file.is_some()) {
            self.code_viewport.active = false;
            self.code_viewport.diff = None;
            self.code_viewport._diff_sub = None;
            self.code_viewport.file = None;
            cleared = true;
        }
        if next != NativeRoute::Farm && self.native_diorama.is_some() {
            self.native_diorama = None;
            cleared = true;
        }
        cleared
    }
}

impl Shell {
    /// The sidebar view while the native workspace sidebar is shown; when hidden it stays briefly before resetting to deferred.
    pub(super) fn shown_sidebar(&self) -> Option<&Entity<HostedView>> {
        should_start_sidebar(self.chrome.is_workspace(), self.chrome.sidebar_visible).then_some(&self.chrome.sidebar)
    }

    /// The inspector slot while the inspector is mounted in the native workspace; a hidden one may still be kept alive briefly.
    pub(super) fn shown_inspector(&self) -> Option<&InspectorSlot> {
        self.chrome
            .inspector
            .as_ref()
            .filter(|_| self.chrome.is_workspace() && self.chrome.inspector_open)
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
    /// Native web views in HTML previews ignore GPUI's draw order, so every file viewer (both workspace
    /// panes and `/code`'s native file viewport) that is not drawn this frame is told to hide.
    pub(super) fn sync_file_viewer_occlusion(&self, workspace_shown: bool, code_file_shown: bool, cx: &mut gpui::Context<Self>) {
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
        if let Some((_, viewer)) = &self.chrome.code_viewport.file {
            viewer.update(cx, |v, cx| v.set_occluded(!code_file_shown, cx));
        }
    }
}

pub(super) fn should_raise_workbench_overlay(modal_overlay: bool, native_workspace: bool, has_diorama: bool) -> bool {
    modal_overlay && (native_workspace || has_diorama)
}
