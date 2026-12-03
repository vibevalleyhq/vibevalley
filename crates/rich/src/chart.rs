//! Native `VvChart` component backed directly by `vibevalley-chart`.
//!
//! Renders resvg-safe SVGs with `ThemeMode::Resolved(vv_chart_palette(dark()))` via
//! `image(ImageSrc::svg_markup(&svg).size(...))` (never `element::svg`, which drops `<text>`),
//! cached in a bounded LRU cache keyed by `(hash, spec, dark)`.

use std::collections::BTreeSet;
use std::num::NonZeroUsize;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, OnceLock};

use crate::engine::byte_cache::{ByteCacheStats, ByteWeightedLruCache, digest_hash, digest_key};
use crate::engine::chart::{ChartHitMap, ChartSeriesMeta, ChartSpec, LegendPosition, RenderOptions, ThemeMode as ChartThemeMode};
use nsh_core::element::ImageSrc;
use nsh_core::prelude::*;
use vibevalley_kit::cache::CacheStats;

pub use crate::chart_hit::vv_chart_palette;
use crate::chart_hit::{
    filter_chart_spec, inject_chart_title, render_chart_all_hidden_placeholder, render_chart_hover_overlay, render_chart_legend, toggle_series_visibility,
};
use crate::code_block::vv_code_block;
use crate::highlight::run_offloaded;
use crate::theme::AdaptiveUi;

const CHART_CACHE_CAPACITY: usize = 64;
/// Strict heap-byte ceiling (6 MiB) for rendered chart SVGs.
const CHART_CACHE_MAX_BYTES: usize = 6 * 1024 * 1024;
/// Chart specs at or above this byte size offload parsing/SVG rendering off the UI thread.
pub const ASYNC_CHART_BYTE_THRESHOLD: usize = 4_096;

/// Standalone SVG image payload returned by `render_chart`.
///
/// Always rasterized through `nsh_core::element::image(ImageSrc::svg_markup(&svg).size(...))`
/// (never `element::svg`, which drops `<text>` nodes).
#[derive(Debug, Clone, PartialEq)]
pub struct RenderedSvg {
    pub svg: String,
    pub width: f32,
    pub height: f32,
    pub label: Option<String>,
    pub hit_map: ChartHitMap,
}

impl RenderedSvg {
    /// Constructs a new `RenderedSvg` with positive layout dimensions.
    pub fn new(svg: impl Into<String>, width: f32, height: f32) -> Self {
        Self {
            svg: svg.into(),
            width: width.max(1.0),
            height: height.max(1.0),
            label: None,
            hit_map: ChartHitMap::default(),
        }
    }

    /// Attaches an accessibility label to the rendered image.
    pub fn with_label(mut self, label: impl Into<String>) -> Self {
        self.label = Some(label.into());
        self
    }

    /// Attaches normalized interactive hit-test geometry emitted alongside the SVG.
    pub fn with_hit_map(mut self, hit_map: ChartHitMap) -> Self {
        self.hit_map = hit_map;
        self
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Hash)]
struct ChartCacheKey {
    dark: bool,
    spec_len: usize,
    spec_sha256: [u8; 32],
}

fn chart_entry_bytes(out: &RenderedSvg) -> usize {
    let col_entries: usize = out.hit_map.columns.iter().map(|c| c.entries.len() * 128 + c.label.len() + 48).sum();
    out.svg.len()
        + out.label.as_ref().map_or(0, String::len)
        + out.hit_map.categories.iter().map(String::len).sum::<usize>()
        + out.hit_map.series.len() * 64
        + col_entries
        + out.hit_map.points.len() * 160
        + 128
}

fn chart_cache() -> &'static Mutex<ByteWeightedLruCache<ChartCacheKey, Arc<RenderedSvg>>> {
    static CACHE: OnceLock<Mutex<ByteWeightedLruCache<ChartCacheKey, Arc<RenderedSvg>>>> = OnceLock::new();
    CACHE.get_or_init(|| {
        Mutex::new(ByteWeightedLruCache::new(
            NonZeroUsize::new(CHART_CACHE_CAPACITY).expect("non-zero capacity"),
            NonZeroUsize::new(CHART_CACHE_MAX_BYTES).expect("non-zero byte budget"),
        ))
    })
}

