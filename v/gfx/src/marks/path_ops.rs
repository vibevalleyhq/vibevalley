//! Arc-length parameterization, trimming, and deterministic arc-length morphing (`lerpPath`) for `PathVerb` buffers.
//!
//! All arithmetic preserves exact IEEE-754 operation ordering without FMA contraction.

use crate::marks::js_math::{js_hypot, js_max, js_min};
use crate::marks::{PATH_VERB_CLOSE, PATH_VERB_CUBIC, PATH_VERB_LINE, PATH_VERB_MOVE, PATH_VERB_QUAD};

// 8-point Gauss-Legendre abscissae and weights on [-1, 1].
const GL_T: [f64; 8] = [
    -0.9602898564975363,
    -0.7966664774136267,
    -0.525532409916329,
    -0.1834346424956498,
    0.1834346424956498,
    0.525532409916329,
    0.7966664774136267,
    0.9602898564975363,
];
const GL_W: [f64; 8] = [
    0.1012285362903763,
    0.2223810344533745,
    0.3137066458778873,
    0.362683783378362,
    0.362683783378362,
    0.3137066458778873,
    0.2223810344533745,
    0.1012285362903763,
];

const LUT_SUBDIVS: usize = 16;
const EPS: f64 = 1e-12;

#[derive(Clone, Copy)]
pub enum Segment {
    Line {
        x0: f64,
        y0: f64,
        x1: f64,
        y1: f64,
        len: f64,
    },
    Quad {
        x0: f64,
        y0: f64,
        cx: f64,
        cy: f64,
        x1: f64,
        y1: f64,
        len: f64,
        lut: [f64; LUT_SUBDIVS + 1],
    },
    Cubic {
        x0: f64,
        y0: f64,
        ax: f64,
        ay: f64,
        bx: f64,
        by: f64,
        x1: f64,
        y1: f64,
        len: f64,
        lut: [f64; LUT_SUBDIVS + 1],
    },
}

impl Segment {
    #[inline(always)]
    fn len(&self) -> f64 {
        match *self {
            Self::Line { len, .. } | Self::Quad { len, .. } | Self::Cubic { len, .. } => len,
        }
    }
}

#[derive(Clone, Copy)]
pub struct ContourSpan {
    pub start: usize,
    pub end: usize,
    pub len: f64,
    pub closed: bool,
}

#[derive(Default)]
pub struct PathOpsScratch {
    pub segments: Vec<Segment>,
    pub contours: Vec<ContourSpan>,
    pub pts_a: Vec<(f64, f64)>,
    pub pts_b: Vec<(f64, f64)>,
    pub pts_rot: Vec<(f64, f64)>,
    pub pts_deg: Vec<(f64, f64)>,
    pub closed_a: Vec<bool>,
    pub closed_b: Vec<bool>,
}

#[inline(always)]
fn quad_speed(x0: f64, y0: f64, cx: f64, cy: f64, x1: f64, y1: f64, t: f64) -> f64 {
    let u = 1.0 - t;
    let dx = 2.0 * u * (cx - x0) + 2.0 * t * (x1 - cx);
    let dy = 2.0 * u * (cy - y0) + 2.0 * t * (y1 - cy);
    js_hypot(dx, dy)
}

#[allow(clippy::too_many_arguments)]
#[inline(always)]
fn cubic_speed(x0: f64, y0: f64, ax: f64, ay: f64, bx: f64, by: f64, x1: f64, y1: f64, t: f64) -> f64 {
    let u = 1.0 - t;
    let dx = 3.0 * u * u * (ax - x0) + 6.0 * u * t * (bx - ax) + 3.0 * t * t * (x1 - bx);
    let dy = 3.0 * u * u * (ay - y0) + 6.0 * u * t * (by - ay) + 3.0 * t * t * (y1 - by);
    js_hypot(dx, dy)
}

#[allow(clippy::too_many_arguments)]
#[inline]
fn integrate_quad(x0: f64, y0: f64, cx: f64, cy: f64, x1: f64, y1: f64, t0: f64, t1: f64) -> f64 {
    let half = 0.5 * (t1 - t0);
    let mid = 0.5 * (t0 + t1);
    let mut sum = 0.0;
    for i in 0..8 {
        sum += GL_W[i] * quad_speed(x0, y0, cx, cy, x1, y1, mid + half * GL_T[i]);
    }
    half * sum
}

