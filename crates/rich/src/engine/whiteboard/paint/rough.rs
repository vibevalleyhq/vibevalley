use std::f64::consts::TAU;

use nsh_core::prelude::{Painter, point, px};

use crate::engine::whiteboard::geometry::{ArrowGeometry, CubicSegment, HeadShape, RouteShape, arrowhead_geometry, catmull_rom_cubics};
use crate::engine::whiteboard::model::{ArrowHead, Point2, Rect2, Vec2};

/// Deterministic SplitMix64 PRNG for flicker-free hand-drawn stroke generation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct RoughRng {
    state: u64,
}

impl RoughRng {
    /// Creates a deterministic PRNG seeded from an element ID string using FNV-1a 64-bit.
    pub fn from_id(id: &str) -> Self {
        Self::new(seed_from_id(id))
    }

    pub fn new(seed: u64) -> Self {
        Self { state: seed }
    }

    pub fn next_u64(&mut self) -> u64 {
        self.state = self.state.wrapping_add(0x9e37_79b9_7f4a_7c15);
        let mut z = self.state;
        z = (z ^ (z >> 30)).wrapping_mul(0xbf58_476d_1ce4_e5b9);
        z = (z ^ (z >> 27)).wrapping_mul(0x94d0_49bb_1331_11eb);
        z ^ (z >> 31)
    }

    /// Returns a uniform float in `[0.0, 1.0)`.
    pub fn next_f64(&mut self) -> f64 {
        ((self.next_u64() >> 11) as f64) * (1.0 / ((1u64 << 53) as f64))
    }

    /// Returns a uniform float in `[min, max)`.
    pub fn range(&mut self, min: f64, max: f64) -> f64 {
        min + (max - min) * self.next_f64()
    }

    /// Returns a roughness-scaled random offset in `[roughness * min, roughness * max)`.
    pub fn offset(&mut self, min: f64, max: f64, roughness: f64) -> f64 {
        roughness * self.range(min, max)
    }

    /// Returns a symmetric roughness-scaled random offset in `[-x * roughness, x * roughness)`.
    pub fn offset_opt(&mut self, x: f64, roughness: f64) -> f64 {
        self.offset(-x, x, roughness)
    }
}

/// FNV-1a 64-bit hash for cross-platform deterministic seeding from an element ID.
pub fn seed_from_id(id: &str) -> u64 {
    let mut hash: u64 = 0xcbf2_9ce4_8422_2325;
    for &b in id.as_bytes() {
        hash ^= u64::from(b);
        hash = hash.wrapping_mul(0x0000_0100_0000_01b3);
    }
    hash
}

/// Tuning parameters for Rough.js-style hand-drawn stroke generation.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct RoughOptions {
    pub roughness: f64,
    pub bowing: f64,
    pub max_randomness_offset: f64,
    pub curve_step_count: usize,
    pub hachure_angle_deg: f64,
    pub hachure_gap: f64,
    pub disable_multi_stroke: bool,
}

impl Default for RoughOptions {
    fn default() -> Self {
        Self {
            roughness: 1.0,
            bowing: 1.0,
            max_randomness_offset: 2.0,
            curve_step_count: 10,
            hachure_angle_deg: -41.0,
            hachure_gap: 7.5,
            disable_multi_stroke: false,
        }
    }
}

impl RoughOptions {
    /// Subtle, refined sketch parameters for sticky notes and cards.
    pub fn light() -> Self {
        Self {
            roughness: 0.65,
            bowing: 0.75,
            max_randomness_offset: 1.4,
            hachure_gap: 9.0,
            ..Self::default()
        }
    }

    /// Gentle hand-drawn parameters for larger frames and containers.
    pub fn container() -> Self {
        Self {
            roughness: 0.85,
            bowing: 0.7,
            max_randomness_offset: 1.8,
            hachure_gap: 11.0,
            ..Self::default()
        }
    }
}

