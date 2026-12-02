//! Native `VvSvgStage` component rendering interactive Papertrails SVG architecture stages
//! via `ImageSrc::svg_markup` + bounded `LruCache` + pointer hover/click hit-testing (zero `WKWebView`).

use std::collections::BTreeMap;
use std::hash::{Hash as _, Hasher as _};
use std::num::NonZeroUsize;
use std::sync::{Arc, Mutex, OnceLock};

use nsh_core::element::ImageSrc;
use nsh_core::prelude::*;
use serde_json::Value;
use vibevalley_i18n::t;
use vibevalley_kit::cache::CacheStats;

use crate::engine::byte_cache::{ByteCacheStats, ByteWeightedLruCache, digest_hash, digest_key};
use crate::svg_stage_hit::{PreparedSvgStage, prepare_svg_stage_with_state, render_svg_stage_overlay};
use crate::theme::{AdaptiveUi, CODE_FONT_MONO};
use crate::wire::JsonObject;

const SVG_STAGE_CACHE_CAPACITY: usize = 64;
/// Strict heap-byte ceiling (6 MiB) for prepared interactive SVG stages.
const SVG_STAGE_CACHE_MAX_BYTES: usize = 6 * 1024 * 1024;

#[derive(Clone, PartialEq, Eq)]
struct SvgStageCacheKey {
    dark: bool,
    active_step: Option<u32>,
    state: BTreeMap<String, Value>,
    svg_len: usize,
    svg_sha256: [u8; 32],
}

type SvgStageCacheEntry = Result<Arc<PreparedSvgStage>, String>;

fn svg_stage_entry_bytes(entry: &SvgStageCacheEntry, state: &BTreeMap<String, Value>) -> usize {
    let state_bytes: usize = state.keys().map(|k| k.len() + 48).sum();
    match entry {
        Ok(stage) => stage.svg.len() + (stage.hit_map.nodes.len() + stage.hit_map.edges.len()) * 160 + state_bytes + 128,
        Err(err) => err.len() + state_bytes + 64,
    }
}

fn svg_stage_cache() -> &'static Mutex<ByteWeightedLruCache<SvgStageCacheKey, SvgStageCacheEntry>> {
    static CACHE: OnceLock<Mutex<ByteWeightedLruCache<SvgStageCacheKey, SvgStageCacheEntry>>> = OnceLock::new();
    CACHE.get_or_init(|| {
        Mutex::new(ByteWeightedLruCache::new(
            NonZeroUsize::new(SVG_STAGE_CACHE_CAPACITY).expect("non-zero capacity"),
            NonZeroUsize::new(SVG_STAGE_CACHE_MAX_BYTES).expect("non-zero byte budget"),
        ))
    })
}

fn hash_json_value<H: std::hash::Hasher>(value: &Value, h: &mut H) {
    match value {
        Value::Null => 0u8.hash(h),
        Value::Bool(b) => {
            1u8.hash(h);
            b.hash(h);
        }
        Value::Number(n) => {
            2u8.hash(h);
            n.hash(h);
        }
        Value::String(s) => {
            3u8.hash(h);
            s.hash(h);
        }
        Value::Array(items) => {
            4u8.hash(h);
            items.len().hash(h);
            for item in items {
                hash_json_value(item, h);
            }
        }
        Value::Object(map) => {
            5u8.hash(h);
            map.len().hash(h);
            for (k, v) in map {
                k.hash(h);
                hash_json_value(v, h);
            }
        }
    }
}

fn cache_hash(svg_len: usize, svg_sha256: &[u8; 32], state: &BTreeMap<String, Value>, active_step: Option<u32>, dark: bool) -> u64 {
    let mut h = std::collections::hash_map::DefaultHasher::new();
    digest_hash(svg_len, svg_sha256).hash(&mut h);
    state.len().hash(&mut h);
    for (k, v) in state {
        k.hash(&mut h);
        hash_json_value(v, &mut h);
    }
    active_step.hash(&mut h);
    dark.hash(&mut h);
    h.finish()
}

