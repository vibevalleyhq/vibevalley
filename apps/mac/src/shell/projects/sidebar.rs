use gpui::Context;
use vibevalley_protocol::host_frames;
use vibevalley_workspace::PaneKind;

use crate::hosted::EncodedFrame;
use crate::hosted::frames::{self, RailProject};
use crate::shell::pane_entity::PaneEntity;
use crate::shell::slots::ProjectView;

use super::super::Shell;
use super::SidebarTopics;

impl Shell {
    pub fn push_sidebar(&mut self, cx: &mut Context<Self>) {
        self.push_sidebar_topics(SidebarTopics::ALL, cx);
    }

    /// Coalesces all sidebar/inspector/workbench topic pushes made during a GPUI effect batch into
    /// a single encode + push pass before paint, avoiding duplicate frame serialization when
    /// multiple state transitions fire back-to-back in the same turn.
    pub(in crate::shell) fn push_sidebar_topics(&mut self, topics: SidebarTopics, cx: &mut Context<Self>) {
        if topics.is_empty() {
            return;
        }
        self.workspace.pending_sidebar_topics.merge(topics);
        if self.workspace.sidebar_flush_scheduled {
            return;
        }
        self.workspace.sidebar_flush_scheduled = true;
        let entity = cx.entity().downgrade();
        cx.defer(move |cx| {
            let _ = entity.update(cx, |this, cx| this.flush_sidebar_topics(cx));
        });
    }

