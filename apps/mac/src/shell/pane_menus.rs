//! Tab bar popovers and context menus for [`super::pane_layout`].

use gpui::{
    AnyElement, ClipboardItem, Context, Div, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Stateful, StatefulInteractiveElement as _,
    Styled as _, anchored, deferred, div, px,
};
use vibevalley_workspace::{Group, GroupId, PaneKind, ProjectId, TabId};

use crate::icon::{TOOLTIP_SHOW_DELAY, gpui_icon, gpui_tooltip};
use crate::theme::Palette;

use super::Shell;
use super::pane_layout::{icon_toggle_btn, tab_kind_icon, tab_title, transparent};

pub(super) fn render_tab_context_menu(
    g: &Group,
    tab_id: TabId,
    pos: gpui::Point<gpui::Pixels>,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> Option<AnyElement> {
    let idx = g.tabs.iter().position(|t| t.id == tab_id)?;
    let tab = &g.tabs[idx];
    let other_ids: Vec<TabId> = g.tabs.iter().filter(|t| t.id != tab_id).map(|t| t.id).collect();
    let right_ids: Vec<TabId> = g.tabs.iter().skip(idx + 1).map(|t| t.id).collect();
    let file_path = match &tab.kind {
        PaneKind::File { path, .. } => Some(path.clone()),
        _ => None,
    };

    let mut items = div()
        .id(("tab-context-menu", tab_id as usize))
        .w(px(196.0))
        .p(px(4.0))
        .rounded(px(8.0))
        .border_1()
        .border_color(colors.border)
        .bg(colors.elevated)
        .shadow_lg()
        .flex()
        .flex_col()
        .gap(px(1.0))
        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation());

    items = items.child(
        menu_row(("tab-ctx-close", tab_id as usize), colors)
            .gap(px(8.0))
            .child(gpui_icon("close", 12.0, colors.muted))
            .child("Close tab")
            .on_click(cx.listener(move |shell, _, window, cx| {
                shell.workspace.tab_context_menu = None;
                shell.close_tab_with_force(tab_id, false, window, cx);
            })),
    );

    if !other_ids.is_empty() {
        items = items.child(
            menu_row(("tab-ctx-close-others", tab_id as usize), colors)
                .gap(px(8.0))
                .child(gpui_icon("close", 12.0, colors.muted))
                .child("Close other tabs")
                .on_click(cx.listener(move |shell, _, window, cx| {
                    shell.workspace.tab_context_menu = None;
                    for id in &other_ids {
                        shell.close_tab_with_force(*id, false, window, cx);
                    }
                })),
        );
    }

    if !right_ids.is_empty() {
        items = items.child(
            menu_row(("tab-ctx-close-right", tab_id as usize), colors)
                .gap(px(8.0))
                .child(gpui_icon("next", 12.0, colors.muted))
                .child("Close tabs to the right")
                .on_click(cx.listener(move |shell, _, window, cx| {
                    shell.workspace.tab_context_menu = None;
                    for id in &right_ids {
                        shell.close_tab_with_force(*id, false, window, cx);
                    }
                })),
        );
    }

    if let Some(path) = file_path {
        let copy_path = path.to_string_lossy().into_owned();
        let reveal_path = path;
        items = items
            .child(div().my(px(2.0)).h(px(1.0)).w_full().bg(colors.border))
            .child(
                menu_row(("tab-ctx-copy-path", tab_id as usize), colors)
                    .gap(px(8.0))
                    .child(gpui_icon("copy", 12.0, colors.muted))
                    .child("Copy path")
                    .on_click(cx.listener(move |shell, _, _, cx| {
                        shell.workspace.tab_context_menu = None;
                        cx.write_to_clipboard(ClipboardItem::new_string(copy_path.clone()));
                        cx.notify();
                    })),
            )
            .child(
                menu_row(("tab-ctx-reveal", tab_id as usize), colors)
                    .gap(px(8.0))
                    .child(gpui_icon("folder", 12.0, colors.muted))
                    .child("Reveal in Finder")
                    .on_click(cx.listener(move |shell, _, _, cx| {
                        shell.workspace.tab_context_menu = None;
                        let _ = crate::host::reveal(&reveal_path);
                        cx.notify();
                    })),
            );
    }

    Some(
        deferred(anchored().position(pos).snap_to_window_with_margin(px(8.0)).child(items))
            .with_priority(3)
            .into_any_element(),
    )
}

