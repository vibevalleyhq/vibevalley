#![allow(dead_code, clippy::all, reason = "ported Dolly Studio native GPUI Metal viewport")]

use smallvec::SmallVec;
use std::{
    cell::{Cell, RefCell},
    rc::Rc,
    sync::Arc,
};
use v_core::sync::Mutex;

use image::{Frame, RgbaImage};
use nsh_platform_gpui::{
    ComponentContext, NativeComponent,
    gpui::{
        self, AnyElement, BorderStyle, Bounds, BoxShadow, ContentMask, Corners, DecorationRun, Font, FontWeight, Hsla, InteractiveElement, IntoElement,
        MouseButton, MouseDownEvent, MouseMoveEvent, MouseUpEvent, ParentElement, PathBuilder, Pixels, RenderImage, ScrollEvent, Styled, TextAlign, TextRun,
        Window, canvas, div, fill, point, px, quad, rgb, size, transparent_black,
    },
};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use super::DollySurfaceError;

const MIN_ZOOM_SCALE: f32 = 0.5;
const MAX_ZOOM_SCALE: f32 = 4.0;
const CLICK_DRAG_THRESHOLD_PX: f32 = 4.0;
const FIT_PADDING_PX: f32 = 12.0;
const STAGE_RADIUS_PX: f32 = 10.0;
const FIT_FRAME_RADIUS_PX: f32 = 8.0;
const MAX_RETIRED_IMAGES: usize = 8;
const KEEP_RETIRED_IMAGES: usize = 4;

/// Theme-aware palette matching VibeValley's warm Papertrails Light (default) and Dark tokens.
#[derive(Clone, Copy)]
struct ViewportPalette {
    stage: u32,
    floating: u32,
    text: u32,
    secondary: u32,
    accent: u32,
    accent_ink: u32,
    frame_backing: u32,
    dark: bool,
}

impl ViewportPalette {
    const fn for_theme(dark: bool) -> Self {
        if dark {
            Self {
                stage: 0x11100f,
                floating: 0x22201d,
                text: 0xecebe8,
                secondary: 0xb0aba4,
                accent: 0x7fae4f,
                accent_ink: 0x14110e,
                frame_backing: 0x0a0908,
                dark: true,
            }
        } else {
            Self {
                stage: 0xf4f2ee,
                floating: 0xfcfcfb,
                text: 0x1c1917,
                secondary: 0x5e5852,
                accent: 0x4d7a2a,
                accent_ink: 0xffffff,
                frame_backing: 0xeae6df,
                dark: false,
            }
        }
    }

    fn hairline(self, alpha: f32) -> Hsla {
        if self.dark { white(alpha) } else { hsla_rgb(0x1c1917, alpha) }
    }

    fn shadow(self, alpha: f32) -> Hsla {
        if self.dark { black(alpha) } else { hsla_rgb(0x1c1917, alpha * 0.34) }
    }
}

/// Compile-time 16.16 fixed-point reciprocal table for unpremultiplying alpha (`round(255 * 65536 / a)`).
const UNPREMUL_RECIP: [u32; 256] = {
    let mut lut = [0u32; 256];
    let mut a = 1u32;
    while a < 256 {
        lut[a as usize] = ((255u32 << 16) + (a >> 1)) / a;
        a += 1;
    }
    lut
};

fn hsla_rgb(hex: u32, alpha: f32) -> Hsla {
    Hsla::from(rgb(hex)).opacity(alpha)
}

fn white(alpha: f32) -> Hsla {
    hsla_rgb(0xffffff, alpha)
}

fn black(alpha: f32) -> Hsla {
    hsla_rgb(0x000000, alpha)
}

fn ui_font(weight: FontWeight) -> Font {
    Font { weight, ..Font::default() }
}

fn layout_and_paint_text(window: &mut Window, cx: &mut gpui::App, text: &str, pos: gpui::Point<Pixels>, font_size: f32, weight: FontWeight, color: Hsla) {
    if text.is_empty() {
        return;
    }
    let run = TextRun {
        len: text.len(),
        font: ui_font(weight),
        color,
        background_color: None,
        underline: None,
        strikethrough: None,
    };
    let line = window.text_system().layout_line(text, px(font_size), &[run], None);
    let decoration = [DecorationRun {
        len: text.len() as u32,
        color,
        background_color: None,
        underline: None,
        strikethrough: None,
    }];
    let _ = line.paint(pos, px(font_size + 2.0), TextAlign::Left, None, &decoration, window, cx);
}

fn measure_text_width(window: &mut Window, text: &str, font_size: f32, weight: FontWeight) -> f32 {
    if text.is_empty() {
        return 0.0;
    }
    let run = TextRun {
        len: text.len(),
        font: ui_font(weight),
        color: white(1.0),
        background_color: None,
        underline: None,
        strikethrough: None,
    };
    let line = window.text_system().layout_line(text, px(font_size), &[run], None);
    f32::from(line.width)
}

