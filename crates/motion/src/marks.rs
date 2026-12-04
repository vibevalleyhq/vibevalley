//! Pure-Rust 2D geometry and Rough.js-style hand-drawn stroke generation primitives.
//!
//! Shared by both 2D motion scenes and the whiteboard engine so hand-drawn strokes,
//! hachure fills, cubic Bezier subdivision, and deterministic per-ID PRNGs live in one place.

use std::f64::consts::TAU;
use std::fmt::Write as _;

use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Copy, PartialEq, Default, Serialize, Deserialize)]
pub struct Point2 {
    pub x: f64,
    pub y: f64,
}

impl Point2 {
    pub const ZERO: Self = Self { x: 0.0, y: 0.0 };

    pub const fn new(x: f64, y: f64) -> Self {
        Self { x, y }
    }

    pub fn distance(self, other: Self) -> f64 {
        self.distance_sq(other).sqrt()
    }

    pub fn distance_sq(self, other: Self) -> f64 {
        let dx = self.x - other.x;
        let dy = self.y - other.y;
        dx * dx + dy * dy
    }

    pub fn offset(self, delta: Vec2) -> Self {
        Self {
            x: self.x + delta.x,
            y: self.y + delta.y,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Default, Serialize, Deserialize)]
pub struct Vec2 {
    pub x: f64,
    pub y: f64,
}

impl Vec2 {
    pub const ZERO: Self = Self { x: 0.0, y: 0.0 };

    pub const fn new(x: f64, y: f64) -> Self {
        Self { x, y }
    }

    pub fn length(self) -> f64 {
        (self.x * self.x + self.y * self.y).sqrt()
    }

    pub fn normalized(self) -> Option<Self> {
        let len = self.length();
        (len > 1e-9).then(|| Self {
            x: self.x / len,
            y: self.y / len,
        })
    }

    pub fn scale(self, factor: f64) -> Self {
        Self {
            x: self.x * factor,
            y: self.y * factor,
        }
    }

    pub fn perp(self) -> Self {
        Self { x: -self.y, y: self.x }
    }
}

impl std::ops::Sub<Point2> for Point2 {
    type Output = Vec2;

    fn sub(self, rhs: Point2) -> Vec2 {
        Vec2::new(self.x - rhs.x, self.y - rhs.y)
    }
}

impl std::ops::Add<Vec2> for Point2 {
    type Output = Point2;

    fn add(self, rhs: Vec2) -> Point2 {
        self.offset(rhs)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Default, Serialize, Deserialize)]
pub struct Rect2 {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

impl Rect2 {
    pub const ZERO: Self = Self {
        x: 0.0,
        y: 0.0,
        w: 0.0,
        h: 0.0,
    };

    pub const fn new(x: f64, y: f64, w: f64, h: f64) -> Self {
        Self { x, y, w, h }
    }

    pub fn from_corners(a: Point2, b: Point2) -> Self {
        let min_x = a.x.min(b.x);
        let min_y = a.y.min(b.y);
        let max_x = a.x.max(b.x);
        let max_y = a.y.max(b.y);
        Self {
            x: min_x,
            y: min_y,
            w: max_x - min_x,
            h: max_y - min_y,
        }
    }

    pub fn right(self) -> f64 {
        self.x + self.w
    }

    pub fn bottom(self) -> f64 {
        self.y + self.h
    }

    pub fn center(self) -> Point2 {
        Point2::new(self.x + self.w * 0.5, self.y + self.h * 0.5)
    }

    pub fn expand(self, margin: f64) -> Self {
        Self {
            x: self.x - margin,
            y: self.y - margin,
            w: (self.w + margin * 2.0).max(0.0),
            h: (self.h + margin * 2.0).max(0.0),
        }
    }

    pub fn union(self, other: Self) -> Self {
        let x = self.x.min(other.x);
        let y = self.y.min(other.y);
        let r = self.right().max(other.right());
        let b = self.bottom().max(other.bottom());
        Self::new(x, y, (r - x).max(0.0), (b - y).max(0.0))
    }

    pub fn contains_point(self, pt: Point2) -> bool {
        pt.x >= self.x && pt.x <= self.right() && pt.y >= self.y && pt.y <= self.bottom()
    }

    pub fn contains_rect(self, other: Self) -> bool {
        other.x >= self.x && other.y >= self.y && other.right() <= self.right() && other.bottom() <= self.bottom()
    }

