//! Native `VvDiagram` component rendering Mermaid diagrams via pure-Rust `vibevalley-pele`.
//!
//! Uses `ThemeMode::Resolved(vv_pele_palette(dark()))`, caches rendered SVGs in a bounded LRU
//! cache keyed by `(hash, source, max_width, dark)`, and displays them via
//! `image(ImageSrc::svg_markup(&svg).size(...))` so `nsh_core::svg::rasterize` preserves all
//! `<text>` labels at retina DPI (NEVER `element::svg`, which drops `<text>` nodes).

use std::cell::RefCell;
use std::rc::Rc;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::Instant;

use nsh_core::element::ImageSrc;
use nsh_core::prelude::*;
use v_pele::{DiagramHitMap, DiagramType, RenderOptions, ThemeMode, repair_streaming_prefix};
use vibevalley_core::i18n::t;

use crate::code_block::{CODE_LINE_HEIGHT, vv_code_block};
use crate::diagram_hit::{extract_node_link_parts, render_diagram_hover_overlay};
use crate::engine::byte_cache::{digest_hash, digest_key};
use crate::highlight::run_offloaded;
use crate::icon::vv_icon;
use crate::stream_pacer::adaptive_mermaid_throttle;
use crate::theme::{AdaptiveUi, CODE_FONT_MONO, DIAGRAM_FONT_SANS, vv_pele_palette};

/// Maximum number of rendered Mermaid SVGs retained in the LRU cache.
const DIAGRAM_CACHE_CAPACITY: usize = 64;
/// Strict heap-byte ceiling (8 MiB) for rendered Mermaid SVGs.
const DIAGRAM_CACHE_MAX_BYTES: usize = 2 * 1024 * 1024;

/// Rendered Mermaid SVG with intrinsic layout dimensions and interactive node/edge hit-map.
#[derive(Debug, Clone, PartialEq)]
pub struct RenderedDiagram {
    pub diagram_type: DiagramType,
    pub svg: String,
    pub width: f32,
    pub height: f32,
    pub hit_map: DiagramHitMap,
}

/// Failure details returned when Mermaid parsing or rendering fails.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct DiagramError {
    pub message: String,
}

impl std::fmt::Display for DiagramError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.message)
    }
}

impl std::error::Error for DiagramError {}

#[derive(Clone, PartialEq, Eq, Hash)]
struct DiagramCacheKey {
    dark: bool,
    max_width_bits: Option<u32>,
    source_len: usize,
    source_sha256: [u8; 32],
}

type DiagramCacheEntry = Result<Arc<RenderedDiagram>, DiagramError>;
type DiagramAsyncSlot = Option<(u64, DiagramCacheEntry)>;

fn diagram_entry_bytes(entry: &DiagramCacheEntry) -> usize {
    match entry {
        Ok(d) => d.svg.len() + (d.hit_map.nodes.len() + d.hit_map.edges.len()) * 160 + 128,
        Err(e) => e.message.len() + 64,
    }
}

crate::define_byte_cache! {
    cache: diagram_cache(DiagramCacheKey, DiagramCacheEntry, DIAGRAM_CACHE_CAPACITY, DIAGRAM_CACHE_MAX_BYTES),
    stats: diagram_cache_stats,
    byte_stats: diagram_cache_byte_stats,
    clear: clear_diagram_cache,
}

/// Quantizes `max_width` into 16px buckets so dragging a pane splitter does not thrash the LRU cache.
const WIDTH_BUCKET_PX: f32 = 16.0;

fn sanitize_max_width(max_width: Option<f32>) -> Option<u32> {
    max_width
        .filter(|w| w.is_finite() && *w > 0.0)
        .map(|w| ((w / WIDTH_BUCKET_PX).round() * WIDTH_BUCKET_PX).max(WIDTH_BUCKET_PX).to_bits())
}

fn diagram_cache_hash(source_len: usize, source_sha256: &[u8; 32], dark: bool, max_width_bits: Option<u32>) -> u64 {
    digest_hash(source_len, source_sha256) ^ u64::from(dark) ^ (u64::from(max_width_bits.unwrap_or(0)) << 1)
}

