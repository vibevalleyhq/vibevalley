//! Standalone native GPUI whiteboard host view.
//!
//! Renders the board stage and minimap synchronously via [`WhiteboardMetalSurface`]
//! (`v-gfx` Metal compute + GPUI `DynamicTexture` + synchronous CoreText) with
//! native GPUI floating HUDs in the same view tree (zero NSH `BlockMouse` conflicts and zero
//! async worker lag between vector shapes and text).

mod chrome;
mod hud;
mod inline_edit;
mod overlays;
mod stage;
pub mod surface;
mod vdp_bridge;

use std::cell::{Cell, RefCell};
use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::future::Future;
use std::path::PathBuf;
use std::pin::Pin;
use std::rc::Rc;
use std::sync::Arc;
use std::time::Instant;

use gpui::{App, Bounds, Context, EventEmitter, FocusHandle, Focusable, Pixels, RenderImage};
use serde::{Deserialize, Serialize};
use smallvec::SmallVec;
use v_whiteboard::engine::{
    BoardAction, BoardViewport, ControllerEffect, ElementId, MINIMAP_DEFAULT_HEIGHT, MINIMAP_DEFAULT_WIDTH, MinimapTransform, Point2, WhiteboardController,
    WhiteboardEntryOp, WhiteboardWriteInput, decode_board_json, encode_board_json, encode_element_json,
};

use inline_edit::InlineEditState;
use surface::WhiteboardMetalSurface;
use vdp_bridge::ControlBoundsMap;

/// Asynchronous asset byte loader injected by the host application for resolving board-relative
/// image URIs (e.g. `asset/...`). Local `file://` and absolute paths are read directly.
pub trait WhiteboardAssetLoader: Send + Sync {
    fn load_asset(&self, note_id: String, rel_path: String) -> Pin<Box<dyn Future<Output = Option<Vec<u8>>> + Send>>;
}

/// Domain-agnostic whiteboard patch op emitted on incremental board mutations.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum WhiteboardPatchOpKind {
    UpsertElement,
    DeleteElement,
    SetMeta,
}

/// Incremental whiteboard patch entry emitted in [`WhiteboardEvent::PatchBoard`].
#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct WhiteboardPatchEntry {
    pub op: WhiteboardPatchOpKind,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub element_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub value_json: Option<String>,
}

/// Snapshot of the active whiteboard viewport & selection for external guidance hosts.
#[derive(Debug, Clone, Default)]
pub struct WhiteboardViewportSnapshot {
    pub note_id: String,
    pub title: String,
    pub selected_ids: Vec<String>,
    pub selected_labels: Vec<String>,
    pub viewport_x: Option<f64>,
    pub viewport_y: Option<f64>,
    pub viewport_w: Option<f64>,
    pub viewport_h: Option<f64>,
    pub zoom: Option<f64>,
}

/// External visual-guidance command applied to [`WhiteboardView`].
#[derive(Debug, Clone)]
pub enum WhiteboardGuidanceCommand {
    Focus {
        note_id: String,
        element_ids: Vec<String>,
        fit_all: bool,
        zoom: Option<f64>,
    },
    Highlight {
        note_id: String,
        element_ids: Vec<String>,
        dim_others: bool,
        clear: bool,
    },
}

/// Events emitted by [`WhiteboardView`] to the enclosing host adapter.
#[derive(Debug, Clone)]
pub enum WhiteboardEvent {
    PersistBoard { note_id: String, board_json: String },
    PatchBoard { note_id: String, ops: Vec<WhiteboardPatchEntry> },
    ViewportContext(WhiteboardViewportSnapshot),
    ViewportChanged { pan_x: f64, pan_y: f64, zoom: f64 },
    SelectionChanged { selected_ids: Vec<String> },
    OpenChatWithSelection { note_id: String, selected_ids: Vec<String> },
    ImportDroppedFiles { note_id: String, paths: Vec<PathBuf> },
    StartLiveAssistant { note_id: String },
}

#[derive(Debug, Clone, Copy)]
pub(super) struct ContextMenuState {
    pub(super) x: f32,
    pub(super) y: f32,
    pub(super) has_selection: bool,
}

/// Native GPUI whiteboard pane backed by `v-gfx` Metal compute + synchronous GPUI text.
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
    pub(super) stage_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    pub(super) minimap_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    pub(super) control_bounds: ControlBoundsMap,
    pub(super) frame_gen: u64,
    last_dark: bool,
    pub(super) minimap_open: bool,
    pub(super) minimap_dragging: bool,
    pub(super) context_menu: Option<ContextMenuState>,
    inline_edit: Option<InlineEditState>,
    space_held: bool,
    pending_initial_fit: bool,
    highlighted_ids: Vec<ElementId>,
    last_anim_tick: Option<Instant>,
    last_emitted_cam: Option<(f64, f64, f64)>,
    image_cache: HashMap<String, Option<Arc<RenderImage>>>,
    asset_loader: Option<Arc<dyn WhiteboardAssetLoader>>,
    pub(super) live_phase: String,
    pub(super) live_muted: bool,
}

