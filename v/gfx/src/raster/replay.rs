//! Display list geometry, CSS filter chain math, box-shadow ring/gradient prep, and hand-drawn
//! replay backed by `dolly-marks`.
//!
//! Arithmetic avoids `.mul_add()` so FMA contraction never diverges from Swift IEEE-754 operations.

use std::f64::consts::PI;
use std::ffi::c_void;

use crate::marks::cel::draw_cel;
use crate::marks::hatch::hatch_path;
use crate::marks::specks::{GRANULE_PATH_STRIDE, generate_grain_specks, generate_granules};
use crate::marks::wob::{DollyWobMark, wob};

use crate::raster::protocol::{BlendMode, FillRule, LineCap, LineJoin, PaintKind, PathVerb, slot};

/// CoreGraphics-compatible rectangle (`NULL` uses `+inf` origin, `(0, 0)` size).
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct CgRect {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

impl CgRect {
    pub const NULL: Self = Self {
        x: f64::INFINITY,
        y: f64::INFINITY,
        w: 0.0,
        h: 0.0,
    };

    #[inline(always)]
    pub const fn new(x: f64, y: f64, w: f64, h: f64) -> Self {
        Self { x, y, w, h }
    }

    #[inline(always)]
    pub fn is_null(self) -> bool {
        self.x == f64::INFINITY || self.y == f64::INFINITY
    }

    #[inline(always)]
    pub fn is_empty(self) -> bool {
        self.is_null() || self.w == 0.0 || self.h == 0.0
    }

    #[inline(always)]
    pub fn standardized(self) -> Self {
        if self.is_null() {
            return Self::NULL;
        }
        let (x, w) = if self.w < 0.0 { (self.x + self.w, -self.w) } else { (self.x, self.w) };
        let (y, h) = if self.h < 0.0 { (self.y + self.h, -self.h) } else { (self.y, self.h) };
        Self { x, y, w, h }
    }

    #[inline(always)]
    pub fn min_x(self) -> f64 {
        self.standardized().x
    }

    #[inline(always)]
    pub fn min_y(self) -> f64 {
        self.standardized().y
    }

    #[inline(always)]
    pub fn max_x(self) -> f64 {
        let s = self.standardized();
        s.x + s.w
    }

    #[inline(always)]
    pub fn max_y(self) -> f64 {
        let s = self.standardized();
        s.y + s.h
    }

    #[inline(always)]
    pub fn inset_by(self, dx: f64, dy: f64) -> Self {
        if self.is_null() {
            return Self::NULL;
        }
        let s = self.standardized();
        let nw = s.w - 2.0 * dx;
        let nh = s.h - 2.0 * dy;
        if nw < 0.0 || nh < 0.0 {
            Self::NULL
        } else {
            Self {
                x: s.x + dx,
                y: s.y + dy,
                w: nw,
                h: nh,
            }
        }
    }

    #[inline(always)]
    pub fn offset_by(self, dx: f64, dy: f64) -> Self {
        if self.is_null() {
            Self::NULL
        } else {
            Self {
                x: self.x + dx,
                y: self.y + dy,
                w: self.w,
                h: self.h,
            }
        }
    }

    #[inline(always)]
    pub fn union(self, other: Self) -> Self {
        if self.is_null() {
            return other.standardized();
        }
        if other.is_null() {
            return self.standardized();
        }
        let a = self.standardized();
        let b = other.standardized();
        let x0 = a.x.min(b.x);
        let y0 = a.y.min(b.y);
        let x1 = (a.x + a.w).max(b.x + b.w);
        let y1 = (a.y + a.h).max(b.y + b.h);
        Self {
            x: x0,
            y: y0,
            w: x1 - x0,
            h: y1 - y0,
        }
    }

    #[inline(always)]
    pub fn intersection(self, other: Self) -> Self {
        if self.is_null() || other.is_null() {
            return Self::NULL;
        }
        let a = self.standardized();
        let b = other.standardized();
        let x0 = a.x.max(b.x);
        let y0 = a.y.max(b.y);
        let x1 = (a.x + a.w).min(b.x + b.w);
        let y1 = (a.y + a.h).min(b.y + b.h);
        if x1 < x0 || y1 < y0 {
            Self::NULL
        } else {
            Self {
                x: x0,
                y: y0,
                w: x1 - x0,
                h: y1 - y0,
            }
        }
    }

    #[inline(always)]
    pub fn integral(self) -> Self {
        if self.is_null() {
            return Self::NULL;
        }
        let s = self.standardized();
        let x0 = s.x.floor();
        let y0 = s.y.floor();
        let x1 = (s.x + s.w).ceil();
        let y1 = (s.y + s.h).ceil();
        Self {
            x: x0,
            y: y0,
            w: x1 - x0,
            h: y1 - y0,
        }
    }

    #[inline(always)]
    pub fn applying(self, m: &[f64; 6]) -> Self {
        if self.is_null() {
            return Self::NULL;
        }
        let s = self.standardized();
        let x0 = s.x;
        let y0 = s.y;
        let x1 = s.x + s.w;
        let y1 = s.y + s.h;
        let map = |px: f64, py: f64| -> (f64, f64) { (m[0] * px + m[2] * py + m[4], m[1] * px + m[3] * py + m[5]) };
        let p0 = map(x0, y0);
        let p1 = map(x1, y0);
        let p2 = map(x0, y1);
        let p3 = map(x1, y1);
        let rx0 = p0.0.min(p1.0).min(p2.0).min(p3.0);
        let ry0 = p0.1.min(p1.1).min(p2.1).min(p3.1);
        let rx1 = p0.0.max(p1.0).max(p2.0).max(p3.0);
        let ry1 = p0.1.max(p1.1).max(p2.1).max(p3.1);
        Self {
            x: rx0,
            y: ry0,
            w: rx1 - rx0,
            h: ry1 - ry0,
        }
    }
}

/// A drop shadow specification used by `FilterChain`.
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct ShadowSpec {
    pub x: f64,
    pub y: f64,
    pub blur: f64,
    pub spread: f64,
    pub color: [f64; 4],
    pub inset: bool,
}

/// One step of a CSS `filter` chain.
#[derive(Clone, Debug, PartialEq)]
pub enum FilterStep {
    Blur(f64),
    Color([f64; 20]),
    DropShadow(ShadowSpec),
}

/// Canonical bit key for deduplicating filter chains in `CommandStream`.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub enum FilterStepKey {
    Blur(u64),
    Color([u64; 20]),
    DropShadow {
        x: u64,
        y: u64,
        blur: u64,
        spread: u64,
        color: [u64; 4],
        inset: bool,
    },
}

