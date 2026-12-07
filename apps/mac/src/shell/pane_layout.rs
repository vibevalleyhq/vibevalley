//! Renders the active project's Session-focused 2-pane layout:
//! - One unified 44px Session header bar (left: session title only; right: Trajectory / Diff / Files / Terminal)
//! - Below: primary Chat on the left, plus an optional per-Session right companion tab group (max 2 panes side-by-side).

use gpui::{
    AnyElement, App, AppContext as _, Context, Div, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Render, Stateful,
    StatefulInteractiveElement as _, Styled as _, Window, canvas, div, px, relative,
};
use vibevalley_workspace::{PaneFocus, PaneKind, ProjectId, SessionWorkspace, Tab, TabId};

use crate::platform::host::types::{chat_runtime_label, shell_name};
use crate::platform::theme::{Palette, Ui};
use crate::shell::pane_entity::terminal_name;
use v_gpui::kit::{TOOLTIP_SHOW_DELAY, gpui_icon, gpui_tooltip};

use super::Shell;
use super::pane_menus::{render_companion_tab_context_menu, render_terminal_hooks_slot};

pub fn render_main(shell: &mut Shell, _window: &mut Window, cx: &mut Context<Shell>) -> AnyElement {
    let colors = Ui::get(cx).colors.clone();
    let Some(project) = shell.workspace.ws.active() else {
        if shell.workspace.load_error.is_none() && !shell.workspace.loaded {
            return div().size_full().bg(colors.bg).into_any_element();
        }
        let text = match &shell.workspace.load_error {
            Some(e) => format!("Could not open the project store: {e}"),
            None => vibevalley_core::i18n::t("desktop.terminal.noProject", &[]),
        };
        return div()
            .size_full()
            .flex()
            .items_center()
            .justify_center()
            .text_color(colors.muted)
            .text_size(px(13.0))
            .child(text)
            .into_any_element();
    };
    let pid = project.id();
    let Some(session) = project.layout.active_session().cloned() else {
        return div().size_full().bg(colors.bg).into_any_element();
    };
    let focus = project.layout.focus;
    let names = numbered_titles(shell, session.companions.iter(), cx);

    let header = render_session_header(shell, pid, &session, &colors, cx);
    let chat_el = render_tab_content(shell, &session.chat, pid);
    let chat_container = div()
        .id("workspace-primary-chat")
        .size_full()
        .min_w_0()
        .overflow_hidden()
        .capture_any_mouse_down(cx.listener(|shell, _, _, cx| {
            let mut changed = shell.workspace.tab_context_menu.take().is_some();
            if shell.workspace.terminal_hooks_menu_open {
                shell.workspace.terminal_hooks_menu_open = false;
                changed = true;
            }
            if let Some(p) = shell.workspace.ws.active_mut()
                && p.layout.focus != PaneFocus::Chat
            {
                p.layout.focus = PaneFocus::Chat;
                changed = true;
            }
            if changed {
                cx.notify();
            }
        }))
        .child(chat_el);

    let body: AnyElement = if session.is_companion_visible() {
        let ratio = session.split_ratio;
        let bounds = shell.chrome.split_bounds.clone();
        let divider_hover = colors.accent;
        let companion = render_companion_pane(shell, pid, &session, focus == PaneFocus::Companion, &names, &colors, cx);
        div()
            .size_full()
            .relative()
            .flex()
            .flex_row()
            .child(
                canvas(
                    move |b, _, _| {
                        bounds.set(b);
                    },
                    |_, _, _, _| {},
                )
                .absolute()
                .size_full(),
            )
            .child(div().h_full().w(relative(ratio)).min_w_0().overflow_hidden().child(chat_container))
            .child(
                div()
                    .id("workspace-companion-divider")
                    .w(px(1.0))
                    .h_full()
                    .flex_none()
                    .bg(colors.border)
                    .cursor_col_resize()
                    .hover(move |s| s.bg(divider_hover))
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|shell, _, _, cx| {
                            cx.stop_propagation();
                            shell.chrome.window_drag_origin = None;
                            shell.chrome.dragging_split = true;
                        }),
                    ),
            )
            .child(div().h_full().w(relative(1.0 - ratio)).min_w_0().overflow_hidden().child(companion))
            .into_any_element()
    } else {
        chat_container.into_any_element()
    };

    let tab_ctx_menu = shell
        .workspace
        .tab_context_menu
        .and_then(|(tid, pos)| render_companion_tab_context_menu(&session.companions, tid, pos, &colors, cx));

    div()
        .id("workspace-session-stage")
        .relative()
        .size_full()
        .flex()
        .flex_col()
        .bg(colors.bg)
        .child(header)
        .child(div().flex_1().min_h_0().min_w_0().child(body))
        .children(tab_ctx_menu)
        .into_any_element()
}

