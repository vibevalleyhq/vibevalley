//! Zero-flicker GPUI `NativeComponent` (`"vv.dolly-viewport"`) ported from `dolly-studio/src/viewport.rs`.
//!
//! Paints `Arc<gpui::RenderImage>` frames synchronously via `window.paint_image` inside a GPUI
//! `canvas` (eliminating `ImageCache` async decode flashes), backed by GPUI's background executor
//! and a bounded lookahead `PrefetchBuffer` so scrubbing and playback stay rock-solid with
//! interactive zoom & pan.

use std::cell::{Cell, RefCell};
use std::path::Path;
use std::rc::Rc;
use std::sync::{Arc, Mutex};

use gpui::{
    AnyElement, App, BorderStyle, Bounds, BoxShadow, ContentMask, Corners, Hsla, InteractiveElement as _, IntoElement as _, MouseButton, MouseDownEvent,
    MouseMoveEvent, MouseUpEvent, ParentElement as _, Pixels, RenderImage, ScrollEvent, Styled as _, Window, canvas, div, fill, point, px, quad, rgb, size,
    transparent_black,
};
use image::{Frame, RgbaImage};
use nsh_platform_gpui::{ComponentContext, NativeComponent};
use serde_json::Value;
use smallvec::SmallVec;
use v_dolly::core::prefetch::PrefetchBuffer;

pub const DOLLY_VIEWPORT_COMPONENT: &str = "vv.dolly-viewport";

const COLOR_STAGE: u32 = 0x080808;
const MIN_ZOOM_SCALE: f32 = 0.5;
const MAX_ZOOM_SCALE: f32 = 4.0;
const FIT_PADDING_PX: f32 = 20.0;
const STAGE_RADIUS_PX: f32 = 10.0;
const FIT_FRAME_RADIUS_PX: f32 = 8.0;
const MAX_RETIRED_IMAGES: usize = 8;
const KEEP_RETIRED_IMAGES: usize = 4;
const PREVIEW_TARGET_WIDTH: u32 = 1280;
const MAX_CONCURRENT_WORKERS: usize = 2;

fn hsla_rgb(hex: u32, alpha: f32) -> Hsla {
    Hsla::from(rgb(hex)).opacity(alpha)
}

fn white(alpha: f32) -> Hsla {
    hsla_rgb(0xffffff, alpha)
}

fn black(alpha: f32) -> Hsla {
    hsla_rgb(0x000000, alpha)
}

/// Converts packed 32BGRA pixels from Dolly's premultiplied Metal canvas into straight-alpha BGRA for GPUI `RenderImage`.
pub fn bgra_to_render_image(mut bgra: Vec<u8>, width: u32, height: u32) -> Result<Arc<RenderImage>, String> {
    if width == 0 || height == 0 {
        return Err(format!("invalid frame dimensions {width}x{height}"));
    }
    let expected_len = (width as usize)
        .checked_mul(height as usize)
        .and_then(|px| px.checked_mul(4))
        .ok_or_else(|| format!("frame dimensions {width}x{height} overflow byte count"))?;
    if bgra.len() != expected_len {
        return Err(format!(
            "BGRA buffer length mismatch: expected {expected_len} bytes for {width}x{height}, got {}",
            bgra.len()
        ));
    }
    // GPUI's `polychrome_sprite` Metal pipeline blends with `SourceAlpha` rather than `One`.
    // Convert only semi-transparent pixels (`0 < a < 255`) from premultiplied to straight alpha.
    // Keep BGRA channel order untouched — GPUI uploads raw BGRA directly to Metal.
    let (chunks, _) = bgra.as_chunks_mut::<4>();
    for px in chunks {
        let a = px[3];
        if a > 0 && a < 255 {
            let a32 = u32::from(a);
            let half = a32 >> 1;
            px[0] = ((u32::from(px[0]) * 255 + half) / a32).min(255) as u8;
            px[1] = ((u32::from(px[1]) * 255 + half) / a32).min(255) as u8;
            px[2] = ((u32::from(px[2]) * 255 + half) / a32).min(255) as u8;
        }
    }
    let rgba = RgbaImage::from_raw(width, height, bgra).ok_or_else(|| format!("failed to construct RgbaImage for {width}x{height}"))?;
    Ok(Arc::new(RenderImage::new(SmallVec::from_elem(Frame::new(rgba), 1))))
}

