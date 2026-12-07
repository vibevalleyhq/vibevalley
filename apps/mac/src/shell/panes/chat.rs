use std::path::PathBuf;

use gpui::{AppContext as _, Context, Window};
use vibevalley_workspace::{PaneKind, ProjectId, TabId, TerminalHandle, Workspace};

use super::super::Shell;
use super::super::projects::SidebarTopics;
use super::policy::resolve_project_directory;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(in crate::shell) struct BindChatOutcome {
    pub project_id: ProjectId,
    pub layout_dirty: bool,
    pub sid_changed: bool,
}

/// Binds a chat tab's persisted `session_id` and `runtime` inside `ws`.
///
/// When `project_id` is supplied (the pane's owning project), only that project is touched so
/// per-project `TabId` values (`1, 2, ...`) can never collide and overwrite another project's tab.
/// When `project_id` is `None`, the active project is checked first; otherwise binding succeeds
/// only if a single project uniquely owns a chat tab with `tab_id`.
pub(in crate::shell) fn bind_chat_session_in_workspace<T: TerminalHandle>(
    ws: &mut Workspace<T>,
    project_id: Option<ProjectId>,
    tab_id: TabId,
    session_id: &str,
    runtime: Option<&str>,
) -> Option<BindChatOutcome> {
    let target_pid = match project_id {
        Some(pid) => ws
            .project(pid)
            .and_then(|p| p.layout.tab(tab_id))
            .filter(|t| matches!(t.kind, PaneKind::Chat { .. }))
            .map(|_| pid)?,
        None => {
            if let Some(active_id) = ws.active_id()
                && ws
                    .project(active_id)
                    .and_then(|p| p.layout.tab(tab_id))
                    .is_some_and(|t| matches!(t.kind, PaneKind::Chat { .. }))
            {
                active_id
            } else {
                let mut matches = ws
                    .projects()
                    .iter()
                    .filter_map(|p| p.layout.tab(tab_id).filter(|t| matches!(t.kind, PaneKind::Chat { .. })).map(|_| p.id()));
                let first = matches.next()?;
                if matches.next().is_some() {
                    tracing::warn!(tab_id, session_id, "refusing ambiguous cross-project bind_chat_session without project_id");
                    return None;
                }
                first
            }
        }
    };

    let project = ws.project_mut(target_pid)?;
    let vibevalley_workspace::Tab {
        kind: PaneKind::Chat {
            session_id: cur_sid,
            runtime: cur_rt,
            title: cur_title,
            ..
        },
        ..
    } = project.layout.tab_mut(tab_id)?
    else {
        return None;
    };

    let mut layout_dirty = false;
    let mut sid_changed = false;
    if *cur_sid != session_id {
        *cur_sid = session_id.to_owned();
        layout_dirty = true;
        sid_changed = true;
        if session_id.is_empty() {
            *cur_title = None;
        }
    }
    if let Some(rt) = runtime.map(str::trim).filter(|r| !r.is_empty())
        && *cur_rt != rt
    {
        *cur_rt = rt.to_owned();
        layout_dirty = true;
    }

    Some(BindChatOutcome {
        project_id: target_pid,
        layout_dirty,
        sid_changed,
    })
}

impl Shell {
    pub fn new_chat(&mut self, runtime: Option<String>, window: &mut Window, cx: &mut Context<Self>) {
        self.open_chat_tab(runtime, String::new(), window, cx);
    }

    /// A chat session in the active project, on `session_id` when it names one (an empty one starts with the first send).
    pub(crate) fn open_chat_tab(&mut self, runtime: Option<String>, session_id: String, window: &mut Window, cx: &mut Context<Self>) {
        self.show_workspace(cx);
        self.with_workspace_project(window, cx, move |s, id, window, cx| {
            let Ok(id) = id else { return };
            let cwd = s
                .next_terminal_directory(cx)
                .or_else(|| s.workspace.ws.project(id).map(|p| p.root().to_path_buf()));
            let Some(cwd) = cwd else { return };
            let Some(project) = s.workspace.ws.project_mut(id) else { return };
            let runtime = runtime.as_deref().map(str::trim).filter(|r| !r.is_empty()).unwrap_or("antigravity").to_string();
            project.layout.open_chat_session(session_id, runtime, cwd, None);
            s.layout_changed(window, cx);
        });
    }

    pub(in crate::shell) fn focus_existing_chat_session(&mut self, sid: &str, window: &mut Window, cx: &mut Context<Self>) -> bool {
        if sid.is_empty() {
            return false;
        }
        let existing = self
            .workspace
            .ws
            .projects()
            .iter()
            .find_map(|p| p.layout.find_chat_by_session_id(sid).map(|tab_id| (p.id(), tab_id)));
        let Some((proj_id, tab_id)) = existing else {
            return false;
        };
        self.activate_project(proj_id, window, cx);
        if let Some(proj) = self.workspace.ws.project_mut(proj_id) {
            proj.layout.activate(tab_id);
        }
        self.show_workspace(cx);
        self.layout_changed(window, cx);
        true
    }