#[inline(always)]
fn f64_key(v: f64) -> u64 {
    if v == 0.0 { 0.0_f64.to_bits() } else { v.to_bits() }
}

impl FilterStep {
    pub fn key(&self) -> FilterStepKey {
        match self {
            Self::Blur(sigma) => FilterStepKey::Blur(f64_key(*sigma)),
            Self::Color(m) => FilterStepKey::Color(m.map(f64_key)),
            Self::DropShadow(d) => FilterStepKey::DropShadow {
                x: f64_key(d.x),
                y: f64_key(d.y),
                blur: f64_key(d.blur),
                spread: f64_key(d.spread),
                color: d.color.map(f64_key),
                inset: d.inset,
            },
        }
    }
}

/// How far a Gaussian of `sigma` px spreads what it blurs.
#[inline(always)]
pub fn filter_reach(sigma: f64) -> f64 {
    if sigma > 0.0 { (4.0 * sigma + 2.0).ceil() } else { 0.0 }
}

/// A shadow's blur radius is twice its standard deviation.
#[inline(always)]
pub fn filter_sigma(blur: f64) -> f64 {
    blur / 2.0
}

/// `r` grown by what every step spreads it to, in order.
pub fn filter_spread(steps: &[FilterStep], mut r: CgRect) -> CgRect {
    for step in steps {
        match step {
            FilterStep::Blur(sigma) => {
                let d = filter_reach(*sigma);
                r = r.inset_by(-d, -d);
            }
            FilterStep::DropShadow(d) => {
                let spread = filter_reach(filter_sigma(d.blur));
                r = r.union(r.offset_by(d.x, d.y).inset_by(-spread, -spread));
            }
            FilterStep::Color(_) => {}
        }
    }
    r
}

/// The farthest any one step reads beyond what it writes.
pub fn filter_margin(steps: &[FilterStep]) -> f64 {
    let mut m = 0.0_f64;
    for step in steps {
        match step {
            FilterStep::Blur(sigma) => m = m.max(filter_reach(*sigma)),
            FilterStep::DropShadow(d) => m = m.max(filter_reach(filter_sigma(d.blur))),
            FilterStep::Color(_) => {}
        }
    }
    m
}

/// CSS colour filter function indices matching `ColorFilter.Function`.
#[repr(i32)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ColorFunction {
    Brightness = 0,
    Contrast = 1,
    Saturate = 2,
    Grayscale = 3,
    Sepia = 4,
    Invert = 5,
    Opacity = 6,
}

impl ColorFunction {
    #[inline]
    pub const fn from_i32(raw: i32) -> Option<Self> {
        match raw {
            0 => Some(Self::Brightness),
            1 => Some(Self::Contrast),
            2 => Some(Self::Saturate),
            3 => Some(Self::Grayscale),
            4 => Some(Self::Sepia),
            5 => Some(Self::Invert),
            6 => Some(Self::Opacity),
            _ => None,
        }
    }
}

#[inline(always)]
fn rgb_matrix(m: [f64; 9], offset: f64) -> [f64; 20] {
    [
        m[0], m[1], m[2], 0.0, offset, m[3], m[4], m[5], 0.0, offset, m[6], m[7], m[8], 0.0, offset, 0.0, 0.0, 0.0, 1.0, 0.0,
    ]
}

/// Computes the 4x5 straight-RGBA colour matrix for `func` and `amount`.
pub fn color_filter_matrix(func: ColorFunction, amount: f64) -> [f64; 20] {
    let a = amount;
    match func {
        ColorFunction::Brightness => rgb_matrix([a, 0.0, 0.0, 0.0, a, 0.0, 0.0, 0.0, a], 0.0),
        ColorFunction::Contrast => rgb_matrix([a, 0.0, 0.0, 0.0, a, 0.0, 0.0, 0.0, a], 0.5 - 0.5 * a),
        ColorFunction::Saturate => rgb_matrix(
            [
                0.213 + 0.787 * a,
                0.715 - 0.715 * a,
                0.072 - 0.072 * a,
                0.213 - 0.213 * a,
                0.715 + 0.285 * a,
                0.072 - 0.072 * a,
                0.213 - 0.213 * a,
                0.715 - 0.715 * a,
                0.072 + 0.928 * a,
            ],
            0.0,
        ),
        ColorFunction::Grayscale => {
            let g = 1.0 - a.min(1.0);
            rgb_matrix(
                [
                    0.2126 + 0.7874 * g,
                    0.7152 - 0.7152 * g,
                    0.0722 - 0.0722 * g,
                    0.2126 - 0.2126 * g,
                    0.7152 + 0.2848 * g,
                    0.0722 - 0.0722 * g,
                    0.2126 - 0.2126 * g,
                    0.7152 - 0.7152 * g,
                    0.0722 + 0.9278 * g,
                ],
                0.0,
            )
        }
        ColorFunction::Sepia => {
            let s = 1.0 - a.min(1.0);
            rgb_matrix(
                [
                    0.393 + 0.607 * s,
                    0.769 - 0.769 * s,
                    0.189 - 0.189 * s,
                    0.349 - 0.349 * s,
                    0.686 + 0.314 * s,
                    0.168 - 0.168 * s,
                    0.272 - 0.272 * s,
                    0.534 - 0.534 * s,
                    0.131 + 0.869 * s,
                ],
                0.0,
            )
        }
        ColorFunction::Invert => {
            let i = a.min(1.0);
            rgb_matrix([1.0 - 2.0 * i, 0.0, 0.0, 0.0, 1.0 - 2.0 * i, 0.0, 0.0, 0.0, 1.0 - 2.0 * i], i)
        }
        ColorFunction::Opacity => [
            1.0,
            0.0,
            0.0,
            0.0,
            0.0,
            0.0,
            1.0,
            0.0,
            0.0,
            0.0,
            0.0,
            0.0,
            1.0,
            0.0,
            0.0,
            0.0,
            0.0,
            0.0,
            a.min(1.0),
            0.0,
        ],
    }
}

