//! Native `VvMotionStage` GPUI/`nsh` component backed directly by `v-dolly`.
//!
//! Supports two pure-native rendering paths with zero WebView and zero HTML:
//! 1. Standalone Dolly JSON specs & sandboxed QuickJS-JIT `@dolly/2d` scripts rendered to SVG via
//!    `ImageSrc::svg_markup`.
//! 2. Full Dolly TSX motion projects (`project.tsx` + Metal GPU + 3D + custom MSL shaders + CoreText,
//!    such as `P932-asset-code`) rendered off-thread via `v_dolly::engine::DollyEngine` straight into
//!    `ImageSrc::rgba` pixel buffers with a bounded 96 MiB LRU frame cache.

use std::fmt;
use std::path::Path;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use nsh_core::element::ImageSrc;
use nsh_core::prelude::*;
use v_cache::{digest_hash, digest_key};
use v_dolly::engine::{bgra_premul_to_straight_rgba, shared_dolly_engine};
use v_dolly::{DollyRuntimeLimits, evaluate_dolly_script, inspect_dolly_source, render_dolly_poster_svg};

use crate::highlight::run_offloaded;
use crate::theme::AdaptiveUi;

const MOTION_STAGE_CACHE_CAPACITY: usize = 96;
const MOTION_STAGE_CACHE_MAX_BYTES: usize = 2048 * 1024;

const METAL_FRAME_CACHE_CAPACITY: usize = 48;
const METAL_FRAME_CACHE_MAX_BYTES: usize = 96 * 1024 * 1024;

/// Errors returned when evaluating or rendering a Dolly motion stage frame.
#[derive(Debug, Clone)]
pub enum MotionStageError {
    /// Dolly script evaluation or Metal preview engine returned an error.
    Engine(v_dolly::DollyError),
}

impl fmt::Display for MotionStageError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Engine(err) => fmt::Display::fmt(err, f),
        }
    }
}

impl std::error::Error for MotionStageError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Engine(err) => Some(err),
        }
    }
}

impl From<v_dolly::DollyError> for MotionStageError {
    fn from(err: v_dolly::DollyError) -> Self {
        Self::Engine(err)
    }
}

/// Rendered deterministic motion stage frame from `v-dolly`.
#[derive(Debug, Clone, PartialEq)]
pub struct RenderedMotionStage {
    pub svg: String,
    pub width: f32,
    pub height: f32,
    pub duration_secs: f64,
    pub time_secs: f64,
    pub node_count: usize,
    pub sha256: String,
}

static NEXT_METAL_FRAME_ID: AtomicU64 = AtomicU64::new(1);

/// Rendered Metal RGBA8 frame from `v_dolly::engine::DollyEngine`.
#[derive(Debug, Clone)]
struct RenderedMetalFrame {
    id: u64,
    project_root: String,
    width: u32,
    height: u32,
    rgba: Arc<[u8]>,
}

impl PartialEq for RenderedMetalFrame {
    fn eq(&self, other: &Self) -> bool {
        self.id == other.id
    }
}

/// Typed validation and inspection summary returned to TSX by `VvRichExport::inspect_dolly`.
#[derive(Debug, Clone, PartialEq, JsObject)]
pub struct VvMotionInspectResult {
    /// Whether the Dolly source parsed and rendered cleanly.
    pub ok: bool,
    /// Resolved scene duration in seconds.
    pub duration_secs: f64,
    /// Intrinsic stage width in points.
    pub width: f32,
    /// Intrinsic stage height in points.
    pub height: f32,
    /// Total node count evaluated in the scene tree.
    pub node_count: u32,
    /// Human-readable validation or runtime error when `ok` is `false`.
    pub error: Option<SharedString>,
}

#[derive(Debug, Clone, PartialEq, Eq, Hash)]
struct MotionStageCacheKey {
    dark: bool,
    time_ms: i64,
    src_len: usize,
    src_sha256: [u8; 32],
}

#[derive(Debug, Clone, PartialEq, Eq, Hash)]
struct MetalFrameCacheKey {
    root_len: usize,
    root_sha256: [u8; 32],
    revision: u32,
    preview_width: u32,
    time_60ths: i64,
}

