use std::path::{Path, PathBuf};

use gpui::{AppContext as _, Context, Focusable, Window};
use serde_json::{Value, json};
use vibevalley_server::gateway::bridge::BridgeRpc as _;
use vibevalley_workspace::{DiffSpec, PaneKind, ProjectId, TabId};

use crate::shell::pane_entity::PaneEntity;

use super::super::{DioramaSlot, NativeRoute, Shell};
use super::policy::{TabCloseAction, closed_chat_session_id, non_terminal_tab_busy_label, tab_close_action, terminal_history_path};

impl Shell {
    pub(crate) fn navigate_workbench(&mut self, route: &str, cx: &mut Context<Self>) {
        self.chrome.set_native_route(NativeRoute::from_path(route));
        self.chrome.explicit_route = true;
        self.chrome.last_route = Some(route.to_string());
        self.sync_devtools_route(route);
        self.chrome.workbench.update(cx, |v, cx| v.navigate(route, cx));
        self.publish_host_debug(cx);
        cx.notify();
    }

    pub(crate) fn show_workspace(&mut self, cx: &mut Context<Self>) {
        if self.chrome.is_workspace() && self.chrome.native_diorama.is_none() && self.chrome.last_route.as_deref() == Some("/workspace") {
            return;
        }
        self.chrome.set_native_route(NativeRoute::Workspace);
        self.chrome.last_route = Some("/workspace".to_string());
        self.ensure_workspace_projects_warm(cx);
        self.sync_devtools_route("/workspace");
        self.chrome.workbench.update(cx, |v, cx| v.navigate("/workspace", cx));
        self.publish_host_debug(cx);
        cx.notify();
    }

    pub(crate) fn show_diorama(&mut self, scene: &str, mut props: Value, window: &mut Window, cx: &mut Context<Self>) {
        if props.get("cwd").is_none() {
            props["cwd"] = json!(self.workspace.ws.active().map(|p| p.root().to_path_buf()));
        }
        self.chrome.set_native_route(NativeRoute::Farm);
        self.chrome.native_diorama = None;
        let view = cx.new(|cx| crate::hosted::adapters::diorama::DioramaView::new(scene, props, cx));
        let sub = cx.subscribe_in(&view, window, |this, _, event: &crate::hosted::adapters::diorama::DioramaEvent, window, cx| {
            this.on_diorama_event(event.clone(), window, cx)
        });
        window.focus(&gpui::Focusable::focus_handle(view.read(cx), cx), cx);
        self.chrome.native_diorama = Some(DioramaSlot { view, _sub: sub });
        self.publish_host_debug(cx);
        cx.notify();
    }