pub(super) fn render_tab_list_slot(
    shell: &mut Shell,
    g: &Group,
    pid: ProjectId,
    names: &std::collections::HashMap<TabId, String>,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> Option<Div> {
    if g.tabs.len() <= 1 {
        return None;
    }
    let group_id = g.id;
    let menu_open = shell.workspace.tab_list_menu_group == Some(group_id);
    let hover_bg = colors.hover;
    let show_count = g.tabs.len() >= 4;
    let count_text = g.tabs.len().to_string();

    let mut trigger = div()
        .id(("tab-list-btn", group_id as usize))
        .h(px(26.0))
        .px(px(if show_count { 6.0 } else { 0.0 }))
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .justify_center()
        .gap(px(3.0))
        .rounded(px(6.0))
        .border_1()
        .cursor_pointer()
        .tooltip(gpui_tooltip("All tabs", colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
        .on_mouse_down(
            MouseButton::Left,
            cx.listener(move |shell, _, _, cx| {
                cx.stop_propagation();
                shell.workspace.chat_menu_group = None;
                shell.workspace.terminal_hooks_menu_group = None;
                shell.workspace.tab_list_menu_group = if menu_open { None } else { Some(group_id) };
                cx.notify();
            }),
        );
    if !show_count {
        trigger = trigger.w(px(26.0));
    }
    trigger = if menu_open {
        trigger.bg(colors.elevated).border_color(colors.border)
    } else {
        trigger.bg(transparent()).border_color(transparent()).hover(move |s| s.bg(hover_bg))
    };
    if show_count {
        trigger = trigger.child(
            div()
                .text_size(px(11.0))
                .text_color(if menu_open { colors.text } else { colors.muted })
                .child(count_text),
        );
    }
    trigger = trigger.child(gpui_icon("choose", 12.0, if menu_open { colors.text } else { colors.muted }));

    let menu = menu_open.then(|| render_tab_list_menu(shell, g, pid, names, colors, cx));
    Some(div().relative().ml(px(2.0)).flex_none().child(trigger).children(menu))
}

fn render_tab_list_menu(
    shell: &Shell,
    g: &Group,
    pid: ProjectId,
    names: &std::collections::HashMap<TabId, String>,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> AnyElement {
    let group_id = g.id;
    let hover_bg = colors.hover;
    let mut list = div()
        .id(("tab-list-scroll", group_id as usize))
        .max_h(px(360.0))
        .overflow_y_scroll()
        .flex()
        .flex_col()
        .gap(px(2.0));
    for (idx, tab) in g.tabs.iter().enumerate() {
        let active = idx == g.active;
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
        let mut row = menu_row(("tab-list-item", tab_id as usize), colors);
        if active {
            row = row.bg(colors.selected);
        }
        list = list.child(
            row.child(
                div()
                    .min_w_0()
                    .flex_1()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(7.0))
                    .child(gpui_icon(tab_kind_icon(&tab.kind), 12.0, if active { colors.accent } else { colors.muted }))
                    .children(indicator)
                    .child(div().min_w_0().flex_1().overflow_hidden().text_ellipsis().whitespace_nowrap().child(title)),
            )
            .child(
                div()
                    .flex_none()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(4.0))
                    .children(active.then(|| gpui_icon("check", 12.0, colors.accent)))
                    .child(
                        div()
                            .id(("tab-list-close", tab_id as usize))
                            .size(px(18.0))
                            .flex()
                            .items_center()
                            .justify_center()
                            .rounded(px(4.0))
                            .hover(move |s| s.bg(hover_bg))
                            .child(gpui_icon("close", 11.0, colors.faint))
                            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                            .on_click(cx.listener(move |shell, event: &gpui::ClickEvent, window, cx| {
                                cx.stop_propagation();
                                shell.close_tab_with_force(tab_id, event.modifiers().shift, window, cx);
                            })),
                    ),
            )
            .on_click(cx.listener(move |shell, _, window, cx| {
                shell.workspace.tab_list_menu_group = None;
                if let Some(p) = shell.workspace.ws.active_mut() {
                    p.layout.activate(tab_id);
                    p.layout.focus_group(group_id);
                }
                if let Some(handle) = shell.workspace.tab_bar_scrolls.get(&group_id) {
                    let has_sidebar_btn = shell
                        .workspace
                        .ws
                        .active()
                        .and_then(|p| p.layout.groups().first().map(|first| first.id == group_id))
                        .unwrap_or(false)
                        && !shell.chrome.sidebar_visible;
                    handle.scroll_to_item(idx + usize::from(has_sidebar_btn));
                }
                shell.layout_changed(window, cx);
            })),
        );
    }
    let panel = popover_panel(("tab-list-menu", group_id as usize), 248.0, 4.0, 2.0, colors)
        .on_mouse_down_out(cx.listener(|shell, _, _, cx| {
            if shell.workspace.tab_list_menu_group.take().is_some() {
                cx.notify();
            }
        }))
        .child(list);
    anchored_popover(gpui::Anchor::TopRight, panel)
}

pub(super) fn render_new_tab_slot(shell: &mut Shell, group_id: GroupId, is_last_group: bool, colors: &Palette, cx: &mut Context<Shell>) -> Div {
    let menu_open = shell.workspace.chat_menu_group == Some(group_id);
    let new_btn = icon_toggle_btn(("new-tab", group_id as usize), "add", 13.0, "New terminal / chat", menu_open, colors).on_mouse_down(
        MouseButton::Left,
        cx.listener(move |shell, _, _, cx| {
            cx.stop_propagation();
            // Use render-time `menu_open`: `on_mouse_down_out` already cleared
            // `chat_menu_group` during capture when clicking `+` to toggle off.
            shell.workspace.tab_list_menu_group = None;
            shell.workspace.terminal_hooks_menu_group = None;
            shell.workspace.chat_menu_group = if menu_open { None } else { Some(group_id) };
            cx.notify();
        }),
    );
    let chat_menu = menu_open.then(|| render_chat_menu(group_id, colors, cx));
    div()
        .relative()
        .ml(px(2.0))
        .mr(px(if is_last_group { 2.0 } else { 6.0 }))
        .flex_none()
        .child(new_btn)
        .children(chat_menu)
}

fn render_chat_menu(group_id: GroupId, colors: &Palette, cx: &mut Context<Shell>) -> AnyElement {
    let choices = [("antigravity", "Antigravity"), ("claude", "Claude Code"), ("codex", "Codex")];
    let mut panel = popover_panel(("chat-runtime-menu", group_id as usize), 216.0, 4.0, 2.0, colors)
        .on_mouse_down_out(cx.listener(|shell, _, _, cx| {
            if shell.workspace.chat_menu_group.take().is_some() {
                cx.notify();
            }
        }))
        .child(
            menu_row(("new-terminal-item", group_id as usize), colors)
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.0))
                        .child(gpui_icon("terminal", 13.0, colors.muted))
                        .child(vibevalley_core::i18n::t("desktop.workspace.newTerminal", &[])),
                )
                .child(div().text_size(px(11.0)).text_color(colors.faint).child("⌘T"))
                .on_click(cx.listener(move |shell, _, window, cx| {
                    shell.workspace.chat_menu_group = None;
                    if let Some(p) = shell.workspace.ws.active_mut() {
                        p.layout.focus_group(group_id);
                    }
                    shell.new_terminal(None, window, cx);
                })),
        )
        .child(div().my(px(2.0)).mx(px(4.0)).h(px(1.0)).bg(colors.border))
        .child(
            div()
                .px(px(8.0))
                .py(px(3.0))
                .flex()
                .flex_row()
                .items_center()
                .justify_between()
                .gap(px(8.0))
                .text_size(px(11.0))
                .text_color(colors.faint)
                .child(vibevalley_core::i18n::t("desktop.workspace.newChat", &[]))
                .child(vibevalley_core::i18n::t("desktop.workspace.chooseRuntime", &[])),
        );
    for (idx, (rt_id, rt_label)) in choices.iter().enumerate() {
        let rt_owned = (*rt_id).to_string();
        panel = panel.child(
            menu_row(("chat-runtime", (group_id as usize) * 8 + idx), colors)
                .child(
                    div()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(8.0))
                        .child(gpui_icon("chat", 13.0, colors.accent))
                        .child(vibevalley_core::i18n::t("desktop.workspace.newChatWith", &[("runtime", (*rt_label).into())])),
                )
                .children((idx == 0).then(|| div().text_size(px(11.0)).text_color(colors.faint).child("⇧⌘T")))
                .on_click(cx.listener(move |shell, _, window, cx| {
                    shell.workspace.chat_menu_group = None;
                    if let Some(p) = shell.workspace.ws.active_mut() {
                        p.layout.focus_group(group_id);
                    }
                    shell.new_chat(Some(rt_owned.clone()), window, cx);
                })),
        );
    }
    anchored_popover(gpui::Anchor::TopLeft, panel)
}