fn chart_cache_hash(spec_len: usize, spec_sha256: &[u8; 32], dark: bool) -> u64 {
    digest_hash(spec_len, spec_sha256) ^ u64::from(dark)
}

pub fn should_offload_chart(spec: &str) -> bool {
    spec.len() >= ASYNC_CHART_BYTE_THRESHOLD
}

/// Clears the process-wide `VvChart` SVG cache (intended for tests and theme reloads).
pub fn clear_chart_cache() {
    chart_cache().lock().unwrap_or_else(|p| p.into_inner()).clear();
}

/// Returns hit/miss/eviction statistics for the `VvChart` LRU cache.
pub fn chart_cache_stats() -> CacheStats {
    chart_cache().lock().unwrap_or_else(|p| p.into_inner()).stats()
}

/// Returns byte-budget and eviction telemetry for the `VvChart` LRU cache.
pub fn chart_cache_byte_stats() -> ByteCacheStats {
    chart_cache().lock().unwrap_or_else(|p| p.into_inner()).byte_stats()
}

pub(crate) fn cached_render_chart_arc(spec: &str, dark: bool) -> Option<Arc<RenderedSvg>> {
    let (spec_len, spec_sha256) = digest_key(spec);
    let hash = chart_cache_hash(spec_len, &spec_sha256, dark);
    chart_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .get_by(hash, |k| k.dark == dark && k.spec_len == spec_len && k.spec_sha256 == spec_sha256)
}

/// Looks up a previously rendered chart SVG in the LRU cache without parsing or rendering.
pub fn cached_render_chart(spec: &str, dark: bool) -> Option<RenderedSvg> {
    cached_render_chart_arc(spec, dark).map(|arc| (*arc).clone())
}

pub(crate) fn render_chart_arc(spec: &str, dark: bool) -> Result<Arc<RenderedSvg>, String> {
    let (spec_len, spec_sha256) = digest_key(spec);
    let hash = chart_cache_hash(spec_len, &spec_sha256, dark);
    if let Some(cached) = chart_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .get_by(hash, |k| k.dark == dark && k.spec_len == spec_len && k.spec_sha256 == spec_sha256)
    {
        return Ok(cached);
    }

    let parsed = crate::engine::chart::parse_spec(spec).map_err(|err| err.to_string())?;
    let label = parsed.title.clone();
    let options = RenderOptions::default().with_theme(ChartThemeMode::resolved(vv_chart_palette(dark)));
    let rendered = crate::engine::chart::render(&parsed, &options).map_err(|err| err.to_string())?;
    let mut out = RenderedSvg::new(rendered.svg, rendered.width as f32, rendered.height as f32).with_hit_map(rendered.hit_map);
    if let Some(title) = label.filter(|t| !t.trim().is_empty()) {
        out = out.with_label(title);
    }
    let out = Arc::new(out);
    let weight = chart_entry_bytes(&out);
    let key = ChartCacheKey { dark, spec_len, spec_sha256 };
    chart_cache()
        .lock()
        .unwrap_or_else(|p| p.into_inner())
        .insert_by(hash, key, Arc::clone(&out), weight, |k| {
            k.dark == dark && k.spec_len == spec_len && k.spec_sha256 == spec_sha256
        });
    Ok(out)
}

/// Parses, validates, and renders a JSON/JSONC chart specification via `vibevalley-chart`
/// using resolved VibeValley warm colors (no CSS variables) and LRU caching.
pub fn render_chart(spec: &str, dark: bool) -> Result<RenderedSvg, String> {
    render_chart_arc(spec, dark).map(|arc| (*arc).clone())
}

fn render_parsed_chart_arc(spec: &ChartSpec, dark: bool) -> Result<Arc<RenderedSvg>, String> {
    let json_spec = serde_json::to_string(spec).map_err(|err| err.to_string())?;
    render_chart_arc(&json_spec, dark)
}

