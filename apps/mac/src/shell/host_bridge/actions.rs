use std::path::{Path, PathBuf};

use gpui::{Context, Focusable as _, Window};
use serde_json::json;
use vibevalley_workspace::{DiffSpec, PaneKind, ProjectId, TabId, TerminalHandle, Workspace};

use crate::hosted::Action;

use super::super::projects::{SidebarTopics, paths_equal_normalized};
use super::super::{NativeRoute, Shell};

/// Resolves the project owning `(path, tab_id)` without letting per-project `TabId` collisions
/// hijack another project's tab.
pub(in crate::shell) fn resolve_project_for_tab<T: TerminalHandle>(ws: &Workspace<T>, path: &Path, tab_id: TabId) -> Option<ProjectId> {
    if !path.as_os_str().is_empty() {
        if let Some(pid) = ws
            .projects()
            .iter()
            .find(|p| paths_equal_normalized(p.root(), path) && p.layout.tab(tab_id).is_some())
            .map(|p| p.id())
        {
            return Some(pid);
        }
        return None;
    }
    if let Some(active_id) = ws.active_id()
        && ws.project(active_id).is_some_and(|p| p.layout.tab(tab_id).is_some())
    {
        return Some(active_id);
    }
    let mut matches = ws.projects().iter().filter(|p| p.layout.tab(tab_id).is_some()).map(|p| p.id());
    let first = matches.next()?;
    matches.next().is_none().then_some(first)
}

impl Shell {
    pub fn on_action(&mut self, action: Action, window: &mut Window, cx: &mut Context<Self>) {
        let active = self.workspace.ws.active_id();
        match action {
            Action::GlobalModal { active } => self.on_global_modal(active, window, cx),
            Action::GlobalRoute { path } => self.on_global_route(path, window, cx),
            Action::OpenRoute { path } => {
                if self.chrome.is_workspace() && crate::hosted::adapters::detail_pane::canonical_detail_route(&path).is_some() {
                    self.open_detail_tab(&path, window, cx);
                } else {
                    self.navigate_workbench(&path, cx);
                }
            }
            Action::Applied { .. }
            | Action::Ready
            | Action::DismissFarmForm
            | Action::FarmHandset { .. }
            | Action::FarmCall { .. }
            | Action::SilenceFarmPhone
            | Action::OpenTerminal { .. }
            | Action::ActivateProject { .. }
            | Action::RevealInTerminal { .. }
            | Action::OpenHit { .. }
            | Action::ToggleDevtools => {}
            Action::Probe { results } => {
                tracing::info!(results = %results, "bridge probe");
                self.overlays.probe = Some(results);
            }
            Action::Call { op, .. } => tracing::warn!(op = %op, "host call reached the shell without a reply handle"),
            Action::ActivatePath { path } => self.activate_path(PathBuf::from(path), window, cx, |_, _, _| {}),
            Action::ActivateTab { path, tab_id } => {
                if let Some(owner_id) = resolve_project_for_tab(&self.workspace.ws, Path::new(&path), tab_id) {
                    self.show_workspace(cx);
                    self.activate_project(owner_id, window, cx);
                    if let Some(p) = self.workspace.ws.project_mut(owner_id) {
                        p.layout.activate(tab_id);
                    }
                    self.layout_changed(window, cx);
                } else {
                    self.with_project_at(PathBuf::from(path), window, cx, move |s, id, window, cx| {
                        let Ok(id) = id else { return };
                        s.show_workspace(cx);
                        s.activate_project(id, window, cx);
                        if let Some(p) = s.workspace.ws.project_mut(id) {
                            p.layout.activate(tab_id);
                        }
                        s.layout_changed(window, cx);
                    });
                }
            }
            Action::CloseTabAt { path, tab_id } => {
                if let Some(owner_id) = resolve_project_for_tab(&self.workspace.ws, Path::new(&path), tab_id) {
                    self.close_tab_in(owner_id, tab_id, false, window, cx);
                } else {
                    self.with_project_at(PathBuf::from(path), window, cx, move |s, id, window, cx| {
                        if let Ok(id) = id {
                            s.close_tab_in(id, tab_id, false, window, cx);
                        }
                    });
                }
            }
            Action::NewTerminalAt { path } => self.open_terminal_at(PathBuf::from(path), None, None, window, cx, |_| {}),
            Action::NewChatAt { path, runtime, session_id } => self.open_chat_at(PathBuf::from(path), runtime, session_id, window, cx),
            Action::OpenFileAdjacent { path, line } => self.open_file_adjacent(PathBuf::from(path), line, window, cx),
            Action::OpenDiffAdjacent { path, staged } => self.open_diff_adjacent(path.map(PathBuf::from), staged, window, cx),
            Action::BindChatSession { tab_id, session_id, runtime } => self.bind_chat_session(tab_id, session_id, runtime, cx),
            Action::AddProject => self.add_project(window, cx),
            Action::CloseProject { id } => self.close_project(id, cx),
            Action::ShowPanel { panel } => self.on_show_panel(panel, window, cx),
            Action::ExpandDir { path } => self.on_expand_dir(active, path, cx),
            Action::CollapseDir { path } => self.on_collapse_dir(active, path, cx),
            Action::OpenFile { path } => self.open_file(PathBuf::from(path), None, window, cx),
            Action::OpenFarm { repo } => {
                let props = if repo.is_empty() { json!({}) } else { json!({ "repo": repo }) };
                self.show_diorama("farm", props, window, cx);
            }
            Action::OpenRepoMap => self.navigate_workbench("/repos", cx),
            Action::OpenTree => self.navigate_workbench("/settings/memory", cx),
            Action::OpenDiff { path, staged } => self.on_open_diff(path, staged, window, cx),
            Action::OpenCommit { id } => self.open_pane(
                PaneKind::Diff {
                    spec: DiffSpec::Commit { id },
                    path: None,
                    repo: None,
                },
                window,
                cx,
            ),
            Action::Stage { paths } => {
                let paths: Vec<PathBuf> = paths.into_iter().map(PathBuf::from).collect();
                self.git_op(move |r| async move { r.stage(&paths).await }, cx);
            }
            Action::Unstage { paths } => {
                let paths: Vec<PathBuf> = paths.into_iter().map(PathBuf::from).collect();
                self.git_op(move |r| async move { r.unstage(&paths).await }, cx);
            }
            Action::Discard { paths } => {
                let paths: Vec<PathBuf> = paths.into_iter().map(PathBuf::from).collect();
                self.git_op(move |r| async move { r.discard(&paths).await }, cx);
            }
            Action::Commit { message } => self.git_op(move |r| async move { r.commit(&message).await.map(|_| ()) }, cx),
            Action::Checkout { branch } => self.git_op(move |r| async move { r.checkout(&branch).await }, cx),
            Action::AddWorktree { branch } => self.add_worktree(branch, window, cx),
            Action::RemoveWorktree { path, force } => self.remove_worktree(PathBuf::from(path), force, window, cx),
            Action::RefreshGit => {
                if let Some(id) = active {
                    self.refresh_git(id, cx);
                }
            }
            Action::FetchGit => self.git_sync_op(false, cx),
            Action::PullGit => self.git_sync_op(true, cx),
            Action::CodeSelectPath { path } => self.code_select_path(PathBuf::from(path), window, cx),
            Action::PaletteQuery { query } => self.on_palette_query(query, cx),
            Action::PaletteSelect { id } => self.palette_select(&id, window, cx),
            Action::PaletteClose => self.close_palette(window, cx),
            Action::Search { query, regex, case_sensitive } => {
                if let Some(p) = &mut self.overlays.palette {
                    p.query = query;
                }
                self.run_search(regex, case_sensitive, cx);
            }
            Action::DetachDevtools => self.detach_devtools(window, cx),
            Action::CloseDevtools => self.close_devtools(cx),
            Action::DevtoolsInspectorMode { enabled } => self.set_devtools_inspecting(enabled, cx),
            Action::DevtoolsHighlight {
                test_id,
                x,
                y,
                width,
                height,
                label,
                source,
                surface,
            } => self.on_devtools_highlight(test_id, x, y, width, height, label, source, surface, cx),
            Action::DevtoolsJumpSource { path, line } => self.jump_to_devtools_source(&path, line, window, cx),
        }
    }

