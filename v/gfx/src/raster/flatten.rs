//! Path flattening to device-pixel polylines (0.2 px tolerance), matching `Flatten.swift`.

use std::sync::LazyLock;

use crate::raster::{FLAT_TOLERANCE, P2};

const FLAT_TABLE_MAX_K: usize = 32;

struct FlatBasisTables {
    quad: Vec<[f32; 4]>,
    cubic: Vec<[f32; 4]>,
}

impl FlatBasisTables {
    fn build() -> Self {
        let total = (FLAT_TABLE_MAX_K * (FLAT_TABLE_MAX_K - 1)) >> 1;
        let mut quad = Vec::with_capacity(total);
        let mut cubic = Vec::with_capacity(total);
        for k in 2..=FLAT_TABLE_MAX_K {
            let fk = k as f32;
            for j in 1..k {
                let u = (j as f32) / fk;
                let v = 1.0 - u;
                quad.push([v * v, 2.0 * u * v, u * u, 0.0]);
                cubic.push([v * v * v, 3.0 * v * v * u, 3.0 * v * u * u, u * u * u]);
            }
        }
        Self { quad, cubic }
    }
}

static FLAT_BASIS: LazyLock<FlatBasisTables> = LazyLock::new(FlatBasisTables::build);

/// Flattened subpaths stored back-to-back in device coordinates.
pub struct FlatPath {
    pub pts: Vec<P2>,
    pub starts: Vec<i32>,
    pub closed: Vec<u8>,
}

impl Default for FlatPath {
    fn default() -> Self {
        Self {
            pts: Vec::with_capacity(4096),
            starts: Vec::with_capacity(64),
            closed: Vec::with_capacity(64),
        }
    }
}

impl FlatPath {
    pub fn reset(&mut self) {
        self.pts.clear();
        self.starts.clear();
        self.closed.clear();
    }

    #[inline(always)]
    pub fn begin(&mut self, x: f32, y: f32) {
        self.starts.push(self.pts.len() as i32);
        self.closed.push(0);
        self.pts.push(P2::new(x, y));
    }

    #[inline(always)]
    pub fn line(&mut self, x: f32, y: f32) {
        self.pts.push(P2::new(x, y));
    }

    #[inline(always)]
    pub fn close(&mut self) {
        if let Some(last) = self.closed.last_mut() {
            *last = 1;
        }
    }

    #[inline(always)]
    pub fn count(&self) -> usize {
        self.starts.len()
    }
}

#[inline(always)]
fn table_offset(k: usize) -> usize {
    ((k - 1) * (k - 2)) >> 1
}

#[inline(always)]
fn emit_quad(out: &mut FlatPath, cx: f32, cy: f32, qx: f32, qy: f32, x: f32, y: f32) {
    let ddx = cx - 2.0 * qx + x;
    let ddy = cy - 2.0 * qy + y;
    let est = ((ddx * ddx + ddy * ddy).sqrt() / (4.0 * FLAT_TOLERANCE)).sqrt().ceil();
    let k = if est >= 1.0 && est < 128.0 {
        est as usize
    } else if est >= 128.0 {
        128
    } else {
        1
    };
    if k == 1 {
        out.line(x, y);
        return;
    }
    let p0 = P2::new(cx, cy);
    let p1 = P2::new(qx, qy);
    let p2 = P2::new(x, y);
    let base = out.pts.len();
    out.pts.resize(base + k, P2::default());
    let dst = &mut out.pts[base..base + k];
    if k <= FLAT_TABLE_MAX_K {
        let weights = &FLAT_BASIS.quad[table_offset(k)..];
        for m in 0..(k - 1) {
            let w = weights[m];
            dst[m] = P2::new(p0.x * w[0] + p1.x * w[1] + p2.x * w[2], p0.y * w[0] + p1.y * w[1] + p2.y * w[2]);
        }
    } else {
        let fk = k as f32;
        for j in 1..k {
            let u = (j as f32) / fk;
            let v = 1.0 - u;
            let w0 = v * v;
            let w1 = 2.0 * u * v;
            let w2 = u * u;
            dst[j - 1] = P2::new(p0.x * w0 + p1.x * w1 + p2.x * w2, p0.y * w0 + p1.y * w1 + p2.y * w2);
        }
    }
    dst[k - 1] = p2;
}