/// Computes the 4x5 `hue-rotate(angle)` matrix in radians.
pub fn hue_rotate_matrix(angle: f64) -> [f64; 20] {
    let c = angle.cos();
    let s = angle.sin();
    [
        0.213 + c * 0.787 - s * 0.213,
        0.715 - c * 0.715 - s * 0.715,
        0.072 - c * 0.072 + s * 0.928,
        0.0,
        0.0,
        0.213 - c * 0.213 + s * 0.143,
        0.715 + c * 0.285 + s * 0.140,
        0.072 - c * 0.072 - s * 0.283,
        0.0,
        0.0,
        0.213 - c * 0.213 - s * 0.787,
        0.715 - c * 0.715 + s * 0.715,
        0.072 + c * 0.928 + s * 0.072,
        0.0,
        0.0,
        0.0,
        0.0,
        0.0,
        1.0,
        0.0,
    ]
}

/// Computes the matrix for a `SceneFilter` (`0=blur -> None, 1=brightness, 2=contrast, 3=saturate, 4=hue`).
pub fn scene_filter_matrix(kind: i32, value: f64) -> Option<[f64; 20]> {
    match kind {
        1 => Some(color_filter_matrix(ColorFunction::Brightness, value)),
        2 => Some(color_filter_matrix(ColorFunction::Contrast, value)),
        3 => Some(color_filter_matrix(ColorFunction::Saturate, value)),
        4 => Some(hue_rotate_matrix(value * PI / 180.0)),
        _ => None,
    }
}

/// Appends a rounded rectangle as path commands `[PathVerb, x, y, ...]` to `out`.
pub fn append_rounded_rect(rect: CgRect, radii: &[[f64; 2]; 4], has_radii: bool, out: &mut Vec<f64>) {
    let move_v = PathVerb::Move.value();
    let line_v = PathVerb::Line.value();
    let cubic_v = PathVerb::Cubic.value();
    let close_v = PathVerb::Close.value();
    let x0 = rect.min_x();
    let y0 = rect.min_y();
    let x1 = rect.max_x();
    let y1 = rect.max_y();
    let is_rect = !has_radii || radii.iter().all(|&[w, h]| w <= 0.0 || h <= 0.0);
    if is_rect {
        out.extend_from_slice(&[move_v, x0, y0, line_v, x1, y0, line_v, x1, y1, line_v, x0, y1, close_v]);
        return;
    }
    let k = 1.0 - 0.5522847498;
    let norm = |r: [f64; 2]| -> [f64; 2] { if r[0] > 0.0 && r[1] > 0.0 { r } else { [0.0, 0.0] } };
    let tl = norm(radii[0]);
    let tr = norm(radii[1]);
    let br = norm(radii[2]);
    let bl = norm(radii[3]);
    out.extend_from_slice(&[move_v, x0 + tl[0], y0, line_v, x1 - tr[0], y0]);
    if tr != [0.0, 0.0] {
        out.extend_from_slice(&[cubic_v, x1 - tr[0] * k, y0, x1, y0 + tr[1] * k, x1, y0 + tr[1]]);
    }
    out.extend_from_slice(&[line_v, x1, y1 - br[1]]);
    if br != [0.0, 0.0] {
        out.extend_from_slice(&[cubic_v, x1, y1 - br[1] * k, x1 - br[0] * k, y1, x1 - br[0], y1]);
    }
    out.extend_from_slice(&[line_v, x0 + bl[0], y1]);
    if bl != [0.0, 0.0] {
        out.extend_from_slice(&[cubic_v, x0 + bl[0] * k, y1, x0, y1 - bl[1] * k, x0, y1 - bl[1]]);
    }
    out.extend_from_slice(&[line_v, x0, y0 + tl[1]]);
    if tl != [0.0, 0.0] {
        out.extend_from_slice(&[cubic_v, x0, y0 + tl[1] * k, x0 + tl[0] * k, y0, x0 + tl[0], y0]);
    }
    out.push(close_v);
}

/// Maps all coordinate pairs in path command buffer `cmds` through affine `[a, b, c, d, tx, ty]`.
pub fn map_points(cmds: &mut [f64], m: &[f64; 6]) -> bool {
    let mut i = 0;
    while i < cmds.len() {
        let Some(verb) = PathVerb::from_i32(cmds[i] as i32) else {
            return false;
        };
        let n = match verb {
            PathVerb::Move | PathVerb::Line => 1,
            PathVerb::Quad => 2,
            PathVerb::Cubic => 3,
            PathVerb::Close => 0,
        };
        if i + 1 + 2 * n > cmds.len() {
            return false;
        }
        for k in 0..n {
            let x = cmds[i + 1 + 2 * k];
            let y = cmds[i + 2 + 2 * k];
            cmds[i + 1 + 2 * k] = m[0] * x + m[2] * y + m[4];
            cmds[i + 2 + 2 * k] = m[1] * x + m[3] * y + m[5];
        }
        i += 1 + 2 * n;
    }
    true
}

/// Grows (or shrinks when `d < 0`) a rounded rectangle on every side by `d`.
pub fn grown_rounded_rect(rect: CgRect, radii: &[[f64; 2]; 4], has_radii: bool, d: f64) -> (CgRect, [[f64; 2]; 4], bool) {
    let is_rect = !has_radii || radii.iter().all(|&[w, h]| w <= 0.0 || h <= 0.0);
    if is_rect && d <= 0.0 {
        return (rect.inset_by(-d, -d), [[0.0, 0.0]; 4], false);
    }
    let src = if has_radii { *radii } else { [[0.0, 0.0]; 4] };
    let mut out_radii = [[0.0, 0.0]; 4];
    for i in 0..4 {
        let [w, h] = src[i];
        if (w > 0.0 && h > 0.0) || d > 0.0 {
            out_radii[i] = [(w + d).max(0.0), (h + d).max(0.0)];
        }
    }
    (rect.inset_by(-d, -d), out_radii, true)
}

/// Action returned by `prepare_shadow` / `prepare_inset_shadow`.
#[repr(i32)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ShadowAction {
    None = 0,
    SolidFill = 1,
    SharpClipFill = 2,
    BlurredBoxShadow = 3,
}

/// Geometry and gradient plan for a box shadow or inset box shadow.
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct ShadowPlan {
    pub action: i32,
    pub shape_rect: CgRect,
    pub shape_radii: [f64; 8],
    pub sigma: f64,
    pub clip_ptr: *const f64,
    pub clip_len: usize,
    pub fill_ptr: *const f64,
    pub fill_len: usize,
}

impl ShadowPlan {
    const NONE: Self = Self {
        action: ShadowAction::None as i32,
        shape_rect: CgRect::NULL,
        shape_radii: [0.0; 8],
        sigma: 0.0,
        clip_ptr: std::ptr::null(),
        clip_len: 0,
        fill_ptr: std::ptr::null(),
        fill_len: 0,
    };
}

