//! Standalone native GPUI whiteboard host view modeled on [`crate::diorama::DioramaView`].
//!
//! Renders the board stage and minimap synchronously via [`WhiteboardMetalSurface`]
//! (`vibevalley-raster` Metal compute + GPUI `DynamicTexture` + synchronous CoreText) with
//! native GPUI floating HUDs in the same view tree (zero NSH `BlockMouse` conflicts and zero
//! async worker lag between vector shapes and text).

mod chrome;
mod hud;
mod overlays;
pub mod surface;

use std::cell::{Cell, RefCell};
use std::collections::BTreeSet;
use std::rc::Rc;

use gpui::{
    App, Bounds, Context, CursorStyle, EventEmitter, FocusHandle, Focusable, InteractiveElement as _, IntoElement, KeyDownEvent, KeyUpEvent, MouseButton,
    MouseDownEvent, MouseMoveEvent, MouseUpEvent, ParentElement as _, Pixels, Render, ScrollDelta, ScrollEvent, Styled as _, Window, canvas, div, px,
};
use vibevalley_whiteboard::engine::{
    BoardAction, ControllerEffect, ElementId, FramePaintInput, GridStyle, MINIMAP_DEFAULT_HEIGHT, MINIMAP_DEFAULT_WIDTH, MinimapTransform,
    Modifiers as WbModifiers, Point2, PointerButton as WbPointerButton, PointerInput, Tool, WhiteboardController, board_file_entries, decode_board_entries,
    encode_element_json, paint_board_frame, split_text_runs,
};

use surface::WhiteboardMetalSurface;

/// Events emitted by [`WhiteboardView`] to the enclosing [`crate::shell::Shell`].
#[derive(Debug, Clone)]
pub enum WhiteboardEvent {
    PersistBoard { note_id: String, board_json: String },
    ViewportContext(vibevalley_server::gateway::api::VoiceViewportContext),
    StartLiveAssistant { note_id: String },
}

#[derive(Debug, Clone, Copy)]
pub(super) struct ContextMenuState {
    pub(super) x: f32,
    pub(super) y: f32,
    pub(super) has_selection: bool,
}

#[derive(Debug, Clone)]
pub(super) struct InlineEditState {
    pub(super) id: ElementId,
    pub(super) milestone_index: Option<usize>,
    pub(super) title: String,
    pub(super) body: String,
    pub(super) editing_body: bool,
}

/// Native GPUI whiteboard pane backed by `vibevalley-raster` Metal compute + synchronous GPUI text.
pub struct WhiteboardView {
    note_id: String,
    title: String,
    last_seq: i64,
    last_board_json: String,
    pub(super) read_only: bool,
    pub(super) controller: WhiteboardController,
    focus: FocusHandle,
    stage_surface: Rc<RefCell<WhiteboardMetalSurface>>,
    pub(super) minimap_surface: Rc<RefCell<WhiteboardMetalSurface>>,
    stage_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    pub(super) minimap_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    pub(super) frame_gen: u64,
    last_dark: bool,
    pub(super) minimap_open: bool,
    pub(super) minimap_dragging: bool,
    pub(super) template_picker_open: bool,
    pub(super) export_menu_open: bool,
    pub(super) inspector_open: bool,
    pub(super) context_menu: Option<ContextMenuState>,
    pub(super) inline_edit: Option<InlineEditState>,
    space_held: bool,
    pending_initial_fit: bool,
    highlighted_ids: Vec<ElementId>,
}

impl EventEmitter<WhiteboardEvent> for WhiteboardView {}

impl Focusable for WhiteboardView {
    fn focus_handle(&self, _: &App) -> FocusHandle {
        self.focus.clone()
    }
}

