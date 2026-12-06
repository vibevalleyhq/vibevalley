//! Native `VvMotionStage` GPUI/`nsh` component backed directly by `v-dolly`.
//!
//! Evaluates Dolly JSON specs and sandboxed QuickJS-JIT `@dolly/2d` scripts deterministically in
//! pure Rust at `time_secs`, caches rendered SVG frames in a bounded byte-weighted LRU cache, and
//! rasterizes directly via GPUI `ImageSrc::svg_markup` with zero WebView and zero HTML.

use std::sync::Arc;

use nsh_core::element::ImageSrc;
use nsh_core::prelude::*;
use v_cache::{digest_hash, digest_key};
use v_dolly::{DollyRuntimeLimits, evaluate_dolly_script, inspect_dolly_source, render_dolly_poster_svg};

use crate::theme::AdaptiveUi;

const MOTION_STAGE_CACHE_CAPACITY: usize = 96;
const MOTION_STAGE_CACHE_MAX_BYTES: usize = 2048 * 1024;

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

fn motion_stage_entry_bytes(out: &RenderedMotionStage) -> usize {
    out.svg.len() + out.sha256.len() + 96
}

v_cache::define_byte_cache! {
    cache: motion_stage_cache(MotionStageCacheKey, Arc<RenderedMotionStage>, MOTION_STAGE_CACHE_CAPACITY, MOTION_STAGE_CACHE_MAX_BYTES),
    stats: motion_stage_cache_stats,
    byte_stats: motion_stage_cache_byte_stats,
    clear: clear_motion_stage_cache,
}

fn motion_stage_hash(src_len: usize, src_sha256: &[u8; 32], time_ms: i64, dark: bool) -> u64 {
    digest_hash(src_len, src_sha256) ^ (time_ms as u64).rotate_left(17) ^ u64::from(dark)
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
pub fn render_motion_stage(source: &str, time_secs: f64, dark: bool) -> Result<RenderedMotionStage, String> {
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
                return Err(script_err);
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
            error: Some(SharedString::from(err)),
        },
    }
}

/// Props of [`VvMotionStage`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvMotionStageProps {
    /// Dolly 2D JSON spec or sandboxed QuickJS-JIT `@dolly/2d` script source.
    pub source: Prop<SharedString>,
    /// Evaluation timestamp in seconds (default 0.0).
    #[prop(default = 0.0)]
    pub time_secs: Prop<f64>,
    /// Target viewport height in points (default 240.0).
    #[prop(default = 240.0)]
    pub height: Prop<f32>,
}

/// Native GPUI/`nsh` component rendering a pure-Rust `v-dolly` motion scene without any WebView or HTML.
#[component]
pub fn VvMotionStage(props: VvMotionStageProps) -> impl IntoElement {
    view()
        .test_id("motion-stage")
        .w(relative(1.0))
        .flex_row()
        .items_center()
        .justify_center()
        .child(dynamic(move || {
            let source = props.source.get();
            let t = props.time_secs.get();
            let raw_h = props.height.get();
            let max_h = if raw_h.is_finite() { raw_h.clamp(64.0, 640.0) } else { 240.0 };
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
        assert!(js_frame.svg.contains("data-dolly-id=\"dot\""));
        assert!(motion_stage_cache_stats().entries >= 2);
        let meta = inspect_motion_stage(script, 1.0, true);
        assert!(meta.ok);
        assert_eq!(meta.duration_secs, 3.0);
        clear_motion_stage_cache();
        assert_eq!(motion_stage_cache_stats().entries, 0);
    }
}