    fn flush_sidebar_topics(&mut self, cx: &mut Context<Self>) {
        self.workspace.sidebar_flush_scheduled = false;
        let topics = std::mem::take(&mut self.workspace.pending_sidebar_topics);
        if topics.is_empty() {
            return;
        }
        if topics.rail {
            self.publish_host_debug(cx);
        }
        let sidebar_ready = self.shown_sidebar().is_some_and(|view| view.read(cx).is_ready());
        let workbench_ready = self.workspace.workbench_ready;
        let has_files_pane = self
            .workspace
            .panes
            .values()
            .any(|slot| matches!(&slot.entity, PaneEntity::Hosted(v) if v.read(cx).view_name() == FILES_PANE_VIEW));
        if !sidebar_ready && !workbench_ready && !has_files_pane {
            return;
        }
        let companion_open = self
            .workspace
            .ws
            .active()
            .and_then(|p| p.layout.active_session())
            .is_some_and(|s| s.is_companion_visible());
        let rail = ((sidebar_ready || workbench_ready) && topics.rail).then(|| {
            let rail_items: Vec<RailProject> = self
                .workspace
                .ws
                .projects()
                .iter()
                .map(|p| {
                    let pv = self.workspace.projects.get(&p.id());
                    let summary = self.workspace.git_summaries.get(&p.id());
                    let worktrees_src = pv.map(|v| &v.worktrees).filter(|w| !w.is_empty()).or(summary.map(|s| &s.worktrees));
                    let branch = pv
                        .and_then(|v| v.status.as_ref()?.branch.clone())
                        .or_else(|| summary.and_then(|s| s.branch.clone()));
                    let main_root = worktrees_src.and_then(|ws| ws.iter().find(|w| w.is_main).map(|w| w.path.to_string_lossy().into_owned()));
                    let worktrees = worktrees_src
                        .map(|ws| {
                            ws.iter()
                                .map(|w| vibevalley_protocol::HostRailWorktree {
                                    path: w.path.to_string_lossy().into_owned(),
                                    branch: w.branch.clone(),
                                    main: w.is_main,
                                })
                                .collect::<Vec<_>>()
                        })
                        .unwrap_or_default();
                    let active_chat_id = p.layout.active_session().map(|s| s.chat.id);
                    let active_tab = p.layout.active_tab().map(|t| t.id);
                    let names = super::super::numbered_titles(self, p.layout.tabs(), cx);
                    let tabs: Vec<vibevalley_protocol::HostRailTab> = p
                        .layout
                        .tabs()
                        .map(|t| {
                            let title = names.get(&t.id).cloned().unwrap_or_else(|| super::super::tab_title(self, t, cx));
                            let (kind, running, running_state, running_agent, running_label, attention) = match &t.kind {
                                PaneKind::Terminal { terminal_id, .. } => {
                                    let status = self
                                        .workspace
                                        .terminals
                                        .get(terminal_id)
                                        .map(|v| v.view.read(cx).terminal_status())
                                        .unwrap_or_default();
                                    let att = p.terminal(terminal_id).is_some_and(|e| e.attention);
                                    let running_label = if status.is_coding_agent() {
                                        status
                                            .agent
                                            .as_deref()
                                            .map(|agent| v_gpui::terminal::agent_display_name(agent, status.label.as_deref().unwrap_or(agent)))
                                    } else {
                                        status.label
                                    };
                                    let state = match status.state {
                                        v_gpui::terminal::RunningState::Working => vibevalley_protocol::HostRailRunningState::Working,
                                        v_gpui::terminal::RunningState::Ready => vibevalley_protocol::HostRailRunningState::Ready,
                                        v_gpui::terminal::RunningState::Idle => vibevalley_protocol::HostRailRunningState::Idle,
                                    };
                                    (
                                        "terminal",
                                        status.state == v_gpui::terminal::RunningState::Working,
                                        state,
                                        status.agent,
                                        running_label,
                                        att,
                                    )
                                }
                                PaneKind::Chat { runtime, .. } => {
                                    let st = self.workspace.chat_statuses.get(&(p.id(), t.id));
                                    let raw = st.map(|s| s.status.as_str()).filter(|s| !s.is_empty()).unwrap_or("ready");
                                    let state = match raw {
                                        "working" => vibevalley_protocol::HostRailRunningState::Working,
                                        "idle" => vibevalley_protocol::HostRailRunningState::Idle,
                                        _ => vibevalley_protocol::HostRailRunningState::Ready,
                                    };
                                    let att = st.is_some_and(|s| s.attention);
                                    (
                                        "chat",
                                        state == vibevalley_protocol::HostRailRunningState::Working,
                                        state,
                                        Some(runtime.clone()),
                                        None,
                                        att,
                                    )
                                }
                                PaneKind::Trajectory => ("trajectory", false, vibevalley_protocol::HostRailRunningState::Idle, None, None, false),
                                PaneKind::Files => ("files", false, vibevalley_protocol::HostRailRunningState::Idle, None, None, false),
                                PaneKind::File { .. } => ("file", false, vibevalley_protocol::HostRailRunningState::Idle, None, None, false),
                                PaneKind::Diff { .. } => ("diff", false, vibevalley_protocol::HostRailRunningState::Idle, None, None, false),
                                PaneKind::Hosted { .. } => ("hosted", false, vibevalley_protocol::HostRailRunningState::Idle, None, None, false),
                                PaneKind::Diorama { .. } => ("diorama", false, vibevalley_protocol::HostRailRunningState::Idle, None, None, false),
                            };
                            let tab_session_id = match &t.kind {
                                PaneKind::Chat { session_id, .. } if !session_id.is_empty() => Some(session_id.clone()),
                                _ => None,
                            };
                            let is_active = if matches!(&t.kind, PaneKind::Chat { .. }) {
                                active_chat_id == Some(t.id)
                            } else {
                                active_tab == Some(t.id)
                            };
                            vibevalley_protocol::HostRailTab {
                                id: t.id,
                                title,
                                active: is_active,
                                kind: kind.to_string(),
                                running: Some(running),
                                running_state: Some(running_state),
                                running_agent,
                                running_label,
                                attention: Some(attention),
                                session_id: tab_session_id,
                            }
                        })
                        .collect();
                    RailProject {
                        id: p.id(),
                        name: &p.info.name,
                        path: p.root(),
                        active: Some(p.id()) == self.workspace.ws.active_id(),
                        attention: p.needs_attention() || self.workspace.chat_statuses.iter().any(|((pid, _), st)| *pid == p.id() && st.attention),
                        terminals: p.live_terminals(),
                        branch,
                        main_root,
                        worktrees: Some(worktrees),
                        tabs: Some(tabs),
                    }
                })
                .collect();
            EncodedFrame::encode::<host_frames::Rail>(&frames::rail(&rail_items, self.chrome.panel, Some(companion_open)))
        });
        let code_ready = workbench_ready && self.chrome.is_code();
        let active_id = self.workspace.ws.active_id();
        let active_pv = (has_files_pane || code_ready)
            .then(|| active_id.and_then(|id| self.workspace.projects.get(&id)))
            .flatten();
        let files = ((has_files_pane || code_ready) && topics.files).then(|| {
            let frame = match active_pv {
                Some(pv) => frames::file_tree(&pv.tree, &pv.tones),
                None => frames::empty_file_tree(!self.workspace.loaded),
            };
            EncodedFrame::encode::<host_frames::Files>(&frame)
        });
        let git = ((has_files_pane || code_ready) && topics.git).then(|| {
            let frame = match active_pv {
                Some(pv) => git_frame(pv, self.workspace.latest_sessions.as_deref(), self.workspace.latest_board.as_deref()),
                None => frames::empty_git_panel(!self.workspace.loaded),
            };
            EncodedFrame::encode::<host_frames::Git>(&frame)
        });
        if let Some(r) = &rail {
            if sidebar_ready && let Some(view) = self.shown_sidebar() {
                view.update(cx, |v, cx| {
                    v.push_encoded(r, cx);
                });
            }
            if workbench_ready {
                self.chrome.workbench.update(cx, |v, cx| {
                    v.push_encoded(r, cx);
                });
            }
        }
        if code_ready && (files.is_some() || git.is_some()) {
            self.chrome.workbench.update(cx, |v, cx| {
                if let Some(f) = &files {
                    v.push_encoded(f, cx);
                }
                if let Some(g) = &git {
                    v.push_encoded(g, cx);
                }
            });
        }
        if topics.git || topics.files || topics.rail {
            self.push_chat_pane_context(topics, rail.as_ref(), active_id, files.as_ref(), git.as_ref(), cx);
        }
    }

