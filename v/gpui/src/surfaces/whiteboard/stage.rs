//! GPUI `Render` implementation and pointer/keyboard/wheel stage bindings for [`WhiteboardView`].

use std::collections::BTreeSet;
use std::path::PathBuf;
use std::rc::Rc;
use std::sync::Arc;
use std::time::Instant;

use gpui::{
    Context, CursorStyle, ExternalPaths, InteractiveElement as _, IntoElement, KeyDownEvent, KeyUpEvent, MouseButton, MouseDownEvent, MouseMoveEvent,
    MouseUpEvent, ParentElement as _, Render, ScrollDelta, ScrollEvent, Styled as _, Window, canvas, div, px,
};
use v_whiteboard::engine::{
    BoardAction, ElementKind, FramePaintInput, Modifiers as WbModifiers, PointerButton as WbPointerButton, PointerInput, ScreenRect, Tool, paint_board_frame,
    split_text_runs,
};

use super::surface::PlacedImage;
use super::{WhiteboardEvent, WhiteboardView};

fn map_gpui_mods(mods: gpui::Modifiers, space: bool) -> WbModifiers {
    WbModifiers {
        shift: mods.shift,
        alt: mods.alt,
        accel: mods.platform || mods.control,
        space,
    }
}

fn map_gpui_btn(btn: Option<MouseButton>) -> WbPointerButton {
    match btn {
        Some(MouseButton::Right) => WbPointerButton::Secondary,
        Some(MouseButton::Middle) => WbPointerButton::Middle,
        _ => WbPointerButton::Primary,
    }
}

