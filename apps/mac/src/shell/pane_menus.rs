//! Companion tab context menu and terminal hooks popover for [`super::pane_layout`].

use gpui::{
    AnyElement, ClipboardItem, Context, Div, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Stateful, StatefulInteractiveElement as _,
    Styled as _, anchored, deferred, div, px,
};
use vibevalley_workspace::{PaneKind, ProjectId, Tab, TabId};

use crate::platform::theme::Palette;
use v_gpui::kit::{TOOLTIP_SHOW_DELAY, gpui_icon, gpui_tooltip};

use super::Shell;
use super::pane_layout::transparent;

pub(super) fn render_companion_tab_context_menu(
    tabs: &[Tab],
    tab_id: TabId,
    pos: gpui::Point<gpui::Pixels>,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> Option<AnyElement> {
    let idx = tabs.iter().position(|t| t.id == tab_id)?;
    let tab = &tabs[idx];
    let other_ids: Vec<TabId> = tabs.iter().filter(|t| t.id != tab_id).map(|t| t.id).collect();
    let right_ids: Vec<TabId> = tabs.iter().skip(idx + 1).map(|t| t.id).collect();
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
                        let _ = crate::platform::host::reveal(&reveal_path);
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

pub(super) fn render_terminal_hooks_slot(shell: &Shell, active_tab: &Tab, pid: ProjectId, colors: &Palette, cx: &mut Context<Shell>) -> Option<Div> {
    let model = shell.terminal_hook_menu_model(pid, active_tab, cx)?;
    let menu_open = shell.workspace.terminal_hooks_menu_open;
    let active_tab_id = active_tab.id;
    let hover_bg = colors.hover;
    let has_active = !model.status.active_hooks.is_empty();
    let pending = model.status.pending_restart;
    let badge_text = v_gpui::terminal::hook_badge_label(&model.status);
    let accent_color = if pending {
        colors.warning
    } else if has_active {
        colors.accent
    } else {
        colors.muted
    };

    let tooltip = if pending {
        let names = v_gpui::terminal::hook_names_csv(&model.status.active_hooks);
        vibevalley_core::i18n::t("desktop.terminal.hooks.tooltipPending", &[("hooks", names.into())])
    } else if has_active {
        let names = v_gpui::terminal::hook_names_csv(&model.status.active_hooks);
        vibevalley_core::i18n::t("desktop.terminal.hooks.tooltipActive", &[("hooks", names.into())])
    } else {
        vibevalley_core::i18n::t("desktop.terminal.hooks.tooltipOff", &[])
    };

    let mut trigger = div()
        .id("terminal-hooks-btn")
        .h(px(24.0))
        .px(px(if badge_text.is_some() { 6.0 } else { 0.0 }))
        .flex_none()
        .flex()
        .flex_row()
        .items_center()
        .justify_center()
        .gap(px(4.0))
        .rounded(px(5.0))
        .border_1()
        .cursor_pointer()
        .tooltip(gpui_tooltip(tooltip, colors))
        .tooltip_show_delay(TOOLTIP_SHOW_DELAY)
        .on_mouse_down(
            MouseButton::Left,
            cx.listener(move |shell, _, _, cx| {
                cx.stop_propagation();
                shell.workspace.tab_context_menu = None;
                shell.workspace.terminal_hooks_menu_open = !menu_open;
                cx.notify();
            }),
        );
    if badge_text.is_none() {
        trigger = trigger.w(px(24.0));
    }
    trigger = if menu_open {
        trigger.bg(colors.elevated).border_color(colors.border)
    } else if pending {
        trigger.bg(colors.surface).border_color(colors.warning).hover(move |s| s.bg(hover_bg))
    } else if has_active {
        trigger.bg(colors.selected).border_color(colors.border).hover(move |s| s.bg(hover_bg))
    } else {
        trigger.bg(transparent()).border_color(transparent()).hover(move |s| s.bg(hover_bg))
    };
    trigger = trigger.child(gpui_icon("plug", 11.0, accent_color));
    if let Some(label) = badge_text {
        trigger = trigger.child(div().text_size(px(10.5)).text_color(accent_color).child(label));
    }

    let menu = menu_open.then(|| render_terminal_hooks_menu(&model, pid, active_tab_id, colors, cx));
    Some(div().relative().flex_none().child(trigger).children(menu))
}

fn render_terminal_hooks_menu(
    model: &crate::shell::panes::hooks::TerminalHookMenuModel,
    pid: ProjectId,
    active_tab_id: TabId,
    colors: &Palette,
    cx: &mut Context<Shell>,
) -> AnyElement {
    let hover_bg = colors.hover;
    let has_active = !model.status.active_hooks.is_empty();
    let pending = model.status.pending_restart;

    let mut panel = popover_panel("terminal-hooks-menu", 280.0, 8.0, 6.0, colors)
        .on_mouse_down_out(cx.listener(|shell, _, _, cx| {
            if shell.workspace.terminal_hooks_menu_open {
                shell.workspace.terminal_hooks_menu_open = false;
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
            .id(("terminal-hook-tab-toggle", idx))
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
                .id(("terminal-hook-ws-toggle", idx))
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
        let names = v_gpui::terminal::hook_names_csv(&model.status.active_hooks);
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
                        .id("terminal-hook-restart")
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
    v_gpui::kit::menu_row(id, colors).justify_between().gap(px(8.0))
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