#[allow(clippy::too_many_arguments)]
#[inline]
fn integrate_cubic(x0: f64, y0: f64, ax: f64, ay: f64, bx: f64, by: f64, x1: f64, y1: f64, t0: f64, t1: f64) -> f64 {
    let half = 0.5 * (t1 - t0);
    let mid = 0.5 * (t0 + t1);
    let mut sum = 0.0;
    for i in 0..8 {
        sum += GL_W[i] * cubic_speed(x0, y0, ax, ay, bx, by, x1, y1, mid + half * GL_T[i]);
    }
    half * sum
}

fn make_quad_segment(x0: f64, y0: f64, cx: f64, cy: f64, x1: f64, y1: f64) -> Segment {
    let mut lut = [0.0; LUT_SUBDIVS + 1];
    let mut acc = 0.0;
    for i in 1..=LUT_SUBDIVS {
        acc += integrate_quad(
            x0,
            y0,
            cx,
            cy,
            x1,
            y1,
            ((i - 1) as f64) / (LUT_SUBDIVS as f64),
            (i as f64) / (LUT_SUBDIVS as f64),
        );
        lut[i] = acc;
    }
    Segment::Quad {
        x0,
        y0,
        cx,
        cy,
        x1,
        y1,
        len: acc,
        lut,
    }
}

#[allow(clippy::too_many_arguments)]
fn make_cubic_segment(x0: f64, y0: f64, ax: f64, ay: f64, bx: f64, by: f64, x1: f64, y1: f64) -> Segment {
    let mut lut = [0.0; LUT_SUBDIVS + 1];
    let mut acc = 0.0;
    for i in 1..=LUT_SUBDIVS {
        acc += integrate_cubic(
            x0,
            y0,
            ax,
            ay,
            bx,
            by,
            x1,
            y1,
            ((i - 1) as f64) / (LUT_SUBDIVS as f64),
            (i as f64) / (LUT_SUBDIVS as f64),
        );
        lut[i] = acc;
    }
    Segment::Cubic {
        x0,
        y0,
        ax,
        ay,
        bx,
        by,
        x1,
        y1,
        len: acc,
        lut,
    }
}