#[inline(always)]
#[allow(clippy::too_many_arguments)]
fn emit_cubic(out: &mut FlatPath, cx: f32, cy: f32, ax: f32, ay: f32, bx: f32, by: f32, x: f32, y: f32) {
    let d1x = cx - 2.0 * ax + bx;
    let d1y = cy - 2.0 * ay + by;
    let d2x = ax - 2.0 * bx + x;
    let d2y = ay - 2.0 * by + y;
    let m1 = (d1x * d1x + d1y * d1y).sqrt();
    let m2 = (d2x * d2x + d2y * d2y).sqrt();
    let m = if m1 >= m2 { m1 } else { m2 };
    let est = (0.75 * m / FLAT_TOLERANCE).sqrt().ceil();
    let k = if est >= 1.0 && est < 256.0 {
        est as usize
    } else if est >= 256.0 {
        256
    } else {
        1
    };
    if k == 1 {
        out.line(x, y);
        return;
    }
    let p0 = P2::new(cx, cy);
    let p1 = P2::new(ax, ay);
    let p2 = P2::new(bx, by);
    let p3 = P2::new(x, y);
    let base = out.pts.len();
    out.pts.resize(base + k, P2::default());
    let dst = &mut out.pts[base..base + k];
    if k <= FLAT_TABLE_MAX_K {
        let weights = &FLAT_BASIS.cubic[table_offset(k)..];
        for idx in 0..(k - 1) {
            let w = weights[idx];
            dst[idx] = P2::new(
                p0.x * w[0] + p1.x * w[1] + p2.x * w[2] + p3.x * w[3],
                p0.y * w[0] + p1.y * w[1] + p2.y * w[2] + p3.y * w[3],
            );
        }
    } else {
        let fk = k as f32;
        for j in 1..k {
            let u = (j as f32) / fk;
            let v = 1.0 - u;
            let a = v * v * v;
            let bb = 3.0 * v * v * u;
            let c = 3.0 * v * u * u;
            let d = u * u * u;
            dst[j - 1] = P2::new(p0.x * a + p1.x * bb + p2.x * c + p3.x * d, p0.y * a + p1.y * bb + p2.y * c + p3.y * d);
        }
    }
    dst[k - 1] = p3;
}

#[inline(always)]
fn map_point<const MAPPED: bool>(bx: f64, by: f64, t: [f64; 6]) -> (f32, f32) {
    if MAPPED {
        ((t[0] * bx + t[2] * by + t[4]) as f32, (t[1] * bx + t[3] * by + t[5]) as f32)
    } else {
        (bx as f32, by as f32)
    }
}

