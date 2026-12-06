//! `core.js wob`, the hand-drawn wandering line.

use crate::marks::js_math::{JsRng, js_hypot, js_max, js_min, js_noise1_fast, js_round, js_seed_term};
use crate::marks::smooth::smooth_pts;
use crate::marks::{PATH_VERB_CLOSE, PATH_VERB_LINE, PATH_VERB_MOVE};

#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct DollyWobMark {
    pub x0: f64,
    pub y0: f64,
    pub x1: f64,
    pub y1: f64,
    pub lw: f64,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct WobSummary {
    pub final_lw: f64,
    pub is_pressure: bool,
}

/// Evaluates `wob` geometry for operands `o` under affine transform `m[0..6]`.
///
/// When `pressure == 0 || pressure.is_nan()`, writes `[PathVerb, x, y, ...]` into `out_cmds` and returns `is_pressure = false`.
/// Otherwise writes two-point segments with widths into `out_marks` and returns `is_pressure = true` and `final_lw`.
///
/// # Safety
/// `o` must point to valid `wob` operands (`pressure, amp, seed, close, smooth, step, corner, freq, lineWidth, np, pts...`).
#[allow(clippy::too_many_arguments)]
pub unsafe fn wob(
    o: *const f64,
    m: &[f64; 6],
    init_lw: f64,
    out_cmds: &mut Vec<f64>,
    out_marks: &mut Vec<DollyWobMark>,
    scratch_q: &mut Vec<(f64, f64)>,
    scratch_s: &mut Vec<f64>,
    scratch_out: &mut Vec<(f64, f64)>,
) -> WobSummary {
    unsafe {
        out_cmds.clear();
        out_marks.clear();
        let pressure = *o;
        let amp = *o.add(1);
        let seed = *o.add(2);
        let close = *o.add(3) == 1.0;
        let smooth = *o.add(4) == 1.0;
        let step = *o.add(5);
        let corner = *o.add(6);
        let freq = *o.add(7);
        let w = *o.add(8);
        let np = *o.add(9) as isize;
        if np < 2 {
            return WobSummary {
                final_lw: init_lw,
                is_pressure: false,
            };
        }
        let np_u = np as usize;
        let pts = std::slice::from_raw_parts(o.add(10), 2 * np_u);
        let tau = std::f64::consts::PI * 2.0;
        if smooth {
            smooth_pts(pts, np_u, close, step, corner, scratch_q);
        } else {
            scratch_q.clear();
            scratch_q.reserve(np_u);
            for i in 0..np_u {
                scratch_q.push((pts[2 * i], pts[2 * i + 1]));
            }
        }
        let n = scratch_q.len();
        scratch_s.clear();
        scratch_s.resize(n, 0.0);
        for i in 1..n.max(1) {
            scratch_s[i] = scratch_s[i - 1] + js_hypot(scratch_q[i].0 - scratch_q[i - 1].0, scratch_q[i].1 - scratch_q[i - 1].1);
        }
        let total_len = if close {
            scratch_s[n - 1] + js_hypot(scratch_q[0].0 - scratch_q[n - 1].0, scratch_q[0].1 - scratch_q[n - 1].1)
        } else {
            scratch_s[n - 1]
        };
        let mut rng = JsRng::new(seed);
        let ph = [rng.next() * tau, rng.next() * tau, rng.next() * tau, rng.next() * 100.0];
        let k1 = if close { js_max(2.0, js_round(total_len / 140.0 * freq)) } else { 0.0 };
        let k2 = k1 * 2.0 + 1.0;
        let k3 = k2 * 2.0 + 1.0;
        let sc = freq / 90.0;
        let seed_term_0 = js_seed_term(seed);
        let seed_term_7 = js_seed_term(seed + 7.0);

        scratch_out.clear();
        scratch_out.resize(n, (0.0, 0.0));
        for i in 0..n {
            let a = scratch_q[if i > 0 {
                i - 1
            } else if close {
                n - 1
            } else {
                0
            }];
            let b = scratch_q[if i < n - 1 {
                i + 1
            } else if close {
                0
            } else {
                n - 1
            }];
            let nx = a.1 - b.1;
            let ny = b.0 - a.0;
            let l0 = js_hypot(nx, ny);
            let l = if l0 == 0.0 || l0.is_nan() { 1.0 } else { l0 };
            let si = scratch_s[i];
            let d = if close {
                amp * (0.42 * (k1 * tau * si / total_len + ph[0]).sin()
                    + 0.26 * (k2 * tau * si / total_len + ph[1]).sin()
                    + 0.14 * (k3 * tau * si / total_len + ph[2]).sin())
            } else {
                amp * (0.55 * js_noise1_fast(si * sc + ph[3], seed_term_0) + 0.28 * js_noise1_fast(si * sc * 2.6 + ph[3] * 3.0, seed_term_7))
            };
            scratch_out[i] = (scratch_q[i].0 + nx / l * d, scratch_q[i].1 + ny / l * d);
        }

        let m0 = m[0];
        let m1 = m[1];
        let m2 = m[2];
        let m3 = m[3];
        let m4 = m[4];
        let m5 = m[5];
        let dev = |p: (f64, f64)| -> (f64, f64) { (m0 * p.0 + m2 * p.1 + m4, m1 * p.0 + m3 * p.1 + m5) };

        if pressure == 0.0 || pressure.is_nan() {
            out_cmds.reserve(3 * n + 1);
            let mut has = false;
            for &p in scratch_out.iter() {
                if p.0.is_finite() && p.1.is_finite() {
                    let (dx, dy) = dev(p);
                    out_cmds.push(if has { PATH_VERB_LINE } else { PATH_VERB_MOVE });
                    out_cmds.push(dx);
                    out_cmds.push(dy);
                    has = true;
                }
            }
            if close && has {
                out_cmds.push(PATH_VERB_CLOSE);
            }
            return WobSummary {
                final_lw: init_lw,
                is_pressure: false,
            };
        }

        let tl = js_max(1.0, js_min(total_len * 0.3, w * 9.0));
        let mut cur_lw = init_lw;
        let wid = |idx: usize| -> f64 {
            let si = scratch_s[idx];
            let e = if close { 1.0 } else { js_min(js_min(1.0, si / tl), (total_len - si) / tl) };
            js_max(
                0.5,
                w * (1.0 - pressure * 0.55 * (1.0 - (e * std::f64::consts::PI / 2.0).sin()))
                    * (1.0 + pressure * 0.22 * (si / 55.0 + ph[1]).sin() + pressure * 0.1 * (si / 17.0 + ph[2]).sin()),
            )
        };
        let mut prev_wid = wid(0);
        let mut prev_finite = scratch_out[0].0.is_finite() && scratch_out[0].1.is_finite();
        let mut prev_dev = if prev_finite { dev(scratch_out[0]) } else { (0.0, 0.0) };
        let count = n + usize::from(close);
        out_marks.reserve(count.saturating_sub(1));
        for i in 1..count {
            let idx = if i < n { i } else { 0 };
            let b = scratch_out[idx];
            let b_wid = wid(idx);
            let lw = (prev_wid + b_wid) / 2.0;
            if lw > 0.0 && lw.is_finite() {
                cur_lw = lw;
            }
            let b_finite = b.0.is_finite() && b.1.is_finite();
            let b_dev = if b_finite { dev(b) } else { (0.0, 0.0) };
            if prev_finite && b_finite {
                out_marks.push(DollyWobMark {
                    x0: prev_dev.0,
                    y0: prev_dev.1,
                    x1: b_dev.0,
                    y1: b_dev.1,
                    lw: cur_lw,
                });
            }
            prev_wid = b_wid;
            prev_finite = b_finite;
            prev_dev = b_dev;
        }
        WobSummary {
            final_lw: cur_lw,
            is_pressure: true,
        }
    }
}