impl WhiteboardView {
    pub fn new(note_id: String, title: &str, board_json: &str, seq: i64, read_only: bool, cx: &mut Context<Self>) -> Self {
        let entries = board_file_entries(board_json, title, seq);
        let doc = decode_board_entries(&entries, seq);
        let mut controller = WhiteboardController::new(doc);
        let _ = controller.run_action(BoardAction::FitToContent);
        Self {
            note_id,
            title: title.to_owned(),
            last_seq: seq,
            last_board_json: board_json.to_owned(),
            read_only,
            controller,
            focus: cx.focus_handle(),
            stage_surface: Rc::new(RefCell::new(WhiteboardMetalSurface::new())),
            minimap_surface: Rc::new(RefCell::new(WhiteboardMetalSurface::new())),
            stage_bounds: Rc::new(Cell::new(None)),
            minimap_bounds: Rc::new(Cell::new(None)),
            frame_gen: 1,
            last_dark: false,
            minimap_open: true,
            minimap_dragging: false,
            template_picker_open: false,
            export_menu_open: false,
            inspector_open: false,
            context_menu: None,
            inline_edit: None,
            space_held: false,
            pending_initial_fit: true,
            highlighted_ids: Vec::new(),
        }
    }

    pub fn sync_board(&mut self, note_id: &str, title: &str, board_json: &str, seq: i64, read_only: bool, cx: &mut Context<Self>) {
        self.read_only = read_only;
        self.title = title.to_owned();
        let same_note = self.note_id == note_id;
        if same_note && seq <= self.last_seq && board_json == self.last_board_json {
            return;
        }
        let entries = board_file_entries(board_json, title, seq);
        let doc = decode_board_entries(&entries, seq);
        if same_note {
            let _ = self.controller.apply_remote_snapshot(doc);
        } else {
            self.note_id = note_id.to_owned();
            self.controller = WhiteboardController::new(doc);
            let _ = self.controller.run_action(BoardAction::FitToContent);
            self.inline_edit = None;
            self.context_menu = None;
            self.highlighted_ids.clear();
            self.minimap_dragging = false;
            self.template_picker_open = false;
            self.export_menu_open = false;
            self.space_held = false;
            self.pending_initial_fit = true;
        }
        self.last_seq = seq;
        self.last_board_json = board_json.to_owned();
        self.bump_frame();
        cx.notify();
    }

    pub fn mark_persisted_seq(&mut self, note_id: &str, seq: i64) {
        if self.note_id == note_id && seq > self.last_seq {
            self.last_seq = seq;
        }
    }

    /// Applies a real-time voice visual-guidance command (`whiteboard_focus` / `whiteboard_highlight`).
    pub fn apply_voice_command(&mut self, cmd: vibevalley_server::gateway::api::WhiteboardVoiceCommand, cx: &mut Context<Self>) {
        match cmd {
            vibevalley_server::gateway::api::WhiteboardVoiceCommand::Focus {
                note_id,
                element_ids,
                fit_all,
                zoom,
            } => {
                if !note_id.is_empty() && note_id != self.note_id {
                    return;
                }
                if fit_all || element_ids.is_empty() {
                    let _ = self.controller.run_action(BoardAction::FitToContent);
                    self.bump_frame();
                    cx.notify();
                    return;
                }
                let mut min_x = f64::INFINITY;
                let mut min_y = f64::INFINITY;
                let mut max_x = f64::NEG_INFINITY;
                let mut max_y = f64::NEG_INFINITY;
                for raw_id in &element_ids {
                    if let Some(rect) = self.controller.lookup.get(&ElementId(raw_id.clone())) {
                        min_x = min_x.min(rect.x);
                        min_y = min_y.min(rect.y);
                        max_x = max_x.max(rect.x + rect.w);
                        max_y = max_y.max(rect.y + rect.h);
                    }
                }
                if !min_x.is_finite() || !min_y.is_finite() {
                    return;
                }
                let (vp_w, vp_h) = self
                    .stage_bounds
                    .get()
                    .map(|b| (f64::from(f32::from(b.size.width)).max(320.0), f64::from(f32::from(b.size.height)).max(240.0)))
                    .unwrap_or((1100.0, 720.0));
                let bw = (max_x - min_x).max(120.0);
                let bh = (max_y - min_y).max(80.0);
                let fit_zoom = ((vp_w - 180.0).max(160.0) / bw).min((vp_h - 180.0).max(120.0) / bh);
                let target_zoom = zoom.unwrap_or(fit_zoom).clamp(0.45, 1.5);
                let center_x = (min_x + max_x) * 0.5;
                let center_y = (min_y + max_y) * 0.5;
                self.controller.camera.zoom = target_zoom;
                self.controller.camera.pan_x = vp_w * 0.5 - center_x * target_zoom;
                self.controller.camera.pan_y = vp_h * 0.5 - center_y * target_zoom;
                self.bump_frame();
                cx.notify();
            }
            vibevalley_server::gateway::api::WhiteboardVoiceCommand::Highlight {
                note_id,
                element_ids,
                dim_others: _,
                clear,
            } => {
                if !note_id.is_empty() && note_id != self.note_id {
                    return;
                }
                if clear || element_ids.is_empty() {
                    self.highlighted_ids.clear();
                } else {
                    self.highlighted_ids = element_ids.into_iter().map(ElementId).collect();
                }
                cx.notify();
            }
        }
    }

