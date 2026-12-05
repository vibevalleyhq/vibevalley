//! Skia-style stroke outline expansion (caps, joins, dashes), matching `Stroker.swift`.

use std::sync::LazyLock;

use crate::raster::{FLAT_TOLERANCE, LINE_CAP_ROUND, LINE_CAP_SQUARE, LINE_JOIN_MITER, LINE_JOIN_ROUND, P2, Seg4};

/// Swift's `Float.pi` (`0x40490fda`, `3.1415925`), 1 ULP below `std::f32::consts::PI` (`0x40490fdb`).
const PI: f32 = f32::from_bits(0x4049_0fda);

#[repr(C)]
struct SincosF32 {
    sin: f32,
    cos: f32,
}

#[cfg(target_os = "macos")]
unsafe extern "C" {
    fn __sincosf_stret(x: f32) -> SincosF32;
}

#[inline(always)]
fn cos_sin_f32(angle: f32) -> (f32, f32) {
    #[cfg(target_os = "macos")]
    {
        // Match Swift/Apple libm's fused `___sincosf_stret` (can differ from separate cosf/sinf by 1 ULP).
        let r = unsafe { __sincosf_stret(angle) };
        (r.cos, r.sin)
    }
    #[cfg(not(target_os = "macos"))]
    {
        let (s, c) = angle.sin_cos();
        (c, s)
    }
}

pub static ARC_HALF_STEP: LazyLock<[P2; 257]> = LazyLock::new(|| {
    let mut table = [P2::new(1.0, 0.0); 257];
    for (k, slot) in table.iter_mut().enumerate().skip(1) {
        let (cs, sn) = cos_sin_f32(-PI / (k as f32));
        *slot = P2::new(cs, sn);
    }
    table
});

pub static ARC_FULL_STEP: LazyLock<[P2; 257]> = LazyLock::new(|| {
    let mut table = [P2::new(1.0, 0.0); 257];
    for (k, slot) in table.iter_mut().enumerate().skip(1) {
        let (cs, sn) = cos_sin_f32(-2.0 * PI / (k as f32));
        *slot = P2::new(cs, sn);
    }
    table
});

/// Reusable stroker matching Skia's outline winding and inner/outer join rules.
pub struct Stroker {
    hw: f32,
    cap: i32,
    join: i32,
    miter: f32,
    circle: i32,
    min_len2: f32,
    last_device_r: f32,
    ma: f32,
    mb: f32,
    mc: f32,
    md: f32,
    mx: f32,
    my: f32,
    mapped: bool,
    first: P2,
    last: P2,
    started: bool,
    p_buf: Vec<P2>,
    l_buf: Vec<P2>,
    r_buf: Vec<P2>,
    dp_buf: Vec<P2>,
    dir: Vec<P2>,
    len: Vec<f32>,
    pub out_segs: Vec<Seg4>,
    pub out_contours: Vec<i32>,
}

impl Default for Stroker {
    fn default() -> Self {
        Self {
            hw: 0.5,
            cap: 0,
            join: 0,
            miter: 10.0,
            circle: 8,
            min_len2: 1e-8,
            last_device_r: -1.0,
            ma: 1.0,
            mb: 0.0,
            mc: 0.0,
            md: 1.0,
            mx: 0.0,
            my: 0.0,
            mapped: false,
            first: P2::default(),
            last: P2::default(),
            started: false,
            p_buf: Vec::with_capacity(256),
            l_buf: Vec::with_capacity(256),
            r_buf: Vec::with_capacity(256),
            dp_buf: Vec::with_capacity(64),
            dir: Vec::with_capacity(256),
            len: Vec::with_capacity(256),
            out_segs: Vec::with_capacity(256),
            out_contours: Vec::with_capacity(16),
        }
    }
}

