//! Interactive geometry overlay, series filtering, legend controls, and SVG/PNG export for `VvChart`.

use std::collections::BTreeSet;
use std::fmt;

use crate::strings::{ComponentString, tr};
use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
use nsh_core::prelude::*;

use crate::theme::{AdaptiveUi, CODE_FONT_MONO, DIAGRAM_FONT_SANS, UiPalette};
use v_chart::{ChartHitMap, ChartHoverTarget, ChartKind, ChartSeriesMeta, ChartSpec, ThemePalette as ChartThemePalette};

/// Builds a resolved `v_chart::ThemePalette` from VibeValley's design tokens ([`UiPalette`]).
///
/// Charts sit unframed on the page, so text, axes and grid take the page's ink, muted, faint and
/// line tokens, flattened over `page` into concrete hex (zero CSS `var()`) so `resvg` renders them.
pub fn vv_chart_palette(dark: bool) -> ChartThemePalette {
    let ui = UiPalette::for_mode(dark);
    let mut palette = if dark { ChartThemePalette::dark() } else { ChartThemePalette::light() };
    palette.background = opaque_hex(ui.page, ui.page);
    palette.surface = opaque_hex(ui.side, ui.page);
    palette.text = opaque_hex(ui.ink, ui.page);
    palette.text_muted = opaque_hex(ui.muted, ui.page);
    palette.text_faint = opaque_hex(ui.faint, ui.page);
    // The grid is the page's hairline; the axis and borders twice as strong.
    palette.grid = opaque_hex(ui.line, ui.page);
    palette.axis = opaque_hex(
        Hsla {
            a: (ui.line.a * 2.0).min(1.0),
            ..ui.line
        },
        ui.page,
    );
    palette.border = palette.axis.clone();
    palette.font_family = DIAGRAM_FONT_SANS.to_owned();
    palette
}

/// `color` composited over the opaque `under`, as `#rrggbb`.
fn opaque_hex(color: Hsla, under: Hsla) -> String {
    let (top, bottom) = (Rgba::from(color), Rgba::from(under));
    let mix = |t: f32, b: f32| ((t * top.a + b * (1.0 - top.a)).clamp(0.0, 1.0) * 255.0).round() as u8;
    format!("#{:02x}{:02x}{:02x}", mix(top.r, bottom.r), mix(top.g, bottom.g), mix(top.b, bottom.b))
}

/// Injects `fallback_title` into `spec.title` when `spec.title` is missing or blank.
pub(crate) fn inject_chart_title(spec: &mut ChartSpec, fallback_title: Option<&str>) {
    let has_spec_title = spec.title.as_deref().map(str::trim).is_some_and(|t| !t.is_empty());
    if !has_spec_title && let Some(title) = fallback_title.map(str::trim).filter(|t| !t.is_empty()) {
        spec.title = Some(title.to_owned());
    }
}