    /// Each workspace chat pane shows its own project's branch, uncommitted lines, file tree, and
    /// open tabs (so `@` mentions can prioritize active/open split tabs), whether or not the
    /// inspector is open or that project is active.
    pub(in crate::shell) fn push_git_to_chat_panes(&self, cx: &mut Context<Self>) {
        self.push_chat_pane_context(
            SidebarTopics {
                rail: true,
                files: true,
                git: true,
            },
            None,
            None,
            None,
            None,
            cx,
        );
    }

    fn push_chat_pane_context(
        &self,
        topics: SidebarTopics,
        prebuilt_rail: Option<&EncodedFrame>,
        active_id: Option<vibevalley_workspace::ProjectId>,
        active_files: Option<&EncodedFrame>,
        active_git: Option<&EncodedFrame>,
        cx: &mut Context<Self>,
    ) {
        let mut built_rail: Option<EncodedFrame> = None;
        let mut git_by_project: std::collections::HashMap<vibevalley_workspace::ProjectId, EncodedFrame> = std::collections::HashMap::new();
        let mut files_by_project: std::collections::HashMap<vibevalley_workspace::ProjectId, EncodedFrame> = std::collections::HashMap::new();
        for ((pid, _), slot) in &self.workspace.panes {
            let PaneEntity::Hosted(view) = &slot.entity else { continue };
            let view_name = view.read(cx).view_name();
            if view_name != CHAT_PANE_VIEW && view_name != FILES_PANE_VIEW {
                continue;
            }
            let Some(pv) = self.workspace.projects.get(pid) else { continue };
            let reuse_active = active_id == Some(*pid);
            let git_ref = if topics.git {
                if reuse_active && let Some(g) = active_git {
                    Some(g)
                } else {
                    Some(git_by_project.entry(*pid).or_insert_with(|| {
                        EncodedFrame::encode::<host_frames::Git>(&git_frame(
                            pv,
                            self.workspace.latest_sessions.as_deref(),
                            self.workspace.latest_board.as_deref(),
                        ))
                    }) as &EncodedFrame)
                }
            } else {
                None
            };
            let files_ref = if topics.files {
                if reuse_active && let Some(f) = active_files {
                    Some(f)
                } else {
                    Some(
                        files_by_project
                            .entry(*pid)
                            .or_insert_with(|| EncodedFrame::encode::<host_frames::Files>(&frames::file_tree(&pv.tree, &pv.tones)))
                            as &EncodedFrame,
                    )
                }
            } else {
                None
            };
            let rail_ref = if topics.rail {
                if let Some(r) = prebuilt_rail {
                    Some(r)
                } else {
                    if built_rail.is_none() {
                        let app: &gpui::App = &*cx;
                        let rail_items: Vec<RailProject<'_>> = self
                            .workspace
                            .ws
                            .projects()
                            .iter()
                            .map(|p| {
                                let active_chat = p.layout.active_session().map(|s| s.chat.id);
                                let active_tab = p.layout.active_tab().map(|t| t.id);
                                let tabs: Vec<vibevalley_protocol::HostRailTab> = p
                                    .layout
                                    .tabs()
                                    .map(|t| {
                                        let (title, kind) = match &t.kind {
                                            PaneKind::File { path, .. } => (path.to_string_lossy().into_owned(), "file"),
                                            PaneKind::Diff { .. } => (super::super::tab_title(self, t, app), "diff"),
                                            PaneKind::Chat { .. } => (super::super::tab_title(self, t, app), "chat"),
                                            PaneKind::Trajectory => (super::super::tab_title(self, t, app), "trajectory"),
                                            PaneKind::Files => (super::super::tab_title(self, t, app), "files"),
                                            PaneKind::Terminal { .. } => (super::super::tab_title(self, t, app), "terminal"),
                                            PaneKind::Hosted { .. } => (super::super::tab_title(self, t, app), "hosted"),
                                            PaneKind::Diorama { .. } => (super::super::tab_title(self, t, app), "diorama"),
                                        };
                                        let tab_session_id = match &t.kind {
                                            PaneKind::Chat { session_id, .. } if !session_id.is_empty() => Some(session_id.clone()),
                                            _ => None,
                                        };
                                        let is_active = if matches!(&t.kind, PaneKind::Chat { .. }) {
                                            active_chat == Some(t.id)
                                        } else {
                                            active_tab == Some(t.id)
                                        };
                                        vibevalley_protocol::HostRailTab {
                                            id: t.id,
                                            title,
                                            active: is_active,
                                            kind: kind.to_string(),
                                            running: None,
                                            running_state: None,
                                            running_agent: None,
                                            running_label: None,
                                            attention: None,
                                            session_id: tab_session_id,
                                        }
                                    })
                                    .collect();
                                RailProject {
                                    id: p.id(),
                                    name: &p.info.name,
                                    path: p.root(),
                                    active: Some(p.id()) == self.workspace.ws.active_id(),
                                    attention: false,
                                    terminals: p.live_terminals(),
                                    branch: None,
                                    main_root: None,
                                    worktrees: None,
                                    tabs: Some(tabs),
                                }
                            })
                            .collect();
                        let companion_open = self
                            .workspace
                            .ws
                            .active()
                            .and_then(|p| p.layout.active_session())
                            .is_some_and(|s| s.is_companion_visible());
                        built_rail = Some(EncodedFrame::encode::<host_frames::Rail>(&frames::rail(
                            &rail_items,
                            self.chrome.panel,
                            Some(companion_open),
                        )));
                    }
                    built_rail.as_ref()
                }
            } else {
                None
            };
            view.update(cx, |v, cx| {
                if let Some(g) = git_ref {
                    v.push_encoded(g, cx);
                }
                if let Some(f) = files_ref {
                    v.push_encoded(f, cx);
                }
                if let Some(r) = rail_ref {
                    v.push_encoded(r, cx);
                }
            });
        }
    }
}