fn motion_stage_entry_bytes(out: &RenderedMotionStage) -> usize {
    out.svg.len() + out.sha256.len() + 96
}

fn metal_frame_entry_bytes(out: &RenderedMetalFrame) -> usize {
    out.rgba.len() + out.project_root.len() + 64
}

v_cache::define_byte_cache! {
    cache: motion_stage_cache(MotionStageCacheKey, Arc<RenderedMotionStage>, MOTION_STAGE_CACHE_CAPACITY, MOTION_STAGE_CACHE_MAX_BYTES),
    stats: motion_stage_cache_stats,
    byte_stats: motion_stage_cache_byte_stats,
    clear: clear_svg_motion_stage_cache,
}

v_cache::define_byte_cache! {
    cache: metal_frame_cache(MetalFrameCacheKey, Arc<RenderedMetalFrame>, METAL_FRAME_CACHE_CAPACITY, METAL_FRAME_CACHE_MAX_BYTES),
    stats: metal_frame_cache_stats,
    byte_stats: metal_frame_cache_byte_stats,
    clear: clear_metal_frame_cache,
}

/// Clears both SVG and Metal RGBA Dolly motion stage caches.
pub fn clear_motion_stage_cache() {
    clear_svg_motion_stage_cache();
    clear_metal_frame_cache();
}

fn motion_stage_hash(src_len: usize, src_sha256: &[u8; 32], time_ms: i64, dark: bool) -> u64 {
    digest_hash(src_len, src_sha256) ^ (time_ms as u64).rotate_left(17) ^ u64::from(dark)
}

fn metal_frame_hash(root_len: usize, root_sha256: &[u8; 32], revision: u32, preview_width: u32, time_60ths: i64) -> u64 {
    digest_hash(root_len, root_sha256) ^ (time_60ths as u64).rotate_left(13) ^ (u64::from(revision)).rotate_left(29) ^ u64::from(preview_width)
}

fn cached_metal_frame(root: &str, revision: u32, preview_width: u32, time_secs: f64) -> Option<Arc<RenderedMetalFrame>> {
    let clamped_t = if time_secs.is_finite() { time_secs.max(0.0) } else { 0.0 };
    let time_60ths = (clamped_t * 60.0).round() as i64;
    let (root_len, root_sha256) = digest_key(root);
    let hash = metal_frame_hash(root_len, &root_sha256, revision, preview_width, time_60ths);
    metal_frame_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| {
        k.root_len == root_len && k.root_sha256 == root_sha256 && k.revision == revision && k.preview_width == preview_width && k.time_60ths == time_60ths
    })
}

fn render_metal_frame_sync(root: &str, revision: u32, preview_width: u32, time_secs: f64) -> Result<Arc<RenderedMetalFrame>, MotionStageError> {
    if let Some(hit) = cached_metal_frame(root, revision, preview_width, time_secs) {
        return Ok(hit);
    }
    let clamped_t = if time_secs.is_finite() { time_secs.max(0.0) } else { 0.0 };
    let time_60ths = (clamped_t * 60.0).round() as i64;
    let snapped_t = time_60ths as f64 / 60.0;

    let engine = shared_dolly_engine(Some(Path::new(root)))?;
    let raw = engine.preview_frame(root, None, Some(snapped_t), Some(preview_width), &[])?;
    let rgba: Arc<[u8]> = bgra_premul_to_straight_rgba(raw.bgra).into();
    let frame = Arc::new(RenderedMetalFrame {
        id: NEXT_METAL_FRAME_ID.fetch_add(1, Ordering::Relaxed),
        project_root: root.to_owned(),
        width: raw.width.max(1),
        height: raw.height.max(1),
        rgba,
    });

    let bytes = metal_frame_entry_bytes(&frame);
    let (root_len, root_sha256) = digest_key(root);
    let hash = metal_frame_hash(root_len, &root_sha256, revision, preview_width, time_60ths);
    let key = MetalFrameCacheKey {
        root_len,
        root_sha256,
        revision,
        preview_width,
        time_60ths,
    };
    metal_frame_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .insert_by(hash, key, Arc::clone(&frame), bytes, |k| {
            k.root_len == root_len && k.root_sha256 == root_sha256 && k.revision == revision && k.preview_width == preview_width && k.time_60ths == time_60ths
        });
    Ok(frame)
}

