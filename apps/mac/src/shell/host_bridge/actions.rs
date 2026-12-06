use std::path::PathBuf;

use gpui::{AppContext as _, Context, Focusable as _, Window};
use serde_json::json;
use vibevalley_protocol::HostCodeViewportKind;
use vibevalley_server::ServerExt as _;
use vibevalley_workspace::{DiffSpec, PaneKind, ProjectId};

use crate::diff::{DiffView, DiffViewOptions, Mode as DiffMode};
use crate::hosted::Action;
use crate::viewer::FileViewer;

use super::super::projects::SidebarTopics;
use super::super::{NativeRoute, Shell};

impl Shell {
    pub fn on_action(&mut self, action: Action, window: &mut Window, cx: &mut Context<Self>) {
        let active = self.workspace.ws.active_id();
        match action {
            Action::GlobalRail { rail_width } => self.on_global_rail(rail_width, cx),
            Action::GlobalModal { active } => self.on_global_modal(active, window, cx),
            Action::GlobalRoute { path } => self.on_global_route(path, window, cx),
            Action::OpenRoute { path } => {
                if self.chrome.is_workspace() && crate::detail_pane::canonical_detail_route(&path).is_some() {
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
            Action::ActivateTab { path, tab_id } => self.activate_path(PathBuf::from(path), window, cx, move |s, window, cx| {
                if let Some(p) = s.workspace.ws.active_mut() {
                    p.layout.activate(tab_id);
                }
                s.layout_changed(window, cx);
            }),
            Action::CloseTabAt { path, tab_id } => {
                self.activate_path(PathBuf::from(path), window, cx, move |s, window, cx| s.close_tab(tab_id, window, cx));
            }
            Action::NewTerminalAt { path } => self.open_terminal_at(PathBuf::from(path), None, None, window, cx, |_| {}),
            Action::NewChatAt { path, runtime } => self.open_chat_at(PathBuf::from(path), runtime, window, cx),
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
            Action::CodeViewport {
                active,
                left,
                top,
                kind,
                path,
                staged,
                commit_id,
                mode,
                ignore_whitespace,
                word_wrap,
            } => self.update_code_viewport(active, left, top, kind, path, staged, commit_id, mode, ignore_whitespace, word_wrap, window, cx),
            Action::WhiteboardViewport {
                active,
                left,
                top,
                width,
                height,
                note_id,
                title,
                seq,
                read_only,
            } => self.update_whiteboard_viewport(active, left, top, width, height, note_id, title, seq, read_only, window, cx),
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

    /// Handles events emitted by a [`crate::diorama::DioramaView`] (sound cues,
    /// bridge host calls, workbench routes, and worktree terminals).
    pub fn on_diorama_event(&mut self, event: crate::diorama::DioramaEvent, window: &mut Window, cx: &mut Context<Self>) {
        match event {
            crate::diorama::DioramaEvent::Sound(name) => self.chrome.workbench.read(cx).play_farm_sound(name, cx),
            crate::diorama::DioramaEvent::HostCall { op, reply } => self.host_call(op, reply, window, cx),
            crate::diorama::DioramaEvent::Route(route) => self.open_pane(
                PaneKind::Hosted {
                    module: "vv".into(),
                    props: json!({ "route": route }),
                },
                window,
                cx,
            ),
            crate::diorama::DioramaEvent::Terminal { cwd, title } => {
                self.open_terminal_at(PathBuf::from(cwd), Some(title), None, window, cx, |_| {});
            }
        }
    }

    fn on_global_rail(&mut self, rail_width: f32, cx: &mut Context<Self>) {
        crate::hosted::perf::record_viewport_sync("global_rail");
        let next = rail_width.clamp(56.0, 80.0);
        if (self.chrome.global_rail_width - next).abs() > 0.01 {
            self.chrome.global_rail_width = next;
            cx.notify();
        }
    }

    fn on_global_modal(&mut self, active: bool, window: &mut Window, cx: &mut Context<Self>) {
        if self.chrome.modal_overlay == active {
            return;
        }
        self.chrome.modal_overlay = active;
        if active {
            crate::host::restore_window_first_responder();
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
        let had_wb = self.chrome.whiteboard_viewport.active;
        let slot_cleared = self.chrome.set_native_route(next_route);
        if had_wb
            && !self.chrome.whiteboard_viewport.active
            && let Some(voice) = cx.global::<crate::hosted::BridgeHub>().0.server().voice()
        {
            voice.set_viewport_context(None);
        }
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
            NativeRoute::Notes => "notes",
        };
        crate::hosted::perf::record_global_route(&path, surface, started.elapsed().as_secs_f64() * 1_000.0);
    }

    fn code_select_path(&mut self, path: PathBuf, window: &mut Window, cx: &mut Context<Self>) {
        self.with_project_at(path, window, cx, move |s, result, window, cx| match result {
            Ok(id) => {
                s.activate_project(id, window, cx);
                s.push_sidebar(cx);
            }
            Err(error) => tracing::warn!(error = %error, "failed to select repository/worktree for /code"),
        });
    }

    #[allow(clippy::too_many_arguments)]
    fn update_whiteboard_viewport(
        &mut self,
        active: bool,
        left: f32,
        top: f32,
        width: f32,
        height: f32,
        note_id: Option<String>,
        title: Option<String>,
        seq: i64,
        read_only: bool,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        // Reject stale activations from a keep-alive or unmounting Notes view after navigating away.
        let allowed = active && self.chrome.native_route == NativeRoute::Notes;
        if allowed {
            crate::hosted::perf::record_viewport_sync("whiteboard_viewport");
        }
        self.chrome.whiteboard_viewport.active = allowed;
        self.chrome.whiteboard_viewport.left = left.max(0.0);
        self.chrome.whiteboard_viewport.top = top.max(0.0);
        self.chrome.whiteboard_viewport.width = width.max(0.0);
        self.chrome.whiteboard_viewport.height = height.max(0.0);
        if !allowed || width <= 1.0 || height <= 1.0 {
            if let Some(voice) = cx.global::<crate::hosted::BridgeHub>().0.server().voice() {
                voice.set_viewport_context(None);
            }
            cx.notify();
            return;
        }
        let note_id = note_id.unwrap_or_default();
        let title = title.unwrap_or_default();
        if self.chrome.whiteboard_viewport.view.is_none() {
            let view = cx.new(|cx| crate::whiteboard::WhiteboardView::new(note_id.clone(), &title, "", 0, read_only, cx));
            let sub = cx.subscribe_in(&view, window, |this, view_ent, event: &crate::whiteboard::WhiteboardEvent, _, cx| match event {
                crate::whiteboard::WhiteboardEvent::PersistBoard { note_id, board_json } => {
                    let server = cx.global::<crate::hosted::BridgeHub>().0.server().clone();
                    let note_id_owned = note_id.clone();
                    let payload = json!({
                        "id": note_id,
                        "files": [{
                            "path": "structure/board.json",
                            "content": board_json,
                            "mime": "application/json",
                        }],
                    });
                    let view_weak = view_ent.downgrade();
                    cx.spawn(async move |shell, cx| {
                        let res = cx
                            .background_executor()
                            .spawn(async move {
                                server
                                    .call_with(vibevalley_server::CallerContext::default(), "note.file.write".to_owned(), payload)
                                    .await
                            })
                            .await;
                        if let Some(val) = res.data
                            && let Ok(written) = serde_json::from_value::<vibevalley_protocol::NoteFileWriteResult>(val)
                        {
                            let next_seq = written.seq;
                            let _ = view_weak.update(cx, |v, _| v.mark_persisted_seq(&note_id_owned, next_seq));
                            let _ = shell.update(cx, |s, _| {
                                if s.chrome.whiteboard_viewport.loaded.as_ref().is_some_and(|(id, _)| id == &note_id_owned) {
                                    s.chrome.whiteboard_viewport.loaded = Some((note_id_owned, next_seq));
                                }
                            });
                        }
                    })
                    .detach();
                }
                crate::whiteboard::WhiteboardEvent::ViewportContext(ctx) => {
                    if this.chrome.native_route == NativeRoute::Notes
                        && let Some(voice) = cx.global::<crate::hosted::BridgeHub>().0.server().voice()
                    {
                        voice.set_viewport_context(Some(ctx.clone()));
                    }
                }
                crate::whiteboard::WhiteboardEvent::StartLiveAssistant { note_id } => {
                    let owner = format!("wb-meeting-{note_id}");
                    let current = crate::live_voice::state(&owner);
                    if current.phase == vibevalley_protocol::HostLiveVoicePhase::Idle {
                        if let Some(voice) = cx.global::<crate::hosted::BridgeHub>().0.server().voice() {
                            voice.set_viewport_context(Some(view_ent.read(cx).voice_viewport_context()));
                            if let Err(err) = crate::live_voice::start(voice, owner) {
                                tracing::warn!(error = %err, "failed to start MOSS Live from whiteboard dock");
                            }
                        }
                    } else if current.phase == vibevalley_protocol::HostLiveVoicePhase::Live {
                        let _ = crate::live_voice::mute(&owner, !current.muted);
                    }
                }
            });
            if let Some(voice) = cx.global::<crate::hosted::BridgeHub>().0.server().voice()
                && let Some(mut rx) = voice.subscribe_canvas_commands()
            {
                let view_weak = view.downgrade();
                cx.spawn(async move |_shell, cx| {
                    loop {
                        match rx.recv().await {
                            Ok(cmd) => {
                                if view_weak.update(cx, |v, cx| v.apply_voice_command(cmd, cx)).is_err() {
                                    break;
                                }
                            }
                            Err(tokio::sync::broadcast::error::RecvError::Lagged(skipped)) => {
                                tracing::warn!(skipped, "whiteboard voice command receiver lagged");
                            }
                            Err(tokio::sync::broadcast::error::RecvError::Closed) => break,
                        }
                    }
                })
                .detach();
            }
            self.chrome.whiteboard_viewport.view = Some(view);
            self.chrome.whiteboard_viewport._sub = Some(sub);
        }
        let needs_fetch = !note_id.is_empty()
            && self
                .chrome
                .whiteboard_viewport
                .loaded
                .as_ref()
                .is_none_or(|(loaded_id, loaded_seq)| loaded_id != &note_id || seq > *loaded_seq);
        if needs_fetch {
            self.chrome.whiteboard_viewport.fetch_gen = self.chrome.whiteboard_viewport.fetch_gen.wrapping_add(1);
            let fetch_gen = self.chrome.whiteboard_viewport.fetch_gen;
            let server = cx.global::<crate::hosted::BridgeHub>().0.server().clone();
            let note_id_req = note_id.clone();
            let title_req = title.clone();
            let payload = json!({
                "id": note_id_req,
                "path": "structure/board.json",
            });
            cx.spawn(async move |shell, cx| {
                let res = cx
                    .background_executor()
                    .spawn(async move {
                        server
                            .call_with(vibevalley_server::CallerContext::default(), "note.file.get".to_owned(), payload)
                            .await
                    })
                    .await;
                let board_json = if let Some(val) = res.data {
                    serde_json::from_value::<vibevalley_protocol::NoteFileContent>(val)
                        .map(|f| f.content)
                        .unwrap_or_default()
                } else {
                    String::new()
                };
                let _ = shell.update(cx, |s, cx| {
                    if s.chrome.whiteboard_viewport.fetch_gen != fetch_gen || s.chrome.native_route != NativeRoute::Notes {
                        return;
                    }
                    s.chrome.whiteboard_viewport.loaded = Some((note_id_req.clone(), seq));
                    if let Some(view) = s.chrome.whiteboard_viewport.view.clone() {
                        view.update(cx, |v, cx| v.sync_board(&note_id_req, &title_req, &board_json, seq, read_only, cx));
                        if let Some(voice) = cx.global::<crate::hosted::BridgeHub>().0.server().voice() {
                            voice.set_viewport_context(Some(view.read(cx).voice_viewport_context()));
                        }
                    }
                });
            })
            .detach();
        } else if let Some(view) = self.chrome.whiteboard_viewport.view.clone()
            && !note_id.is_empty()
            && let Some(voice) = cx.global::<crate::hosted::BridgeHub>().0.server().voice()
        {
            voice.set_viewport_context(Some(view.read(cx).voice_viewport_context()));
        }
        cx.notify();
    }

    #[allow(clippy::too_many_arguments)]
    fn update_code_viewport(
        &mut self,
        active: bool,
        left: f32,
        top: f32,
        kind: HostCodeViewportKind,
        path: Option<String>,
        staged: bool,
        commit_id: Option<String>,
        mode: Option<String>,
        ignore_whitespace: bool,
        word_wrap: bool,
        _window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        // Reject stale activations from a keep-alive or unmounting Code view after navigating away.
        let allowed = active && self.chrome.native_route == NativeRoute::Code;
        if allowed {
            crate::hosted::perf::record_viewport_sync("code_viewport");
        }
        self.chrome.code_viewport.active = allowed;
        self.chrome.code_viewport.left = left.max(self.chrome.global_rail_width);
        self.chrome.code_viewport.top = top.max(0.0);
        self.chrome.code_viewport.kind = kind;
        if !allowed || matches!(kind, HostCodeViewportKind::Empty) {
            cx.notify();
            return;
        }
        let Some(active_root) = self.workspace.ws.active().map(|p| p.root().to_path_buf()) else {
            cx.notify();
            return;
        };
        match kind {
            HostCodeViewportKind::Empty => {}
            HostCodeViewportKind::Diff => {
                let spec = if let Some(id) = commit_id.filter(|s| !s.is_empty()) {
                    DiffSpec::Commit { id }
                } else if staged {
                    DiffSpec::Staged
                } else {
                    DiffSpec::Uncommitted
                };
                let rel_path = path.filter(|s| !s.is_empty()).map(PathBuf::from);
                let diff_mode = match mode.as_deref() {
                    Some("split") => Some(DiffMode::Split),
                    Some("unified") => Some(DiffMode::Unified),
                    _ => None,
                };
                let options = DiffViewOptions {
                    mode: diff_mode,
                    ignore_whitespace,
                    word_wrap,
                };
                if let Some(existing) = self.chrome.code_viewport.diff.clone() {
                    existing.update(cx, |v, cx| {
                        v.set_target(active_root, spec, rel_path, options, cx);
                    });
                } else {
                    let view = cx.new(|cx| DiffView::new(active_root.clone(), spec.clone(), rel_path.clone(), cx));
                    if diff_mode.is_some() || ignore_whitespace || word_wrap {
                        view.update(cx, |v, cx| {
                            v.set_target(active_root, spec, rel_path, options, cx);
                        });
                    }
                    let sub = cx.subscribe(&view, |this, _, _: &crate::diff::DiffChanged, cx| {
                        if let Some(id) = this.workspace.ws.active_id() {
                            this.refresh_git(id, cx);
                        }
                    });
                    self.chrome.code_viewport.diff = Some(view);
                    self.chrome.code_viewport._diff_sub = Some(sub);
                }
            }
            HostCodeViewportKind::File => {
                let Some(raw_path) = path.filter(|s| !s.is_empty()) else {
                    self.chrome.code_viewport.kind = HostCodeViewportKind::Empty;
                    cx.notify();
                    return;
                };
                let full_path = {
                    let p = PathBuf::from(&raw_path);
                    if p.is_absolute() { p } else { active_root.join(p) }
                };
                let already_same = self.chrome.code_viewport.file.as_ref().is_some_and(|(p, _)| *p == full_path);
                if !already_same {
                    let view = cx.new(|cx| FileViewer::new(full_path.clone(), cx));
                    self.chrome.code_viewport.file = Some((full_path, view));
                }
            }
        }
        cx.notify();
    }

    fn on_show_panel(&mut self, panel: crate::hosted::Panel, window: &mut Window, cx: &mut Context<Self>) {
        if self.chrome.panel == panel && self.chrome.inspector_open {
            return;
        }
        self.chrome.panel = panel;
        self.chrome.inspector_open = true;
        self.sync_inspector(window, cx);
        self.push_sidebar(cx);
        cx.notify();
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