#[inline(always)]
fn pack_radii(radii: &[[f64; 2]; 4], has_radii: bool) -> [f64; 8] {
    if !has_radii {
        return [0.0; 8];
    }
    [
        radii[0][0],
        radii[0][1],
        radii[1][0],
        radii[1][1],
        radii[2][0],
        radii[2][1],
        radii[3][0],
        radii[3][1],
    ]
}

/// Product of two row-major 3x3 matrices.
#[inline(always)]
pub fn mul3(a: &[f64; 9], b: &[f64; 9]) -> [f64; 9] {
    let mut out = [0.0; 9];
    for i in 0..3 {
        for j in 0..3 {
            out[i * 3 + j] = a[i * 3] * b[j] + a[i * 3 + 1] * b[3 + j] + a[i * 3 + 2] * b[6 + j];
        }
    }
    out
}

/// The most a homography stretches the plane over a rectangle, clamped to `1...4`.
pub fn stretch(h: &[f64; 9], r: CgRect) -> f64 {
    let mut most = 1.0_f64;
    let corners = [(r.min_x(), r.min_y()), (r.max_x(), r.min_y()), (r.min_x(), r.max_y()), (r.max_x(), r.max_y())];
    for (x, y) in corners {
        let px = h[0] * x + h[1] * y + h[2];
        let py = h[3] * x + h[4] * y + h[5];
        let pw = h[6] * x + h[7] * y + h[8];
        if !(pw > 1e-9) {
            continue;
        }
        let along_x = (h[0] * pw - px * h[6]).hypot(h[3] * pw - py * h[6]) / (pw * pw);
        let along_y = (h[1] * pw - px * h[7]).hypot(h[4] * pw - py * h[7]) / (pw * pw);
        most = most.max(along_x).max(along_y);
    }
    most.min(4.0)
}

#[inline(always)]
pub fn scale_of(m: &[f64; 6]) -> f64 {
    (m[0] * m[3] - m[1] * m[2]).abs().sqrt()
}

/// Plan for opening a warped layer (`beginLayer` with `warp != nil`).
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct WarpLayerStart {
    pub valid: bool,
    pub padded_bounds: CgRect,
    pub flat_scale: f64,
    pub lw: i32,
    pub lh: i32,
    pub target_m: [f64; 6],
}

pub fn begin_warp_layer(bounds: CgRect, blur: f64, warp: &[f64; 9], parent_m: &[f64; 6]) -> WarpLayerStart {
    let reach = filter_reach(blur);
    let b = bounds.inset_by(-reach, -reach);
    let max_dim = 1.0_f64.max(b.w.max(b.h));
    let sc = (scale_of(parent_m) * stretch(warp, b)).min(4096.0 / max_dim);
    let lw = (b.w * sc).ceil() as i32;
    let lh = (b.h * sc).ceil() as i32;
    if lw < 1 || lh < 1 {
        return WarpLayerStart {
            valid: false,
            padded_bounds: b,
            flat_scale: sc,
            lw,
            lh,
            target_m: [0.0; 6],
        };
    }
    let tx = -b.min_x();
    let ty = -b.min_y();
    // CGAffineTransform(translationX: tx, y: ty).concatenating(CGAffineTransform(scaleX: sc, y: sc))
    let target_m = [sc, 0.0, 0.0, sc, tx * sc, ty * sc];
    WarpLayerStart {
        valid: true,
        padded_bounds: b,
        flat_scale: sc,
        lw,
        lh,
        target_m,
    }
}

/// Plan for opening a flat offscreen layer (`beginLayer` without `warp`).
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct FlatLayerStart {
    pub valid: bool,
    pub x: i32,
    pub y: i32,
    pub lw: i32,
    pub lh: i32,
    pub target_m: [f64; 6],
}

pub fn begin_flat_layer(bounds: CgRect, blur: f64, parent_m: &[f64; 6], tw: i32, th: i32) -> FlatLayerStart {
    let spread = filter_reach(blur);
    let b = bounds
        .inset_by(-spread, -spread)
        .applying(parent_m)
        .integral()
        .intersection(CgRect::new(0.0, 0.0, tw as f64, th as f64));
    if b.is_null() || b.w < 1.0 || b.h < 1.0 {
        return FlatLayerStart {
            valid: false,
            x: 0,
            y: 0,
            lw: 0,
            lh: 0,
            target_m: [0.0; 6],
        };
    }
    let bx = b.x;
    let by = b.y;
    let lw = b.w as i32;
    let lh = b.h as i32;
    // t.m.concatenating(CGAffineTransform(translationX: -bx, y: -by))
    let target_m = [parent_m[0], parent_m[1], parent_m[2], parent_m[3], parent_m[4] - bx, parent_m[5] - by];
    FlatLayerStart {
        valid: true,
        x: bx as i32,
        y: by as i32,
        lw,
        lh,
        target_m,
    }
}

/// Plan for compositing a warped layer back onto its parent target.
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct WarpCompositePlan {
    pub valid: bool,
    pub area: CgRect,
    pub homography: [f64; 9],
}

#[allow(clippy::too_many_arguments)]
pub fn warp_composite_plan(
    h: &[f64; 9],
    flat_scale: f64,
    bounds: CgRect,
    lw: f64,
    lh: f64,
    offset_w: f64,
    offset_h: f64,
    p_m: &[f64; 6],
    tw: f64,
    th: f64,
) -> WarpCompositePlan {
    let inv_s = 1.0 / flat_scale;
    let to_element = [inv_s, 0.0, bounds.min_x() + offset_w, 0.0, inv_s, bounds.min_y() + offset_h, 0.0, 0.0, 1.0];
    let p_mat = [p_m[0], p_m[2], p_m[4], p_m[1], p_m[3], p_m[5], 0.0, 0.0, 1.0];
    let map = mul3(&p_mat, &mul3(h, &to_element));
    let mut area = CgRect::NULL;
    let whole = CgRect::new(0.0, 0.0, tw, th);
    for (u, v) in [(0.0, 0.0), (lw, 0.0), (0.0, lh), (lw, lh)] {
        let w = map[6] * u + map[7] * v + map[8];
        if !(w > 1e-9) {
            area = whole;
            break;
        }
        let px = (map[0] * u + map[1] * v + map[2]) / w;
        let py = (map[3] * u + map[4] * v + map[5]) / w;
        area = area.union(CgRect::new(px, py, 0.0, 0.0));
    }
    area = area.inset_by(-1.0, -1.0).integral().intersection(whole);
    if area.is_null() || area.w < 1.0 || area.h < 1.0 {
        return WarpCompositePlan {
            valid: false,
            area,
            homography: [0.0; 9],
        };
    }
    let shift = [1.0, 0.0, -area.min_x(), 0.0, 1.0, -area.min_y(), 0.0, 0.0, 1.0];
    WarpCompositePlan {
        valid: true,
        area,
        homography: mul3(&shift, &map),
    }
}

