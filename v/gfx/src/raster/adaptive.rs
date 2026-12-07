//! Adaptive HDR motion blur sampling schedule: `AdaptiveRegistration.cap`, ternary shutter
//! offsets, `SS_TAP`, nearest-`+0.125` post capture selection, and step state machine.

use std::fmt;

/// Errors returned when constructing an [`AdaptiveSession`].
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum AdaptiveError {
    /// Fixed subframe sampling requested fewer than 1 sample.
    InvalidFixedSampleCount { count: usize },
}

impl fmt::Display for AdaptiveError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidFixedSampleCount { count } => {
                write!(f, "adaptive blur: {count} samples; expected a whole number above 0")
            }
        }
    }
}

impl std::error::Error for AdaptiveError {}

#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct AdaptiveCap {
    pub start: f64,
    pub end: f64,
    pub samples: usize,
}

#[derive(Clone, Debug)]
pub struct AdaptiveRegistration {
    pub min: usize,
    pub max: usize,
    pub tol: f64,
    pub caps: Vec<AdaptiveCap>,
}

impl AdaptiveRegistration {
    /// Tightest cap overlapping the shutter around `t`, or `None` when no entry caps it.
    pub fn cap(&self, t: f64, dt: f64, shutter: f64) -> Option<usize> {
        let half = dt * shutter / 2.0;
        let mut m: Option<usize> = None;
        for c in &self.caps {
            if t + half >= c.start && t - half < c.end {
                m = Some(m.map_or(c.samples, |cur| cur.min(c.samples)));
            }
        }
        m
    }
}

#[inline]
fn lg3(x: f64) -> f64 {
    (x / 4.0).ln() / 3.0_f64.ln()
}

#[inline]
fn three_pow(exp: usize) -> usize {
    let mut v = 1usize;
    for _ in 0..exp {
        v = v.saturating_mul(3);
    }
    v
}

/// Shutter offsets (-0.5...0.5) in render order. `steps == 0` is the base 4 evenly spread; each
/// step appends the two new offsets splitting each previous interval in three.
pub fn ternary_offsets(steps: usize) -> Vec<f64> {
    let mut u: Vec<f64> = (0..4).map(|k| (k as f64 + 0.5) / 4.0 - 0.5).collect();
    let mut n = 4usize;
    for _ in 0..steps {
        let d = (3 * n) as f64;
        for m in 0..n {
            u.push(((3 * m) as f64 + 0.5) / d - 0.5);
            u.push(((3 * m) as f64 + 2.5) / d - 0.5);
        }
        n *= 3;
    }
    u
}

pub fn levels(min: usize, max: usize, cap: Option<usize>) -> (usize, usize) {
    let ceiling = max.min(cap.unwrap_or(max));
    let lo_raw = lg3(min as f64).round();
    let lo = if lo_raw > 0.0 { lo_raw as usize } else { 0 };
    let hi_raw = (lg3(ceiling as f64) + 1e-9).floor();
    let hi = if hi_raw > 0.0 { (hi_raw as usize).max(lo) } else { lo };
    (lo, hi)
}

pub fn span(min: usize, max: usize, cap: Option<usize>) -> (usize, usize) {
    let (lo, hi) = levels(min, max, cap);
    (4 * three_pow(lo), hi)
}

pub fn count<F>(min: usize, max: usize, tol: f64, cap: Option<usize>, mut measure: F) -> usize
where
    F: FnMut(usize) -> f64,
{
    let (lo, hi) = levels(min, max, cap);
    let mut n = 4 * three_pow(lo);
    if lo < hi {
        for _ in lo..hi {
            let err = measure(n) / 2.0;
            n *= 3;
            if err < tol {
                break;
            }
        }
    }
    n
}

#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct AdaptiveSubframe {
    pub tap: i32,
    pub capture: bool,
    pub step: bool,
    pub u: f64,
    pub dt: f64,
    pub pose_t: f64,
}

/// Stateful driver for one frame's adaptive subframe schedule (`fixed` or `auto` ternary steps).
pub struct AdaptiveSession {
    t: f64,
    dt: f64,
    shutter: f64,
    tol: f64,
    nearest: f64,
    offsets: Vec<f64>,
    lo: usize,
    hi: usize,
    level: usize,
    n: usize,
    is_fixed: bool,
    batch: Vec<AdaptiveSubframe>,
}

