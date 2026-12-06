//! `core.js smoothPts`, shared by `compile_cel`, `wob`, `smoothPts`, and `curvePath`.

use crate::marks::js_math::{js_hypot, js_max, js_round};
use crate::marks::{PATH_VERB_CLOSE, PATH_VERB_LINE, PATH_VERB_MOVE};

/// Catmull-Rom interpolation through `n` `(x, y)` pairs in `pts`, keeping sharp turns as corners.
pub fn smooth_pts(pts: &[f64], n: usize, close: bool, step: f64, corner: f64, out: &mut Vec<(f64, f64)>) {
    out.clear();
    if n == 0 || !(step > 0.0 && step.is_finite()) {
        return;
    }
    let tau = std::f64::consts::PI * 2.0;
    if n < 2 {
        for i in 0..n {
            out.push((pts[2 * i], pts[2 * i + 1]));
        }
        return;
    }
    let p = |i: isize| -> (f64, f64) {
        let j = if close {
            i.rem_euclid(n as isize) as usize
        } else {
            i.clamp(0, (n as isize) - 1) as usize
        };
        (pts[2 * j], pts[2 * j + 1])
    };
    let mut sharp = vec![false; n];
    for (i, slot) in sharp.iter_mut().enumerate() {
        if !close && (i == 0 || i == n - 1) {
            *slot = true;
            continue;
        }
        let ii = i as isize;
        let a = p(ii - 1);
        let b = p(ii);
        let d = p(ii + 1);
        let mut t = ((d.1 - b.1).atan2(d.0 - b.0) - (b.1 - a.1).atan2(b.0 - a.0)).abs();
        if t > std::f64::consts::PI {
            t = tau - t;
        }
        *slot = t > corner;
    }
    let segs = if close { n } else { n - 1 };
    out.reserve(segs * 4 + 1);
    for i in 0..segs {
        let ii = i as isize;
        let p1 = p(ii);
        let p2 = p(ii + 1);
        let c1 = sharp[i % n];
        let c2 = sharp[(i + 1) % n];
        let p0 = if c1 { (2.0 * p1.0 - p2.0, 2.0 * p1.1 - p2.1) } else { p(ii - 1) };
        let p3 = if c2 { (2.0 * p2.0 - p1.0, 2.0 * p2.1 - p1.1) } else { p(ii + 2) };
        let m = js_max(1.0, js_round(js_hypot(p2.0 - p1.0, p2.1 - p1.1) / step)) as usize;
        for k in 0..m {
            let t = (k as f64) / (m as f64);
            let t2 = t * t;
            let t3 = t2 * t;
            out.push((
                0.5 * (2.0 * p1.0 + (p2.0 - p0.0) * t + (2.0 * p0.0 - 5.0 * p1.0 + 4.0 * p2.0 - p3.0) * t2 + (3.0 * p1.0 - p0.0 - 3.0 * p2.0 + p3.0) * t3),
                0.5 * (2.0 * p1.1 + (p2.1 - p0.1) * t + (2.0 * p0.1 - 5.0 * p1.1 + 4.0 * p2.1 - p3.1) * t2 + (3.0 * p1.1 - p0.1 - 3.0 * p2.1 + p3.1) * t3),
            ));
        }
    }
    if !close {
        out.push((pts[2 * (n - 1)], pts[2 * (n - 1) + 1]));
    }
}

/// Catmull-Rom interpolation written as flat `[x0, y0, x1, y1, ...]` coordinates.
pub fn smooth_pts_flat(pts: &[f64], n: usize, close: bool, step: f64, corner: f64, out: &mut Vec<f64>, scratch_q: &mut Vec<(f64, f64)>) {
    out.clear();
    smooth_pts(pts, n, close, step, corner, scratch_q);
    out.reserve(scratch_q.len() * 2);
    for &(x, y) in scratch_q.iter() {
        out.push(x);
        out.push(y);
    }
}

/// Catmull-Rom smooth path through `n` `(x, y)` pairs (`step = 3`), encoded as `[PathVerb, x, y, ...]`.
pub fn curve_path(pts: &[f64], n: usize, close: bool, corner: f64, out: &mut Vec<f64>, scratch_q: &mut Vec<(f64, f64)>) {
    out.clear();
    smooth_pts(pts, n, close, 3.0, corner, scratch_q);
    if scratch_q.is_empty() {
        return;
    }
    out.reserve(scratch_q.len() * 3 + usize::from(close));
    for (i, &(x, y)) in scratch_q.iter().enumerate() {
        out.push(if i == 0 { PATH_VERB_MOVE } else { PATH_VERB_LINE });
        out.push(x);
        out.push(y);
    }
    if close {
        out.push(PATH_VERB_CLOSE);
    }
}