/// Computes elliptical radial gradient squash transform `m` and inverse `path_map`.
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct RadialSquash {
    pub has_squash: bool,
    pub m: [f64; 6],
    pub path_map: [f64; 6],
}

pub fn radial_squash(_cx: f64, cy: f64, rw: f64, rh: f64, m: &[f64; 6]) -> RadialSquash {
    if (rw - rh).abs() <= 1e-6 {
        return RadialSquash {
            has_squash: false,
            m: *m,
            path_map: [1.0, 0.0, 0.0, 1.0, 0.0, 0.0],
        };
    }
    let sy = rh / rw;
    // CGAffineTransform(translationX: cx, y: cy).scaledBy(x: 1, y: sy).translatedBy(x: -cx, y: -cy)
    let e = [1.0, 0.0, 0.0, sy, 0.0, cy - cy * sy];
    // e.concatenating(m) = m * e
    let new_m = [
        m[0] * e[0] + m[2] * e[1],
        m[1] * e[0] + m[3] * e[1],
        m[0] * e[2] + m[2] * e[3],
        m[1] * e[2] + m[3] * e[3],
        m[0] * e[4] + m[2] * e[5] + m[4],
        m[1] * e[4] + m[3] * e[5] + m[5],
    ];
    let inv_sy = 1.0 / sy;
    let path_map = [1.0, 0.0, 0.0, inv_sy, 0.0, cy - cy * inv_sy];
    RadialSquash {
        has_squash: true,
        m: new_m,
        path_map,
    }
}

/// Callbacks for executing hand-drawn replay ops onto `GPUPainter`.
#[repr(C)]
#[derive(Clone, Copy)]
pub struct ReplayCallbacks {
    pub ctx: *mut c_void,
    pub save: extern "C" fn(*mut c_void, usize),
    pub restore: extern "C" fn(*mut c_void, usize),
    pub clip: extern "C" fn(*mut c_void, usize, *const f64, usize, bool),
    pub fill: extern "C" fn(*mut c_void, usize, *const f64, usize, bool),
    pub stroke: extern "C" fn(*mut c_void, usize, *const f64, usize, bool),
}

/// Reusable scratch buffers for `UIReplay` and `HandReplay`.
pub struct ReplayScratch {
    pub clip_path: Vec<f64>,
    pub fill_path: Vec<f64>,
    pub marks_out: Vec<f64>,
    pub wob_o: Vec<f64>,
    pub wob_cmds: Vec<f64>,
    pub wob_marks: Vec<DollyWobMark>,
    pub wob_q: Vec<(f64, f64)>,
    pub wob_s: Vec<f64>,
    pub wob_out: Vec<(f64, f64)>,
    pub poly_pts: Vec<(f64, f64)>,
    pub poly_meta: Vec<(usize, usize, bool)>,
    pub cel_marks: Vec<crate::marks::cel::DollyCelMark>,
}

impl Default for ReplayScratch {
    fn default() -> Self {
        Self {
            clip_path: Vec::with_capacity(64),
            fill_path: Vec::with_capacity(64),
            marks_out: Vec::with_capacity(256),
            wob_o: Vec::with_capacity(256),
            wob_cmds: Vec::with_capacity(256),
            wob_marks: Vec::new(),
            wob_q: Vec::with_capacity(128),
            wob_s: Vec::with_capacity(128),
            wob_out: Vec::with_capacity(128),
            poly_pts: Vec::with_capacity(256),
            poly_meta: Vec::with_capacity(16),
            cel_marks: Vec::new(),
        }
    }
}

impl ReplayScratch {
    #[allow(clippy::too_many_arguments)]
    pub fn prepare_shadow(
        &mut self,
        box_rect: CgRect,
        box_radii: &[[f64; 2]; 4],
        box_has_radii: bool,
        sx: f64,
        sy: f64,
        blur: f64,
        spread: f64,
        color_a: f64,
    ) -> ShadowPlan {
        self.clip_path.clear();
        self.fill_path.clear();
        let is_rect = !box_has_radii || box_radii.iter().all(|&[w, h]| w <= 0.0 || h <= 0.0);
        let mut shape_radii = if box_has_radii { *box_radii } else { [[0.0, 0.0]; 4] };
        if !(is_rect && box_has_radii) {
            for r in &mut shape_radii {
                if r[0] > 0.0 {
                    r[0] = (r[0] + spread).max(0.0);
                }
                if r[1] > 0.0 {
                    r[1] = (r[1] + spread).max(0.0);
                }
            }
        }
        let shape_rect = box_rect.offset_by(sx, sy).inset_by(-spread, -spread);
        if !(shape_rect.w > 0.0 && shape_rect.h > 0.0 && color_a > 0.0) {
            return ShadowPlan::NONE;
        }
        let sigma = blur / 2.0;
        if sigma < 0.01 {
            let outer = shape_rect.union(box_rect).inset_by(-1.0, -1.0);
            append_rounded_rect(outer, &[[0.0, 0.0]; 4], false, &mut self.clip_path);
            append_rounded_rect(box_rect, box_radii, box_has_radii, &mut self.clip_path);
            append_rounded_rect(shape_rect, &shape_radii, box_has_radii, &mut self.fill_path);
            return ShadowPlan {
                action: ShadowAction::SharpClipFill as i32,
                shape_rect,
                shape_radii: pack_radii(&shape_radii, box_has_radii),
                sigma,
                clip_ptr: self.clip_path.as_ptr(),
                clip_len: self.clip_path.len(),
                fill_ptr: self.fill_path.as_ptr(),
                fill_len: self.fill_path.len(),
            };
        }
        let (band_rect, band_radii, band_has) = grown_rounded_rect(shape_rect, &shape_radii, box_has_radii, 4.0 * sigma);
        append_rounded_rect(band_rect, &band_radii, band_has, &mut self.fill_path);
        append_rounded_rect(box_rect, box_radii, box_has_radii, &mut self.fill_path);
        ShadowPlan {
            action: ShadowAction::BlurredBoxShadow as i32,
            shape_rect,
            shape_radii: pack_radii(&shape_radii, box_has_radii),
            sigma,
            clip_ptr: std::ptr::null(),
            clip_len: 0,
            fill_ptr: self.fill_path.as_ptr(),
            fill_len: self.fill_path.len(),
        }
    }