impl AdaptiveSession {
    pub fn new(reg: &AdaptiveRegistration, t: f64, dt: f64, shutter: f64, has_fixed: bool, fixed_count: usize) -> Result<Self, AdaptiveError> {
        if has_fixed {
            if fixed_count < 1 {
                return Err(AdaptiveError::InvalidFixedSampleCount { count: fixed_count });
            }
            let mut s = Self {
                t,
                dt,
                shutter,
                tol: reg.tol,
                nearest: f64::INFINITY,
                offsets: Vec::new(),
                lo: 0,
                hi: 0,
                level: 0,
                n: fixed_count,
                is_fixed: true,
                batch: Vec::with_capacity(fixed_count),
            };
            let spacing = dt / (fixed_count as f64);
            let cycle = fixed_count.is_multiple_of(4);
            for k in 0..fixed_count {
                let u = ((k as f64) + 0.5) / (fixed_count as f64) - 0.5;
                let sub = s.make_subframe(k, u, spacing, false, cycle);
                s.batch.push(sub);
            }
            return Ok(s);
        }

        let cap = reg.cap(t, dt, shutter);
        let (lo, hi) = levels(reg.min, reg.max, cap);
        let start = 4 * three_pow(lo);
        let offsets = ternary_offsets(hi);
        let mut s = Self {
            t,
            dt,
            shutter,
            tol: reg.tol,
            nearest: f64::INFINITY,
            offsets,
            lo,
            hi,
            level: lo,
            n: start,
            is_fixed: false,
            batch: Vec::with_capacity(start),
        };
        let spacing0 = dt / (start as f64);
        for k in 0..start {
            let u = s.offsets[k];
            let sub = s.make_subframe(k, u, spacing0, false, true);
            s.batch.push(sub);
        }
        Ok(s)
    }

    fn consider(&mut self, u: f64) -> bool {
        let d = (u - 0.125).abs();
        if d < self.nearest - 1e-9 || (d < self.nearest + 1e-9 && u > 0.125) {
            self.nearest = d;
            true
        } else {
            false
        }
    }

    fn make_subframe(&mut self, k: usize, u: f64, spacing: f64, step: bool, cycle: bool) -> AdaptiveSubframe {
        let tap = if cycle { ((k + (k >> 2)) % 4) as i32 } else { -1 };
        let capture = self.consider(u);
        let pose_t = (self.t + self.dt * self.shutter * u).max(0.0);
        AdaptiveSubframe {
            tap,
            capture,
            step,
            u,
            dt: spacing,
            pose_t,
        }
    }

    pub fn initial_batch(&self) -> &[AdaptiveSubframe] {
        &self.batch
    }

    pub fn needs_error_step(&self) -> bool {
        !self.is_fixed && self.level < self.hi
    }

    pub fn prepare_next_step(&mut self) -> Option<(usize, &[AdaptiveSubframe])> {
        if self.is_fixed || self.level >= self.hi {
            return None;
        }
        let have = self.n;
        let spacing = self.dt / ((3 * have) as f64);
        self.batch.clear();
        for k in have..(3 * have) {
            let u = self.offsets[k];
            let sub = self.make_subframe(k, u, spacing, true, true);
            self.batch.push(sub);
        }
        Some((have, &self.batch))
    }

    /// Consumes the raw error returned by `Accum.error` for the pending step and returns `true`
    /// if the loop should continue to another step (or `false` if converged / at ceiling).
    pub fn finish_step(&mut self, raw_err: f64) -> bool {
        self.n *= 3;
        self.level += 1;
        let err = raw_err / 2.0;
        err >= self.tol && self.level < self.hi
    }

    pub fn total_count(&self) -> usize {
        self.n
    }

    pub fn lo_level(&self) -> usize {
        self.lo
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ternary_offsets_and_counts_match_swift() {
        let base = ternary_offsets(0);
        assert_eq!(base.len(), 4);
        assert!((base[0] + 0.375).abs() < 1e-12);
        assert!((base[1] + 0.125).abs() < 1e-12);
        assert!((base[2] - 0.125).abs() < 1e-12);
        assert!((base[3] - 0.375).abs() < 1e-12);

        let one = ternary_offsets(1);
        assert_eq!(one.len(), 12);
        assert_eq!(one[..4], base[..]);
        assert_eq!(ternary_offsets(2).len(), 36);
        assert_eq!(ternary_offsets(4).len(), 324);

        assert_eq!(count(4, 324, 3.0, None, |_| 0.0), 12);
        assert_eq!(count(4, 324, 3.0, None, |n| if n == 4 { 6.0 } else { 4.0 }), 36);
        assert_eq!(count(4, 324, 3.0, Some(108), |_| 1000.0), 108);
        assert_eq!(count(4, 324, 3.0, None, |_| 1000.0), 324);
    }

    #[test]
    fn adaptive_session_drives_capture_and_steps() {
        let reg = AdaptiveRegistration {
            min: 4,
            max: 324,
            tol: 3.0,
            caps: vec![AdaptiveCap {
                start: 0.0,
                end: 2.0,
                samples: 108,
            }],
        };
        let mut sess = AdaptiveSession::new(&reg, 0.0, 1.0 / 60.0, 0.5, false, 0).unwrap();
        assert_eq!(sess.initial_batch().len(), 4);
        assert!(sess.initial_batch()[2].capture);
        assert!(!sess.initial_batch()[3].capture);
        assert!(sess.needs_error_step());

        let (have, batch) = sess.prepare_next_step().unwrap();
        assert_eq!(have, 4);
        assert_eq!(batch.len(), 8);
        assert!(!sess.finish_step(0.0));
        assert_eq!(sess.total_count(), 12);
    }
}
