//! Native `VvMotionStage` component backed directly by `v-dolly`.
//!
//! Evaluates Dolly JSON specs and sandboxed QuickJS-JIT motion scripts deterministically at
//! `time_secs`, caches the rendered SVG frame in a bounded byte-weighted LRU cache, and paints
//! via `nsh_core::element::image(ImageSrc::svg_markup(&svg).size(...))`.

use std::sync::Arc;

use nsh_core::element::ImageSrc;
use nsh_core::prelude::*;
use v_cache::{digest_hash, digest_key};
use v_dolly::{DollyRuntimeLimits, evaluate_dolly_script, inspect_dolly_source, render_dolly_poster_svg};

const MOTION_STAGE_CACHE_CAPACITY: usize = 64;
const MOTION_STAGE_CACHE_MAX_BYTES: usize = 1536 * 1024;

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
        Err(_) => {
            let svg = render_dolly_poster_svg(source, Some(clamped_t), dark)?;
            let meta = inspect_dolly_source(source, Some(clamped_t), dark)?;
            RenderedMotionStage {
                svg,
                width: (meta.width as f32).max(1.0),
                height: (meta.height as f32).max(1.0),
                duration_secs: meta.duration_secs,
                time_secs: clamped_t,
                node_count: meta.node_count,
                sha256: meta.poster_sha256,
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

#[derive(Debug, Clone)]
pub struct VvMotionStageProps {
    pub source: String,
    pub time_secs: f64,
    pub max_height: Option<f32>,
}

/// Native GPUI/`nsh` component rendering a Dolly 2D motion poster frame.
pub struct VvMotionStage;

impl VvMotionStage {
    pub fn render(props: VvMotionStageProps) -> impl Element {
        let is_dark = dark();
        let max_h = props.max_height.unwrap_or(420.0).max(64.0);
        match render_motion_stage(&props.source, props.time_secs, is_dark) {
            Ok(frame) => {
                let scale = if frame.height > max_h { max_h / frame.height } else { 1.0 };
                let w = (frame.width * scale).max(1.0);
                let h = (frame.height * scale).max(1.0);
                let src = ImageSrc::svg_markup(&frame.svg).size(Size::new(px(w), px(h)));
                view()
                    .test_id("motion-stage")
                    .w(relative(1.0))
                    .flex_row()
                    .items_center()
                    .justify_center()
                    .child(image(src).w(px(w)).h(px(h)))
            }
            Err(err) => view()
                .test_id("motion-stage-error")
                .w(relative(1.0))
                .p(px(12.0))
                .rounded(px(8.0))
                .child(text(format!("Dolly render error: {err}"))),
        }
    }
}

/// Convenience builder for `VvMotionStage`.
pub fn vv_motion_stage(source: impl Into<String>, time_secs: f64) -> impl Element {
    VvMotionStage::render(VvMotionStageProps {
        source: source.into(),
        time_secs,
        max_height: None,
    })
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
        clear_motion_stage_cache();
        assert_eq!(motion_stage_cache_stats().entries, 0);
    }
}