    #[allow(clippy::too_many_arguments)]
    pub fn prepare_inset_shadow(
        &mut self,
        box_rect: CgRect,
        box_radii: &[[f64; 2]; 4],
        box_has_radii: bool,
        sx: f64,
        sy: f64,
        blur: f64,
        spread: f64,
        color_a: f64,
    ) -> ShadowPlan {
        self.clip_path.clear();
        self.fill_path.clear();
        if !(color_a > 0.0 && box_rect.w > 0.0 && box_rect.h > 0.0) {
            return ShadowPlan::NONE;
        }
        let is_rect = !box_has_radii || box_radii.iter().all(|&[w, h]| w <= 0.0 || h <= 0.0);
        let (hole_radii, hole_has) = if is_rect && spread >= 0.0 {
            ([[0.0, 0.0]; 4], false)
        } else {
            let mut r = if box_has_radii { *box_radii } else { [[0.0, 0.0]; 4] };
            for pair in &mut r {
                pair[0] = (pair[0] - spread).max(0.0);
                pair[1] = (pair[1] - spread).max(0.0);
            }
            (r, box_has_radii)
        };
        let hole_rect = box_rect.offset_by(sx, sy).inset_by(spread, spread);
        let sigma = blur / 2.0;
        if !(hole_rect.w > 0.0 && hole_rect.h > 0.0) {
            append_rounded_rect(box_rect, box_radii, box_has_radii, &mut self.fill_path);
            return ShadowPlan {
                action: ShadowAction::SolidFill as i32,
                shape_rect: hole_rect,
                shape_radii: pack_radii(&hole_radii, hole_has),
                sigma,
                clip_ptr: std::ptr::null(),
                clip_len: 0,
                fill_ptr: self.fill_path.as_ptr(),
                fill_len: self.fill_path.len(),
            };
        }
        if sigma < 0.01 {
            append_rounded_rect(box_rect, box_radii, box_has_radii, &mut self.clip_path);
            let outer = box_rect.union(hole_rect).inset_by(-1.0, -1.0);
            append_rounded_rect(outer, &[[0.0, 0.0]; 4], false, &mut self.fill_path);
            append_rounded_rect(hole_rect, &hole_radii, hole_has, &mut self.fill_path);
            return ShadowPlan {
                action: ShadowAction::SharpClipFill as i32,
                shape_rect: hole_rect,
                shape_radii: pack_radii(&hole_radii, hole_has),
                sigma,
                clip_ptr: self.clip_path.as_ptr(),
                clip_len: self.clip_path.len(),
                fill_ptr: self.fill_path.as_ptr(),
                fill_len: self.fill_path.len(),
            };
        }
        let (core_rect, core_radii, core_has) = grown_rounded_rect(hole_rect, &hole_radii, hole_has, -4.0 * sigma);
        append_rounded_rect(box_rect, box_radii, box_has_radii, &mut self.fill_path);
        if core_rect.w > 0.0 && core_rect.h > 0.0 {
            append_rounded_rect(core_rect, &core_radii, core_has, &mut self.fill_path);
        }
        ShadowPlan {
            action: ShadowAction::BlurredBoxShadow as i32,
            shape_rect: hole_rect,
            shape_radii: pack_radii(&hole_radii, hole_has),
            sigma,
            clip_ptr: std::ptr::null(),
            clip_len: 0,
            fill_ptr: self.fill_path.as_ptr(),
            fill_len: self.fill_path.len(),
        }
    }

    #[allow(clippy::too_many_arguments)]
    pub unsafe fn draw_hand_hatch(
        &mut self,
        paint_st: *mut f64,
        canvas_id: usize,
        m: &[f64; 6],
        alpha: f64,
        cmds: &[f64],
        box_rect: CgRect,
        color: &[f64; 4],
        spacing: f64,
        length: f64,
        width: f64,
        direction: f64,
        tone: f64,
        opacity: f64,
        seed: f64,
        cb: &ReplayCallbacks,
    ) {
        if !(spacing > 0.0 && length > 0.0) {
            return;
        }
        let st = unsafe { std::slice::from_raw_parts_mut(paint_st, slot::STATE_SIZE) };
        (cb.save)(cb.ctx, canvas_id);
        write_target_state(st, m, alpha, BlendMode::SourceOver as i32, FillRule::Nonzero);
        (cb.clip)(cb.ctx, canvas_id, cmds.as_ptr(), cmds.len(), true);

        write_target_state(st, m, alpha * opacity, BlendMode::SourceOver as i32, FillRule::Nonzero);
        write_line_state(st, color, width, LineCap::Round, LineJoin::Miter);
        hatch_path(
            box_rect.min_x(),
            box_rect.min_y(),
            box_rect.w,
            box_rect.h,
            spacing,
            length,
            seed,
            direction,
            tone,
            None,
            m,
            &mut self.marks_out,
        );
        if !self.marks_out.is_empty() {
            (cb.stroke)(cb.ctx, canvas_id, self.marks_out.as_ptr(), self.marks_out.len(), false);
        }
        (cb.restore)(cb.ctx, canvas_id);
    }

    #[allow(clippy::too_many_arguments)]
    pub unsafe fn draw_hand_wash(
        &mut self,
        paint_st: *mut f64,
        canvas_id: usize,
        m: &[f64; 6],
        alpha: f64,
        cmds: &[f64],
        box_rect: CgRect,
        color: &[f64; 4],
        opacity: f64,
        granulation: f64,
        edge: f64,
        seed: f64,
        cb: &ReplayCallbacks,
    ) {
        let st = unsafe { std::slice::from_raw_parts_mut(paint_st, slot::STATE_SIZE) };
        write_target_state(st, m, alpha * opacity, BlendMode::Multiply as i32, FillRule::Nonzero);
        write_fill_color(st, color);
        (cb.fill)(cb.ctx, canvas_id, cmds.as_ptr(), cmds.len(), true);

        (cb.save)(cb.ctx, canvas_id);
        write_target_state(st, m, alpha, BlendMode::SourceOver as i32, FillRule::Nonzero);
        (cb.clip)(cb.ctx, canvas_id, cmds.as_ptr(), cmds.len(), true);

        let n = ((box_rect.w * box_rect.h / 25.0).ceil()).clamp(0.0, 8000.0) as usize;
        if n > 0 {
            generate_granules(seed, n, box_rect.min_x(), box_rect.min_y(), box_rect.w, box_rect.h, &mut self.marks_out);
            write_target_state(st, m, alpha * opacity * granulation, BlendMode::Multiply as i32, FillRule::Nonzero);
            write_fill_color(st, color);
            for idx in 0..n {
                let off = idx * GRANULE_PATH_STRIDE;
                (cb.fill)(cb.ctx, canvas_id, unsafe { self.marks_out.as_ptr().add(off) }, GRANULE_PATH_STRIDE, true);
            }
        }
        if edge > 0.0 {
            write_target_state(st, m, alpha * opacity * edge, BlendMode::Multiply as i32, FillRule::Nonzero);
            write_line_state(st, color, 3.5, LineCap::Butt, LineJoin::Miter);
            (cb.stroke)(cb.ctx, canvas_id, cmds.as_ptr(), cmds.len(), true);
        }
        (cb.restore)(cb.ctx, canvas_id);
    }