    /// Routes a click from the Dynamic Island to its exact workspace session, channel, issue, or run detail.
    pub(in crate::shell) fn open_island_target(
        &mut self,
        id: &str,
        target: Option<crate::platform::island::IslandClickTarget>,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        use crate::platform::island::{IslandClickTarget, click_target_for_session};

        let resolved = target.or_else(|| {
            self.workspace
                .latest_sessions
                .as_ref()
                .and_then(|slice| slice.sessions.iter().find(|s| s.id == id))
                .map(click_target_for_session)
        });
        match resolved {
            Some(IslandClickTarget::WorkspaceSession { session_id, cwd, runtime }) => {
                self.open_chat_at(cwd, runtime, Some(session_id), window, cx);
            }
            Some(IslandClickTarget::Route(route)) => {
                self.navigate_workbench(&route, cx);
            }
            None => {
                if !self.focus_existing_chat_session(id, window, cx) {
                    self.navigate_workbench(&format!("/issues/{id}"), cx);
                }
            }
        }
    }

    pub(in crate::shell) fn open_chat_at(
        &mut self,
        cwd: PathBuf,
        runtime: Option<String>,
        session_id: Option<String>,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        let requested_session = session_id.unwrap_or_default().trim().to_string();
        if self.focus_existing_chat_session(&requested_session, window, cx) {
            return;
        }
        if cwd.as_os_str().is_empty() {
            return self.open_chat_tab(runtime, requested_session, window, cx);
        }
        let known_roots: Vec<PathBuf> = self.workspace.ws.projects().iter().map(|p| p.root().to_owned()).collect();
        let window_handle = window.window_handle();
        cx.spawn(async move |this, cx| {
            let resolved = cx.background_spawn(async move { resolve_project_directory(cwd, known_roots) }).await;
            let _ = cx.update_window(window_handle, |_, window, cx| {
                let _ = this.update(cx, |s, cx| match resolved {
                    Ok((directory, target)) => {
                        if s.focus_existing_chat_session(&requested_session, window, cx) {
                            return;
                        }
                        s.with_project_at(target, window, cx, move |s, id, window, cx| {
                            let Ok(id) = id else { return };
                            if s.focus_existing_chat_session(&requested_session, window, cx) {
                                return;
                            }
                            s.activate_project(id, window, cx);
                            s.show_workspace(cx);
                            let Some(project) = s.workspace.ws.project_mut(id) else { return };
                            let runtime = runtime.as_deref().map(str::trim).filter(|r| !r.is_empty()).unwrap_or("antigravity").to_string();
                            project.layout.open_chat_session(requested_session, runtime, directory, None);
                            s.layout_changed(window, cx);
                        });
                    }
                    Err(reason) => {
                        s.workspace.terminal_notice = Some(reason.to_string());
                        cx.notify();
                    }
                });
            });
        })
        .detach();
    }

    pub(in crate::shell) fn bind_chat_session(&mut self, tab_id: TabId, session_id: String, runtime: Option<String>, cx: &mut Context<Self>) {
        self.bind_chat_session_in(None, tab_id, session_id, runtime, cx);
    }

    pub(in crate::shell) fn bind_chat_session_in(
        &mut self,
        project_id: Option<ProjectId>,
        tab_id: TabId,
        session_id: String,
        runtime: Option<String>,
        cx: &mut Context<Self>,
    ) {
        let session_id = session_id.trim().to_string();
        let Some(outcome) = bind_chat_session_in_workspace(&mut self.workspace.ws, project_id, tab_id, &session_id, runtime.as_deref()) else {
            return;
        };
        let pid = outcome.project_id;
        if session_id.is_empty() {
            self.workspace.chat_statuses.remove(&(pid, tab_id));
        }
        if outcome.sid_changed {
            // Remount any open Trajectory companion tab for this session so it binds the new `session_id`.
            let traj_tabs: Vec<TabId> = self
                .workspace
                .ws
                .project(pid)
                .and_then(|p| p.layout.owner_session_of(tab_id))
                .map(|s| s.companions.iter().filter(|t| matches!(t.kind, PaneKind::Trajectory)).map(|t| t.id).collect())
                .unwrap_or_default();
            for traj_tab in traj_tabs {
                self.workspace.panes.remove(&(pid, traj_tab));
            }
            self.reconcile_chat_statuses_quiet(cx);
        }
        if outcome.layout_dirty {
            self.schedule_save(cx);
        }
        self.push_sidebar(cx);
        cx.notify();
    }