fn flatten_impl<const MAPPED: bool>(cmds: &[f64], t: [f64; 6], out: &mut FlatPath) {
    let n = cmds.len();
    let mut i = 0usize;
    let mut cx: f32 = 0.0;
    let mut cy: f32 = 0.0;
    let mut sx: f32 = 0.0;
    let mut sy: f32 = 0.0;
    let mut open = false;
    let mut reopen = false;
    // Touch LazyLock once outside the loop just like Swift's `let quadTab = flatBasis.quad`.
    let _ = &*FLAT_BASIS;

    while i < n {
        let raw_verb = cmds[i];
        if !(raw_verb >= 0.0 && raw_verb <= 5.0) {
            break;
        }
        let verb = raw_verb as i32;
        match verb {
            1 => {
                if i + 3 > n {
                    return;
                }
                let bx0 = cmds[i + 1];
                let by0 = cmds[i + 2];
                i += 3;
                let (x, y) = map_point::<MAPPED>(bx0, by0, t);
                if !(x.is_finite() && y.is_finite()) {
                    continue;
                }
                out.begin(x, y);
                cx = x;
                cy = y;
                sx = x;
                sy = y;
                open = true;
                reopen = false;
            }
            2 => {
                if i + 3 > n {
                    return;
                }
                let bx0 = cmds[i + 1];
                let by0 = cmds[i + 2];
                i += 3;
                let (x, y) = map_point::<MAPPED>(bx0, by0, t);
                if !(x.is_finite() && y.is_finite()) {
                    continue;
                }
                if reopen || !open {
                    out.begin(sx, sy);
                    reopen = false;
                    open = true;
                }
                out.line(x, y);
                cx = x;
                cy = y;
            }
            3 => {
                if i + 5 > n {
                    return;
                }
                let bqx = cmds[i + 1];
                let bqy = cmds[i + 2];
                let bx0 = cmds[i + 3];
                let by0 = cmds[i + 4];
                i += 5;
                let (qx, qy) = map_point::<MAPPED>(bqx, bqy, t);
                let (x, y) = map_point::<MAPPED>(bx0, by0, t);
                if !(qx.is_finite() && qy.is_finite() && x.is_finite() && y.is_finite()) {
                    continue;
                }
                if reopen || !open {
                    out.begin(sx, sy);
                    reopen = false;
                    open = true;
                }
                emit_quad(out, cx, cy, qx, qy, x, y);
                cx = x;
                cy = y;
            }
            4 => {
                if i + 7 > n {
                    return;
                }
                let bax = cmds[i + 1];
                let bay = cmds[i + 2];
                let bbx = cmds[i + 3];
                let bby = cmds[i + 4];
                let bx0 = cmds[i + 5];
                let by0 = cmds[i + 6];
                i += 7;
                let (ax, ay) = map_point::<MAPPED>(bax, bay, t);
                let (bx, by) = map_point::<MAPPED>(bbx, bby, t);
                let (x, y) = map_point::<MAPPED>(bx0, by0, t);
                if !(ax.is_finite() && ay.is_finite() && bx.is_finite() && by.is_finite() && x.is_finite() && y.is_finite()) {
                    continue;
                }
                if reopen || !open {
                    out.begin(sx, sy);
                    reopen = false;
                    open = true;
                }
                emit_cubic(out, cx, cy, ax, ay, bx, by, x, y);
                cx = x;
                cy = y;
            }
            5 => {
                if open {
                    out.close();
                    cx = sx;
                    cy = sy;
                    reopen = true;
                }
                i += 1;
            }
            _ => break,
        }
    }
}

