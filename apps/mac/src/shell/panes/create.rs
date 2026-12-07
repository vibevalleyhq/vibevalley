use std::path::{Path, PathBuf};

use gpui::{AppContext as _, Context, Window};
use serde_json::json;
use vibevalley_workspace::{PaneKind, ProjectId, TabId};

use crate::hosted::HostedView;
use crate::hosted::adapters::detail_pane::{DetailPaneEvent, DetailView};
use crate::hosted::adapters::markdown_pane::{MarkdownPaneEvent, MarkdownView};
use crate::platform::theme::Ui;
use crate::shell::pane_entity::PaneEntity;
use v_gpui::diff::DiffView;
use v_gpui::terminal::SpawnSpec;
use v_gpui::viewer::FileViewer;

use super::super::{PaneSlot, Shell};

/// Maximum number of inactive document panes (`File`/`Markdown`/`Diff`) retained in memory (#250).
const MAX_CACHED_DOCUMENT_PANES: usize = 12;

impl Shell {
    /// Creates the entities for every visible tab of the active project once `/workspace` is shown, and
    /// evicts excess inactive document panes beyond [`MAX_CACHED_DOCUMENT_PANES`].
    pub fn ensure_panes(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if !super::super::should_ensure_workspace_panes(self.chrome.is_workspace()) {
            return;
        }
        let Some(pid) = self.workspace.ws.active_id() else { return };
        let Some(project) = self.workspace.ws.active() else { return };
        let session_meta = project.layout.active_session().map(|s| {
            (
                s.session_id().to_string(),
                s.cwd().map(Path::to_path_buf).unwrap_or_else(|| project.root().to_path_buf()),
            )
        });
        let visible: Vec<(TabId, PaneKind)> = project.layout.visible_tabs().into_iter().map(|t| (t.id, t.kind.clone())).collect();
        let visible_keys: std::collections::HashSet<(ProjectId, TabId)> = visible.iter().map(|(tab, _)| (pid, *tab)).collect();
        let root = project.root().to_path_buf();
        let (active_sid, active_cwd) = session_meta.unwrap_or_else(|| (String::new(), root.clone()));
        for (tab, kind) in visible {
            match kind {
                PaneKind::Terminal { terminal_id, .. } => {
                    if self.workspace.terminals.contains_key(&terminal_id) {
                        continue;
                    }
                    let saved = self.workspace.ws.active_mut().and_then(|p| p.take_restorable(&terminal_id));
                    let spec = match saved {
                        Some(saved) => SpawnSpec {
                            cwd: if saved.cwd.is_dir() { saved.cwd.clone() } else { active_cwd.clone() },
                            project_root: Some(root.clone()),
                            program: None,
                            args: Vec::new(),
                            env: Vec::new(),
                            history: Some(saved.scrollback).filter(|s| !s.trim().is_empty()),
                            title: saved.title.clone(),
                            hooks: Default::default(),
                        },
                        None => SpawnSpec {
                            project_root: Some(root.clone()),
                            ..SpawnSpec::shell(active_cwd.clone())
                        },
                    };
                    let slot = self.make_terminal(&terminal_id, spec, window, cx);
                    self.workspace.terminals.insert(terminal_id, slot);
                }
                kind => {
                    if self.workspace.panes.contains_key(&(pid, tab)) {
                        continue;
                    }
                    let pane = self.make_pane(pid, tab, &root, &active_sid, &active_cwd, kind, window, cx);
                    self.workspace.panes.insert((pid, tab), pane);
                }
            }
        }
        let doc_pane_count = self
            .workspace
            .panes
            .values()
            .filter(|slot| {
                matches!(
                    slot.entity,
                    PaneEntity::File(_) | PaneEntity::Markdown(_) | PaneEntity::Detail(_) | PaneEntity::Diff(_)
                )
            })
            .count();
        if doc_pane_count > MAX_CACHED_DOCUMENT_PANES {
            let mut to_evict = doc_pane_count - MAX_CACHED_DOCUMENT_PANES;
            let candidates: Vec<(ProjectId, TabId)> = self
                .workspace
                .panes
                .iter()
                .filter(|(key, slot)| {
                    !visible_keys.contains(key)
                        && matches!(
                            slot.entity,
                            PaneEntity::File(_) | PaneEntity::Markdown(_) | PaneEntity::Detail(_) | PaneEntity::Diff(_)
                        )
                })
                .map(|(key, _)| *key)
                .collect();
            for key in candidates {
                if to_evict == 0 {
                    break;
                }
                self.workspace.panes.remove(&key);
                to_evict -= 1;
            }
        }
    }