fn paint_dashed_rect(window: &mut Window, rect: Bounds<Pixels>, color: Hsla, dash: f32, gap: f32) {
    let x0 = f32::from(rect.origin.x);
    let y0 = f32::from(rect.origin.y);
    let x1 = x0 + f32::from(rect.size.width);
    let y1 = y0 + f32::from(rect.size.height);
    let mut pb = PathBuilder::stroke(px(1.0)).dash_array(&[px(dash), px(gap)]);
    pb.move_to(point(px(x0), px(y0)));
    pb.line_to(point(px(x1), px(y0)));
    pb.line_to(point(px(x1), px(y1)));
    pb.line_to(point(px(x0), px(y1)));
    pb.close();
    if let Ok(path) = pb.build() {
        window.paint_path(path, color);
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct OutlineNode {
    pub id: i64,
    #[serde(default)]
    pub parent: Option<i64>,
    #[serde(default)]
    pub depth: i64,
    pub kind: String,
    #[serde(default)]
    pub key: Option<String>,
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    #[serde(default)]
    pub props: Value,
}

pub struct ViewportState {
    pub frame_image: Option<Arc<RenderImage>>,
    pub poster_image: Option<Arc<RenderImage>>,
    pub retired_images: Vec<Arc<RenderImage>>,
    pub frame_size: (u32, u32),
    pub page_size: (f32, f32),
    pub nodes: Vec<OutlineNode>,
    pub selected_id: Option<i64>,
    pub show_boxes: bool,
    pub show_ids: bool,
    pub show_safe: bool,
    pub opening: bool,
    pub hud_label: String,
    pub redraw_handles: Vec<ComponentContext>,
}

impl Default for ViewportState {
    fn default() -> Self {
        Self {
            frame_image: None,
            poster_image: None,
            retired_images: Vec::new(),
            frame_size: (0, 0),
            page_size: (1920.0, 1080.0),
            nodes: Vec::new(),
            selected_id: None,
            show_boxes: false,
            show_ids: false,
            show_safe: false,
            opening: false,
            hud_label: String::new(),
            redraw_handles: Vec::new(),
        }
    }
}

impl ViewportState {
    fn push_retired(&mut self, old: Arc<RenderImage>) {
        self.retired_images.push(old);
        if self.retired_images.len() > MAX_RETIRED_IMAGES {
            let excess = self.retired_images.len() - KEEP_RETIRED_IMAGES;
            self.retired_images.drain(..excess);
        }
    }

    pub fn set_frame(&mut self, image: Arc<RenderImage>, size: (u32, u32), hud: String) {
        if let Some(old) = self.frame_image.replace(image) {
            self.push_retired(old);
        }
        self.frame_size = size;
        self.hud_label = hud;
        self.opening = false;
    }

    #[allow(dead_code)]
    pub fn set_poster(&mut self, image: Option<Arc<RenderImage>>) {
        if let Some(old) = self.poster_image.take() {
            self.push_retired(old);
        }
        self.poster_image = image;
    }

    #[allow(dead_code)]
    pub fn set_opening(&mut self, opening: bool) {
        self.opening = opening;
    }

    pub fn set_outline(&mut self, page: (f32, f32), nodes: Vec<OutlineNode>) {
        self.page_size = page;
        self.nodes = nodes;
        if let Some(sel) = self.selected_id
            && !self.nodes.iter().any(|n| n.id == sel)
        {
            self.selected_id = None;
        }
    }

    pub fn clear_outline(&mut self) {
        self.nodes.clear();
        self.selected_id = None;
    }

    pub fn register_redraw(&mut self, cx: ComponentContext) {
        self.redraw_handles.push(cx);
    }

    pub fn redraw_all(shared: &Arc<Mutex<Self>>) {
        let handles = {
            let guard = shared.lock();
            guard.redraw_handles.clone()
        };
        for cx in handles {
            cx.redraw();
        }
    }
}

/// Converts packed 32BGRA pixels from Dolly's premultiplied canvas into straight-alpha BGRA for GPUI `RenderImage`.
pub fn bgra_to_render_image(mut bgra: Vec<u8>, width: u32, height: u32) -> Result<Arc<RenderImage>, DollySurfaceError> {
    if width == 0 || height == 0 {
        return Err(DollySurfaceError::Frame(format!("invalid frame dimensions {width}x{height}")));
    }
    let expected_len = (width as usize)
        .checked_mul(height as usize)
        .and_then(|px| px.checked_mul(4))
        .ok_or_else(|| DollySurfaceError::Frame(format!("frame dimensions {width}x{height} overflow byte count")))?;
    if bgra.len() != expected_len {
        return Err(DollySurfaceError::Frame(format!(
            "BGRA buffer length mismatch: expected {expected_len} bytes for {width}x{height}, got {}",
            bgra.len()
        )));
    }
    // GPUI's `polychrome_sprite` Metal pipeline blends with `SourceAlpha` rather than `One`.
    // Fast-path: 99%+ of video frames are fully opaque (a == 255); skip unpremultiply cleanly.
    let (blocks, tail) = bgra.as_chunks_mut::<32>();
    for block in blocks {
        let all_opaque = block[3] & block[7] & block[11] & block[15] & block[19] & block[23] & block[27] & block[31];
        if all_opaque == 255 {
            continue;
        }
        let (pxs, _) = block.as_chunks_mut::<4>();
        for px in pxs {
            let a = px[3];
            if a > 0 && a < 255 {
                let recip = UNPREMUL_RECIP[a as usize];
                px[0] = (((px[0] as u32 * recip + 0x8000) >> 16).min(255)) as u8;
                px[1] = (((px[1] as u32 * recip + 0x8000) >> 16).min(255)) as u8;
                px[2] = (((px[2] as u32 * recip + 0x8000) >> 16).min(255)) as u8;
            }
        }
    }
    let (tail_pxs, _) = tail.as_chunks_mut::<4>();
    for px in tail_pxs {
        let a = px[3];
        if a > 0 && a < 255 {
            let recip = UNPREMUL_RECIP[a as usize];
            px[0] = (((px[0] as u32 * recip + 0x8000) >> 16).min(255)) as u8;
            px[1] = (((px[1] as u32 * recip + 0x8000) >> 16).min(255)) as u8;
            px[2] = (((px[2] as u32 * recip + 0x8000) >> 16).min(255)) as u8;
        }
    }
    let rgba =
        RgbaImage::from_raw(width, height, bgra).ok_or_else(|| DollySurfaceError::Frame(format!("failed to construct RgbaImage for {width}x{height}")))?;
    Ok(Arc::new(RenderImage::new(SmallVec::from_elem(Frame::new(rgba), 1))))
}

fn snap_rect_to_device_pixels(rect: Bounds<Pixels>, scale_factor: f32) -> Bounds<Pixels> {
    let sf = scale_factor.max(1.0);
    let snap = |v: Pixels| px((f32::from(v) * sf).round() / sf);
    let min_px = 1.0 / sf;
    Bounds::new(
        point(snap(rect.origin.x), snap(rect.origin.y)),
        size(snap(rect.size.width).max(px(min_px)), snap(rect.size.height).max(px(min_px))),
    )
}

fn quantize_target_width(phys_w: u32, page_w: f32, page_h: f32) -> u32 {
    let base = if page_w > 0.0 && page_h > 0.0 && page_w < page_h {
        (page_w.round() as u32).max(1080)
    } else {
        1920
    };
    if phys_w <= 1980 {
        base
    } else if phys_w <= 2720 {
        2560_u32.max(base)
    } else {
        3840
    }
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum ZoomKind {
    Fit,
    Fill,
    Scale(f32),
}

pub fn parse_zoom_mode(mode: &str) -> ZoomKind {
    let trimmed = mode.trim().to_ascii_lowercase();
    match trimmed.as_str() {
        "" | "fit" => ZoomKind::Fit,
        "fill" => ZoomKind::Fill,
        other => {
            let num_str = other.strip_suffix('%').unwrap_or(other).trim();
            if let Ok(pct) = num_str.parse::<f32>()
                && pct.is_finite()
                && pct > 0.0
            {
                ZoomKind::Scale((pct / 100.0).clamp(MIN_ZOOM_SCALE, MAX_ZOOM_SCALE))
            } else {
                ZoomKind::Fit
            }
        }
    }
}

fn fitted_rect(container: Bounds<Pixels>, aspect_w: f32, aspect_h: f32) -> Bounds<Pixels> {
    let cw = f32::from(container.size.width).max(1.0);
    let ch = f32::from(container.size.height).max(1.0);
    let avail_w = (cw - FIT_PADDING_PX * 2.0).max(16.0);
    let avail_h = (ch - FIT_PADDING_PX * 2.0).max(16.0);
    let src_aspect = (aspect_w / aspect_h.max(1.0)).max(0.01);
    let (dw, dh) = if avail_w / avail_h > src_aspect {
        (avail_h * src_aspect, avail_h)
    } else {
        (avail_w, avail_w / src_aspect)
    };
    let ox = f32::from(container.origin.x) + (cw - dw) * 0.5;
    let oy = f32::from(container.origin.y) + (ch - dh) * 0.5;
    Bounds::new(point(px(ox), px(oy)), size(px(dw), px(dh)))
}

fn filled_rect(container: Bounds<Pixels>, aspect_w: f32, aspect_h: f32) -> Bounds<Pixels> {
    let cw = f32::from(container.size.width).max(1.0);
    let ch = f32::from(container.size.height).max(1.0);
    let src_aspect = (aspect_w / aspect_h.max(1.0)).max(0.01);
    let (dw, dh) = if cw / ch > src_aspect { (cw, cw / src_aspect) } else { (ch * src_aspect, ch) };
    let ox = f32::from(container.origin.x) + (cw - dw) * 0.5;
    let oy = f32::from(container.origin.y) + (ch - dh) * 0.5;
    Bounds::new(point(px(ox), px(oy)), size(px(dw), px(dh)))
}

fn clamp_pan(pan: (f32, f32), container: Bounds<Pixels>, picture_w: f32, picture_h: f32) -> (f32, f32) {
    let cw = f32::from(container.size.width).max(1.0);
    let ch = f32::from(container.size.height).max(1.0);
    let max_x = ((picture_w - cw).abs() * 0.5 + picture_w.min(cw) * 0.35).max(40.0);
    let max_y = ((picture_h - ch).abs() * 0.5 + picture_h.min(ch) * 0.35).max(40.0);
    (pan.0.clamp(-max_x, max_x), pan.1.clamp(-max_y, max_y))
}

pub fn picture_rect(container: Bounds<Pixels>, base_w: f32, base_h: f32, zoom: ZoomKind, pan: (f32, f32)) -> Bounds<Pixels> {
    match zoom {
        ZoomKind::Fit => fitted_rect(container, base_w, base_h),
        ZoomKind::Fill => filled_rect(container, base_w, base_h),
        ZoomKind::Scale(scale) => {
            let cw = f32::from(container.size.width).max(1.0);
            let ch = f32::from(container.size.height).max(1.0);
            let dw = (base_w.max(1.0)) * scale;
            let dh = (base_h.max(1.0)) * scale;
            let clamped = clamp_pan(pan, container, dw, dh);
            let ox = f32::from(container.origin.x) + (cw - dw) * 0.5 + clamped.0;
            let oy = f32::from(container.origin.y) + (ch - dh) * 0.5 + clamped.1;
            Bounds::new(point(px(ox), px(oy)), size(px(dw), px(dh)))
        }
    }
}

pub fn is_full_page_node(node: &OutlineNode, page_size: (f32, f32)) -> bool {
    node.x.abs() < 0.5 && node.y.abs() < 0.5 && (node.w - page_size.0 as f64).abs() < 0.5 && (node.h - page_size.1 as f64).abs() < 0.5
}

pub fn hit_test_nodes(nodes: &[OutlineNode], page_x: f64, page_y: f64) -> Option<&OutlineNode> {
    nodes
        .iter()
        .filter(|n| n.w > 0.0 && n.h > 0.0 && page_x >= n.x && page_x <= n.x + n.w && page_y >= n.y && page_y <= n.y + n.h)
        .min_by(|a, b| {
            let area_a = a.w * a.h;
            let area_b = b.w * b.h;
            area_a
                .partial_cmp(&area_b)
                .unwrap_or(std::cmp::Ordering::Equal)
                .then_with(|| b.depth.cmp(&a.depth))
        })
}

pub fn selected_tag_text(node: &OutlineNode) -> String {
    match node.key.as_deref().filter(|k| !k.is_empty()) {
        Some(key) => format!("{} · {}", node.kind, key),
        None => node.kind.clone(),
    }
}

#[derive(Clone, Copy)]
struct DragPanState {
    start_mouse: (f32, f32),
    start_pan: (f32, f32),
}

/// Native GPUI Metal-backed video viewport (`"dolly.viewport"`).
/// Faithfully reproduces Dolly Studio's `CanvasView` and `Opening` stage:
/// graphite stage (`#080808`, 12px radius, hairline stroke), 28px-padded Fit frame with
/// 8px rounded corners & drop shadow, Fill/Zoom modes with drag-pan + bottom-right Fit capsule,
/// Opening poster + capsule, and native Safe/Boxes/IDs/Selection overlays.
pub struct DollyViewport {
    cx: ComponentContext,
    state: Arc<Mutex<ViewportState>>,
    last_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    show_boxes: bool,
    show_ids: bool,
    show_safe: bool,
    opening: bool,
    dark: bool,
    selected_id: Option<i64>,
    zoom_mode: Rc<RefCell<String>>,
    wheel_zoom: Rc<Cell<Option<f32>>>,
    pan_offset: Rc<RefCell<(f32, f32)>>,
    drag_state: Rc<RefCell<Option<DragPanState>>>,
    last_emitted_target_width: Rc<Cell<u32>>,
}

impl DollyViewport {
    pub fn new(cx: ComponentContext, state: Arc<Mutex<ViewportState>>) -> Self {
        {
            let mut guard = state.lock();
            guard.register_redraw(cx.clone());
        }
        Self {
            cx,
            state,
            last_bounds: Rc::new(Cell::new(None)),
            show_boxes: false,
            show_ids: false,
            show_safe: false,
            opening: false,
            dark: false,
            selected_id: None,
            zoom_mode: Rc::new(RefCell::new("fit".to_owned())),
            wheel_zoom: Rc::new(Cell::new(None)),
            pan_offset: Rc::new(RefCell::new((0.0, 0.0))),
            drag_state: Rc::new(RefCell::new(None)),
            last_emitted_target_width: Rc::new(Cell::new(0)),
        }
    }

    fn effective_zoom(zoom_mode: &str, wheel_zoom: Option<f32>) -> ZoomKind {
        if let Some(z) = wheel_zoom {
            ZoomKind::Scale(z.clamp(MIN_ZOOM_SCALE, MAX_ZOOM_SCALE))
        } else {
            parse_zoom_mode(zoom_mode)
        }
    }
}

impl NativeComponent for DollyViewport {
    fn render(&mut self, window: &mut Window, cx: &mut gpui::App) -> Option<AnyElement> {
        let (frame_image, poster_image, retired, frame_size, page_size, nodes, selected_id, show_boxes, show_ids, show_safe, is_opening) = {
            let mut guard = self.state.lock();
            guard.show_boxes = self.show_boxes;
            guard.show_ids = self.show_ids;
            guard.show_safe = self.show_safe;
            guard.selected_id = self.selected_id;
            let retired = std::mem::take(&mut guard.retired_images);
            let is_opening = self.opening || guard.opening;
            (
                guard.frame_image.clone(),
                guard.poster_image.clone(),
                retired,
                guard.frame_size,
                guard.page_size,
                guard.nodes.clone(),
                guard.selected_id,
                guard.show_boxes,
                guard.show_ids,
                guard.show_safe,
                is_opening,
            )
        };

        for old in retired {
            cx.drop_image(old, Some(window));
        }

        let zoom_kind = if is_opening {
            ZoomKind::Fit
        } else {
            Self::effective_zoom(&self.zoom_mode.borrow(), self.wheel_zoom.get())
        };
        let pan = *self.pan_offset.borrow();

        let last_bounds_prepaint = self.last_bounds.clone();
        let last_bounds_down = self.last_bounds.clone();
        let last_bounds_move = self.last_bounds.clone();
        let last_bounds_up = self.last_bounds.clone();
        let last_bounds_scroll = self.last_bounds.clone();

        let state_move = self.state.clone();
        let state_up = self.state.clone();
        let state_scroll = self.state.clone();
        let cx_up = self.cx.clone();
        let cx_reset = self.cx.clone();

        let zoom_mode_move = self.zoom_mode.clone();
        let zoom_mode_up = self.zoom_mode.clone();
        let zoom_mode_scroll = self.zoom_mode.clone();
        let zoom_mode_reset = self.zoom_mode.clone();
        let wheel_zoom_move = self.wheel_zoom.clone();
        let wheel_zoom_up = self.wheel_zoom.clone();
        let wheel_zoom_scroll = self.wheel_zoom.clone();
        let wheel_zoom_reset = self.wheel_zoom.clone();
        let pan_down = self.pan_offset.clone();
        let pan_move = self.pan_offset.clone();
        let pan_up = self.pan_offset.clone();
        let pan_scroll = self.pan_offset.clone();
        let pan_reset = self.pan_offset.clone();
        let drag_down = self.drag_state.clone();
        let drag_move = self.drag_state.clone();
        let drag_up = self.drag_state.clone();
        let drag_up_out = self.drag_state.clone();

        let zoom_percent_pill = match zoom_kind {
            ZoomKind::Scale(z) if !is_opening => Some(format!("{}%", (z * 100.0).round() as i32)),
            _ => None,
        };
        let scale_factor = window.scale_factor();
        let cx_paint = self.cx.clone();
        let last_target_paint = self.last_emitted_target_width.clone();

        let pal = ViewportPalette::for_theme(self.dark);
        let floating_shadow = vec![BoxShadow::new(px(0.0), px(4.0), pal.shadow(0.40)).blur_radius(px(10.0))];

        Some(
            div()
                .id("dolly-viewport")
                .size_full()
                .overflow_hidden()
                .relative()
                .rounded(px(STAGE_RADIUS_PX))
                .bg(rgb(pal.stage))
                .border_1()
                .border_color(pal.hairline(0.10))
                .on_mouse_down(MouseButton::Left, move |ev: &MouseDownEvent, _window, _cx| {
                    if is_opening {
                        return;
                    }
                    let Some(_) = last_bounds_down.get() else {
                        return;
                    };
                    *drag_down.borrow_mut() = Some(DragPanState {
                        start_mouse: (f32::from(ev.position.x), f32::from(ev.position.y)),
                        start_pan: *pan_down.borrow(),
                    });
                })
                .on_mouse_move(move |ev: &MouseMoveEvent, window, _cx| {
                    if is_opening || !matches!(ev.pressed_button, Some(MouseButton::Left)) {
                        return;
                    }
                    let Some(drag) = *drag_move.borrow() else {
                        return;
                    };
                    let zoom = Self::effective_zoom(&zoom_mode_move.borrow(), wheel_zoom_move.get());
                    if !matches!(zoom, ZoomKind::Scale(_)) {
                        return;
                    }
                    let Some(bounds) = last_bounds_move.get() else {
                        return;
                    };
                    let mx = f32::from(ev.position.x);
                    let my = f32::from(ev.position.y);
                    let dx = mx - drag.start_mouse.0;
                    let dy = my - drag.start_mouse.1;
                    if dx.hypot(dy) < CLICK_DRAG_THRESHOLD_PX {
                        return;
                    }
                    let (page_w, page_h) = {
                        let g = state_move.lock();
                        g.page_size
                    };
                    let scale = match zoom {
                        ZoomKind::Scale(s) => s,
                        _ => 1.0,
                    };
                    let clamped = clamp_pan((drag.start_pan.0 + dx, drag.start_pan.1 + dy), bounds, page_w * scale, page_h * scale);
                    *pan_move.borrow_mut() = clamped;
                    window.refresh();
                })
                .on_mouse_up(MouseButton::Left, move |ev: &MouseUpEvent, window, _cx| {
                    let Some(drag) = drag_up.borrow_mut().take() else {
                        return;
                    };
                    if is_opening {
                        return;
                    }
                    let mx = f32::from(ev.position.x);
                    let my = f32::from(ev.position.y);
                    if (mx - drag.start_mouse.0).hypot(my - drag.start_mouse.1) >= CLICK_DRAG_THRESHOLD_PX {
                        return;
                    }
                    let Some(bounds) = last_bounds_up.get() else {
                        return;
                    };
                    let (page_w, page_h, frame_sz, nodes) = {
                        let g = state_up.lock();
                        (g.page_size.0, g.page_size.1, g.frame_size, g.nodes.clone())
                    };
                    let aspect_w = if frame_sz.0 > 0 { frame_sz.0 as f32 } else { page_w.max(1.0) };
                    let aspect_h = if frame_sz.1 > 0 { frame_sz.1 as f32 } else { page_h.max(1.0) };
                    let zoom = Self::effective_zoom(&zoom_mode_up.borrow(), wheel_zoom_up.get());
                    let rect = match zoom {
                        ZoomKind::Fit | ZoomKind::Fill => picture_rect(bounds, aspect_w, aspect_h, zoom, *pan_up.borrow()),
                        ZoomKind::Scale(_) => picture_rect(bounds, page_w, page_h, zoom, *pan_up.borrow()),
                    };
                    let rx = f32::from(rect.origin.x);
                    let ry = f32::from(rect.origin.y);
                    let rw = f32::from(rect.size.width).max(1.0);
                    let rh = f32::from(rect.size.height).max(1.0);
                    if mx < rx || mx > rx + rw || my < ry || my > ry + rh {
                        return;
                    }
                    let px_x = ((mx - rx) / rw) * page_w;
                    let px_y = ((my - ry) / rh) * page_h;

                    if let Some(node) = hit_test_nodes(&nodes, px_x as f64, px_y as f64) {
                        let hit_id = node.id;
                        {
                            let mut g = state_up.lock();
                            g.selected_id = Some(hit_id);
                        }
                        cx_up.emit("select", json!({ "id": hit_id }));
                        window.refresh();
                    }
                })
                .on_mouse_up_out(MouseButton::Left, move |_: &MouseUpEvent, _window, _cx| {
                    *drag_up_out.borrow_mut() = None;
                })
                .on_scroll(move |ev: &ScrollEvent, window, cx| {
                    if is_opening {
                        return;
                    }
                    let Some(bounds) = last_bounds_scroll.get() else {
                        return;
                    };
                    let dy = f32::from(ev.delta.pixel_delta(px(24.0)).y);
                    if dy.abs() < 0.05 {
                        return;
                    }
                    cx.stop_propagation();
                    let (page_w, page_h, frame_size) = {
                        let g = state_scroll.lock();
                        (g.page_size.0, g.page_size.1, g.frame_size)
                    };
                    let base_w = if page_w > 0.0 {
                        page_w
                    } else if frame_size.0 > 0 {
                        frame_size.0 as f32
                    } else {
                        1920.0
                    };
                    let base_h = if page_h > 0.0 {
                        page_h
                    } else if frame_size.1 > 0 {
                        frame_size.1 as f32
                    } else {
                        1080.0
                    };

                    let cur_zoom = Self::effective_zoom(&zoom_mode_scroll.borrow(), wheel_zoom_scroll.get());
                    let cur_scale = match cur_zoom {
                        ZoomKind::Scale(s) => s,
                        ZoomKind::Fit | ZoomKind::Fill => {
                            let r = picture_rect(bounds, base_w, base_h, cur_zoom, (0.0, 0.0));
                            (f32::from(r.size.width) / base_w.max(1.0)).clamp(MIN_ZOOM_SCALE, MAX_ZOOM_SCALE)
                        }
                    };
                    let factor = (dy * 0.003).exp().clamp(0.75, 1.35);
                    let next_scale = (cur_scale * factor).clamp(MIN_ZOOM_SCALE, MAX_ZOOM_SCALE);
                    wheel_zoom_scroll.set(Some(next_scale));
                    let cur_pan = *pan_scroll.borrow();
                    *pan_scroll.borrow_mut() = clamp_pan(cur_pan, bounds, base_w * next_scale, base_h * next_scale);
                    window.refresh();
                })
                .child(
                    canvas(
                        move |bounds, _window, _cx| {
                            last_bounds_prepaint.set(Some(bounds));
                            bounds
                        },
                        move |bounds, _, window, cx| {
                            window.paint_quad(fill(bounds, rgb(pal.stage)));

                            let display_img = if is_opening {
                                poster_image.clone().or_else(|| frame_image.clone())
                            } else {
                                frame_image.clone()
                            };

                            let base_w = if page_size.0 > 0.0 {
                                page_size.0
                            } else if frame_size.0 > 0 {
                                frame_size.0 as f32
                            } else {
                                1920.0
                            };
                            let base_h = if page_size.1 > 0.0 {
                                page_size.1
                            } else if frame_size.1 > 0 {
                                frame_size.1 as f32
                            } else {
                                1080.0
                            };
                            let (aspect_w, aspect_h) = if is_opening {
                                if let Some(ref img) = display_img {
                                    let sz = img.size(0);
                                    if sz.width.0 > 0 && sz.height.0 > 0 {
                                        (sz.width.0 as f32, sz.height.0 as f32)
                                    } else {
                                        (base_w, base_h)
                                    }
                                } else {
                                    (base_w, base_h)
                                }
                            } else if frame_size.0 > 0 && frame_size.1 > 0 {
                                (frame_size.0 as f32, frame_size.1 as f32)
                            } else {
                                (base_w, base_h)
                            };

                            let raw_rect = match zoom_kind {
                                ZoomKind::Fit | ZoomKind::Fill => picture_rect(bounds, aspect_w, aspect_h, zoom_kind, pan),
                                ZoomKind::Scale(_) => picture_rect(bounds, base_w, base_h, zoom_kind, pan),
                            };
                            let rect = snap_rect_to_device_pixels(raw_rect, scale_factor);

                            if is_opening {
                                last_target_paint.set(0);
                            } else if frame_size.0 > 0 {
                                let phys_w = (f32::from(rect.size.width) * scale_factor).round().max(1.0) as u32;
                                let desired = quantize_target_width(phys_w, page_size.0, page_size.1);
                                if desired != last_target_paint.get() {
                                    last_target_paint.set(desired);
                                    if desired != frame_size.0 {
                                        cx_paint.emit("targetWidth", json!({ "width": desired }));
                                    }
                                }
                            }

                            window.with_content_mask(Some(ContentMask { bounds }), |window| {
                                if is_opening && display_img.is_none() {
                                    let msg = "Opening…";
                                    let w = measure_text_width(window, msg, 12.5, FontWeight::NORMAL);
                                    let cx_pos = f32::from(bounds.origin.x) + (f32::from(bounds.size.width) - w) * 0.5;
                                    let cy_pos = f32::from(bounds.origin.y) + (f32::from(bounds.size.height) - 16.0) * 0.5;
                                    layout_and_paint_text(
                                        window,
                                        cx,
                                        msg,
                                        point(px(cx_pos), px(cy_pos)),
                                        12.5,
                                        FontWeight::NORMAL,
                                        hsla_rgb(pal.secondary, 1.0),
                                    );
                                    return;
                                }

                                let frame_corners = match zoom_kind {
                                    ZoomKind::Fit => Corners::all(px(FIT_FRAME_RADIUS_PX)),
                                    ZoomKind::Fill | ZoomKind::Scale(_) => Corners::default(),
                                };

                                // Subtle layered dark drop shadow under Fit and Zoom frames
                                match zoom_kind {
                                    ZoomKind::Fit => {
                                        window.paint_drop_shadows(
                                            rect,
                                            frame_corners,
                                            &[
                                                BoxShadow::new(px(0.0), px(10.0), pal.shadow(0.48)).blur_radius(px(24.0)),
                                                BoxShadow::new(px(0.0), px(2.0), pal.shadow(0.28)).blur_radius(px(6.0)),
                                            ],
                                        );
                                    }
                                    ZoomKind::Scale(_) => {
                                        window.paint_drop_shadows(
                                            rect,
                                            frame_corners,
                                            &[BoxShadow::new(px(0.0), px(8.0), pal.shadow(0.38)).blur_radius(px(20.0))],
                                        );
                                    }
                                    ZoomKind::Fill => {}
                                }

                                // Backing inside the rounded picture frame
                                window.paint_quad(quad(
                                    rect,
                                    frame_corners,
                                    rgb(pal.frame_backing),
                                    px(0.0),
                                    transparent_black(),
                                    BorderStyle::Solid,
                                ));

                                if let Some(img) = display_img {
                                    let _ = window.paint_image(rect, rect, frame_corners, img, 0, false);
                                }

                                // 1px hairline stroke around Fit and Zoom frames
                                if !matches!(zoom_kind, ZoomKind::Fill) {
                                    window.paint_quad(quad(rect, frame_corners, transparent_black(), px(1.0), pal.hairline(0.14), BorderStyle::Solid));
                                }

                                if is_opening {
                                    return;
                                }

                                let has_overlays = show_safe || show_boxes || show_ids || selected_id.is_some();
                                if !has_overlays {
                                    return;
                                }

                                let rx = f32::from(rect.origin.x);
                                let ry = f32::from(rect.origin.y);
                                let rw = f32::from(rect.size.width).max(1.0);
                                let rh = f32::from(rect.size.height).max(1.0);
                                let sx = rw / page_size.0.max(1.0);
                                let sy = rh / page_size.1.max(1.0);

                                let pic_mask = bounds.intersect(&rect);
                                window.with_content_mask(Some(ContentMask { bounds: pic_mask }), |window| {
                                    // 1. Safe areas: 5% ACTION + 10% TITLE
                                    if show_safe {
                                        let areas = [
                                            (0.05_f32, 0.28_f32, 0.45_f32, 6.0_f32, "ACTION"),
                                            (0.10_f32, 0.48_f32, 0.70_f32, 4.0_f32, "TITLE"),
                                        ];
                                        for (inset, stroke_alpha, text_alpha, dash, label) in areas {
                                            let vx = rx + rw * inset;
                                            let vy = ry + rh * inset;
                                            let vw = rw * (1.0 - 2.0 * inset);
                                            let vh = rh * (1.0 - 2.0 * inset);
                                            let safe_bounds = Bounds::new(point(px(vx), px(vy)), size(px(vw), px(vh)));
                                            paint_dashed_rect(window, safe_bounds, white(stroke_alpha), dash, 4.0);
                                            layout_and_paint_text(
                                                window,
                                                cx,
                                                label,
                                                point(px(vx + 5.0), px(vy + 3.0)),
                                                8.5,
                                                FontWeight::SEMIBOLD,
                                                white(text_alpha),
                                            );
                                        }
                                    }

                                    // 2. Node bounding boxes (excluding full-page nodes)
                                    if show_boxes {
                                        for node in &nodes {
                                            if node.w <= 0.0 || node.h <= 0.0 || is_full_page_node(node, page_size) {
                                                continue;
                                            }
                                            let nb = Bounds::new(
                                                point(px(rx + (node.x as f32) * sx), px(ry + (node.y as f32) * sy)),
                                                size(px(((node.w as f32) * sx).max(1.0)), px(((node.h as f32) * sy).max(1.0))),
                                            );
                                            window.paint_quad(quad(nb, Corners::default(), transparent_black(), px(1.0), white(0.34), BorderStyle::Solid));
                                        }
                                    }

                                    // 3. Node ID pills (excluding full-page nodes)
                                    if show_ids {
                                        for node in &nodes {
                                            if node.w <= 0.0 || node.h <= 0.0 || is_full_page_node(node, page_size) {
                                                continue;
                                            }
                                            let nx = rx + (node.x as f32) * sx;
                                            let ny = ry + (node.y as f32) * sy;
                                            let label = format!("#{}", node.id);
                                            let text_w = measure_text_width(window, &label, 9.5, FontWeight::SEMIBOLD);
                                            let pill_w = text_w + 8.0;
                                            let pill_h = 14.0;
                                            let pill = Bounds::new(point(px(nx + 2.0), px(ny + 2.0)), size(px(pill_w), px(pill_h)));
                                            window.paint_quad(quad(pill, Corners::all(px(3.0)), black(0.76), px(0.75), white(0.18), BorderStyle::Solid));
                                            layout_and_paint_text(window, cx, &label, point(px(nx + 6.0), px(ny + 3.0)), 9.5, FontWeight::SEMIBOLD, white(1.0));
                                        }
                                    }

                                    // 4. Selected node accent border, 4x4 corner handles, and clamped tag
                                    if let Some(sel_id) = selected_id
                                        && let Some(node) = nodes.iter().find(|n| n.id == sel_id)
                                        && node.w > 0.0
                                        && node.h > 0.0
                                    {
                                        let nx = rx + (node.x as f32) * sx;
                                        let ny = ry + (node.y as f32) * sy;
                                        let nw = ((node.w as f32) * sx).max(1.0);
                                        let nh = ((node.h as f32) * sy).max(1.0);
                                        let nb = Bounds::new(point(px(nx), px(ny)), size(px(nw), px(nh)));
                                        let accent = hsla_rgb(pal.accent, 1.0);

                                        window.paint_quad(quad(nb, Corners::default(), transparent_black(), px(1.75), accent, BorderStyle::Solid));

                                        let handle = 4.0_f32;
                                        let half = handle * 0.5;
                                        for (cx_h, cy_h) in [(nx, ny), (nx + nw, ny), (nx, ny + nh), (nx + nw, ny + nh)] {
                                            window.paint_quad(fill(Bounds::new(point(px(cx_h - half), px(cy_h - half)), size(px(handle), px(handle))), accent));
                                        }

                                        let tag_text = selected_tag_text(node);
                                        let tw = measure_text_width(window, &tag_text, 10.5, FontWeight::SEMIBOLD);
                                        let tag_w = tw + 12.0;
                                        let tag_h = 18.0;
                                        let max_x = (rx + rw - tag_w - 2.0).max(rx + 2.0);
                                        let tag_x = nx.clamp(rx + 2.0, max_x);
                                        let min_y = ry + 2.0;
                                        let max_y = (ry + rh - tag_h - 2.0).max(min_y);
                                        let tag_y = if ny - ry >= 22.0 {
                                            (ny - 20.0).clamp(min_y, max_y)
                                        } else {
                                            (ny + 4.0).clamp(min_y, max_y)
                                        };
                                        let tag_bounds = Bounds::new(point(px(tag_x), px(tag_y)), size(px(tag_w), px(tag_h)));
                                        window.paint_quad(quad(
                                            tag_bounds,
                                            Corners::all(px(4.0)),
                                            accent,
                                            px(0.0),
                                            transparent_black(),
                                            BorderStyle::Solid,
                                        ));
                                        layout_and_paint_text(
                                            window,
                                            cx,
                                            &tag_text,
                                            point(px(tag_x + 6.0), px(tag_y + 2.5)),
                                            10.5,
                                            FontWeight::SEMIBOLD,
                                            hsla_rgb(pal.accent_ink, 1.0),
                                        );
                                    }
                                });
                            });
                        },
                    )
                    .size_full(),
                )
                .children(is_opening.then(|| {
                    div()
                        .absolute()
                        .bottom(px(14.0))
                        .right(px(14.0))
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(6.0))
                        .px(px(10.0))
                        .py(px(5.0))
                        .rounded(px(999.0))
                        .bg(rgb(pal.floating))
                        .border_1()
                        .border_color(pal.hairline(0.16))
                        .shadow(floating_shadow.clone())
                        .child(div().w(px(6.0)).h(px(6.0)).rounded(px(999.0)).bg(rgb(pal.accent)))
                        .child(
                            div()
                                .text_size(px(11.0))
                                .font_weight(FontWeight::MEDIUM)
                                .text_color(rgb(pal.text))
                                .child("Opening…"),
                        )
                }))
                .children(zoom_percent_pill.map(move |pct| {
                    div()
                        .id("dolly-viewport-zoom-fit")
                        .absolute()
                        .bottom(px(12.0))
                        .right(px(12.0))
                        .cursor_pointer()
                        .flex()
                        .flex_row()
                        .items_center()
                        .gap(px(6.0))
                        .px(px(10.0))
                        .py(px(5.0))
                        .rounded(px(999.0))
                        .bg(rgb(pal.floating))
                        .border_1()
                        .border_color(pal.hairline(0.16))
                        .shadow(floating_shadow)
                        .on_mouse_down(MouseButton::Left, move |_ev: &MouseDownEvent, window, cx| {
                            cx.stop_propagation();
                            *zoom_mode_reset.borrow_mut() = "fit".to_owned();
                            wheel_zoom_reset.set(None);
                            *pan_reset.borrow_mut() = (0.0, 0.0);
                            cx_reset.emit("resetZoom", json!({}));
                            window.refresh();
                        })
                        .child(div().text_size(px(11.0)).font_weight(FontWeight::SEMIBOLD).text_color(rgb(pal.text)).child(pct))
                        .child(
                            div()
                                .text_size(px(11.0))
                                .font_weight(FontWeight::MEDIUM)
                                .text_color(rgb(pal.accent))
                                .child("Fit"),
                        )
                }))
                .into_any_element(),
        )
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, window: &mut Window, _cx: &mut gpui::App) {
        let mut changed = false;
        match name {
            "showBoxes" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.show_boxes != next {
                    self.show_boxes = next;
                    changed = true;
                }
            }
            "showIds" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.show_ids != next {
                    self.show_ids = next;
                    changed = true;
                }
            }
            "showSafe" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.show_safe != next {
                    self.show_safe = next;
                    changed = true;
                }
            }
            "opening" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.opening != next {
                    self.opening = next;
                    changed = true;
                }
            }
            "dark" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.dark != next {
                    self.dark = next;
                    changed = true;
                }
            }
            "selectedId" => {
                let next = value.and_then(Value::as_i64);
                if self.selected_id != next {
                    self.selected_id = next;
                    changed = true;
                }
            }
            "zoomMode" => {
                let next = value.and_then(Value::as_str).unwrap_or("fit").to_owned();
                let mut cur = self.zoom_mode.borrow_mut();
                if *cur != next || self.wheel_zoom.get().is_some() {
                    *cur = next.clone();
                    self.wheel_zoom.set(None);
                    if matches!(parse_zoom_mode(&next), ZoomKind::Fit | ZoomKind::Fill) {
                        *self.pan_offset.borrow_mut() = (0.0, 0.0);
                    }
                    changed = true;
                }
            }
            "hud" => {
                // Native Studio keeps the canvas clean with no stamped HUD text.
            }
            _ => {}
        }
        if changed {
            window.refresh();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bgra_to_render_image_keeps_raw_bytes_and_validates_dims() {
        // B=10, G=20, R=30, A=255 -> must NOT swap B and R.
        let pixels = vec![10, 20, 30, 255, 40, 50, 60, 255];
        let img = bgra_to_render_image(pixels.clone(), 2, 1).expect("valid 2x1 BGRA");
        assert_eq!(img.as_bytes(0), Some(pixels.as_slice()));

        // Semi-transparent premultiplied (B=50, G=100, R=25, A=128) -> straight BGRA.
        let semi = bgra_to_render_image(vec![50, 100, 25, 128, 0, 0, 0, 0], 2, 1).expect("valid semi-transparent BGRA");
        assert_eq!(semi.as_bytes(0), Some([100, 199, 50, 128, 0, 0, 0, 0].as_slice()));

        assert!(bgra_to_render_image(vec![0; 4], 0, 1).is_err());
        assert!(bgra_to_render_image(vec![0; 3], 1, 1).is_err());
    }

    #[test]
    fn snap_rect_and_target_width_quantization() {
        let raw = Bounds::new(point(px(28.3), px(14.7)), size(px(800.4), px(450.2)));
        let snapped = snap_rect_to_device_pixels(raw, 2.0);
        assert_eq!(f32::from(snapped.origin.x), 28.5);
        assert_eq!(f32::from(snapped.origin.y), 14.5);
        assert_eq!(f32::from(snapped.size.width), 800.5);
        assert_eq!(f32::from(snapped.size.height), 450.0);

        assert_eq!(quantize_target_width(1400, 1920.0, 1080.0), 1920);
        assert_eq!(quantize_target_width(1980, 1920.0, 1080.0), 1920);
        assert_eq!(quantize_target_width(2400, 1920.0, 1080.0), 2560);
        assert_eq!(quantize_target_width(3200, 1920.0, 1080.0), 3840);
        assert_eq!(quantize_target_width(900, 1080.0, 1920.0), 1080);
    }

    #[test]
    fn zoom_mode_parses_fit_fill_and_clamped_percents() {
        assert_eq!(parse_zoom_mode("fit"), ZoomKind::Fit);
        assert_eq!(parse_zoom_mode("Fill"), ZoomKind::Fill);
        assert_eq!(parse_zoom_mode("50%"), ZoomKind::Scale(0.5));
        assert_eq!(parse_zoom_mode("100"), ZoomKind::Scale(1.0));
        assert_eq!(parse_zoom_mode("200%"), ZoomKind::Scale(2.0));
        assert_eq!(parse_zoom_mode("25"), ZoomKind::Scale(0.5));
        assert_eq!(parse_zoom_mode("800"), ZoomKind::Scale(4.0));
    }

    #[test]
    fn fit_rect_applies_12px_padding_and_preserves_aspect() {
        let container = Bounds::new(point(px(0.0), px(0.0)), size(px(1024.0), px(624.0)));
        let fitted = picture_rect(container, 1920.0, 1080.0, ZoomKind::Fit, (0.0, 0.0));
        // Available is 1000 x 600; 16:9 fits width 1000 -> height 562.5
        assert!((f32::from(fitted.size.width) - 1000.0).abs() < 0.5);
        assert!((f32::from(fitted.size.height) - 562.5).abs() < 0.5);
        assert!((f32::from(fitted.origin.x) - 12.0).abs() < 0.5);
    }

    #[test]
    fn full_page_detection_and_selected_tag_formatting() {
        let root = OutlineNode {
            id: 1,
            parent: None,
            depth: 0,
            kind: "Rect".into(),
            key: None,
            x: 0.0,
            y: 0.0,
            w: 1920.0,
            h: 1080.0,
            props: Value::Null,
        };
        let child = OutlineNode {
            id: 2,
            parent: Some(1),
            depth: 1,
            kind: "Txt".into(),
            key: Some("headline".into()),
            x: 100.0,
            y: 80.0,
            w: 400.0,
            h: 90.0,
            props: Value::Null,
        };
        assert!(is_full_page_node(&root, (1920.0, 1080.0)));
        assert!(!is_full_page_node(&child, (1920.0, 1080.0)));
        assert_eq!(selected_tag_text(&root), "Rect");
        assert_eq!(selected_tag_text(&child), "Txt · headline");
    }

    #[test]
    fn hit_test_prefers_smallest_and_deepest_node() {
        let nodes = vec![
            OutlineNode {
                id: 1,
                parent: None,
                depth: 0,
                kind: "Rect".into(),
                key: Some("root".into()),
                x: 0.0,
                y: 0.0,
                w: 1920.0,
                h: 1080.0,
                props: Value::Null,
            },
            OutlineNode {
                id: 2,
                parent: Some(1),
                depth: 2,
                kind: "Txt".into(),
                key: Some("title".into()),
                x: 100.0,
                y: 100.0,
                w: 400.0,
                h: 120.0,
                props: Value::Null,
            },
        ];
        assert_eq!(hit_test_nodes(&nodes, 150.0, 150.0).map(|n| n.id), Some(2));
        assert_eq!(hit_test_nodes(&nodes, 20.0, 20.0).map(|n| n.id), Some(1));
        assert_eq!(hit_test_nodes(&nodes, -5.0, 20.0).map(|n| n.id), None);
    }

    #[test]
    fn viewport_state_retires_replaced_poster_and_clears_opening_on_frame() {
        let mut st = ViewportState::default();
        assert!(!st.show_boxes);
        assert!(!st.show_ids);
        assert!(!st.opening);

        let p1 = bgra_to_render_image(vec![0; 16], 2, 2).unwrap();
        let p2 = bgra_to_render_image(vec![1; 16], 2, 2).unwrap();
        st.set_opening(true);
        st.set_poster(Some(p1));
        st.set_poster(Some(p2));
        assert_eq!(st.retired_images.len(), 1);
        assert!(st.opening);

        let f1 = bgra_to_render_image(vec![2; 16], 2, 2).unwrap();
        st.set_frame(f1, (2, 2), String::new());
        assert!(!st.opening);
    }

    #[test]
    fn viewport_state_caps_retired_images_when_not_drained_by_paint() {
        let mut st = ViewportState::default();
        let mut images = Vec::new();
        for i in 0..12_u8 {
            let img = bgra_to_render_image(vec![i; 16], 2, 2).unwrap();
            images.push(Arc::clone(&img));
            st.set_frame(img, (2, 2), String::new());
        }
        // Frame 11 is active; frames 0..=10 were retired (11 pushes -> >8 triggers drain to 4).
        assert_eq!(st.retired_images.len(), 6);
        assert!(Arc::ptr_eq(&st.retired_images[0], &images[5]));
        assert!(Arc::ptr_eq(&st.retired_images[5], &images[10]));
    }
}
