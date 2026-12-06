//! `materials.js formHatch` grid and strokes.

use crate::marks::js_math::{Mulberry32, js_hash_int, js_hash_u32, js_hypot, js_int32, js_max, js_min, js_noise1_fast, js_seed_term};
use crate::marks::{PATH_VERB_LINE, PATH_VERB_MOVE, PATH_VERB_QUAD};

#[inline(always)]
fn hatch_range(lo: f64, size: f64, spacing: f64) -> (f64, f64) {
    ((lo / spacing).floor(), ((lo + size) / spacing).ceil())
}

/// Grid cell stroke starts `(px, py)` for box `(x, y, w, h)` at `spacing`, row by row.
pub fn hatch_cells(x: f64, y: f64, w: f64, h: f64, spacing: f64, seed: f64, out: &mut Vec<f64>) {
    out.clear();
    let (iy0, iy1) = hatch_range(y, h, spacing);
    let (ix0, ix1) = hatch_range(x, w, spacing);
    let seed0 = js_seed_term(seed);
    let seed1 = js_seed_term(seed + 1.0);
    let mut iy = iy0;
    while iy <= iy1 {
        let iy_term = js_int32(iy).wrapping_mul(19_349_663);
        let mut ix = ix0;
        while ix <= ix1 {
            let id = js_int32(ix).wrapping_mul(73_856_093) ^ iy_term;
            out.push((ix + js_hash_int(id, seed0) * 0.6) * spacing);
            out.push((iy + js_hash_int(id, seed1) * 0.6) * spacing);
            ix += 1.0;
        }
        iy += 1.0;
    }
}

