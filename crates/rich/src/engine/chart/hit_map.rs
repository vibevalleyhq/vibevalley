//! Normalized geometry hit-test map emitted alongside chart SVG output.

use std::collections::BTreeSet;
use std::f64::consts::{FRAC_PI_2, TAU};

use crate::engine::chart::layout::Rect;
use crate::engine::chart::scale::format_value;
use crate::engine::chart::spec::{AxisSpec, NumberFormat};

/// Normalized `[0.0, 1.0]` rectangle relative to the rendered SVG viewport `(width, height)`.
#[derive(Debug, Clone, Copy, PartialEq, Default)]
pub struct NormRect {
    pub x: f64,
    pub y: f64,
    pub width: f64,
    pub height: f64,
}

impl NormRect {
    pub fn from_svg(rect: Rect, width: f64, height: f64) -> Self {
        let w = width.max(1.0);
        let h = height.max(1.0);
        Self {
            x: (rect.x / w).clamp(0.0, 1.0),
            y: (rect.y / h).clamp(0.0, 1.0),
            width: (rect.width / w).clamp(0.0, 1.0),
            height: (rect.height / h).clamp(0.0, 1.0),
        }
    }

    pub fn contains(self, nx: f64, ny: f64) -> bool {
        nx >= self.x && nx <= self.x + self.width && ny >= self.y && ny <= self.y + self.height
    }
}

/// Series metadata preserved for interactive legends and tooltips.
#[derive(Debug, Clone, PartialEq)]
pub struct ChartSeriesMeta {
    pub index: usize,
    pub name: String,
    pub color: String,
}

/// Single datum coordinate and formatted telemetry inside a vertical category/X column.
#[derive(Debug, Clone, PartialEq)]
pub struct ChartDatumHit {
    pub series_index: usize,
    pub series_name: String,
    pub color: String,
    pub value: Option<f64>,
    pub formatted_value: String,
    pub delta: Option<f64>,
    pub formatted_delta: Option<String>,
    pub x_norm: f64,
    pub y_norm: f64,
    pub rect_norm: Option<NormRect>,
}

/// Vertical crosshair column grouping all series values at one X category/coordinate.
#[derive(Debug, Clone, PartialEq)]
pub struct ChartColumnHit {
    pub index: usize,
    pub label: String,
    pub x_norm: f64,
    pub band_x0: f64,
    pub band_x1: f64,
    pub entries: Vec<ChartDatumHit>,
}

/// Polar sector metadata for pie/donut slice hit testing.
#[derive(Debug, Clone, PartialEq)]
pub struct PieSectorGeometry {
    pub cx_norm: f64,
    pub cy_norm: f64,
    pub inner_r_norm: f64,
    pub outer_r_norm: f64,
    pub start_rad: f64,
    pub end_rad: f64,
    pub percent: f64,
}

/// Individual 2D hit target (horizontal bars, scatter/bubble points, pie/donut slices, heatmap cells, stats).
#[derive(Debug, Clone, PartialEq)]
pub struct ChartPointHit {
    pub series_index: usize,
    pub series_name: String,
    pub category: String,
    pub color: String,
    pub value: f64,
    pub formatted_value: String,
    pub delta: Option<f64>,
    pub formatted_delta: Option<String>,
    pub x_norm: f64,
    pub y_norm: f64,
    pub rect_norm: Option<NormRect>,
    pub pie_sector: Option<PieSectorGeometry>,
}

/// Result of hit-testing a normalized `(nx, ny)` cursor position against a [`ChartHitMap`].
#[derive(Debug, Clone, PartialEq)]
pub struct ChartHoverTarget {
    pub title: String,
    pub crosshair_x_norm: Option<f64>,
    pub entries: Vec<ChartDatumHit>,
}

/// Structured hit-test geometry emitted alongside rendered SVG output.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct ChartHitMap {
    pub width: f64,
    pub height: f64,
    pub plot: NormRect,
    pub categories: Vec<String>,
    pub series: Vec<ChartSeriesMeta>,
    pub columns: Vec<ChartColumnHit>,
    pub points: Vec<ChartPointHit>,
}

impl ChartHitMap {
    pub fn new(width: f64, height: f64) -> Self {
        Self {
            width: width.max(1.0),
            height: height.max(1.0),
            plot: NormRect::default(),
            categories: Vec::new(),
            series: Vec::new(),
            columns: Vec::new(),
            points: Vec::new(),
        }
    }

    pub fn set_plot(&mut self, plot: Rect) {
        self.plot = NormRect::from_svg(plot, self.width, self.height);
    }

    pub fn push_series(&mut self, index: usize, name: impl Into<String>, color: impl Into<String>) {
        self.series.push(ChartSeriesMeta {
            index,
            name: name.into(),
            color: color.into(),
        });
    }

    pub fn norm_x(&self, x: f64) -> f64 {
        (x / self.width).clamp(0.0, 1.0)
    }

    pub fn norm_y(&self, y: f64) -> f64 {
        (y / self.height).clamp(0.0, 1.0)
    }

    pub fn norm_rect(&self, x: f64, y: f64, w: f64, h: f64) -> NormRect {
        NormRect::from_svg(Rect { x, y, width: w, height: h }, self.width, self.height)
    }