/// Generated rough arrow geometry separated into progressive shaft passes and arrowhead strokes.
#[derive(Debug, Clone, PartialEq)]
pub struct RoughArrowPaths {
    pub shaft_passes: Vec<Vec<CubicSegment>>,
    pub start_head_strokes: Vec<CubicSegment>,
    pub start_head_loops: Vec<Vec<CubicSegment>>,
    pub end_head_strokes: Vec<CubicSegment>,
    pub end_head_loops: Vec<Vec<CubicSegment>>,
}

/// Generates one hand-drawn cubic Bezier line segment between `a` and `b`.
pub fn single_line(a: Point2, b: Point2, opts: &RoughOptions, rng: &mut RoughRng, overlay: bool) -> CubicSegment {
    let dx = b.x - a.x;
    let dy = b.y - a.y;
    let len = (dx * dx + dy * dy).sqrt();
    if len <= 1e-6 {
        return CubicSegment { p0: a, c1: a, c2: b, p3: b };
    }

    let roughness_gain = if len < 200.0 {
        1.0
    } else if len > 500.0 {
        0.4
    } else {
        -0.001_666_8 * len + 1.233_334
    };
    let eff_roughness = opts.roughness * roughness_gain;

    let mut offset = opts.max_randomness_offset;
    if offset * offset * 100.0 > len * len {
        offset = len / 10.0;
    }
    let half_offset = offset * 0.5;
    let end_jitter = if overlay { half_offset } else { offset };

    let diverge_point = 0.2 + rng.next_f64() * 0.2;
    let mid_disp_x = opts.bowing * opts.max_randomness_offset * dy / 200.0;
    let mid_disp_y = opts.bowing * opts.max_randomness_offset * (-dx) / 200.0;
    let mid_x = rng.offset_opt(mid_disp_x, eff_roughness);
    let mid_y = rng.offset_opt(mid_disp_y, eff_roughness);

    let p0 = Point2::new(
        a.x + rng.offset_opt(end_jitter, eff_roughness),
        a.y + rng.offset_opt(end_jitter, eff_roughness),
    );
    let p3 = Point2::new(
        b.x + rng.offset_opt(end_jitter, eff_roughness),
        b.y + rng.offset_opt(end_jitter, eff_roughness),
    );
    let c1 = Point2::new(
        mid_x + a.x + dx * diverge_point + rng.offset_opt(half_offset, eff_roughness),
        mid_y + a.y + dy * diverge_point + rng.offset_opt(half_offset, eff_roughness),
    );
    let c2 = Point2::new(
        mid_x + a.x + dx * (0.5 + diverge_point * 0.5) + rng.offset_opt(half_offset, eff_roughness),
        mid_y + a.y + dy * (0.5 + diverge_point * 0.5) + rng.offset_opt(half_offset, eff_roughness),
    );
    CubicSegment { p0, c1, c2, p3 }
}

/// Generates 2 slightly offset cubic Bezier passes with midpoint bowing and length-clamped jitter.
pub fn double_line(a: Point2, b: Point2, opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    let first = single_line(a, b, opts, rng, false);
    if opts.disable_multi_stroke {
        vec![first]
    } else {
        let second = single_line(a, b, opts, rng, true);
        vec![first, second]
    }
}

/// Generates rough double-stroke segments along a polygon's edges.
pub fn rough_polygon(vertices: &[Point2], closed: bool, opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    if vertices.len() < 2 {
        return Vec::new();
    }
    let edge_count = if closed { vertices.len() } else { vertices.len() - 1 };
    let mut out = Vec::with_capacity(edge_count * if opts.disable_multi_stroke { 1 } else { 2 });
    for i in 0..edge_count {
        let a = vertices[i];
        let b = vertices[(i + 1) % vertices.len()];
        out.extend(double_line(a, b, opts, rng));
    }
    out
}