/// Filters hidden series from a parsed [`ChartSpec`] while preserving each series' original color.
pub(crate) fn filter_chart_spec(spec: &ChartSpec, hidden_series: &BTreeSet<usize>, base_series: &[ChartSeriesMeta]) -> ChartSpec {
    let mut out = spec.clone();
    if hidden_series.is_empty() {
        return out;
    }

    let color_for =
        |idx: usize, existing: Option<String>| -> Option<String> { existing.or_else(|| base_series.iter().find(|m| m.index == idx).map(|m| m.color.clone())) };

    match &mut out.kind {
        ChartKind::Bar(bar) => {
            bar.series = bar
                .series
                .iter()
                .enumerate()
                .filter(|(i, _)| !hidden_series.contains(i))
                .map(|(i, s)| {
                    let mut cloned = s.clone();
                    cloned.color = color_for(i, cloned.color);
                    cloned
                })
                .collect();
        }
        ChartKind::Line(line) => {
            line.series = line
                .series
                .iter()
                .enumerate()
                .filter(|(i, _)| !hidden_series.contains(i))
                .map(|(i, s)| {
                    let mut cloned = s.clone();
                    cloned.color = color_for(i, cloned.color);
                    cloned
                })
                .collect();
        }
        ChartKind::Area(area) => {
            area.series = area
                .series
                .iter()
                .enumerate()
                .filter(|(i, _)| !hidden_series.contains(i))
                .map(|(i, s)| {
                    let mut cloned = s.clone();
                    cloned.color = color_for(i, cloned.color);
                    cloned
                })
                .collect();
        }
        ChartKind::Scatter(scatter) | ChartKind::Bubble(scatter) => {
            scatter.series = scatter
                .series
                .iter()
                .enumerate()
                .filter(|(i, _)| !hidden_series.contains(i))
                .map(|(i, s)| {
                    let mut cloned = s.clone();
                    cloned.color = color_for(i, cloned.color);
                    cloned
                })
                .collect();
        }
        ChartKind::Pie(pie) | ChartKind::Donut(pie) => {
            pie.slices = pie
                .slices
                .iter()
                .enumerate()
                .filter(|(i, _)| !hidden_series.contains(i))
                .map(|(i, s)| {
                    let mut cloned = s.clone();
                    cloned.color = color_for(i, cloned.color);
                    cloned
                })
                .collect();
        }
        ChartKind::Combo(combo) => {
            let bar_count = combo.bars.len();
            combo.bars = combo
                .bars
                .iter()
                .enumerate()
                .filter(|(i, _)| !hidden_series.contains(i))
                .map(|(i, s)| {
                    let mut cloned = s.clone();
                    cloned.color = color_for(i, cloned.color);
                    cloned
                })
                .collect();
            combo.lines = combo
                .lines
                .iter()
                .enumerate()
                .filter(|(i, _)| !hidden_series.contains(&(bar_count + i)))
                .map(|(i, s)| {
                    let mut cloned = s.clone();
                    cloned.color = color_for(bar_count + i, cloned.color);
                    cloned
                })
                .collect();
        }
        ChartKind::Heatmap(_) | ChartKind::Boxplot(_) | ChartKind::Histogram(_) | ChartKind::Sparkline(_) => {}
    }

    out
}

pub(crate) fn parse_hex_hsla(raw: &str, fallback: Hsla) -> Hsla {
    let trimmed = raw.trim().strip_prefix('#').unwrap_or(raw.trim());
    if trimmed.len() == 6
        && let Ok(val) = u32::from_str_radix(trimmed, 16)
    {
        return rgb(val).to_hsla();
    }
    if trimmed.len() == 3
        && let Ok(val) = u32::from_str_radix(trimmed, 16)
    {
        let r = ((val >> 8) & 0xf) * 17;
        let g = ((val >> 4) & 0xf) * 17;
        let b = (val & 0xf) * 17;
        return rgb((r << 16) | (g << 8) | b).to_hsla();
    }
    fallback
}