/// The hosted view name of a workspace chat pane.
pub(in crate::shell) const CHAT_PANE_VIEW: &str = "workspace-chat";
/// The hosted view name of a session's right-companion trajectory pane.
pub(in crate::shell) const TRAJECTORY_PANE_VIEW: &str = "workspace-trajectory";
/// The hosted view name of a session's right-companion project files & git pane.
pub(in crate::shell) const FILES_PANE_VIEW: &str = "workspace-files";

fn git_frame(
    pv: &ProjectView,
    sessions: Option<&vibevalley_protocol::SessionsSlice>,
    board: Option<&vibevalley_protocol::BoardSlice>,
) -> vibevalley_protocol::HostGitPanelFrame {
    frames::git_panel(&frames::GitView {
        status: pv.status.as_ref(),
        branches: &pv.branches,
        worktrees: &pv.worktrees,
        worktree_activity: &pv.worktree_activity,
        current_root: pv.repo_root.as_deref(),
        log: &pv.log,
        lines: pv.lines,
        last_fetched_at: pv.last_fetched_at,
        error: pv.git_error.as_deref(),
        busy: pv.git_busy,
        sessions: sessions.map(|s| s.sessions.as_slice()).unwrap_or(&[]),
        issues: board.map(|b| b.issues.as_slice()).unwrap_or(&[]),
    })
}