impl Render for WhiteboardView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.control_bounds.borrow_mut().clear();
        if self.controller.needs_animation() {
            let now = Instant::now();
            let dt = self.last_anim_tick.map_or(1.0 / 60.0, |prev| now.duration_since(prev).as_secs_f64());
            self.last_anim_tick = Some(now);
            let step = self.controller.step_animations(dt, false);
            if step.camera_moved || step.presence_moved {
                self.bump_frame();
                if step.camera_moved {
                    self.emit_camera_if_changed(cx);
                }
            }
            if step.still_animating {
                window.request_animation_frame();
            } else {
                self.last_anim_tick = None;
            }
        } else {
            self.last_anim_tick = None;
        }

        if !self.focus.is_focused(window) {
            self.space_held = false;
        }
        let colors = cx.global::<crate::kit::ThemeGlobal>().colors.clone();
        let dark = colors.dark;
        if self.last_dark != dark {
            self.last_dark = dark;
            self.bump_frame();
        }
        let vw_vh = self.stage_bounds.get().map_or((1200.0_f32, 800.0_f32), |b| {
            (f32::from(b.size.width).max(120.0), f32::from(b.size.height).max(120.0))
        });
        self.controller.set_viewport_size(f64::from(vw_vh.0), f64::from(vw_vh.1));

        let mut pending_image_uris: Vec<String> = Vec::new();
        let mut placed_images: Vec<PlacedImage> = Vec::new();
        let cam = self.controller.camera;
        for el in &self.controller.doc.elements {
            if let ElementKind::Image { x, y, w, h, uri, .. } = &el.kind {
                let key = uri.trim();
                if key.is_empty() {
                    continue;
                }
                match self.image_cache.get(key) {
                    Some(Some(img)) => {
                        let sx = (*x * cam.zoom + cam.pan_x) as f32;
                        let sy = (*y * cam.zoom + cam.pan_y) as f32;
                        let sw = (*w * cam.zoom) as f32;
                        let sh = (*h * cam.zoom) as f32;
                        placed_images.push(PlacedImage {
                            bounds: ScreenRect::new(sx, sy, sw, sh),
                            image: Arc::clone(img),
                        });
                    }
                    None => pending_image_uris.push(key.to_owned()),
                    Some(None) => {}
                }
            }
        }
        for uri in pending_image_uris {
            self.ensure_image_loaded(&uri, cx);
        }

        let editing_id = self.inline_edit.as_ref().map(|e| &e.id);
        let editing_milestone = self.inline_edit.as_ref().and_then(|e| e.milestone_index);
        let empty_hidden = BTreeSet::new();
        let empty_dismissed = BTreeSet::new();
        let fast_shadows = !matches!(self.controller.mode, v_whiteboard::engine::InteractionMode::Idle)
            || self.controller.needs_animation()
            || self.controller.doc.elements.len() > 80;
        let frame = paint_board_frame(&FramePaintInput {
            controller: &self.controller,
            viewport_size: vw_vh,
            editing_id,
            editing_milestone,
            dark,
            anim_hidden_ids: &empty_hidden,
            dismissed_notes: &empty_dismissed,
            fast_shadows,
        });
        let split = Rc::new(split_text_runs(frame, vw_vh));
        let frame_gen = self.frame_gen;
        let stage_surface = Rc::clone(&self.stage_surface);
        let stage_bounds_cell = Rc::clone(&self.stage_bounds);

        let stage_canvas = canvas(
            move |bounds, _, _| {
                stage_bounds_cell.set(Some(bounds));
            },
            move |bounds, _, window, cx| {
                stage_surface
                    .borrow_mut()
                    .paint_split_frame(&split, &placed_images, frame_gen, bounds, window, cx);
            },
        )
        .size_full();

        let style_bar = self.render_style_bar(&colors, cx);
        let history_bar = self.render_history_bar(&colors, cx);
        let bottom_dock = self.render_bottom_dock(&colors, cx);
        let zoom_cluster = self.render_zoom_minimap_cluster(vw_vh, &colors, cx);
        let context_menu = self.render_context_menu(&colors, cx);
        let inline_editor = self.render_inline_editor(&colors, cx);

        if self.pending_initial_fit
            && let Some(bounds) = self.stage_bounds.get()
            && f32::from(bounds.size.width) > 120.0
            && f32::from(bounds.size.height) > 120.0
        {
            self.pending_initial_fit = false;
            let _ = self.controller.run_action(BoardAction::FitToContent);
            self.emit_camera_if_changed(cx);
            self.bump_frame();
        }
        let stage_cursor = if self.read_only || self.space_held || matches!(self.controller.tool, Tool::Hand) {
            CursorStyle::OpenHand
        } else if matches!(self.controller.tool, Tool::Text) {
            CursorStyle::IBeam
        } else if matches!(self.controller.tool, Tool::Select) {
            CursorStyle::Arrow
        } else {
            CursorStyle::Crosshair
        };
        let stage_wrapper = div()
            .id("wb-metal-stage")
            .relative()
            .flex_1()
            .min_w_0()
            .h_full()
            .overflow_hidden()
            .cursor(stage_cursor)
            .on_drop::<ExternalPaths>(cx.listener(|this, paths: &ExternalPaths, _, cx| {
                if this.read_only || this.note_id.is_empty() {
                    return;
                }
                let dropped: Vec<PathBuf> = paths.paths().to_vec();
                if !dropped.is_empty() {
                    cx.emit(WhiteboardEvent::ImportDroppedFiles {
                        note_id: this.note_id.clone(),
                        paths: dropped,
                    });
                }
            }))
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(|this, e: &MouseDownEvent, window, cx| {
                    if !this.focus.is_focused(window) {
                        this.space_held = false;
                    }
                    window.focus(&this.focus, cx);
                    this.minimap_dragging = false;
                    this.context_menu = None;
                    if this.inline_edit.is_some() {
                        this.commit_inline_edit(cx);
                    }
                    let input = PointerInput {
                        screen_pos: this.stage_local(e.position),
                        clicks: (e.click_count as u32).max(1),
                        button: WbPointerButton::Primary,
                        modifiers: map_gpui_mods(e.modifiers, this.space_held || this.read_only),
                        pressure: 0.6,
                    };
                    let effs = this.controller.handle_pointer_down(input);
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                }),
            )
            .on_mouse_down(
                MouseButton::Middle,
                cx.listener(|this, e: &MouseDownEvent, window, cx| {
                    window.focus(&this.focus, cx);
                    let input = PointerInput {
                        screen_pos: this.stage_local(e.position),
                        clicks: 1,
                        button: WbPointerButton::Middle,
                        modifiers: map_gpui_mods(e.modifiers, false),
                        pressure: 0.5,
                    };
                    let effs = this.controller.handle_pointer_down(input);
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                }),
            )
            .on_mouse_down(
                MouseButton::Right,
                cx.listener(|this, e: &MouseDownEvent, window, cx| {
                    if !this.focus.is_focused(window) {
                        this.space_held = false;
                    }
                    window.focus(&this.focus, cx);
                    let input = PointerInput {
                        screen_pos: this.stage_local(e.position),
                        clicks: 1,
                        button: WbPointerButton::Secondary,
                        modifiers: map_gpui_mods(e.modifiers, false),
                        pressure: 0.5,
                    };
                    let effs = this.controller.handle_pointer_down(input);
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                }),
            )
            .on_mouse_move(cx.listener(|this, e: &MouseMoveEvent, _, cx| {
                let prev_hovered = this.controller.hovered.clone();
                let input = PointerInput {
                    screen_pos: this.stage_local(e.position),
                    clicks: 1,
                    button: map_gpui_btn(e.pressed_button),
                    modifiers: map_gpui_mods(e.modifiers, this.space_held || this.read_only),
                    pressure: 0.55,
                };
                let effs = this.controller.handle_pointer_move(input);
                let hover_changed = this.controller.hovered != prev_hovered;
                if !effs.is_empty() {
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                } else if e.pressed_button.is_some() || hover_changed {
                    if e.pressed_button.is_some() {
                        this.emit_camera_if_changed(cx);
                    }
                    this.bump_frame();
                    cx.notify();
                }
            }))
            .on_mouse_up(
                MouseButton::Left,
                cx.listener(|this, e: &MouseUpEvent, _, cx| {
                    this.minimap_dragging = false;
                    let input = PointerInput {
                        screen_pos: this.stage_local(e.position),
                        clicks: 1,
                        button: WbPointerButton::Primary,
                        modifiers: map_gpui_mods(e.modifiers, this.space_held || this.read_only),
                        pressure: 0.5,
                    };
                    let effs = this.controller.handle_pointer_up(input);
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                }),
            )
            .on_mouse_up(
                MouseButton::Middle,
                cx.listener(|this, e: &MouseUpEvent, _, cx| {
                    let input = PointerInput {
                        screen_pos: this.stage_local(e.position),
                        clicks: 1,
                        button: WbPointerButton::Middle,
                        modifiers: map_gpui_mods(e.modifiers, false),
                        pressure: 0.5,
                    };
                    let effs = this.controller.handle_pointer_up(input);
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                }),
            )
            .on_scroll(cx.listener(|this, e: &ScrollEvent, _, cx| {
                let (dx, dy, precise) = match e.delta {
                    ScrollDelta::Pixels(pt) => (-f64::from(f32::from(pt.x)), -f64::from(f32::from(pt.y)), true),
                    ScrollDelta::Lines(pt) => (-f64::from(pt.x), -f64::from(pt.y), false),
                };
                let effs = this
                    .controller
                    .handle_wheel(this.stage_local(e.position), dx, dy, precise, map_gpui_mods(e.modifiers, this.space_held));
                if !effs.is_empty() {
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                }
            }))
            .child(stage_canvas)
            .children((!self.highlighted_ids.is_empty()).then(|| {
                let cam = self.controller.camera;
                let rings: Vec<_> = self
                    .highlighted_ids
                    .iter()
                    .filter_map(|id| self.controller.lookup.get(id))
                    .map(|rect| {
                        let sx = (rect.x * cam.zoom + cam.pan_x) as f32 - 6.0;
                        let sy = (rect.y * cam.zoom + cam.pan_y) as f32 - 6.0;
                        let sw = (rect.w * cam.zoom) as f32 + 12.0;
                        let sh = (rect.h * cam.zoom) as f32 + 12.0;
                        div()
                            .absolute()
                            .left(px(sx))
                            .top(px(sy))
                            .w(px(sw))
                            .h(px(sh))
                            .rounded(px(12.0))
                            .border(px(3.0))
                            .border_color(colors.accent)
                            .bg(gpui::hsla(0.32, 0.55, 0.45, 0.10))
                            .shadow_md()
                    })
                    .collect();
                let mut overlay = div().absolute().inset_0();
                if self.highlight_dim_others {
                    overlay = overlay.bg(gpui::hsla(0.0, 0.0, 0.0, if dark { 0.24 } else { 0.10 }));
                }
                overlay.children(rings)
            }))
            .children(history_bar)
            .children(style_bar)
            .child(bottom_dock)
            .child(zoom_cluster)
            .children(inline_editor)
            .children(context_menu);

        div()
            .id("wb-metal-root")
            .flex()
            .flex_row()
            .size_full()
            .overflow_hidden()
            .track_focus(&self.focus)
            .on_key_down(cx.listener(|this, e: &KeyDownEvent, _, cx| {
                if this.inline_edit.is_some() {
                    if this.handle_inline_key_down(e, cx) {
                        cx.stop_propagation();
                    }
                    return;
                }
                if e.keystroke.key == "escape" && this.context_menu.is_some() {
                    this.context_menu = None;
                    cx.stop_propagation();
                    cx.notify();
                    return;
                }
                if e.keystroke.modifiers.platform && e.keystroke.key == "0" {
                    this.run_action(BoardAction::ResetZoom, cx);
                    cx.stop_propagation();
                    return;
                }
                if e.keystroke.modifiers.shift && (e.keystroke.key == "1" || e.keystroke.key == "!") {
                    this.run_action(BoardAction::FitToContent, cx);
                    cx.stop_propagation();
                    return;
                }
                if e.keystroke.key == "space" {
                    this.space_held = true;
                }
                if this.read_only {
                    let key = e.keystroke.key.as_str();
                    let accel = e.keystroke.modifiers.platform || e.keystroke.modifiers.control;
                    let allowed = matches!(key, "escape" | "0" | "1" | "2" | "space") || (accel && key == "c");
                    if !allowed {
                        return;
                    }
                }
                let effs = this
                    .controller
                    .handle_key_down(e.keystroke.key.as_str(), map_gpui_mods(e.keystroke.modifiers, this.space_held));
                if !effs.is_empty() {
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                }
            }))
            .on_key_up(cx.listener(|this, e: &KeyUpEvent, _, _| {
                if e.keystroke.key == "space" {
                    this.space_held = false;
                }
            }))
            .child(stage_wrapper)
    }
}