    pub fn voice_viewport_context(&self) -> vibevalley_server::gateway::api::VoiceViewportContext {
        let selected_ids: Vec<String> = self.controller.selection.iter().map(|id| id.0.clone()).collect();
        let selected_labels: Vec<String> = self
            .controller
            .selection
            .iter()
            .filter_map(|id| self.controller.doc.elements.iter().find(|el| &el.id == id))
            .filter_map(|el| {
                let raw = match &el.kind {
                    vibevalley_whiteboard::engine::ElementKind::Text { label, .. } => label.as_str(),
                    vibevalley_whiteboard::engine::ElementKind::Shape { title, body, .. } => {
                        if title.trim().is_empty() {
                            body.as_str()
                        } else {
                            title.as_str()
                        }
                    }
                    vibevalley_whiteboard::engine::ElementKind::Container { title, .. } => title.as_str(),
                    vibevalley_whiteboard::engine::ElementKind::Arrow { label, .. } => label.as_deref().unwrap_or(""),
                    _ => "",
                };
                let text = raw.trim();
                if text.is_empty() {
                    None
                } else {
                    Some(text.lines().next().unwrap_or(text).chars().take(60).collect())
                }
            })
            .collect();
        let cam = self.controller.camera;
        let zoom = cam.zoom.max(0.05);
        let (w, h) = self
            .stage_bounds
            .get()
            .map(|b| (f32::from(b.size.width) as f64 / zoom, f32::from(b.size.height) as f64 / zoom))
            .unwrap_or((1200.0, 800.0));
        vibevalley_server::gateway::api::VoiceViewportContext {
            note_id: self.note_id.clone(),
            title: self.title.clone(),
            selected_ids,
            selected_labels,
            viewport_x: Some(-cam.pan_x / zoom),
            viewport_y: Some(-cam.pan_y / zoom),
            viewport_w: Some(w),
            viewport_h: Some(h),
            zoom: Some(cam.zoom),
            active_agents: Vec::new(),
        }
    }

    pub(super) fn bump_frame(&mut self) {
        self.frame_gen = self.frame_gen.wrapping_add(1).max(1);
    }

    fn handle_effects(&mut self, effs: Vec<ControllerEffect>, cx: &mut Context<Self>) {
        let mut flushed = false;
        for eff in effs {
            match eff {
                ControllerEffect::FlushBatch(w) if !w.is_empty() => flushed = true,
                ControllerEffect::OpenInlineEditor(target) if !self.read_only => {
                    self.context_menu = None;
                    self.template_picker_open = false;
                    self.export_menu_open = false;
                    self.inline_edit = Some(InlineEditState {
                        id: target.id,
                        milestone_index: target.milestone_index,
                        title: target.title,
                        body: target.body,
                        editing_body: false,
                    });
                }
                ControllerEffect::OpenContextMenu { screen_pos, .. } => {
                    self.template_picker_open = false;
                    self.export_menu_open = false;
                    self.context_menu = Some(ContextMenuState {
                        x: (screen_pos.x as f32).max(12.0),
                        y: (screen_pos.y as f32).max(12.0),
                        has_selection: !self.controller.selection.is_empty(),
                    });
                }
                _ => {}
            }
        }
        if flushed
            && !self.read_only
            && !self.note_id.is_empty()
            && let Ok(board_json) = encode_board_file_json(&self.controller)
        {
            self.last_board_json = board_json.clone();
            cx.emit(WhiteboardEvent::PersistBoard {
                note_id: self.note_id.clone(),
                board_json,
            });
        }
        if !self.note_id.is_empty() {
            cx.emit(WhiteboardEvent::ViewportContext(self.voice_viewport_context()));
        }
    }