fn extract_contours(cmds: &[f64], segments: &mut Vec<Segment>, contours: &mut Vec<ContourSpan>) -> (f64, Option<(f64, f64)>) {
    segments.clear();
    contours.clear();
    let n = cmds.len();
    let mut seg_start = 0usize;
    let mut contour_len = 0.0;
    let mut total_len = 0.0;
    let mut x0 = 0.0;
    let mut y0 = 0.0;
    let mut sx = 0.0;
    let mut sy = 0.0;
    let mut has_move = false;
    let mut first_point: Option<(f64, f64)> = None;
    let mut i = 0usize;

    let finish = |closed: bool, segments: &Vec<Segment>, contours: &mut Vec<ContourSpan>, seg_start: &mut usize, contour_len: &mut f64, total_len: &mut f64| {
        let seg_end = segments.len();
        if seg_end > *seg_start {
            contours.push(ContourSpan {
                start: *seg_start,
                end: seg_end,
                len: *contour_len,
                closed,
            });
            *total_len += *contour_len;
            *seg_start = seg_end;
            *contour_len = 0.0;
        }
    };

    while i < n {
        let op = cmds[i];
        i += 1;
        if op == PATH_VERB_MOVE {
            if i + 2 > n {
                break;
            }
            finish(false, segments, contours, &mut seg_start, &mut contour_len, &mut total_len);
            x0 = cmds[i];
            y0 = cmds[i + 1];
            sx = x0;
            sy = y0;
            i += 2;
            has_move = true;
            if first_point.is_none() {
                first_point = Some((x0, y0));
            }
        } else if op == PATH_VERB_LINE {
            if i + 2 > n {
                break;
            }
            let x1 = cmds[i];
            let y1 = cmds[i + 1];
            i += 2;
            if !has_move {
                x0 = x1;
                y0 = y1;
                sx = x1;
                sy = y1;
                has_move = true;
                if first_point.is_none() {
                    first_point = Some((x0, y0));
                }
            } else {
                let len = js_hypot(x1 - x0, y1 - y0);
                if len > EPS {
                    segments.push(Segment::Line { x0, y0, x1, y1, len });
                    contour_len += len;
                }
                x0 = x1;
                y0 = y1;
            }
        } else if op == PATH_VERB_QUAD {
            if i + 4 > n {
                break;
            }
            let cx = cmds[i];
            let cy = cmds[i + 1];
            let x1 = cmds[i + 2];
            let y1 = cmds[i + 3];
            i += 4;
            if !has_move {
                x0 = cx;
                y0 = cy;
                sx = cx;
                sy = cy;
                has_move = true;
                if first_point.is_none() {
                    first_point = Some((x0, y0));
                }
            }
            let seg = make_quad_segment(x0, y0, cx, cy, x1, y1);
            let slen = seg.len();
            if slen > EPS {
                segments.push(seg);
                contour_len += slen;
            }
            x0 = x1;
            y0 = y1;
        } else if op == PATH_VERB_CUBIC {
            if i + 6 > n {
                break;
            }
            let ax = cmds[i];
            let ay = cmds[i + 1];
            let bx = cmds[i + 2];
            let by = cmds[i + 3];
            let x1 = cmds[i + 4];
            let y1 = cmds[i + 5];
            i += 6;
            if !has_move {
                x0 = ax;
                y0 = ay;
                sx = ax;
                sy = ay;
                has_move = true;
                if first_point.is_none() {
                    first_point = Some((x0, y0));
                }
            }
            let seg = make_cubic_segment(x0, y0, ax, ay, bx, by, x1, y1);
            let slen = seg.len();
            if slen > EPS {
                segments.push(seg);
                contour_len += slen;
            }
            x0 = x1;
            y0 = y1;
        } else if op == PATH_VERB_CLOSE {
            if has_move {
                let len = js_hypot(sx - x0, sy - y0);
                if len > EPS {
                    segments.push(Segment::Line { x0, y0, x1: sx, y1: sy, len });
                    contour_len += len;
                }
                x0 = sx;
                y0 = sy;
                finish(true, segments, contours, &mut seg_start, &mut contour_len, &mut total_len);
            }
        } else {
            break;
        }
    }
    finish(false, segments, contours, &mut seg_start, &mut contour_len, &mut total_len);
    (total_len, first_point)
}

fn invert_segment_param(seg: &Segment, dist: f64) -> f64 {
    let seg_len = seg.len();
    if dist <= 0.0 {
        return 0.0;
    }
    if dist >= seg_len {
        return 1.0;
    }
    let lut = match seg {
        Segment::Line { .. } => return dist / seg_len,
        Segment::Quad { lut, .. } | Segment::Cubic { lut, .. } => lut,
    };

    let mut lo_idx = 0usize;
    let mut hi_idx = LUT_SUBDIVS;
    while lo_idx + 1 < hi_idx {
        let mid = (lo_idx + hi_idx) >> 1;
        if lut[mid] <= dist {
            lo_idx = mid;
        } else {
            hi_idx = mid;
        }
    }
    let s_lo = lut[lo_idx];
    let s_hi = lut[lo_idx + 1];
    let t_start = (lo_idx as f64) / (LUT_SUBDIVS as f64);
    let t_end = ((lo_idx + 1) as f64) / (LUT_SUBDIVS as f64);
    let mut lo = t_start;
    let mut hi = t_end;
    let mut t = if s_hi > s_lo {
        t_start + ((dist - s_lo) / (s_hi - s_lo)) * (t_end - t_start)
    } else {
        0.5 * (t_start + t_end)
    };

    for _ in 0..8 {
        let sub_arc = match *seg {
            Segment::Quad { x0, y0, cx, cy, x1, y1, .. } => s_lo + integrate_quad(x0, y0, cx, cy, x1, y1, t_start, t),
            Segment::Cubic {
                x0,
                y0,
                ax,
                ay,
                bx,
                by,
                x1,
                y1,
                ..
            } => s_lo + integrate_cubic(x0, y0, ax, ay, bx, by, x1, y1, t_start, t),
            Segment::Line { .. } => unreachable!(),
        };
        let err = sub_arc - dist;
        if err.abs() <= 1e-10 {
            break;
        }
        if err < 0.0 {
            lo = t;
        } else {
            hi = t;
        }
        let d = match *seg {
            Segment::Quad { x0, y0, cx, cy, x1, y1, .. } => quad_speed(x0, y0, cx, cy, x1, y1, t),
            Segment::Cubic {
                x0,
                y0,
                ax,
                ay,
                bx,
                by,
                x1,
                y1,
                ..
            } => cubic_speed(x0, y0, ax, ay, bx, by, x1, y1, t),
            Segment::Line { .. } => unreachable!(),
        };
        let next = if d > EPS { t - err / d } else { 0.5 * (lo + hi) };
        t = if next > lo && next < hi { next } else { 0.5 * (lo + hi) };
    }
    t
}

