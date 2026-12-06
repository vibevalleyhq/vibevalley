use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::Arc;

use gpui::{AppContext as _, Context, Entity, Subscription};
use v_core::git::{Branch, Commit, LineChanges, Status, Worktree};
use v_vfs::{FileIndex, Watcher};
use vibevalley_workspace::PaneKind;

use crate::hosted::HostedView;
use crate::hosted::frames::{self, PaletteMode, TreeState};
use crate::panes::PaneEntity;
use crate::terminal::TerminalView;

use super::{HostChrome, Shell, should_start_sidebar};

/// UI-side state of one open project: its tree, git state and file index.
pub struct ProjectView {
    pub tree: TreeState,
    pub repo_root: Option<PathBuf>,
    pub status: Option<Status>,
    pub tones: HashMap<PathBuf, &'static str>,
    pub branches: Vec<Branch>,
    pub worktrees: Vec<Worktree>,
    pub worktree_activity: HashMap<PathBuf, frames::WorktreeActivity>,
    pub log: Vec<Commit>,
    pub lines: Option<LineChanges>,
    pub last_fetched_at: Option<i64>,
    pub git_error: Option<String>,
    pub git_busy: bool,
    pub index: Option<Arc<FileIndex>>,
    pub(super) dirs_gen: u64,
    pub(super) git_gen: u64,
    pub(super) _watcher: Option<Watcher>,
}

pub struct Palette {
    pub view: Entity<HostedView>,
    pub open: bool,
    pub mode: PaletteMode,
    pub query: String,
    /// Bumped per query so late results of an older one are dropped.
    pub(super) seq: u64,
    pub(super) _sub: Subscription,
}

/// Lazily made right-side workspace inspector QuickJS surface. Closing hides it; it is dropped only after
/// [`super::inspector::SURFACE_KEEP_ALIVE`] hidden, so reopening shows the last content at once.
pub struct InspectorSlot {
    pub view: Entity<HostedView>,
    /// The view is drawn even without content: it did not show any within [`super::inspector::INSPECTOR_REVEAL_TIMEOUT`].
    pub(super) reveal_anyway: bool,
    pub(super) _sub: Subscription,
    pub(super) _observe: Subscription,
}

impl InspectorSlot {
    /// Whether the panel draws the view rather than the placeholder that holds its place.
    pub(super) fn revealed(&self, cx: &gpui::App) -> bool {
        self.reveal_anyway || self.view.read(cx).has_content()
    }
}

/// A project's git state as the sidebar shows it.
#[derive(PartialEq, Eq)]
pub struct GitSummary {
    pub branch: Option<String>,
    pub worktrees: Vec<Worktree>,
}

pub struct TerminalSlot {
    pub view: Entity<TerminalView>,
    pub(super) _sub: Subscription,
}

pub struct PaneSlot {
    pub entity: PaneEntity,
    pub(super) _sub: Subscription,
}

pub struct DioramaSlot {
    pub view: Entity<crate::diorama::DioramaView>,
    pub(super) _sub: Subscription,
}

/// Native GPUI right-pane viewport (DiffView / FileViewer) hosted inside `/code`.
pub struct CodeViewportSlot {
    pub active: bool,
    pub left: f32,
    pub top: f32,
    pub kind: vibevalley_protocol::HostCodeViewportKind,
    pub diff: Option<Entity<crate::diff::DiffView>>,
    pub(super) _diff_sub: Option<Subscription>,
    pub file: Option<(PathBuf, Entity<crate::viewer::FileViewer>)>,
}

impl Default for CodeViewportSlot {
    fn default() -> Self {
        Self {
            active: false,
            left: 0.0,
            top: 0.0,
            kind: vibevalley_protocol::HostCodeViewportKind::Empty,
            diff: None,
            _diff_sub: None,
            file: None,
        }
    }
}

impl CodeViewportSlot {
    pub fn has_view(&self) -> bool {
        if !self.active {
            return false;
        }
        match self.kind {
            vibevalley_protocol::HostCodeViewportKind::Empty => false,
            vibevalley_protocol::HostCodeViewportKind::Diff => self.diff.is_some(),
            vibevalley_protocol::HostCodeViewportKind::File => self.file.is_some(),
        }
    }
}

/// Native GPUI Metal whiteboard viewport hosted inside `/notes`.
#[derive(Default)]
pub struct WhiteboardViewportSlot {
    pub active: bool,
    pub left: f32,
    pub top: f32,
    pub width: f32,
    pub height: f32,
    pub loaded: Option<(String, i64)>,
    pub fetch_gen: u64,
    pub view: Option<Entity<crate::whiteboard::WhiteboardView>>,
    pub(super) _sub: Option<Subscription>,
}

impl WhiteboardViewportSlot {
    pub fn has_view(&self) -> bool {
        self.active && self.width > 1.0 && self.height > 1.0 && self.view.is_some()
    }

    pub fn contains_point(&self, x: f32, y: f32) -> bool {
        self.has_view() && x >= self.left && y >= self.top && x <= self.left + self.width && y <= self.top + self.height
    }
}

#[derive(Debug, Clone, Default)]
pub struct ChatTabStatus {
    pub status: String,
    pub attention: bool,
}