impl Stroker {
    #[allow(clippy::too_many_arguments)]
    pub fn configure(&mut self, hw: f32, cap: i32, join: i32, miter: f32, device_radius: f32, transform: Option<[f64; 6]>, min_len: f32) {
        self.hw = hw;
        self.cap = cap;
        self.join = join;
        self.miter = miter;
        self.min_len2 = min_len * min_len;
        let r = if device_radius.is_finite() { device_radius.max(0.5) } else { 0.5 };
        if r != self.last_device_r {
            let cos_angle = (-1.0_f32).max((1.0_f32 - 1e-6_f32).min(1.0_f32 - FLAT_TOLERANCE / r));
            let steps = (PI / cos_angle.acos()).ceil();
            self.circle = 8.max(256.min(steps as i32));
            self.last_device_r = r;
        }
        if let Some(m) = transform {
            self.mapped = true;
            self.ma = m[0] as f32;
            self.mb = m[1] as f32;
            self.mc = m[2] as f32;
            self.md = m[3] as f32;
            self.mx = m[4] as f32;
            self.my = m[5] as f32;
        } else {
            self.mapped = false;
        }
    }

    /// Clears output buffers and strokes one polyline.
    pub fn stroke(&mut self, pts: &[P2], closed: bool) {
        self.out_segs.clear();
        self.out_contours.clear();
        self.started = false;
        self.stroke_impl(pts, closed);
    }

    /// Clears output buffers and strokes a dashed polyline.
    pub fn dashed(&mut self, pts: &[P2], closed: bool, dashes: &[f32], offset: f32) {
        self.out_segs.clear();
        self.out_contours.clear();
        self.started = false;
        self.dashed_impl(pts, closed, dashes, offset);
    }

    #[inline(always)]
    fn dev(&self, p: P2) -> P2 {
        if self.mapped {
            P2::new(self.ma * p.x + self.mc * p.y + self.mx, self.mb * p.x + self.md * p.y + self.my)
        } else {
            p
        }
    }

    #[inline(always)]
    fn push_seg(&mut self, a: P2, b: P2) {
        if a.is_finite() && b.is_finite() {
            self.out_segs.push(Seg4::new(a.x, a.y, b.x, b.y));
        }
    }

    #[inline(always)]
    fn to(&mut self, p: P2) {
        let q = self.dev(p);
        if self.started {
            let last = self.last;
            self.push_seg(last, q);
        } else {
            self.out_contours.push(self.out_segs.len() as i32);
            self.first = q;
            self.started = true;
        }
        self.last = q;
    }

    #[inline(always)]
    fn close_contour(&mut self) {
        if self.started {
            let last = self.last;
            let first = self.first;
            self.push_seg(last, first);
            self.started = false;
        }
    }

    fn arc(&mut self, c: P2, v: P2, sweep: f32, from: bool, step_table: Option<&[P2; 257]>) {
        let steps = if sweep.is_finite() {
            (sweep.abs() / (2.0 * PI) * (self.circle as f32)).ceil()
        } else {
            1.0
        };
        let k = if steps < 256.0 { 1.max(steps as usize) } else { 256 };
        if from {
            self.to(c.add(v));
        }
        if k < 2 {
            return;
        }
        let (cs, sn) = if let Some(table) = step_table {
            let s = table[k];
            (s.x, s.y)
        } else {
            cos_sin_f32(sweep / (k as f32))
        };
        self.out_segs.reserve(k);
        let mut u = v;
        for _ in 1..k {
            u = P2::new(u.x * cs - u.y * sn, u.x * sn + u.y * cs);
            self.to(c.add(u));
        }
    }

    #[inline(always)]
    fn perp(&self, d: P2) -> P2 {
        P2::new(-d.y, d.x).scale(self.hw)
    }

    fn dot(&mut self, c: P2) {
        if self.cap == LINE_CAP_ROUND {
            self.arc(c, P2::new(self.hw, 0.0), -2.0 * PI, true, Some(&*ARC_FULL_STEP));
            self.close_contour();
        } else if self.cap == LINE_CAP_SQUARE {
            let hw = self.hw;
            self.to(c.add(P2::new(-hw, hw)));
            self.to(c.add(P2::new(hw, hw)));
            self.to(c.add(P2::new(hw, -hw)));
            self.to(c.add(P2::new(-hw, -hw)));
            self.close_contour();
        }
    }