    #[allow(clippy::too_many_arguments)]
    fn make_pane(
        &mut self,
        pid: ProjectId,
        tab: TabId,
        root: &Path,
        active_sid: &str,
        active_cwd: &Path,
        kind: PaneKind,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> PaneSlot {
        let dark = Ui::get(cx).colors.dark;
        match kind {
            PaneKind::Chat {
                session_id,
                runtime,
                cwd,
                title,
            } => {
                let mut params = serde_json::Map::new();
                params.insert("tabId".into(), json!(tab));
                params.insert("sessionId".into(), json!(session_id));
                params.insert("runtime".into(), json!(runtime));
                params.insert("cwd".into(), json!(cwd));
                if let Some(title) = title {
                    params.insert("title".into(), json!(title));
                }
                let view = cx.new(|cx| HostedView::new(super::super::projects::CHAT_PANE_VIEW, params, dark, window, cx));
                let sub = self.subscribe_hosted(&view, window, cx);
                PaneSlot {
                    entity: PaneEntity::Hosted(view),
                    _sub: sub,
                }
            }
            PaneKind::Trajectory => {
                let mut params = serde_json::Map::new();
                params.insert("tabId".into(), json!(tab));
                params.insert("sessionId".into(), json!(active_sid));
                params.insert("cwd".into(), json!(active_cwd));
                let view = cx.new(|cx| HostedView::new(super::super::projects::TRAJECTORY_PANE_VIEW, params, dark, window, cx));
                let sub = self.subscribe_hosted(&view, window, cx);
                PaneSlot {
                    entity: PaneEntity::Hosted(view),
                    _sub: sub,
                }
            }
            PaneKind::Files => {
                let mut params = serde_json::Map::new();
                params.insert("tabId".into(), json!(tab));
                params.insert("cwd".into(), json!(active_cwd));
                let view = cx.new(|cx| HostedView::new(super::super::projects::FILES_PANE_VIEW, params, dark, window, cx));
                let sub = self.subscribe_hosted(&view, window, cx);
                PaneSlot {
                    entity: PaneEntity::Hosted(view),
                    _sub: sub,
                }
            }
            PaneKind::File { path } => {
                let view = cx.new(|cx| FileViewer::new(path, cx));
                let sub = cx.subscribe_in(&view, window, |this, view, event: &v_gpui::viewer::ViewerEvent, window, cx| match event {
                    v_gpui::viewer::ViewerEvent::OpenInEditor(target) => {
                        let path = view.read(cx).path().to_path_buf();
                        this.open_in_editor_target(&path, target.clone(), window, cx);
                    }
                    v_gpui::viewer::ViewerEvent::Preview => {
                        let path = view.read(cx).path().to_path_buf();
                        this.open_pane(
                            PaneKind::Hosted {
                                module: "markdown".into(),
                                props: json!({ "path": path }),
                            },
                            window,
                            cx,
                        );
                    }
                    v_gpui::viewer::ViewerEvent::Reveal => {
                        let path = view.read(cx).path().to_path_buf();
                        Self::bg(cx, move || crate::platform::host::reveal(&path), |_, _, _| {});
                    }
                });
                PaneSlot {
                    entity: PaneEntity::File(view),
                    _sub: sub,
                }
            }
            PaneKind::Diff { spec, path, repo } => {
                let repo = repo.unwrap_or_else(|| root.to_path_buf());
                let view = cx.new(|cx| DiffView::new(repo, crate::shell::adapters::to_gpui_diff_spec(spec), path, cx));
                let sub = cx.subscribe(&view, move |this: &mut Shell, _, _: &v_gpui::diff::DiffChanged, cx| {
                    this.refresh_git(pid, cx);
                });
                PaneSlot {
                    entity: PaneEntity::Diff(view),
                    _sub: sub,
                }
            }
            PaneKind::Hosted { module, props } if module == "markdown" => {
                let path = props.get("path").and_then(|p| p.as_str()).map(PathBuf::from).unwrap_or_default();
                let view = cx.new(|cx| MarkdownView::new(path, window, cx));
                let sub = cx.subscribe_in(&view, window, |this, view, event: &MarkdownPaneEvent, window, cx| match event {
                    MarkdownPaneEvent::OpenSource => {
                        let path = view.read(cx).path().to_path_buf();
                        this.open_file(path, None, window, cx);
                    }
                    MarkdownPaneEvent::OpenFile(path) => {
                        this.open_file(path.clone(), None, window, cx);
                    }
                    MarkdownPaneEvent::OpenUrl(url) => {
                        if url.starts_with("https://") || url.starts_with("http://") || url.starts_with("mailto:") {
                            cx.open_url(url);
                        }
                    }
                    MarkdownPaneEvent::OpenRoute(route) => {
                        this.navigate_workbench(route, cx);
                    }
                    MarkdownPaneEvent::OpenInEditor(target) => {
                        let path = view.read(cx).path().to_path_buf();
                        this.open_in_editor_target(&path, target.clone(), window, cx);
                    }
                    MarkdownPaneEvent::Reveal => {
                        let path = view.read(cx).path().to_path_buf();
                        Self::bg(cx, move || crate::platform::host::reveal(&path), |_, _, _| {});
                    }
                });
                PaneSlot {
                    entity: PaneEntity::Markdown(view),
                    _sub: sub,
                }
            }
            PaneKind::Hosted { module, props } if module == "detail" => {
                let route = props.get("route").and_then(|r| r.as_str()).unwrap_or("/issues").to_owned();
                let view = cx.new(|cx| DetailView::new(route, window, cx));
                let sub = cx.subscribe_in(&view, window, |this, _, event: &DetailPaneEvent, window, cx| match event {
                    DetailPaneEvent::OpenRoute(route) => {
                        if crate::hosted::adapters::detail_pane::canonical_detail_route(route).is_some() {
                            this.open_detail_tab(route, window, cx);
                        } else {
                            this.navigate_workbench(route, cx);
                        }
                    }
                    DetailPaneEvent::OpenInHub(route) => this.navigate_workbench(route, cx),
                    DetailPaneEvent::OpenUrl(url) => {
                        if url.starts_with("https://") || url.starts_with("http://") || url.starts_with("mailto:") {
                            cx.open_url(url);
                        }
                    }
                    DetailPaneEvent::TitleChanged => cx.notify(),
                });
                PaneSlot {
                    entity: PaneEntity::Detail(view),
                    _sub: sub,
                }
            }
            PaneKind::Hosted { module, props } => {
                let mut params = props.as_object().cloned().unwrap_or_default();
                params.insert("module".into(), json!(module));
                let view = cx.new(|cx| HostedView::new(&module, params, dark, window, cx));
                let sub = self.subscribe_hosted(&view, window, cx);
                PaneSlot {
                    entity: PaneEntity::Hosted(view),
                    _sub: sub,
                }
            }
            PaneKind::Diorama { scene, mut props } => {
                if !props.is_object() {
                    props = json!({});
                }
                if props.get("cwd").is_none() {
                    props["cwd"] = json!(root);
                }
                let view = cx.new(|cx| crate::hosted::adapters::diorama::DioramaView::new(&scene, props, cx));
                let sub = cx.subscribe_in(&view, window, |this, _, event: &crate::hosted::adapters::diorama::DioramaEvent, window, cx| {
                    this.on_diorama_event(event.clone(), window, cx)
                });
                PaneSlot {
                    entity: PaneEntity::Diorama(view),
                    _sub: sub,
                }
            }
            PaneKind::Terminal { .. } => unreachable!("terminals are kept in Shell::workspace.terminals"),
        }
    }
}
