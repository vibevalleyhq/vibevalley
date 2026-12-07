//! Post-stage grade specification parsing, 65,536-entry natural cubic spline `curveLUT`,
//! dark-interval bloom/vignette schedule, uniform packing, and `dolly post` frame/stream prep.

use std::fmt;

use serde::Deserialize;

/// Errors returned when parsing post-stage grading specs or validating stdin JPEG frames.
#[derive(Debug)]
pub enum PostError {
    /// Frame dimensions must be positive and even for 4:2:0 output.
    InvalidFrameSize { width: usize, height: usize },
    /// Grade specification JSON failed to deserialize.
    InvalidGradeJson(serde_json::Error),
    /// A length-prefixed JPEG payload exceeded bounds or was empty.
    InvalidJpegLength { frame_idx: usize, raw_len: u32, max_bytes: usize },
}

impl fmt::Display for PostError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidFrameSize { width, height } => {
                write!(f, "post frame size must be positive and even, got {width}x{height}")
            }
            Self::InvalidGradeJson(err) => write!(f, "invalid grade JSON: {err}"),
            Self::InvalidJpegLength { frame_idx, raw_len, max_bytes } => {
                write!(f, "frame {frame_idx}: invalid JPEG length {raw_len} bytes (limit {max_bytes})")
            }
        }
    }
}

impl std::error::Error for PostError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::InvalidGradeJson(err) => Some(err),
            Self::InvalidFrameSize { .. } | Self::InvalidJpegLength { .. } => None,
        }
    }
}

impl From<serde_json::Error> for PostError {
    fn from(err: serde_json::Error) -> Self {
        Self::InvalidGradeJson(err)
    }
}

/// Upper bound on a single length-prefixed stdin JPEG payload (`dolly post`).
pub const POST_MAX_JPEG_BYTES: usize = 128 * 1024 * 1024;

/// Maximum subframes averaged directly without a running sum buffer.
pub const POST_MAX_SUBFRAMES: usize = 16;

#[derive(Clone, Debug, Default, Deserialize)]
pub struct GradeSpec {
    pub dark: Option<Vec<Vec<f64>>>,
    pub bloom: Option<BloomSpec>,
    pub curve: Option<Vec<Vec<f64>>>,
    pub balance: Option<BalanceSpec>,
    pub vignette: Option<VignetteSpec>,
    pub grain: Option<f64>,
}

#[derive(Clone, Debug, Deserialize)]
pub struct BloomSpec {
    pub curve: Vec<Vec<f64>>,
    pub sigma: f64,
    pub opacity: f64,
}

#[derive(Clone, Debug, Default, Deserialize)]
pub struct BalanceSpec {
    pub rs: Option<f64>,
    pub gs: Option<f64>,
    pub bs: Option<f64>,
    pub rm: Option<f64>,
    pub gm: Option<f64>,
    pub bm: Option<f64>,
    pub rh: Option<f64>,
    pub gh: Option<f64>,
    pub bh: Option<f64>,
}

#[derive(Clone, Debug, Deserialize)]
pub struct VignetteSpec {
    pub angle: f64,
    pub dark: f64,
    pub ramp: f64,
}

/// GPU constant buffer matching `struct P` in `Sources/DollyGraphics/Post/Post.metal`.
#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct PostParams {
    pub w: u32,
    pub h: u32,
    pub frame: u32,
    pub n: u32,
    pub bloom: u32,
    pub dither: u32,
    pub sub: u32,
    pub pad: u32,
    pub nu: f32,
    pub bscale: f32,
    pub postscale: f32,
    pub opacity: f32,
    pub angle: f32,
    pub dmax: f32,
    pub grain: f32,
    pub pad2: f32,
    pub shadows: [f32; 4],
    pub mids: [f32; 4],
    pub highs: [f32; 4],
}