/// Generates rough double-stroke segments for an axis-aligned rectangle.
pub fn rough_rect(rect: Rect2, opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    let corners = [
        Point2::new(rect.x, rect.y),
        Point2::new(rect.right(), rect.y),
        Point2::new(rect.right(), rect.bottom()),
        Point2::new(rect.x, rect.bottom()),
    ];
    rough_polygon(&corners, true, opts, rng)
}

/// Generates rough double-stroke segments for a rounded rectangle.
pub fn rough_rounded_rect(rect: Rect2, radius: f64, opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    let r = radius.clamp(0.0, (rect.w * 0.5).min(rect.h * 0.5));
    if r <= 2.5 {
        return rough_rect(rect, opts, rng);
    }

    let x0 = rect.x;
    let y0 = rect.y;
    let x1 = rect.right();
    let y1 = rect.bottom();
    let k = 0.552_284_749_8 * r;

    let mut out = Vec::with_capacity(16);

    // 4 straight edges.
    if x1 - x0 > 2.0 * r + 1.0 {
        out.extend(double_line(Point2::new(x0 + r, y0), Point2::new(x1 - r, y0), opts, rng));
        out.extend(double_line(Point2::new(x1 - r, y1), Point2::new(x0 + r, y1), opts, rng));
    }
    if y1 - y0 > 2.0 * r + 1.0 {
        out.extend(double_line(Point2::new(x1, y0 + r), Point2::new(x1, y1 - r), opts, rng));
        out.extend(double_line(Point2::new(x0, y1 - r), Point2::new(x0, y0 + r), opts, rng));
    }

    // 4 rounded corner arcs (top-right, bottom-right, bottom-left, top-left).
    let corners = [
        CubicSegment {
            p0: Point2::new(x1 - r, y0),
            c1: Point2::new(x1 - r + k, y0),
            c2: Point2::new(x1, y0 + r - k),
            p3: Point2::new(x1, y0 + r),
        },
        CubicSegment {
            p0: Point2::new(x1, y1 - r),
            c1: Point2::new(x1, y1 - r + k),
            c2: Point2::new(x1 - r + k, y1),
            p3: Point2::new(x1 - r, y1),
        },
        CubicSegment {
            p0: Point2::new(x0 + r, y1),
            c1: Point2::new(x0 + r - k, y1),
            c2: Point2::new(x0, y1 - r + k),
            p3: Point2::new(x0, y1 - r),
        },
        CubicSegment {
            p0: Point2::new(x0, y0 + r),
            c1: Point2::new(x0, y0 + r - k),
            c2: Point2::new(x0 + r - k, y0),
            p3: Point2::new(x0 + r, y0),
        },
    ];
    let passes = if opts.disable_multi_stroke { 1 } else { 2 };
    let jitter = (opts.max_randomness_offset * 0.45).min(r * 0.12);
    for seg in corners {
        for pass in 0..passes {
            let scale = if pass == 0 { 1.0 } else { 0.6 };
            out.push(perturb_cubic(seg, jitter * scale, opts.roughness, rng));
        }
    }

    out
}

/// Generates rough double-stroke segments for a diamond inscribed in `rect`.
pub fn rough_diamond(rect: Rect2, opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    let c = rect.center();
    let verts = [
        Point2::new(c.x, rect.y),
        Point2::new(rect.right(), c.y),
        Point2::new(c.x, rect.bottom()),
        Point2::new(rect.x, c.y),
    ];
    rough_polygon(&verts, true, opts, rng)
}

/// Generates rough double-stroke segments for an upright triangle inscribed in `rect`.
pub fn rough_triangle(rect: Rect2, opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    let c = rect.center();
    let verts = [
        Point2::new(c.x, rect.y),
        Point2::new(rect.right(), rect.bottom()),
        Point2::new(rect.x, rect.bottom()),
    ];
    rough_polygon(&verts, true, opts, rng)
}