    pub(super) fn commit_inline_edit(&mut self, cx: &mut Context<Self>) {
        let Some(edit) = self.inline_edit.take() else {
            return;
        };
        let effs = self.controller.commit_inline_edit(&edit.id, edit.title, edit.body, edit.milestone_index);
        self.handle_effects(effs, cx);
        self.bump_frame();
        cx.notify();
    }

    fn stage_local(&self, pos: gpui::Point<Pixels>) -> Point2 {
        if let Some(b) = self.stage_bounds.get() {
            Point2::new(f64::from(f32::from(pos.x - b.origin.x)), f64::from(f32::from(pos.y - b.origin.y)))
        } else {
            Point2::new(f64::from(f32::from(pos.x)), f64::from(f32::from(pos.y)))
        }
    }

    pub(super) fn minimap_local(&self, pos: gpui::Point<Pixels>) -> Point2 {
        if let Some(b) = self.minimap_bounds.get() {
            Point2::new(f64::from(f32::from(pos.x - b.origin.x)), f64::from(f32::from(pos.y - b.origin.y)))
        } else {
            Point2::new(0.0, 0.0)
        }
    }

    pub(super) fn pan_from_minimap(&mut self, minimap_pos: Point2, cx: &mut Context<Self>) {
        let vw_vh = self.stage_bounds.get().map_or((1200.0_f64, 800.0_f64), |b| {
            (f64::from(f32::from(b.size.width).max(1.0)), f64::from(f32::from(b.size.height).max(1.0)))
        });
        let world_view = self.controller.camera.visible_world_rect(vw_vh.0, vw_vh.1);
        let xf = MinimapTransform::compute(
            self.controller.doc.content_bounds(),
            world_view,
            (MINIMAP_DEFAULT_WIDTH, MINIMAP_DEFAULT_HEIGHT),
        );
        let target = xf.pan_camera_to_minimap_point(minimap_pos, self.controller.camera, vw_vh);
        let _ = self.controller.pan_camera_to(target, false);
        self.bump_frame();
        cx.notify();
    }

    pub(super) fn run_action(&mut self, action: BoardAction, cx: &mut Context<Self>) {
        let effs = self.controller.run_action(action);
        self.handle_effects(effs, cx);
        self.bump_frame();
        cx.notify();
    }
}