/// Hatch strokes as device-space path commands `[PathVerb, x, y, ...]` transformed through `m[0..6]`.
#[allow(clippy::too_many_arguments)]
pub fn hatch_path(
    x: f64,
    y: f64,
    w: f64,
    h: f64,
    spacing: f64,
    length: f64,
    seed: f64,
    direction: f64,
    tone: f64,
    tones: Option<&[f64]>,
    m: &[f64; 6],
    out: &mut Vec<f64>,
) {
    out.clear();
    let (iy0, iy1) = hatch_range(y, h, spacing);
    let (ix0, ix1) = hatch_range(x, w, spacing);
    if !(iy0 <= iy1 && ix0 <= ix1) {
        return;
    }
    let ca = direction.cos();
    let sa = direction.sin();
    let seed0 = js_seed_term(seed);
    let seed1 = js_seed_term(seed + 1.0);
    let seed2 = js_seed_term(seed + 2.0);
    let seed3 = js_seed_term(seed + 3.0);
    let m0 = m[0];
    let m1 = m[1];
    let m2 = m[2];
    let m3 = m[3];
    let m4 = m[4];
    let m5 = m[5];
    let mut has = false;

    let mut emit_stroke = |id: i32, cur_ix: f64, cur_iy: f64| {
        let px = (cur_ix + js_hash_int(id, seed0) * 0.6) * spacing;
        let py = (cur_iy + js_hash_int(id, seed1) * 0.6) * spacing;
        let len = length * (0.65 + js_hash_int(id, seed3) * 0.5);
        let step_x = ca * len / 4.0;
        let step_y = sa * len / 4.0;
        let mut xx = px;
        let mut yy = py;
        let x1 = xx + step_x;
        let y1 = yy + step_y;
        let x2 = x1 + step_x;
        let y2 = y1 + step_y;
        let x3 = x2 + step_x;
        let y3 = y2 + step_y;
        let x4 = x3 + step_x;
        let y4 = y3 + step_y;
        if xx.is_finite() && yy.is_finite() && x4.is_finite() && y4.is_finite() {
            out.extend_from_slice(&[
                PATH_VERB_MOVE,
                m0 * xx + m2 * yy + m4,
                m1 * xx + m3 * yy + m5,
                PATH_VERB_LINE,
                m0 * x1 + m2 * y1 + m4,
                m1 * x1 + m3 * y1 + m5,
                PATH_VERB_LINE,
                m0 * x2 + m2 * y2 + m4,
                m1 * x2 + m3 * y2 + m5,
                PATH_VERB_LINE,
                m0 * x3 + m2 * y3 + m4,
                m1 * x3 + m3 * y3 + m5,
                PATH_VERB_LINE,
                m0 * x4 + m2 * y4 + m4,
                m1 * x4 + m3 * y4 + m5,
            ]);
            has = true;
        } else {
            if xx.is_finite() && yy.is_finite() {
                out.push(PATH_VERB_MOVE);
                out.push(m0 * xx + m2 * yy + m4);
                out.push(m1 * xx + m3 * yy + m5);
                has = true;
            }
            for _ in 0..4 {
                xx += step_x;
                yy += step_y;
                if xx.is_finite() && yy.is_finite() {
                    out.push(if has { PATH_VERB_LINE } else { PATH_VERB_MOVE });
                    out.push(m0 * xx + m2 * yy + m4);
                    out.push(m1 * xx + m3 * yy + m5);
                    has = true;
                }
            }
        }
    };

    let fits_int32 = ix0 >= -2_000_000_000.0 && ix1 <= 2_000_000_000.0 && iy0 >= -2_000_000_000.0 && iy1 <= 2_000_000_000.0;
    if fits_int32 {
        let i_start_x = ix0 as i32;
        let i_end_x = ix1 as i32;
        let i_start_y = iy0 as i32;
        let i_end_y = iy1 as i32;
        let base_ix_hash = i_start_x.wrapping_mul(73_856_093);
        if let Some(tones) = tones {
            let mut cell = 0usize;
            let mut iy = i_start_y;
            while iy <= i_end_y {
                let iy_term = iy.wrapping_mul(19_349_663);
                let cur_iy = iy as f64;
                let mut ix_hash = base_ix_hash;
                let mut ix = i_start_x;
                loop {
                    let id = ix_hash ^ iy_term;
                    let limit_scaled = js_max(0.0, js_min(1.0, tones[cell])) * 4_294_967_296.0;
                    cell += 1;
                    if !((js_hash_u32(id, seed2) as f64) > limit_scaled) {
                        emit_stroke(id, ix as f64, cur_iy);
                    }
                    if ix == i_end_x {
                        break;
                    }
                    ix += 1;
                    ix_hash = ix_hash.wrapping_add(73_856_093);
                }
                if iy == i_end_y {
                    break;
                }
                iy += 1;
            }
        } else {
            let limit_scaled = js_max(0.0, js_min(1.0, tone)) * 4_294_967_296.0;
            if !limit_scaled.is_nan() && limit_scaled < 4_294_967_295.0 {
                let limit_int = limit_scaled as u32;
                let ix_offsets: [u32; 4] = [0, 73_856_093, 73_856_093_u32.wrapping_mul(2), 73_856_093_u32.wrapping_mul(3)];
                let step4 = 73_856_093_u32.wrapping_mul(4);
                let vec_end_x = i_end_x - 3;
                let mut iy = i_start_y;
                while iy <= i_end_y {
                    let iy_term = (iy.wrapping_mul(19_349_663)) as u32;
                    let cur_iy = iy as f64;
                    let mut ix_hash = base_ix_hash as u32;
                    let mut ix = i_start_x;
                    while ix <= vec_end_x {
                        let ids = [
                            ix_hash.wrapping_add(ix_offsets[0]) ^ iy_term,
                            ix_hash.wrapping_add(ix_offsets[1]) ^ iy_term,
                            ix_hash.wrapping_add(ix_offsets[2]) ^ iy_term,
                            ix_hash.wrapping_add(ix_offsets[3]) ^ iy_term,
                        ];
                        let mut a = [
                            ids[0].wrapping_mul(0x9E37_79B1).wrapping_add(seed2),
                            ids[1].wrapping_mul(0x9E37_79B1).wrapping_add(seed2),
                            ids[2].wrapping_mul(0x9E37_79B1).wrapping_add(seed2),
                            ids[3].wrapping_mul(0x9E37_79B1).wrapping_add(seed2),
                        ];
                        for v in &mut a {
                            *v ^= *v >> 15;
                            *v = v.wrapping_mul(0x2C1B_3C6D);
                            *v ^= *v >> 12;
                            *v = v.wrapping_mul(0x297A_2D39);
                            *v ^= *v >> 15;
                        }
                        if a[0] <= limit_int || a[1] <= limit_int || a[2] <= limit_int || a[3] <= limit_int {
                            if a[0] <= limit_int {
                                emit_stroke(ids[0] as i32, ix as f64, cur_iy);
                            }
                            if a[1] <= limit_int {
                                emit_stroke(ids[1] as i32, (ix + 1) as f64, cur_iy);
                            }
                            if a[2] <= limit_int {
                                emit_stroke(ids[2] as i32, (ix + 2) as f64, cur_iy);
                            }
                            if a[3] <= limit_int {
                                emit_stroke(ids[3] as i32, (ix + 3) as f64, cur_iy);
                            }
                        }
                        ix += 4;
                        ix_hash = ix_hash.wrapping_add(step4);
                    }
                    while ix <= i_end_x {
                        let id = (ix_hash ^ iy_term) as i32;
                        if js_hash_u32(id, seed2) <= limit_int {
                            emit_stroke(id, ix as f64, cur_iy);
                        }
                        if ix == i_end_x {
                            break;
                        }
                        ix += 1;
                        ix_hash = ix_hash.wrapping_add(73_856_093);
                    }
                    if iy == i_end_y {
                        break;
                    }
                    iy += 1;
                }
            } else {
                let mut iy = i_start_y;
                while iy <= i_end_y {
                    let iy_term = iy.wrapping_mul(19_349_663);
                    let cur_iy = iy as f64;
                    let mut ix_hash = base_ix_hash;
                    let mut ix = i_start_x;
                    loop {
                        let id = ix_hash ^ iy_term;
                        if !((js_hash_u32(id, seed2) as f64) > limit_scaled) {
                            emit_stroke(id, ix as f64, cur_iy);
                        }
                        if ix == i_end_x {
                            break;
                        }
                        ix += 1;
                        ix_hash = ix_hash.wrapping_add(73_856_093);
                    }
                    if iy == i_end_y {
                        break;
                    }
                    iy += 1;
                }
            }
        }
        return;
    }

    let mut cell = 0usize;
    let clamped_const_tone = if tones.is_none() { js_max(0.0, js_min(1.0, tone)) } else { 0.0 };
    let mut iy = iy0;
    while iy <= iy1 {
        let iy_term = js_int32(iy).wrapping_mul(19_349_663);
        let mut ix = ix0;
        while ix <= ix1 {
            let id = js_int32(ix).wrapping_mul(73_856_093) ^ iy_term;
            let limit = match tones {
                Some(t) => js_max(0.0, js_min(1.0, t[cell])),
                None => clamped_const_tone,
            };
            cell += 1;
            let cur_ix = ix;
            ix += 1.0;
            if js_hash_int(id, seed2) > limit {
                continue;
            }
            emit_stroke(id, cur_ix, iy);
        }
        iy += 1.0;
    }
}