/// Generates a 2-pass perturbed loop for an ellipse centered at `(cx, cy)` with radii `(rx, ry)`.
pub fn rough_ellipse(cx: f64, cy: f64, rx: f64, ry: f64, opts: &RoughOptions, rng: &mut RoughRng) -> Vec<Vec<CubicSegment>> {
    let rx = rx.abs();
    let ry = ry.abs();
    if rx <= 0.5 || ry <= 0.5 {
        return Vec::new();
    }

    let steps = opts.curve_step_count.max(8);
    let increment = TAU / (steps as f64);
    let rx_jitter = (rx * 0.04).min(opts.max_randomness_offset * 1.1);
    let ry_jitter = (ry * 0.04).min(opts.max_randomness_offset * 1.1);
    let passes = if opts.disable_multi_stroke { 1 } else { 2 };

    let mut out = Vec::with_capacity(passes);
    for pass in 0..passes {
        let scale = if pass == 0 { 1.0 } else { 0.72 };
        let start_angle = rng.offset(-0.18, 0.18, opts.roughness);
        let overlap = if pass == 0 { increment * 0.45 } else { increment * 0.25 };
        let mut pts = Vec::with_capacity(steps + 3);
        let mut angle = start_angle;
        for _ in 0..=steps {
            let x = cx + (rx + rng.offset_opt(rx_jitter * scale, opts.roughness)) * angle.cos()
                + rng.offset_opt(opts.max_randomness_offset * 0.35 * scale, opts.roughness);
            let y = cy + (ry + rng.offset_opt(ry_jitter * scale, opts.roughness)) * angle.sin()
                + rng.offset_opt(opts.max_randomness_offset * 0.35 * scale, opts.roughness);
            pts.push(Point2::new(x, y));
            angle += increment;
        }
        // Small organic overlap past 2*PI so the stroke closes naturally.
        let end_angle = start_angle + TAU + overlap;
        pts.push(Point2::new(
            cx + (rx + rng.offset_opt(rx_jitter * scale, opts.roughness)) * end_angle.cos(),
            cy + (ry + rng.offset_opt(ry_jitter * scale, opts.roughness)) * end_angle.sin(),
        ));
        let segs = catmull_rom_cubics(&pts, 0.55);
        if !segs.is_empty() {
            out.push(segs);
        }
    }
    out
}

/// Generates 2 continuous rough passes along an open polyline.
pub fn rough_polyline(points: &[Point2], opts: &RoughOptions, rng: &mut RoughRng) -> Vec<Vec<CubicSegment>> {
    if points.len() < 2 {
        return Vec::new();
    }
    let passes = if opts.disable_multi_stroke { 1 } else { 2 };
    let mut out = Vec::with_capacity(passes);
    for pass in 0..passes {
        let overlay = pass > 0;
        let mut chain = Vec::with_capacity(points.len() - 1);
        for pair in points.windows(2) {
            chain.push(single_line(pair[0], pair[1], opts, rng, overlay));
        }
        out.push(chain);
    }
    out
}

/// Generates 2 continuous rough passes perturbing an existing cubic Bezier chain (e.g., curved arrows).
pub fn rough_cubics(segs: &[CubicSegment], opts: &RoughOptions, rng: &mut RoughRng) -> Vec<Vec<CubicSegment>> {
    if segs.is_empty() {
        return Vec::new();
    }
    let passes = if opts.disable_multi_stroke { 1 } else { 2 };
    let mut out = Vec::with_capacity(passes);
    for pass in 0..passes {
        let scale = if pass == 0 { 1.0 } else { 0.65 };
        let mut chain = Vec::with_capacity(segs.len());
        let mut prev_end: Option<Point2> = None;
        for &seg in segs {
            let chord = seg.p0.distance(seg.p3);
            let jitter = (opts.max_randomness_offset * 0.85 * scale).min(chord * 0.08);
            let mut perturbed = perturb_cubic(seg, jitter, opts.roughness, rng);
            if let Some(prev) = prev_end {
                perturbed.p0 = prev;
            }
            prev_end = Some(perturbed.p3);
            chain.push(perturbed);
        }
        out.push(chain);
    }
    out
}