/// ffmpeg's `curves` natural cubic spline through `points`, sampled into a 65,536-entry 16-bit LUT.
/// Matches C `(int)` truncation and `av_clip_uintp2(..., 16)` without FMA contraction.
pub fn curve_lut(points: &[(f64, f64)]) -> Vec<f32> {
    const SCALE: f64 = 65535.0;
    let n = points.len();
    let mut y = vec![0.0f32; 65536];
    #[inline(always)]
    fn clip(v: f64) -> f32 {
        (v as i64).clamp(0, 65535) as f32
    }
    if n == 0 {
        for (i, slot) in y.iter_mut().enumerate() {
            *slot = i as f32;
        }
        return y;
    }
    if n == 1 {
        y.fill(clip(points[0].1 * SCALE));
        return y;
    }
    let mut h = vec![0.0f64; n - 1];
    let mut r = vec![0.0f64; n];
    let mut bd = vec![0.0f64; n];
    let mut md = vec![0.0f64; n];
    let mut ad = vec![0.0f64; n];
    for i in 0..(n - 1) {
        h[i] = points[i + 1].0 - points[i].0;
    }
    for i in 1..(n - 1) {
        r[i] = 6.0 * ((points[i + 1].1 - points[i].1) / h[i] - (points[i].1 - points[i - 1].1) / h[i - 1]);
    }
    md[0] = 1.0;
    md[n - 1] = 1.0;
    for i in 1..(n - 1) {
        bd[i] = h[i - 1];
        md[i] = 2.0 * (h[i - 1] + h[i]);
        ad[i] = h[i];
    }
    for i in 1..n {
        let den = md[i] - bd[i] * ad[i - 1];
        let k = if den != 0.0 { 1.0 / den } else { 1.0 };
        ad[i] *= k;
        r[i] = (r[i] - bd[i] * r[i - 1]) * k;
    }
    for i in (0..=(n - 2)).rev() {
        r[i] = r[i] - ad[i] * r[i + 1];
    }
    let first_end = ((points[0].0 * SCALE) as isize).clamp(0, 65536) as usize;
    let first_val = clip(points[0].1 * SCALE);
    y[..first_end].fill(first_val);

    for i in 0..(n - 1) {
        let yc = points[i].1;
        let yn = points[i + 1].1;
        let a = yc;
        let b = (yn - yc) / h[i] - h[i] * r[i] / 2.0 - h[i] * (r[i + 1] - r[i]) / 6.0;
        let c = r[i] / 2.0;
        let d = (r[i + 1] - r[i]) / (6.0 * h[i]);
        let xs = (points[i].0 * SCALE) as isize;
        let xe = (points[i + 1].0 * SCALE) as isize;
        let start = xs.clamp(0, 65535);
        let end = xe.clamp(0, 65535);
        for x in start..=end {
            let t = ((x - xs) as f64) / SCALE;
            y[x as usize] = clip((a + b * t + c * t * t + d * t * t * t) * SCALE);
        }
    }

    let last_start = ((points[n - 1].0 * SCALE) as isize).clamp(0, 65536) as usize;
    let last_val = clip(points[n - 1].1 * SCALE);
    y[last_start..65536].fill(last_val);
    y
}

fn points_from_vec(raw: &[Vec<f64>]) -> Vec<(f64, f64)> {
    raw.iter().filter_map(|p| if p.len() >= 2 { Some((p[0], p[1])) } else { None }).collect()
}

pub struct PostPlan {
    pub width: usize,
    pub height: usize,
    pub spec: GradeSpec,
    pub has_bloom: bool,
    pub has_lut: bool,
    pub has_balance: bool,
    pub has_vignette: bool,
    pub has_grain: bool,
    pub ht_stride: usize,
    pub nu: f32,
    pub bscale: f32,
    pub postscale: f32,
    pub lut1: Option<Vec<f32>>,
    pub lut2: Option<Vec<f32>>,
}

impl PostPlan {
    pub fn from_json(width: usize, height: usize, spec_json: &str) -> Result<Self, PostError> {
        if width == 0 || height == 0 || !width.is_multiple_of(2) || !height.is_multiple_of(2) {
            return Err(PostError::InvalidFrameSize { width, height });
        }
        let spec: GradeSpec = serde_json::from_str(spec_json)?;

        let has_bloom = spec.bloom.is_some();
        let has_lut = spec.curve.as_ref().is_some_and(|c| !c.is_empty());
        let has_balance = spec.balance.as_ref().is_some_and(|b| {
            [b.rs, b.gs, b.bs, b.rm, b.gm, b.bm, b.rh, b.gh, b.bh]
                .into_iter()
                .any(|v| v.unwrap_or(0.0) != 0.0)
        });
        let has_vignette = spec.vignette.is_some();
        let has_grain = spec.grain.unwrap_or(0.0) > 0.0;

        let ht_stride = (height + 31) & !31;

        let lut1 = spec.bloom.as_ref().map(|bloom| {
            let pts = if bloom.curve.is_empty() {
                vec![(0.0, 0.0), (1.0, 1.0)]
            } else {
                points_from_vec(&bloom.curve)
            };
            curve_lut(&pts)
        });
        let lut2 = spec.curve.as_ref().filter(|c| !c.is_empty()).map(|c| curve_lut(&points_from_vec(c)));

        let sigma = spec.bloom.as_ref().map_or(0.0, |b| b.sigma);
        let lambda = sigma * sigma / 2.0;
        let dnu = if lambda > 0.0 {
            (1.0 + 2.0 * lambda - (1.0 + 4.0 * lambda).sqrt()) / (2.0 * lambda)
        } else {
            0.0
        };
        let nu = dnu as f32;
        let bscale = if lambda > 0.0 { (1.0 / (1.0 - dnu)) as f32 } else { 1.0 };
        let ps = if lambda > 0.0 { (dnu / lambda) as f32 } else { 1.0 };
        let postscale = ps * ps;

        Ok(Self {
            width,
            height,
            spec,
            has_bloom,
            has_lut,
            has_balance,
            has_vignette,
            has_grain,
            ht_stride,
            nu,
            bscale,
            postscale,
            lut1,
            lut2,
        })
    }