/// Renders the declarative vertical crosshair, datum markers, and clamped numerical tooltip.
pub(crate) fn render_chart_hover_overlay(hit_map: &ChartHitMap, target: &ChartHoverTarget, layout_w: f32, layout_h: f32) -> AnyElement {
    let w = layout_w.max(1.0);
    let h = layout_h.max(1.0);
    let mut overlay = view()
        .test_id("chart-overlay")
        .pointer_events(PointerEvents::None)
        .absolute()
        .inset_0()
        .overflow_hidden();

    if let Some(cross_x) = target.crosshair_x_norm {
        let plot_top = if hit_map.plot.height > 0.0 {
            ((hit_map.plot.y as f32) * h).clamp(0.0, h)
        } else {
            4.0
        };
        let plot_h = if hit_map.plot.height > 0.0 {
            ((hit_map.plot.height as f32) * h).clamp(8.0, (h - plot_top).max(8.0))
        } else {
            (h - 8.0).max(8.0)
        };
        let line_x = ((cross_x as f32) * w).clamp(1.0, (w - 2.0).max(1.0));
        overlay = overlay.child(
            view()
                .test_id("chart-crosshair")
                .absolute()
                .left(px(line_x))
                .top(px(plot_top))
                .w(px(1.0))
                .h(px(plot_h))
                .bg(AdaptiveUi::LINE),
        );
    }

    let is_dark = dark();
    let fallback_accent = UiPalette::for_mode(is_dark).accent;

    for entry in &target.entries {
        let color = parse_hex_hsla(&entry.color, fallback_accent);
        if let Some(rect) = entry.rect_norm {
            let rx = ((rect.x as f32) * w).clamp(0.0, w);
            let ry = ((rect.y as f32) * h).clamp(0.0, h);
            let rw = ((rect.width as f32) * w).clamp(2.0, (w - rx).max(2.0));
            let rh = ((rect.height as f32) * h).clamp(2.0, (h - ry).max(2.0));
            overlay = overlay.child(
                view()
                    .absolute()
                    .left(px(rx))
                    .top(px(ry))
                    .w(px(rw))
                    .h(px(rh))
                    .rounded_sm()
                    .border_1()
                    .border_color(color)
                    .bg(color.opacity(0.14)),
            );
        }
        let cx = ((entry.x_norm as f32) * w).clamp(4.0, (w - 4.0).max(4.0));
        let cy = ((entry.y_norm as f32) * h).clamp(4.0, (h - 4.0).max(4.0));
        overlay = overlay.child(
            view()
                .absolute()
                .left(px(cx - 4.5))
                .top(px(cy - 4.5))
                .w(px(9.0))
                .h(px(9.0))
                .rounded_full()
                .border_2()
                .border_color(color)
                .bg(AdaptiveUi::PAGE),
        );
    }

    // Clamp tooltip completely inside chart bounds.
    let tip_w = 188.0_f32.min((w - 8.0).max(96.0));
    let row_count = target.entries.len().max(1) as f32;
    let tip_h = (30.0 + row_count * 19.0).min((h - 8.0).max(36.0));
    let anchor_x = target.crosshair_x_norm.or_else(|| target.entries.first().map(|e| e.x_norm)).unwrap_or(0.5) as f32 * w;
    let anchor_y = target.entries.first().map(|e| e.y_norm).unwrap_or(0.35) as f32 * h;
    let max_x = (w - tip_w - 4.0).max(4.0);
    let max_y = (h - tip_h - 4.0).max(4.0);
    let prefer_right = anchor_x + 12.0 + tip_w <= w - 4.0;
    let tip_x = if prefer_right {
        (anchor_x + 12.0).clamp(4.0, max_x)
    } else {
        (anchor_x - 12.0 - tip_w).clamp(4.0, max_x)
    };
    let tip_y = (anchor_y - tip_h * 0.5).clamp(4.0, max_y);

    let mut rows = view()
        .test_id("chart-tooltip")
        .absolute()
        .left(px(tip_x))
        .top(px(tip_y))
        .w(px(tip_w))
        .overflow_hidden()
        .flex_col()
        .gap(px(3.0))
        .rounded_md()
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::PAGE)
        .px(px(8.0))
        .py(px(6.0))
        .child(
            text(target.title.clone())
                .font_family(DIAGRAM_FONT_SANS)
                .font_weight(FontWeight::SEMIBOLD)
                .text_size(px(11.0))
                .text_color(AdaptiveUi::INK),
        );

    for entry in target.entries.iter().take(6) {
        let dot_color = parse_hex_hsla(&entry.color, fallback_accent);
        let mut right = view().flex_row().items_center().gap(px(4.0)).flex_shrink_0().child(
            text(entry.formatted_value.clone())
                .font_family(CODE_FONT_MONO)
                .font_weight(FontWeight::SEMIBOLD)
                .text_size(px(11.0))
                .text_color(AdaptiveUi::INK)
                .tabular_nums(),
        );
        if let Some(delta_text) = &entry.formatted_delta {
            let delta_color = match entry.delta {
                Some(d) if d > 0.0 => AdaptiveUi::LEAF,
                Some(d) if d < 0.0 => AdaptiveUi::BERRY,
                _ => AdaptiveUi::MUTED,
            };
            right = right.child(
                text(delta_text.clone())
                    .font_family(CODE_FONT_MONO)
                    .text_size(px(10.0))
                    .text_color(delta_color)
                    .tabular_nums(),
            );
        }

        rows = rows.child(
            view()
                .flex_row()
                .items_center()
                .justify_between()
                .gap(px(6.0))
                .child(
                    view()
                        .flex_row()
                        .items_center()
                        .gap(px(5.0))
                        .min_w(px(0.0))
                        .flex_1()
                        .child(view().w(px(7.0)).h(px(7.0)).rounded_full().bg(dot_color).flex_none())
                        .child(
                            text(entry.series_name.clone())
                                .font_family(DIAGRAM_FONT_SANS)
                                .text_size(px(11.0))
                                .text_color(AdaptiveUi::MUTED)
                                .truncate(),
                        ),
                )
                .child(right),
        );
    }

    overlay.child(rows).into_element()
}