/// Progressively trims a chain of cubic Bezier segments to normalized arc-length `t` in `[0, 1]`.
pub fn trim_cubic_chain(segs: &[CubicSegment], t: f64) -> Vec<CubicSegment> {
    let clamped = t.clamp(0.0, 1.0);
    if segs.is_empty() || clamped <= 0.0 {
        return Vec::new();
    }
    if clamped >= 1.0 {
        return segs.to_vec();
    }
    let lengths: Vec<f64> = segs.iter().map(|s| s.approx_length()).collect();
    let total: f64 = lengths.iter().sum();
    if total <= 1e-6 {
        return segs.to_vec();
    }
    let target = clamped * total;
    let mut out = Vec::with_capacity(segs.len());
    let mut acc = 0.0;
    for (idx, (&seg, len)) in segs.iter().zip(lengths).enumerate() {
        if acc + len < target && idx + 1 < segs.len() {
            out.push(seg);
            acc += len;
        } else {
            let local_t = if len <= 1e-9 { 1.0 } else { ((target - acc) / len).clamp(0.0, 1.0) };
            if local_t > 1e-6 {
                out.push(seg.split_prefix(local_t));
            }
            break;
        }
    }
    out
}

/// Generates rough arrow shaft passes (progressively trimmed by `reveal_t`) and hand-drawn arrowheads.
pub fn rough_arrow(
    geom: &ArrowGeometry,
    start_head: ArrowHead,
    end_head: ArrowHead,
    head_scale: f64,
    reveal_t: f32,
    opts: &RoughOptions,
    rng: &mut RoughRng,
) -> RoughArrowPaths {
    let reveal_t = reveal_t.clamp(0.0, 1.0);

    // Generate the full rough shaft first so progressive reveal never jitters the drawn prefix.
    let full_passes = match &geom.shape {
        RouteShape::Polyline(pts) => rough_polyline(pts, opts, rng),
        RouteShape::Cubics(segs) => rough_cubics(segs, opts, rng),
    };
    let shaft_passes = if reveal_t < 0.999 {
        full_passes
            .into_iter()
            .map(|pass| trim_cubic_chain(&pass, f64::from(reveal_t)))
            .filter(|pass| !pass.is_empty())
            .collect()
    } else {
        full_passes
    };

    let head_opts = RoughOptions {
        roughness: opts.roughness * 0.85,
        bowing: opts.bowing * 0.6,
        max_randomness_offset: (opts.max_randomness_offset * 0.65).min(1.4),
        ..*opts
    };

    let (start_head_strokes, start_head_loops) = arrowhead_geometry(geom.start, Vec2::new(-geom.start_dir.x, -geom.start_dir.y), start_head, head_scale)
        .map(|h| rough_head_shape(h, &head_opts, rng))
        .unwrap_or_default();

    let (end_head_strokes, end_head_loops) = arrowhead_geometry(geom.end, geom.end_dir, end_head, head_scale)
        .map(|h| rough_head_shape(h, &head_opts, rng))
        .unwrap_or_default();

    RoughArrowPaths {
        shaft_passes,
        start_head_strokes,
        start_head_loops,
        end_head_strokes,
        end_head_loops,
    }
}

fn rough_head_shape(shape: HeadShape, opts: &RoughOptions, rng: &mut RoughRng) -> (Vec<CubicSegment>, Vec<Vec<CubicSegment>>) {
    match shape {
        HeadShape::Triangle([tip, left, right]) => {
            // Classic Excalidraw open V-wing arrowhead drawn with hand-sketched strokes.
            let mut strokes = double_line(tip, left, opts, rng);
            strokes.extend(double_line(tip, right, opts, rng));
            (strokes, Vec::new())
        }
        HeadShape::Diamond([a, b, c, d]) => (rough_polygon(&[a, b, c, d], true, opts, rng), Vec::new()),
        HeadShape::Circle { center, radius } => (Vec::new(), rough_ellipse(center.x, center.y, radius, radius, opts, rng)),
    }
}

