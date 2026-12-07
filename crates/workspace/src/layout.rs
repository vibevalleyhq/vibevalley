//! Serializable session-first 2-pane layout: each open Session owns one primary
//! Chat pane on the left and an isolated right-hand companion tab group
//! (Trajectory, Diff, Files, File viewer, multiple independent Terminals).

use std::path::PathBuf;

use serde::{Deserialize, Serialize};
pub use v_term::TabHookOverrides;

pub type TabId = u64;

pub const DEFAULT_SPLIT_RATIO: f32 = 0.52;
pub const MIN_SPLIT_RATIO: f32 = 0.25;
pub const MAX_SPLIT_RATIO: f32 = 0.75;

fn default_split_ratio() -> f32 {
    DEFAULT_SPLIT_RATIO
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum DiffSpec {
    Unstaged,
    Staged,
    Uncommitted,
    Commit { id: String },
    Range { from: String, to: String },
}

v_core::mirror_enum!(
    impl From<DiffSpec> for v_core::git::DiffTarget {
        Unstaged,
        Staged,
        Uncommitted,
    }
    extra {
        DiffSpec::Commit { id } => v_core::git::DiffTarget::Commit(id),
        DiffSpec::Range { from, to } => v_core::git::DiffTarget::Range { from, to },
    }
);

impl DiffSpec {
    pub fn to_target(&self) -> v_core::git::DiffTarget {
        self.clone().into()
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct TerminalLink {
    pub directory: PathBuf,
    pub title: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum PaneKind {
    Terminal {
        terminal_id: String,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        link: Option<TerminalLink>,
        #[serde(default, skip_serializing_if = "TabHookOverrides::is_empty")]
        hooks: TabHookOverrides,
    },
    /// Primary coding chat session bound to a project or worktree directory.
    Chat {
        session_id: String,
        runtime: String,
        cwd: PathBuf,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        title: Option<String>,
    },
    /// Right-companion execution trajectory bound to the owning session.
    Trajectory,
    /// Right-companion project file tree & git browser focused on the owning session's worktree.
    Files,
    File {
        path: PathBuf,
    },
    Diff {
        spec: DiffSpec,
        /// Limits the diff to one file, relative to the repository root.
        path: Option<PathBuf>,
        /// Repository root when it is not the project's own (a task worktree).
        repo: Option<PathBuf>,
    },
    /// A view supplied by an embedded view runtime (`markdown`, `detail`, etc.).
    Hosted {
        module: String,
        #[serde(default)]
        props: serde_json::Value,
    },
    /// A GPU-painted Papertrails diorama scene (`farm`).
    Diorama {
        scene: String,
        #[serde(default)]
        props: serde_json::Value,
    },
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Tab {
    pub id: TabId,
    #[serde(flatten)]
    pub kind: PaneKind,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum PaneFocus {
    #[default]
    Chat,
    Companion,
}

/// One Session's isolated 2-pane workspace: left primary Chat + right companion tab group.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct SessionWorkspace {
    pub chat: Tab,
    #[serde(default)]
    pub companions: Vec<Tab>,
    #[serde(default)]
    pub active_companion: usize,
    #[serde(default)]
    pub companion_open: bool,
    #[serde(default = "default_split_ratio")]
    pub split_ratio: f32,
}

impl SessionWorkspace {
    pub fn active_companion_tab(&self) -> Option<&Tab> {
        self.companions.get(self.active_companion)
    }

    pub fn is_companion_visible(&self) -> bool {
        self.companion_open && !self.companions.is_empty()
    }

    pub fn session_id(&self) -> &str {
        match &self.chat.kind {
            PaneKind::Chat { session_id, .. } => session_id.as_str(),
            _ => "",
        }
    }

    pub fn cwd(&self) -> Option<&std::path::Path> {
        match &self.chat.kind {
            PaneKind::Chat { cwd, .. } => Some(cwd.as_path()),
            _ => None,
        }
    }
}

/// Location of a tab inside a [`Layout`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TabLocation {
    Chat { session_index: usize },
    Companion { session_index: usize, companion_index: usize },
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Layout {
    pub sessions: Vec<SessionWorkspace>,
    pub active_session: usize,
    #[serde(default)]
    pub focus: PaneFocus,
    next_id: u64,
}

impl Default for Layout {
    fn default() -> Self {
        Self::new()
    }
}

impl Layout {
    pub fn new() -> Self {
        Layout {
            sessions: Vec::new(),
            active_session: 0,
            focus: PaneFocus::Chat,
            next_id: 1,
        }
    }

    /// Parses stored JSON and repairs indices/ratios. Returns `None` for incompatible legacy shapes.
    pub fn from_json(value: &serde_json::Value) -> Option<Layout> {
        let mut layout: Layout = serde_json::from_value(value.clone()).ok()?;
        layout.normalize();
        Some(layout)
    }

    pub fn to_json(&self) -> serde_json::Value {
        serde_json::to_value(self).expect("layout serializes")
    }

    fn fresh_id(&mut self) -> u64 {
        let id = self.next_id;
        self.next_id += 1;
        id
    }

    pub fn active_session(&self) -> Option<&SessionWorkspace> {
        self.sessions.get(self.active_session)
    }

    pub fn active_session_mut(&mut self) -> Option<&mut SessionWorkspace> {
        self.sessions.get_mut(self.active_session)
    }

    /// All tabs across every session (each session's primary chat followed by its companions).
    pub fn tabs(&self) -> impl Iterator<Item = &Tab> {
        self.sessions.iter().flat_map(|s| std::iter::once(&s.chat).chain(s.companions.iter()))
    }

    /// Every session's primary chat tab paired with whether that session is currently active.
    pub fn chat_tabs(&self) -> impl Iterator<Item = (&Tab, bool)> {
        self.sessions.iter().enumerate().map(|(i, s)| (&s.chat, i == self.active_session))
    }

    /// Tabs currently visible on screen (the active session's chat + its active companion if open).
    pub fn visible_tabs(&self) -> Vec<&Tab> {
        let Some(session) = self.active_session() else {
            return Vec::new();
        };
        let mut out = vec![&session.chat];
        if session.is_companion_visible()
            && let Some(comp) = session.active_companion_tab()
        {
            out.push(comp);
        }
        out
    }

    /// The focused tab on screen: the active companion tab when right pane is open and focused,
    /// otherwise the active session's primary chat tab.
    pub fn active_tab(&self) -> Option<&Tab> {
        let session = self.active_session()?;
        if self.focus == PaneFocus::Companion
            && session.is_companion_visible()
            && let Some(comp) = session.active_companion_tab()
        {
            return Some(comp);
        }
        Some(&session.chat)
    }

    pub fn locate(&self, tab: TabId) -> Option<TabLocation> {
        for (si, s) in self.sessions.iter().enumerate() {
            if s.chat.id == tab {
                return Some(TabLocation::Chat { session_index: si });
            }
            if let Some(ci) = s.companions.iter().position(|t| t.id == tab) {
                return Some(TabLocation::Companion {
                    session_index: si,
                    companion_index: ci,
                });
            }
        }
        None
    }

    pub fn tab(&self, tab: TabId) -> Option<&Tab> {
        match self.locate(tab)? {
            TabLocation::Chat { session_index } => Some(&self.sessions[session_index].chat),
            TabLocation::Companion {
                session_index,
                companion_index,
            } => self.sessions[session_index].companions.get(companion_index),
        }
    }

    pub fn tab_mut(&mut self, tab: TabId) -> Option<&mut Tab> {
        match self.locate(tab)? {
            TabLocation::Chat { session_index } => Some(&mut self.sessions[session_index].chat),
            TabLocation::Companion {
                session_index,
                companion_index,
            } => self.sessions[session_index].companions.get_mut(companion_index),
        }
    }

    /// Returns the owning session workspace for any tab (either chat or companion).
    pub fn owner_session_of(&self, tab: TabId) -> Option<&SessionWorkspace> {
        match self.locate(tab)? {
            TabLocation::Chat { session_index } | TabLocation::Companion { session_index, .. } => self.sessions.get(session_index),
        }
    }

    pub fn find_chat_by_session_id(&self, target_sid: &str) -> Option<TabId> {
        if target_sid.is_empty() {
            return None;
        }
        self.sessions.iter().find_map(|s| match &s.chat.kind {
            PaneKind::Chat { session_id, .. } if session_id == target_sid => Some(s.chat.id),
            _ => None,
        })
    }

    /// Activates an existing chat session matching `session_id` (when non-empty),
    /// or creates a new [`SessionWorkspace`] with a fresh Chat on the left.
    pub fn open_chat_session(&mut self, session_id: String, runtime: String, cwd: PathBuf, title: Option<String>) -> TabId {
        if let Some(existing) = self.find_chat_by_session_id(&session_id) {
            self.activate(existing);
            return existing;
        }
        let id = self.fresh_id();
        self.sessions.push(SessionWorkspace {
            chat: Tab {
                id,
                kind: PaneKind::Chat {
                    session_id,
                    runtime,
                    cwd,
                    title,
                },
            },
            companions: Vec::new(),
            active_companion: 0,
            companion_open: false,
            split_ratio: DEFAULT_SPLIT_RATIO,
        });
        self.active_session = self.sessions.len() - 1;
        self.focus = PaneFocus::Chat;
        id
    }

    /// Ensures at least one [`SessionWorkspace`] exists and returns its chat [`TabId`].
    pub fn ensure_session(&mut self, default_cwd: PathBuf) -> TabId {
        if let Some(s) = self.active_session() {
            return s.chat.id;
        }
        self.open_chat_session(String::new(), "antigravity".to_string(), default_cwd, None)
    }

    /// Activates `tab`: switches to its owning session, focuses Chat if it is a chat tab,
    /// or reveals & focuses it in the right companion pane if it is a companion tab.
    pub fn activate(&mut self, tab: TabId) -> bool {
        let Some(loc) = self.locate(tab) else { return false };
        match loc {
            TabLocation::Chat { session_index } => {
                self.active_session = session_index;
                self.focus = PaneFocus::Chat;
            }
            TabLocation::Companion {
                session_index,
                companion_index,
            } => {
                self.active_session = session_index;
                let s = &mut self.sessions[session_index];
                s.active_companion = companion_index;
                s.companion_open = true;
                self.focus = PaneFocus::Companion;
            }
        }
        true
    }

    /// Opens `kind` in the active session's right-hand companion pane.
    /// Non-terminal kinds deduplicate against existing companion tabs in the active session;
    /// `PaneKind::Terminal` always opens a new independent tab.
    pub fn open_companion(&mut self, kind: PaneKind) -> Option<TabId> {
        let is_terminal = matches!(kind, PaneKind::Terminal { .. });
        if !is_terminal && let Some(existing_idx) = self.active_session()?.companions.iter().position(|t| t.kind == kind) {
            let s = self.active_session_mut()?;
            s.active_companion = existing_idx;
            s.companion_open = true;
            let id = s.companions[existing_idx].id;
            self.focus = PaneFocus::Companion;
            return Some(id);
        }
        self.active_session()?;
        let id = self.fresh_id();
        let s = self.active_session_mut()?;
        s.companions.push(Tab { id, kind });
        s.active_companion = s.companions.len() - 1;
        s.companion_open = true;
        self.focus = PaneFocus::Companion;
        Some(id)
    }

    /// Toggles a singleton companion tab (`Trajectory`, `Files`, or project `Diff`) from the header bar:
    /// if the right pane is open and currently showing a matching tab, collapses the right pane;
    /// otherwise opens or focuses that tab in the right pane.
    pub fn toggle_companion(&mut self, kind: PaneKind) -> Option<TabId> {
        let already_showing = self
            .active_session()
            .filter(|s| s.is_companion_visible())
            .and_then(|s| s.active_companion_tab())
            .is_some_and(|t| companion_header_matches(&t.kind, &kind));
        if already_showing {
            self.collapse_companion();
            return None;
        }
        if let Some(existing_idx) = self.active_session()?.companions.iter().position(|t| companion_header_matches(&t.kind, &kind)) {
            let s = self.active_session_mut()?;
            s.active_companion = existing_idx;
            s.companion_open = true;
            let id = s.companions[existing_idx].id;
            self.focus = PaneFocus::Companion;
            return Some(id);
        }
        self.open_companion(kind)
    }

    /// Collapses the active session's right companion pane without closing its tabs or killing live terminals.
    pub fn collapse_companion(&mut self) {
        if let Some(s) = self.active_session_mut() {
            s.companion_open = false;
        }
        self.focus = PaneFocus::Chat;
    }

    /// Sets the left Chat fraction of the active session's 2-pane split.
    pub fn set_split_ratio(&mut self, ratio: f32) -> bool {
        let Some(s) = self.active_session_mut() else {
            return false;
        };
        if !ratio.is_finite() {
            return false;
        }
        s.split_ratio = ratio.clamp(MIN_SPLIT_RATIO, MAX_SPLIT_RATIO);
        true
    }

    /// Toggles focus between left Chat and right Companion when the right pane is visible.
    pub fn toggle_focus(&mut self) {
        if self.active_session().is_some_and(|s| s.is_companion_visible()) {
            self.focus = match self.focus {
                PaneFocus::Chat => PaneFocus::Companion,
                PaneFocus::Companion => PaneFocus::Chat,
            };
        } else {
            self.focus = PaneFocus::Chat;
        }
    }

    /// Cycles the active tab inside the active session's right companion pane (when visible).
    pub fn companion_cycle(&mut self, step: isize) {
        if let Some(s) = self.active_session_mut()
            && s.is_companion_visible()
            && !s.companions.is_empty()
        {
            s.active_companion = (s.active_companion as isize + step).rem_euclid(s.companions.len() as isize) as usize;
            self.focus = PaneFocus::Companion;
        }
    }

    /// Reorders a companion tab within its owning session's right tab strip.
    pub fn move_companion_tab(&mut self, tab: TabId, to_index: usize) -> bool {
        let Some(TabLocation::Companion {
            session_index,
            companion_index,
        }) = self.locate(tab)
        else {
            return false;
        };
        let s = &mut self.sessions[session_index];
        let moved = s.companions.remove(companion_index);
        let target = to_index.min(s.companions.len());
        s.companions.insert(target, moved);
        s.active_companion = target;
        self.active_session = session_index;
        s.companion_open = true;
        self.focus = PaneFocus::Companion;
        true
    }

    /// Removes `tab`. Closing a companion tab removes only that tab (collapsing the right pane if empty);
    /// closing a session's chat tab closes that session and all of its companion tabs.
    /// Returns every removed `(TabId, PaneKind)` so callers can tear down terminals & hosted surfaces.
    pub fn close_tab(&mut self, tab: TabId) -> Vec<(TabId, PaneKind)> {
        let Some(loc) = self.locate(tab) else {
            return Vec::new();
        };
        match loc {
            TabLocation::Companion {
                session_index,
                companion_index,
            } => {
                let s = &mut self.sessions[session_index];
                let removed = s.companions.remove(companion_index);
                if s.active_companion > companion_index || s.active_companion >= s.companions.len() {
                    s.active_companion = s.active_companion.saturating_sub(1);
                }
                if s.companions.is_empty() {
                    s.companion_open = false;
                    if self.active_session == session_index {
                        self.focus = PaneFocus::Chat;
                    }
                }
                vec![(removed.id, removed.kind)]
            }
            TabLocation::Chat { session_index } => {
                let removed = self.sessions.remove(session_index);
                if self.active_session > session_index || self.active_session >= self.sessions.len() {
                    self.active_session = self.active_session.saturating_sub(1);
                }
                self.focus = PaneFocus::Chat;
                let mut out = Vec::with_capacity(1 + removed.companions.len());
                out.push((removed.chat.id, removed.chat.kind));
                for comp in removed.companions {
                    out.push((comp.id, comp.kind));
                }
                out
            }
        }
    }

    pub fn terminal_ids(&self) -> Vec<String> {
        self.tabs()
            .filter_map(|t| match &t.kind {
                PaneKind::Terminal { terminal_id, .. } => Some(terminal_id.clone()),
                _ => None,
            })
            .collect()
    }

    pub fn terminal_hook_overrides(&self, terminal_id: &str) -> Option<&TabHookOverrides> {
        self.tabs().find_map(|t| match &t.kind {
            PaneKind::Terminal { terminal_id: id, hooks, .. } if id == terminal_id => Some(hooks),
            _ => None,
        })
    }

    pub fn set_terminal_hook_overrides(&mut self, terminal_id: &str, overrides: TabHookOverrides) -> bool {
        let tab_id = self.tabs().find_map(|t| match &t.kind {
            PaneKind::Terminal { terminal_id: id, .. } if id == terminal_id => Some(t.id),
            _ => None,
        });
        let Some(tab_id) = tab_id else {
            return false;
        };
        let Some(Tab {
            kind: PaneKind::Terminal { hooks, .. },
            ..
        }) = self.tab_mut(tab_id)
        else {
            return false;
        };
        if *hooks == overrides {
            return false;
        }
        *hooks = overrides;
        true
    }

    fn normalize(&mut self) {
        let mut max_id = 0u64;
        for s in &mut self.sessions {
            max_id = max_id.max(s.chat.id);
            for t in &s.companions {
                max_id = max_id.max(t.id);
            }
            if s.companions.is_empty() {
                s.active_companion = 0;
                s.companion_open = false;
            } else {
                s.active_companion = s.active_companion.min(s.companions.len() - 1);
            }
            if !s.split_ratio.is_finite() || s.split_ratio <= 0.0 {
                s.split_ratio = DEFAULT_SPLIT_RATIO;
            } else {
                s.split_ratio = s.split_ratio.clamp(MIN_SPLIT_RATIO, MAX_SPLIT_RATIO);
            }
        }
        if self.sessions.is_empty() {
            self.active_session = 0;
            self.focus = PaneFocus::Chat;
        } else {
            self.active_session = self.active_session.min(self.sessions.len() - 1);
            if self.focus == PaneFocus::Companion && !self.sessions[self.active_session].is_companion_visible() {
                self.focus = PaneFocus::Chat;
            }
        }
        self.next_id = self.next_id.max(max_id + 1);
    }
}

/// Matches header toggle targets so clicking `Diff` focuses/toggles the session's main Diff tab,
/// `Trajectory` matches `Trajectory`, and `Files` matches `Files`.
fn companion_header_matches(existing: &PaneKind, target: &PaneKind) -> bool {
    match (existing, target) {
        (PaneKind::Trajectory, PaneKind::Trajectory) => true,
        (PaneKind::Files, PaneKind::Files) => true,
        (PaneKind::Diff { path: None, .. }, PaneKind::Diff { path: None, .. }) => true,
        _ => existing == target,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn term(id: &str) -> PaneKind {
        PaneKind::Terminal {
            terminal_id: id.into(),
            link: None,
            hooks: TabHookOverrides::default(),
        }
    }

    fn file(p: &str) -> PaneKind {
        PaneKind::File { path: p.into() }
    }

    #[test]
    fn sessions_isolate_their_own_companion_tabs_and_terminals() {
        let mut layout = Layout::new();
        let s1 = layout.open_chat_session("sess-1".into(), "claude".into(), "/repo".into(), Some("First".into()));
        let t1 = layout.open_companion(term("term-a1")).unwrap();
        let t2 = layout.open_companion(term("term-a2")).unwrap();
        assert_ne!(t1, t2, "each terminal opens an independent companion tab");
        assert_eq!(layout.active_session().unwrap().companions.len(), 2);
        assert!(layout.active_session().unwrap().is_companion_visible());

        let s2 = layout.open_chat_session("sess-2".into(), "claude".into(), "/repo".into(), Some("Second".into()));
        assert_eq!(layout.active_session().unwrap().chat.id, s2);
        assert!(layout.active_session().unwrap().companions.is_empty());
        assert!(!layout.active_session().unwrap().is_companion_visible());
        let traj2 = layout.open_companion(PaneKind::Trajectory).unwrap();
        assert_eq!(layout.visible_tabs().iter().map(|t| t.id).collect::<Vec<_>>(), vec![s2, traj2]);

        // Switching back to Session 1 restores its exact 2 terminals and active companion tab.
        assert!(layout.activate(s1));
        assert_eq!(layout.active_session().unwrap().companions.len(), 2);
        assert_eq!(layout.active_session().unwrap().active_companion_tab().unwrap().id, t2);
        assert_eq!(layout.focus, PaneFocus::Chat);
    }

    #[test]
    fn toggle_companion_opens_switches_and_collapses_cleanly() {
        let mut layout = Layout::new();
        layout.open_chat_session("s1".into(), "antigravity".into(), "/repo".into(), None);

        let traj = layout.toggle_companion(PaneKind::Trajectory).unwrap();
        assert!(layout.active_session().unwrap().is_companion_visible());
        assert_eq!(layout.active_tab().unwrap().id, traj);

        // Clicking Trajectory again while it is active collapses the right pane without deleting the tab.
        assert!(layout.toggle_companion(PaneKind::Trajectory).is_none());
        assert!(!layout.active_session().unwrap().is_companion_visible());
        assert_eq!(layout.active_session().unwrap().companions.len(), 1);
        assert_eq!(layout.focus, PaneFocus::Chat);

        // Clicking Files opens Files and re-expands right pane.
        let files = layout.toggle_companion(PaneKind::Files).unwrap();
        assert_eq!(layout.active_session().unwrap().companions.len(), 2);
        assert_eq!(layout.active_tab().unwrap().id, files);

        // Clicking Trajectory switches back to the existing Trajectory tab (no duplicate).
        assert_eq!(layout.toggle_companion(PaneKind::Trajectory), Some(traj));
        assert_eq!(layout.active_session().unwrap().companions.len(), 2);
    }

    #[test]
    fn closing_chat_tab_returns_chat_and_all_its_companion_tabs() {
        let mut layout = Layout::new();
        let s1 = layout.open_chat_session("s1".into(), "claude".into(), "/repo".into(), None);
        let t1 = layout.open_companion(term("t1")).unwrap();
        let f1 = layout.open_companion(file("a.rs")).unwrap();
        let s2 = layout.open_chat_session("s2".into(), "claude".into(), "/repo".into(), None);

        let closed = layout.close_tab(s1);
        let closed_ids: Vec<TabId> = closed.into_iter().map(|(id, _)| id).collect();
        assert_eq!(closed_ids, vec![s1, t1, f1]);
        assert_eq!(layout.sessions.len(), 1);
        assert_eq!(layout.active_session().unwrap().chat.id, s2);
    }

    #[test]
    fn closing_last_companion_collapses_right_pane_and_restores_chat_focus() {
        let mut layout = Layout::new();
        let s1 = layout.open_chat_session("s1".into(), "claude".into(), "/repo".into(), None);
        let f1 = layout.open_companion(file("a.rs")).unwrap();
        assert_eq!(layout.focus, PaneFocus::Companion);

        let closed = layout.close_tab(f1);
        assert_eq!(closed.len(), 1);
        assert!(!layout.active_session().unwrap().is_companion_visible());
        assert_eq!(layout.focus, PaneFocus::Chat);
        assert_eq!(layout.active_tab().unwrap().id, s1);
    }

    #[test]
    fn regression_named_terminal_origin_survives_layout_save_and_restore() {
        let mut layout = Layout::new();
        layout.open_chat_session("s1".into(), "claude".into(), "/repo".into(), None);
        let tab = layout.open_companion(term("worker")).unwrap();
        let target = TerminalLink {
            directory: "/work/issue-23".into(),
            title: "#23".into(),
        };
        let Some(Tab {
            kind: PaneKind::Terminal { link, .. },
            ..
        }) = layout.tab_mut(tab)
        else {
            unreachable!()
        };
        *link = Some(target.clone());
        let restored = Layout::from_json(&layout.to_json()).unwrap();
        assert_eq!(
            restored.tab(tab).unwrap().kind,
            PaneKind::Terminal {
                terminal_id: "worker".into(),
                link: Some(target),
                hooks: TabHookOverrides::default(),
            }
        );
    }

    #[test]
    fn terminal_hook_overrides_round_trip_and_omit_when_empty() {
        let mut layout = Layout::new();
        layout.open_chat_session("s1".into(), "claude".into(), "/repo".into(), None);
        let t_default = layout.open_companion(term("default-tab")).unwrap();
        let json = layout.to_json();
        let tab_json = &json["sessions"][0]["companions"][0];
        assert!(tab_json.get("hooks").is_none(), "empty hooks must not bloat layout JSON");

        let mut overrides = TabHookOverrides::default();
        overrides.set_enabled("idegraph", false, true);
        assert!(layout.set_terminal_hook_overrides("default-tab", overrides.clone()));
        assert_eq!(layout.terminal_hook_overrides("default-tab"), Some(&overrides));

        let restored = Layout::from_json(&layout.to_json()).unwrap();
        assert_eq!(restored.terminal_hook_overrides("default-tab"), Some(&overrides));
        assert!(restored.tab(t_default).is_some());
    }

    #[test]
    fn move_companion_tab_reorders_within_session() {
        let mut layout = Layout::new();
        layout.open_chat_session("s1".into(), "claude".into(), "/repo".into(), None);
        let a = layout.open_companion(file("a.rs")).unwrap();
        let b = layout.open_companion(file("b.rs")).unwrap();
        let c = layout.open_companion(file("c.rs")).unwrap();

        assert!(layout.move_companion_tab(c, 0));
        let ids: Vec<TabId> = layout.active_session().unwrap().companions.iter().map(|t| t.id).collect();
        assert_eq!(ids, vec![c, a, b]);
        assert_eq!(layout.active_tab().unwrap().id, c);
    }
}
