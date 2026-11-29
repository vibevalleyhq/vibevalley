//! Pure-vector SVG renderer for `BlockKind::Chart` (`bar`, `line`, `area`) in PDF exports.

use std::fmt::Write as _;

use vibevalley_protocol::DocChartSeries;

const CHART_WIDTH: f64 = 640.0;
const CHART_HEIGHT: f64 = 300.0;
const SERIES_COLORS: [&str; 6] = ["#4D7A2A", "#2C6AA3", "#D9822B", "#A83A2C", "#6E56CF", "#0D9488"];

pub(crate) fn render_chart_svg(title: Option<&str>, kind: &str, labels: &[String], series: &[DocChartSeries]) -> String {
    let mut svg = String::with_capacity(2048);
    let _ = writeln!(
        svg,
        r#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {CHART_WIDTH} {CHART_HEIGHT}" width="{CHART_WIDTH}" height="{CHART_HEIGHT}">"#,
    );
    let _ = writeln!(
        svg,
        r##"<rect x="0.5" y="0.5" width="{w}" height="{h}" rx="8" fill="#FFFFFF" stroke="#E5DDD0"/>"##,
        w = CHART_WIDTH - 1.0,
        h = CHART_HEIGHT - 1.0,
    );

    let has_title = title.is_some_and(|t| !t.trim().is_empty());
    let has_legend = series.len() > 1;
    let top_pad = if has_title { 44.0 } else { 24.0 };
    let bottom_pad = if has_legend { 54.0 } else { 36.0 };
    let left_pad = 54.0;
    let right_pad = 22.0;
    let plot_w = (CHART_WIDTH - left_pad - right_pad).max(40.0);
    let plot_h = (CHART_HEIGHT - top_pad - bottom_pad).max(40.0);

    if let Some(t) = title.map(str::trim).filter(|t| !t.is_empty()) {
        let _ = writeln!(
            svg,
            r##"<text x="18" y="26" font-family="PingFang SC, Helvetica Neue, sans-serif" font-size="13" font-weight="600" fill="#1F1914">{}</text>"##,
            escape_xml(t),
        );
    }

    let (min_val, max_val) = compute_bounds(series);
    let tick_count = 4usize;
    for i in 0..=tick_count {
        let frac = i as f64 / tick_count as f64;
        let y = top_pad + plot_h * (1.0 - frac);
        let val = min_val + (max_val - min_val) * frac;
        let _ = writeln!(
            svg,
            r##"<line x1="{left_pad:.1}" y1="{y:.1}" x2="{x2:.1}" y2="{y:.1}" stroke="#EDE7DC" stroke-width="1"/>"##,
            x2 = left_pad + plot_w,
        );
        let _ = writeln!(
            svg,
            r##"<text x="{tx:.1}" y="{ty:.1}" text-anchor="end" font-family="Menlo, monospace" font-size="9.5" fill="#6E6257">{}</text>"##,
            format_tick(val),
            tx = left_pad - 8.0,
            ty = y + 3.0,
        );
    }

    let n_cats = labels.len().max(series.iter().map(|s| s.data.len()).max().unwrap_or(0)).max(1);
    let y_of = |v: f64| -> f64 {
        let span = (max_val - min_val).max(1e-9);
        let norm = ((v - min_val) / span).clamp(0.0, 1.0);
        top_pad + plot_h * (1.0 - norm)
    };
    let zero_y = y_of(0.0);

    match kind.trim().to_ascii_lowercase().as_str() {
        "line" | "area" => {
            let is_area = kind.trim().eq_ignore_ascii_case("area");
            for (s_idx, s) in series.iter().enumerate() {
                let color = SERIES_COLORS[s_idx % SERIES_COLORS.len()];
                let mut pts = Vec::with_capacity(n_cats);
                for c_idx in 0..n_cats {
                    let x = if n_cats == 1 {
                        left_pad + plot_w * 0.5
                    } else {
                        left_pad + (c_idx as f64 / (n_cats - 1) as f64) * plot_w
                    };
                    let val = s.data.get(c_idx).map_or(0.0, |n| n.0);
                    let val = if val.is_finite() { val } else { 0.0 };
                    pts.push((x, y_of(val)));
                }
                if is_area && !pts.is_empty() {
                    let mut poly = String::new();
                    let _ = write!(poly, "{:.1},{:.1} ", pts[0].0, zero_y);
                    for (px, py) in &pts {
                        let _ = write!(poly, "{px:.1},{py:.1} ");
                    }
                    let last = pts[pts.len() - 1];
                    let _ = write!(poly, "{:.1},{:.1}", last.0, zero_y);
                    let _ = writeln!(svg, r#"<polygon points="{poly}" fill="{color}" fill-opacity="0.16"/>"#);
                }
                if !pts.is_empty() {
                    let line_pts: String = pts.iter().map(|(x, y)| format!("{x:.1},{y:.1}")).collect::<Vec<_>>().join(" ");
                    let _ = writeln!(
                        svg,
                        r#"<polyline points="{line_pts}" fill="none" stroke="{color}" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>"#,
                    );
                    for (px, py) in &pts {
                        let _ = writeln!(
                            svg,
                            r##"<circle cx="{px:.1}" cy="{py:.1}" r="3.2" fill="#FFFFFF" stroke="{color}" stroke-width="1.8"/>"##
                        );
                    }
                }
            }
        }
        _ => {
            let n_series = series.len().max(1);
            let group_w = plot_w / n_cats as f64;
            let usable_w = (group_w * 0.68).max(8.0);
            let bar_w = (usable_w / n_series as f64).max(3.0);
            for (s_idx, s) in series.iter().enumerate() {
                let color = SERIES_COLORS[s_idx % SERIES_COLORS.len()];
                for c_idx in 0..n_cats {
                    let val = s.data.get(c_idx).map_or(0.0, |n| n.0);
                    let val = if val.is_finite() { val } else { 0.0 };
                    let y = y_of(val);
                    let top = y.min(zero_y);
                    let h = (y - zero_y).abs().max(1.5);
                    let group_start = left_pad + c_idx as f64 * group_w + (group_w - usable_w) * 0.5;
                    let x = group_start + s_idx as f64 * bar_w;
                    let _ = writeln!(
                        svg,
                        r#"<rect x="{x:.1}" y="{top:.1}" width="{w:.1}" height="{h:.1}" rx="2" fill="{color}"/>"#,
                        w = (bar_w - 2.0).max(2.0),
                    );
                }
            }
        }
    }

    for c_idx in 0..labels.len() {
        let x = if matches!(kind.trim().to_ascii_lowercase().as_str(), "line" | "area") && n_cats > 1 {
            left_pad + (c_idx as f64 / (n_cats - 1) as f64) * plot_w
        } else {
            left_pad + (c_idx as f64 + 0.5) * (plot_w / n_cats as f64)
        };
        let label = labels.get(c_idx).map(String::as_str).unwrap_or("");
        let _ = writeln!(
            svg,
            r##"<text x="{x:.1}" y="{y:.1}" text-anchor="middle" font-family="PingFang SC, Helvetica Neue, sans-serif" font-size="10" fill="#5E5247">{}</text>"##,
            escape_xml(label),
            y = top_pad + plot_h + 16.0,
        );
    }

    if has_legend {
        let mut lx = left_pad;
        let ly = CHART_HEIGHT - 16.0;
        for (s_idx, s) in series.iter().enumerate() {
            let color = SERIES_COLORS[s_idx % SERIES_COLORS.len()];
            let _ = writeln!(svg, r#"<rect x="{lx:.1}" y="{:.1}" width="8" height="8" rx="2" fill="{color}"/>"#, ly - 7.0);
            let _ = writeln!(
                svg,
                r##"<text x="{:.1}" y="{ly:.1}" font-family="PingFang SC, Helvetica Neue, sans-serif" font-size="10" fill="#4A4037">{}</text>"##,
                lx + 12.0,
                escape_xml(&s.name),
            );
            lx += 24.0 + (s.name.chars().count() as f64 * 7.0).max(32.0);
            if lx > CHART_WIDTH - 40.0 {
                break;
            }
        }
    }

    svg.push_str("</svg>\n");
    svg
}

fn compute_bounds(series: &[DocChartSeries]) -> (f64, f64) {
    let mut min_v = 0.0f64;
    let mut max_v = 0.0f64;
    for s in series {
        for v in &s.data {
            if v.0.is_finite() {
                min_v = min_v.min(v.0);
                max_v = max_v.max(v.0);
            }
        }
    }
    if (max_v - min_v).abs() < 1e-9 {
        max_v = min_v + 10.0;
    }
    (min_v, max_v * 1.1)
}

fn format_tick(v: f64) -> String {
    if (v - v.round()).abs() < 0.05 {
        format!("{:.0}", v.round())
    } else {
        format!("{v:.1}")
    }
}

fn escape_xml(input: &str) -> String {
    let mut out = String::with_capacity(input.len());
    for ch in input.chars() {
        match ch {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '"' => out.push_str("&quot;"),
            '\'' => out.push_str("&apos;"),
            c if c.is_control() && c != '\n' && c != '\t' => {}
            c => out.push(c),
        }
    }
    out
}