/// Looks up a previously rendered Dolly motion frame without re-evaluating the scene.
pub fn cached_render_motion_stage(source: &str, time_secs: f64, dark: bool) -> Option<RenderedMotionStage> {
    let time_ms = (time_secs.max(0.0) * 1000.0).round() as i64;
    let (src_len, src_sha256) = digest_key(source);
    let hash = motion_stage_hash(src_len, &src_sha256, time_ms, dark);
    motion_stage_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .get_by(hash, |k| {
            k.dark == dark && k.time_ms == time_ms && k.src_len == src_len && k.src_sha256 == src_sha256
        })
        .map(|arc| (*arc).clone())
}

/// Evaluates and caches a deterministic Dolly motion frame (JSON spec or QuickJS-JIT script).
pub fn render_motion_stage(source: &str, time_secs: f64, dark: bool) -> Result<RenderedMotionStage, MotionStageError> {
    let clamped_t = if time_secs.is_finite() { time_secs.max(0.0) } else { 0.0 };
    let time_ms = (clamped_t * 1000.0).round() as i64;
    let (src_len, src_sha256) = digest_key(source);
    let hash = motion_stage_hash(src_len, &src_sha256, time_ms, dark);

    if let Some(cached) = motion_stage_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| {
        k.dark == dark && k.time_ms == time_ms && k.src_len == src_len && k.src_sha256 == src_sha256
    }) {
        return Ok((*cached).clone());
    }

    let rendered = match evaluate_dolly_script(source, clamped_t, dark, DollyRuntimeLimits::default()) {
        Ok(eval) => RenderedMotionStage {
            svg: eval.svg,
            width: (eval.width as f32).max(1.0),
            height: (eval.height as f32).max(1.0),
            duration_secs: eval.duration_secs,
            time_secs: eval.time_secs,
            node_count: eval.node_count,
            sha256: eval.sha256,
        },
        Err(script_err) => {
            if let Ok(svg) = render_dolly_poster_svg(source, Some(clamped_t), dark)
                && let Ok(meta) = inspect_dolly_source(source, Some(clamped_t), dark)
            {
                RenderedMotionStage {
                    svg,
                    width: (meta.width as f32).max(1.0),
                    height: (meta.height as f32).max(1.0),
                    duration_secs: meta.duration_secs,
                    time_secs: clamped_t,
                    node_count: meta.node_count,
                    sha256: meta.poster_sha256,
                }
            } else {
                return Err(MotionStageError::from(script_err));
            }
        }
    };

    let bytes = motion_stage_entry_bytes(&rendered);
    let arc = Arc::new(rendered.clone());
    let key = MotionStageCacheKey {
        dark,
        time_ms,
        src_len,
        src_sha256,
    };
    motion_stage_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .insert_by(hash, key, arc, bytes, |k| {
            k.dark == dark && k.time_ms == time_ms && k.src_len == src_len && k.src_sha256 == src_sha256
        });
    Ok(rendered)
}

/// Validates and inspects a Dolly source via pure-Rust `v-dolly`.
pub fn inspect_motion_stage(source: &str, time_secs: f64, dark: bool) -> VvMotionInspectResult {
    match render_motion_stage(source, time_secs, dark) {
        Ok(frame) => VvMotionInspectResult {
            ok: true,
            duration_secs: frame.duration_secs,
            width: frame.width,
            height: frame.height,
            node_count: frame.node_count as u32,
            error: None,
        },
        Err(err) => VvMotionInspectResult {
            ok: false,
            duration_secs: 3.0,
            width: 640.0,
            height: 220.0,
            node_count: 0,
            error: Some(SharedString::from(err.to_string())),
        },
    }
}