    fn end_cap(&mut self, p: P2, d: P2, nrm: P2) {
        if self.cap == LINE_CAP_ROUND {
            self.arc(p, nrm, -PI, false, Some(&*ARC_HALF_STEP));
        } else if self.cap == LINE_CAP_SQUARE {
            let e = d.scale(self.hw);
            self.to(p.add(nrm).add(e));
            self.to(p.sub(nrm).add(e));
        }
    }

    #[inline(always)]
    #[allow(clippy::too_many_arguments)]
    fn push_inner(hw: f32, len_a: f32, len_b: f32, p: P2, cr: f32, dt: f32, i0: P2, i1: P2, inner: &mut Vec<P2>) {
        let min_len = if len_a <= len_b { len_a } else { len_b };
        if dt > -0.9999 && hw * cr.abs() / (1.0 + dt) <= 0.5 * min_len {
            inner.push(p.add(i0.add(i1).div(1.0 + dt)));
        } else {
            inner.push(p.add(i0));
            inner.push(p);
            inner.push(p.add(i1));
        }
    }

    #[inline(always)]
    fn push_outer(join: i32, circle: i32, miter: f32, p: P2, cr: f32, dt: f32, o0: P2, o1: P2, outer: &mut Vec<P2>) {
        match join {
            LINE_JOIN_ROUND => {
                let theta = cr.atan2(dt);
                let steps = (theta.abs() / (2.0 * PI) * (circle as f32)).ceil() as i32;
                let k = 1.max(steps);
                outer.push(p.add(o0));
                if k > 1 {
                    let (cs, sn) = cos_sin_f32(theta / (k as f32));
                    let mut u = o0;
                    for _ in 1..k {
                        u = P2::new(u.x * cs - u.y * sn, u.x * sn + u.y * cs);
                        outer.push(p.add(u));
                    }
                }
                outer.push(p.add(o1));
            }
            LINE_JOIN_MITER => {
                let c2 = (1.0 + dt) / 2.0;
                if c2 > 1e-8 && 1.0 / c2 <= miter * miter {
                    outer.push(p.add(o0.add(o1).div(1.0 + dt)));
                } else {
                    outer.push(p.add(o0));
                    outer.push(p.add(o1));
                }
            }
            _ => {
                outer.push(p.add(o0));
                outer.push(p.add(o1));
            }
        }
    }

    fn vertex(&mut self, p: P2, a: usize, b: usize) {
        let d0 = self.dir[a];
        let d1 = self.dir[b];
        let n0 = self.perp(d0);
        let n1 = self.perp(d1);
        let cr = d0.x * d1.y - d0.y * d1.x;
        let dt = d0.dot(d1);
        if cr.abs() < 1e-6 && dt > 0.0 {
            self.l_buf.push(p.add(n1));
            self.r_buf.push(p.sub(n1));
            return;
        }
        let positive_turn = cr > 0.0 || (cr == 0.0 && (dt >= 0.0 || cr.is_sign_positive()));
        let len_a = self.len[a];
        let len_b = self.len[b];
        if positive_turn {
            Self::push_inner(self.hw, len_a, len_b, p, cr, dt, n0, n1, &mut self.l_buf);
            Self::push_outer(self.join, self.circle, self.miter, p, cr, dt, n0.neg(), n1.neg(), &mut self.r_buf);
        } else {
            Self::push_inner(self.hw, len_a, len_b, p, cr, dt, n0.neg(), n1.neg(), &mut self.r_buf);
            Self::push_outer(self.join, self.circle, self.miter, p, cr, dt, n0, n1, &mut self.l_buf);
        }
    }