/// Renders interactive series legend pills (`Click` toggles visibility, `Alt/Option+Click` solos).
pub(crate) fn render_chart_legend(
    series: &[ChartSeriesMeta],
    hidden_series: &BTreeSet<usize>,
    on_toggle: impl Fn(usize, bool) + Clone + 'static,
) -> AnyElement {
    let is_dark = dark();
    let fallback_accent = UiPalette::for_mode(is_dark).accent;
    let solo_hint = SharedString::from(tr(ComponentString::ChartLegendSolo));

    let mut container = view()
        .test_id("chart-legend")
        .flex_row()
        .flex_wrap()
        .items_center()
        .gap(px(6.0))
        .mb(px(4.0))
        .px(px(2.0));

    for item in series {
        let idx = item.index;
        let is_hidden = hidden_series.contains(&idx);
        let color = parse_hex_hsla(&item.color, fallback_accent);
        let toggle = on_toggle.clone();
        let name = SharedString::from(item.name.clone());

        let mut pill = view()
            .test_id(&format!("chart-legend-item-{idx}"))
            .role(AccessibilityRole::Button)
            .label(name.clone())
            .flex_row()
            .items_center()
            .gap(px(5.0))
            .rounded_sm()
            .border_1()
            .border_color(if is_hidden { UiPalette::for_mode(is_dark).line } else { color.opacity(0.35) })
            .bg(if is_hidden { AdaptiveUi::SIDE } else { AdaptiveUi::PAGE })
            .px(px(7.0))
            .py(px(2.0))
            .cursor_pointer()
            .opacity(if is_hidden { 0.48 } else { 1.0 })
            .hover(|s| s.bg(AdaptiveUi::HOVER))
            .on_press(move |ev: &PressEvent| {
                toggle(idx, ev.modifiers.alt);
            })
            .child(view().w(px(7.0)).h(px(7.0)).rounded_full().bg(color));

        let mut label_el =
            text(name)
                .font_family(DIAGRAM_FONT_SANS)
                .text_size(px(11.0))
                .text_color(if is_hidden { AdaptiveUi::MUTED } else { AdaptiveUi::INK });
        if is_hidden {
            label_el = label_el.line_through();
        }
        pill = pill.child(label_el).tooltip(render_legend_hint(solo_hint.clone()));
        container = container.child(pill);
    }

    container.into_element()
}

/// The legend's click/Alt+click hint as a hover bubble (ink pill, page text), matching the workbench `Bubble`.
fn render_legend_hint(hint: SharedString) -> AnyElement {
    view()
        .test_id("chart-legend-hint")
        .max_w(px(288.0))
        .rounded_md()
        .bg(AdaptiveUi::INK)
        .px(px(10.0))
        .py(px(6.0))
        .child(text(hint).font_family(DIAGRAM_FONT_SANS).text_size(px(11.0)).text_color(AdaptiveUi::PAGE))
        .into_element()
}