#[inline]
fn eval_segment_point(seg: &Segment, t: f64) -> (f64, f64) {
    match *seg {
        Segment::Line { x0, y0, x1, y1, .. } => (x0 + (x1 - x0) * t, y0 + (y1 - y0) * t),
        Segment::Quad { x0, y0, cx, cy, x1, y1, .. } => {
            let u = 1.0 - t;
            (u * u * x0 + 2.0 * u * t * cx + t * t * x1, u * u * y0 + 2.0 * u * t * cy + t * t * y1)
        }
        Segment::Cubic {
            x0,
            y0,
            ax,
            ay,
            bx,
            by,
            x1,
            y1,
            ..
        } => {
            let u = 1.0 - t;
            (
                u * u * u * x0 + 3.0 * u * u * t * ax + 3.0 * u * t * t * bx + t * t * t * x1,
                u * u * u * y0 + 3.0 * u * u * t * ay + 3.0 * u * t * t * by + t * t * t * y1,
            )
        }
    }
}

#[inline]
fn eval_segment_derivative(seg: &Segment, t: f64) -> (f64, f64) {
    match *seg {
        Segment::Line { x0, y0, x1, y1, .. } => (x1 - x0, y1 - y0),
        Segment::Quad { x0, y0, cx, cy, x1, y1, .. } => {
            let u = 1.0 - t;
            (2.0 * u * (cx - x0) + 2.0 * t * (x1 - cx), 2.0 * u * (cy - y0) + 2.0 * t * (y1 - cy))
        }
        Segment::Cubic {
            x0,
            y0,
            ax,
            ay,
            bx,
            by,
            x1,
            y1,
            ..
        } => {
            let u = 1.0 - t;
            (
                3.0 * u * u * (ax - x0) + 6.0 * u * t * (bx - ax) + 3.0 * t * t * (x1 - bx),
                3.0 * u * u * (ay - y0) + 6.0 * u * t * (by - ay) + 3.0 * t * t * (y1 - by),
            )
        }
    }
}

fn eval_segment_tangent(seg: &Segment, t: f64) -> (f64, f64) {
    let (mut dx, mut dy) = eval_segment_derivative(seg, t);
    let mut mag = js_hypot(dx, dy);
    if mag <= EPS {
        let probe = if t < 0.5 { js_min(1.0, t + 1e-4) } else { js_max(0.0, t - 1e-4) };
        (dx, dy) = eval_segment_derivative(seg, probe);
        mag = js_hypot(dx, dy);
    }
    if mag <= EPS {
        let (x0, y0, x1, y1) = match *seg {
            Segment::Line { x0, y0, x1, y1, .. } | Segment::Quad { x0, y0, x1, y1, .. } | Segment::Cubic { x0, y0, x1, y1, .. } => (x0, y0, x1, y1),
        };
        dx = x1 - x0;
        dy = y1 - y0;
        mag = js_hypot(dx, dy);
    }
    if mag > EPS { (dx / mag, dy / mag) } else { (1.0, 0.0) }
}

fn locate_at_distance(segments: &[Segment], contours: &[ContourSpan], dist: f64) -> (Segment, f64) {
    let mut acc = 0.0;
    let mut last_seg = segments[0];
    for c in contours {
        for &seg in &segments[c.start..c.end] {
            last_seg = seg;
            let slen = seg.len();
            if acc + slen >= dist {
                return (seg, js_max(0.0, dist - acc));
            }
            acc += slen;
        }
    }
    (last_seg, last_seg.len())
}

