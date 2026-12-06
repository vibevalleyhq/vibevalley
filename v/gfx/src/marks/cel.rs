//! `cels.js compileCel` and `drawCel`.

use crate::marks::js_math::{js_hash_fast, js_hypot, js_max, js_min, js_noise1_fast, js_seed_term};
use crate::marks::smooth::smooth_pts;

#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct DollyCelMark {
    pub x0: f64,
    pub y0: f64,
    pub x1: f64,
    pub y1: f64,
    pub lw: f64,
    pub alpha: f64,
    pub r: f64,
    pub g: f64,
    pub b: f64,
    pub a: f64,
    pub set_stroke: u8,
}

#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct DollyCelSummary {
    pub final_lw: f64,
    pub final_alpha: f64,
    pub final_r: f64,
    pub final_g: f64,
    pub final_b: f64,
    pub final_a: f64,
    pub final_set_stroke: u8,
}

#[allow(clippy::too_many_arguments)]
pub fn compile_cel_stroke(
    pts: &[f64],
    n: usize,
    close: bool,
    corner: f64,
    width: f64,
    keys: &[f64],
    nk: usize,
    out: &mut Vec<f64>,
    scratch_q: &mut Vec<(f64, f64)>,
    scratch_lengths: &mut Vec<f64>,
) -> usize {
    smooth_pts(pts, n, close, 1.2, corner, scratch_q);
    if close {
        let first = scratch_q[0];
        scratch_q.push(first);
    }
    let q_count = scratch_q.len();
    scratch_lengths.clear();
    scratch_lengths.resize(q_count, 0.0);
    for i in 1..q_count.max(1) {
        scratch_lengths[i] = scratch_lengths[i - 1] + js_hypot(scratch_q[i].0 - scratch_q[i - 1].0, scratch_q[i].1 - scratch_q[i - 1].1);
    }
    let length = scratch_lengths[q_count - 1];
    let ns = js_max(2.0, (length / 1.3).ceil()) as usize;
    let base = out.len();
    out.resize(base + (ns + 1) * 6, 0.0);
    let o = &mut out[base..];
    let mut lo = 1usize;
    let max_lo = q_count - 1;
    for i in 0..=ns {
        let u = (i as f64) / (ns as f64);
        let d = js_max(0.0, js_min(1.0, u)) * length;
        while lo < max_lo && scratch_lengths[lo] < d {
            lo += 1;
        }
        let a = scratch_q[lo - 1];
        let b = scratch_q[lo];
        let seg = scratch_lengths[lo] - scratch_lengths[lo - 1];
        let t = if seg != 0.0 { (d - scratch_lengths[lo - 1]) / seg } else { 0.0 };
        let w = if nk == 0 {
            1.0
        } else if u <= keys[0] {
            keys[1]
        } else {
            let mut v = keys[2 * (nk - 1) + 1];
            for k in 1..nk {
                if u <= keys[2 * k] {
                    let a0 = keys[2 * (k - 1)];
                    let a1 = keys[2 * (k - 1) + 1];
                    let b0 = keys[2 * k];
                    let b1 = keys[2 * k + 1];
                    v = a1 + (b1 - a1) * ((u - a0) / (b0 - a0));
                    break;
                }
            }
            v
        };
        let r = &mut o[i * 6..i * 6 + 6];
        r[0] = a.0 + (b.0 - a.0) * t;
        r[1] = a.1 + (b.1 - a.1) * t;
        r[2] = if seg != 0.0 { (b.0 - a.0) / seg } else { 1.0 };
        r[3] = if seg != 0.0 { (b.1 - a.1) / seg } else { 0.0 };
        r[4] = u;
        r[5] = width * w;
    }
    ns + 1
}

/// Compiles packed cel input `f` into `draw_cel`'s packed cel format in `out`.
///
/// # Safety
/// `f` must point to a valid packed cel buffer of at least `n` elements.
pub unsafe fn compile_cel(f: *const f64, _n: usize, out: &mut Vec<f64>, scratch_q: &mut Vec<(f64, f64)>, scratch_lengths: &mut Vec<f64>) {
    unsafe {
        out.clear();
        let ns = (*f as isize).max(0) as usize;
        out.push(ns as f64);
        let mut k = 1usize;
        for _ in 0..ns {
            let close = *f.add(k) == 1.0;
            let corner = *f.add(k + 1);
            let width = *f.add(k + 2);
            let head_idx = out.len();
            out.resize(head_idx + 9, 0.0);
            out[head_idx + 1] = *f.add(k + 3);
            out[head_idx + 2] = width;
            out[head_idx + 3] = *f.add(k + 4);
            for j in 0..5 {
                out[head_idx + 4 + j] = *f.add(k + 5 + j);
            }
            let np = (*f.add(k + 10) as isize).max(0) as usize;
            let pts = std::slice::from_raw_parts(f.add(k + 11), 2 * np);
            let nk = (*f.add(k + 11 + 2 * np) as isize).max(0) as usize;
            let keys = std::slice::from_raw_parts(f.add(k + 12 + 2 * np), 2 * nk);
            let m = compile_cel_stroke(pts, np, close, corner, width, keys, nk, out, scratch_q, scratch_lengths);
            let count_idx = out.len() - m * 6 - 9;
            out[count_idx] = m as f64;
            k += 12 + 2 * np + 2 * nk;
        }
    }
}