    pub fn open_pane(&mut self, kind: PaneKind, window: &mut Window, cx: &mut Context<Self>) {
        if let PaneKind::Hosted { module, props } = &kind
            && (module == "vv" || module == "vibevalley")
        {
            self.navigate_workbench(props["route"].as_str().unwrap_or("/issues"), cx);
            return;
        }
        if let PaneKind::Diorama { scene, props } = kind {
            self.show_diorama(&scene, props, window, cx);
            return;
        }
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, move |s, id, w, cx| {
            if let Ok(id) = id
                && let Some(project) = s.workspace.ws.project_mut(id)
            {
                let root = project.root().to_path_buf();
                project.layout.ensure_session(root);
                project.layout.open_companion(kind);
                s.layout_changed(w, cx);
            }
        });
    }

    pub fn toggle_companion_trajectory(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, |s, id, w, cx| {
            if let Ok(id) = id
                && let Some(project) = s.workspace.ws.project_mut(id)
            {
                let root = project.root().to_path_buf();
                project.layout.ensure_session(root);
                project.layout.toggle_companion(PaneKind::Trajectory);
                s.layout_changed(w, cx);
            }
        });
    }

    pub fn toggle_companion_diff(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, |s, id, w, cx| {
            if let Ok(id) = id
                && let Some(project) = s.workspace.ws.project_mut(id)
            {
                let root = project.root().to_path_buf();
                project.layout.ensure_session(root.clone());
                let repo = project
                    .layout
                    .active_session()
                    .and_then(|sess| sess.cwd().map(Path::to_path_buf))
                    .filter(|p| p.is_dir())
                    .or(Some(root));
                project.layout.toggle_companion(PaneKind::Diff {
                    spec: DiffSpec::Uncommitted,
                    path: None,
                    repo,
                });
                s.layout_changed(w, cx);
            }
        });
    }

    pub fn open_companion_diff(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, |s, id, w, cx| {
            if let Ok(id) = id
                && let Some(project) = s.workspace.ws.project_mut(id)
            {
                let root = project.root().to_path_buf();
                project.layout.ensure_session(root.clone());
                let repo = project
                    .layout
                    .active_session()
                    .and_then(|sess| sess.cwd().map(Path::to_path_buf))
                    .filter(|p| p.is_dir())
                    .or(Some(root));
                project.layout.open_companion(PaneKind::Diff {
                    spec: DiffSpec::Uncommitted,
                    path: None,
                    repo,
                });
                s.layout_changed(w, cx);
            }
        });
    }

    pub fn toggle_companion_files(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, |s, id, w, cx| {
            if let Ok(id) = id
                && let Some(project) = s.workspace.ws.project_mut(id)
            {
                let root = project.root().to_path_buf();
                project.layout.ensure_session(root);
                project.layout.toggle_companion(PaneKind::Files);
                s.layout_changed(w, cx);
            }
        });
    }

    pub fn open_companion_files(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, |s, id, w, cx| {
            if let Ok(id) = id
                && let Some(project) = s.workspace.ws.project_mut(id)
            {
                let root = project.root().to_path_buf();
                project.layout.ensure_session(root);
                project.layout.open_companion(PaneKind::Files);
                s.layout_changed(w, cx);
            }
        });
    }

    pub fn collapse_companion(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(project) = self.workspace.ws.active_mut() {
            project.layout.collapse_companion();
            self.layout_changed(window, cx);
        }
    }

    pub fn open_detail_tab(&mut self, route: &str, window: &mut Window, cx: &mut Context<Self>) {
        let Some(canonical) = crate::hosted::adapters::detail_pane::canonical_detail_route(route) else {
            self.navigate_workbench(route, cx);
            return;
        };
        self.show_workspace(cx);
        let kind = PaneKind::Hosted {
            module: "detail".into(),
            props: serde_json::json!({ "route": canonical }),
        };
        self.with_workspace_project(window, cx, move |s, id, window, cx| {
            let Ok(pid) = id else { return };
            let Some(project) = s.workspace.ws.project_mut(pid) else { return };
            let root = project.root().to_path_buf();
            project.layout.ensure_session(root);
            project.layout.open_companion(kind);
            s.layout_changed(window, cx);
        });
    }

    pub fn open_file(&mut self, path: PathBuf, line: Option<u32>, window: &mut Window, cx: &mut Context<Self>) {
        self.open_file_adjacent(path, line, window, cx);
    }

    pub fn open_file_adjacent(&mut self, path: PathBuf, line: Option<u32>, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, move |s, id, window, cx| {
            let Ok(pid) = id else { return };
            let Some(project) = s.workspace.ws.project_mut(pid) else { return };
            let root = project.root().to_path_buf();
            project.layout.ensure_session(root.clone());
            let base = project
                .layout
                .active_session()
                .and_then(|sess| sess.cwd().map(Path::to_path_buf))
                .filter(|p| p.is_dir())
                .unwrap_or(root);
            let resolved = if path.is_absolute() { path } else { base.join(path) };
            let Some(tab) = project.layout.open_companion(PaneKind::File { path: resolved.clone() }) else {
                return;
            };
            if let Some(pv) = s.workspace.projects.get_mut(&pid) {
                pv.tree.selected = Some(resolved);
            }
            s.ensure_panes(window, cx);
            if let (Some(line), Some(PaneEntity::File(v))) = (line, s.workspace.panes.get(&(pid, tab)).map(|slot| &slot.entity)) {
                v.update(cx, |v, cx| v.scroll_to_line(line, cx));
            }
            s.layout_changed(window, cx);
        });
    }

    pub fn open_diff_adjacent(&mut self, path: Option<PathBuf>, staged: bool, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, move |s, id, window, cx| {
            let Ok(pid) = id else { return };
            let Some(project) = s.workspace.ws.project_mut(pid) else { return };
            let root = project.root().to_path_buf();
            project.layout.ensure_session(root.clone());
            let default_repo = project
                .layout
                .active_session()
                .and_then(|sess| sess.cwd().map(Path::to_path_buf))
                .filter(|p| p.is_dir())
                .unwrap_or(root);
            let (repo_root, rel) = match path {
                Some(p) if p.is_dir() => (p, None),
                Some(p) => {
                    let rel = p.strip_prefix(&default_repo).map(Path::to_path_buf).unwrap_or(p);
                    (default_repo, Some(rel))
                }
                None => (default_repo, None),
            };
            let spec = if staged { DiffSpec::Staged } else { DiffSpec::Unstaged };
            project.layout.open_companion(PaneKind::Diff {
                spec,
                path: rel,
                repo: Some(repo_root),
            });
            s.layout_changed(window, cx);
        });
    }

    pub(in crate::shell) fn close_active_tab(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let Some(project) = self.workspace.ws.active() else { return };
        let Some(tab) = project.layout.active_tab().map(|t| t.id) else { return };
        self.close_tab(tab, window, cx);
    }

    pub fn close_tab(&mut self, tab: TabId, window: &mut Window, cx: &mut Context<Self>) {
        self.close_tab_with_force(tab, false, window, cx);
    }

    pub fn close_tab_with_force(&mut self, tab: TabId, force: bool, window: &mut Window, cx: &mut Context<Self>) {
        let Some(pid) = self.workspace.ws.active().map(|p| p.id()) else { return };
        self.close_tab_in(pid, tab, force, window, cx);
    }

    pub fn close_tab_in(&mut self, pid: ProjectId, tab: TabId, force: bool, window: &mut Window, cx: &mut Context<Self>) {
        let Some(project) = self.workspace.ws.project(pid) else { return };
        let Some(tab_ref) = project.layout.tabs().find(|t| t.id == tab) else { return };
        let busy = if force { None } else { self.busy_tab_label(pid, tab_ref, cx) };
        match tab_close_action(busy, force) {
            TabCloseAction::CloseNow => self.force_close_tab(pid, tab, window, cx),
            TabCloseAction::ConfirmBusy { label } => {
                let title_text = super::super::tab_title(self, tab_ref, cx);
                let title = vibevalley_core::i18n::t("desktop.tab.closeBusy.title", &[("title", title_text.into())]);
                let detail = vibevalley_core::i18n::t("desktop.tab.closeBusy.detail", &[("process", label.into())]);
                let cancel = vibevalley_core::i18n::t("desktop.tab.closeBusy.cancel", &[]);
                let confirm = vibevalley_core::i18n::t("desktop.tab.closeBusy.confirm", &[]);
                let rx = window.prompt(
                    gpui::PromptLevel::Warning,
                    &title,
                    Some(&detail),
                    &[gpui::PromptButton::cancel(cancel), gpui::PromptButton::new(confirm)],
                    cx,
                );
                let shell = cx.weak_entity();
                window
                    .spawn(cx, async move |cx| {
                        if rx.await == Ok(1) {
                            let _ = cx.update(|window, cx| {
                                let _ = shell.update(cx, |shell, cx| shell.force_close_tab(pid, tab, window, cx));
                            });
                        }
                    })
                    .detach();
            }
        }
    }

    fn busy_tab_label(&self, pid: ProjectId, tab: &vibevalley_workspace::Tab, cx: &gpui::App) -> Option<String> {
        match &tab.kind {
            PaneKind::Terminal { terminal_id, .. } => self.workspace.terminals.get(terminal_id).and_then(|slot| slot.view.read(cx).busy_label()),
            kind => non_terminal_tab_busy_label(kind, self.workspace.chat_statuses.get(&(pid, tab.id))),
        }
    }

    fn force_close_tab(&mut self, pid: ProjectId, tab: TabId, window: &mut Window, cx: &mut Context<Self>) {
        let Some(project) = self.workspace.ws.project_mut(pid) else { return };
        let closed_tabs = project.close_tab(tab);
        if closed_tabs.is_empty() {
            return;
        }
        for (closed_id, closed_kind) in closed_tabs {
            if let PaneKind::Terminal { terminal_id, .. } = &closed_kind {
                self.workspace.terminals.remove(terminal_id);
                let history_path = terminal_history_path(terminal_id);
                v_core::rt::current_or_global_handle().spawn_blocking(move || {
                    v_term::history::remove_history_file(&history_path);
                });
            }
            if let Some(session_id) = closed_chat_session_id(Some(&closed_kind))
                && let Some(bridge) = cx.try_global::<crate::hosted::BridgeHub>()
            {
                bridge.0.call("session.closeWorkspace".into(), json!({ "id": session_id }), |_| {});
            }
            self.workspace.panes.remove(&(pid, closed_id));
            self.workspace.chat_statuses.remove(&(pid, closed_id));
        }
        if self.workspace.ws.active_id() == Some(pid) {
            if self.workspace.ws.active().is_some_and(|p| p.layout.sessions.is_empty()) {
                self.new_chat(None, window, cx);
                return;
            }
            self.layout_changed(window, cx);
        } else {
            self.schedule_save(cx);
            self.push_sidebar(cx);
            cx.notify();
        }
    }

    pub fn layout_changed(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.ensure_panes(window, cx);
        self.reconcile_chat_statuses_quiet(cx);
        self.focus_active_pane(window, cx);
        self.schedule_save(cx);
        self.push_sidebar(cx);
        cx.notify();
    }

    pub fn focus_active_pane(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        crate::platform::host::restore_window_first_responder();
        self.ensure_panes(window, cx);
        let Some(project) = self.workspace.ws.active() else {
            window.focus(&self.focus, cx);
            return;
        };
        let Some(tab) = project.layout.active_tab() else {
            window.focus(&self.focus, cx);
            return;
        };
        let handle = match &tab.kind {
            PaneKind::Terminal { terminal_id, .. } => self.workspace.terminals.get(terminal_id).map(|t| t.view.read(cx).focus_handle(cx)),
            _ => self.workspace.panes.get(&(project.id(), tab.id)).map(|p| p.entity.focus_handle(cx)),
        };
        window.focus(&handle.unwrap_or_else(|| self.focus.clone()), cx);
    }

    pub(crate) fn restore_surface_focus(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        crate::platform::host::restore_window_first_responder();
        if self.overlays.palette.is_some() || self.overlays.startup.failure.is_some() {
            return;
        }
        if self.overlays.launch.is_some() {
            window.focus(&self.focus, cx);
            return;
        }
        if self.chrome.modal_overlay || (!self.chrome.is_workspace() && self.chrome.native_diorama.is_none()) {
            let wb_focus = self.chrome.workbench.read(cx).focus_handle(cx);
            if !wb_focus.contains_focused(window, cx) {
                window.focus(&wb_focus, cx);
            }
            return;
        }
        if self.chrome.is_workspace() {
            self.focus_active_pane(window, cx);
        } else if let Some(slot) = &self.chrome.native_diorama {
            window.focus(&slot.view.read(cx).focus_handle(cx), cx);
        }
    }
}
