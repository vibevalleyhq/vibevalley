//! Variable-width polyline ribbon tessellation feeding segments directly into `Binner`,
//! matching `Ribbon.swift`.

use std::f64::consts::PI;

use crate::raster::binner::Binner;
use crate::raster::{P2, RIBBON_CAP_ROUND};

#[derive(Clone, Copy)]
struct Sample {
    x: f64,
    y: f64,
    r: f64,
}

#[inline(always)]
fn map_pt(x: f64, y: f64, m: &[f64; 6]) -> P2 {
    P2::new((m[0] * x + m[2] * y + m[4]) as f32, (m[1] * x + m[3] * y + m[5]) as f32)
}

#[inline(always)]
fn cap_steps(radius: f64, scale: f64) -> usize {
    let dev_r = radius * scale;
    let tol = 0.2_f64;
    if dev_r <= tol {
        return 4;
    }
    let half_angle = (-1.0_f64).max(1.0 - tol / dev_r).acos();
    if !(half_angle > 1e-4) {
        return 64;
    }
    let steps = (PI / (2.0 * half_angle)).ceil() as usize;
    steps.clamp(4, 64)
}

/// Tessellates `count` user-space `(x, y, width)` triples into a closed device-space contour in
/// `binner`. Returns `true` when at least one non-degenerate contour was emitted.
pub fn tessellate_ribbon(raw: &[f64], count: usize, cap: i32, m: &[f64; 6], binner: &mut Binner) -> bool {
    if count == 0 || raw.len() < count * 3 {
        return false;
    }
    let det = m[0] * m[3] - m[1] * m[2];
    if det == 0.0 || !det.is_finite() {
        return false;
    }
    let scale = det.abs().sqrt();

    let mut pts: Vec<Sample> = Vec::with_capacity(count);
    let mut max_r = 0.0_f64;
    for k in 0..count {
        let base = k * 3;
        let x = raw[base];
        let y = raw[base + 1];
        let r = 0.0_f64.max(raw[base + 2] * 0.5);
        if let Some(last) = pts.last_mut()
            && (x - last.x).hypot(y - last.y) < 1e-6
        {
            if r > last.r {
                last.r = r;
            }
        } else {
            pts.push(Sample { x, y, r });
        }
        if r > max_r {
            max_r = r;
        }
    }
    if !(max_r > 1e-5) {
        return false;
    }

    if pts.len() == 1 {
        if cap != RIBBON_CAP_ROUND || !(pts[0].r > 1e-5) {
            return false;
        }
        let c = pts[0];
        let steps = (cap_steps(c.r, scale) * 2).clamp(8, 128);
        binner.begin_contour();
        let first = map_pt(c.x + c.r, c.y, m);
        let mut prev = first;
        for k in 1..steps {
            let theta = (2.0 * PI * (k as f64)) / (steps as f64);
            let next = map_pt(c.x + c.r * theta.cos(), c.y + c.r * theta.sin(), m);
            binner.add_p2(prev, next);
            prev = next;
        }
        binner.add_p2(prev, first);
        return true;
    }

    let n_seg = pts.len() - 1;
    let mut tangents: Vec<(f64, f64)> = Vec::with_capacity(n_seg);
    let mut normals: Vec<(f64, f64)> = Vec::with_capacity(n_seg);
    for k in 0..n_seg {
        let vx = pts[k + 1].x - pts[k].x;
        let vy = pts[k + 1].y - pts[k].y;
        let len = vx.hypot(vy);
        let (dx, dy) = if len > 0.0 { (vx / len, vy / len) } else { (1.0, 0.0) };
        tangents.push((dx, dy));
        normals.push((-dy, dx));
    }

    let mut left: Vec<(f64, f64)> = Vec::with_capacity(pts.len() + 4);
    let mut right: Vec<(f64, f64)> = Vec::with_capacity(pts.len() + 4);

    left.push((pts[0].x + normals[0].0 * pts[0].r, pts[0].y + normals[0].1 * pts[0].r));
    right.push((pts[0].x - normals[0].0 * pts[0].r, pts[0].y - normals[0].1 * pts[0].r));

    let miter_limit = 2.0_f64;
    for k in 1..n_seg {
        let p = pts[k];
        let r = p.r;
        if r <= 1e-5 {
            left.push((p.x, p.y));
            right.push((p.x, p.y));
            continue;
        }
        let n_prev = normals[k - 1];
        let n_next = normals[k];
        let cross = n_prev.0 * n_next.1 - n_prev.1 * n_next.0;
        let bx = n_prev.0 + n_next.0;
        let by = n_prev.1 + n_next.1;
        let b_len = bx.hypot(by);
        if b_len > 1e-5 {
            let ux = bx / b_len;
            let uy = by / b_len;
            let cos_half = (ux * n_prev.0 + uy * n_prev.1).max(1e-4);
            let miter = 1.0 / cos_half;
            if cross < 0.0 {
                if miter <= miter_limit {
                    let mr = r * miter;
                    left.push((p.x + ux * mr, p.y + uy * mr));
                } else {
                    left.push((p.x + n_prev.0 * r, p.y + n_prev.1 * r));
                    left.push((p.x + n_next.0 * r, p.y + n_next.1 * r));
                }
                let ir = r * miter.min(1.5);
                right.push((p.x - ux * ir, p.y - uy * ir));
            } else if cross > 0.0 {
                let ir = r * miter.min(1.5);
                left.push((p.x + ux * ir, p.y + uy * ir));
                if miter <= miter_limit {
                    let mr = r * miter;
                    right.push((p.x - ux * mr, p.y - uy * mr));
                } else {
                    right.push((p.x - n_prev.0 * r, p.y - n_prev.1 * r));
                    right.push((p.x - n_next.0 * r, p.y - n_next.1 * r));
                }
            } else {
                left.push((p.x + n_next.0 * r, p.y + n_next.1 * r));
                right.push((p.x - n_next.0 * r, p.y - n_next.1 * r));
            }
        } else {
            left.push((p.x + n_prev.0 * r, p.y + n_prev.1 * r));
            left.push((p.x + n_next.0 * r, p.y + n_next.1 * r));
            right.push((p.x - n_prev.0 * r, p.y - n_prev.1 * r));
            right.push((p.x - n_next.0 * r, p.y - n_next.1 * r));
        }
    }

    let last = pts[pts.len() - 1];
    let n_last = normals[n_seg - 1];
    let d_last = tangents[n_seg - 1];
    left.push((last.x + n_last.0 * last.r, last.y + n_last.1 * last.r));
    right.push((last.x - n_last.0 * last.r, last.y - n_last.1 * last.r));

    binner.begin_contour();
    let first_dev = map_pt(left[0].0, left[0].1, m);
    let mut prev = first_dev;

    for &(px, py) in &left[1..] {
        let next = map_pt(px, py, m);
        binner.add_p2(prev, next);
        prev = next;
    }

    if cap == RIBBON_CAP_ROUND && last.r > 1e-5 {
        let steps = cap_steps(last.r, scale);
        for k in 1..steps {
            let theta = (PI * (k as f64)) / (steps as f64);
            let cs = theta.cos();
            let sn = theta.sin();
            let next = map_pt(
                last.x + (n_last.0 * cs + d_last.0 * sn) * last.r,
                last.y + (n_last.1 * cs + d_last.1 * sn) * last.r,
                m,
            );
            binner.add_p2(prev, next);
            prev = next;
        }
    }

    for &(px, py) in right.iter().rev() {
        let next = map_pt(px, py, m);
        binner.add_p2(prev, next);
        prev = next;
    }

    let first_sample = pts[0];
    if cap == RIBBON_CAP_ROUND && first_sample.r > 1e-5 {
        let n_first = normals[0];
        let d_first = tangents[0];
        let steps = cap_steps(first_sample.r, scale);
        for k in 1..steps {
            let theta = (PI * (k as f64)) / (steps as f64);
            let cs = theta.cos();
            let sn = theta.sin();
            let next = map_pt(
                first_sample.x + (-n_first.0 * cs - d_first.0 * sn) * first_sample.r,
                first_sample.y + (-n_first.1 * cs - d_first.1 * sn) * first_sample.r,
                m,
            );
            binner.add_p2(prev, next);
            prev = next;
        }
    }

    binner.add_p2(prev, first_dev);
    true
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::raster::RIBBON_CAP_BUTT;

    #[test]
    fn ribbon_skips_degenerate_and_emits_round_dot() {
        let mut b = Binner::new(16, 512);
        let id = [1.0, 0.0, 0.0, 1.0, 0.0, 0.0];

        assert!(!tessellate_ribbon(&[10.0, 10.0, 0.0, 50.0, 10.0, 0.0], 2, RIBBON_CAP_ROUND, &id, &mut b));
        assert!(!tessellate_ribbon(&[10.0, 10.0, 20.0], 1, RIBBON_CAP_BUTT, &id, &mut b));
        assert!(tessellate_ribbon(&[10.0, 10.0, 20.0], 1, RIBBON_CAP_ROUND, &id, &mut b));
        assert!(b.segs().len() >= 8);
    }
}