/// Renders and caches a prepared [`PreparedSvgStage`] in a byte-bounded LRU cache.
pub fn cached_prepare_svg_stage(
    svg_markup: &str,
    state: &BTreeMap<String, Value>,
    active_step: Option<u32>,
    dark: bool,
) -> Result<Arc<PreparedSvgStage>, String> {
    let (svg_len, svg_sha256) = digest_key(svg_markup);
    let hash = cache_hash(svg_len, &svg_sha256, state, active_step, dark);
    if let Some(hit) = svg_stage_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| {
        k.dark == dark && k.active_step == active_step && k.svg_len == svg_len && k.svg_sha256 == svg_sha256 && k.state == *state
    }) {
        return hit;
    }

    let prepared = prepare_svg_stage_with_state(svg_markup, state, active_step, dark).map(Arc::new);
    let weight = svg_stage_entry_bytes(&prepared, state);
    let key = SvgStageCacheKey {
        dark,
        active_step,
        state: state.clone(),
        svg_len,
        svg_sha256,
    };
    svg_stage_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .insert_by(hash, key, prepared.clone(), weight, |k| {
            k.dark == dark && k.active_step == active_step && k.svg_len == svg_len && k.svg_sha256 == svg_sha256 && k.state == *state
        });
    prepared
}

/// Returns LRU cache hit/miss/eviction metrics for [`VvSvgStage`].
pub fn svg_stage_cache_stats() -> CacheStats {
    svg_stage_cache().lock().unwrap_or_else(|p| p.into_inner()).stats()
}

/// Returns byte-budget and eviction telemetry for [`VvSvgStage`].
pub fn svg_stage_cache_byte_stats() -> ByteCacheStats {
    svg_stage_cache().lock().unwrap_or_else(|p| p.into_inner()).byte_stats()
}

/// Clears all cached prepared SVG stage outputs.
pub fn clear_svg_stage_cache() {
    svg_stage_cache().lock().unwrap_or_else(|p| p.into_inner()).clear();
}

/// Payload emitted when a user clicks an annotated node inside [`VvSvgStage`].
#[derive(Debug, Clone, Default, PartialEq, Eq, Hash, JsObject)]
pub struct VvSvgNodeSelectEvent {
    /// Logical `data-node` / `data-node-id` identifier of the clicked node.
    pub node_id: SharedString,
    /// Optional `data-group` identifier of the clicked node (`""` when absent).
    pub group: SharedString,
    /// First associated `data-step` number (`0` when present on all steps).
    pub step: u32,
}

/// Events emitted by [`VvSvgStage`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvSvgStageEvent {
    /// Fired when a user clicks a node inside the interactive SVG architecture stage.
    #[args(event)]
    NodeSelect(VvSvgNodeSelectEvent),
}

/// Props of [`VvSvgStage`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvSvgStageProps {
    /// Raw SVG markup containing `data-node`, `data-step`, `data-edge-*`, or `data-bind-*` annotations.
    pub svg_markup: Prop<SharedString>,
    /// Optional state object binding dynamic SVG text, visibility, and stroke tones.
    #[prop(default)]
    pub state: Prop<Option<JsonObject>>,
    /// Optional active walkthrough step number (`0` or omitted shows all steps at full opacity).
    #[prop(default)]
    pub active_step: Prop<Option<u32>>,
    /// Optional maximum display width in points.
    #[prop(default)]
    pub max_width: Prop<Option<f32>>,
}