/// Applies an interactive legend toggle (`alt_solo = true` solos/un-solos; otherwise toggles `idx`).
pub(crate) fn toggle_series_visibility(hidden: &mut BTreeSet<usize>, idx: usize, total: usize, alt_solo: bool) {
    if alt_solo {
        let is_currently_solo = hidden.len() + 1 == total && !hidden.contains(&idx);
        hidden.clear();
        if !is_currently_solo {
            for i in 0..total {
                if i != idx {
                    hidden.insert(i);
                }
            }
        }
    } else if !hidden.remove(&idx) {
        hidden.insert(idx);
    }
}

/// Errors returned when rasterizing an SVG document into a PNG data URL.
#[derive(Debug)]
pub enum SvgRasterError {
    /// SVG rasterization via `nsh_core::svg` failed.
    Rasterize(nsh_core::svg::Error),
    /// Raster width or height was zero.
    EmptyDimensions,
    /// Raster byte size overflowed `usize`.
    DimensionsOverflow,
    /// Premultiplied RGBA buffer was shorter than `width * height * 4`.
    TruncatedBuffer,
    /// Encoding the straight RGBA buffer to PNG failed.
    PngEncode(image::ImageError),
}

impl fmt::Display for SvgRasterError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Rasterize(err) => write!(f, "{err}"),
            Self::EmptyDimensions => f.write_str("empty raster dimensions"),
            Self::DimensionsOverflow => f.write_str("raster dimensions overflow"),
            Self::TruncatedBuffer => f.write_str("truncated RGBA buffer"),
            Self::PngEncode(err) => write!(f, "PNG encode failed: {err}"),
        }
    }
}

impl std::error::Error for SvgRasterError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Rasterize(err) => Some(err),
            Self::PngEncode(err) => Some(err),
            Self::EmptyDimensions | Self::DimensionsOverflow | Self::TruncatedBuffer => None,
        }
    }
}

impl From<nsh_core::svg::Error> for SvgRasterError {
    fn from(err: nsh_core::svg::Error) -> Self {
        Self::Rasterize(err)
    }
}

impl From<image::ImageError> for SvgRasterError {
    fn from(err: image::ImageError) -> Self {
        Self::PngEncode(err)
    }
}

/// Rasterizes an SVG string at `scale` (e.g. `2.0` for retina PNG) into a `data:image/png;base64,...` URI.
pub fn rasterize_svg_to_png_data_url(svg: &str, scale: f32) -> Result<String, SvgRasterError> {
    let raster = nsh_core::svg::rasterize_scaled(svg.as_bytes(), scale.clamp(0.5, 4.0))?;
    let png = encode_premultiplied_rgba_png(raster.width, raster.height, &raster.pixels)?;
    Ok(format!("data:image/png;base64,{}", BASE64.encode(&png)))
}

fn encode_premultiplied_rgba_png(width: u32, height: u32, premul_rgba: &[u8]) -> Result<Vec<u8>, SvgRasterError> {
    use image::codecs::png::{CompressionType, FilterType, PngEncoder};
    use image::{ExtendedColorType, ImageEncoder};

    if width == 0 || height == 0 {
        return Err(SvgRasterError::EmptyDimensions);
    }
    let expected = (width as usize)
        .checked_mul(height as usize)
        .and_then(|px| px.checked_mul(4))
        .ok_or(SvgRasterError::DimensionsOverflow)?;
    if premul_rgba.len() < expected {
        return Err(SvgRasterError::TruncatedBuffer);
    }

    let mut straight = Vec::with_capacity(expected);
    for px in premul_rgba[..expected].as_chunks::<4>().0 {
        let a = u16::from(px[3]);
        if a == 0 {
            straight.extend_from_slice(&[0, 0, 0, 0]);
        } else if a == 255 {
            straight.extend_from_slice(px);
        } else {
            let r = ((u16::from(px[0]) * 255 + a / 2) / a).min(255) as u8;
            let g = ((u16::from(px[1]) * 255 + a / 2) / a).min(255) as u8;
            let b = ((u16::from(px[2]) * 255 + a / 2) / a).min(255) as u8;
            straight.extend_from_slice(&[r, g, b, px[3]]);
        }
    }

    let mut png = Vec::with_capacity(expected / 8 + 256);
    let encoder = PngEncoder::new_with_quality(&mut png, CompressionType::Fast, FilterType::Adaptive);
    encoder.write_image(&straight, width, height, ExtendedColorType::Rgba8)?;
    Ok(png)
}