    pub fn dark(&self, t: f64) -> (bool, f64) {
        let mut on = false;
        let mut ramp = 0.0;
        let r = self.spec.vignette.as_ref().map_or(0.35, |v| v.ramp);
        if let Some(dark) = &self.spec.dark {
            for d in dark {
                if d.len() == 2 {
                    if t >= d[0] && t <= d[1] {
                        on = true;
                    }
                    let a = ((t - d[0]) / r).max(0.0).min(1.0);
                    let b = ((d[1] - t) / r).max(0.0).min(1.0);
                    ramp += a * b;
                }
            }
        }
        (on, ramp)
    }

    pub fn params(&self, frame: i64, t: f64, n: u32, sub: u32, dither: bool) -> PostParams {
        let (dark_on, ramp) = self.dark(t);
        let b = self.spec.balance.as_ref();
        let v = self.spec.vignette.as_ref();
        let angle = v.map_or(0.0, |vig| (vig.angle + vig.dark * ramp).max(0.0).min(std::f64::consts::FRAC_PI_2));
        let w = self.width;
        let h = self.height;
        PostParams {
            w: w as u32,
            h: h as u32,
            frame: frame as u32,
            n,
            bloom: if self.spec.bloom.is_some() && dark_on { 1 } else { 0 },
            dither: if dither && v.is_some() { 1 } else { 0 },
            sub,
            pad: self.ht_stride as u32,
            nu: self.nu,
            bscale: self.bscale,
            postscale: self.postscale,
            opacity: self.spec.bloom.as_ref().map_or(0.0, |bl| bl.opacity) as f32,
            angle: angle as f32,
            dmax: (((w * w + h * h) as f64) / 4.0).sqrt() as f32,
            grain: self.spec.grain.unwrap_or(0.0) as f32,
            pad2: 0.0,
            shadows: [
                b.and_then(|x| x.rs).unwrap_or(0.0) as f32,
                b.and_then(|x| x.gs).unwrap_or(0.0) as f32,
                b.and_then(|x| x.bs).unwrap_or(0.0) as f32,
                0.0,
            ],
            mids: [
                b.and_then(|x| x.rm).unwrap_or(0.0) as f32,
                b.and_then(|x| x.gm).unwrap_or(0.0) as f32,
                b.and_then(|x| x.bm).unwrap_or(0.0) as f32,
                0.0,
            ],
            highs: [
                b.and_then(|x| x.rh).unwrap_or(0.0) as f32,
                b.and_then(|x| x.gh).unwrap_or(0.0) as f32,
                b.and_then(|x| x.bh).unwrap_or(0.0) as f32,
                0.0,
            ],
        }
    }
}

/// Validates a 4-byte little-endian JPEG payload length from `dolly post` stdin.
pub fn validate_jpeg_length(raw_len: u32, frame_idx: usize, max_bytes: usize) -> Result<usize, PostError> {
    if raw_len == 0 || (raw_len as u64) > (max_bytes as u64) {
        return Err(PostError::InvalidJpegLength { frame_idx, raw_len, max_bytes });
    }
    Ok(raw_len as usize)
}

/// Converts bi-planar NV12 (Y + interleaved UV) into contiguous planar YUV420p (`Y`, `U`, `V`).
#[allow(clippy::too_many_arguments)]
pub fn nv12_to_planar_420(
    y_src: &[u8],
    y_stride: usize,
    uv_src: &[u8],
    uv_stride: usize,
    w: usize,
    h: usize,
    y_dst: &mut [u8],
    u_dst: &mut [u8],
    v_dst: &mut [u8],
) {
    for r in 0..h {
        let src_row = &y_src[r * y_stride..r * y_stride + w];
        y_dst[r * w..(r + 1) * w].copy_from_slice(src_row);
    }
    let half_w = w / 2;
    let half_h = h / 2;
    for r in 0..half_h {
        let src_row = &uv_src[r * uv_stride..r * uv_stride + half_w * 2];
        let u_row = &mut u_dst[r * half_w..(r + 1) * half_w];
        let v_row = &mut v_dst[r * half_w..(r + 1) * half_w];
        for c in 0..half_w {
            u_row[c] = src_row[2 * c];
            v_row[c] = src_row[2 * c + 1];
        }
    }
}