pub(crate) fn cached_render_diagram_arc(source: &str, dark: bool, max_width: Option<f32>) -> Option<Result<Arc<RenderedDiagram>, DiagramError>> {
    let max_width_bits = sanitize_max_width(max_width);
    let (source_len, source_sha256) = digest_key(source);
    let hash = diagram_cache_hash(source_len, &source_sha256, dark, max_width_bits);
    diagram_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| {
        k.dark == dark && k.max_width_bits == max_width_bits && k.source_len == source_len && k.source_sha256 == source_sha256
    })
}

/// Looks up a previously rendered Mermaid diagram in the LRU cache without running layout.
pub fn cached_render_diagram_with_max_width(source: &str, dark: bool, max_width: Option<f32>) -> Option<Result<RenderedDiagram, DiagramError>> {
    cached_render_diagram_arc(source, dark, max_width).map(|res| res.map(|arc| (*arc).clone()))
}

/// Renders a Mermaid diagram using `vibevalley-pele` with VibeValley's resolved warm palette.
///
/// Results are LRU-cached by `(source, dark)` so repeated frames and theme toggles stay instant.
pub fn render_diagram(source: &str, dark: bool) -> Result<RenderedDiagram, DiagramError> {
    render_diagram_with_max_width(source, dark, None)
}

pub(crate) fn render_diagram_arc(source: &str, dark: bool, max_width: Option<f32>) -> Result<Arc<RenderedDiagram>, DiagramError> {
    let max_width_bits = sanitize_max_width(max_width);
    let (source_len, source_sha256) = digest_key(source);
    let hash = diagram_cache_hash(source_len, &source_sha256, dark, max_width_bits);

    if let Some(cached) = diagram_cache().lock().unwrap_or_else(|p| p.into_inner()).get_by(hash, |k| {
        k.dark == dark && k.max_width_bits == max_width_bits && k.source_len == source_len && k.source_sha256 == source_sha256
    }) {
        return cached;
    }

    let palette = vv_pele_palette(dark);
    let options = RenderOptions {
        theme_mode: ThemeMode::resolved(palette),
        font_family: Some(DIAGRAM_FONT_SANS.to_owned()),
        font_family_mono: Some(CODE_FONT_MONO.to_owned()),
        max_width: max_width_bits.map(|bits| f64::from(f32::from_bits(bits))),
        ..RenderOptions::default()
    };

    let result = v_pele::render(source, &options)
        .map(|rendered| {
            Arc::new(RenderedDiagram {
                diagram_type: rendered.diagram_type,
                svg: rendered.svg,
                width: (rendered.width as f32).max(1.0),
                height: (rendered.height as f32).max(1.0),
                hit_map: rendered.hit_map,
            })
        })
        .map_err(|err| DiagramError { message: err.to_string() });

    let weight = diagram_entry_bytes(&result);
    let key = DiagramCacheKey {
        dark,
        max_width_bits,
        source_len,
        source_sha256,
    };
    diagram_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .insert_by(hash, key, result.clone(), weight, |k| {
            k.dark == dark && k.max_width_bits == max_width_bits && k.source_len == source_len && k.source_sha256 == source_sha256
        });
    result
}

/// Renders a Mermaid diagram without reading or polluting the global LRU cache (used for
/// progressive streaming prefixes with `auto_direction: Some(false)` to lock orientation).
pub(crate) fn render_diagram_streaming_uncached(source: &str, dark: bool, max_width: Option<f32>) -> Result<Arc<RenderedDiagram>, DiagramError> {
    let max_width_bits = sanitize_max_width(max_width);
    let palette = vv_pele_palette(dark);
    let options = RenderOptions {
        theme_mode: ThemeMode::resolved(palette),
        font_family: Some(DIAGRAM_FONT_SANS.to_owned()),
        font_family_mono: Some(CODE_FONT_MONO.to_owned()),
        max_width: max_width_bits.map(|bits| f64::from(f32::from_bits(bits))),
        auto_direction: Some(false),
        ..RenderOptions::default()
    };

    v_pele::render(source, &options)
        .map(|rendered| {
            Arc::new(RenderedDiagram {
                diagram_type: rendered.diagram_type,
                svg: rendered.svg,
                width: (rendered.width as f32).max(1.0),
                height: (rendered.height as f32).max(1.0),
                hit_map: rendered.hit_map,
            })
        })
        .map_err(|err| DiagramError { message: err.to_string() })
}