pub(super) fn render_terminal_hooks_slot(
    shell: &mut Shell,
    g: &Group,
    pid: ProjectId,
    is_last_group: bool,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> Option<Div> {
    let hover_bg = colors.hover;
    let group_id = g.id;
    let active_tab = g.active_tab()?;
    let PaneKind::Terminal { .. } = &active_tab.kind else {
        return None;
    };
    let active_tab_id = active_tab.id;
    let model = shell.terminal_hook_menu_model(pid, active_tab, cx)?;
    let badge_label = crate::terminal::hook_badge_label(&model.status);
    let badge_tooltip = crate::terminal::hook_badge_tooltip(&model.status);
    let hooks_open = shell.workspace.terminal_hooks_menu_group == Some(group_id);
    let pending = model.status.pending_restart;
    let mut trigger = div()
        .id(("terminal-hooks-btn", group_id as usize))
        .h(px(24.0))
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .justify_center()
        .gap(px(4.0))
        .rounded(px(5.0))
        .border_1()
        .cursor_pointer()
        .tooltip(gpui_tooltip(badge_tooltip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
        .on_mouse_down(
            MouseButton::Left,
            cx.listener(move |shell, _, _, cx| {
                cx.stop_propagation();
                shell.workspace.chat_menu_group = None;
                shell.workspace.tab_list_menu_group = None;
                shell.workspace.terminal_hooks_menu_group = if hooks_open { None } else { Some(group_id) };
                cx.notify();
            }),
        );
    let has_active = badge_label.is_some();
    trigger = if let Some(label) = badge_label {
        trigger
            .px(px(7.0))
            .bg(if hooks_open { colors.elevated } else { colors.selected })
            .border_color(if pending { colors.warning } else { colors.border })
            .child(gpui_icon("plug", 12.0, if pending { colors.warning } else { colors.accent }))
            .child(div().text_size(px(11.0)).text_color(colors.text).child(label))
            .children(pending.then(|| div().size(px(5.0)).rounded_full().bg(colors.warning)))
    } else {
        trigger
            .w(px(24.0))
            .bg(if hooks_open { colors.elevated } else { transparent() })
            .border_color(if hooks_open { colors.border } else { transparent() })
            .hover(move |s| s.bg(hover_bg))
            .child(gpui_icon("plug", 13.0, if hooks_open { colors.text } else { colors.muted }))
    };

    let popover = hooks_open.then(|| render_terminal_hooks_popover(&model, group_id, pid, active_tab_id, has_active, colors, cx));

    Some(
        div()
            .relative()
            .mr(px(if is_last_group { 2.0 } else { 6.0 }))
            .flex_none()
            .child(trigger)
            .children(popover),
    )
}

fn render_terminal_hooks_popover(
    model: &super::panes::hooks::TerminalHookMenuModel,
    group_id: GroupId,
    pid: ProjectId,
    active_tab_id: TabId,
    has_active: bool,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> AnyElement {
    let hover_bg = colors.hover;
    let pending = model.status.pending_restart;
    let mut panel = popover_panel(("terminal-hooks-popover", group_id as usize), 284.0, 8.0, 4.0, colors)
        .on_mouse_down_out(cx.listener(|shell, _, _, cx| {
            if shell.workspace.terminal_hooks_menu_group.take().is_some() {
                cx.notify();
            }
        }))
        .child(
            div()
                .px(px(4.0))
                .pb(px(4.0))
                .flex()
                .flex_col()
                .gap(px(2.0))
                .child(
                    div()
                        .text_size(px(12.5))
                        .text_color(colors.text)
                        .child(vibevalley_core::i18n::t("desktop.terminal.hooks.title", &[])),
                )
                .child(
                    div()
                        .text_size(px(11.0))
                        .text_color(colors.muted)
                        .child(vibevalley_core::i18n::t("desktop.terminal.hooks.subtitle", &[])),
                ),
        )
        .child(div().h(px(1.0)).bg(colors.border))
        .child(
            div()
                .px(px(4.0))
                .pt(px(2.0))
                .text_size(px(11.0))
                .text_color(colors.faint)
                .child(vibevalley_core::i18n::t("desktop.terminal.hooks.tabSection", &[])),
        );

    for (idx, entry) in model.entries.iter().enumerate() {
        let hook_id = entry.id.clone();
        let source_label = match entry.source {
            Some(v_term::HookSource::Workspace) => vibevalley_core::i18n::t("desktop.terminal.hooks.sourceWorkspace", &[]),
            Some(v_term::HookSource::Tab) => vibevalley_core::i18n::t("desktop.terminal.hooks.sourceTab", &[]),
            None => vibevalley_core::i18n::t("desktop.terminal.hooks.sourceOff", &[]),
        };
        let row = div()
            .id(("terminal-hook-tab-toggle", (group_id as usize) * 32 + idx))
            .h(px(28.0))
            .px(px(6.0))
            .rounded(px(6.0))
            .flex()
            .flex_row()
            .items_center()
            .justify_between()
            .gap(px(8.0))
            .cursor_pointer()
            .hover(move |s| s.bg(hover_bg))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.0))
                    .child(gpui_icon(
                        if entry.tab_enabled { "ticked" } else { "plug" },
                        13.0,
                        if entry.tab_enabled { colors.accent } else { colors.faint },
                    ))
                    .child(div().text_size(px(12.5)).text_color(colors.text).child(entry.label.clone())),
            )
            .child(
                div()
                    .px(px(5.0))
                    .py(px(1.0))
                    .rounded(px(4.0))
                    .bg(if entry.tab_enabled { colors.selected } else { colors.surface })
                    .text_size(px(10.5))
                    .text_color(if entry.tab_enabled { colors.accent } else { colors.faint })
                    .child(source_label),
            )
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .on_click(cx.listener(move |shell, _, _, cx| {
                shell.toggle_terminal_tab_hook(pid, active_tab_id, &hook_id, cx);
            }));
        panel = panel.child(row);
    }

    panel = panel.child(div().my(px(2.0)).h(px(1.0)).bg(colors.border)).child(
        div()
            .px(px(4.0))
            .pt(px(2.0))
            .text_size(px(11.0))
            .text_color(colors.faint)
            .child(vibevalley_core::i18n::t("desktop.terminal.hooks.workspaceSection", &[])),
    );

    for (idx, entry) in model.entries.iter().enumerate() {
        let hook_id = entry.id.clone();
        let label = vibevalley_core::i18n::t(
            "desktop.terminal.hooks.workspaceToggle",
            &[("hook", entry.label.clone().into()), ("repo", model.repo_name.clone().into())],
        );
        panel = panel.child(
            div()
                .id(("terminal-hook-ws-toggle", (group_id as usize) * 32 + idx))
                .min_h(px(28.0))
                .px(px(6.0))
                .py(px(4.0))
                .rounded(px(6.0))
                .flex()
                .flex_row()
                .items_center()
                .gap(px(6.0))
                .cursor_pointer()
                .hover(move |s| s.bg(hover_bg))
                .child(gpui_icon(
                    if entry.workspace_enabled { "ticked" } else { "folder" },
                    13.0,
                    if entry.workspace_enabled { colors.accent } else { colors.muted },
                ))
                .child(div().flex_1().text_size(px(11.5)).text_color(colors.text).child(label))
                .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_click(cx.listener(move |shell, _, _, cx| {
                    shell.toggle_workspace_terminal_hook(pid, &hook_id, cx);
                })),
        );
    }

    let summary = if has_active {
        let names = crate::terminal::hook_names_csv(&model.status.active_hooks);
        vibevalley_core::i18n::t("desktop.terminal.hooks.activeSummary", &[("hooks", names.into())])
    } else {
        vibevalley_core::i18n::t("desktop.terminal.hooks.disabledSummary", &[])
    };
    panel = panel.child(div().my(px(2.0)).h(px(1.0)).bg(colors.border)).child(
        div()
            .px(px(4.0))
            .py(px(2.0))
            .text_size(px(11.0))
            .text_color(if has_active { colors.muted } else { colors.faint })
            .child(summary),
    );

    if pending {
        panel = panel.child(
            div()
                .mt(px(2.0))
                .p(px(6.0))
                .rounded(px(6.0))
                .bg(colors.surface)
                .border_1()
                .border_color(colors.warning)
                .flex()
                .flex_row()
                .items_center()
                .justify_between()
                .gap(px(8.0))
                .child(
                    div()
                        .flex_1()
                        .text_size(px(11.0))
                        .text_color(colors.warning)
                        .child(vibevalley_core::i18n::t("desktop.terminal.hooks.pendingRestart", &[])),
                )
                .child(
                    div()
                        .id(("terminal-hook-restart", group_id as usize))
                        .px(px(8.0))
                        .py(px(3.0))
                        .rounded(px(5.0))
                        .bg(colors.accent)
                        .text_size(px(11.0))
                        .text_color(colors.on_accent)
                        .cursor_pointer()
                        .child(vibevalley_core::i18n::t("desktop.terminal.hooks.restartAction", &[]))
                        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                        .on_click(cx.listener(move |shell, _, _, cx| {
                            shell.restart_terminal_tab(pid, active_tab_id, cx);
                        })),
                ),
        );
    }

    anchored_popover(gpui::Anchor::TopRight, panel)
}

fn popover_panel(id: impl Into<gpui::ElementId>, width: f32, pad: f32, gap: f32, colors: &Palette) -> Stateful<Div> {
    div()
        .id(id)
        .w(px(width))
        .p(px(pad))
        .rounded(px(8.0))
        .border_1()
        .border_color(colors.border)
        .bg(colors.elevated)
        .shadow_md()
        .flex()
        .flex_col()
        .gap(px(gap))
        .occlude()
        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .on_mouse_down(MouseButton::Right, |_, _, cx| cx.stop_propagation())
}

fn menu_row(id: impl Into<gpui::ElementId>, colors: &Palette) -> Stateful<Div> {
    let hover_bg = colors.hover;
    div()
        .id(id)
        .h(px(28.0))
        .px(px(8.0))
        .rounded(px(6.0))
        .flex()
        .flex_row()
        .items_center()
        .justify_between()
        .gap(px(8.0))
        .text_size(px(12.5))
        .text_color(colors.text)
        .cursor_pointer()
        .hover(move |s| s.bg(hover_bg))
        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
}

fn anchored_popover(anchor: gpui::Anchor, panel: Stateful<Div>) -> AnyElement {
    gpui::deferred(
        gpui::anchored()
            .anchor(anchor)
            .offset(gpui::point(px(0.0), px(30.0)))
            .snap_to_window_with_margin(gpui::Edges::all(px(8.0)))
            .child(panel),
    )
    .with_priority(1)
    .into_any_element()
}