    #[allow(clippy::too_many_arguments)]
    pub unsafe fn draw_hand_grained(
        &mut self,
        paint_st: *mut f64,
        canvas_id: usize,
        m: &[f64; 6],
        alpha: f64,
        cmds: &[f64],
        box_rect: CgRect,
        color: &[f64; 4],
        grain: &[f64; 4],
        grain_alpha: f64,
        density: f64,
        size: f64,
        seed: f64,
        cb: &ReplayCallbacks,
    ) {
        let st = unsafe { std::slice::from_raw_parts_mut(paint_st, slot::STATE_SIZE) };
        write_target_state(st, m, alpha, BlendMode::SourceOver as i32, FillRule::Nonzero);
        write_fill_color(st, color);
        (cb.fill)(cb.ctx, canvas_id, cmds.as_ptr(), cmds.len(), true);

        (cb.save)(cb.ctx, canvas_id);
        write_target_state(st, m, alpha, BlendMode::SourceOver as i32, FillRule::Nonzero);
        (cb.clip)(cb.ctx, canvas_id, cmds.as_ptr(), cmds.len(), true);

        let n = ((density * box_rect.w * box_rect.h / 1e6).round()).max(0.0) as usize;
        if n > 0 {
            generate_grain_specks(seed, n, box_rect.min_x(), box_rect.min_y(), box_rect.w, box_rect.h, size, &mut self.marks_out);
            write_target_state(st, m, alpha * grain_alpha, BlendMode::SourceOver as i32, FillRule::Nonzero);
            write_fill_color(st, grain);
            let mut buf = [
                PathVerb::Move.value(),
                0.0,
                0.0,
                PathVerb::Line.value(),
                0.0,
                0.0,
                PathVerb::Line.value(),
                0.0,
                0.0,
                PathVerb::Line.value(),
                0.0,
                0.0,
                PathVerb::Close.value(),
            ];
            for idx in 0..n {
                let base = idx * 4;
                let r = CgRect::new(
                    self.marks_out[base],
                    self.marks_out[base + 1],
                    self.marks_out[base + 2],
                    self.marks_out[base + 3],
                )
                .standardized();
                let x0 = r.x;
                let y0 = r.y;
                let x1 = r.x + r.w;
                let y1 = r.y + r.h;
                buf[1] = x0;
                buf[2] = y0;
                buf[4] = x1;
                buf[5] = y0;
                buf[7] = x1;
                buf[8] = y1;
                buf[10] = x0;
                buf[11] = y1;
                (cb.fill)(cb.ctx, canvas_id, buf.as_ptr(), 13, true);
            }
        }
        (cb.restore)(cb.ctx, canvas_id);
    }

    #[allow(clippy::too_many_arguments)]
    pub unsafe fn draw_wobbly(
        &mut self,
        paint_st: *mut f64,
        canvas_id: usize,
        m: &[f64; 6],
        alpha: f64,
        cmds: &[f64],
        color: &[f64; 4],
        width: f64,
        amplitude: f64,
        seed: f64,
        cb: &ReplayCallbacks,
    ) {
        self.extract_polylines(cmds);
        let st = unsafe { std::slice::from_raw_parts_mut(paint_st, slot::STATE_SIZE) };
        let mut loaded = false;
        let mut piece_idx = 0usize;
        for &(start, count, closed) in &self.poly_meta {
            if count < 2 {
                continue;
            }
            if !loaded {
                write_target_state(st, m, alpha, BlendMode::SourceOver as i32, FillRule::Nonzero);
                write_line_state(st, color, width, LineCap::Round, LineJoin::Round);
                loaded = true;
            }
            self.wob_o.clear();
            self.wob_o.reserve(10 + count * 2);
            self.wob_o.extend_from_slice(&[
                0.0,
                amplitude,
                seed + (piece_idx as f64),
                if closed { 1.0 } else { 0.0 },
                1.0,
                4.0,
                0.8,
                1.0,
                width,
                count as f64,
            ]);
            for &(px, py) in &self.poly_pts[start..start + count] {
                self.wob_o.push(px);
                self.wob_o.push(py);
            }
            let _ = unsafe {
                wob(
                    self.wob_o.as_ptr(),
                    m,
                    width,
                    &mut self.wob_cmds,
                    &mut self.wob_marks,
                    &mut self.wob_q,
                    &mut self.wob_s,
                    &mut self.wob_out,
                )
            };
            if !self.wob_cmds.is_empty() {
                (cb.stroke)(cb.ctx, canvas_id, self.wob_cmds.as_ptr(), self.wob_cmds.len(), false);
            }
            piece_idx += 1;
        }
    }

