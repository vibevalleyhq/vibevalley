use gpui::{
    Context, DispatchPhase, Focusable as _, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Pixels, Render, Styled as _, Window, canvas,
    div, px,
};
use vibevalley_workspace::Axis;

use crate::hosted::frames::PaletteMode;
use crate::theme::Ui;

use super::menus::*;
use super::{Shell, should_ensure_workspace_panes, should_mount_inspector, should_raise_workbench_overlay};

/// The inspector page's tab bar height (`h-11` in `ui/workspace/sidebar/InspectorPane.tsx`).
const INSPECTOR_TAB_BAR_HEIGHT: f32 = 44.0;

impl Render for Shell {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let vdp_on = crate::vdp_bus::vdp_enabled();
        let frame_start = std::time::Instant::now();
        if should_ensure_workspace_panes(self.chrome.native_workspace) {
            self.ensure_panes(window, cx);
        }
        self.sync_sidebar(cx);
        self.sync_inspector(window, cx);
        self.ensure_devtools_overlay(window, cx);
        let colors = Ui::get(cx).colors.clone();
        let sidebar_w: Pixels = px(self.chrome.sidebar_width);
        let main = self.chrome.native_workspace.then(|| super::pane_layout::render_main(self, window, cx));
        let palette = self.overlays.palette.as_ref().filter(|p| p.open).map(|p| {
            let vp = window.viewport_size();
            let palette_w = (f32::from(vp.width) - 32.0).clamp(280.0, 620.0);
            let palette_top = if f32::from(vp.height) < 520.0 { 24.0 } else { 72.0 };
            let palette_h = (f32::from(vp.height) - palette_top - 24.0).clamp(220.0, 420.0);
            div()
                .absolute()
                .inset_0()
                .occlude()
                .flex()
                .flex_col()
                .items_center()
                .pt(px(palette_top))
                .bg(gpui::hsla(0.0, 0.0, 0.0, 0.25))
                .key_context("Palette")
                .on_action(cx.listener(|this, _: &ClosePalette, window, cx| this.close_palette(window, cx)))
                .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| this.close_palette(window, cx)))
                .child(
                    div()
                        .w(px(palette_w))
                        .h(px(palette_h))
                        .rounded(px(12.0))
                        .overflow_hidden()
                        .shadow_lg()
                        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                        .child(p.view.clone()),
                )
        });
        let launch = self.overlays.launch.clone().map(|o| div().absolute().inset_0().occlude().child(o));
        // Until the workbench page commits its first frame the window would show a bare page colour; when no launch scene covers it
        // (VDP and later windows), paint the rail and page so the hand-off has no blank flash.
        let boot_placeholder = (launch.is_none() && !self.workspace.workbench_ready).then(|| {
            div().absolute().inset_0().flex().flex_row().bg(colors.bg).child(
                div()
                    .w(px(self.chrome.global_rail_width))
                    .h_full()
                    .flex_none()
                    .bg(colors.surface)
                    .border_r_1()
                    .border_color(colors.border),
            )
        });
        let startup_pill = self.render_slow_startup_pill(cx);
        let startup_diagnostics = self.render_startup_diagnostics(cx);
        let inspector_overlay = self.render_inspector_overlay(window, cx);
        let devtools_overlay = self.render_devtools_overlay(cx);
        let devtools_capsule = self.render_devtools_capsule(cx);
        let show_inspector = should_mount_inspector(
            self.chrome.native_workspace,
            self.chrome.inspector_open,
            f32::from(window.viewport_size().width),
        );
        let inspector_view = show_inspector
            .then(|| self.chrome.inspector.as_ref().map(|slot| (slot.view.clone(), slot.revealed(cx))))
            .flatten();
        let raise_workbench = should_raise_workbench_overlay(
            self.chrome.modal_overlay,
            self.chrome.native_workspace,
            self.chrome.native_diorama.is_some() || (self.chrome.native_code && self.chrome.code_viewport.has_view()),
        );
        self.sync_file_viewer_occlusion(launch.is_none() && self.chrome.native_workspace && !raise_workbench, cx);
        let workbench_layer = div().size_full().child(self.chrome.workbench.clone());
        let native_workspace_layer = main.map(|main| {
            let inspector_w: Pixels = px(self.chrome.inspector_width);
            let sidebar_view = self.shown_sidebar().cloned();
            div()
                .id("workspace")
                .key_context("Workspace")
                .occlude()
                .absolute()
                .top_0()
                .bottom_0()
                .right_0()
                .left(px(self.chrome.global_rail_width))
                .flex()
                .flex_row()
                .bg(colors.bg)
                .children(sidebar_view.as_ref().map(|view| div().w(sidebar_w).h_full().flex_none().child(view.clone())))
                .children(sidebar_view.is_some().then(|| {
                    div()
                        .id("sidebar-divider")
                        .w(px(1.0))
                        .h_full()
                        .flex_none()
                        .bg(colors.border)
                        .cursor_col_resize()
                        .on_mouse_down(
                            MouseButton::Left,
                            cx.listener(|s, _, _, cx| {
                                cx.stop_propagation();
                                s.chrome.window_drag_origin = None;
                                s.chrome.resizing_sidebar = true;
                            }),
                        )
                }))
                .child(div().flex_1().h_full().min_w_0().child(main))
                .children(inspector_view.is_some().then(|| {
                    div()
                        .id("inspector-divider")
                        .w(px(1.0))
                        .h_full()
                        .flex_none()
                        .bg(colors.border)
                        .cursor_col_resize()
                        .on_mouse_down(
                            MouseButton::Left,
                            cx.listener(|s, _, _, cx| {
                                cx.stop_propagation();
                                s.chrome.window_drag_origin = None;
                                s.chrome.resizing_inspector = true;
                            }),
                        )
                }))
                .children(inspector_view.map(|(view, revealed)| {
                    // Until a new view draws its first pushed frame, a panel-coloured placeholder with the tab bar's rule
                    // covers it: the view still lays out at its width underneath, and no empty or page-coloured panel shows.
                    div().relative().w(inspector_w).h_full().flex_none().child(view).children((!revealed).then(|| {
                        div()
                            .id("inspector-placeholder")
                            .absolute()
                            .inset_0()
                            .occlude()
                            .bg(colors.surface)
                            .child(div().h(px(INSPECTOR_TAB_BAR_HEIGHT)).border_b_1().border_color(colors.border))
                    }))
                }))
        });
        let native_diorama_layer = self.chrome.native_diorama.as_ref().map(|slot| {
            div()
                .occlude()
                .absolute()
                .top_0()
                .bottom_0()
                .right_0()
                .left(px(self.chrome.global_rail_width))
                .child(slot.view.clone())
        });
        let native_code_layer = (self.chrome.native_code && self.chrome.code_viewport.has_view()).then(|| {
            let vp = &self.chrome.code_viewport;
            let content = match vp.kind {
                vibevalley_protocol::HostCodeViewportKind::Diff => vp.diff.as_ref().map(|v| div().size_full().child(v.clone())),
                vibevalley_protocol::HostCodeViewportKind::File => vp.file.as_ref().map(|(_, v)| div().size_full().child(v.clone())),
                vibevalley_protocol::HostCodeViewportKind::Empty => None,
            };
            div()
                .id("native-code-viewport")
                .occlude()
                .absolute()
                .top(px(vp.top))
                .bottom_0()
                .right_0()
                .left(px(vp.left))
                .bg(colors.bg)
                .children(content)
        });
        let (workbench_below, workbench_above) = if raise_workbench {
            (None, Some(workbench_layer))
        } else {
            (Some(workbench_layer), None)
        };
        let shell_for_mouse = cx.entity().downgrade();
        // Mounted as the first child so its window-level Capture runs before
        // occluded child layers and its Bubble runs after them.
        let window_mouse_bridge = canvas(
            |_, _, _| {},
            move |_, _, window, _| {
                let down_shell = shell_for_mouse.clone();
                window.on_mouse_event(move |e: &gpui::MouseDownEvent, phase, window, cx| match phase {
                    DispatchPhase::Capture => {
                        crate::host::restore_window_first_responder();
                        let _ = down_shell.update(cx, |s, cx| {
                            if e.button == MouseButton::Left
                                && s.overlays.devtools.inspecting
                                && !s.is_point_in_devtools_chrome(f32::from(e.position.x), f32::from(e.position.y), window)
                            {
                                cx.stop_propagation();
                                s.handle_inspector_click(f32::from(e.position.x), f32::from(e.position.y), window, cx);
                                return;
                            }
                            let in_native_code = s.chrome.native_code
                                && s.chrome.code_viewport.has_view()
                                && f32::from(e.position.x) >= s.chrome.code_viewport.left
                                && f32::from(e.position.y) >= s.chrome.code_viewport.top;
                            if e.button == MouseButton::Left
                                && (s.chrome.modal_overlay
                                    || (!s.chrome.native_workspace && s.chrome.native_diorama.is_none() && !in_native_code)
                                    || f32::from(e.position.x) < s.chrome.global_rail_width)
                            {
                                let wb_focus = s.chrome.workbench.read(cx).focus_handle(cx);
                                if !wb_focus.contains_focused(window, cx) {
                                    window.focus(&wb_focus, cx);
                                    cx.notify();
                                }
                            }
                        });
                    }
                    DispatchPhase::Bubble => {
                        if e.button != MouseButton::Left {
                            return;
                        }
                        let _ = down_shell.update(cx, |s, cx| {
                            let mut dismissed = s.workspace.chat_menu_group.take().is_some();
                            if s.workspace.terminal_hooks_menu_group.take().is_some() {
                                dismissed = true;
                            }
                            if dismissed {
                                cx.notify();
                            }
                            if s.overlays.palette.as_ref().is_none_or(|p| !p.open)
                                && s.overlays.launch.is_none()
                                && !e.modifiers.control
                                && !e.modifiers.platform
                                && crate::panes::is_titlebar_hit(f32::from(e.position.y))
                            {
                                if e.click_count >= 2 {
                                    s.chrome.window_drag_origin = None;
                                    if !window.is_fullscreen() {
                                        window.titlebar_double_click();
                                    }
                                } else {
                                    s.chrome.window_drag_origin = Some((f32::from(e.position.x), f32::from(e.position.y)));
                                }
                            }
                        });
                    }
                });
                let move_shell = shell_for_mouse.clone();
                window.on_mouse_event(move |e: &gpui::MouseMoveEvent, phase, window, cx| {
                    if phase != DispatchPhase::Capture {
                        return;
                    }
                    let _ = move_shell.update(cx, |s, cx| {
                        if s.has_active_chrome_drag() {
                            s.on_mouse_move(e, window, cx);
                            cx.stop_propagation();
                        }
                    });
                });
                let up_shell = shell_for_mouse.clone();
                window.on_mouse_event(move |e: &gpui::MouseUpEvent, phase, _, cx| {
                    if phase != DispatchPhase::Capture || e.button != MouseButton::Left {
                        return;
                    }
                    let _ = up_shell.update(cx, |s, cx| {
                        if s.has_active_chrome_drag() {
                            s.on_mouse_up(cx);
                            cx.stop_propagation();
                        }
                    });
                });
            },
        )
        .absolute()
        .size(px(0.0));
        let root = div()
            .id("shell")
            .size_full()
            .relative()
            .flex()
            .flex_row()
            .bg(colors.bg)
            .text_color(colors.text)
            .key_context("Shell")
            .track_focus(&self.focus)
            .capture_key_down(cx.listener(|s, e: &gpui::KeyDownEvent, _, cx| {
                if s.overlays.devtools.inspecting && e.keystroke.key == "escape" && !e.keystroke.modifiers.modified() {
                    s.set_devtools_inspecting(false, cx);
                    cx.stop_propagation();
                    return;
                }
                if (s.workspace.chat_menu_group.is_some() || s.workspace.terminal_hooks_menu_group.is_some())
                    && e.keystroke.key == "escape"
                    && !e.keystroke.modifiers.modified()
                {
                    s.workspace.chat_menu_group = None;
                    s.workspace.terminal_hooks_menu_group = None;
                    cx.stop_propagation();
                    cx.notify();
                }
            }))
            .on_action(cx.listener(|s, _: &OpenAbout, _, cx| {
                s.navigate_workbench("/settings/about", cx);
            }))
            .on_action(cx.listener(|s, _: &OpenSettings, _, cx| {
                s.navigate_workbench("/settings", cx);
            }))
            .on_action(cx.listener(|_, _: &Hide, _, cx| cx.hide()))
            .on_action(cx.listener(|_, _: &HideOthers, _, cx| cx.hide_other_apps()))
            .on_action(cx.listener(|_, _: &ShowAll, _, cx| cx.unhide_other_apps()))
            .on_action(cx.listener(|_, _: &EditUndo, w, cx| {
                w.dispatch_keystroke(gpui::Keystroke::parse("cmd-z").expect("keystroke"), cx);
            }))
            .on_action(cx.listener(|_, _: &EditRedo, w, cx| {
                w.dispatch_keystroke(gpui::Keystroke::parse("cmd-shift-z").expect("keystroke"), cx);
            }))
            .on_action(cx.listener(|_, _: &EditCut, w, cx| {
                w.dispatch_keystroke(gpui::Keystroke::parse("cmd-x").expect("keystroke"), cx);
            }))
            .on_action(cx.listener(|_, _: &EditCopy, w, cx| {
                w.dispatch_keystroke(gpui::Keystroke::parse("cmd-c").expect("keystroke"), cx);
            }))
            .on_action(cx.listener(|_, _: &EditPaste, w, cx| {
                w.dispatch_keystroke(gpui::Keystroke::parse("cmd-v").expect("keystroke"), cx);
            }))
            .on_action(cx.listener(|_, _: &EditSelectAll, w, cx| {
                w.dispatch_keystroke(gpui::Keystroke::parse("cmd-a").expect("keystroke"), cx);
            }))
            .on_action(cx.listener(|_, _: &ToggleFullScreen, w, _| w.toggle_fullscreen()))
            .on_action(cx.listener(|_, _: &CloseWindow, w, _| w.remove_window()))
            .on_action(cx.listener(|s, _: &ActivateProject1, w, cx| s.activate_index(0, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject2, w, cx| s.activate_index(1, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject3, w, cx| s.activate_index(2, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject4, w, cx| s.activate_index(3, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject5, w, cx| s.activate_index(4, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject6, w, cx| s.activate_index(5, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject7, w, cx| s.activate_index(6, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject8, w, cx| s.activate_index(7, w, cx)))
            .on_action(cx.listener(|s, _: &ActivateProject9, w, cx| s.activate_index(8, w, cx)))
            .on_action(cx.listener(|s, _: &GoToFile, w, cx| s.open_palette(PaletteMode::Files, w, cx)))
            .on_action(cx.listener(|s, _: &CommandPalette, w, cx| s.open_palette(PaletteMode::Commands, w, cx)))
            .on_action(cx.listener(|s, _: &SearchProject, w, cx| s.open_palette(PaletteMode::Search, w, cx)))
            .on_action(cx.listener(|s, _: &NewTerminal, w, cx| s.new_terminal(None, w, cx)))
            .on_action(cx.listener(|s, _: &NewChat, w, cx| s.new_chat(None, w, cx)))
            .on_action(cx.listener(|s, _: &CloseTab, w, cx| s.close_active_tab(w, cx)))
            .on_action(cx.listener(|s, _: &SplitRight, w, cx| s.split(Axis::Horizontal, w, cx)))
            .on_action(cx.listener(|s, _: &SplitDown, w, cx| s.split(Axis::Vertical, w, cx)))
            .on_action(cx.listener(|s, _: &NextTab, w, cx| {
                if let Some(p) = s.workspace.ws.active_mut() {
                    p.layout.tab_cycle(1);
                }
                s.layout_changed(w, cx);
            }))
            .on_action(cx.listener(|s, _: &PrevTab, w, cx| {
                if let Some(p) = s.workspace.ws.active_mut() {
                    p.layout.tab_cycle(-1);
                }
                s.layout_changed(w, cx);
            }))
            .on_action(cx.listener(|s, _: &FocusNextGroup, w, cx| {
                if let Some(p) = s.workspace.ws.active_mut() {
                    p.layout.focus_cycle(1);
                }
                s.layout_changed(w, cx);
            }))
            .on_action(cx.listener(|s, _: &ZoomIn, _, cx| s.adjust_font_size(1.0, cx)))
            .on_action(cx.listener(|s, _: &ZoomOut, _, cx| s.adjust_font_size(-1.0, cx)))
            .on_action(cx.listener(|s, _: &ZoomReset, _, cx| s.reset_font_size(cx)))
            .on_action(cx.listener(|s, _: &ToggleSidebar, _, cx| s.toggle_sidebar(cx)))
            .on_action(cx.listener(|s, _: &ToggleTheme, _, cx| s.toggle_theme(cx)))
            .on_action(cx.listener(|s, _: &ToggleDevtools, w, cx| s.toggle_devtools(w, cx)))
            .on_action(cx.listener(|_, _: &Quit, _, cx| cx.quit()))
            .child(window_mouse_bridge)
            .children(workbench_below)
            .children(native_workspace_layer)
            .children(native_code_layer)
            .children(native_diorama_layer)
            .children(workbench_above)
            .children(palette)
            .children(self.workspace.terminal_notice.as_ref().map(|message| {
                div()
                    .id("terminal-folder-notice")
                    .absolute()
                    .left(px(20.))
                    .right(px(20.))
                    .bottom(px(16.))
                    .flex()
                    .items_center()
                    .gap(px(12.))
                    .px(px(14.))
                    .py(px(10.))
                    .rounded(px(8.))
                    .bg(colors.elevated)
                    .border_1()
                    .border_color(colors.danger)
                    .child(div().flex_1().min_w_0().text_sm().child(message.clone()))
                    .child(
                        div()
                            .id("terminal-notice-dismiss")
                            .cursor_pointer()
                            .text_sm()
                            .text_color(colors.accent)
                            .on_mouse_down(
                                MouseButton::Left,
                                cx.listener(|s, _, _, cx| {
                                    s.workspace.terminal_notice = None;
                                    cx.stop_propagation();
                                    cx.notify();
                                }),
                            )
                            .child(vibevalley_i18n::t("desktop.terminal.dismiss", &[])),
                    )
            }))
            .children(inspector_overlay)
            .children(devtools_overlay)
            .children(devtools_capsule)
            .children(boot_placeholder)
            .children(launch)
            .children(startup_pill)
            .children(startup_diagnostics);
        let duration_us = frame_start.elapsed().as_micros() as u64;
        let ms = duration_us as f64 / 1000.0;
        if ms >= crate::hosted::SEVERE_STALL_MS {
            tracing::warn!(
                target: "perf.long_task",
                frame_ms = ms,
                route = self.chrome.last_route.as_deref().unwrap_or(""),
                "main-thread Shell::render frame stall (>300ms)"
            );
        }
        if self.overlays.devtools.state.enabled || vdp_on {
            self.overlays.devtools.state.record_frame_ms(ms);
            if let Some(handle) = cx.try_global::<crate::hosted::ShellDebugHandle>() {
                if self.overlays.devtools.state.should_record_frame(duration_us) {
                    handle.record_frame(duration_us, "Shell::render");
                } else if vdp_on {
                    handle.set_last_frame_ms(ms);
                }
            }
            if vdp_on && crate::vdp_bus::is_vdp_log_active() {
                let vp = window.viewport_size();
                crate::vdp_bus::emit_page_frame(ms, f32::from(vp.width), f32::from(vp.height));
                if duration_us >= crate::hosted::LONG_TASK_US {
                    let route = self.chrome.last_route.as_deref().unwrap_or("");
                    crate::vdp_bus::emit_log_entry(
                        vibevalley_protocol::VdpLogLevel::Warn,
                        "perf.long_task",
                        format!("Shell::render route={route} frame_ms={ms:.1}"),
                        Some(serde_json::json!({
                            "span": "Shell::render",
                            "route": route,
                            "frameMs": (ms * 100.0).round() / 100.0,
                        })),
                    );
                }
            }
        }
        root
    }
}