fn encode_board_file_json(ctrl: &WhiteboardController) -> Result<String, serde_json::Error> {
    let mut elements = serde_json::Map::new();
    for el in &ctrl.doc.elements {
        if let Ok(val) = serde_json::from_str::<serde_json::Value>(&encode_element_json(el)) {
            elements.insert(el.id.as_str().to_owned(), val);
        }
    }
    let grid = match ctrl.doc.meta.grid {
        GridStyle::Architectural => "architectural",
        GridStyle::Dots => "dots",
        GridStyle::None => "none",
    };
    let payload = serde_json::json!({
        "version": 1,
        "grid": grid,
        "viewport": {
            "x": ctrl.camera.pan_x,
            "y": ctrl.camera.pan_y,
            "zoom": ctrl.camera.zoom,
        },
        "elements": elements,
    });
    serde_json::to_string_pretty(&payload)
}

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
    fn render(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let colors = cx.global::<crate::theme::Ui>().colors.clone();
        let dark = colors.dark;
        if self.last_dark != dark {
            self.last_dark = dark;
            self.bump_frame();
        }
        let vw_vh = self.stage_bounds.get().map_or((1200.0_f32, 800.0_f32), |b| {
            (f32::from(b.size.width).max(120.0), f32::from(b.size.height).max(120.0))
        });
        self.controller.set_viewport_size(f64::from(vw_vh.0), f64::from(vw_vh.1));

        let editing_id = self.inline_edit.as_ref().map(|e| &e.id);
        let editing_milestone = self.inline_edit.as_ref().and_then(|e| e.milestone_index);
        let empty_hidden = BTreeSet::new();
        let empty_dismissed = BTreeSet::new();
        let frame = paint_board_frame(&FramePaintInput {
            controller: &self.controller,
            viewport_size: vw_vh,
            editing_id,
            editing_milestone,
            dark,
            anim_hidden_ids: &empty_hidden,
            dismissed_notes: &empty_dismissed,
            fast_shadows: false,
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
                stage_surface.borrow_mut().paint_split_frame(&split, frame_gen, bounds, window, cx);
            },
        )
        .size_full();

        let top_right_hud = self.render_top_right_hud(&colors, cx);
        let style_bar = self.render_style_bar(&colors, cx);
        let bottom_dock = self.render_bottom_dock(&colors, cx);
        let zoom_cluster = self.render_zoom_minimap_cluster(vw_vh, &colors, cx);
        let template_popover = self.render_template_popover(&colors, cx);
        let export_popover = self.render_export_popover(&colors, cx);
        let context_menu = self.render_context_menu(&colors, cx);
        let inline_editor = self.render_inline_editor(&colors, cx);
        let inspector_drawer = self.render_inspector_drawer(&colors, cx);

        if self.pending_initial_fit
            && let Some(bounds) = self.stage_bounds.get()
            && f32::from(bounds.size.width) > 120.0
            && f32::from(bounds.size.height) > 120.0
        {
            self.pending_initial_fit = false;
            let _ = self.controller.run_action(BoardAction::FitToContent);
            self.bump_frame();
        }
        let stage_cursor = if self.space_held || matches!(self.controller.tool, Tool::Hand) {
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
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(|this, e: &MouseDownEvent, window, cx| {
                    if !this.focus.is_focused(window) {
                        this.space_held = false;
                    }
                    window.focus(&this.focus, cx);
                    this.minimap_dragging = false;
                    this.context_menu = None;
                    this.template_picker_open = false;
                    this.export_menu_open = false;
                    if this.inline_edit.is_some() {
                        this.commit_inline_edit(cx);
                    }
                    let input = PointerInput {
                        screen_pos: this.stage_local(e.position),
                        clicks: (e.click_count as u32).max(1),
                        button: WbPointerButton::Primary,
                        modifiers: map_gpui_mods(e.modifiers, this.space_held),
                        pressure: 0.6,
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
                let input = PointerInput {
                    screen_pos: this.stage_local(e.position),
                    clicks: 1,
                    button: map_gpui_btn(e.pressed_button),
                    modifiers: map_gpui_mods(e.modifiers, this.space_held),
                    pressure: 0.55,
                };
                let effs = this.controller.handle_pointer_move(input);
                if !effs.is_empty() {
                    this.handle_effects(effs, cx);
                    this.bump_frame();
                    cx.notify();
                } else if e.pressed_button.is_some() {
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
                        modifiers: map_gpui_mods(e.modifiers, this.space_held),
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
                div().absolute().inset_0().children(rings)
            }))
            .child(top_right_hud)
            .children(template_popover)
            .children(export_popover)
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
                if let Some(ed) = &mut this.inline_edit {
                    match e.keystroke.key.as_str() {
                        "escape" => {
                            this.inline_edit = None;
                            this.bump_frame();
                            cx.notify();
                        }
                        "enter" => {
                            this.commit_inline_edit(cx);
                        }
                        "tab" => {
                            ed.editing_body = !ed.editing_body;
                            cx.notify();
                        }
                        "backspace" => {
                            let target = if ed.editing_body { &mut ed.body } else { &mut ed.title };
                            target.pop();
                            cx.notify();
                        }
                        _ => {
                            if let Some(ch) = e.keystroke.key_char.as_deref()
                                && !e.keystroke.modifiers.platform
                                && !e.keystroke.modifiers.control
                            {
                                let target = if ed.editing_body { &mut ed.body } else { &mut ed.title };
                                target.push_str(ch);
                                cx.notify();
                            }
                        }
                    }
                    return;
                }
                if e.keystroke.key == "escape" && (this.context_menu.is_some() || this.template_picker_open || this.export_menu_open) {
                    this.context_menu = None;
                    this.template_picker_open = false;
                    this.export_menu_open = false;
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
            .children(inspector_drawer)
    }
}