    pub fn intersects(self, other: Self) -> bool {
        self.x <= other.right() && self.right() >= other.x && self.y <= other.bottom() && self.bottom() >= other.y
    }
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct CubicSegment {
    pub p0: Point2,
    pub c1: Point2,
    pub c2: Point2,
    pub p3: Point2,
}

impl CubicSegment {
    pub fn eval(self, t: f64) -> Point2 {
        let t = t.clamp(0.0, 1.0);
        let u = 1.0 - t;
        let uu = u * u;
        let tt = t * t;
        let uuu = uu * u;
        let ttt = tt * t;
        Point2::new(
            uuu * self.p0.x + 3.0 * uu * t * self.c1.x + 3.0 * u * tt * self.c2.x + ttt * self.p3.x,
            uuu * self.p0.y + 3.0 * uu * t * self.c1.y + 3.0 * u * tt * self.c2.y + ttt * self.p3.y,
        )
    }

    pub fn tangent(self, t: f64) -> Vec2 {
        let t = t.clamp(0.0, 1.0);
        let u = 1.0 - t;
        let dx = 3.0 * u * u * (self.c1.x - self.p0.x) + 6.0 * u * t * (self.c2.x - self.c1.x) + 3.0 * t * t * (self.p3.x - self.c2.x);
        let dy = 3.0 * u * u * (self.c1.y - self.p0.y) + 6.0 * u * t * (self.c2.y - self.c1.y) + 3.0 * t * t * (self.p3.y - self.c2.y);
        Vec2::new(dx, dy)
    }

    pub fn sample(self, steps: usize) -> Vec<Point2> {
        let count = steps.max(4);
        (0..=count).map(|i| self.eval(i as f64 / count as f64)).collect()
    }

    /// Approximate arc length of the cubic segment via chord summation.
    pub fn approx_length(self) -> f64 {
        let pts = self.sample(12);
        pts.windows(2).map(|w| w[0].distance(w[1])).sum()
    }