    /// Handles events emitted by a [`crate::hosted::adapters::diorama::DioramaView`] (sound cues,
    /// bridge host calls, workbench routes, and worktree terminals).
    pub fn on_diorama_event(&mut self, event: crate::hosted::adapters::diorama::DioramaEvent, window: &mut Window, cx: &mut Context<Self>) {
        match event {
            crate::hosted::adapters::diorama::DioramaEvent::Sound(name) => self.chrome.workbench.read(cx).play_farm_sound(name, cx),
            crate::hosted::adapters::diorama::DioramaEvent::HostCall { op, reply } => self.host_call(op, reply, window, cx),
            crate::hosted::adapters::diorama::DioramaEvent::Route(route) => self.open_pane(
                PaneKind::Hosted {
                    module: "vv".into(),
                    props: json!({ "route": route }),
                },
                window,
                cx,
            ),
            crate::hosted::adapters::diorama::DioramaEvent::Terminal { cwd, title } => {
                self.open_terminal_at(PathBuf::from(cwd), Some(title), None, window, cx, |_| {});
            }
        }
    }

    fn on_global_modal(&mut self, active: bool, window: &mut Window, cx: &mut Context<Self>) {
        if self.chrome.modal_overlay == active {
            return;
        }
        self.chrome.modal_overlay = active;
        if active {
            crate::platform::host::restore_window_first_responder();
            window.focus(&self.chrome.workbench.read(cx).focus_handle(cx), cx);
        } else {
            self.restore_surface_focus(window, cx);
        }
        cx.notify();
    }