    /// Resolves the hovered column or point at normalized coordinates `(nx, ny)` in `[0.0, 1.0]`.
    pub fn hit_test(&self, nx: f64, ny: f64, hidden_series: &BTreeSet<usize>) -> Option<ChartHoverTarget> {
        if !nx.is_finite() || !ny.is_finite() || !(0.0..=1.0).contains(&nx) || !(0.0..=1.0).contains(&ny) {
            return None;
        }
        if self.plot.width > 0.0 && self.plot.height > 0.0 {
            let pad = 0.025;
            if nx < self.plot.x - pad || nx > self.plot.x + self.plot.width + pad || ny < self.plot.y - pad || ny > self.plot.y + self.plot.height + pad {
                return None;
            }
        }

        if !self.columns.is_empty() {
            let col = self
                .columns
                .iter()
                .find(|c| nx >= c.band_x0 && nx <= c.band_x1)
                .or_else(|| self.columns.iter().min_by(|a, b| (a.x_norm - nx).abs().total_cmp(&(b.x_norm - nx).abs())))?;
            let entries: Vec<ChartDatumHit> = col
                .entries
                .iter()
                .filter(|e| !hidden_series.contains(&e.series_index) && e.value.is_some())
                .cloned()
                .collect();
            if entries.is_empty() {
                return None;
            }
            return Some(ChartHoverTarget {
                title: col.label.clone(),
                crosshair_x_norm: Some(col.x_norm),
                entries,
            });
        }

        if !self.points.is_empty() {
            if let Some(pt) = self
                .points
                .iter()
                .find(|p| !hidden_series.contains(&p.series_index) && p.rect_norm.is_some_and(|r| r.contains(nx, ny)))
            {
                return Some(point_to_target(pt, None));
            }

            if let Some(pt) = self.points.iter().find(|p| {
                !hidden_series.contains(&p.series_index) && p.pie_sector.as_ref().is_some_and(|sec| hit_pie_sector(sec, nx, ny, self.width, self.height))
            }) {
                return Some(point_to_target(pt, None));
            }

            // Nearest scatter/bubble point in aspect-adjusted distance.
            let aspect = self.width / self.height;
            let best = self
                .points
                .iter()
                .filter(|p| !hidden_series.contains(&p.series_index))
                .map(|p| {
                    let dx = (p.x_norm - nx) * aspect;
                    let dy = p.y_norm - ny;
                    (p, (dx * dx + dy * dy).sqrt())
                })
                .filter(|(_, dist)| *dist <= 0.085)
                .min_by(|a, b| a.1.total_cmp(&b.1));

            if let Some((pt, _)) = best {
                return Some(point_to_target(pt, Some(pt.x_norm)));
            }
        }

        None
    }
}

fn point_to_target(pt: &ChartPointHit, crosshair_x_norm: Option<f64>) -> ChartHoverTarget {
    ChartHoverTarget {
        title: pt.category.clone(),
        crosshair_x_norm,
        entries: vec![ChartDatumHit {
            series_index: pt.series_index,
            series_name: pt.series_name.clone(),
            color: pt.color.clone(),
            value: Some(pt.value),
            formatted_value: pt.formatted_value.clone(),
            delta: pt.delta,
            formatted_delta: pt.formatted_delta.clone(),
            x_norm: pt.x_norm,
            y_norm: pt.y_norm,
            rect_norm: pt.rect_norm,
        }],
    }
}

fn hit_pie_sector(sec: &PieSectorGeometry, nx: f64, ny: f64, width: f64, height: f64) -> bool {
    let min_dim = width.min(height).max(1.0);
    let dx = (nx - sec.cx_norm) * (width / min_dim);
    let dy = (ny - sec.cy_norm) * (height / min_dim);
    let r = dx.hypot(dy);
    if r < sec.inner_r_norm || r > sec.outer_r_norm {
        return false;
    }
    let mut angle = dy.atan2(dx);
    // Pie starts at -FRAC_PI_2 and sweeps clockwise through TAU.
    while angle < -FRAC_PI_2 - 1e-6 {
        angle += TAU;
    }
    while angle > sec.end_rad + 1e-6 && angle - TAU >= -FRAC_PI_2 - 1e-6 {
        angle -= TAU;
    }
    angle >= sec.start_rad - 1e-6 && angle <= sec.end_rad + 1e-6
}

/// Computes delta against the previous non-null value in the same series and formats both.
pub(crate) fn format_value_and_delta(val: f64, prev_val: Option<f64>, fmt: NumberFormat, axis: &AxisSpec) -> (String, Option<f64>, Option<String>) {
    let eff_fmt = if axis.format == NumberFormat::Number { fmt } else { axis.format };
    let formatted_value = format_value(val, eff_fmt, axis.currency_symbol.as_deref(), axis.decimals);
    let delta = prev_val.map(|p| val - p).filter(|d| d.is_finite());
    let formatted_delta = delta.map(|d| {
        let sign = if d > 0.0 { "+" } else { "" };
        let body = format_value(d, eff_fmt, axis.currency_symbol.as_deref(), axis.decimals);
        format!("{sign}{body}")
    });
    (formatted_value, delta, formatted_delta)
}

/// Builds uniform column horizontal hit bands `[band_x0, band_x1]` inside `plot`.
pub(crate) fn build_column_bands(x_coords: &[f64], plot: Rect, width: f64) -> Vec<(f64, f64, f64)> {
    let w = width.max(1.0);
    let count = x_coords.len();
    if count == 0 {
        return Vec::new();
    }
    (0..count)
        .map(|i| {
            let x = x_coords[i];
            let left = if i == 0 { plot.x } else { (x_coords[i - 1] + x) * 0.5 };
            let right = if i + 1 >= count { plot.right() } else { (x + x_coords[i + 1]) * 0.5 };
            ((x / w).clamp(0.0, 1.0), (left / w).clamp(0.0, 1.0), (right / w).clamp(0.0, 1.0))
        })
        .collect()
}