    fn stroke_impl(&mut self, pts: &[P2], closed: bool) {
        let n = pts.len();
        self.p_buf.clear();
        self.p_buf.reserve(n);
        for &q in pts {
            if self.p_buf.is_empty() || self.p_buf[self.p_buf.len() - 1].dist_sq(q) > self.min_len2 {
                self.p_buf.push(q);
            }
        }
        let mut m = self.p_buf.len();
        let mut is_closed = closed;
        if is_closed && m > 2 && self.p_buf[0].dist_sq(self.p_buf[m - 1]) <= self.min_len2 {
            self.p_buf.pop();
            m -= 1;
        }
        if m == 1 {
            if n < 2 {
                return;
            }
            let p0 = self.p_buf[0];
            self.dot(p0);
            return;
        }
        if m < 2 {
            return;
        }
        if m == 2 {
            is_closed = false;
        }
        let segs = if is_closed { m } else { m - 1 };
        self.dir.clear();
        self.len.clear();
        self.dir.reserve(segs);
        self.len.reserve(segs);
        for i in 0..segs {
            let next_idx = if i + 1 < m { i + 1 } else { 0 };
            let d = self.p_buf[next_idx].sub(self.p_buf[i]);
            let l = d.length();
            self.dir.push(d.div(l));
            self.len.push(l);
        }
        self.l_buf.clear();
        self.r_buf.clear();
        if is_closed {
            for i in 0..m {
                let p = self.p_buf[i];
                let prev = if i == 0 { segs - 1 } else { i - 1 };
                self.vertex(p, prev, i);
            }
            self.out_segs.reserve(self.l_buf.len() + self.r_buf.len() + 2);
            for i in 0..self.l_buf.len() {
                let q = self.l_buf[i];
                self.to(q);
            }
            self.close_contour();
            for i in (0..self.r_buf.len()).rev() {
                let q = self.r_buf[i];
                self.to(q);
            }
            self.close_contour();
        } else {
            let d0 = self.dir[0];
            let dl = self.dir[segs - 1];
            let n0 = self.perp(d0);
            let nl = self.perp(dl);
            let s = self.p_buf[0];
            let e = self.p_buf[m - 1];
            self.l_buf.push(s.add(n0));
            self.r_buf.push(s.sub(n0));
            for i in 1..(m - 1) {
                let p = self.p_buf[i];
                self.vertex(p, i - 1, i);
            }
            self.l_buf.push(e.add(nl));
            self.r_buf.push(e.sub(nl));
            self.out_segs.reserve(self.l_buf.len() + self.r_buf.len() + 16);
            for i in 0..self.l_buf.len() {
                let q = self.l_buf[i];
                self.to(q);
            }
            self.end_cap(e, dl, nl);
            for i in (0..self.r_buf.len()).rev() {
                let q = self.r_buf[i];
                self.to(q);
            }
            self.end_cap(s, d0.neg(), n0.neg());
            self.close_contour();
        }
    }