/// Renders a Mermaid diagram with an optional maximum width constraint (LRU-cached).
pub fn render_diagram_with_max_width(source: &str, dark: bool, max_width: Option<f32>) -> Result<RenderedDiagram, DiagramError> {
    render_diagram_arc(source, dark, max_width).map(|arc| (*arc).clone())
}

/// Maximum height in points for an interactive inline diagram preview card.
const INTERACTIVE_PREVIEW_MAX_HEIGHT: f32 = 320.0;
/// Approximate vertical chrome inside an interactive preview card (header ~32pt + preview padding 20pt).
const INTERACTIVE_PREVIEW_VISIBLE_HEIGHT: f32 = INTERACTIVE_PREVIEW_MAX_HEIGHT - 52.0;

/// Payload emitted when an interactive Mermaid diagram preview is pressed.
#[derive(Debug, Clone, Default, PartialEq, Eq, Hash, JsObject)]
pub struct VvDiagramPressEvent {
    /// Raw Mermaid source text of the pressed diagram.
    pub source: SharedString,
}

/// Payload emitted when an interactive Mermaid diagram node with metadata/links is pressed.
#[derive(Debug, Clone, Default, PartialEq, Eq, Hash, JsObject)]
pub struct VvDiagramNodePressEvent {
    pub node_id: SharedString,
    pub label: SharedString,
    /// `"issue" | "note" | "url" | ""`
    pub link_kind: SharedString,
    pub link_target: SharedString,
    pub source: SharedString,
}

/// Events emitted by [`VvDiagram`].
#[derive(Debug, Clone, PartialEq, Event)]
pub enum VvDiagramEvent {
    /// Fired when an interactive diagram preview or its expand trigger is pressed.
    #[args(event)]
    Press(VvDiagramPressEvent),
    /// Fired when a node inside an interactive diagram is clicked.
    #[args(event)]
    NodePress(VvDiagramNodePressEvent),
}

/// Props of [`VvDiagram`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvDiagramProps {
    /// Mermaid diagram source text (flowchart, sequence, pie, etc.).
    pub source: Prop<SharedString>,
    /// Optional maximum width hint in points for responsive layout.
    pub max_width: Prop<Option<f32>>,
    /// When true, renders a compact height-capped preview card that emits `onPress` on click.
    #[prop(default)]
    pub interactive: Prop<bool>,
    /// When true, defers Mermaid layout/SVG rendering while tokens are still streaming in so
    /// partial syntax never flashes red error states or churns the render cache.
    #[prop(default)]
    pub streaming: Prop<bool>,
}