impl Shell {
    pub(super) fn publish_host_debug(&self, cx: &gpui::App) {
        let Some(handle) = cx.try_global::<crate::hosted::ShellDebugHandle>() else {
            return;
        };
        let active_project = self.workspace.ws.active_id();
        let projects: Vec<vibevalley_protocol::DebugRouteProject> = self
            .workspace
            .ws
            .projects()
            .iter()
            .map(|p| {
                let active_tab = p.layout.active_tab().map(|t| t.id);
                let tabs: Vec<vibevalley_protocol::DebugRouteTab> = p
                    .layout
                    .tabs()
                    .map(|t| vibevalley_protocol::DebugRouteTab {
                        id: Some(t.id),
                        active: Some(active_tab == Some(t.id)),
                        kind: Some(
                            match &t.kind {
                                PaneKind::Terminal { .. } => "terminal",
                                PaneKind::Chat { .. } => "chat",
                                PaneKind::File { .. } => "file",
                                PaneKind::Diff { .. } => "diff",
                                PaneKind::Hosted { .. } => "hosted",
                                PaneKind::Diorama { .. } => "diorama",
                            }
                            .to_owned(),
                        ),
                        title: Some(super::tab_title(self, t, cx)),
                        running: None,
                        running_state: None,
                    })
                    .collect();
                let root = p.root().to_string_lossy().into_owned();
                vibevalley_protocol::DebugRouteProject {
                    id: Some(p.id()),
                    name: Some(p.info.name.clone()),
                    path: Some(root.clone()),
                    root: Some(root),
                    active: Some(active_project == Some(p.id())),
                    branch: None,
                    tabs: Some(tabs),
                }
            })
            .collect();
        let active_diorama = self.chrome.native_diorama.as_ref().map(|slot| {
            let view = slot.view.read(cx);
            vibevalley_protocol::DebugRouteDiorama {
                kind: format!("{:?}", view.kind),
                frames_seen: view.frames_seen,
            }
        });
        let routes = vibevalley_protocol::DebugRouteState {
            current: Some(self.chrome.last_route.as_deref().unwrap_or("/issues").to_owned()),
            loaded: Some(self.workspace.loaded),
            native_workspace: Some(self.chrome.is_workspace()),
            panel: Some(self.chrome.panel.as_str().to_owned()),
            sidebar_visible: Some(self.chrome.sidebar_visible),
            inspector_open: Some(self.chrome.inspector_open),
            active_project_id: active_project,
            projects: Some(projects),
            active_diorama,
        };
        let caches = vec![
            crate::hosted::DebugCacheEntry {
                name: "panes".into(),
                entries: self.workspace.panes.len() as u32,
                detail: Some("open pane entities".into()),
            },
            crate::hosted::DebugCacheEntry {
                name: "terminals".into(),
                entries: self.workspace.terminals.len() as u32,
                detail: Some("live terminal views".into()),
            },
            crate::hosted::DebugCacheEntry {
                name: "projects".into(),
                entries: self.workspace.projects.len() as u32,
                detail: Some("loaded project views".into()),
            },
            crate::hosted::DebugCacheEntry {
                name: "chatWatches".into(),
                entries: self.workspace.chat_watches.len() as u32,
                detail: Some("active chat status watches".into()),
            },
        ];
        handle.update_shell(routes, caches);
    }

    /// Runs `work` on a background thread, then `then` on the UI thread.
    pub fn bg<R, W, T>(cx: &mut Context<Self>, work: W, then: T)
    where
        R: Send + 'static,
        W: FnOnce() -> R + Send + 'static,
        T: FnOnce(&mut Self, R, &mut Context<Self>) + 'static,
    {
        let task = cx.background_spawn(async move { work() });
        cx.spawn(async move |this, cx| {
            let result = task.await;
            let _ = this.update(cx, |shell, cx| then(shell, result, cx));
        })
        .detach();
    }

    /// Runs a Tokio future on the shared I/O runtime without blocking GPUI threads,
    /// then delivers its result to `then` on the UI thread.
    pub fn bg_tokio<R, F, T>(cx: &mut Context<Self>, fut: F, then: T)
    where
        R: Send + 'static,
        F: std::future::Future<Output = R> + Send + 'static,
        T: FnOnce(&mut Self, R, &mut Context<Self>) + 'static,
    {
        let task = v_core::rt::current_or_global_handle().spawn(fut);
        cx.spawn(async move |this, cx| {
            if let Ok(result) = task.await {
                let _ = this.update(cx, |shell, cx| then(shell, result, cx));
            }
        })
        .detach();
    }

    /// The opening says it is there (or failed), then gives way after a moment.
    pub(super) fn finish_opening(&mut self, ok: bool, cx: &mut Context<Self>) {
        let Some(opening) = self.overlays.launch.clone() else { return };
        if ok && (!self.workspace.loaded || !self.workspace.server_ready || !self.workspace.workbench_ready || self.workspace.load_error.is_some()) {
            return;
        }
        opening.update(cx, |v, _| {
            v.set_phase(
                if ok {
                    crate::diorama::opening::Phase::Ready
                } else {
                    crate::diorama::opening::Phase::Failed
                },
                100.0,
            )
        });
        if !ok {
            return;
        }
        let window_handle = self.chrome.main_window;
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(std::time::Duration::from_millis(350)).await;
            if cx
                .update_window(window_handle, |_, window, cx| {
                    let _ = this.update(cx, |s, cx| {
                        if let Some(launch) = s.overlays.launch.take() {
                            launch.update(cx, |view, cx| view.release_art(window, cx));
                            crate::hosted::perf::mark_opening_dismissed(s.chrome.workbench.read(cx).has_content());
                        }
                        s.restore_surface_focus(window, cx);
                        cx.notify();
                    });
                })
                .is_err()
            {
                let _ = this.update(cx, |s, cx| {
                    s.overlays.launch = None;
                    cx.notify();
                });
            }
        })
        .detach();
    }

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