/// Typed SVG & optional retina PNG export result returned by [`VvRichExport`].
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvRichExportResult {
    /// Whether rendering succeeded.
    pub ok: bool,
    /// Rendered SVG markup when `ok` is `true`.
    pub svg: Option<SharedString>,
    /// Optional 2x retina PNG data URL when `include_png` was requested.
    pub png_data_url: Option<SharedString>,
    /// Intrinsic SVG width in points.
    pub width: Option<f64>,
    /// Intrinsic SVG height in points.
    pub height: Option<f64>,
    /// Human-readable error message when `ok` is `false`.
    pub error: Option<SharedString>,
}

/// Typed Mermaid preview result returned by [`VvRichExport::render_diagram_preview`].
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvDiagramPreviewResult {
    /// Whether Mermaid rendering succeeded.
    pub ok: bool,
    /// Rendered SVG markup when `ok` is `true`.
    pub svg: Option<SharedString>,
    /// Intrinsic SVG width in points.
    pub width: Option<f64>,
    /// Intrinsic SVG height in points.
    pub height: Option<f64>,
    /// Human-readable parse/layout error when `ok` is `false`.
    pub error: Option<SharedString>,
}

/// Typed LaTeX check result returned by [`VvRichExport::check_math`].
#[derive(Debug, Clone, Default, PartialEq, Eq, JsObject)]
pub struct VvMathCheckResult {
    /// Whether the LaTeX expression typesets cleanly.
    pub ok: bool,
    /// Typesetting error detail when `ok` is `false`.
    pub error: Option<SharedString>,
}

/// One tabular series extracted from a chart specification for CSV/table preview.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvChartTableSeries {
    /// Series display name.
    pub name: SharedString,
    /// Numeric values aligned with `labels`.
    pub data: Vec<f64>,
}

/// Tabular labels and series extracted from a chart specification.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvChartTableData {
    /// Category labels along the primary axis.
    pub labels: Vec<SharedString>,
    /// Numeric series columns.
    pub series: Vec<VvChartTableSeries>,
}

/// Native SVG & PNG export helpers for charts and Mermaid diagrams, registered on `"vibevalley/rich"`.
#[module]
pub struct VvRichExport;

#[module(flat)]
impl VvRichExport {
    /// Renders a chart spec to SVG and optional retina PNG data URL (`include_png`).
    pub fn export_chart(spec: String, dark: bool, include_png: bool) -> VvRichExportResult {
        let mut parsed = match v_chart::parse_spec(&spec) {
            Ok(parsed) => parsed,
            Err(err) => {
                return VvRichExportResult {
                    ok: false,
                    error: Some(SharedString::from(err.to_string())),
                    ..Default::default()
                };
            }
        };
        let options = v_chart::RenderOptions::default().with_theme(v_chart::ThemeMode::resolved(vv_chart_palette(dark)));
        let rendered = match v_chart::render(&parsed, &options) {
            Ok(r) => r,
            Err(err) => {
                return VvRichExportResult {
                    ok: false,
                    error: Some(SharedString::from(err.to_string())),
                    ..Default::default()
                };
            }
        };
        let _ = &mut parsed;
        let png_data_url = if include_png {
            rasterize_svg_to_png_data_url(&rendered.svg, 2.0).ok().map(SharedString::from)
        } else {
            None
        };
        VvRichExportResult {
            ok: true,
            svg: Some(SharedString::from(rendered.svg)),
            png_data_url,
            width: Some(rendered.width),
            height: Some(rendered.height),
            error: None,
        }
    }