fn emit_sub_segment(out: &mut Vec<f64>, seg: &Segment, t0: f64, t1: f64) {
    if t1 <= t0 + EPS {
        return;
    }
    match *seg {
        Segment::Line { x0, y0, x1, y1, .. } => {
            out.push(PATH_VERB_LINE);
            out.push(x0 + (x1 - x0) * t1);
            out.push(y0 + (y1 - y0) * t1);
        }
        Segment::Quad { x0, y0, cx, cy, x1, y1, .. } => {
            let ax = x0 + (cx - x0) * t1;
            let ay = y0 + (cy - y0) * t1;
            let bx = cx + (x1 - cx) * t1;
            let by = cy + (y1 - cy) * t1;
            let ex = ax + (bx - ax) * t1;
            let ey = ay + (by - ay) * t1;
            if t0 <= EPS {
                out.push(PATH_VERB_QUAD);
                out.push(ax);
                out.push(ay);
                out.push(ex);
                out.push(ey);
                return;
            }
            let u = t0 / t1;
            let rcx = ax + (ex - ax) * u;
            let rcy = ay + (ey - ay) * u;
            out.push(PATH_VERB_QUAD);
            out.push(rcx);
            out.push(rcy);
            out.push(ex);
            out.push(ey);
        }
        Segment::Cubic {
            x0,
            y0,
            ax,
            ay,
            bx,
            by,
            x1,
            y1,
            ..
        } => {
            let p01x = x0 + (ax - x0) * t1;
            let p01y = y0 + (ay - y0) * t1;
            let p12x = ax + (bx - ax) * t1;
            let p12y = ay + (by - ay) * t1;
            let p23x = bx + (x1 - bx) * t1;
            let p23y = by + (y1 - by) * t1;
            let p012x = p01x + (p12x - p01x) * t1;
            let p012y = p01y + (p12y - p01y) * t1;
            let p123x = p12x + (p23x - p12x) * t1;
            let p123y = p12y + (p23y - p12y) * t1;
            let l3x = p012x + (p123x - p012x) * t1;
            let l3y = p012y + (p123y - p012y) * t1;
            if t0 <= EPS {
                out.push(PATH_VERB_CUBIC);
                out.push(p01x);
                out.push(p01y);
                out.push(p012x);
                out.push(p012y);
                out.push(l3x);
                out.push(l3y);
                return;
            }
            let u = t0 / t1;
            let q12x = p01x + (p012x - p01x) * u;
            let q12y = p01y + (p012y - p01y) * u;
            let q23x = p012x + (l3x - p012x) * u;
            let q23y = p012y + (l3y - p012y) * u;
            let q123x = q12x + (q23x - q12x) * u;
            let q123y = q12y + (q23y - q12y) * u;
            out.push(PATH_VERB_CUBIC);
            out.push(q123x);
            out.push(q123y);
            out.push(q23x);
            out.push(q23y);
            out.push(l3x);
            out.push(l3y);
        }
    }
}

/// Total arc length of `cmds` across all contours, in logical units.
pub fn path_length(cmds: &[f64], scratch: &mut PathOpsScratch) -> f64 {
    let (total_len, _) = extract_contours(cmds, &mut scratch.segments, &mut scratch.contours);
    total_len
}

/// Point `(x, y)` on `cmds` at arc-length fraction `u` in `[0, 1]`.
pub fn path_point_at(cmds: &[f64], u: f64, scratch: &mut PathOpsScratch) -> (f64, f64) {
    let (total_len, first_point) = extract_contours(cmds, &mut scratch.segments, &mut scratch.contours);
    if total_len <= EPS {
        return first_point.unwrap_or((0.0, 0.0));
    }
    let clamped = js_max(0.0, js_min(1.0, u));
    let (seg, local_dist) = locate_at_distance(&scratch.segments, &scratch.contours, clamped * total_len);
    eval_segment_point(&seg, invert_segment_param(&seg, local_dist))
}

/// Normalized unit tangent `(tx, ty)` on `cmds` at arc-length fraction `u` in `[0, 1]`.
pub fn path_tangent_at(cmds: &[f64], u: f64, scratch: &mut PathOpsScratch) -> (f64, f64) {
    let (total_len, _) = extract_contours(cmds, &mut scratch.segments, &mut scratch.contours);
    if total_len <= EPS {
        return (1.0, 0.0);
    }
    let clamped = js_max(0.0, js_min(1.0, u));
    let (seg, local_dist) = locate_at_distance(&scratch.segments, &scratch.contours, clamped * total_len);
    eval_segment_tangent(&seg, invert_segment_param(&seg, local_dist))
}