#[derive(Debug, Clone, Copy, PartialEq)]
enum ZoomKind {
    Fit,
    Fill,
    Scale(f32),
}

fn parse_zoom_mode(mode: &str) -> ZoomKind {
    match mode.trim().to_ascii_lowercase().as_str() {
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

fn snap_rect_to_device_pixels(rect: Bounds<Pixels>, scale_factor: f32) -> Bounds<Pixels> {
    let sf = scale_factor.max(1.0);
    let snap = |v: Pixels| px((f32::from(v) * sf).round() / sf);
    let min_px = 1.0 / sf;
    Bounds::new(
        point(snap(rect.origin.x), snap(rect.origin.y)),
        size(snap(rect.size.width).max(px(min_px)), snap(rect.size.height).max(px(min_px))),
    )
}

fn clamp_pan(pan: (f32, f32), container: Bounds<Pixels>, picture_w: f32, picture_h: f32) -> (f32, f32) {
    let cw = f32::from(container.size.width).max(1.0);
    let ch = f32::from(container.size.height).max(1.0);
    let max_x = ((picture_w - cw).abs() * 0.5 + picture_w.min(cw) * 0.35).max(40.0);
    let max_y = ((picture_h - ch).abs() * 0.5 + picture_h.min(ch) * 0.35).max(40.0);
    (pan.0.clamp(-max_x, max_x), pan.1.clamp(-max_y, max_y))
}

fn picture_rect(container: Bounds<Pixels>, aspect_w: f32, aspect_h: f32, zoom: ZoomKind, pan: (f32, f32)) -> Bounds<Pixels> {
    let cw = f32::from(container.size.width).max(1.0);
    let ch = f32::from(container.size.height).max(1.0);
    let src_aspect = (aspect_w / aspect_h.max(1.0)).max(0.01);
    match zoom {
        ZoomKind::Fit => {
            let avail_w = (cw - FIT_PADDING_PX * 2.0).max(16.0);
            let avail_h = (ch - FIT_PADDING_PX * 2.0).max(16.0);
            let (dw, dh) = if avail_w / avail_h > src_aspect {
                (avail_h * src_aspect, avail_h)
            } else {
                (avail_w, avail_w / src_aspect)
            };
            Bounds::new(
                point(
                    px(f32::from(container.origin.x) + (cw - dw) * 0.5),
                    px(f32::from(container.origin.y) + (ch - dh) * 0.5),
                ),
                size(px(dw), px(dh)),
            )
        }
        ZoomKind::Fill => {
            let (dw, dh) = if cw / ch > src_aspect { (cw, cw / src_aspect) } else { (ch * src_aspect, ch) };
            Bounds::new(
                point(
                    px(f32::from(container.origin.x) + (cw - dw) * 0.5),
                    px(f32::from(container.origin.y) + (ch - dh) * 0.5),
                ),
                size(px(dw), px(dh)),
            )
        }
        ZoomKind::Scale(scale) => {
            let avail_w = (cw - FIT_PADDING_PX * 2.0).max(16.0);
            let avail_h = (ch - FIT_PADDING_PX * 2.0).max(16.0);
            let (fit_w, fit_h) = if avail_w / avail_h > src_aspect {
                (avail_h * src_aspect, avail_h)
            } else {
                (avail_w, avail_w / src_aspect)
            };
            let dw = fit_w * scale;
            let dh = fit_h * scale;
            let clamped = clamp_pan(pan, container, dw, dh);
            Bounds::new(
                point(
                    px(f32::from(container.origin.x) + (cw - dw) * 0.5 + clamped.0),
                    px(f32::from(container.origin.y) + (ch - dh) * 0.5 + clamped.1),
                ),
                size(px(dw), px(dh)),
            )
        }
    }
}

#[derive(Clone)]
struct CachedFrame {
    image: Arc<RenderImage>,
    width: u32,
    height: u32,
}

struct SharedViewport {
    alive: bool,
    active: bool,
    project_root: String,
    revision: u32,
    fps: f64,
    playing: bool,
    current_frame: i64,
    in_flight_workers: usize,
    displayed: Option<CachedFrame>,
    retired: Vec<Arc<RenderImage>>,
    prefetch: PrefetchBuffer<CachedFrame>,
}

impl SharedViewport {
    fn allowed_window(&self) -> Vec<i64> {
        let cur = self.current_frame.max(0);
        if self.playing {
            vec![cur, cur + 1, cur + 2, cur + 3, cur + 4]
        } else {
            let mut out = vec![cur, cur + 1];
            if cur > 0 {
                out.push(cur - 1);
            }
            out
        }
    }

    fn set_displayed(&mut self, next: CachedFrame) {
        if let Some(prev) = self.displayed.replace(next) {
            self.retired.push(prev.image);
        }
    }
}

struct WorkerShared {
    state: Mutex<SharedViewport>,
    redraw_cx: ComponentContext,
}

fn drain_prefetch_on_executor(shared: Arc<WorkerShared>) {
    struct WorkerGuard(Arc<WorkerShared>);
    impl Drop for WorkerGuard {
        fn drop(&mut self) {
            let mut guard = self.0.state.lock().unwrap_or_else(|e| e.into_inner());
            guard.in_flight_workers = guard.in_flight_workers.saturating_sub(1);
        }
    }
    let _worker_guard = WorkerGuard(Arc::clone(&shared));

    loop {
        let next_job = {
            let mut guard = shared.state.lock().unwrap_or_else(|e| e.into_inner());
            if !guard.alive || !guard.active || guard.project_root.trim().is_empty() {
                return;
            }
            let allowed = guard.allowed_window();
            guard.prefetch.trim(&allowed);
            guard
                .prefetch
                .claim_next(&allowed)
                .map(|(frame_idx, gen_id)| (guard.project_root.clone(), frame_idx, gen_id))
        };

        let Some((root, frame_idx, gen_id)) = next_job else {
            return;
        };

        let rendered = v_dolly::engine::shared_dolly_engine(Some(Path::new(&root)))
            .and_then(|engine| engine.preview_frame(&root, Some(frame_idx), None, Some(PREVIEW_TARGET_WIDTH), &[]))
            .and_then(|raw| {
                let w = raw.width;
                let h = raw.height;
                let image = bgra_to_render_image(raw.bgra, w, h)?;
                Ok(CachedFrame { image, width: w, height: h })
            });

        let mut should_redraw = false;
        {
            let mut guard = shared.state.lock().unwrap_or_else(|e| e.into_inner());
            match rendered {
                Ok(frame) => {
                    let allowed = guard.allowed_window();
                    let stored = guard.prefetch.store(frame.clone(), frame_idx, gen_id, &allowed);
                    if stored && (frame_idx == guard.current_frame || guard.displayed.is_none()) {
                        guard.set_displayed(frame);
                        should_redraw = true;
                    }
                }
                Err(_) => {
                    guard.prefetch.unclaim(frame_idx, gen_id);
                    return;
                }
            }
        }
        if should_redraw {
            shared.redraw_cx.redraw();
        }
    }
}

#[derive(Clone, Copy)]
struct DragPanState {
    start_mouse: (f32, f32),
    start_pan: (f32, f32),
}

/// First-class zero-flicker GPUI `NativeComponent` rendering real Dolly Metal BGRA frames.
pub struct DollyViewportComponent {
    shared: Arc<WorkerShared>,
    zoom_mode: Rc<RefCell<String>>,
    wheel_zoom: Rc<Cell<Option<f32>>>,
    pan: Rc<RefCell<(f32, f32)>>,
    drag: Rc<RefCell<Option<DragPanState>>>,
    last_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    time_secs: f64,
}

impl DollyViewportComponent {
    pub fn new(cx: ComponentContext) -> Self {
        let shared = Arc::new(WorkerShared {
            state: Mutex::new(SharedViewport {
                alive: true,
                active: true,
                project_root: String::new(),
                revision: 0,
                fps: 60.0,
                playing: false,
                current_frame: 0,
                in_flight_workers: 0,
                displayed: None,
                retired: Vec::new(),
                prefetch: PrefetchBuffer::new(),
            }),
            redraw_cx: cx,
        });

        Self {
            shared,
            zoom_mode: Rc::new(RefCell::new("fit".to_owned())),
            wheel_zoom: Rc::new(Cell::new(None)),
            pan: Rc::new(RefCell::new((0.0, 0.0))),
            drag: Rc::new(RefCell::new(None)),
            last_bounds: Rc::new(Cell::new(None)),
            time_secs: 0.0,
        }
    }

    fn effective_zoom(mode: &str, wheel: Option<f32>) -> ZoomKind {
        if let Some(scale) = wheel {
            ZoomKind::Scale(scale.clamp(MIN_ZOOM_SCALE, MAX_ZOOM_SCALE))
        } else {
            parse_zoom_mode(mode)
        }
    }

    fn pump_workers(&self, cx: &App) {
        let spawn_count = {
            let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
            if !guard.alive || !guard.active || guard.project_root.trim().is_empty() {
                return;
            }
            let allowed = guard.allowed_window();
            guard.prefetch.trim(&allowed);
            if guard.prefetch.next_missing(&allowed).is_none() {
                return;
            }
            let desired = if guard.playing { MAX_CONCURRENT_WORKERS } else { 1 };
            let to_spawn = desired.saturating_sub(guard.in_flight_workers);
            guard.in_flight_workers += to_spawn;
            to_spawn
        };

        for _ in 0..spawn_count {
            let worker_shared = Arc::clone(&self.shared);
            cx.background_executor()
                .spawn(async move {
                    drain_prefetch_on_executor(worker_shared);
                })
                .detach();
        }
    }

    fn sync_target_frame(&mut self, cx: &App) {
        {
            let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
            let next_frame = (self.time_secs.max(0.0) * guard.fps.max(1.0)).round() as i64;
            if guard.current_frame != next_frame {
                guard.current_frame = next_frame;
                if let Some(hit) = guard.prefetch.get(next_frame).cloned() {
                    guard.set_displayed(hit);
                }
            }
        }
        self.pump_workers(cx);
    }
}

impl Drop for DollyViewportComponent {
    fn drop(&mut self) {
        let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
        guard.alive = false;
    }
}

impl NativeComponent for DollyViewportComponent {
    fn render(&mut self, window: &mut Window, cx: &mut App) -> Option<AnyElement> {
        let (active, display_frame, to_drop) = {
            let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
            let mut drop_list = Vec::new();
            if guard.retired.len() > MAX_RETIRED_IMAGES {
                let drain_count = guard.retired.len().saturating_sub(KEEP_RETIRED_IMAGES);
                drop_list.extend(guard.retired.drain(..drain_count));
            }
            (guard.active, guard.displayed.clone(), drop_list)
        };

        for old_img in to_drop {
            cx.drop_image(old_img, Some(window));
        }

        if !active {
            return None;
        }

        let scale_factor = window.scale_factor();
        let zoom_kind = Self::effective_zoom(&self.zoom_mode.borrow(), self.wheel_zoom.get());
        let pan = *self.pan.borrow();

        let last_bounds_prepaint = Rc::clone(&self.last_bounds);
        let last_bounds_down = Rc::clone(&self.last_bounds);
        let last_bounds_move = Rc::clone(&self.last_bounds);
        let last_bounds_scroll = Rc::clone(&self.last_bounds);
        let drag_down = Rc::clone(&self.drag);
        let drag_move = Rc::clone(&self.drag);
        let drag_up = Rc::clone(&self.drag);
        let pan_down = Rc::clone(&self.pan);
        let pan_move = Rc::clone(&self.pan);
        let pan_reset = Rc::clone(&self.pan);
        let pan_scroll = Rc::clone(&self.pan);
        let zoom_mode_move = Rc::clone(&self.zoom_mode);
        let zoom_mode_scroll = Rc::clone(&self.zoom_mode);
        let wheel_zoom_move = Rc::clone(&self.wheel_zoom);
        let wheel_zoom_reset = Rc::clone(&self.wheel_zoom);
        let wheel_zoom_scroll = Rc::clone(&self.wheel_zoom);

        let frame_aspect = display_frame
            .as_ref()
            .map_or((1920.0_f32, 1080.0_f32), |f| (f.width.max(1) as f32, f.height.max(1) as f32));

        Some(
            div()
                .id("vv-dolly-viewport")
                .size_full()
                .overflow_hidden()
                .relative()
                .rounded(px(STAGE_RADIUS_PX))
                .bg(rgb(COLOR_STAGE))
                .border_1()
                .border_color(white(0.08))
                .on_mouse_down(MouseButton::Left, move |ev: &MouseDownEvent, window, _cx| {
                    if ev.click_count >= 2 {
                        wheel_zoom_reset.set(None);
                        *pan_reset.borrow_mut() = (0.0, 0.0);
                        window.refresh();
                        return;
                    }
                    if last_bounds_down.get().is_none() {
                        return;
                    }
                    *drag_down.borrow_mut() = Some(DragPanState {
                        start_mouse: (f32::from(ev.position.x), f32::from(ev.position.y)),
                        start_pan: *pan_down.borrow(),
                    });
                })
                .on_mouse_move(move |ev: &MouseMoveEvent, window, _cx| {
                    if !matches!(ev.pressed_button, Some(MouseButton::Left)) {
                        return;
                    }
                    let Some(drag) = *drag_move.borrow() else {
                        return;
                    };
                    let zoom = Self::effective_zoom(&zoom_mode_move.borrow(), wheel_zoom_move.get());
                    let ZoomKind::Scale(scale) = zoom else {
                        return;
                    };
                    let Some(bounds) = last_bounds_move.get() else {
                        return;
                    };
                    let dx = f32::from(ev.position.x) - drag.start_mouse.0;
                    let dy = f32::from(ev.position.y) - drag.start_mouse.1;
                    let rect = picture_rect(bounds, frame_aspect.0, frame_aspect.1, ZoomKind::Scale(scale), (0.0, 0.0));
                    let clamped = clamp_pan(
                        (drag.start_pan.0 + dx, drag.start_pan.1 + dy),
                        bounds,
                        f32::from(rect.size.width),
                        f32::from(rect.size.height),
                    );
                    *pan_move.borrow_mut() = clamped;
                    window.refresh();
                })
                .on_mouse_up(MouseButton::Left, move |_: &MouseUpEvent, _window, _cx| {
                    *drag_up.borrow_mut() = None;
                })
                .on_scroll(move |ev: &ScrollEvent, window, cx| {
                    let Some(bounds) = last_bounds_scroll.get() else {
                        return;
                    };
                    let dy = f32::from(ev.delta.pixel_delta(px(24.0)).y);
                    if dy.abs() < 0.05 {
                        return;
                    }
                    cx.stop_propagation();
                    let cur_zoom = Self::effective_zoom(&zoom_mode_scroll.borrow(), wheel_zoom_scroll.get());
                    let cur_scale = match cur_zoom {
                        ZoomKind::Scale(s) => s,
                        ZoomKind::Fit | ZoomKind::Fill => 1.0,
                    };
                    let factor = (dy * 0.003).exp().clamp(0.75, 1.35);
                    let next_scale = (cur_scale * factor).clamp(MIN_ZOOM_SCALE, MAX_ZOOM_SCALE);
                    wheel_zoom_scroll.set(Some(next_scale));
                    let rect = picture_rect(bounds, frame_aspect.0, frame_aspect.1, ZoomKind::Scale(next_scale), (0.0, 0.0));
                    let cur_pan = *pan_scroll.borrow();
                    *pan_scroll.borrow_mut() = clamp_pan(cur_pan, bounds, f32::from(rect.size.width), f32::from(rect.size.height));
                    window.refresh();
                })
                .child(
                    canvas(
                        move |bounds, _window, _cx| {
                            last_bounds_prepaint.set(Some(bounds));
                            bounds
                        },
                        move |bounds, _, window, _cx| {
                            window.paint_quad(fill(bounds, rgb(COLOR_STAGE)));
                            let raw_rect = picture_rect(bounds, frame_aspect.0, frame_aspect.1, zoom_kind, pan);
                            let rect = snap_rect_to_device_pixels(raw_rect, scale_factor);
                            let frame_corners = match zoom_kind {
                                ZoomKind::Fit => Corners::all(px(FIT_FRAME_RADIUS_PX)),
                                ZoomKind::Fill | ZoomKind::Scale(_) => Corners::default(),
                            };

                            window.with_content_mask(Some(ContentMask { bounds }), |window| {
                                if !matches!(zoom_kind, ZoomKind::Fill) {
                                    window.paint_drop_shadows(rect, frame_corners, &[BoxShadow::new(px(0.0), px(10.0), black(0.5)).blur_radius(px(24.0))]);
                                }
                                window.paint_quad(quad(rect, frame_corners, rgb(0x040404), px(0.0), transparent_black(), BorderStyle::Solid));
                                if let Some(ref frame) = display_frame {
                                    let _ = window.paint_image(rect, rect, frame_corners, Arc::clone(&frame.image), 0, false);
                                }
                                if !matches!(zoom_kind, ZoomKind::Fill) {
                                    window.paint_quad(quad(rect, frame_corners, transparent_black(), px(1.0), white(0.14), BorderStyle::Solid));
                                }
                            });
                        },
                    )
                    .size_full(),
                )
                .into_any_element(),
        )
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, _window: &mut Window, cx: &mut App) {
        match name {
            "active" => {
                let next = value.and_then(Value::as_bool).unwrap_or(true);
                let changed = {
                    let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
                    if guard.active != next {
                        guard.active = next;
                        true
                    } else {
                        false
                    }
                };
                if changed {
                    self.pump_workers(cx);
                    self.shared.redraw_cx.redraw();
                }
            }
            "projectRoot" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                let changed = {
                    let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
                    if guard.project_root != next {
                        guard.project_root.clear();
                        guard.project_root.push_str(next);
                        if let Some(prev) = guard.displayed.take() {
                            guard.retired.push(prev.image);
                        }
                        guard.prefetch.invalidate();
                        guard.current_frame = (self.time_secs.max(0.0) * guard.fps.max(1.0)).round() as i64;
                        true
                    } else {
                        false
                    }
                };
                if changed {
                    self.pump_workers(cx);
                    self.shared.redraw_cx.redraw();
                }
            }
            "revision" => {
                let next = value.and_then(Value::as_u64).unwrap_or(0) as u32;
                let changed = {
                    let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
                    if guard.revision != next {
                        guard.revision = next;
                        guard.prefetch.invalidate();
                        true
                    } else {
                        false
                    }
                };
                if changed {
                    self.pump_workers(cx);
                }
            }
            "fps" => {
                let next = value.and_then(Value::as_f64).filter(|v| v.is_finite() && *v > 0.0).unwrap_or(60.0);
                {
                    let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
                    if (guard.fps - next).abs() > 1e-4 {
                        guard.fps = next;
                        guard.prefetch.invalidate();
                    }
                }
                self.sync_target_frame(cx);
            }
            "playing" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                let changed = {
                    let mut guard = self.shared.state.lock().unwrap_or_else(|e| e.into_inner());
                    if guard.playing != next {
                        guard.playing = next;
                        true
                    } else {
                        false
                    }
                };
                if changed {
                    self.pump_workers(cx);
                }
            }
            "timeSecs" => {
                let next = value.and_then(Value::as_f64).filter(|v| v.is_finite()).unwrap_or(0.0).max(0.0);
                if (self.time_secs - next).abs() > 1e-5 {
                    self.time_secs = next;
                    self.sync_target_frame(cx);
                    self.shared.redraw_cx.redraw();
                }
            }
            "zoomMode" => {
                let next = value.and_then(Value::as_str).unwrap_or("fit");
                if self.zoom_mode.borrow().as_str() != next {
                    *self.zoom_mode.borrow_mut() = next.to_owned();
                    self.wheel_zoom.set(None);
                    *self.pan.borrow_mut() = (0.0, 0.0);
                    self.shared.redraw_cx.redraw();
                }
            }
            _ => {}
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bgra_to_render_image_keeps_bgra_order_and_unpremultiplies_semi_alpha() {
        let pixels = vec![10, 20, 30, 255, 50, 100, 25, 128];
        let img = bgra_to_render_image(pixels, 2, 1).expect("valid 2x1 BGRA");
        assert_eq!(img.as_bytes(0), Some([10, 20, 30, 255, 100, 199, 50, 128].as_slice()));
        assert!(bgra_to_render_image(vec![0; 4], 0, 1).is_err());
        assert!(bgra_to_render_image(vec![0; 3], 1, 1).is_err());
    }
}