    fn on_global_route(&mut self, path: String, window: &mut Window, cx: &mut Context<Self>) {
        let started = std::time::Instant::now();
        let prev_route = self.chrome.native_route;
        let next_route = NativeRoute::from_path(&path);
        let route_changed = self.chrome.last_route.as_deref() != Some(path.as_str());
        let native_changed = prev_route != next_route;
        let slot_cleared = self.chrome.set_native_route(next_route);
        if self.chrome.is_workspace() {
            self.ensure_workspace_projects_warm(cx);
            self.with_workspace_project(window, cx, move |s, _, w, cx| {
                if native_changed && s.chrome.is_workspace() && !s.chrome.modal_overlay {
                    s.focus_active_pane(w, cx);
                }
            });
        }
        if self.chrome.is_code() {
            self.ensure_workspace_projects_warm(cx);
            if let Some(id) = self.workspace.ws.active_id() {
                self.ensure_project_view(id, cx);
            }
            self.push_sidebar(cx);
        }
        if (native_changed && !self.chrome.is_workspace() && self.chrome.native_diorama.is_none()) || slot_cleared {
            self.restore_surface_focus(window, cx);
        }
        self.sync_devtools_route(&path);
        if route_changed {
            self.chrome.last_route = Some(path.clone());
            self.save_settings(cx);
        }
        if route_changed || native_changed || slot_cleared {
            self.publish_host_debug(cx);
            cx.notify();
        }
        let surface = match next_route {
            NativeRoute::None => "tsx",
            NativeRoute::Workspace => "workspace",
            NativeRoute::Farm => "farm",
            NativeRoute::Code => "code",
        };
        crate::platform::perf::record_global_route(&path, surface, started.elapsed().as_secs_f64() * 1_000.0);
    }

    fn code_select_path(&mut self, path: PathBuf, window: &mut Window, cx: &mut Context<Self>) {
        self.with_project_at(path, window, cx, move |s, result, window, cx| match result {
            Ok(id) => {
                // `activate_project` already calls `after_activate` -> `push_sidebar(ALL)` + `cx.notify()`.
                s.activate_project(id, window, cx);
            }
            Err(error) => tracing::warn!(error = %error, "failed to select repository/worktree for /code"),
        });
    }

    fn on_show_panel(&mut self, panel: crate::hosted::Panel, window: &mut Window, cx: &mut Context<Self>) {
        self.chrome.panel = panel;
        match panel {
            crate::hosted::Panel::Files => self.open_companion_files(window, cx),
            crate::hosted::Panel::Git => self.open_companion_diff(window, cx),
        }
    }

    fn on_expand_dir(&mut self, active: Option<ProjectId>, path: String, cx: &mut Context<Self>) {
        let dir = PathBuf::from(path);
        if let Some(id) = active
            && let Some(pv) = self.workspace.projects.get_mut(&id)
            && (pv.tree.expanded.insert(dir.clone()) || !pv.tree.children.contains_key(&dir))
        {
            self.load_dirs(id, cx);
        }
    }

    fn on_collapse_dir(&mut self, active: Option<ProjectId>, path: String, cx: &mut Context<Self>) {
        let path = PathBuf::from(path);
        if let Some(pv) = active.and_then(|id| self.workspace.projects.get_mut(&id))
            && pv.tree.expanded.remove(&path)
        {
            self.push_sidebar_topics(SidebarTopics::FILES, cx);
        }
    }

    fn on_open_diff(&mut self, path: Option<String>, staged: bool, window: &mut Window, cx: &mut Context<Self>) {
        let spec = if staged { DiffSpec::Staged } else { DiffSpec::Unstaged };
        self.open_pane(
            PaneKind::Diff {
                spec,
                path: path.map(PathBuf::from),
                repo: None,
            },
            window,
            cx,
        );
    }

    fn on_palette_query(&mut self, query: String, cx: &mut Context<Self>) {
        let changed = self.overlays.palette.as_mut().is_some_and(|p| {
            if p.query == query {
                return false;
            }
            p.query = query;
            true
        });
        if changed {
            self.refresh_palette(cx);
        }
    }

    #[allow(clippy::too_many_arguments)]
    fn on_devtools_highlight(
        &mut self,
        test_id: Option<String>,
        x: Option<f32>,
        y: Option<f32>,
        width: Option<f32>,
        height: Option<f32>,
        label: Option<String>,
        source: Option<String>,
        surface: Option<String>,
        cx: &mut Context<Self>,
    ) {
        let bounds = match (x, y, width, height) {
            (Some(x), Some(y), Some(width), Some(height)) => Some(vibevalley_protocol::VdpUiBounds { x, y, width, height }),
            _ => None,
        };
        if test_id.is_none() && bounds.is_none() {
            self.set_devtools_highlight(None, cx);
            return;
        }
        self.set_devtools_highlight(
            Some(vibevalley_protocol::VdpUiInspectAtResult {
                hit: true,
                surface,
                test_id,
                role: None,
                text: label,
                route: None,
                source,
                bounds,
            }),
            cx,
        );
    }
}