/// Evaluates `draw_cel` operands `o` under affine transform `m[0..6]`, writing mark segments into `out_marks`.
///
/// # Safety
/// `o` must point to valid `drawCel` operands (`At.DrawCel.pencil` onward).
#[allow(clippy::too_many_arguments)]
pub unsafe fn draw_cel(
    o: *const f64,
    m: &[f64; 6],
    init_lw: f64,
    init_alpha: f64,
    init_r: f64,
    init_g: f64,
    init_b: f64,
    init_a: f64,
    out_marks: &mut Vec<DollyCelMark>,
) -> DollyCelSummary {
    unsafe {
        out_marks.clear();
        let pencil = *o == 1.0;
        let opacity = *o.add(1);
        let colour_ok = *o.add(2) == 1.0;
        let inherited = init_alpha * opacity;
        let f = o.add(8);
        let n_strokes = *f as isize;
        let mut cur_lw = init_lw;
        let mut cur_alpha = init_alpha;
        let mut cr = init_r;
        let mut cg = init_g;
        let mut cb = init_b;
        let mut ca = init_a;
        let mut stroke_set = false;
        let m0 = m[0];
        let m1 = m[1];
        let m2 = m[2];
        let m3 = m[3];
        let m4 = m[4];
        let m5 = m[5];

        let mut k = 1usize;
        for _ in 0..n_strokes {
            let sample_count = *f.add(k) as isize;
            let seed = *f.add(k + 1);
            let seed_term = js_seed_term(seed);
            let width = *f.add(k + 2);
            let s_opacity = *f.add(k + 3);
            let flag = *f.add(k + 4) as isize;
            if flag == 1 {
                cr = *f.add(k + 5);
                cg = *f.add(k + 6);
                cb = *f.add(k + 7);
                ca = *f.add(k + 8);
                stroke_set = true;
            } else if flag == 0 && colour_ok {
                cr = *o.add(3);
                cg = *o.add(4);
                cb = *o.add(5);
                ca = *o.add(6);
                stroke_set = true;
            }
            let s_ptr = f.add(k + 9);
            k += 9 + (sample_count as usize) * 6;
            if sample_count < 2 {
                continue;
            }
            let passes = if pencil { 3 } else { 1 };
            let alpha_base = inherited * s_opacity;
            let set_stroke_flag = if stroke_set { 1 } else { 0 };
            for pass in 0..passes {
                let spread = if pencil { ((pass - 1) as f64) * width * 0.30 } else { 0.0 };
                let pass_off = (pass * 11) as f64;
                let point = |a: *const f64| -> (f64, f64) {
                    let u = *a.add(4);
                    let drift = (js_noise1_fast(u * 5.0 + pass_off, seed_term) * 0.20 + spread) * (std::f64::consts::PI * u).sin();
                    (*a - *a.add(3) * drift, *a.add(1) + *a.add(2) * drift)
                };
                let mut last_idx: isize = -1;
                let mut last_dx = 0.0;
                let mut last_dy = 0.0;
                let mut last_finite = false;
                for i in 1..sample_count {
                    let a = s_ptr.add(((i - 1) * 6) as usize);
                    let b = s_ptr.add((i * 6) as usize);
                    let tooth = js_hash_fast((i * 3 + pass) as f64, seed_term);
                    if pencil && tooth < 0.08 + 0.10 * (1.0 - js_min(1.0, *b.add(5) / width)) {
                        continue;
                    }
                    let pressure = js_max(0.04, (*a.add(5) + *b.add(5)) / 2.0);
                    let lw = if pencil { js_max(0.18, pressure * 0.40) } else { pressure };
                    if lw > 0.0 && lw.is_finite() {
                        cur_lw = lw;
                    }
                    let alpha = alpha_base * if pencil { 0.34 + tooth * 0.30 } else { 0.90 };
                    if (0.0..=1.0).contains(&alpha) {
                        cur_alpha = alpha;
                    }
                    let (x0_dev, y0_dev, p0_finite) = if last_idx == i - 1 {
                        (last_dx, last_dy, last_finite)
                    } else {
                        let (x0, y0) = point(a);
                        let fin = x0.is_finite() && y0.is_finite();
                        if fin {
                            (m0 * x0 + m2 * y0 + m4, m1 * x0 + m3 * y0 + m5, true)
                        } else {
                            (0.0, 0.0, false)
                        }
                    };
                    let (x1, y1) = point(b);
                    let p1_finite = x1.is_finite() && y1.is_finite();
                    let (x1_dev, y1_dev) = if p1_finite {
                        (m0 * x1 + m2 * y1 + m4, m1 * x1 + m3 * y1 + m5)
                    } else {
                        (0.0, 0.0)
                    };
                    last_idx = i;
                    last_dx = x1_dev;
                    last_dy = y1_dev;
                    last_finite = p1_finite;
                    if !(p0_finite && p1_finite) {
                        continue;
                    }
                    out_marks.push(DollyCelMark {
                        x0: x0_dev,
                        y0: y0_dev,
                        x1: x1_dev,
                        y1: y1_dev,
                        lw: cur_lw,
                        alpha: cur_alpha,
                        r: cr,
                        g: cg,
                        b: cb,
                        a: ca,
                        set_stroke: set_stroke_flag,
                    });
                }
            }
        }

        DollyCelSummary {
            final_lw: cur_lw,
            final_alpha: cur_alpha,
            final_r: cr,
            final_g: cg,
            final_b: cb,
            final_a: ca,
            final_set_stroke: if stroke_set { 1 } else { 0 },
        }
    }
}