/// Hand-drawn angled hatch strokes (`hand/marks.ts hatch()`) as path commands `[PathVerb, x, y, ...]`.
#[allow(clippy::too_many_arguments)]
pub fn hand_hatch_path(bx: f64, by: f64, bw: f64, bh: f64, angle: f64, gap: f64, len: f64, jitter: f64, seed: f64, flow: f64, curve: f64, out: &mut Vec<f64>) {
    out.clear();
    if !(gap > 0.0
        && len > 0.0
        && bx.is_finite()
        && by.is_finite()
        && bw.is_finite()
        && bh.is_finite()
        && angle.is_finite()
        && jitter.is_finite()
        && seed.is_finite()
        && flow.is_finite()
        && curve.is_finite())
    {
        return;
    }
    let mut r = Mulberry32::new(seed);
    let cx = bx + bw / 2.0;
    let cy = by + bh / 2.0;
    let r_diag = js_hypot(bw, bh) / 2.0;
    let ca = angle.cos();
    let sa = angle.sin();
    let seed_term_0 = js_seed_term(seed);
    let seed_term_1 = js_seed_term(seed + 1.0);
    let has_flow = flow != 0.0;
    let has_curve = curve != 0.0;

    let mut v = -r_diag;
    while v <= r_diag {
        let mut u = -r_diag;
        while u <= r_diag {
            let uu = u + (r.next() - 0.5) * jitter * 2.0;
            let l_len = len * (0.5 + r.next() * 1.0);
            let x0 = cx + ca * uu - sa * v + (r.next() - 0.5) * jitter * 0.6;
            let y0 = cy + sa * uu + ca * v + (r.next() - 0.5) * jitter * 0.6;
            let a = angle
                + if has_flow {
                    flow * (js_noise1_fast(x0 / 240.0 + 7.0, seed_term_0) + js_noise1_fast(y0 / 240.0 + 31.0, seed_term_1))
                } else {
                    0.0
                };
            let cb = a.cos();
            let sb = a.sin();
            let bend = curve * l_len * (r.next() - 0.5) * 2.0;
            out.push(PATH_VERB_MOVE);
            out.push(x0);
            out.push(y0);
            if has_curve {
                out.push(PATH_VERB_QUAD);
                out.push(x0 + (cb * l_len) / 2.0 - sb * bend);
                out.push(y0 + (sb * l_len) / 2.0 + cb * bend);
                out.push(x0 + cb * l_len);
                out.push(y0 + sb * l_len);
            } else {
                out.push(PATH_VERB_LINE);
                out.push(x0 + cb * l_len);
                out.push(y0 + sb * l_len);
            }
            u += len * 1.7;
        }
        v += gap;
    }
}