/// Generates angled parallel hand-drawn hachure lines clipped to a closed polygon.
pub fn rough_hachure_fill(polygon: &[Point2], opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    if polygon.len() < 3 {
        return Vec::new();
    }
    let gap = opts.hachure_gap.max(2.0);
    let rad = opts.hachure_angle_deg.to_radians();
    let (sin, cos) = rad.sin_cos();

    // Rotate polygon by -angle so scanlines are horizontal.
    let rotated: Vec<Point2> = polygon.iter().map(|p| Point2::new(p.x * cos + p.y * sin, -p.x * sin + p.y * cos)).collect();

    let mut min_y = f64::INFINITY;
    let mut max_y = f64::NEG_INFINITY;
    for p in &rotated {
        min_y = min_y.min(p.y);
        max_y = max_y.max(p.y);
    }
    if !min_y.is_finite() || !max_y.is_finite() || max_y - min_y < 1.0 {
        return Vec::new();
    }

    let hachure_opts = RoughOptions {
        roughness: opts.roughness * 0.75,
        bowing: opts.bowing * 0.5,
        max_randomness_offset: (opts.max_randomness_offset * 0.6).min(1.2),
        disable_multi_stroke: true,
        ..*opts
    };

    let mut out = Vec::new();
    let mut intersections = Vec::new();
    let mut y = min_y + gap * 0.5;
    // Cap scanlines for degenerate giant shapes so painting stays bounded.
    let max_lines = 160usize;
    let mut count = 0usize;
    while y < max_y && count < max_lines {
        intersections.clear();
        for i in 0..rotated.len() {
            let a = rotated[i];
            let b = rotated[(i + 1) % rotated.len()];
            if (a.y <= y && b.y > y) || (b.y <= y && a.y > y) {
                let t = (y - a.y) / (b.y - a.y);
                intersections.push(a.x + t * (b.x - a.x));
            }
        }
        intersections.sort_by(f64::total_cmp);

        for &[x0, x1] in intersections.as_chunks::<2>().0 {
            if x1 - x0 < 2.0 {
                continue;
            }
            // Rotate scanline span back by +angle.
            let p0 = Point2::new(x0 * cos - y * sin, x0 * sin + y * cos);
            let p1 = Point2::new(x1 * cos - y * sin, x1 * sin + y * cos);
            out.push(single_line(p0, p1, &hachure_opts, rng, false));
        }

        y += gap;
        count += 1;
    }
    out
}

/// Samples a closed polygon approximating an ellipse (for hachure clipping).
pub fn ellipse_polygon(cx: f64, cy: f64, rx: f64, ry: f64, steps: usize) -> Vec<Point2> {
    let n = steps.max(12);
    (0..n)
        .map(|i| {
            let a = (i as f64) * TAU / (n as f64);
            Point2::new(cx + rx * a.cos(), cy + ry * a.sin())
        })
        .collect()
}

/// Samples a closed polygon approximating a rounded rectangle (for hachure clipping).
pub fn rounded_rect_polygon(rect: Rect2, radius: f64) -> Vec<Point2> {
    let r = radius.clamp(0.0, (rect.w * 0.5).min(rect.h * 0.5));
    if r <= 2.5 {
        return vec![
            Point2::new(rect.x, rect.y),
            Point2::new(rect.right(), rect.y),
            Point2::new(rect.right(), rect.bottom()),
            Point2::new(rect.x, rect.bottom()),
        ];
    }
    let inset = r * 0.3;
    vec![
        Point2::new(rect.x + r, rect.y),
        Point2::new(rect.right() - r, rect.y),
        Point2::new(rect.right() - inset, rect.y + inset),
        Point2::new(rect.right(), rect.y + r),
        Point2::new(rect.right(), rect.bottom() - r),
        Point2::new(rect.right() - inset, rect.bottom() - inset),
        Point2::new(rect.right() - r, rect.bottom()),
        Point2::new(rect.x + r, rect.bottom()),
        Point2::new(rect.x + inset, rect.bottom() - inset),
        Point2::new(rect.x, rect.bottom() - r),
        Point2::new(rect.x, rect.y + r),
        Point2::new(rect.x + inset, rect.y + inset),
    ]
}