/// Native interactive SVG architecture stage rendered via `ImageSrc::svg_markup` + hit-test overlay.
#[component]
pub fn VvSvgStage(props: VvSvgStageProps, cx: Scope<VvSvgStageEvent>) -> impl IntoElement {
    let label = SharedString::from(t("web.note.svgStage.svgLabel", &[]));
    let hovered_node: Signal<Option<usize>> = signal(None);
    let selected_node: Signal<Option<usize>> = signal(None);
    let layout_size: Signal<Option<(f32, f32)>> = signal(None);

    view()
        .test_id("svg-stage")
        .label(label.clone())
        .flex_col()
        .max_w(relative(1.0))
        .child(dynamic(move || {
            let markup = props.svg_markup.get();
            let state = props.state.get();
            let active_step = props.active_step.get();
            let max_width = props.max_width.get();
            let is_dark = dark();

            let empty_state = BTreeMap::new();
            let state_map = state.as_ref().map_or(&empty_state, JsonObject::as_map);
            match cached_prepare_svg_stage(markup.as_str(), state_map, active_step, is_dark) {
                Ok(prepared) => {
                    let intrinsic_w = prepared.width.max(1.0);
                    let intrinsic_h = prepared.height.max(1.0);
                    let target_w = match max_width {
                        Some(mw) if mw.is_finite() && mw > 1.0 => intrinsic_w.min(mw),
                        _ => intrinsic_w,
                    };
                    let aspect = intrinsic_w / intrinsic_h;
                    let target_h = (target_w / aspect).max(1.0);

                    let src = ImageSrc::svg_markup(&prepared.svg).size(Size::new(px(intrinsic_w), px(intrinsic_h)));
                    let img_el = image(src)
                        .test_id("svg-stage-image")
                        .role(AccessibilityRole::Image)
                        .accessible(true)
                        .label(label.clone())
                        .w(px(target_w))
                        .max_w(relative(1.0))
                        .aspect_ratio(aspect);

                    let current_layout = layout_size.get().unwrap_or((target_w, target_h));
                    let hov = hovered_node.get();
                    let sel = selected_node.get();
                    let overlay_el =
                        (hov.is_some() || sel.is_some()).then(|| render_svg_stage_overlay(&prepared.hit_map, hov, sel, current_layout.0, current_layout.1));

                    let prep_move = Arc::clone(&prepared);
                    let prep_press = Arc::clone(&prepared);

                    let mut stage = view()
                        .test_id("svg-stage-canvas")
                        .relative()
                        .w(px(target_w))
                        .max_w(relative(1.0))
                        .cursor_pointer()
                        .on_layout(move |b: &Bounds<Points>| {
                            let lw = b.size.width.0;
                            let lh = b.size.height.0;
                            if lw > 1.0 && lh > 1.0 {
                                let prev = layout_size.get_untracked();
                                if prev.is_none_or(|(pw, ph)| (pw - lw).abs() > 0.5 || (ph - lh).abs() > 0.5) {
                                    layout_size.set(Some((lw, lh)));
                                }
                            }
                        })
                        .on_mouse_move(move |e: &MouseEvent| {
                            let (lw, lh) = layout_size.get_untracked().unwrap_or((target_w, target_h));
                            if lw > 1.0 && lh > 1.0 {
                                let nx = f64::from(e.position.x.0 / lw);
                                let ny = f64::from(e.position.y.0 / lh);
                                let hit = prep_move.hit_map.hit_test_node(nx, ny);
                                if hovered_node.get_untracked() != hit {
                                    hovered_node.set(hit);
                                }
                            }
                        })
                        .on_mouse_leave(move |_: &MouseEvent| {
                            hovered_node.set(None);
                        })
                        .on_press(move |ev: &PressEvent| {
                            let (lw, lh) = layout_size.get_untracked().unwrap_or((target_w, target_h));
                            let hit = hovered_node.get_untracked().or_else(|| {
                                if lw > 1.0 && lh > 1.0 && ev.position.x.0 >= 0.0 && ev.position.y.0 >= 0.0 {
                                    let nx = f64::from(ev.position.x.0 / lw);
                                    let ny = f64::from(ev.position.y.0 / lh);
                                    prep_press.hit_map.hit_test_node(nx, ny)
                                } else {
                                    None
                                }
                            });
                            if let Some(idx) = hit
                                && let Some(node) = prep_press.hit_map.nodes.get(idx)
                            {
                                selected_node.set(Some(idx));
                                cx.emit(VvSvgStageEvent::NodeSelect(VvSvgNodeSelectEvent {
                                    node_id: SharedString::from(node.id.clone()),
                                    group: SharedString::from(node.group.clone().unwrap_or_default()),
                                    step: node.steps.first().copied().unwrap_or(0),
                                }));
                            }
                        })
                        .child(img_el);

                    if let Some(overlay) = overlay_el {
                        stage = stage.child(overlay);
                    }

                    view()
                        .flex_col()
                        .rounded_md()
                        .border_1()
                        .border_color(AdaptiveUi::LINE)
                        .bg(AdaptiveUi::PAGE)
                        .p(px(8.0))
                        .overflow_hidden()
                        .child(stage)
                        .into_element()
                }
                Err(err) => view()
                    .test_id("svg-stage-error")
                    .flex_col()
                    .gap(px(4.0))
                    .rounded_md()
                    .border_1()
                    .border_color(AdaptiveUi::LINE)
                    .bg(AdaptiveUi::SIDE)
                    .p(px(10.0))
                    .child(
                        text(markup)
                            .font_family(CODE_FONT_MONO)
                            .text_size(px(11.0))
                            .line_height(px(18.0))
                            .text_color(AdaptiveUi::INK),
                    )
                    .child(
                        text(err)
                            .font_family(CODE_FONT_MONO)
                            .text_size(px(11.0))
                            .line_height(px(18.0))
                            .text_color(AdaptiveUi::BERRY),
                    )
                    .into_element(),
            }
        }))
}