/// Unified 44px Session header bar: left shows ONLY the current session title;
/// right hosts the 4 companion toggles (`轨迹`, `Diff`, `文件`, `终端`).
fn render_session_header(shell: &Shell, pid: ProjectId, session: &SessionWorkspace, colors: &Palette, cx: &mut Context<Shell>) -> Div {
    let sidebar_visible = shell.chrome.sidebar_visible;
    let title = tab_title(shell, &session.chat, cx);
    let (attention, working) = shell
        .workspace
        .chat_statuses
        .get(&(pid, session.chat.id))
        .map(|s| (s.attention, s.status == "working"))
        .unwrap_or((false, false));

    let active_comp_kind = session
        .is_companion_visible()
        .then(|| session.active_companion_tab().map(|t| &t.kind))
        .flatten();
    let trajectory_active = matches!(active_comp_kind, Some(PaneKind::Trajectory));
    let diff_active = matches!(active_comp_kind, Some(PaneKind::Diff { .. }));
    let files_active = matches!(active_comp_kind, Some(PaneKind::Files | PaneKind::File { .. }));
    let terminal_count = session.companions.iter().filter(|t| matches!(t.kind, PaneKind::Terminal { .. })).count();

    let status_dot = if attention {
        Some(div().size(px(6.0)).flex_none().rounded_full().bg(colors.warning))
    } else if working {
        Some(div().size(px(6.0)).flex_none().rounded_full().bg(colors.accent))
    } else {
        None
    };

    let mut left = div().h_full().min_w_0().flex_1().flex().flex_row().items_center().gap(px(8.0));

    if !sidebar_visible {
        left = left.child(
            icon_toggle_btn("expand-left-sidebar", "sidebar", 14.0, "Show sidebar ⌘B", false, colors).on_mouse_down(
                MouseButton::Left,
                cx.listener(|s, _, _, cx| {
                    cx.stop_propagation();
                    s.toggle_sidebar(cx);
                }),
            ),
        );
    }

    left = left.children(status_dot).child(
        div()
            .min_w_0()
            .flex_1()
            .overflow_hidden()
            .text_ellipsis()
            .whitespace_nowrap()
            .text_size(px(13.0))
            .font_weight(gpui::FontWeight::MEDIUM)
            .text_color(colors.text)
            .child(title),
    );

    let traj_label = vibevalley_core::i18n::t("web.devtools.tabs.trajectory", &[]);
    let files_label = vibevalley_core::i18n::t("web.shell.sidebar.files", &[]);
    let term_label = vibevalley_core::i18n::t("web.shell.sidebar.terminal", &[]);

    let actions = div()
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .gap(px(4.0))
        .child(
            header_pill_btn("header-toggle-trajectory", "log", &traj_label, None, trajectory_active, colors).on_click(cx.listener(|shell, _, window, cx| {
                shell.toggle_companion_trajectory(window, cx);
            })),
        )
        .child(
            header_pill_btn("header-toggle-diff", "diff", "Diff", None, diff_active, colors).on_click(cx.listener(|shell, _, window, cx| {
                shell.toggle_companion_diff(window, cx);
            })),
        )
        .child(
            header_pill_btn("header-toggle-files", "folder", &files_label, None, files_active, colors).on_click(cx.listener(|shell, _, window, cx| {
                shell.toggle_companion_files(window, cx);
            })),
        )
        .child(div().mx(px(2.0)).h(px(14.0)).w(px(1.0)).bg(colors.border))
        .child(
            header_pill_btn(
                "header-new-terminal",
                "terminal",
                &term_label,
                (terminal_count > 0).then_some(terminal_count),
                false,
                colors,
            )
            .tooltip(gpui_tooltip("New terminal tab ⌘T", colors))
            .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
            .on_click(cx.listener(|shell, _, window, cx| {
                shell.new_terminal(None, window, cx);
            })),
        );

    div()
        .h(px(44.0))
        .flex_none()
        .px(px(12.0))
        .flex()
        .flex_row()
        .items_center()
        .justify_between()
        .gap(px(12.0))
        .bg(colors.surface)
        .border_b_1()
        .border_color(colors.border)
        .child(left)
        .child(actions)
}