impl EventEmitter<WhiteboardEvent> for WhiteboardView {}

impl Focusable for WhiteboardView {
    fn focus_handle(&self, _: &App) -> FocusHandle {
        self.focus.clone()
    }
}

impl WhiteboardView {
    pub fn new(
        note_id: String,
        title: &str,
        board_json: &str,
        seq: i64,
        read_only: bool,
        asset_loader: Option<Arc<dyn WhiteboardAssetLoader>>,
        cx: &mut Context<Self>,
    ) -> Self {
        let doc = decode_board_json(board_json, title, seq);
        let mut controller = WhiteboardController::new(doc);
        controller.smooth_animations = true;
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
            control_bounds: Rc::new(RefCell::new(BTreeMap::new())),
            frame_gen: 1,
            last_dark: false,
            minimap_open: true,
            minimap_dragging: false,
            context_menu: None,
            inline_edit: None,
            space_held: false,
            pending_initial_fit: true,
            highlighted_ids: Vec::new(),
            last_anim_tick: None,
            last_emitted_cam: None,
            image_cache: HashMap::new(),
            asset_loader,
            live_phase: "idle".to_owned(),
            live_muted: false,
        }
    }

    pub fn set_live_status(&mut self, phase: &str, muted: bool, cx: &mut Context<Self>) {
        if self.live_phase != phase || self.live_muted != muted {
            self.live_phase.clear();
            self.live_phase.push_str(phase);
            self.live_muted = muted;
            cx.notify();
        }
    }

    pub fn is_read_only(&self) -> bool {
        self.read_only
    }

    pub fn set_read_only(&mut self, read_only: bool, cx: &mut Context<Self>) {
        if self.read_only != read_only {
            self.read_only = read_only;
            if read_only {
                self.inline_edit = None;
                self.context_menu = None;
            }
            cx.notify();
        }
    }

    pub fn sync_board(&mut self, note_id: &str, title: &str, board_json: &str, seq: i64, read_only: bool, cx: &mut Context<Self>) {
        let read_only_changed = self.read_only != read_only;
        self.read_only = read_only;
        self.title = title.to_owned();
        if read_only {
            self.inline_edit = None;
            self.context_menu = None;
        }
        let same_note = self.note_id == note_id;
        if same_note && seq <= self.last_seq && board_json == self.last_board_json && !read_only_changed {
            return;
        }
        let doc = decode_board_json(board_json, title, seq);
        if same_note {
            let _ = self.controller.apply_remote_snapshot(doc);
        } else {
            self.note_id = note_id.to_owned();
            self.controller = WhiteboardController::new(doc);
            self.controller.smooth_animations = true;
            let _ = self.controller.run_action(BoardAction::FitToContent);
            self.inline_edit = None;
            self.context_menu = None;
            self.highlighted_ids.clear();
            self.minimap_dragging = false;
            self.space_held = false;
            self.pending_initial_fit = true;
            self.last_anim_tick = None;
            self.last_emitted_cam = None;
            self.image_cache.clear();
        }
        self.last_seq = seq;
        self.last_board_json = board_json.to_owned();
        self.emit_camera_if_changed(cx);
        self.bump_frame();
        cx.notify();
    }

    pub fn mark_persisted_seq(&mut self, note_id: &str, seq: i64) {
        if self.note_id == note_id && seq > self.last_seq {
            self.last_seq = seq;
        }
    }

    /// Applies a real-time visual-guidance command (`focus` / `highlight`).
    pub fn apply_guidance_command(&mut self, cmd: WhiteboardGuidanceCommand, cx: &mut Context<Self>) {
        match cmd {
            WhiteboardGuidanceCommand::Focus {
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
            WhiteboardGuidanceCommand::Highlight {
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

    pub fn viewport_snapshot(&self) -> WhiteboardViewportSnapshot {
        let selected_ids: Vec<String> = self.controller.selection.iter().map(|id| id.0.clone()).collect();
        let selected_labels: Vec<String> = self
            .controller
            .selection
            .iter()
            .filter_map(|id| self.controller.doc.elements.iter().find(|el| &el.id == id))
            .filter_map(|el| {
                let raw = match &el.kind {
                    v_whiteboard::engine::ElementKind::Text { label, .. } => label.as_str(),
                    v_whiteboard::engine::ElementKind::Shape { title, body, .. } => {
                        if title.trim().is_empty() {
                            body.as_str()
                        } else {
                            title.as_str()
                        }
                    }
                    v_whiteboard::engine::ElementKind::Container { title, .. } => title.as_str(),
                    v_whiteboard::engine::ElementKind::Arrow { label, .. } => label.as_deref().unwrap_or(""),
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
        WhiteboardViewportSnapshot {
            note_id: self.note_id.clone(),
            title: self.title.clone(),
            selected_ids,
            selected_labels,
            viewport_x: Some(-cam.pan_x / zoom),
            viewport_y: Some(-cam.pan_y / zoom),
            viewport_w: Some(w),
            viewport_h: Some(h),
            zoom: Some(cam.zoom),
        }
    }

    pub(super) fn bump_frame(&mut self) {
        self.frame_gen = self.frame_gen.wrapping_add(1).max(1);
    }

    pub(super) fn emit_camera_if_changed(&mut self, cx: &mut Context<Self>) {
        let cam = self.controller.camera;
        let next = (cam.pan_x, cam.pan_y, cam.zoom);
        let changed = self
            .last_emitted_cam
            .is_none_or(|(px, py, z)| (px - next.0).abs() > 0.25 || (py - next.1).abs() > 0.25 || (z - next.2).abs() > 0.001);
        if changed {
            self.last_emitted_cam = Some(next);
            cx.emit(WhiteboardEvent::ViewportChanged {
                pan_x: next.0,
                pan_y: next.1,
                zoom: next.2,
            });
        }
    }

    pub(super) fn ensure_image_loaded(&mut self, uri: &str, cx: &mut Context<Self>) {
        let trimmed = uri.trim();
        if trimmed.is_empty() || self.image_cache.contains_key(trimmed) {
            return;
        }
        self.image_cache.insert(trimmed.to_owned(), None);
        let uri_owned = trimmed.to_owned();
        let note_id = self.note_id.clone();

        if let Some(local_path) = uri_owned
            .strip_prefix("file://")
            .map(PathBuf::from)
            .or_else(|| (uri_owned.starts_with('/')).then(|| PathBuf::from(&uri_owned)))
        {
            cx.spawn(async move |this, cx| {
                let decoded = cx
                    .background_executor()
                    .spawn(async move { std::fs::read(&local_path).ok().and_then(|bytes| decode_render_image_bytes(&bytes)) })
                    .await;
                if let Some(img) = decoded {
                    let _ = this.update(cx, |v, cx| {
                        v.image_cache.insert(uri_owned, Some(img));
                        v.bump_frame();
                        cx.notify();
                    });
                }
            })
            .detach();
            return;
        }

        if note_id.is_empty() {
            return;
        }
        let Some(loader) = self.asset_loader.clone() else { return };
        let rel_path = uri_owned.trim_start_matches("./").to_owned();
        cx.spawn(async move |this, cx| {
            let decoded = cx
                .background_executor()
                .spawn(async move {
                    let bytes = loader.load_asset(note_id, rel_path).await?;
                    decode_render_image_bytes(&bytes)
                })
                .await;
            if let Some(img) = decoded {
                let _ = this.update(cx, |v, cx| {
                    v.image_cache.insert(uri_owned, Some(img));
                    v.bump_frame();
                    cx.notify();
                });
            }
        })
        .detach();
    }

    pub(super) fn handle_effects(&mut self, effs: Vec<ControllerEffect>, cx: &mut Context<Self>) {
        let mut flushed_writes: Vec<WhiteboardWriteInput> = Vec::new();
        for eff in effs {
            match eff {
                ControllerEffect::FlushBatch(w) if !w.is_empty() => flushed_writes.extend(w),
                ControllerEffect::OpenInlineEditor(target) if !self.read_only => {
                    self.context_menu = None;
                    self.open_inline_edit(target);
                }
                ControllerEffect::OpenContextMenu { screen_pos, target_id, .. } => {
                    self.context_menu = Some(ContextMenuState {
                        x: (screen_pos.x as f32).max(12.0),
                        y: (screen_pos.y as f32).max(12.0),
                        has_selection: target_id.is_some() && !self.controller.selection.is_empty(),
                    });
                }
                ControllerEffect::OpenChatWithSelection(ids) if !self.note_id.is_empty() => {
                    cx.emit(WhiteboardEvent::OpenChatWithSelection {
                        note_id: self.note_id.clone(),
                        selected_ids: ids.into_iter().map(|id| id.0).collect(),
                    });
                }
                ControllerEffect::OpenChatWithSelection(_) => {}
                ControllerEffect::SelectionChanged(ids) => {
                    cx.emit(WhiteboardEvent::SelectionChanged {
                        selected_ids: ids.into_iter().map(|id| id.0).collect(),
                    });
                }
                _ => {}
            }
        }
        if !flushed_writes.is_empty() && !self.read_only && !self.note_id.is_empty() {
            let patch_ops = build_canvas_patch_ops(&self.controller, &flushed_writes);
            if let Ok(board_json) = encode_board_file_json(&self.controller) {
                self.last_board_json = board_json;
            }
            if !patch_ops.is_empty() {
                cx.emit(WhiteboardEvent::PatchBoard {
                    note_id: self.note_id.clone(),
                    ops: patch_ops,
                });
            } else if let Ok(board_json) = encode_board_file_json(&self.controller) {
                cx.emit(WhiteboardEvent::PersistBoard {
                    note_id: self.note_id.clone(),
                    board_json,
                });
            }
        }
        self.emit_camera_if_changed(cx);
        if !self.note_id.is_empty() {
            cx.emit(WhiteboardEvent::ViewportContext(self.viewport_snapshot()));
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

    /// Commits any open inline editor and closes any open context menu before a HUD button runs.
    pub(super) fn prepare_hud_action(&mut self, cx: &mut Context<Self>) {
        self.context_menu = None;
        if self.inline_edit.is_some() {
            self.commit_inline_edit(cx);
        }
    }

    /// Inserts UTF-8 text into the active inline editor (used by VDP `Input.typeText` so native
    /// macOS IME composition stays untouched).
    pub fn insert_ime_text(&mut self, text: &str, cx: &mut Context<Self>) -> bool {
        let Some(ed) = &mut self.inline_edit else {
            return false;
        };
        ed.insert_text(text);
        cx.notify();
        true
    }

    pub(super) fn stage_local(&self, pos: gpui::Point<Pixels>) -> Point2 {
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
        if self.read_only && !is_read_only_safe_action(&action) {
            return;
        }
        let effs = self.controller.run_action(action);
        self.handle_effects(effs, cx);
        self.bump_frame();
        cx.notify();
    }
}

fn is_read_only_safe_action(action: &BoardAction) -> bool {
    matches!(
        action,
        BoardAction::CopySelection
            | BoardAction::SelectAll
            | BoardAction::FitToContent
            | BoardAction::ZoomToSelection
            | BoardAction::ResetZoom
            | BoardAction::ZoomBy(_)
            | BoardAction::FollowActor(_)
            | BoardAction::AskOrchestrator
            | BoardAction::Export(_)
    )
}

fn decode_render_image_bytes(bytes: &[u8]) -> Option<Arc<RenderImage>> {
    let mut rgba = image::load_from_memory(bytes).ok()?.into_rgba8();
    for px in rgba.pixels_mut() {
        px.0.swap(0, 2);
    }
    Some(Arc::new(RenderImage::new(SmallVec::from_elem(image::Frame::new(rgba), 1))))
}

fn build_canvas_patch_ops(ctrl: &WhiteboardController, writes: &[WhiteboardWriteInput]) -> Vec<WhiteboardPatchEntry> {
    let mut ops = Vec::with_capacity(writes.len());
    let mut seen_elements: BTreeSet<String> = BTreeSet::new();
    for w in writes {
        if let Some(el_id) = w.path.strip_prefix("elements/") {
            if !seen_elements.insert(el_id.to_owned()) {
                continue;
            }
            match w.op {
                WhiteboardEntryOp::Delete => ops.push(WhiteboardPatchEntry {
                    op: WhiteboardPatchOpKind::DeleteElement,
                    element_id: Some(el_id.to_owned()),
                    value_json: None,
                }),
                WhiteboardEntryOp::Set | WhiteboardEntryOp::Patch | WhiteboardEntryOp::Copy => {
                    if let Some(el) = ctrl.doc.element(&ElementId(el_id.to_owned())) {
                        let encoded = encode_element_json(el);
                        ops.push(WhiteboardPatchEntry {
                            op: WhiteboardPatchOpKind::UpsertElement,
                            element_id: Some(el_id.to_owned()),
                            value_json: Some(encoded),
                        });
                    } else if let Some(val) = &w.value {
                        ops.push(WhiteboardPatchEntry {
                            op: WhiteboardPatchOpKind::UpsertElement,
                            element_id: Some(el_id.to_owned()),
                            value_json: Some(val.clone()),
                        });
                    }
                }
            }
        } else if w.path == "board/meta"
            && let Some(val) = &w.value
        {
            ops.push(WhiteboardPatchEntry {
                op: WhiteboardPatchOpKind::SetMeta,
                element_id: None,
                value_json: Some(val.clone()),
            });
        }
    }
    ops
}

fn encode_board_file_json(ctrl: &WhiteboardController) -> Result<String, v_whiteboard::engine::BoardCodecError> {
    let mut doc = ctrl.doc.clone();
    doc.viewport = BoardViewport {
        x: ctrl.camera.pan_x,
        y: ctrl.camera.pan_y,
        zoom: ctrl.camera.zoom,
    };
    encode_board_json(&doc)
}