/// Traces independent rough cubic segments into a single `Painter` path (each segment starts with `move_to`).
pub fn trace_rough_segments(mut painter: Painter, segs: &[CubicSegment]) -> Painter {
    for seg in segs {
        painter = painter.move_to(seg.p0.x as f32, seg.p0.y as f32).bezier_curve_to(
            point(px(seg.c1.x as f32), px(seg.c1.y as f32)),
            point(px(seg.c2.x as f32), px(seg.c2.y as f32)),
            point(px(seg.p3.x as f32), px(seg.p3.y as f32)),
        );
    }
    painter
}

/// Traces a list of continuous rough cubic chains (e.g. ellipse loops or arrow passes) into a `Painter` path.
pub fn trace_rough_chains(mut painter: Painter, chains: &[Vec<CubicSegment>]) -> Painter {
    for chain in chains {
        if let Some(first) = chain.first() {
            painter = painter.move_to(first.p0.x as f32, first.p0.y as f32);
            for seg in chain {
                painter = painter.bezier_curve_to(
                    point(px(seg.c1.x as f32), px(seg.c1.y as f32)),
                    point(px(seg.c2.x as f32), px(seg.c2.y as f32)),
                    point(px(seg.p3.x as f32), px(seg.p3.y as f32)),
                );
            }
        }
    }
    painter
}