fn header_pill_btn(id: &'static str, icon: &str, label: &str, badge: Option<usize>, active: bool, colors: &Palette) -> Stateful<Div> {
    let hover_bg = colors.hover;
    let text_color = if active { colors.text } else { colors.muted };
    let icon_color = if active { colors.accent } else { colors.muted };
    let mut btn = div()
        .id(id)
        .h(px(26.0))
        .px(px(8.0))
        .flex()
        .flex_row()
        .items_center()
        .gap(px(5.0))
        .rounded(px(6.0))
        .border_1()
        .text_size(px(12.0))
        .cursor_pointer()
        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .child(gpui_icon(icon, 12.0, icon_color))
        .child(div().whitespace_nowrap().text_color(text_color).child(label.to_string()));
    if let Some(count) = badge {
        btn = btn.child(
            div()
                .px(px(4.0))
                .rounded(px(4.0))
                .bg(colors.hover)
                .text_size(px(10.0))
                .text_color(colors.muted)
                .child(count.to_string()),
        );
    }
    if active {
        btn.bg(colors.bg).border_color(colors.border)
    } else {
        btn.bg(transparent()).border_color(transparent()).hover(move |s| s.bg(hover_bg))
    }
}

fn render_companion_pane(
    shell: &mut Shell,
    pid: ProjectId,
    session: &SessionWorkspace,
    focused: bool,
    names: &std::collections::HashMap<TabId, String>,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> AnyElement {
    let active_tab = session.active_companion_tab();
    let hook_badge_slot = active_tab.and_then(|t| render_terminal_hooks_slot(shell, t, pid, colors, cx));
    let tabs_row = render_companion_tabs_row(shell, session, focused, names, colors, cx);

    let bar = div()
        .h(px(34.0))
        .flex_none()
        .px(px(6.0))
        .flex()
        .flex_row()
        .items_center()
        .gap(px(4.0))
        .bg(colors.surface)
        .border_b_1()
        .border_color(colors.border)
        .child(div().h_full().min_w_0().flex_1().flex().flex_row().items_center().child(tabs_row))
        .children(hook_badge_slot)
        .child(
            icon_toggle_btn("collapse-companion-pane", "close", 12.0, "Hide right pane", false, colors).on_mouse_down(
                MouseButton::Left,
                cx.listener(|s, _, window, cx| {
                    cx.stop_propagation();
                    s.collapse_companion(window, cx);
                }),
            ),
        );

    let content = match active_tab {
        Some(tab) => render_tab_content(shell, tab, pid),
        None => div().size_full().bg(colors.bg).into_any_element(),
    };

    div()
        .id("workspace-companion-pane")
        .size_full()
        .flex()
        .flex_col()
        .bg(colors.bg)
        .capture_any_mouse_down(cx.listener(|shell, _, _, cx| {
            let mut changed = shell.workspace.tab_context_menu.take().is_some();
            if shell.workspace.terminal_hooks_menu_open {
                shell.workspace.terminal_hooks_menu_open = false;
                changed = true;
            }
            if let Some(p) = shell.workspace.ws.active_mut()
                && p.layout.focus != PaneFocus::Companion
            {
                p.layout.focus = PaneFocus::Companion;
                changed = true;
            }
            if changed {
                cx.notify();
            }
        }))
        .child(bar)
        .child(div().flex_1().min_h_0().min_w_0().child(content))
        .into_any_element()
}

fn render_companion_tabs_row(
    shell: &mut Shell,
    session: &SessionWorkspace,
    focused: bool,
    names: &std::collections::HashMap<TabId, String>,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> Stateful<Div> {
    let hover_bg = colors.hover;
    let drop_accent = colors.accent;
    let tab_count = session.companions.len();
    let scroll_handle = shell.workspace.companion_tab_scroll.clone();
    let mut tabs_row = div()
        .id("companion-tabbar")
        .h_full()
        .min_w_0()
        .flex_1()
        .flex()
        .flex_row()
        .items_center()
        .gap(px(4.0))
        .overflow_x_scroll()
        .track_scroll(&scroll_handle);

    for (i, tab) in session.companions.iter().enumerate() {
        let active = i == session.active_companion;
        let tab_id = tab.id;
        let title = names.get(&tab.id).cloned().unwrap_or_else(|| tab_title(shell, tab, cx));
        let attention = match &tab.kind {
            PaneKind::Terminal { terminal_id, .. } => shell.workspace.ws.active().and_then(|p| p.terminal(terminal_id)).is_some_and(|t| t.attention),
            _ => false,
        };
        let indicator = attention.then(|| div().size(px(6.0)).flex_none().rounded_full().bg(colors.warning));
        let tab_hook_icon = match &tab.kind {
            PaneKind::Terminal { .. } => {
                let hook_status = shell.terminal_hook_status_for_tab(tab, cx);
                v_gpui::terminal::hook_badge_label(&hook_status)
                    .map(|_| gpui_icon("plug", 11.0, if hook_status.pending_restart { colors.warning } else { colors.accent }))
            }
            _ => None,
        };
        let focused_bar = (active && focused).then(|| {
            div()
                .absolute()
                .bottom_0()
                .left(px(6.0))
                .right(px(6.0))
                .h(px(2.0))
                .rounded_full()
                .bg(colors.accent)
        });
        let drag_payload = DraggedTab {
            tab_id,
            title: title.clone(),
            colors: colors.clone(),
        };
        tabs_row = tabs_row.child(
            div()
                .id(("tab", tab_id as usize))
                .relative()
                .h(px(24.0))
                .pl(px(8.0))
                .pr(px(3.0))
                .flex()
                .flex_row()
                .items_center()
                .gap(px(5.0))
                .max_w(px(190.0))
                .rounded(px(5.0))
                .border_1()
                .text_size(px(11.5))
                .cursor_pointer()
                .tab_style(active, colors)
                .on_drag(drag_payload, |drag, _, _, cx| {
                    cx.new(|_| DraggedTabGhost {
                        title: drag.title.clone(),
                        colors: drag.colors.clone(),
                    })
                })
                .drag_over::<DraggedTab>(move |style, _, _, _| style.border_l_2().border_color(drop_accent))
                .on_drop(cx.listener(move |shell, drag: &DraggedTab, window, cx| {
                    if drag.tab_id == tab_id {
                        return;
                    }
                    let moved = if let Some(p) = shell.workspace.ws.active_mut() {
                        let target_idx = match p.layout.locate(drag.tab_id) {
                            Some(vibevalley_workspace::TabLocation::Companion { companion_index, .. }) => compute_tab_drop_index(companion_index, i),
                            _ => i,
                        };
                        p.layout.move_companion_tab(drag.tab_id, target_idx)
                    } else {
                        false
                    };
                    if moved {
                        shell.layout_changed(window, cx);
                    }
                }))
                .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_mouse_down(
                    MouseButton::Right,
                    cx.listener(move |shell, event: &gpui::MouseDownEvent, _, cx| {
                        cx.stop_propagation();
                        shell.workspace.terminal_hooks_menu_open = false;
                        shell.workspace.tab_context_menu = Some((tab_id, event.position));
                        cx.notify();
                    }),
                )
                .on_mouse_down(
                    MouseButton::Middle,
                    cx.listener(move |shell, event: &gpui::MouseDownEvent, window, cx| {
                        cx.stop_propagation();
                        shell.close_tab_with_force(tab_id, event.modifiers.shift, window, cx);
                    }),
                )
                .on_click(cx.listener(move |shell, _, window, cx| {
                    if let Some(p) = shell.workspace.ws.active_mut() {
                        p.layout.activate(tab_id);
                    }
                    shell.layout_changed(window, cx);
                }))
                .children(focused_bar)
                .child(gpui_icon(tab_kind_icon(&tab.kind), 11.0, if active { colors.accent } else { colors.muted }))
                .children(indicator)
                .children(tab_hook_icon)
                .child(div().overflow_hidden().text_ellipsis().whitespace_nowrap().child(title))
                .child(
                    div()
                        .id(("close", tab_id as usize))
                        .size(px(16.0))
                        .flex_none()
                        .flex()
                        .items_center()
                        .justify_center()
                        .rounded(px(4.0))
                        .cursor_pointer()
                        .hover(move |s| s.bg(hover_bg))
                        .tooltip(gpui_tooltip("Close tab ⌘W", colors))
                        .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                        .child(gpui_icon("close", 10.0, if active { colors.muted } else { colors.faint }))
                        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                        .on_click(cx.listener(move |shell, event: &gpui::ClickEvent, window, cx| {
                            cx.stop_propagation();
                            shell.close_tab_with_force(tab_id, event.modifiers().shift, window, cx);
                        })),
                ),
        );
    }

    tabs_row = tabs_row.child(
        div()
            .id("companion-tab-drop-tail")
            .w(px(12.0))
            .h(px(24.0))
            .flex_none()
            .rounded(px(4.0))
            .drag_over::<DraggedTab>(move |style, _, _, _| style.border_l_2().border_color(drop_accent))
            .on_drop(cx.listener(move |shell, drag: &DraggedTab, window, cx| {
                let moved = if let Some(p) = shell.workspace.ws.active_mut() {
                    p.layout.move_companion_tab(drag.tab_id, tab_count)
                } else {
                    false
                };
                if moved {
                    shell.layout_changed(window, cx);
                }
            })),
    );
    tabs_row
}

/// Every tab's title in a collection, with a number after names that repeat (`zsh 1`, `zsh 2`).
pub fn numbered_titles<'a>(shell: &Shell, tabs: impl Iterator<Item = &'a Tab>, cx: &App) -> std::collections::HashMap<TabId, String> {
    let titled: Vec<(TabId, String)> = tabs.map(|t| (t.id, tab_title(shell, t, cx))).collect();
    let mut total: std::collections::HashMap<&str, usize> = std::collections::HashMap::new();
    for (_, title) in &titled {
        *total.entry(title.as_str()).or_default() += 1;
    }
    let mut seen: std::collections::HashMap<String, usize> = std::collections::HashMap::new();
    let mut out = std::collections::HashMap::new();
    for (id, title) in &titled {
        let name = if total[title.as_str()] > 1 {
            let n = seen.entry(title.clone()).or_default();
            *n += 1;
            format!("{title} {n}")
        } else {
            title.clone()
        };
        out.insert(*id, name);
    }
    out
}

pub fn tab_title(shell: &Shell, tab: &Tab, cx: &App) -> String {
    match &tab.kind {
        PaneKind::Terminal { link: Some(link), .. } => link.title.clone(),
        PaneKind::Terminal { terminal_id, .. } => shell
            .workspace
            .terminals
            .get(terminal_id)
            .map(|t| terminal_name(t.view.read(cx)))
            .unwrap_or_else(shell_name),
        PaneKind::Chat { runtime, title, .. } => title
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(String::from)
            .unwrap_or_else(|| chat_runtime_label(runtime).to_string()),
        PaneKind::Trajectory => vibevalley_core::i18n::t("web.devtools.tabs.trajectory", &[]),
        PaneKind::Files => vibevalley_core::i18n::t("web.shell.sidebar.files", &[]),
        PaneKind::File { path } => path.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default(),
        PaneKind::Diff { spec, path, .. } => {
            let what = match spec {
                vibevalley_workspace::DiffSpec::Unstaged => "Changes".to_string(),
                vibevalley_workspace::DiffSpec::Staged => "Staged".to_string(),
                vibevalley_workspace::DiffSpec::Uncommitted => "Diff".to_string(),
                vibevalley_workspace::DiffSpec::Commit { id } => id.chars().take(8).collect(),
                vibevalley_workspace::DiffSpec::Range { from, to } => format!("{from}..{to}"),
            };
            match path.as_ref().and_then(|p| p.file_name()) {
                Some(name) => format!("{} ({what})", name.to_string_lossy()),
                None => what,
            }
        }
        PaneKind::Hosted { module, props } if module == "detail" => {
            let pid = shell.workspace.ws.active_id().unwrap_or_default();
            if let Some(crate::shell::pane_entity::PaneEntity::Detail(view)) = shell.workspace.panes.get(&(pid, tab.id)).map(|s| &s.entity) {
                view.read(cx).title().to_owned()
            } else {
                props
                    .get("route")
                    .and_then(|r| r.as_str())
                    .and_then(|r| r.rsplit('/').next())
                    .map(|id| {
                        if props["route"].as_str().is_some_and(|r| r.starts_with("/issues/")) {
                            format!("#{id}")
                        } else {
                            id.to_owned()
                        }
                    })
                    .unwrap_or_else(|| "Detail".into())
            }
        }
        PaneKind::Hosted { module, props } => match props.get("path").and_then(|p| p.as_str()) {
            Some(path) => format!("{} ({module})", path.rsplit('/').next().unwrap_or(path)),
            None => module.clone(),
        },
        PaneKind::Diorama { scene, .. } => match scene.as_str() {
            "farm" | "diorama" => "农场".into(),
            other => other.to_string(),
        },
    }
}

#[derive(Clone)]
struct DraggedTab {
    tab_id: TabId,
    title: String,
    colors: Palette,
}

struct DraggedTabGhost {
    title: String,
    colors: Palette,
}

impl Render for DraggedTabGhost {
    fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
        div()
            .h(px(26.0))
            .px(px(10.0))
            .max_w(px(210.0))
            .rounded(px(6.0))
            .border_1()
            .border_color(self.colors.accent)
            .bg(self.colors.elevated)
            .shadow_md()
            .flex()
            .items_center()
            .text_size(px(12.0))
            .text_color(self.colors.text)
            .child(div().overflow_hidden().text_ellipsis().whitespace_nowrap().child(self.title.clone()))
    }
}

