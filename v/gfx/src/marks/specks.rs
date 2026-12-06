//! Seeded specks (`drawSpecks`, paper grain, and pigment wash granulation).

use std::sync::OnceLock;

use crate::marks::js_math::Mulberry32;
use crate::marks::{PATH_VERB_CUBIC, PATH_VERB_MOVE};

/// Number of `f64` values per granule path (`move` + 4 `cubic` quarters = 3 + 4*7).
pub const GRANULE_PATH_STRIDE: usize = 31;

#[derive(Clone, Copy)]
struct GranuleQuarter {
    c2: f64,
    s2: f64,
    u1: f64,
    v1: f64,
    u2: f64,
    v2: f64,
}

fn granule_quarter_cos_sin() -> &'static [GranuleQuarter; 4] {
    static TABLE: OnceLock<[GranuleQuarter; 4]> = OnceLock::new();
    TABLE.get_or_init(|| {
        let tau = 2.0 * std::f64::consts::PI;
        let d = tau / 4.0;
        let k = (4.0 / 3.0) * (d / 4.0).tan();
        let mut t = 0.0;
        let mut out = [GranuleQuarter {
            c2: 0.0,
            s2: 0.0,
            u1: 0.0,
            v1: 0.0,
            u2: 0.0,
            v2: 0.0,
        }; 4];
        for slot in &mut out {
            let t2 = t + d;
            let c1 = t.cos();
            let s1 = t.sin();
            let c2 = t2.cos();
            let s2 = t2.sin();
            *slot = GranuleQuarter {
                c2,
                s2,
                u1: c1 - k * s1,
                v1: s1 + k * c1,
                u2: c2 + k * s2,
                v2: s2 - k * c2,
            };
            t = t2;
        }
        out
    })
}

/// One grain speck rectangle `(rx, ry, rw, rh)`.
#[inline(always)]
pub fn grain_speck(r: &mut Mulberry32, x: f64, y: f64, w: f64, h: f64, size: f64) -> (f64, f64, f64, f64) {
    let rx = x + r.next() * w;
    let ry = y + r.next() * h;
    let rw = size * (0.4 + r.next());
    let rh = size * (0.4 + r.next());
    (rx, ry, rw, rh)
}

/// One wash granule path (31 `f64` values: `move` + 4 `cubic` quarters).
#[inline(always)]
pub fn granule(r: &mut Mulberry32, x: f64, y: f64, w: f64, h: f64, o: &mut [f64; GRANULE_PATH_STRIDE]) {
    let tau = 2.0 * std::f64::consts::PI;
    let cx = x + r.next() * w;
    let cy = y + r.next() * h;
    let radius = 0.5 + r.next() * 2.5;
    let rx = radius * 1.3;
    let ry = radius;
    let rot = r.next() * tau;
    let cr = rot.cos();
    let sr = rot.sin();
    o[0] = PATH_VERB_MOVE;
    o[1] = cx + rx * 1.0 * cr - ry * 0.0 * sr;
    o[2] = cy + rx * 1.0 * sr + ry * 0.0 * cr;
    let px = |u: f64, v: f64| -> f64 { cx + rx * u * cr - ry * v * sr };
    let py = |u: f64, v: f64| -> f64 { cy + rx * u * sr + ry * v * cr };
    let mut n = 3;
    for q in granule_quarter_cos_sin() {
        o[n] = PATH_VERB_CUBIC;
        o[n + 1] = px(q.u1, q.v1);
        o[n + 2] = py(q.u1, q.v1);
        o[n + 3] = px(q.u2, q.v2);
        o[n + 4] = py(q.u2, q.v2);
        o[n + 5] = px(q.c2, q.s2);
        o[n + 6] = py(q.c2, q.s2);
        n += 7;
    }
}

/// Generates `count` grain specks into `out` (4 `f64` values per speck).
pub fn generate_grain_specks(seed: f64, count: usize, x: f64, y: f64, w: f64, h: f64, size: f64, out: &mut Vec<f64>) {
    out.clear();
    out.reserve(count * 4);
    let mut r = Mulberry32::new(seed);
    for _ in 0..count {
        let (rx, ry, rw, rh) = grain_speck(&mut r, x, y, w, h, size);
        out.push(rx);
        out.push(ry);
        out.push(rw);
        out.push(rh);
    }
}

/// Generates `count` wash granules into `out` (31 `f64` path values per granule).
pub fn generate_granules(seed: f64, count: usize, x: f64, y: f64, w: f64, h: f64, out: &mut Vec<f64>) {
    out.clear();
    out.resize(count * GRANULE_PATH_STRIDE, 0.0);
    let mut r = Mulberry32::new(seed);
    for chunk in out.chunks_exact_mut(GRANULE_PATH_STRIDE) {
        let arr: &mut [f64; GRANULE_PATH_STRIDE] = chunk.try_into().unwrap();
        granule(&mut r, x, y, w, h, arr);
    }
}
