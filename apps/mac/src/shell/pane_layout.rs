//! Renders the active project's layout tree: splits with draggable
//! dividers, and per group a tab bar over the active tab's pane.

use gpui::{
    AnyElement, App, AppContext as _, Context, Div, Hsla, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Render, Stateful,
    StatefulInteractiveElement as _, Styled as _, Window, canvas, div, px, relative,
};
use vibevalley_workspace::{Axis, Group, GroupId, Layout, Node, PaneKind, ProjectId, Tab, TabId};

use crate::host_types::{chat_runtime_label, shell_name};
use crate::icon::{TOOLTIP_SHOW_DELAY, gpui_icon, gpui_tooltip};
use crate::panes::terminal_name;
use crate::theme::{Palette, Ui};

use super::Shell;
use super::pane_menus::{render_new_tab_slot, render_tab_context_menu, render_tab_list_slot, render_terminal_hooks_slot};

pub fn render_main(shell: &mut Shell, window: &mut Window, cx: &mut Context<Shell>) -> AnyElement {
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
    let layout = project.layout.clone();
    render_node(shell, &layout, &layout.root, window, cx)
}

fn render_node(shell: &mut Shell, layout: &Layout, node: &Node, window: &mut Window, cx: &mut Context<Shell>) -> AnyElement {
    match node {
        Node::Group(g) => render_group(shell, layout, g, window, cx),
        Node::Split(s) => {
            let colors = Ui::get(cx).colors.clone();
            let bounds = shell.chrome.split_bounds.clone();
            let id = s.id;
            let horizontal = s.axis == Axis::Horizontal;
            let mut container = div().size_full().relative().flex().when_horizontal(horizontal).child(
                canvas(
                    move |b, _, _| {
                        bounds.insert(id, b);
                    },
                    |_, _, _, _| {},
                )
                .absolute()
                .size_full(),
            );
            for (i, child) in s.children.iter().enumerate() {
                let ratio = s.ratios.get(i).copied().unwrap_or(1.0 / s.children.len() as f32);
                let inner = render_node(shell, layout, child, window, cx);
                let cell = if horizontal {
                    div().h_full().w(relative(ratio)).min_w_0().overflow_hidden().child(inner)
                } else {
                    div().w_full().h(relative(ratio)).min_h_0().overflow_hidden().child(inner)
                };
                container = container.child(cell);
                if i + 1 < s.children.len() {
                    let divider_hover = colors.accent;
                    let divider = div()
                        .id(("divider", (id as usize) * 64 + i))
                        .flex_none()
                        .bg(colors.border)
                        .hover(move |s| s.bg(divider_hover))
                        .on_mouse_down(
                            MouseButton::Left,
                            cx.listener(move |shell, _, _, cx| {
                                cx.stop_propagation();
                                shell.chrome.window_drag_origin = None;
                                shell.chrome.dragging_split = Some((id, i));
                            }),
                        );
                    container = container.child(if horizontal {
                        divider.w(px(1.0)).h_full().cursor_col_resize()
                    } else {
                        divider.h(px(1.0)).w_full().cursor_row_resize()
                    });
                }
            }
            container.into_any_element()
        }
    }
}

trait FlexDir {
    fn when_horizontal(self, horizontal: bool) -> Self;
}

impl FlexDir for gpui::Div {
    fn when_horizontal(self, horizontal: bool) -> Self {
        if horizontal { self.flex_row() } else { self.flex_col() }
    }
}