    fn dashed_impl(&mut self, pts: &[P2], closed: bool, dashes: &[f32], offset: f32) {
        let nd = dashes.len();
        let n = pts.len();
        let mut total: f32 = 0.0;
        for &d in dashes {
            if !d.is_finite() || d < 0.0 {
                self.stroke_impl(pts, closed);
                return;
            }
            total += d;
        }
        if !(total > 0.0 && total.is_finite()) || n < 2 {
            self.stroke_impl(pts, closed);
            return;
        }
        let mut idx = 0usize;
        let mut left = dashes[0];
        let mut on = true;
        let mut o = if offset.is_finite() { offset % total } else { 0.0 };
        if o < 0.0 {
            o += total;
        }
        while o > 0.0 {
            if o >= left {
                o -= left;
                idx = (idx + 1) % nd;
                left = dashes[idx];
                on = !on;
            } else {
                left -= o;
                o = 0.0;
            }
        }
        let mut dp = std::mem::take(&mut self.dp_buf);
        dp.clear();
        if on {
            dp.push(pts[0]);
        }
        let last = if closed { n } else { n - 1 };
        for i in 0..last {
            let mut a = pts[i];
            let b = pts[(i + 1) % n];
            let mut seg_len = a.dist(b);
            if !seg_len.is_finite() || seg_len <= 0.0 {
                continue;
            }
            // Guard against f32 precision underflow (`seg_len - step == seg_len`) or pathological dash counts.
            if total < seg_len * 1e-5 {
                dp.clear();
                self.dp_buf = dp;
                self.stroke_impl(pts, closed);
                return;
            }
            while seg_len > 0.0 {
                let step = if left <= seg_len { left } else { seg_len };
                let q = a.add(b.sub(a).scale(step / seg_len));
                if on {
                    if dp.is_empty() {
                        dp.push(a);
                    }
                    dp.push(q);
                }
                let next_len = seg_len - step;
                if next_len >= seg_len && left > 1e-6 {
                    break;
                }
                seg_len = next_len;
                left -= step;
                a = q;
                if left <= 1e-6 {
                    if on {
                        self.stroke_impl(&dp, false);
                        dp.clear();
                    }
                    idx = (idx + 1) % nd;
                    left = dashes[idx];
                    on = !on;
                }
            }
        }
        if on && dp.len() >= 2 {
            self.stroke_impl(&dp, false);
        }
        dp.clear();
        self.dp_buf = dp;
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::raster::{LINE_CAP_BUTT, LINE_JOIN_BEVEL};

    #[test]
    fn arc_tables_match_trig() {
        assert_eq!(ARC_HALF_STEP[0], P2::new(1.0, 0.0));
        assert_eq!(ARC_FULL_STEP[0], P2::new(1.0, 0.0));
        assert!((ARC_HALF_STEP[2].x - 0.0).abs() < 1e-6);
        assert!((ARC_HALF_STEP[2].y - (-1.0)).abs() < 1e-6);
        assert!((ARC_FULL_STEP[4].x - 0.0).abs() < 1e-6);
        assert!((ARC_FULL_STEP[4].y - (-1.0)).abs() < 1e-6);
    }

    #[test]
    fn open_butt_square_round_caps() {
        let pts = [P2::new(0.0, 0.0), P2::new(10.0, 0.0)];
        let mut s = Stroker::default();

        s.configure(2.0, LINE_CAP_BUTT, LINE_JOIN_MITER, 10.0, 2.0, None, 1.0 / 64.0);
        s.stroke(&pts, false);
        assert_eq!(s.out_contours, vec![0]);
        assert_eq!(s.out_segs.len(), 4);
        assert_eq!(s.out_segs[0], Seg4::new(0.0, 2.0, 10.0, 2.0));
        assert_eq!(s.out_segs[2], Seg4::new(10.0, -2.0, 0.0, -2.0));

        s.configure(2.0, LINE_CAP_SQUARE, LINE_JOIN_MITER, 10.0, 2.0, None, 1.0 / 64.0);
        s.stroke(&pts, false);
        assert_eq!(s.out_segs.len(), 8);
        assert_eq!(s.out_segs[1], Seg4::new(10.0, 2.0, 12.0, 2.0));

        s.configure(2.0, LINE_CAP_ROUND, LINE_JOIN_MITER, 10.0, 2.0, None, 1.0 / 64.0);
        s.stroke(&pts, false);
        assert_eq!(s.out_contours, vec![0]);
        assert!(s.out_segs.len() > 8);
    }

    #[test]
    fn zero_length_dot_and_single_point() {
        let mut s = Stroker::default();
        s.configure(2.0, LINE_CAP_ROUND, LINE_JOIN_MITER, 10.0, 2.0, None, 1.0 / 64.0);

        // Single point yields nothing
        s.stroke(&[P2::new(5.0, 5.0)], false);
        assert!(s.out_segs.is_empty());

        // Two coincident points with round cap produce a disc
        s.stroke(&[P2::new(5.0, 5.0), P2::new(5.0, 5.0)], false);
        assert_eq!(s.out_contours, vec![0]);
        assert!(s.out_segs.len() >= 8);

        // Square cap dot produces 4-segment square
        s.configure(2.0, LINE_CAP_SQUARE, LINE_JOIN_MITER, 10.0, 2.0, None, 1.0 / 64.0);
        s.stroke(&[P2::new(5.0, 5.0), P2::new(5.0, 5.0)], false);
        assert_eq!(s.out_segs.len(), 4);

        // Butt cap dot produces nothing
        s.configure(2.0, LINE_CAP_BUTT, LINE_JOIN_MITER, 10.0, 2.0, None, 1.0 / 64.0);
        s.stroke(&[P2::new(5.0, 5.0), P2::new(5.0, 5.0)], false);
        assert!(s.out_segs.is_empty());
    }

    #[test]
    fn closed_triangle_and_joins() {
        let tri = [P2::new(0.0, 0.0), P2::new(20.0, 0.0), P2::new(0.0, 20.0)];
        let mut s = Stroker::default();

        for join in [LINE_JOIN_MITER, LINE_JOIN_ROUND, LINE_JOIN_BEVEL] {
            s.configure(2.0, LINE_CAP_BUTT, join, 10.0, 2.0, None, 1.0 / 64.0);
            s.stroke(&tri, true);
            assert_eq!(s.out_contours.len(), 2);
            assert!(s.out_segs.len() >= 6);
        }

        // Sharp bend exceeding miter limit falls back to bevel
        let sharp = [P2::new(0.0, 0.0), P2::new(20.0, 0.0), P2::new(0.0, 1.0)];
        s.configure(2.0, LINE_CAP_BUTT, LINE_JOIN_MITER, 1.5, 2.0, None, 1.0 / 64.0);
        s.stroke(&sharp, false);
        let miter_fallback_len = s.out_segs.len();
        s.configure(2.0, LINE_CAP_BUTT, LINE_JOIN_BEVEL, 1.5, 2.0, None, 1.0 / 64.0);
        s.stroke(&sharp, false);
        assert_eq!(miter_fallback_len, s.out_segs.len());
    }

    #[test]
    fn dashed_polyline_and_offset() {
        let line = [P2::new(0.0, 0.0), P2::new(30.0, 0.0)];
        let mut s = Stroker::default();
        s.configure(1.0, LINE_CAP_BUTT, LINE_JOIN_MITER, 10.0, 1.0, None, 1.0 / 64.0);

        s.dashed(&line, false, &[10.0, 10.0], 0.0);
        // Two dashes: [0, 10] and [20, 30] -> 2 contours, 4 segs each = 8 segs
        assert_eq!(s.out_contours, vec![0, 4]);
        assert_eq!(s.out_segs.len(), 8);

        // Negative offset wraps cleanly
        s.dashed(&line, false, &[10.0, 10.0], -5.0);
        assert_eq!(s.out_contours.len(), 2);

        // Zero total dash length falls back to solid stroke
        s.dashed(&line, false, &[0.0, 0.0], 0.0);
        assert_eq!(s.out_contours, vec![0]);
        assert_eq!(s.out_segs.len(), 4);

        // Negative dashes, non-finite offsets, and sub-ULP dashes terminate safely without hanging
        s.dashed(&line, false, &[-1.0, 2.0], 0.5);
        assert_eq!(s.out_contours, vec![0]);
        s.dashed(&[P2::new(0.0, 0.0), P2::new(1e4, 0.0)], false, &[1e-6, 1e-6], 0.0);
        assert_eq!(s.out_contours, vec![0]);
        s.dashed(&line, false, &[5.0, 5.0], f32::INFINITY);
        assert!(!s.out_segs.is_empty());
    }

    #[test]
    fn mapped_transform_and_nan_safety() {
        let mut s = Stroker::default();
        s.configure(
            1.0,
            LINE_CAP_BUTT,
            LINE_JOIN_MITER,
            10.0,
            f32::NAN,
            Some([2.0, 0.0, 0.0, 2.0, 10.0, 20.0]),
            1.0 / 64.0,
        );
        s.stroke(&[P2::new(0.0, 0.0), P2::new(5.0, 0.0)], false);
        assert_eq!(s.out_segs[0], Seg4::new(10.0, 22.0, 20.0, 22.0));

        // Non-finite input coordinates never push non-finite segments
        s.configure(1.0, LINE_CAP_BUTT, LINE_JOIN_MITER, 10.0, 1.0, None, 1.0 / 64.0);
        s.stroke(&[P2::new(f32::NAN, 0.0), P2::new(10.0, 0.0)], false);
        for seg in &s.out_segs {
            assert!(seg.x0.is_finite() && seg.y0.is_finite() && seg.x1.is_finite() && seg.y1.is_finite());
        }
    }
}