    /// Exact de Casteljau prefix subdivision for parameter `t` in `[0, 1]`.
    pub fn split_prefix(self, t: f64) -> Self {
        let t = t.clamp(0.0, 1.0);
        let lerp = |a: Point2, b: Point2| Point2::new(a.x + (b.x - a.x) * t, a.y + (b.y - a.y) * t);
        let p01 = lerp(self.p0, self.c1);
        let p12 = lerp(self.c1, self.c2);
        let p23 = lerp(self.c2, self.p3);
        let p012 = lerp(p01, p12);
        let p123 = lerp(p12, p23);
        let p0123 = lerp(p012, p123);
        Self {
            p0: self.p0,
            c1: p01,
            c2: p012,
            p3: p0123,
        }
    }
}

pub fn catmull_rom_cubics(points: &[Point2], tension: f64) -> Vec<CubicSegment> {
    if points.len() < 2 {
        return Vec::new();
    }
    if points.len() == 2 {
        let a = points[0];
        let b = points[1];
        return vec![CubicSegment {
            p0: a,
            c1: Point2::new(a.x + (b.x - a.x) / 3.0, a.y + (b.y - a.y) / 3.0),
            c2: Point2::new(a.x + (b.x - a.x) * 2.0 / 3.0, a.y + (b.y - a.y) * 2.0 / 3.0),
            p3: b,
        }];
    }
    let factor = tension / 3.0;
    let mut segs = Vec::with_capacity(points.len() - 1);
    for i in 0..(points.len() - 1) {
        let p0 = points[i.saturating_sub(1)];
        let p1 = points[i];
        let p2 = points[i + 1];
        let p3 = points[(i + 2).min(points.len() - 1)];
        let c1 = Point2::new(p1.x + (p2.x - p0.x) * factor * 0.5, p1.y + (p2.y - p0.y) * factor * 0.5);
        let c2 = Point2::new(p2.x - (p3.x - p1.x) * factor * 0.5, p2.y - (p3.y - p1.y) * factor * 0.5);
        segs.push(CubicSegment { p0: p1, c1, c2, p3: p2 });
    }
    segs
}

pub fn cubics_to_svg_path(segments: &[CubicSegment]) -> String {
    let Some(first) = segments.first() else {
        return String::new();
    };
    let mut d = format!("M {} {}", first.p0.x.round(), first.p0.y.round());
    for seg in segments {
        let _ = write!(
            d,
            " C {} {} {} {} {} {}",
            seg.c1.x.round(),
            seg.c1.y.round(),
            seg.c2.x.round(),
            seg.c2.y.round(),
            seg.p3.x.round(),
            seg.p3.y.round()
        );
    }
    d
}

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

/// Generates one hand-drawn cubic Bezier line segment between `a` and `b`.
pub fn rough_single_line(a: Point2, b: Point2, opts: &RoughOptions, rng: &mut RoughRng, overlay: bool) -> CubicSegment {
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

    let p0 = Point2::new(a.x + rng.offset_opt(end_jitter, eff_roughness), a.y + rng.offset_opt(end_jitter, eff_roughness));
    let p3 = Point2::new(b.x + rng.offset_opt(end_jitter, eff_roughness), b.y + rng.offset_opt(end_jitter, eff_roughness));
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
    let first = rough_single_line(a, b, opts, rng, false);
    if opts.disable_multi_stroke {
        vec![first]
    } else {
        let second = rough_single_line(a, b, opts, rng, true);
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
    let max_r = (rect.w * 0.5).min(rect.h * 0.5).max(0.0);
    let r = if radius.is_finite() { radius.clamp(0.0, max_r) } else { 0.0 };
    if r <= 2.5 {
        return rough_rect(rect, opts, rng);
    }

    let x0 = rect.x;
    let y0 = rect.y;
    let x1 = rect.right();
    let y1 = rect.bottom();
    let k = 0.552_284_749_8 * r;

    let mut out = Vec::with_capacity(16);

    if x1 - x0 > 2.0 * r + 1.0 {
        out.extend(double_line(Point2::new(x0 + r, y0), Point2::new(x1 - r, y0), opts, rng));
        out.extend(double_line(Point2::new(x1 - r, y1), Point2::new(x0 + r, y1), opts, rng));
    }
    if y1 - y0 > 2.0 * r + 1.0 {
        out.extend(double_line(Point2::new(x1, y0 + r), Point2::new(x1, y1 - r), opts, rng));
        out.extend(double_line(Point2::new(x0, y1 - r), Point2::new(x0, y0 + r), opts, rng));
    }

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
            let x = cx
                + (rx + rng.offset_opt(rx_jitter * scale, opts.roughness)) * angle.cos()
                + rng.offset_opt(opts.max_randomness_offset * 0.35 * scale, opts.roughness);
            let y = cy
                + (ry + rng.offset_opt(ry_jitter * scale, opts.roughness)) * angle.sin()
                + rng.offset_opt(opts.max_randomness_offset * 0.35 * scale, opts.roughness);
            pts.push(Point2::new(x, y));
            angle += increment;
        }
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
            chain.push(rough_single_line(pair[0], pair[1], opts, rng, overlay));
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

/// Generates angled parallel hand-drawn hachure lines clipped to a closed polygon.
pub fn rough_hachure_fill(polygon: &[Point2], opts: &RoughOptions, rng: &mut RoughRng) -> Vec<CubicSegment> {
    if polygon.len() < 3 {
        return Vec::new();
    }
    let gap = opts.hachure_gap.max(2.0);
    let rad = opts.hachure_angle_deg.to_radians();
    let (sin, cos) = rad.sin_cos();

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
            let p0 = Point2::new(x0 * cos - y * sin, x0 * sin + y * cos);
            let p1 = Point2::new(x1 * cos - y * sin, x1 * sin + y * cos);
            out.push(rough_single_line(p0, p1, &hachure_opts, rng, false));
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
    let max_r = (rect.w * 0.5).min(rect.h * 0.5).max(0.0);
    let r = if radius.is_finite() { radius.clamp(0.0, max_r) } else { 0.0 };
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

/// Perturbs a cubic Bezier segment's control points with bounded roughness jitter.
pub fn perturb_cubic(seg: CubicSegment, jitter: f64, roughness: f64, rng: &mut RoughRng) -> CubicSegment {
    let mut pt = |p: Point2, scale: f64| Point2::new(p.x + rng.offset_opt(jitter * scale, roughness), p.y + rng.offset_opt(jitter * scale, roughness));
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
        assert_eq!(r_rect.len(), 8);

        let r_round = rough_rounded_rect(rect, 12.0, &opts, &mut RoughRng::from_id("rrect-1"));
        assert_eq!(r_round.len(), 16);

        let r_diamond = rough_diamond(rect, &opts, &mut RoughRng::from_id("diamond-1"));
        assert_eq!(r_diamond.len(), 8);

        let r_ellipse = rough_ellipse(100.0, 75.0, 80.0, 45.0, &opts, &mut RoughRng::from_id("ellipse-1"));
        assert_eq!(r_ellipse.len(), 2);
        assert!(r_ellipse[0].len() >= 10);
        assert!(r_ellipse[1].len() >= 10);
    }

    #[test]
    fn rough_hachure_fill_generates_clipped_parallel_lines() {
        let opts = RoughOptions::default();
        let poly = [Point2::new(0.0, 0.0), Point2::new(120.0, 0.0), Point2::new(120.0, 80.0), Point2::new(0.0, 80.0)];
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
    fn rounded_rect_handles_negative_dimensions_and_nan_radius_without_panicking() {
        let opts = RoughOptions::default();
        let neg = Rect2::new(0.0, 0.0, -10.0, 20.0);
        assert_eq!(rounded_rect_polygon(neg, 4.0).len(), 4);
        assert_eq!(rounded_rect_polygon(neg, f64::NAN).len(), 4);
        assert_eq!(rough_rounded_rect(neg, 4.0, &opts, &mut RoughRng::from_id("neg")).len(), 8);
    }
}