/// Props of [`VvChart`].
#[derive(Debug, Clone, Copy, PartialEq, Props)]
pub struct VvChartProps {
    /// Chart specification text (JSON / JSONC chart spec consumed by `vibevalley-chart`).
    pub spec: Prop<SharedString>,
    /// Optional caption or fallback title for accessibility.
    pub title: Prop<Option<SharedString>>,
    /// When true, incomplete JSON while token-streaming shows a lightweight loading placeholder
    /// instead of highlighting incomplete JSON on every token.
    #[prop(default)]
    pub streaming: Prop<bool>,
}

fn render_chart_loading() -> AnyElement {
    view()
        .test_id("chart-loading")
        .flex_col()
        .rounded_md()
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::SIDE)
        .p(px(12.0))
        .child(text("…").text_size(px(12.0)).text_color(AdaptiveUi::MUTED))
        .into_element()
}

type ChartAsyncSlot = Option<(u64, Result<Arc<RenderedSvg>, String>)>;

/// Native chart view backed by `vibevalley-chart`.
///
/// Renders via `ImageSrc::svg_markup` with intrinsic sizing so labels rasterize crisply,
/// offloads large uncached specs off the UI thread, and falls back cleanly to a labeled
/// JSON code block + error message on invalid specs.
#[component]
pub fn VvChart(props: VvChartProps) -> impl IntoElement {
    let async_result: Signal<ChartAsyncSlot> = signal(None);
    let generation = signal(0u64);
    let latest_gen = Arc::new(AtomicU64::new(0));
    let hidden_series: Signal<BTreeSet<usize>> = signal(BTreeSet::new());
    let hover_norm: Signal<Option<(f64, f64)>> = signal(None);
    let layout_size: Signal<Option<(f32, f32)>> = signal(None);
    let last_spec = signal(SharedString::default());

    let effect_latest_gen = Arc::clone(&latest_gen);
    effect(move || {
        let spec = props.spec.get();
        let title = props.title.get();
        let is_dark = dark();

        if last_spec.get_untracked() != spec {
            last_spec.set(spec.clone());
            hidden_series.set(BTreeSet::new());
            hover_norm.set(None);
        }

        let effective_spec = effective_chart_spec_text(spec.as_str(), title.as_deref());
        let next_gen = generation.get_untracked().wrapping_add(1);
        generation.set(next_gen);
        effect_latest_gen.store(next_gen, Ordering::Release);

        if !should_offload_chart(&effective_spec) || cached_render_chart_arc(&effective_spec, is_dark).is_some() {
            async_result.set(None);
            return;
        }

        async_result.set(None);
        let job_latest_gen = Arc::clone(&effect_latest_gen);
        spawn(async move {
            let rendered =
                run_offloaded(move || (job_latest_gen.load(Ordering::Acquire) == next_gen).then(|| render_chart_arc(&effective_spec, is_dark))).await;
            if let Some(rendered) = rendered
                && generation.get_untracked() == next_gen
            {
                async_result.set(Some((next_gen, rendered)));
            }
        });
    });

    view().test_id("chart").flex_col().my(px(8.0)).max_w(relative(1.0)).child(dynamic(move || {
        let spec = props.spec.get();
        let title = props.title.get();
        let streaming = props.streaming.get();
        let is_dark = dark();
        let fallback_label = title.clone().unwrap_or_else(|| SharedString::from("Chart"));
        let effective_spec = effective_chart_spec_text(spec.as_str(), title.as_deref());

        let base_result = if should_offload_chart(&effective_spec) {
            let current_gen = generation.get_untracked();
            async_result
                .with(|slot| match slot {
                    Some((gen_id, res)) if *gen_id == current_gen => Some(res.clone()),
                    Some(_) | None => None,
                })
                .or_else(|| cached_render_chart_arc(&effective_spec, is_dark).map(Ok))
        } else {
            Some(render_chart_arc(&effective_spec, is_dark))
        };

        match base_result {
            Some(Ok(base_rendered)) => {
                let base_series: Vec<ChartSeriesMeta> = base_rendered.hit_map.series.clone();
                let series_count = base_series.len();
                let hidden = hidden_series.get();
                let all_hidden = series_count > 1 && hidden.len() >= series_count;

                // With 2+ series the interactive legend pills replace the SVG's own legend, so the chart never shows two.
                let interactive_legend = series_count > 1;
                let active_rendered = if interactive_legend && !all_hidden {
                    if let Ok(mut parsed) = crate::engine::chart::parse_spec(spec.as_str()) {
                        inject_chart_title(&mut parsed, title.as_deref());
                        let mut filtered = filter_chart_spec(&parsed, &hidden, &base_series);
                        filtered.legend = LegendPosition::None;
                        render_parsed_chart_arc(&filtered, is_dark).unwrap_or_else(|_| Arc::clone(&base_rendered))
                    } else {
                        Arc::clone(&base_rendered)
                    }
                } else {
                    Arc::clone(&base_rendered)
                };

                let mut root = view().flex_col().max_w(relative(1.0));
                if interactive_legend {
                    root = root.child(render_chart_legend(&base_series, &hidden, move |idx, alt_solo| {
                        let mut next = hidden_series.get_untracked();
                        toggle_series_visibility(&mut next, idx, series_count, alt_solo);
                        hidden_series.set(next);
                        hover_norm.set(None);
                    }));
                }
                if all_hidden {
                    root = root.child(render_chart_all_hidden_placeholder());
                } else {
                    let width = active_rendered.width.max(1.0);
                    let height = active_rendered.height.max(1.0);
                    let label = active_rendered.label.clone().map(SharedString::from).unwrap_or(fallback_label);
                    let src = ImageSrc::svg_markup(&active_rendered.svg).size(Size::new(px(width), px(height)));
                    let img = image(src)
                        .test_id("chart-image")
                        .role(AccessibilityRole::Image)
                        .accessible(true)
                        .label(label)
                        .w(px(width))
                        .max_w(relative(1.0))
                        .aspect_ratio(width / height);

                    let current_layout = layout_size.get().unwrap_or((width, height));
                    let hover_el = hover_norm.get().and_then(|(nx, ny)| {
                        let empty = BTreeSet::new();
                        let target = active_rendered.hit_map.hit_test(nx, ny, &empty)?;
                        Some(render_chart_hover_overlay(
                            &active_rendered.hit_map,
                            &target,
                            current_layout.0,
                            current_layout.1,
                        ))
                    });

                    let mut canvas_box = view()
                        .relative()
                        .w(px(width))
                        .max_w(relative(1.0))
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
                            let (lw, lh) = layout_size.get_untracked().unwrap_or((width, height));
                            if lw > 1.0 && lh > 1.0 {
                                let nx = f64::from(e.position.x.0 / lw).clamp(0.0, 1.0);
                                let ny = f64::from(e.position.y.0 / lh).clamp(0.0, 1.0);
                                hover_norm.set(Some((nx, ny)));
                            }
                        })
                        .on_mouse_leave(move |_: &MouseEvent| {
                            hover_norm.set(None);
                        })
                        .child(img);

                    if let Some(overlay) = hover_el {
                        canvas_box = canvas_box.child(overlay);
                    }
                    root = root.child(canvas_box);
                }

                root.into_element()
            }
            Some(Err(_)) if streaming => render_chart_loading(),
            Some(Err(err)) => view()
                .flex_col()
                .gap(px(4.0))
                .child(vv_code_block().code(spec).language(Some(SharedString::from("json"))))
                .child(text(err).test_id("chart-error").text_size(px(12.0)).text_color(AdaptiveUi::BERRY))
                .into_element(),
            None => render_chart_loading(),
        }
    }))
}

fn effective_chart_spec_text(spec: &str, title: Option<&str>) -> String {
    let Some(fallback) = title.map(str::trim).filter(|t| !t.is_empty()) else {
        return spec.to_owned();
    };
    let Ok(mut parsed) = crate::engine::chart::parse_spec(spec) else {
        return spec.to_owned();
    };
    let had_title = parsed.title.as_deref().map(str::trim).is_some_and(|t| !t.is_empty());
    if had_title {
        return spec.to_owned();
    }
    inject_chart_title(&mut parsed, Some(fallback));
    serde_json::to_string(&parsed).unwrap_or_else(|_| spec.to_owned())
}