fn perturb_cubic(seg: CubicSegment, jitter: f64, roughness: f64, rng: &mut RoughRng) -> CubicSegment {
    let mut pt = |p: Point2, scale: f64| {
        Point2::new(
            p.x + rng.offset_opt(jitter * scale, roughness),
            p.y + rng.offset_opt(jitter * scale, roughness),
        )
    };
    CubicSegment {
        p0: pt(seg.p0, 0.7),
        c1: pt(seg.c1, 1.0),
        c2: pt(seg.c2, 1.0),
        p3: pt(seg.p3, 0.7),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rng_is_deterministic_per_element_id() {
        let mut a = RoughRng::from_id("node-alpha-42");
        let mut b = RoughRng::from_id("node-alpha-42");
        let mut c = RoughRng::from_id("node-beta-99");
        let seq_a: Vec<u64> = (0..16).map(|_| a.next_u64()).collect();
        let seq_b: Vec<u64> = (0..16).map(|_| b.next_u64()).collect();
        let seq_c: Vec<u64> = (0..16).map(|_| c.next_u64()).collect();
        assert_eq!(seq_a, seq_b);
        assert_ne!(seq_a, seq_c);
    }

    #[test]
    fn double_line_emits_two_offset_passes_and_clamps_short_segments() {
        let opts = RoughOptions::default();
        let mut rng1 = RoughRng::from_id("edge-1");
        let mut rng2 = RoughRng::from_id("edge-1");
        let segs1 = double_line(Point2::new(0.0, 0.0), Point2::new(120.0, 40.0), &opts, &mut rng1);
        let segs2 = double_line(Point2::new(0.0, 0.0), Point2::new(120.0, 40.0), &opts, &mut rng2);
        assert_eq!(segs1.len(), 2);
        assert_eq!(segs1, segs2);
        assert_ne!(segs1[0], segs1[1]);

        // Short segment jitter is length-clamped so endpoints remain close to input.
        let short = double_line(Point2::new(10.0, 10.0), Point2::new(14.0, 10.0), &opts, &mut rng1);
        assert_eq!(short.len(), 2);
        assert!(short[0].p0.distance(Point2::new(10.0, 10.0)) < 1.0);
        assert!(short[0].p3.distance(Point2::new(14.0, 10.0)) < 1.0);
    }

    #[test]
    fn rough_shape_primitives_produce_expected_segments() {
        let opts = RoughOptions::default();
        let rect = Rect2::new(20.0, 30.0, 160.0, 90.0);

        let r_rect = rough_rect(rect, &opts, &mut RoughRng::from_id("rect-1"));
        assert_eq!(r_rect.len(), 8); // 4 edges * 2 passes

        let r_round = rough_rounded_rect(rect, 12.0, &opts, &mut RoughRng::from_id("rrect-1"));
        assert_eq!(r_round.len(), 16); // 4 edges * 2 + 4 corners * 2

        let r_diamond = rough_diamond(rect, &opts, &mut RoughRng::from_id("diamond-1"));
        assert_eq!(r_diamond.len(), 8);

        let r_ellipse = rough_ellipse(100.0, 75.0, 80.0, 45.0, &opts, &mut RoughRng::from_id("ellipse-1"));
        assert_eq!(r_ellipse.len(), 2); // 2 perturbed loops
        assert!(r_ellipse[0].len() >= 10);
        assert!(r_ellipse[1].len() >= 10);
    }

    #[test]
    fn rough_hachure_fill_generates_clipped_parallel_lines() {
        let opts = RoughOptions::default();
        let poly = [
            Point2::new(0.0, 0.0),
            Point2::new(120.0, 0.0),
            Point2::new(120.0, 80.0),
            Point2::new(0.0, 80.0),
        ];
        let lines = rough_hachure_fill(&poly, &opts, &mut RoughRng::from_id("fill-1"));
        assert!(lines.len() >= 8, "expected multiple hachure lines, got {}", lines.len());
        for seg in &lines {
            assert!(seg.p0.x >= -4.0 && seg.p0.x <= 124.0);
            assert!(seg.p0.y >= -4.0 && seg.p0.y <= 84.0);
            assert!(seg.p3.x >= -4.0 && seg.p3.x <= 124.0);
            assert!(seg.p3.y >= -4.0 && seg.p3.y <= 84.0);
        }
    }

    #[test]
    fn rough_arrow_supports_progressive_reveal_without_prefix_jitter() {
        let geom = ArrowGeometry {
            shape: RouteShape::Polyline(vec![Point2::new(0.0, 0.0), Point2::new(100.0, 0.0), Point2::new(200.0, 80.0)]),
            start: Point2::new(0.0, 0.0),
            end: Point2::new(200.0, 80.0),
            start_dir: Vec2::new(1.0, 0.0),
            end_dir: Vec2::new(0.78, 0.62),
            label_pos: Point2::new(100.0, -10.0),
        };
        let opts = RoughOptions::default();

        let full = rough_arrow(&geom, ArrowHead::None, ArrowHead::Arrow, 1.0, 1.0, &opts, &mut RoughRng::from_id("arrow-1"));
        let half = rough_arrow(&geom, ArrowHead::None, ArrowHead::Arrow, 1.0, 0.5, &opts, &mut RoughRng::from_id("arrow-1"));
        let zero = rough_arrow(&geom, ArrowHead::None, ArrowHead::Arrow, 1.0, 0.0, &opts, &mut RoughRng::from_id("arrow-1"));

        assert!(zero.shaft_passes.is_empty());
        assert_eq!(full.shaft_passes.len(), 2);
        assert_eq!(half.shaft_passes.len(), 2);
        assert_eq!(full.end_head_strokes.len(), 4); // 2 wings * 2 passes

        let full_len: f64 = full.shaft_passes[0].iter().map(|s| s.approx_length()).sum();
        let half_len: f64 = half.shaft_passes[0].iter().map(|s| s.approx_length()).sum();
        assert!((half_len - full_len * 0.5).abs() < 6.0, "half={half_len}, full={full_len}");
        // Prefix starting point must match exactly so animation never flickers.
        assert_eq!(full.shaft_passes[0][0].p0, half.shaft_passes[0][0].p0);
    }
}