/// Native Mermaid diagram view rendered via `vibevalley-pele` and `ImageSrc::svg_markup`.
///
/// Reacts to `dark()`, hits the LRU cache synchronously, offloads uncached layout/SVG rendering
/// off the UI thread, and falls back to [`crate::VvCodeBlock`] plus a localized error message
/// when the Mermaid source cannot be rendered.
#[component]
pub fn VvDiagram(props: VvDiagramProps, cx: Scope<VvDiagramEvent>) -> impl IntoElement {
    let label = SharedString::from(t("web.base.rich.diagram", &[]));
    let image_label = label.clone();
    let placeholder_label = label.clone();
    let async_result: Signal<DiagramAsyncSlot> = signal(None);
    let last_good: Signal<Option<Arc<RenderedDiagram>>> = signal(None);
    let streaming_min_h: Signal<f32> = signal(0.0);
    let generation = signal(0u64);
    let latest_gen = Arc::new(AtomicU64::new(0));
    let hovered_node: Signal<Option<usize>> = signal(None);
    let layout_size: Signal<Option<(f32, f32)>> = signal(None);
    let stream_gate: Rc<RefCell<(usize, Option<Instant>)>> = Rc::new(RefCell::new((0, None)));

    // Offload uncached Mermaid layout/SVG rendering off the UI thread with generation cancellation.
    // While `streaming` is true, repairs complete-line prefixes with locked orientation, throttles
    // updates to 160ms, bypasses the global LRU cache, and retains `last_good` on transient syntax gaps.
    let effect_latest_gen = Arc::clone(&latest_gen);
    let effect_gate = Rc::clone(&stream_gate);
    effect(move || {
        let source = props.source.get();
        let max_width = props.max_width.get();
        let is_streaming = props.streaming.get();
        let is_dark = dark();

        hovered_node.set(None);

        if is_streaming {
            let Some(repaired) = repair_streaming_prefix(source.as_str()) else {
                return;
            };
            let now = Instant::now();
            let current_nodes = last_good.get_untracked().map_or(0, |d| d.hit_map.nodes.len());
            let throttle = adaptive_mermaid_throttle(current_nodes);
            let should_dispatch = {
                let mut gate = effect_gate.borrow_mut();
                let first_frame = last_good.get_untracked().is_none() && gate.1.is_none();
                let new_line = repaired.complete_lines > gate.0;
                let throttle_elapsed = gate.1.is_none_or(|prev| now.duration_since(prev) >= throttle);
                if first_frame || (new_line && throttle_elapsed) {
                    gate.0 = repaired.complete_lines;
                    gate.1 = Some(now);
                    true
                } else {
                    false
                }
            };
            if !should_dispatch {
                return;
            }

            let next_gen = generation.get_untracked().wrapping_add(1);
            generation.set(next_gen);
            effect_latest_gen.store(next_gen, Ordering::Release);
            let repaired_source = repaired.source;
            let job_latest_gen = Arc::clone(&effect_latest_gen);
            spawn(async move {
                let rendered = run_offloaded(move || {
                    (job_latest_gen.load(Ordering::Acquire) == next_gen).then(|| render_diagram_streaming_uncached(&repaired_source, is_dark, max_width))
                })
                .await;
                if let Some(Ok(ok_rendered)) = rendered
                    && generation.get_untracked() == next_gen
                {
                    let next_h = ok_rendered.height.min(INTERACTIVE_PREVIEW_VISIBLE_HEIGHT);
                    if next_h > streaming_min_h.get_untracked() {
                        streaming_min_h.set(next_h);
                    }
                    last_good.set(Some(ok_rendered));
                }
            });
            return;
        }

        // Closed / static diagram: reset stream gate and run full cached render.
        *effect_gate.borrow_mut() = (0, None);
        layout_size.set(None);
        let next_gen = generation.get_untracked().wrapping_add(1);
        generation.set(next_gen);
        effect_latest_gen.store(next_gen, Ordering::Release);

        if let Some(cached) = cached_render_diagram_arc(source.as_str(), is_dark, max_width) {
            if let Ok(ok) = &cached {
                last_good.set(Some(Arc::clone(ok)));
            }
            async_result.set(None);
            return;
        }

        async_result.set(None);
        let source_owned = source.to_string();
        let job_latest_gen = Arc::clone(&effect_latest_gen);
        spawn(async move {
            let rendered =
                run_offloaded(move || (job_latest_gen.load(Ordering::Acquire) == next_gen).then(|| render_diagram_arc(&source_owned, is_dark, max_width)))
                    .await;
            if let Some(rendered) = rendered
                && generation.get_untracked() == next_gen
            {
                if let Ok(ok) = &rendered {
                    last_good.set(Some(Arc::clone(ok)));
                }
                async_result.set(Some((next_gen, rendered)));
            }
        });
    });

    view()
        .test_id("diagram")
        .label(label)
        .flex_col()
        .my(px(8.0))
        .max_w(relative(1.0))
        .child(dynamic(move || {
            let source = props.source.get();
            let max_width = props.max_width.get();
            let interactive = props.interactive.get();
            let is_streaming = props.streaming.get();
            let is_dark = dark();
            let current_gen = generation.get_untracked();

            let result = if is_streaming {
                last_good.get().map(Ok)
            } else {
                async_result
                    .with(|slot| match slot {
                        Some((gen_id, res)) if *gen_id == current_gen => Some(res.clone()),
                        Some(_) | None => None,
                    })
                    .or_else(|| cached_render_diagram_arc(source.as_str(), is_dark, max_width))
                    // Keep showing last_good while the final closed render finishes off-thread (zero flicker).
                    .or_else(|| last_good.get().map(Ok))
            };

            match result {
                Some(Ok(rendered)) => {
                    let w = rendered.width.max(1.0);
                    let h = rendered.height.max(1.0);
                    let aspect = w / h;
                    let src = ImageSrc::svg_markup(&rendered.svg).size(Size::new(px(w), px(h)));

                    if !interactive {
                        return image(src)
                            .test_id("diagram-image")
                            .role(AccessibilityRole::Image)
                            .accessible(true)
                            .label(image_label.clone())
                            .w(relative(1.0))
                            .max_w(px(w))
                            .aspect_ratio(aspect)
                            .object_fit(ResizeMode::Contain)
                            .into_element();
                    }

                    let img_el = image(src)
                        .test_id("diagram-image")
                        .role(AccessibilityRole::Image)
                        .accessible(true)
                        .label(image_label.clone())
                        .w(relative(1.0))
                        .h(relative(1.0))
                        .object_fit(ResizeMode::Contain);

                    let expand_label = SharedString::from(t("web.base.rich.expand", &[]));
                    let preview_label = expand_label.clone();
                    let header_source = source.clone();
                    let body_source = source;
                    let rendered_for_move = Arc::clone(&rendered);
                    let rendered_for_press = Arc::clone(&rendered);
                    let rendered_for_overlay = Arc::clone(&rendered);

                    let header_right: AnyElement = if is_streaming {
                        let node_count = rendered.hit_map.nodes.len();
                        let badge = if node_count > 0 { format!("… {node_count}") } else { "…".to_owned() };
                        text(badge)
                            .test_id("diagram-streaming-badge")
                            .font_family(CODE_FONT_MONO)
                            .text_size(px(10.5))
                            .text_color(AdaptiveUi::MUTED)
                            .into_element()
                    } else {
                        view()
                            .test_id("diagram-expand")
                            .role(AccessibilityRole::Button)
                            .label(expand_label.clone())
                            .flex_row()
                            .items_center()
                            .gap(px(4.0))
                            .rounded_sm()
                            .px(px(6.0))
                            .py(px(2.0))
                            .cursor_pointer()
                            .hover(|s| s.bg(AdaptiveUi::HOVER))
                            .on_press(move |_: &PressEvent| {
                                cx.emit(VvDiagramEvent::Press(VvDiagramPressEvent { source: header_source.clone() }));
                            })
                            .child(vv_icon().name("enlarge").size(11.0))
                            .child(text(expand_label).text_size(px(11.0)).text_color(AdaptiveUi::MUTED))
                            .into_element()
                    };

                    let header = view()
                        .flex_row()
                        .items_center()
                        .justify_between()
                        .gap(px(8.0))
                        .px(px(10.0))
                        .py(px(6.0))
                        .border_b_1()
                        .border_color(AdaptiveUi::LINE)
                        .child(text("mermaid").font_family(CODE_FONT_MONO).text_size(px(11.0)).text_color(AdaptiveUi::MUTED))
                        .child(header_right);

                    let mut canvas_wrap = view()
                        .test_id("diagram-canvas")
                        .relative()
                        .w(relative(1.0))
                        .max_w(px(w))
                        .aspect_ratio(aspect)
                        .flex_shrink_0()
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
                        .child(img_el);

                    if !is_streaming {
                        canvas_wrap = canvas_wrap
                            .on_mouse_move(move |e: &MouseEvent| {
                                let (lw, lh) = layout_size.get_untracked().unwrap_or((w, h));
                                if lw > 1.0 && lh > 1.0 {
                                    let nx = f64::from(e.position.x.0 / lw);
                                    let ny = f64::from(e.position.y.0 / lh);
                                    let hit = rendered_for_move.hit_map.hit_test_node(nx, ny);
                                    if hovered_node.get_untracked() != hit {
                                        hovered_node.set(hit);
                                    }
                                }
                            })
                            .on_mouse_leave(move |_: &MouseEvent| {
                                hovered_node.set(None);
                            })
                            .child(dynamic(move || {
                                let idx = hovered_node.get()?;
                                let (lw, lh) = layout_size.get().unwrap_or((w, h));
                                Some(render_diagram_hover_overlay(
                                    &rendered_for_overlay.hit_map,
                                    idx,
                                    lw,
                                    lh,
                                    Some(INTERACTIVE_PREVIEW_VISIBLE_HEIGHT),
                                ))
                            }));
                    }

                    let min_h_envelope = if is_streaming { streaming_min_h.get_untracked() } else { 0.0 };
                    let mut preview_body = view()
                        .test_id("diagram-preview")
                        .role(AccessibilityRole::Button)
                        .label(preview_label)
                        .p(px(10.0))
                        .overflow_hidden()
                        .cursor_pointer()
                        .hover(|s| s.bg(AdaptiveUi::HOVER))
                        .on_press(move |ev: &PressEvent| {
                            if is_streaming {
                                return;
                            }
                            let (lw, lh) = layout_size.get_untracked().unwrap_or((w, h));
                            // Press position is relative to preview_body (10px padding around canvas_wrap).
                            let hit = hovered_node.get_untracked().or_else(|| {
                                if lw > 1.0 && lh > 1.0 && ev.position.x.0 > 0.0 && ev.position.y.0 > 0.0 {
                                    let nx = f64::from((ev.position.x.0 - 10.0) / lw);
                                    let ny = f64::from((ev.position.y.0 - 10.0) / lh);
                                    rendered_for_press.hit_map.hit_test_node(nx, ny)
                                } else {
                                    None
                                }
                            });
                            if let Some(idx) = hit
                                && let Some(node) = rendered_for_press.hit_map.nodes.get(idx)
                            {
                                let (link_kind, link_target) = extract_node_link_parts(node);
                                let has_link = node.link_target.is_some();
                                cx.emit(VvDiagramEvent::NodePress(VvDiagramNodePressEvent {
                                    node_id: SharedString::from(node.id.clone()),
                                    label: SharedString::from(node.label.clone()),
                                    link_kind,
                                    link_target,
                                    source: body_source.clone(),
                                }));
                                if has_link {
                                    return;
                                }
                            }
                            cx.emit(VvDiagramEvent::Press(VvDiagramPressEvent { source: body_source.clone() }));
                        })
                        .child(canvas_wrap);

                    if min_h_envelope > 1.0 {
                        preview_body = preview_body.min_h(px(min_h_envelope + 20.0));
                    }

                    view()
                        .flex_col()
                        .max_h(px(INTERACTIVE_PREVIEW_MAX_HEIGHT))
                        .overflow_hidden()
                        .rounded_md()
                        .border_1()
                        .border_color(AdaptiveUi::LINE)
                        .bg(AdaptiveUi::SIDE)
                        .child(header)
                        .child(preview_body)
                        .into_element()
                }
                Some(Err(err)) => {
                    let error_text = t("web.base.rich.diagramFailed", &[("why", err.message.as_str().into())]);
                    view()
                        .flex_col()
                        .gap(px(4.0))
                        .child(vv_code_block().code(source).language(Some(SharedString::from("mermaid"))))
                        .child(text(error_text).test_id("diagram-error").text_size(px(12.0)).text_color(AdaptiveUi::BERRY))
                        .into_element()
                }
                None => view()
                    .test_id("diagram-loading")
                    .flex_col()
                    .gap(px(4.0))
                    .rounded_md()
                    .border_1()
                    .border_color(AdaptiveUi::LINE)
                    .bg(AdaptiveUi::CODE_SURFACE)
                    .px(px(12.0))
                    .py(px(10.0))
                    .child(text(placeholder_label.clone()).text_size(px(11.0)).text_color(AdaptiveUi::MUTED))
                    .child(
                        text(source)
                            .font_family(CODE_FONT_MONO)
                            .text_size(px(12.0))
                            .line_height(px(CODE_LINE_HEIGHT))
                            .text_color(AdaptiveUi::MUTED),
                    )
                    .into_element(),
            }
        }))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sanitize_max_width_quantizes_into_16px_buckets() {
        assert_eq!(sanitize_max_width(Some(601.0)), sanitize_max_width(Some(606.0)));
        assert_eq!(sanitize_max_width(Some(608.0)), Some(608.0_f32.to_bits()));
        assert_eq!(sanitize_max_width(Some(3.0)), Some(16.0_f32.to_bits()));
        assert_eq!(sanitize_max_width(Some(0.0)), None);
        assert_eq!(sanitize_max_width(Some(f32::NAN)), None);
    }
}