/// Flattens path commands into `out`, optionally mapping through affine `[a, b, c, d, tx, ty]`.
pub fn flatten(cmds: &[f64], transform: Option<[f64; 6]>, out: &mut FlatPath) {
    if let Some(t) = transform {
        if !(t[0].is_finite() && t[1].is_finite() && t[2].is_finite() && t[3].is_finite() && t[4].is_finite() && t[5].is_finite()) {
            return;
        }
        flatten_impl::<true>(cmds, t, out);
    } else {
        flatten_impl::<false>(cmds, [1.0, 0.0, 0.0, 1.0, 0.0, 0.0], out);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::raster::{PATH_VERB_CLOSE, PATH_VERB_CUBIC, PATH_VERB_LINE, PATH_VERB_MOVE, PATH_VERB_QUAD};

    #[test]
    fn flatten_polygon_and_reopen_after_close() {
        let mut flat = FlatPath::default();
        let cmds = [
            PATH_VERB_MOVE,
            10.0,
            20.0,
            PATH_VERB_LINE,
            30.0,
            20.0,
            PATH_VERB_LINE,
            30.0,
            40.0,
            PATH_VERB_CLOSE,
            PATH_VERB_LINE,
            50.0,
            60.0,
        ];
        flatten(&cmds, None, &mut flat);
        assert_eq!(flat.count(), 2);
        assert_eq!(flat.starts, vec![0, 3]);
        assert_eq!(flat.closed, vec![1, 0]);
        assert_eq!(
            flat.pts,
            vec![
                P2::new(10.0, 20.0),
                P2::new(30.0, 20.0),
                P2::new(30.0, 40.0),
                P2::new(10.0, 20.0),
                P2::new(50.0, 60.0),
            ]
        );
    }

    #[test]
    fn flatten_quad_and_cubic_subdivide_and_clamp() {
        let mut flat = FlatPath::default();
        let cmds = [
            PATH_VERB_MOVE,
            0.0,
            0.0,
            PATH_VERB_QUAD,
            50.0,
            100.0,
            100.0,
            0.0,
            PATH_VERB_CUBIC,
            120.0,
            -80.0,
            180.0,
            80.0,
            200.0,
            0.0,
        ];
        flatten(&cmds, None, &mut flat);
        assert_eq!(flat.count(), 1);
        assert_eq!(flat.pts[0], P2::new(0.0, 0.0));
        assert_eq!(*flat.pts.last().unwrap(), P2::new(200.0, 0.0));
        assert!(flat.pts.len() > 10);

        // Huge curve clamps cleanly without panic or huge allocation
        flat.reset();
        let huge = [
            PATH_VERB_MOVE,
            0.0,
            0.0,
            PATH_VERB_QUAD,
            1e30,
            1e30,
            10.0,
            10.0,
            PATH_VERB_CUBIC,
            1e30,
            -1e30,
            -1e30,
            1e30,
            10.0,
            10.0,
        ];
        flatten(&huge, None, &mut flat);
        assert_eq!(flat.pts.len(), 1 + 128 + 256);
    }

    #[test]
    fn flatten_mapped_applies_affine_and_rejects_nan() {
        let mut flat = FlatPath::default();
        let cmds = [PATH_VERB_MOVE, 2.0, 3.0, PATH_VERB_LINE, 4.0, 5.0];
        flatten(&cmds, Some([2.0, 0.0, 0.0, -3.0, 10.0, 20.0]), &mut flat);
        assert_eq!(flat.pts, vec![P2::new(14.0, 11.0), P2::new(18.0, 5.0)]);

        flat.reset();
        flatten(&cmds, Some([f64::NAN, 0.0, 0.0, 1.0, 0.0, 0.0]), &mut flat);
        assert_eq!(flat.count(), 0);
    }

    #[test]
    fn flatten_boundary_safety_handles_malformed_inputs() {
        let cases: &[&[f64]] = &[
            &[PATH_VERB_MOVE, f64::NAN, 0.0, PATH_VERB_LINE, 10.0, f64::INFINITY, PATH_VERB_CLOSE],
            &[PATH_VERB_MOVE, 0.0, 0.0, PATH_VERB_QUAD, f64::NAN, 0.0, 10.0, 10.0],
            &[PATH_VERB_MOVE, 0.0, 0.0, PATH_VERB_CUBIC, 0.0, 0.0, f64::INFINITY, 0.0, 10.0, 10.0],
            &[PATH_VERB_MOVE, 1.0],
            &[PATH_VERB_MOVE, 0.0, 0.0, PATH_VERB_LINE, 5.0],
            &[PATH_VERB_MOVE, 0.0, 0.0, PATH_VERB_QUAD, 1.0, 2.0],
            &[PATH_VERB_MOVE, 0.0, 0.0, PATH_VERB_CUBIC, 1.0, 2.0, 3.0],
            &[f64::NAN, 0.0, 0.0],
            &[0.0, 0.0, 0.0],
            &[-1.0, 0.0, 0.0],
            &[6.0, 0.0, 0.0],
        ];
        let mut flat = FlatPath::default();
        for cmds in cases {
            flat.reset();
            flatten(cmds, None, &mut flat);
        }
    }
}