/// Computes the insertion index passed to [`vibevalley_workspace::Layout::move_companion_tab`]
/// when dropping a tab onto the left edge of `target_index`.
pub(crate) fn compute_tab_drop_index(from_index: usize, target_index: usize) -> usize {
    if from_index < target_index {
        target_index.saturating_sub(1)
    } else {
        target_index
    }
}

pub(super) fn tab_kind_icon(kind: &PaneKind) -> &'static str {
    match kind {
        PaneKind::Terminal { .. } => "terminal",
        PaneKind::Chat { .. } => "chat",
        PaneKind::Trajectory => "log",
        PaneKind::Files => "folder",
        PaneKind::File { .. } => "file",
        PaneKind::Diff { .. } => "diff",
        PaneKind::Hosted { module, props } if module == "detail" => {
            if props.get("route").and_then(|r| r.as_str()).is_some_and(|r| r.starts_with("/issues/")) {
                "issues"
            } else {
                "notes"
            }
        }
        PaneKind::Hosted { .. } => "open",
        PaneKind::Diorama { .. } => "open",
    }
}

pub(super) fn icon_toggle_btn(id: impl Into<gpui::ElementId>, icon: &str, icon_size: f32, tip: &'static str, active: bool, colors: &Palette) -> Stateful<Div> {
    v_gpui::kit::icon_toggle_button(id, icon, icon_size, tip, active, colors)
}

fn render_tab_content(shell: &Shell, tab: &Tab, pid: ProjectId) -> AnyElement {
    match &tab.kind {
        PaneKind::Terminal { terminal_id, .. } => match shell.workspace.terminals.get(terminal_id) {
            Some(t) => t.view.clone().into_any_element(),
            None => div().into_any_element(),
        },
        _ => match shell.workspace.panes.get(&(pid, tab.id)) {
            Some(p) => p.entity.element(),
            None => div().into_any_element(),
        },
    }
}

pub(super) use v_gpui::kit::transparent;

trait TabLook {
    fn tab_style(self, active: bool, colors: &Palette) -> Self;
}

impl TabLook for gpui::Stateful<gpui::Div> {
    fn tab_style(self, active: bool, colors: &Palette) -> Self {
        if active {
            self.bg(colors.bg).border_color(colors.border).text_color(colors.text)
        } else {
            let hover = colors.hover;
            let text = colors.text;
            self.bg(transparent())
                .border_color(transparent())
                .text_color(colors.muted)
                .hover(move |s| s.bg(hover).text_color(text))
        }
    }
}