/// Extracts the arc-length sub-path of `cmds` between fractions `start` and `end` in `[0, 1]`.
pub fn trim_path(cmds: &[f64], start: f64, end: f64, out: &mut Vec<f64>, scratch: &mut PathOpsScratch) {
    out.clear();
    let s0 = js_max(0.0, js_min(1.0, start));
    let s1 = js_max(0.0, js_min(1.0, end));
    if s1 <= s0 {
        return;
    }
    let (total_len, _) = extract_contours(cmds, &mut scratch.segments, &mut scratch.contours);
    if total_len <= EPS {
        return;
    }
    let d_start = s0 * total_len;
    let d_end = s1 * total_len;
    let mut acc = 0.0;

    for contour in &scratch.contours {
        let contour_start = acc;
        let contour_end = acc + contour.len;
        if contour_end <= d_start + EPS || contour_start >= d_end - EPS {
            acc = contour_end;
            continue;
        }
        let whole_contour = d_start <= contour_start + EPS && d_end >= contour_end - EPS;
        let mut started = false;
        for seg in &scratch.segments[contour.start..contour.end] {
            let seg_start = acc;
            let slen = seg.len();
            let seg_end = acc + slen;
            acc = seg_end;
            if seg_end <= d_start + EPS || seg_start >= d_end - EPS {
                continue;
            }
            let local_start = js_max(0.0, d_start - seg_start);
            let local_end = js_min(slen, d_end - seg_start);
            let t0 = invert_segment_param(seg, local_start);
            let t1 = invert_segment_param(seg, local_end);
            if !started {
                let (mx, my) = eval_segment_point(seg, t0);
                out.push(PATH_VERB_MOVE);
                out.push(mx);
                out.push(my);
                started = true;
            }
            emit_sub_segment(out, seg, t0, t1);
        }
        if whole_contour && contour.closed && started {
            out.push(PATH_VERB_CLOSE);
        }
    }
}

fn sample_contours(segments: &[Segment], contours: &[ContourSpan], n: usize, pts_out: &mut Vec<(f64, f64)>, closed_out: &mut Vec<bool>) {
    pts_out.clear();
    closed_out.clear();
    pts_out.reserve(contours.len() * n);
    closed_out.reserve(contours.len());
    for contour in contours {
        closed_out.push(contour.closed);
        let denom = if contour.closed { n } else { n - 1 };
        let segs = &segments[contour.start..contour.end];
        for k in 0..n {
            let target = if denom > 0 { ((k as f64) / (denom as f64)) * contour.len } else { 0.0 };
            let mut acc = 0.0;
            let mut seg = &segs[0];
            let mut local = 0.0;
            for (j, s) in segs.iter().enumerate() {
                seg = s;
                let slen = s.len();
                if acc + slen >= target || j == segs.len() - 1 {
                    local = js_max(0.0, js_min(slen, target - acc));
                    break;
                }
                acc += slen;
            }
            pts_out.push(eval_segment_point(seg, invert_segment_param(seg, local)));
        }
    }
}

fn signed_area(pts: &[(f64, f64)]) -> f64 {
    let mut area = 0.0;
    let n = pts.len();
    for i in 0..n {
        let a = pts[i];
        let b = pts[(i + 1) % n];
        area += a.0 * b.1 - b.0 * a.1;
    }
    0.5 * area
}

fn centroid(pts: &[(f64, f64)]) -> (f64, f64) {
    let mut sx = 0.0;
    let mut sy = 0.0;
    for &pt in pts {
        sx += pt.0;
        sy += pt.1;
    }
    let n = if pts.is_empty() { 1.0 } else { pts.len() as f64 };
    (sx / n, sy / n)
}