    /// Renders a Mermaid diagram to SVG and optional retina PNG data URL (`include_png`).
    pub fn export_diagram(source: String, dark: bool, include_png: bool) -> VvRichExportResult {
        match crate::diagram::render_diagram(&source, dark) {
            Ok(rendered) => {
                let png_data_url = if include_png {
                    rasterize_svg_to_png_data_url(&rendered.svg, 2.0).ok().map(SharedString::from)
                } else {
                    None
                };
                VvRichExportResult {
                    ok: true,
                    svg: Some(SharedString::from(rendered.svg)),
                    png_data_url,
                    width: Some(f64::from(rendered.width)),
                    height: Some(f64::from(rendered.height)),
                    error: None,
                }
            }
            Err(err) => VvRichExportResult {
                ok: false,
                error: Some(SharedString::from(err.message)),
                ..Default::default()
            },
        }
    }

    /// Renders a Mermaid preview SVG payload (used by interactive split editor & lightbox).
    pub fn render_diagram_preview(source: String, dark: bool) -> VvDiagramPreviewResult {
        match crate::diagram::render_diagram(&source, dark) {
            Ok(rendered) => VvDiagramPreviewResult {
                ok: true,
                svg: Some(SharedString::from(rendered.svg)),
                width: Some(f64::from(rendered.width)),
                height: Some(f64::from(rendered.height)),
                error: None,
            },
            Err(err) => VvDiagramPreviewResult {
                ok: false,
                error: Some(SharedString::from(err.message)),
                ..Default::default()
            },
        }
    }

    /// The difference mask of a before and an after screenshot (each a local path, `file://` or `data:` URI), both
    /// scaled to at most `max_width` wide; remembered per pair while neither changes. Computed off the UI thread.
    pub async fn image_diff_mask(before: String, after: String, max_width: u32) -> crate::image_diff::VvImageDiffMask {
        crate::image_diff::image_diff_mask(before, after, max_width).await
    }

    /// Extracts tabular labels and numeric series from a JSON/JSONC chart specification.
    pub fn chart_table_data(spec: String) -> Option<VvChartTableData> {
        let parsed = v_chart::parse_spec(&spec).ok()?;
        let (labels, series): (Vec<SharedString>, Vec<VvChartTableSeries>) = match parsed.kind {
            ChartKind::Bar(bar) => (
                bar.categories.into_iter().map(SharedString::from).collect(),
                bar.series
                    .into_iter()
                    .map(|s| VvChartTableSeries {
                        name: SharedString::from(s.name),
                        data: s.data.into_iter().map(|n| n.filter(|v| v.is_finite()).unwrap_or(0.0)).collect(),
                    })
                    .collect(),
            ),
            ChartKind::Line(line) => (
                line.categories.into_iter().map(SharedString::from).collect(),
                line.series
                    .into_iter()
                    .map(|s| VvChartTableSeries {
                        name: SharedString::from(s.name),
                        data: s.data.into_iter().map(|n| n.filter(|v| v.is_finite()).unwrap_or(0.0)).collect(),
                    })
                    .collect(),
            ),
            ChartKind::Area(area) => (
                area.categories.into_iter().map(SharedString::from).collect(),
                area.series
                    .into_iter()
                    .map(|s| VvChartTableSeries {
                        name: SharedString::from(s.name),
                        data: s.data.into_iter().map(|n| n.filter(|v| v.is_finite()).unwrap_or(0.0)).collect(),
                    })
                    .collect(),
            ),
            ChartKind::Combo(combo) => {
                let mut cols: Vec<VvChartTableSeries> = combo
                    .bars
                    .into_iter()
                    .map(|s| VvChartTableSeries {
                        name: SharedString::from(s.name),
                        data: s.data.into_iter().map(|n| n.filter(|v| v.is_finite()).unwrap_or(0.0)).collect(),
                    })
                    .collect();
                cols.extend(combo.lines.into_iter().map(|s| VvChartTableSeries {
                    name: SharedString::from(s.name),
                    data: s.data.into_iter().map(|n| n.filter(|v| v.is_finite()).unwrap_or(0.0)).collect(),
                }));
                (combo.categories.into_iter().map(SharedString::from).collect(), cols)
            }
            ChartKind::Pie(pie) | ChartKind::Donut(pie) => (
                pie.slices.iter().map(|s| SharedString::from(s.label.clone())).collect(),
                vec![VvChartTableSeries {
                    name: SharedString::from("Value"),
                    data: pie.slices.into_iter().map(|s| if s.value.is_finite() { s.value } else { 0.0 }).collect(),
                }],
            ),
            _ => return None,
        };
        Some(VvChartTableData { labels, series })
    }