    fn extract_polylines(&mut self, cmds: &[f64]) {
        self.poly_pts.clear();
        self.poly_meta.clear();
        let mut cur_start = 0usize;
        let mut last = (0.0_f64, 0.0_f64);
        let flush = |pts: &Vec<(f64, f64)>, meta: &mut Vec<(usize, usize, bool)>, start: &mut usize, closed: bool| {
            let count = pts.len() - *start;
            if count >= 2 {
                meta.push((*start, count, closed));
            }
            *start = pts.len();
        };
        let mut i = 0;
        while i < cmds.len() {
            let Some(verb) = PathVerb::from_i32(cmds[i] as i32) else {
                break;
            };
            match verb {
                PathVerb::Move => {
                    if i + 2 >= cmds.len() {
                        break;
                    }
                    flush(&self.poly_pts, &mut self.poly_meta, &mut cur_start, false);
                    let p = (cmds[i + 1], cmds[i + 2]);
                    self.poly_pts.push(p);
                    last = p;
                    i += 3;
                }
                PathVerb::Line => {
                    if i + 2 >= cmds.len() {
                        break;
                    }
                    let p = (cmds[i + 1], cmds[i + 2]);
                    self.poly_pts.push(p);
                    last = p;
                    i += 3;
                }
                PathVerb::Quad => {
                    if i + 4 >= cmds.len() {
                        break;
                    }
                    let (cx, cy, x, y) = (cmds[i + 1], cmds[i + 2], cmds[i + 3], cmds[i + 4]);
                    for step in 1..=8 {
                        let u = (step as f64) / 8.0;
                        let a = (1.0 - u) * (1.0 - u);
                        let b = 2.0 * (1.0 - u) * u;
                        let c = u * u;
                        self.poly_pts.push((a * last.0 + b * cx + c * x, a * last.1 + b * cy + c * y));
                    }
                    last = (x, y);
                    i += 5;
                }
                PathVerb::Cubic => {
                    if i + 6 >= cmds.len() {
                        break;
                    }
                    let (c1x, c1y, c2x, c2y, x, y) = (cmds[i + 1], cmds[i + 2], cmds[i + 3], cmds[i + 4], cmds[i + 5], cmds[i + 6]);
                    for step in 1..=8 {
                        let u = (step as f64) / 8.0;
                        let oma = 1.0 - u;
                        let a = oma * oma * oma;
                        let b = 3.0 * oma * oma * u;
                        let c = 3.0 * oma * u * u;
                        let d = u * u * u;
                        self.poly_pts
                            .push((a * last.0 + b * c1x + c * c2x + d * x, a * last.1 + b * c1y + c * c2y + d * y));
                    }
                    last = (x, y);
                    i += 7;
                }
                PathVerb::Close => {
                    let count = self.poly_pts.len() - cur_start;
                    if count >= 2 && self.poly_pts[cur_start] == self.poly_pts[self.poly_pts.len() - 1] {
                        self.poly_pts.pop();
                    }
                    flush(&self.poly_pts, &mut self.poly_meta, &mut cur_start, true);
                    i += 1;
                }
            }
        }
        flush(&self.poly_pts, &mut self.poly_meta, &mut cur_start, false);
        let _ = draw_cel; // keep import ready if needed
    }
}

#[inline(always)]
fn write_target_state(st: &mut [f64], m: &[f64; 6], alpha: f64, blend: i32, rule: FillRule) {
    st[..6].copy_from_slice(m);
    st[slot::GLOBAL_ALPHA] = alpha;
    st[slot::COMPOSITE] = blend as f64;
    st[slot::FILL_RULE] = rule.value();
}

#[inline(always)]
fn write_fill_color(st: &mut [f64], color: &[f64; 4]) {
    st[slot::FILL_KIND] = PaintKind::Color.value();
    st[slot::FILL_COLOR..slot::FILL_COLOR + 4].copy_from_slice(color);
}

#[inline(always)]
fn write_line_state(st: &mut [f64], color: &[f64; 4], width: f64, cap: LineCap, join: LineJoin) {
    st[slot::LINE_WIDTH] = width;
    st[slot::LINE_CAP] = cap.value();
    st[slot::LINE_JOIN] = join.value();
    st[slot::MITER_LIMIT] = 10.0;
    st[slot::DASH_COUNT] = 0.0;
    st[slot::STROKE_KIND] = PaintKind::Color.value();
    st[slot::STROKE_COLOR..slot::STROKE_COLOR + 4].copy_from_slice(color);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn filter_reach_and_matrices_match_spec() {
        assert_eq!(filter_reach(0.0), 0.0);
        assert_eq!(filter_reach(2.0), 10.0);
        assert_eq!(filter_sigma(5.0), 2.5);

        let r = CgRect::new(10.0, 20.0, 100.0, 50.0);
        let steps = [
            FilterStep::Blur(2.0),
            FilterStep::DropShadow(ShadowSpec {
                x: 4.0,
                y: 6.0,
                blur: 4.0,
                spread: 0.0,
                color: [0.0, 0.0, 0.0, 1.0],
                inset: false,
            }),
        ];
        assert_eq!(filter_margin(&steps), 10.0);
        let sp = filter_spread(&steps, r);
        assert_eq!(sp, CgRect::new(-6.0, 6.0, 140.0, 90.0));

        let inv = color_filter_matrix(ColorFunction::Invert, 1.0);
        assert_eq!(inv[0], -1.0);
        assert_eq!(inv[4], 1.0);
        let hue0 = hue_rotate_matrix(0.0);
        assert!((hue0[0] - 1.0).abs() < 1e-12);
        assert!(hue0[1].abs() < 1e-12);
        assert!((hue0[6] - 1.0).abs() < 1e-12);
    }

    #[test]
    fn rounded_rect_and_shadow_plans() {
        let mut scratch = ReplayScratch::default();
        let mut cmds = Vec::new();
        append_rounded_rect(CgRect::new(0.0, 0.0, 100.0, 50.0), &[[0.0; 2]; 4], false, &mut cmds);
        assert_eq!(cmds.len(), 13);

        cmds.clear();
        append_rounded_rect(CgRect::new(0.0, 0.0, 100.0, 50.0), &[[10.0, 10.0]; 4], true, &mut cmds);
        // move + 4*(line + cubic) + close = 3 + 4*(3 + 7) + 1 = 44
        assert_eq!(cmds.len(), 44);

        let plan = scratch.prepare_shadow(CgRect::new(10.0, 10.0, 80.0, 40.0), &[[8.0, 8.0]; 4], true, 2.0, 4.0, 10.0, 2.0, 1.0);
        assert_eq!(plan.action, ShadowAction::BlurredBoxShadow as i32);
        assert_eq!(plan.sigma, 5.0);
        assert_eq!(plan.shape_rect, CgRect::new(10.0, 12.0, 84.0, 44.0));
        assert_eq!(plan.fill_len, 88);
    }

    #[test]
    fn warp_stretch_and_radial_squash() {
        let id = [1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0];
        assert_eq!(stretch(&id, CgRect::new(0.0, 0.0, 100.0, 100.0)), 1.0);
        let rs = radial_squash(50.0, 50.0, 40.0, 20.0, &[1.0, 0.0, 0.0, 1.0, 0.0, 0.0]);
        assert!(rs.has_squash);
        assert_eq!(rs.m[3], 0.5);
        assert_eq!(rs.path_map[3], 2.0);
    }
}