fn align_contour_b(pts_a: &[(f64, f64)], pts_b: &[(f64, f64)], closed: bool, out: &mut Vec<(f64, f64)>) {
    let n = pts_a.len();
    out.clear();
    out.reserve(n);
    if closed {
        let area_a = signed_area(pts_a);
        let area_b = signed_area(pts_b);
        let reversed = area_a * area_b < 0.0;
        let get_b = |idx: usize| -> (f64, f64) { if reversed { pts_b[n - 1 - idx] } else { pts_b[idx] } };
        let mut best_shift = 0usize;
        let mut best_cost = f64::INFINITY;
        for shift in 0..n {
            let mut cost = 0.0;
            for (k, &a) in pts_a.iter().enumerate() {
                let b = get_b((k + shift) % n);
                let dx = a.0 - b.0;
                let dy = a.1 - b.1;
                cost += dx * dx + dy * dy;
            }
            if cost < best_cost {
                best_cost = cost;
                best_shift = shift;
            }
        }
        for k in 0..n {
            out.push(get_b((k + best_shift) % n));
        }
        return;
    }

    let mut fwd = 0.0;
    let mut rev = 0.0;
    for k in 0..n {
        let a = pts_a[k];
        let bf = pts_b[k];
        let br = pts_b[n - 1 - k];
        let dxf = a.0 - bf.0;
        let dyf = a.1 - bf.1;
        let dxr = a.0 - br.0;
        let dyr = a.1 - br.1;
        fwd += dxf * dxf + dyf * dyf;
        rev += dxr * dxr + dyr * dyr;
    }
    if rev < fwd {
        for k in 0..n {
            out.push(pts_b[n - 1 - k]);
        }
    } else {
        out.extend_from_slice(pts_b);
    }
}

/// Smoothly morphs `a_cmds` into `b_cmds` at factor `t` using uniform arc-length resampling and optimal cyclic alignment.
pub fn lerp_path(a_cmds: &[f64], b_cmds: &[f64], t: f64, samples: usize, out: &mut Vec<f64>, scratch: &mut PathOpsScratch) {
    out.clear();
    if samples < 2 || !t.is_finite() {
        return;
    }
    if t == 0.0 {
        out.extend_from_slice(a_cmds);
        return;
    }
    if t == 1.0 {
        out.extend_from_slice(b_cmds);
        return;
    }

    extract_contours(a_cmds, &mut scratch.segments, &mut scratch.contours);
    sample_contours(&scratch.segments, &scratch.contours, samples, &mut scratch.pts_a, &mut scratch.closed_a);

    extract_contours(b_cmds, &mut scratch.segments, &mut scratch.contours);
    sample_contours(&scratch.segments, &scratch.contours, samples, &mut scratch.pts_b, &mut scratch.closed_b);

    let count = scratch.closed_a.len().max(scratch.closed_b.len());
    if count == 0 {
        return;
    }

    for idx in 0..count {
        let has_a = idx < scratch.closed_a.len();
        let has_b = idx < scratch.closed_b.len();
        let (closed, pts_a_slice, raw_b_slice): (bool, &[(f64, f64)], &[(f64, f64)]) = if has_a && has_b {
            (
                scratch.closed_a[idx] || scratch.closed_b[idx],
                &scratch.pts_a[idx * samples..(idx + 1) * samples],
                &scratch.pts_b[idx * samples..(idx + 1) * samples],
            )
        } else if has_a {
            let a_slice = &scratch.pts_a[idx * samples..(idx + 1) * samples];
            let c = centroid(a_slice);
            scratch.pts_deg.clear();
            scratch.pts_deg.resize(samples, c);
            (scratch.closed_a[idx], a_slice, &scratch.pts_deg)
        } else {
            let b_slice = &scratch.pts_b[idx * samples..(idx + 1) * samples];
            let c = centroid(b_slice);
            scratch.pts_deg.clear();
            scratch.pts_deg.resize(samples, c);
            (scratch.closed_b[idx], &scratch.pts_deg, b_slice)
        };

        align_contour_b(pts_a_slice, raw_b_slice, closed, &mut scratch.pts_rot);

        for (k, (&pa, &pb)) in pts_a_slice.iter().zip(scratch.pts_rot.iter()).enumerate() {
            let x = pa.0 + (pb.0 - pa.0) * t;
            let y = pa.1 + (pb.1 - pa.1) * t;
            out.push(if k == 0 { PATH_VERB_MOVE } else { PATH_VERB_LINE });
            out.push(x);
            out.push(y);
        }
        if closed {
            out.push(PATH_VERB_CLOSE);
        }
    }
}