/// Tracks motion-blur subframe batching state for `dolly post`.
#[derive(Clone, Debug)]
pub struct PostBatchTracker {
    pub mb: usize,
    pub fps: f64,
    pub t0: f64,
    pub frame: usize,
    pub sub: usize,
    pub slot: usize,
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct PostBatchStep {
    pub slot: usize,
    pub emit_grade: bool,
    pub frame: usize,
    pub t: f64,
}

impl PostBatchTracker {
    pub fn new(mb: usize, fps: f64, t0: f64) -> Self {
        Self {
            mb,
            fps,
            t0,
            frame: 0,
            sub: 0,
            slot: 0,
        }
    }

    pub fn next(&mut self) -> PostBatchStep {
        let current_slot = self.slot;
        self.slot ^= 1;
        self.sub += 1;
        if self.sub == self.mb {
            let frame_idx = self.frame;
            let t = self.t0 + (frame_idx as f64) / self.fps;
            self.frame += 1;
            self.sub = 0;
            PostBatchStep {
                slot: current_slot,
                emit_grade: true,
                frame: frame_idx,
                t,
            }
        } else {
            PostBatchStep {
                slot: current_slot,
                emit_grade: false,
                frame: self.frame,
                t: 0.0,
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn curve_lut_identity_and_single_point() {
        let id = curve_lut(&[]);
        assert_eq!(id.len(), 65536);
        assert_eq!(id[0], 0.0);
        assert_eq!(id[12345], 12345.0);
        assert_eq!(id[65535], 65535.0);

        let flat = curve_lut(&[(0.5, 0.5)]);
        assert_eq!(flat[0], 32767.0);
        assert_eq!(flat[65535], 32767.0);
    }

    #[test]
    fn curve_lut_spline_endpoints_and_clamp() {
        let lut = curve_lut(&[(0.0, 0.012), (0.5, 0.5), (1.0, 1.0)]);
        assert_eq!(lut[0], (0.012 * 65535.0) as i64 as f32);
        assert_eq!(lut[65535], 65535.0);
    }

    #[test]
    fn post_plan_dark_schedule_and_params() {
        let json = r#"{
            "dark": [[1.0, 3.0]],
            "bloom": {"curve": [[0, 0], [0.5, 0], [1, 1]], "sigma": 4, "opacity": 0.3},
            "curve": [[0, 0.012], [0.5, 0.5], [1, 1]],
            "balance": {"rs": 0.008, "bs": -0.012},
            "vignette": {"angle": 0.3, "dark": 0.2, "ramp": 0.5},
            "grain": 5
        }"#;
        let plan = PostPlan::from_json(96, 66, json).unwrap();
        assert!(plan.has_bloom);
        assert!(plan.has_lut);
        assert!(plan.has_balance);
        assert!(plan.has_vignette);
        assert!(plan.has_grain);
        assert_eq!(plan.ht_stride, 96);

        let (on_before, ramp_before) = plan.dark(0.5);
        assert!(!on_before);
        assert_eq!(ramp_before, 0.0);

        let (on_mid, ramp_mid) = plan.dark(2.0);
        assert!(on_mid);
        assert!((ramp_mid - 1.0).abs() < 1e-12);

        let p = plan.params(7, 2.0, 3, 0, true);
        assert_eq!(p.bloom, 1);
        assert_eq!(p.dither, 1);
        assert_eq!(p.pad, 96);
        assert!((p.angle - 0.5).abs() < 1e-6);
        assert_eq!(size_of::<PostParams>(), 112);
    }

    #[test]
    fn nv12_to_planar_420_deinterleaves_correctly() {
        let y_src = [1, 2, 3, 4, 99, 5, 6, 7, 8, 99];
        let uv_src = [10, 20, 30, 40, 99];
        let mut y = [0u8; 8];
        let mut u = [0u8; 2];
        let mut v = [0u8; 2];
        nv12_to_planar_420(&y_src, 5, &uv_src, 5, 4, 2, &mut y, &mut u, &mut v);
        assert_eq!(y, [1, 2, 3, 4, 5, 6, 7, 8]);
        assert_eq!(u, [10, 30]);
        assert_eq!(v, [20, 40]);
    }
}