/// Props of [`VvMotionStage`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvMotionStageProps {
    /// Dolly 2D JSON spec or sandboxed QuickJS-JIT `@dolly/2d` script source.
    #[prop(default)]
    pub source: Prop<SharedString>,
    /// Optional local Dolly TSX project directory rendered via native Metal `DollyEngine` (`project.tsx`).
    #[prop(default)]
    pub project_root: Prop<Option<SharedString>>,
    /// Monotonic revision bumped after saving TSX files to invalidate Metal frame cache.
    #[prop(default = 0u32)]
    pub revision: Prop<u32>,
    /// Preview raster width in pixels for Metal `DollyEngine` frames (default 960).
    #[prop(default = 960u32)]
    pub preview_width: Prop<u32>,
    /// Evaluation timestamp in seconds (default 0.0).
    #[prop(default = 0.0)]
    pub time_secs: Prop<f64>,
    /// Target viewport height in points (default 240.0).
    #[prop(default = 240.0)]
    pub height: Prop<f32>,
}

/// Native GPUI/`nsh` component rendering `v-dolly` motion scenes (both pure-Rust SVG and Metal `DollyEngine` RGBA) without any WebView.
#[component]
pub fn VvMotionStage(props: VvMotionStageProps) -> impl IntoElement {
    let metal_frame: Signal<Option<Arc<RenderedMetalFrame>>> = signal(None);
    let metal_error: Signal<Option<SharedString>> = signal(None);
    let generation = signal(0u64);
    let latest_gen = Arc::new(AtomicU64::new(0));

    let effect_latest_gen = Arc::clone(&latest_gen);
    effect(move || {
        let root_opt = props.project_root.get();
        let Some(root) = root_opt.filter(|s| !s.trim().is_empty()) else {
            return;
        };
        let t = props.time_secs.get();
        let rev = props.revision.get();
        let pw = props.preview_width.get().clamp(320, 1920);
        let root_str = root.as_str();

        let next_gen = generation.get_untracked().wrapping_add(1);
        generation.set(next_gen);
        effect_latest_gen.store(next_gen, Ordering::Release);

        if let Some(hit) = cached_metal_frame(root_str, rev, pw, t) {
            metal_error.set(None);
            metal_frame.set(Some(hit));
            return;
        }

        // Clear stale frame when switching to a different project directory.
        if metal_frame.with_untracked(|cur| cur.as_ref().is_some_and(|f| f.project_root != root_str)) {
            metal_frame.set(None);
        }

        let root_owned = root.to_string();
        let job_latest_gen = Arc::clone(&effect_latest_gen);
        spawn(async move {
            let rendered = run_offloaded(move || {
                // Skip starting stale work if a newer seek arrived before worker pickup.
                (job_latest_gen.load(Ordering::Acquire) == next_gen).then(|| render_metal_frame_sync(&root_owned, rev, pw, t))
            })
            .await;

            if let Some(res) = rendered {
                match res {
                    Ok(frame) => {
                        let current_root = props.project_root.get_untracked();
                        if current_root.as_deref() == Some(frame.project_root.as_str()) {
                            metal_error.set(None);
                            metal_frame.set(Some(frame));
                        }
                    }
                    Err(err) => {
                        if generation.get_untracked() == next_gen {
                            metal_error.set(Some(SharedString::from(err.to_string())));
                        }
                    }
                }
            }
        });
    });

    view()
        .test_id("motion-stage")
        .w(relative(1.0))
        .flex_row()
        .items_center()
        .justify_center()
        .child(dynamic(move || {
            let raw_h = props.height.get();
            let max_h = if raw_h.is_finite() { raw_h.clamp(64.0, 720.0) } else { 240.0 };

            if let Some(root) = props.project_root.get().filter(|s| !s.trim().is_empty()) {
                if let Some(frame) = metal_frame.get().filter(|f| f.project_root == root.as_str()) {
                    let fw = frame.width as f32;
                    let fh = frame.height as f32;
                    let scale = max_h / fh.max(1.0);
                    let w = (fw * scale).max(1.0);
                    let h = max_h;
                    let src = ImageSrc::rgba(frame.width, frame.height, Arc::clone(&frame.rgba)).size(Size::new(px(w), px(h)));
                    return view()
                        .w(relative(1.0))
                        .h(px(max_h))
                        .flex_row()
                        .items_center()
                        .justify_center()
                        .child(
                            image(src)
                                .test_id("motion-stage-image")
                                .role(AccessibilityRole::Image)
                                .accessible(true)
                                .label(SharedString::from("Dolly Metal Stage"))
                                .w(px(w))
                                .h(px(h))
                                .object_fit(ResizeMode::Contain),
                        )
                        .into_element();
                }
                if let Some(err) = metal_error.get() {
                    return view()
                        .test_id("motion-stage-error")
                        .w(relative(1.0))
                        .min_h(px(96.0))
                        .p(px(12.0))
                        .rounded_md()
                        .border_1()
                        .border_color(AdaptiveUi::LINE)
                        .bg(AdaptiveUi::SIDE)
                        .flex_col()
                        .justify_center()
                        .child(text(format!("Dolly Metal error: {err}")).text_size(px(12.0)).text_color(AdaptiveUi::MUTED))
                        .into_element();
                }
                return view()
                    .test_id("motion-stage-loading")
                    .w(relative(1.0))
                    .h(px(max_h))
                    .flex_row()
                    .items_center()
                    .justify_center()
                    .child(text("Rendering Dolly Metal frame…").text_size(px(12.0)).text_color(AdaptiveUi::MUTED))
                    .into_element();
            }

            let source = props.source.get();
            let t = props.time_secs.get();
            let is_dark = dark();

            match render_motion_stage(source.as_str(), t, is_dark) {
                Ok(frame) => {
                    let scale = if frame.height > max_h { max_h / frame.height } else { 1.0 };
                    let w = (frame.width * scale).max(1.0);
                    let h = (frame.height * scale).max(1.0);
                    let src = ImageSrc::svg_markup(&frame.svg).size(Size::new(px(w), px(h)));
                    view()
                        .w(relative(1.0))
                        .h(px(max_h))
                        .flex_row()
                        .items_center()
                        .justify_center()
                        .child(
                            image(src)
                                .test_id("motion-stage-image")
                                .role(AccessibilityRole::Image)
                                .accessible(true)
                                .label(SharedString::from("Dolly 2D Motion"))
                                .w(px(w))
                                .h(px(h)),
                        )
                        .into_element()
                }
                Err(err) => view()
                    .test_id("motion-stage-error")
                    .w(relative(1.0))
                    .min_h(px(96.0))
                    .p(px(12.0))
                    .rounded_md()
                    .border_1()
                    .border_color(AdaptiveUi::LINE)
                    .bg(AdaptiveUi::SIDE)
                    .flex_col()
                    .justify_center()
                    .child(text(format!("Dolly render error: {err}")).text_size(px(12.0)).text_color(AdaptiveUi::MUTED))
                    .into_element(),
            }
        }))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn renders_and_caches_dolly_json_and_script() {
        clear_motion_stage_cache();
        let json = r##"{"width":320,"height":160,"duration":2.0,"root":{"kind":"rect","id":"box","width":120,"height":60,"fill":"#c96442"}}"##;
        let first = render_motion_stage(json, 0.5, false).expect("render json");
        assert!(first.svg.contains("<svg"));
        assert_eq!(first.node_count, 1);

        let cached = cached_render_motion_stage(json, 0.5, false).expect("cache hit");
        assert_eq!(cached.sha256, first.sha256);

        let script = r##"
            function scene(t) {
                return {
                    width: 480,
                    height: 240,
                    duration: 3.0,
                    root: { kind: "circle", id: "dot", radius: 24 + t * 10, fill: "#3878a8" }
                };
            }
        "##;
        let js_frame = render_motion_stage(script, 1.0, true).expect("render js");
        assert!(js_frame.svg.contains("<circle"));
        assert_eq!(js_frame.width, 480.0);
        assert_eq!(js_frame.height, 240.0);
        assert!(inspect_motion_stage(script, 0.0, false).ok);
        assert!(!inspect_motion_stage("{ invalid json", 0.0, false).ok);
    }
}