/// Every tab's title in a project, with a number after names that repeat, so
/// the tab bar and the sidebar tell the same shells apart the same way.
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
        PaneKind::File { path } => path.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default(),
        PaneKind::Diff { spec, path, .. } => {
            let what = match spec {
                vibevalley_workspace::DiffSpec::Unstaged => "Changes".to_string(),
                vibevalley_workspace::DiffSpec::Staged => "Staged".to_string(),
                vibevalley_workspace::DiffSpec::Uncommitted => "Uncommitted".to_string(),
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
            if let Some(crate::panes::PaneEntity::Detail(view)) = shell.workspace.panes.get(&(pid, tab.id)).map(|s| &s.entity) {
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

fn render_group(shell: &mut Shell, layout: &Layout, g: &Group, _: &mut Window, cx: &mut Context<Shell>) -> AnyElement {
    let colors = Ui::get(cx).colors.clone();
    let focused = layout.focused == g.id;
    let group_id = g.id;
    let pid = shell.workspace.ws.active_id().unwrap_or_default();
    let groups = layout.groups();
    let multi_group = groups.len() > 1;
    let is_first_group = groups.first().is_some_and(|first| first.id == group_id);
    let is_last_group = groups.last().is_some_and(|last| last.id == group_id);
    let sidebar_visible = shell.chrome.sidebar_visible;
    let inspector_open = shell.chrome.inspector_open;

    let names = shell
        .workspace
        .ws
        .active()
        .map(|p| numbered_titles(shell, p.layout.tabs(), cx))
        .unwrap_or_default();

    let tab_list_slot = render_tab_list_slot(shell, g, pid, &names, &colors, cx);
    let tabs_wrap = div()
        .h_full()
        .flex_1()
        .min_w_0()
        .flex()
        .flex_row()
        .items_center()
        .child(render_tabs_row(
            shell,
            g,
            pid,
            focused,
            multi_group,
            is_first_group,
            sidebar_visible,
            &names,
            &colors,
            cx,
        ))
        .children(tab_list_slot)
        .child(render_new_tab_slot(shell, group_id, is_last_group, &colors, cx));

    let hook_badge_slot = render_terminal_hooks_slot(shell, g, pid, is_last_group, &colors, cx);

    let mut bar = div()
        .h(px(44.0))
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .bg(colors.surface)
        .border_b_1()
        .border_color(colors.border)
        .child(tabs_wrap)
        .children(hook_badge_slot);

    if is_last_group {
        bar = bar.child(render_inspector_toggle(inspector_open, &colors, cx));
    }

    let content = render_group_content(shell, g, pid);
    let tab_ctx_menu = shell
        .workspace
        .tab_context_menu
        .filter(|(gid, _, _)| *gid == group_id)
        .and_then(|(_, tid, pos)| render_tab_context_menu(g, tid, pos, &colors, cx));

    div()
        .id(("group", group_id as usize))
        .relative()
        .size_full()
        .flex()
        .flex_col()
        .capture_any_mouse_down(cx.listener(move |shell, _, _, cx| {
            let mut changed = shell.workspace.chat_menu_group.take().is_some();
            if shell.workspace.tab_list_menu_group.take().is_some() {
                changed = true;
            }
            if shell.workspace.tab_context_menu.take().is_some() {
                changed = true;
            }
            if shell.workspace.terminal_hooks_menu_group.take().is_some() {
                changed = true;
            }
            if let Some(p) = shell.workspace.ws.active_mut()
                && p.layout.focused != group_id
            {
                p.layout.focus_group(group_id);
                changed = true;
            }
            if changed {
                cx.notify();
            }
        }))
        .child(bar)
        .child(div().flex_1().min_h_0().child(content))
        .children(tab_ctx_menu)
        .into_any_element()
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

/// Computes the insertion index passed to [`Layout::move_tab`] when dropping a tab
/// onto the left edge of `target_index` in `to_group`.
pub(crate) fn compute_tab_drop_index(from_group: GroupId, from_index: usize, to_group: GroupId, target_index: usize) -> usize {
    if from_group == to_group && from_index < target_index {
        target_index.saturating_sub(1)
    } else {
        target_index
    }
}

pub(super) fn tab_kind_icon(kind: &PaneKind) -> &'static str {
    match kind {
        PaneKind::Terminal { .. } => "terminal",
        PaneKind::Chat { .. } => "chat",
        PaneKind::File { .. } => "file",
        PaneKind::Diff { .. } => "open",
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

#[allow(clippy::too_many_arguments)]
fn render_tabs_row(
    shell: &mut Shell,
    g: &Group,
    pid: ProjectId,
    focused: bool,
    multi_group: bool,
    is_first_group: bool,
    sidebar_visible: bool,
    names: &std::collections::HashMap<TabId, String>,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> Stateful<Div> {
    let hover_bg = colors.hover;
    let drop_accent = colors.accent;
    let group_id = g.id;
    let tab_count = g.tabs.len();
    let scroll_handle = shell.workspace.tab_bar_scrolls.entry(group_id).or_default().clone();
    let mut tabs_row = div()
        .id(("tabbar", group_id as usize))
        .h_full()
        .min_w_0()
        .flex_shrink(1.0)
        .pl(px(6.0))
        .pr(px(2.0))
        .flex()
        .flex_row()
        .items_center()
        .gap(px(4.0))
        .overflow_x_scroll()
        .track_scroll(&scroll_handle);
    if is_first_group && !sidebar_visible {
        tabs_row = tabs_row.child(
            icon_toggle_btn("expand-left-sidebar", "sidebar", 14.0, "Show sidebar ⌘B", false, colors)
                .mr(px(2.0))
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|s, _, _, cx| {
                        cx.stop_propagation();
                        s.toggle_sidebar(cx);
                    }),
                ),
        );
    }
    for (i, tab) in g.tabs.iter().enumerate() {
        let active = i == g.active;
        let tab_id = tab.id;
        let title = names.get(&tab.id).cloned().unwrap_or_else(|| tab_title(shell, tab, cx));
        let (attention, chat_working) = match &tab.kind {
            PaneKind::Terminal { terminal_id, .. } => (
                shell.workspace.ws.active().and_then(|p| p.terminal(terminal_id)).is_some_and(|t| t.attention),
                false,
            ),
            PaneKind::Chat { .. } => shell
                .workspace
                .chat_statuses
                .get(&(pid, tab.id))
                .map(|s| (s.attention, s.status == "working"))
                .unwrap_or((false, false)),
            _ => (false, false),
        };
        let indicator = if attention {
            Some(div().size(px(6.0)).flex_none().rounded_full().bg(colors.warning))
        } else if chat_working {
            Some(div().size(px(6.0)).flex_none().rounded_full().bg(colors.accent))
        } else {
            None
        };
        let tab_hook_icon = match &tab.kind {
            PaneKind::Terminal { .. } => {
                let hook_status = shell.terminal_hook_status_for_tab(tab, cx);
                crate::terminal::hook_badge_label(&hook_status)
                    .map(|_| gpui_icon("plug", 11.0, if hook_status.pending_restart { colors.warning } else { colors.accent }))
            }
            _ => None,
        };
        let focused_bar = if active && focused && multi_group {
            Some(
                div()
                    .absolute()
                    .bottom_0()
                    .left(px(8.0))
                    .right(px(8.0))
                    .h(px(2.0))
                    .rounded_full()
                    .bg(colors.accent),
            )
        } else {
            None
        };
        let drag_payload = DraggedTab {
            tab_id,
            title: title.clone(),
            colors: colors.clone(),
        };
        tabs_row = tabs_row.child(
            div()
                .id(("tab", tab_id as usize))
                .relative()
                .h(px(26.0))
                .pl(px(10.0))
                .pr(px(4.0))
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.0))
                .max_w(px(210.0))
                .rounded(px(6.0))
                .border_1()
                .text_size(px(12.0))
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
                            Some((from_group, from_idx)) => compute_tab_drop_index(from_group, from_idx, group_id, i),
                            None => i,
                        };
                        p.layout.move_tab(drag.tab_id, group_id, target_idx)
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
                        shell.workspace.chat_menu_group = None;
                        shell.workspace.tab_list_menu_group = None;
                        shell.workspace.terminal_hooks_menu_group = None;
                        shell.workspace.tab_context_menu = Some((group_id, tab_id, event.position));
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
                        p.layout.focus_group(group_id);
                    }
                    shell.layout_changed(window, cx);
                }))
                .children(focused_bar)
                .children(indicator)
                .children(tab_hook_icon)
                .child(div().overflow_hidden().text_ellipsis().whitespace_nowrap().child(title))
                .child(
                    div()
                        .id(("close", tab_id as usize))
                        .size(px(18.0))
                        .flex_none()
                        .flex()
                        .items_center()
                        .justify_center()
                        .rounded(px(4.0))
                        .cursor_pointer()
                        .hover(move |s| s.bg(hover_bg))
                        .tooltip(gpui_tooltip("Close tab ⌘W", colors))
                        .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
                        .child(gpui_icon("close", 11.0, if active { colors.muted } else { colors.faint }))
                        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                        .on_click(cx.listener(move |shell, event: &gpui::ClickEvent, window, cx| {
                            cx.stop_propagation();
                            shell.close_tab_with_force(tab_id, event.modifiers().shift, window, cx);
                        })),
                ),
        );
    }
    // Trailing drop target so dragging a tab past the last tab appends it to the end of this group.
    tabs_row = tabs_row.child(
        div()
            .id(("tab-drop-tail", group_id as usize))
            .w(px(12.0))
            .h(px(26.0))
            .flex_none()
            .rounded(px(4.0))
            .drag_over::<DraggedTab>(move |style, _, _, _| style.border_l_2().border_color(drop_accent))
            .on_drop(cx.listener(move |shell, drag: &DraggedTab, window, cx| {
                let moved = if let Some(p) = shell.workspace.ws.active_mut() {
                    p.layout.move_tab(drag.tab_id, group_id, tab_count)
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

fn render_inspector_toggle(inspector_open: bool, colors: &Palette, cx: &mut Context<Shell>) -> Stateful<Div> {
    icon_toggle_btn("toggle-inspector", "sidebarRight", 14.0, "Toggle inspector", inspector_open, colors)
        .ml(px(4.0))
        .mr(px(6.0))
        .on_mouse_down(
            MouseButton::Left,
            cx.listener(|s, _, _, cx| {
                cx.stop_propagation();
                s.toggle_inspector(cx);
            }),
        )
}

pub(super) fn icon_toggle_btn(id: impl Into<gpui::ElementId>, icon: &str, icon_size: f32, tip: &'static str, active: bool, colors: &Palette) -> Stateful<Div> {
    let hover_bg = colors.hover;
    let btn = div()
        .id(id)
        .size(px(26.0))
        .flex_none()
        .flex()
        .items_center()
        .justify_center()
        .rounded(px(6.0))
        .border_1()
        .cursor_pointer()
        .tooltip(gpui_tooltip(tip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY);
    if active {
        btn.bg(colors.elevated)
            .border_color(colors.border)
            .child(gpui_icon(icon, icon_size, colors.text))
    } else {
        btn.bg(transparent())
            .border_color(transparent())
            .hover(move |s| s.bg(hover_bg))
            .child(gpui_icon(icon, icon_size, colors.muted))
    }
}

fn render_group_content(shell: &Shell, g: &Group, pid: ProjectId) -> AnyElement {
    match g.active_tab() {
        Some(Tab {
            kind: PaneKind::Terminal { terminal_id, .. },
            ..
        }) => match shell.workspace.terminals.get(terminal_id) {
            Some(t) => t.view.clone().into_any_element(),
            None => div().into_any_element(),
        },
        Some(tab) => match shell.workspace.panes.get(&(pid, tab.id)) {
            Some(p) => p.entity.element(),
            None => div().into_any_element(),
        },
        None => div().into_any_element(),
    }
}

pub(super) fn transparent() -> Hsla {
    gpui::hsla(0.0, 0.0, 0.0, 0.0)
}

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