    /// Projects `chat_statuses` (working/ready, pending-approval attention, runtime, title) for every
    /// open workspace chat tab directly from the single `StateFeed` (`SessionsSlice` + `InboxSlice`),
    /// eliminating per-tab `session.watch` background pumps.
    pub(in crate::shell) fn reconcile_chat_statuses_from_feed(&mut self, cx: &mut Context<Self>) {
        if self.reconcile_chat_statuses_quiet(cx) {
            self.push_sidebar_topics(SidebarTopics::RAIL, cx);
            cx.notify();
        }
    }

    /// Reconciles chat tab statuses without pushing sidebar frames or notifying; returns whether any status changed.
    pub(in crate::shell) fn reconcile_chat_statuses_quiet(&mut self, cx: &mut Context<Self>) -> bool {
        use std::collections::{HashMap, HashSet};
        use vibevalley_protocol::{InboxFrom, InboxTarget, PhaseView};

        let Some(sessions_slice) = self.workspace.latest_sessions.as_ref() else {
            return false;
        };
        let by_id: HashMap<&str, &vibevalley_protocol::SessionView> = sessions_slice.sessions.iter().map(|s| (s.id.as_str(), s)).collect();
        let attention_ids: HashSet<&str> = self
            .workspace
            .latest_inbox
            .as_ref()
            .map(|inbox| {
                inbox
                    .items
                    .iter()
                    .flat_map(|item| {
                        let target_sid = match &item.target {
                            InboxTarget::Session(t) => Some(t.id.as_str()),
                            InboxTarget::Runtime(t) => t.session_id.as_deref(),
                            _ => None,
                        };
                        let from_sid = match &item.from {
                            InboxFrom::Session(f) => Some(f.id.as_str()),
                            _ => None,
                        };
                        [target_sid, from_sid].into_iter().flatten()
                    })
                    .collect()
            })
            .unwrap_or_default();

        let mut changed = false;
        let mut layout_dirty = false;
        let mut live_tabs = HashSet::new();
        let ids: Vec<ProjectId> = self.workspace.ws.projects().iter().map(|p| p.id()).collect();

        for pid in ids {
            let Some(project) = self.workspace.ws.project_mut(pid) else { continue };
            let tab_ids: Vec<_> = project
                .layout
                .tabs()
                .filter_map(|t| match &t.kind {
                    PaneKind::Chat { session_id, .. } if !session_id.trim().is_empty() => Some(t.id),
                    _ => None,
                })
                .collect();
            for tab_id in tab_ids {
                let Some(vibevalley_workspace::Tab {
                    kind:
                        PaneKind::Chat {
                            session_id,
                            runtime: cur_rt,
                            title: cur_title,
                            ..
                        },
                    ..
                }) = project.layout.tab_mut(tab_id)
                else {
                    continue;
                };
                let sid = session_id.trim();
                let Some(session) = by_id.get(sid).copied() else {
                    if self.workspace.chat_statuses.remove(&(pid, tab_id)).is_some() {
                        changed = true;
                    }
                    continue;
                };
                live_tabs.insert((pid, tab_id));
                let next_status = match &session.phase {
                    PhaseView::Working(_) => "working",
                    PhaseView::Resting(_) => "ready",
                    _ => "idle",
                };
                let next_attention = attention_ids.contains(sid);
                if !session.runtime.trim().is_empty() && cur_rt.as_str() != session.runtime.as_str() {
                    *cur_rt = session.runtime.clone();
                    layout_dirty = true;
                    changed = true;
                }
                let desired_title: Option<String> = session
                    .brief
                    .lines()
                    .map(str::trim)
                    .find(|l| !l.is_empty())
                    .or_else(|| session.name.lines().map(str::trim).find(|l| !l.is_empty()))
                    .map(|line| {
                        let mut chars = line.chars();
                        let truncated: String = chars.by_ref().take(120).collect();
                        if chars.next().is_some() { format!("{truncated}…") } else { truncated }
                    });
                if let Some(next_title) = desired_title
                    && cur_title.as_deref() != Some(next_title.as_str())
                {
                    *cur_title = Some(next_title);
                    layout_dirty = true;
                    changed = true;
                }
                let entry = self.workspace.chat_statuses.entry((pid, tab_id)).or_default();
                if entry.status != next_status || entry.attention != next_attention {
                    entry.status = next_status.to_string();
                    entry.attention = next_attention;
                    changed = true;
                }
            }
        }
        let before = self.workspace.chat_statuses.len();
        self.workspace.chat_statuses.retain(|k, _| live_tabs.contains(k));
        if self.workspace.chat_statuses.len() != before {
            changed = true;
        }
        if layout_dirty {
            self.schedule_save(cx);
        }
        changed
    }
}