    /// Typesets a LaTeX formula and returns `{ ok, error? }` so editors can show why it stays source.
    pub fn check_math(source: String, display: bool) -> VvMathCheckResult {
        match crate::math::math_render_error(&source, display) {
            None => VvMathCheckResult { ok: true, error: None },
            Some(error) => VvMathCheckResult {
                ok: false,
                error: Some(SharedString::from(error)),
            },
        }
    }

    /// Validates and inspects a Dolly 2D scene spec or `@dolly/2d` script via pure-Rust `v-dolly`.
    pub fn inspect_dolly(source: String, time_secs: f64, dark: bool) -> crate::motion_stage::VvMotionInspectResult {
        crate::motion_stage::inspect_motion_stage(&source, time_secs, dark)
    }

    /// Instruments an interactive SVG stage with theme tokens, `state_json`, and `active_step`
    /// and returns `{ ok, svg, width, height, hitMap }` JSON.
    pub fn inspect_svg_stage(svg_markup: String, state_json: Option<String>, active_step: Option<u32>, dark: bool) -> String {
        match crate::svg_stage_hit::prepare_svg_stage(&svg_markup, state_json.as_deref(), active_step, dark) {
            Ok(prepared) => serde_json::json!({
                "ok": true,
                "svg": prepared.svg,
                "width": prepared.width,
                "height": prepared.height,
                "hitMap": prepared.hit_map,
            })
            .to_string(),
            Err(err) => serde_json::json!({ "ok": false, "error": err.to_string() }).to_string(),
        }
    }
}

pub(crate) fn render_chart_all_hidden_placeholder() -> AnyElement {
    view()
        .test_id("chart-all-hidden")
        .flex_row()
        .items_center()
        .justify_center()
        .rounded_md()
        .border_1()
        .border_color(AdaptiveUi::LINE)
        .bg(AdaptiveUi::SIDE)
        .px(px(16.0))
        .py(px(28.0))
        .child(
            text(tr(ComponentString::ChartLegendSolo))
                .font_family(DIAGRAM_FONT_SANS)
                .text_size(px(12.0))
                .text_color(AdaptiveUi::MUTED),
        )
        .into_element()
}

#[cfg(test)]
mod png_tests {
    use super::*;

    #[test]
    fn encode_premultiplied_rgba_png_compresses_solid_raster() {
        // 256x256 RGBA = 262,144 raw bytes; compressed PNG should be orders of magnitude smaller.
        let raw = vec![0x80u8; 256 * 256 * 4];
        let png = encode_premultiplied_rgba_png(256, 256, &raw).expect("valid PNG");
        assert!(png.starts_with(b"\x89PNG\r\n\x1a\n"));
        assert!(png.len() < 4096, "expected compressed PNG, got {} bytes", png.len());
    }
}
