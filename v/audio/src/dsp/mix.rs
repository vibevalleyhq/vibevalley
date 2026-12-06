// mix.rs: EBU R128 / ITU-R BS.1770-4 Loudness, 4x polyphase Oversampler, lookahead Limiter,
// Waveform peaks, and ProjectSound stem/speech/ducking DSP.

use std::f64::consts::PI;
use std::sync::OnceLock;

pub const SAMPLE_RATE: f64 = 48_000.0;
pub const OVERSAMPLER_TAPS: usize = 12;

struct OversamplerTables {
    filters: [[f32; OVERSAMPLER_TAPS]; 4],
    max_filter_l1: f32,
}

fn oversampler_tables() -> &'static OversamplerTables {
    static TABLES: OnceLock<OversamplerTables> = OnceLock::new();
    TABLES.get_or_init(|| {
        let n = 4 * OVERSAMPLER_TAPS;
        let centre = ((n - 1) as f64) / 2.0;
        let mut filters = [[0.0f32; OVERSAMPLER_TAPS]; 4];
        let mut max_l1 = 0.0f32;
        for (p, filter) in filters.iter_mut().enumerate() {
            let mut h = [0.0f64; OVERSAMPLER_TAPS];
            let mut sum = 0.0f64;
            for (j, slot) in h.iter_mut().enumerate() {
                let k = (4 * j + p) as f64;
                let t = (k - centre) / 4.0;
                let sinc = if t == 0.0 { 1.0 } else { (PI * t).sin() / (PI * t) };
                let window = 0.5 - 0.5 * (2.0 * PI * (k + 0.5) / (n as f64)).cos();
                let v = sinc * window;
                *slot = v;
                sum += v;
            }
            let mut l1 = 0.0f32;
            for j in 0..OVERSAMPLER_TAPS {
                // Reversed to match convolution kernel order
                let v = (h[OVERSAMPLER_TAPS - 1 - j] / sum) as f32;
                filter[j] = v;
                l1 += v.abs();
            }
            max_l1 = max_l1.max(l1);
        }
        OversamplerTables {
            filters,
            max_filter_l1: max_l1,
        }
    })
}

pub struct Oversampler;

#[cfg(any(not(target_arch = "aarch64"), test))]
fn fir12_envelope_scalar(src: &[f32], filters: &[[f32; OVERSAMPLER_TAPS]; 4], e_out: &mut [f32]) {
    let len = e_out.len();
    for f in filters {
        for i in 0..len {
            let s = &src[i..i + OVERSAMPLER_TAPS];
            let mut acc = 0.0f32;
            for k in 0..OVERSAMPLER_TAPS {
                acc += s[k] * f[k];
            }
            e_out[i] = e_out[i].max(acc.abs());
        }
    }
}

#[cfg(target_arch = "aarch64")]
fn fir12_envelope_neon(src: &[f32], filters: &[[f32; OVERSAMPLER_TAPS]; 4], e_out: &mut [f32]) {
    use core::arch::aarch64::*;
    let len = e_out.len();
    if len == 0 {
        return;
    }
    assert!(src.len() >= len + OVERSAMPLER_TAPS - 1);
    let sp = src.as_ptr();
    let ep = e_out.as_mut_ptr();
    let mut i = 0usize;
    unsafe {
        let f0_a = vld1q_f32(filters[0].as_ptr());
        let f0_b = vld1q_f32(filters[0].as_ptr().add(4));
        let f0_c = vld1q_f32(filters[0].as_ptr().add(8));
        let f1_a = vld1q_f32(filters[1].as_ptr());
        let f1_b = vld1q_f32(filters[1].as_ptr().add(4));
        let f1_c = vld1q_f32(filters[1].as_ptr().add(8));
        let f2_a = vld1q_f32(filters[2].as_ptr());
        let f2_b = vld1q_f32(filters[2].as_ptr().add(4));
        let f2_c = vld1q_f32(filters[2].as_ptr().add(8));
        let f3_a = vld1q_f32(filters[3].as_ptr());
        let f3_b = vld1q_f32(filters[3].as_ptr().add(4));
        let f3_c = vld1q_f32(filters[3].as_ptr().add(8));

        while i + 4 <= len {
            let s0 = vld1q_f32(sp.add(i));
            let s4 = vld1q_f32(sp.add(i + 4));
            let s8 = vld1q_f32(sp.add(i + 8));
            let s1 = vextq_f32::<1>(s0, s4);
            let s2 = vextq_f32::<2>(s0, s4);
            let s3 = vextq_f32::<3>(s0, s4);
            let s5 = vextq_f32::<1>(s4, s8);
            let s6 = vextq_f32::<2>(s4, s8);
            let s7 = vextq_f32::<3>(s4, s8);
            let s9 = vld1q_f32(sp.add(i + 9));
            let s10 = vld1q_f32(sp.add(i + 10));
            let s11 = vld1q_f32(sp.add(i + 11));

            macro_rules! eval_filter {
                ($fa:expr, $fb:expr, $fc:expr) => {{
                    let mut a = vmulq_laneq_f32::<0>(s0, $fa);
                    a = vfmaq_laneq_f32::<1>(a, s1, $fa);
                    a = vfmaq_laneq_f32::<2>(a, s2, $fa);
                    a = vfmaq_laneq_f32::<3>(a, s3, $fa);
                    a = vfmaq_laneq_f32::<0>(a, s4, $fb);
                    a = vfmaq_laneq_f32::<1>(a, s5, $fb);
                    a = vfmaq_laneq_f32::<2>(a, s6, $fb);
                    a = vfmaq_laneq_f32::<3>(a, s7, $fb);
                    a = vfmaq_laneq_f32::<0>(a, s8, $fc);
                    a = vfmaq_laneq_f32::<1>(a, s9, $fc);
                    a = vfmaq_laneq_f32::<2>(a, s10, $fc);
                    a = vfmaq_laneq_f32::<3>(a, s11, $fc);
                    vabsq_f32(a)
                }};
            }

            let m0 = eval_filter!(f0_a, f0_b, f0_c);
            let m1 = eval_filter!(f1_a, f1_b, f1_c);
            let m2 = eval_filter!(f2_a, f2_b, f2_c);
            let m3 = eval_filter!(f3_a, f3_b, f3_c);
            let m = vmaxq_f32(vmaxq_f32(m0, m1), vmaxq_f32(m2, m3));
            let cur = vld1q_f32(ep.add(i));
            vst1q_f32(ep.add(i), vmaxq_f32(cur, m));
            i += 4;
        }
    }
    while i < len {
        let s = &src[i..i + OVERSAMPLER_TAPS];
        for f in filters {
            let mut acc = 0.0f32;
            for k in 0..OVERSAMPLER_TAPS {
                acc += s[k] * f[k];
            }
            e_out[i] = e_out[i].max(acc.abs());
        }
        i += 1;
    }
}

#[cfg(any(not(target_arch = "aarch64"), test))]
fn fir12_true_peak_scalar(src: &[f32], filters: &[[f32; OVERSAMPLER_TAPS]; 4], len: usize, peak: f32) -> f32 {
    let mut peak = peak;
    for f in filters {
        for i in 0..len {
            let s = &src[i..i + OVERSAMPLER_TAPS];
            let mut acc = 0.0f32;
            for k in 0..OVERSAMPLER_TAPS {
                acc += s[k] * f[k];
            }
            peak = peak.max(acc.abs());
        }
    }
    peak
}

#[cfg(target_arch = "aarch64")]
fn fir12_true_peak_neon(src: &[f32], filters: &[[f32; OVERSAMPLER_TAPS]; 4], len: usize, mut peak: f32) -> f32 {
    use core::arch::aarch64::*;
    if len == 0 {
        return peak;
    }
    assert!(src.len() >= len + OVERSAMPLER_TAPS - 1);
    let sp = src.as_ptr();
    let mut i = 0usize;
    unsafe {
        let f0_a = vld1q_f32(filters[0].as_ptr());
        let f0_b = vld1q_f32(filters[0].as_ptr().add(4));
        let f0_c = vld1q_f32(filters[0].as_ptr().add(8));
        let f1_a = vld1q_f32(filters[1].as_ptr());
        let f1_b = vld1q_f32(filters[1].as_ptr().add(4));
        let f1_c = vld1q_f32(filters[1].as_ptr().add(8));
        let f2_a = vld1q_f32(filters[2].as_ptr());
        let f2_b = vld1q_f32(filters[2].as_ptr().add(4));
        let f2_c = vld1q_f32(filters[2].as_ptr().add(8));
        let f3_a = vld1q_f32(filters[3].as_ptr());
        let f3_b = vld1q_f32(filters[3].as_ptr().add(4));
        let f3_c = vld1q_f32(filters[3].as_ptr().add(8));
        let mut vpeak = vdupq_n_f32(peak);

        while i + 4 <= len {
            let s0 = vld1q_f32(sp.add(i));
            let s4 = vld1q_f32(sp.add(i + 4));
            let s8 = vld1q_f32(sp.add(i + 8));
            let s1 = vextq_f32::<1>(s0, s4);
            let s2 = vextq_f32::<2>(s0, s4);
            let s3 = vextq_f32::<3>(s0, s4);
            let s5 = vextq_f32::<1>(s4, s8);
            let s6 = vextq_f32::<2>(s4, s8);
            let s7 = vextq_f32::<3>(s4, s8);
            let s9 = vld1q_f32(sp.add(i + 9));
            let s10 = vld1q_f32(sp.add(i + 10));
            let s11 = vld1q_f32(sp.add(i + 11));

            macro_rules! eval_filter {
                ($fa:expr, $fb:expr, $fc:expr) => {{
                    let mut a = vmulq_laneq_f32::<0>(s0, $fa);
                    a = vfmaq_laneq_f32::<1>(a, s1, $fa);
                    a = vfmaq_laneq_f32::<2>(a, s2, $fa);
                    a = vfmaq_laneq_f32::<3>(a, s3, $fa);
                    a = vfmaq_laneq_f32::<0>(a, s4, $fb);
                    a = vfmaq_laneq_f32::<1>(a, s5, $fb);
                    a = vfmaq_laneq_f32::<2>(a, s6, $fb);
                    a = vfmaq_laneq_f32::<3>(a, s7, $fb);
                    a = vfmaq_laneq_f32::<0>(a, s8, $fc);
                    a = vfmaq_laneq_f32::<1>(a, s9, $fc);
                    a = vfmaq_laneq_f32::<2>(a, s10, $fc);
                    a = vfmaq_laneq_f32::<3>(a, s11, $fc);
                    vabsq_f32(a)
                }};
            }

            let m0 = eval_filter!(f0_a, f0_b, f0_c);
            let m1 = eval_filter!(f1_a, f1_b, f1_c);
            let m2 = eval_filter!(f2_a, f2_b, f2_c);
            let m3 = eval_filter!(f3_a, f3_b, f3_c);
            let m = vmaxq_f32(vmaxq_f32(m0, m1), vmaxq_f32(m2, m3));
            vpeak = vmaxq_f32(vpeak, m);
            i += 4;
        }
        peak = vmaxvq_f32(vpeak);
    }
    while i < len {
        let s = &src[i..i + OVERSAMPLER_TAPS];
        for f in filters {
            let mut acc = 0.0f32;
            for k in 0..OVERSAMPLER_TAPS {
                acc += s[k] * f[k];
            }
            peak = peak.max(acc.abs());
        }
        i += 1;
    }
    peak
}

impl Oversampler {
    pub fn max_filter_l1() -> f32 {
        oversampler_tables().max_filter_l1
    }

    /// Four-phase 4x polyphase FIR convolution over `x`, returning 4 phase vectors of length `x.len()`.
    pub fn phases(x: &[f32]) -> [Vec<f32>; 4] {
        if x.is_empty() {
            return [Vec::new(), Vec::new(), Vec::new(), Vec::new()];
        }
        let tables = oversampler_tables();
        let mut padded = vec![0.0f32; OVERSAMPLER_TAPS - 1 + x.len()];
        padded[OVERSAMPLER_TAPS - 1..].copy_from_slice(x);
        let mut out = [vec![0.0f32; x.len()], vec![0.0f32; x.len()], vec![0.0f32; x.len()], vec![0.0f32; x.len()]];
        for (p, f) in tables.filters.iter().enumerate() {
            let dst = &mut out[p];
            for (i, d) in dst.iter_mut().enumerate() {
                let slice = &padded[i..i + OVERSAMPLER_TAPS];
                let mut acc = 0.0f32;
                for k in 0..OVERSAMPLER_TAPS {
                    acc += slice[k] * f[k];
                }
                *d = acc;
            }
        }
        out
    }

    pub fn envelope(left: &[f32], right: &[f32]) -> Vec<f32> {
        let n = left.len().min(right.len());
        if n == 0 {
            return Vec::new();
        }
        let tables = oversampler_tables();
        let tail = n.saturating_sub(6);
        let chunk_size = 16_384usize;
        let chunk_count = n.div_ceil(chunk_size);
        let mut env = vec![0.0f32; n];

        let process_chunk = |chunk_idx: usize, e_out: &mut [f32]| {
            let c_start = chunk_idx * chunk_size;
            let c_end = n.min(c_start + chunk_size);
            Self::fill_stereo_abs_max(&left[c_start..c_end], &right[c_start..c_end], e_out);
            let c_tail = c_end.min(tail).saturating_sub(c_start);
            if c_tail == 0 {
                return;
            }
            if c_start < 5 {
                let lead_zeros = 5 - c_start;
                let pad_len = c_tail + OVERSAMPLER_TAPS - 1;
                let mut pad_buf = vec![0.0f32; pad_len];
                for ch_src in [left, right] {
                    pad_buf[..lead_zeros].fill(0.0);
                    let copy_len = pad_len - lead_zeros;
                    pad_buf[lead_zeros..].copy_from_slice(&ch_src[..copy_len]);
                    #[cfg(target_arch = "aarch64")]
                    fir12_envelope_neon(&pad_buf, &tables.filters, &mut e_out[..c_tail]);
                    #[cfg(not(target_arch = "aarch64"))]
                    fir12_envelope_scalar(&pad_buf, &tables.filters, &mut e_out[..c_tail]);
                }
            } else {
                let base_off = c_start - 5;
                for ch_src in [left, right] {
                    let src = &ch_src[base_off..base_off + c_tail + OVERSAMPLER_TAPS - 1];
                    #[cfg(target_arch = "aarch64")]
                    fir12_envelope_neon(src, &tables.filters, &mut e_out[..c_tail]);
                    #[cfg(not(target_arch = "aarch64"))]
                    fir12_envelope_scalar(src, &tables.filters, &mut e_out[..c_tail]);
                }
            }
        };

        if chunk_count >= 8 {
            std::thread::scope(|scope| {
                let mut chunk_idx = 0usize;
                for slice in env.chunks_mut(chunk_size) {
                    let idx = chunk_idx;
                    chunk_idx += 1;
                    scope.spawn(move || process_chunk(idx, slice));
                }
            });
        } else {
            for (chunk_idx, slice) in env.chunks_mut(chunk_size).enumerate() {
                process_chunk(chunk_idx, slice);
            }
        }
        env
    }

    #[inline]
    fn fill_stereo_abs_max(left: &[f32], right: &[f32], out: &mut [f32]) {
        let len = out.len().min(left.len()).min(right.len());
        #[cfg(target_arch = "aarch64")]
        {
            use core::arch::aarch64::*;
            let lp = left.as_ptr();
            let rp = right.as_ptr();
            let op = out.as_mut_ptr();
            let mut i = 0usize;
            unsafe {
                while i + 8 <= len {
                    let l0 = vabsq_f32(vld1q_f32(lp.add(i)));
                    let r0 = vabsq_f32(vld1q_f32(rp.add(i)));
                    let l1 = vabsq_f32(vld1q_f32(lp.add(i + 4)));
                    let r1 = vabsq_f32(vld1q_f32(rp.add(i + 4)));
                    vst1q_f32(op.add(i), vmaxq_f32(l0, r0));
                    vst1q_f32(op.add(i + 4), vmaxq_f32(l1, r1));
                    i += 8;
                }
                while i + 4 <= len {
                    let l = vabsq_f32(vld1q_f32(lp.add(i)));
                    let r = vabsq_f32(vld1q_f32(rp.add(i)));
                    vst1q_f32(op.add(i), vmaxq_f32(l, r));
                    i += 4;
                }
            }
            while i < len {
                out[i] = left[i].abs().max(right[i].abs());
                i += 1;
            }
        }
        #[cfg(not(target_arch = "aarch64"))]
        {
            for i in 0..len {
                out[i] = left[i].abs().max(right[i].abs());
            }
        }
    }
}

pub struct Loudness;

// Stage 1: head shelf; Stage 2: RLB high-pass (ITU-R BS.1770-4 at 48 kHz)
const BS1770_S1_B: [f64; 3] = [1.53512485958697, -2.69169618940638, 1.19839281085285];
const BS1770_S1_A: [f64; 2] = [-1.69065929318241, 0.73248077421585];
const BS1770_S2_B: [f64; 3] = [1.0, -2.0, 1.0];
const BS1770_S2_A: [f64; 2] = [-1.99004745483398, 0.99007225036621];

impl Loudness {
    #[cfg(any(not(target_arch = "aarch64"), test))]
    fn kweight_step_energies_scalar(left: &[f32], right: &[f32], from: usize, step: usize, energy: &mut [f64]) {
        for channel in [left, right] {
            let mut s1_x1 = 0.0f64;
            let mut s1_x2 = 0.0f64;
            let mut s1_y1 = 0.0f64;
            let mut s1_y2 = 0.0f64;
            let mut s2_x1 = 0.0f64;
            let mut s2_x2 = 0.0f64;
            let mut s2_y1 = 0.0f64;
            let mut s2_y2 = 0.0f64;
            for (k, e_slot) in energy.iter_mut().enumerate() {
                let start = from + k * step;
                let mut sum = 0.0f64;
                for &sample in &channel[start..start + step] {
                    let x0 = sample as f64;
                    let y1 = BS1770_S1_B[0] * x0 + BS1770_S1_B[1] * s1_x1 + BS1770_S1_B[2] * s1_x2 - BS1770_S1_A[0] * s1_y1 - BS1770_S1_A[1] * s1_y2;
                    s1_x2 = s1_x1;
                    s1_x1 = x0;
                    s1_y2 = s1_y1;
                    s1_y1 = y1;

                    let y2 = BS1770_S2_B[0] * y1 + BS1770_S2_B[1] * s2_x1 + BS1770_S2_B[2] * s2_x2 - BS1770_S2_A[0] * s2_y1 - BS1770_S2_A[1] * s2_y2;
                    s2_x2 = s2_x1;
                    s2_x1 = y1;
                    s2_y2 = s2_y1;
                    s2_y1 = y2;

                    sum += y2 * y2;
                }
                *e_slot += sum;
            }
        }
    }

    #[cfg(target_arch = "aarch64")]
    fn kweight_step_energies_neon(left: &[f32], right: &[f32], from: usize, step: usize, energy: &mut [f64]) {
        use core::arch::aarch64::*;
        let steps = energy.len();
        if steps == 0 {
            return;
        }
        let end = from + steps * step;
        assert!(left.len() >= end && right.len() >= end);
        let lp = left.as_ptr();
        let rp = right.as_ptr();

        unsafe {
            let s1_b0 = vdupq_n_f64(BS1770_S1_B[0]);
            let s1_b1 = vdupq_n_f64(BS1770_S1_B[1]);
            let s1_b2 = vdupq_n_f64(BS1770_S1_B[2]);
            let s1_na1 = vdupq_n_f64(-BS1770_S1_A[0]);
            let s1_na2 = vdupq_n_f64(-BS1770_S1_A[1]);
            let s2_b1 = vdupq_n_f64(BS1770_S2_B[1]);
            let s2_na1 = vdupq_n_f64(-BS1770_S2_A[0]);
            let s2_na2 = vdupq_n_f64(-BS1770_S2_A[1]);

            let mut s1_x1 = vdupq_n_f64(0.0);
            let mut s1_x2 = vdupq_n_f64(0.0);
            let mut s1_y1 = vdupq_n_f64(0.0);
            let mut s1_y2 = vdupq_n_f64(0.0);
            let mut s2_x1 = vdupq_n_f64(0.0);
            let mut s2_x2 = vdupq_n_f64(0.0);
            let mut s2_y1 = vdupq_n_f64(0.0);
            let mut s2_y2 = vdupq_n_f64(0.0);

            macro_rules! step_pair {
                ($x0:expr, $sum:expr) => {{
                    let x0 = $x0;
                    let mut y1 = vmulq_f64(s1_b0, x0);
                    y1 = vfmaq_f64(y1, s1_b1, s1_x1);
                    y1 = vfmaq_f64(y1, s1_b2, s1_x2);
                    y1 = vfmaq_f64(y1, s1_na1, s1_y1);
                    y1 = vfmaq_f64(y1, s1_na2, s1_y2);
                    s1_x2 = s1_x1;
                    s1_x1 = x0;
                    s1_y2 = s1_y1;
                    s1_y1 = y1;

                    let mut y2 = vaddq_f64(y1, s2_x2);
                    y2 = vfmaq_f64(y2, s2_b1, s2_x1);
                    y2 = vfmaq_f64(y2, s2_na1, s2_y1);
                    y2 = vfmaq_f64(y2, s2_na2, s2_y2);
                    s2_x2 = s2_x1;
                    s2_x1 = y1;
                    s2_y2 = s2_y1;
                    s2_y1 = y2;

                    $sum = vfmaq_f64($sum, y2, y2);
                }};
            }

            for (k, e_slot) in energy.iter_mut().enumerate() {
                let start = from + k * step;
                let mut sum = vdupq_n_f64(0.0);
                let mut i = 0usize;
                while i + 4 <= step {
                    let l4 = vld1q_f32(lp.add(start + i));
                    let r4 = vld1q_f32(rp.add(start + i));
                    let l01 = vcvt_f64_f32(vget_low_f32(l4));
                    let l23 = vcvt_high_f64_f32(l4);
                    let r01 = vcvt_f64_f32(vget_low_f32(r4));
                    let r23 = vcvt_high_f64_f32(r4);
                    step_pair!(vtrn1q_f64(l01, r01), sum);
                    step_pair!(vtrn2q_f64(l01, r01), sum);
                    step_pair!(vtrn1q_f64(l23, r23), sum);
                    step_pair!(vtrn2q_f64(l23, r23), sum);
                    i += 4;
                }
                while i < step {
                    let l = *lp.add(start + i) as f64;
                    let r = *rp.add(start + i) as f64;
                    let pair = vsetq_lane_f64::<1>(r, vdupq_n_f64(l));
                    step_pair!(pair, sum);
                    i += 1;
                }
                *e_slot += vaddvq_f64(sum);
            }
        }
    }

    pub fn integrated(left: &[f32], right: &[f32], from: usize, to: Option<usize>) -> Option<f64> {
        let len = left.len().min(right.len());
        let to = to.map_or(len, |t| t.min(len));
        let from = from.min(to);
        let block = 19_200usize;
        let step = 4_800usize;
        if to - from < block {
            return None;
        }
        let steps = (to - from) / step;
        let mut energy = vec![0.0f64; steps];

        #[cfg(target_arch = "aarch64")]
        Self::kweight_step_energies_neon(left, right, from, step, &mut energy);
        #[cfg(not(target_arch = "aarch64"))]
        Self::kweight_step_energies_scalar(left, right, from, step, &mut energy);

        let lufs = |z: f64| -> f64 { -0.691 + 10.0 * z.log10() };
        let mut abs_sum = 0.0f64;
        let mut abs_count = 0usize;
        let mut blocks = Vec::with_capacity(steps - 3);
        for k in 0..=(steps - 4) {
            let z = (energy[k] + energy[k + 1] + energy[k + 2] + energy[k + 3]) / (block as f64);
            if z > 0.0 && lufs(z) > -70.0 {
                blocks.push(z);
                abs_sum += z;
                abs_count += 1;
            }
        }
        if abs_count == 0 {
            return None;
        }
        let relative = lufs(abs_sum / (abs_count as f64)) - 10.0;
        let mut gated_sum = 0.0f64;
        let mut gated_count = 0usize;
        for z in blocks {
            if lufs(z) > relative {
                gated_sum += z;
                gated_count += 1;
            }
        }
        if gated_count == 0 {
            return None;
        }
        Some(lufs(gated_sum / (gated_count as f64)))
    }

    pub fn true_peak(left: &[f32], right: &[f32], from: usize, to: Option<usize>) -> f64 {
        let len = left.len().min(right.len());
        let to = to.map_or(len, |t| t.min(len));
        let from = from.min(to);
        let n = to - from;
        if n == 0 {
            return f64::NEG_INFINITY;
        }
        let tables = oversampler_tables();
        let mut peak = crate::dsp::simd::peak_abs_stereo_f32(&left[from..to], &right[from..to]);
        let chunk_size = 16_384usize;
        let mut padded = vec![0.0f32; OVERSAMPLER_TAPS - 1 + chunk_size];

        for channel in [left, right] {
            let src = &channel[from..to];
            let mut offset = 0usize;
            while offset < n {
                let len_chunk = chunk_size.min(n - offset);
                let hist_start = (offset as isize) - ((OVERSAMPLER_TAPS - 1) as isize);
                if hist_start < 0 {
                    let zeros = (-hist_start) as usize;
                    padded[..zeros].fill(0.0);
                    let copy_len = (OVERSAMPLER_TAPS - 1 - zeros) + len_chunk;
                    padded[zeros..zeros + copy_len].copy_from_slice(&src[..copy_len]);
                } else {
                    let hs = hist_start as usize;
                    let total = (OVERSAMPLER_TAPS - 1) + len_chunk;
                    padded[..total].copy_from_slice(&src[hs..hs + total]);
                }
                #[cfg(target_arch = "aarch64")]
                {
                    peak = fir12_true_peak_neon(&padded, &tables.filters, len_chunk, peak);
                }
                #[cfg(not(target_arch = "aarch64"))]
                {
                    peak = fir12_true_peak_scalar(&padded, &tables.filters, len_chunk, peak);
                }
                offset += len_chunk;
            }
        }
        20.0 * (peak as f64).log10()
    }
}

pub struct Limiter;

impl Limiter {
    /// Returns `None` if `left`/`right` already sit safely below `ceiling`; otherwise returns `(out_left, out_right)`.
    pub fn limited(left: &[f32], right: &[f32], ceiling: f32, attack: f64, release: f64) -> Option<(Vec<f32>, Vec<f32>)> {
        let n = left.len().min(right.len());
        if n == 0 || ceiling <= 0.0 {
            return None;
        }
        let peak = crate::dsp::simd::peak_abs_stereo_f32(&left[..n], &right[..n]);
        if peak * Oversampler::max_filter_l1() <= ceiling {
            return None;
        }

        let mut work = Oversampler::envelope(&left[..n], &right[..n]);
        let max_env = crate::dsp::simd::peak_abs_f32(&work);
        if max_env <= ceiling {
            return None;
        }

        for w in &mut work {
            *w = if *w > ceiling { ceiling / *w } else { 1.0 };
        }

        let a = ((attack * SAMPLE_RATE) as usize).max(1);
        let mut q_cap = 1usize;
        while q_cap <= a + 1 {
            q_cap <<= 1;
        }
        let q_mask = q_cap - 1;
        let mut q_idx = vec![0usize; q_cap];
        let mut q_val = vec![0.0f32; q_cap];
        let mut head = 0usize;
        let mut tail = 0usize;
        for i in (0..n).rev() {
            let v = work[i];
            while tail > head && q_val[(tail - 1) & q_mask] >= v {
                tail -= 1;
            }
            let slot = tail & q_mask;
            q_idx[slot] = i;
            q_val[slot] = v;
            tail += 1;
            let limit = i + a - 1;
            while q_idx[head & q_mask] > limit {
                head += 1;
            }
            work[i] = q_val[head & q_mask];
        }

        let rise = (1.0 - (-1.0 / (release * SAMPLE_RATE)).exp()) as f32;
        let inv_a = 1.0 / (a as f64);
        let mut held_ring = vec![1.0f32; a];
        let mut g = 1.0f32;
        let mut sum = a as f64;
        let mut ring_pos = 0usize;
        let mut unity_run = a;
        let mut i = 0usize;
        while i < n {
            let target = work[i];
            if target == 1.0 && g == 1.0 && unity_run >= a {
                i += 1;
                while i < n && work[i] == 1.0 {
                    i += 1;
                }
                continue;
            }
            g = target.min(g + (1.0 - g) * rise);
            let prev = held_ring[ring_pos];
            held_ring[ring_pos] = g;
            ring_pos += 1;
            if ring_pos == a {
                ring_pos = 0;
            }
            sum += (g as f64) - (prev as f64);
            if g == 1.0 {
                unity_run += 1;
                if unity_run >= a {
                    sum = a as f64;
                }
            } else {
                unity_run = 0;
            }
            work[i] = (sum * inv_a) as f32;
            i += 1;
        }

        let mut out_l = vec![0.0f32; n];
        let mut out_r = vec![0.0f32; n];
        Self::apply_gain(&left[..n], &right[..n], &work, &mut out_l, &mut out_r);
        Some((out_l, out_r))
    }

    #[inline]
    fn apply_gain(left: &[f32], right: &[f32], gain: &[f32], out_l: &mut [f32], out_r: &mut [f32]) {
        let n = gain.len().min(left.len()).min(right.len()).min(out_l.len()).min(out_r.len());
        #[cfg(target_arch = "aarch64")]
        {
            use core::arch::aarch64::*;
            let lp = left.as_ptr();
            let rp = right.as_ptr();
            let gp = gain.as_ptr();
            let olp = out_l.as_mut_ptr();
            let orp = out_r.as_mut_ptr();
            let mut i = 0usize;
            unsafe {
                while i + 4 <= n {
                    let g = vld1q_f32(gp.add(i));
                    vst1q_f32(olp.add(i), vmulq_f32(vld1q_f32(lp.add(i)), g));
                    vst1q_f32(orp.add(i), vmulq_f32(vld1q_f32(rp.add(i)), g));
                    i += 4;
                }
            }
            while i < n {
                let g = gain[i];
                out_l[i] = left[i] * g;
                out_r[i] = right[i] * g;
                i += 1;
            }
        }
        #[cfg(not(target_arch = "aarch64"))]
        {
            for idx in 0..n {
                let g = gain[idx];
                out_l[idx] = left[idx] * g;
                out_r[idx] = right[idx] * g;
            }
        }
    }
}

pub struct Waveform;

impl Waveform {
    pub fn peaks(left: &[f32], right: &[f32], duration: Option<f64>, count: usize) -> Vec<f32> {
        if count == 0 {
            return Vec::new();
        }
        let total = left.len().min(right.len());
        let dur = duration.unwrap_or_else(|| (total as f64) / SAMPLE_RATE);
        if dur <= 0.0 || total == 0 {
            return vec![0.0; count];
        }
        let step = dur / (count as f64);
        let chunk = ((step * SAMPLE_RATE).round() as usize).max(1);
        let mut result = vec![0.0f32; count];
        for (b, slot) in result.iter_mut().enumerate() {
            let start = b * chunk;
            if start >= total {
                break;
            }
            let end = total.min(start + chunk);
            *slot = crate::dsp::simd::peak_abs_stereo_f32(&left[start..end], &right[start..end]);
        }
        result
    }
}

pub struct ClipMixInput<'a> {
    pub at: f64,
    pub gain: f64,
    pub fade_in: f64,
    pub fade_out: f64,
    pub from: f64,
    pub length: Option<f64>,
    pub loop_clip: bool,
    pub src_left: &'a [f32],
    pub src_right: &'a [f32],
    pub duck_env: Option<&'a [f32]>,
}

pub fn mix_stem(clips: &[ClipMixInput<'_>], frames: usize) -> (Vec<f32>, Vec<f32>) {
    let mut out_l = vec![0.0f32; frames];
    let mut out_r = vec![0.0f32; frames];
    let rate = SAMPLE_RATE;

    for c in clips {
        let src_count = c.src_left.len().min(c.src_right.len());
        if src_count == 0 {
            continue;
        }
        let start = (c.at * rate).round() as isize;
        let offset = (c.from * rate).round() as isize;
        let src_seconds = (src_count as f64) / rate;
        let available = if c.loop_clip { f64::INFINITY } else { (src_seconds - c.from).max(0.0) };
        let seconds = c.length.unwrap_or(available).min(available).min((frames as f64) / rate - c.at).max(0.001);
        let length = ((seconds * rate).round() as isize).min((frames as isize) - start);
        if length <= 0 {
            continue;
        }
        let length_u = length as usize;
        let fade_in = (c.fade_in.min(seconds) * rate).round() as usize;
        let fade_out = (c.fade_out.min(seconds) * rate).round() as usize;
        let gain = 10.0f64.powf(c.gain / 20.0) as f32;
        let inv_fade_in = if fade_in > 0 { 1.0 / (fade_in as f32) } else { 0.0 };
        let inv_fade_out = if fade_out > 0 { 1.0 / (fade_out as f32) } else { 0.0 };
        let fade_out_start = length_u.saturating_sub(fade_out);

        if !c.loop_clip && c.duck_env.is_none() && start >= 0 && offset >= 0 {
            let start_u = start as usize;
            let offset_u = offset as usize;
            let count = length_u.min(src_count.saturating_sub(offset_u));
            if count == 0 {
                continue;
            }
            let fade_in_end = fade_in.min(count);
            let mid_start = fade_in_end;
            let mid_end = fade_out_start.max(mid_start).min(count);
            for i in 0..fade_in_end {
                let mut g = gain * (i as f32) * inv_fade_in;
                if fade_out > 0 && i >= fade_out_start {
                    g *= ((length_u - i) as f32) * inv_fade_out;
                }
                let at = start_u + i;
                let j = offset_u + i;
                out_l[at] += c.src_left[j] * g;
                out_r[at] += c.src_right[j] * g;
            }
            if mid_end > mid_start {
                let len_mid = mid_end - mid_start;
                let dst_s = start_u + mid_start;
                let src_s = offset_u + mid_start;
                crate::dsp::simd::mul_add_into_f32(&mut out_l[dst_s..dst_s + len_mid], &c.src_left[src_s..src_s + len_mid], gain);
                crate::dsp::simd::mul_add_into_f32(&mut out_r[dst_s..dst_s + len_mid], &c.src_right[src_s..src_s + len_mid], gain);
            }
            for i in mid_end..count {
                let g = gain * ((length_u - i) as f32) * inv_fade_out;
                let at = start_u + i;
                let j = offset_u + i;
                out_l[at] += c.src_left[j] * g;
                out_r[at] += c.src_right[j] * g;
            }
            continue;
        }

        for i in 0..length_u {
            let j_signed = offset + (i as isize);
            if j_signed < 0 {
                continue;
            }
            let mut j = j_signed as usize;
            if c.loop_clip {
                j %= src_count;
            } else if j >= src_count {
                break;
            }
            let at_signed = start + (i as isize);
            if at_signed < 0 || (at_signed as usize) >= frames {
                continue;
            }
            let at = at_signed as usize;
            let mut g = gain;
            if i < fade_in {
                g *= (i as f32) * inv_fade_in;
            }
            if fade_out > 0 && i >= fade_out_start {
                g *= ((length_u - i) as f32) * inv_fade_out;
            }
            if let Some(dp) = c.duck_env {
                g *= dp[at];
            }
            out_l[at] += c.src_left[j] * g;
            out_r[at] += c.src_right[j] * g;
        }
    }

    (out_l, out_r)
}

pub fn detect_speech(left: &[f32], right: &[f32]) -> Vec<(f64, f64)> {
    let threshold = 0.01f32;
    let least = (0.25 * SAMPLE_RATE) as usize;
    let count = left.len().min(right.len());
    let mut silences: Vec<(usize, usize)> = Vec::new();
    let mut quiet_from: Option<usize> = None;

    for i in 0..count {
        if left[i].abs() < threshold && right[i].abs() < threshold {
            if quiet_from.is_none() {
                quiet_from = Some(i);
            }
        } else if let Some(q) = quiet_from {
            if i - q >= least {
                silences.push((q, i));
            }
            quiet_from = None;
        }
    }
    if let Some(q) = quiet_from
        && count - q >= least
    {
        silences.push((q, count));
    }

    let mut speech = Vec::new();
    let mut at = 0.0f64;
    let total = (count as f64) / SAMPLE_RATE;
    for (s, e) in silences {
        let a = (s as f64) / SAMPLE_RATE;
        let b = (e as f64) / SAMPLE_RATE;
        if a - at > 0.02 {
            speech.push((at, a));
        }
        at = b;
    }
    if total - at > 0.02 {
        speech.push((at, total));
    }
    speech
}

pub fn duck_envelope(speech: &[(f64, f64)], by: f64, frames: usize) -> Vec<f32> {
    if frames == 0 {
        return Vec::new();
    }
    if speech.is_empty() || by <= 0.0 {
        return vec![1.0; frames];
    }
    let floor = 10.0f64.powf(-by / 20.0);
    let r = 0.15f64;
    let rate = SAMPLE_RATE;
    let inv_r = 1.0 / r;
    let mut depth = vec![0.0f32; frames];

    for &(s, e) in speech {
        let start_t = s - r;
        let end_t = e + r;
        let i0 = ((start_t * rate).floor() as isize).max(0) as usize;
        let i1 = (((end_t * rate).ceil() as isize) + 1).min(frames as isize).max(0) as usize;
        if i0 >= i1 {
            continue;
        }
        let hold_start = (((s * rate).ceil() as isize).max(i0 as isize).min(i1 as isize)) as usize;
        let hold_end = (((e * rate).floor() as isize + 1).max(hold_start as isize).min(i1 as isize)) as usize;
        for i in i0..hold_start {
            let t = (i as f64) / rate;
            let d = (((t - start_t) * inv_r).min((end_t - t) * inv_r)).clamp(0.0, 1.0) as f32;
            if d > depth[i] {
                depth[i] = d;
            }
        }
        if hold_start < hold_end {
            depth[hold_start..hold_end].fill(1.0);
        }
        for i in hold_end..i1 {
            let t = (i as f64) / rate;
            let d = (((t - start_t) * inv_r).min((end_t - t) * inv_r)).clamp(0.0, 1.0) as f32;
            if d > depth[i] {
                depth[i] = d;
            }
        }
    }

    let scale = -(1.0 - floor) as f32;
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let n = depth.len();
        let dp = depth.as_mut_ptr();
        let mut i = 0usize;
        unsafe {
            let vscale = vdupq_n_f32(scale);
            let vone = vdupq_n_f32(1.0);
            while i + 4 <= n {
                let v = vld1q_f32(dp.add(i));
                vst1q_f32(dp.add(i), vfmaq_f32(vone, v, vscale));
                i += 4;
            }
        }
        while i < n {
            depth[i] = depth[i] * scale + 1.0;
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        for d in &mut depth {
            *d = (*d) * scale + 1.0;
        }
    }
    depth
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sine_wave(freq: f64, level_db: f64, seconds: f64) -> (Vec<f32>, Vec<f32>) {
        let a = 10.0f64.powf(level_db / 20.0);
        let n = (seconds * SAMPLE_RATE) as usize;
        let x: Vec<f32> = (0..n).map(|i| (a * (2.0 * PI * freq * (i as f64) / SAMPLE_RATE).sin()) as f32).collect();
        (x.clone(), x)
    }

    #[test]
    fn loudness_and_true_peak_ebu_tech_3341() {
        for level in [-23.0, -20.0] {
            let (l, r) = sine_wave(1_000.0, level, 20.0);
            let measured = Loudness::integrated(&l, &r, 0, None).unwrap();
            assert!((measured - level).abs() < 0.1, "{measured} vs {level}");
        }
        let n = 48_000;
        let x: Vec<f32> = (0..n)
            .map(|i| (0.5 * (2.0 * PI * 12_000.0 * (i as f64) / 48_000.0 + PI / 4.0).sin()) as f32)
            .collect();
        let tp = Loudness::true_peak(&x, &x, 0, None);
        assert!((tp - 20.0 * 0.5f64.log10()).abs() < 0.3);
    }

    #[test]
    fn oversampler_parallel_matches_single_pass_and_limiter_holds_ceiling() {
        let n = 150_000;
        let left: Vec<f32> = (0..n)
            .map(|i| {
                let t = i as f64 / 48_000.0;
                (0.6 * (2.0 * PI * 9_500.0 * t + 0.4).sin() + 0.3 * (2.0 * PI * 310.0 * t).sin()) as f32
            })
            .collect();
        let right: Vec<f32> = (0..n)
            .map(|i| {
                let t = i as f64 / 48_000.0;
                (0.5 * (2.0 * PI * 11_200.0 * t + 0.9).cos() - 0.25 * (2.0 * PI * 520.0 * t).sin()) as f32
            })
            .collect();
        let actual = Oversampler::envelope(&left, &right);
        let lp = Oversampler::phases(&left);
        let rp = Oversampler::phases(&right);
        let tail = n - 6;
        let mut max_diff = 0.0f32;
        for i in 0..n {
            let mut r = left[i].abs().max(right[i].abs());
            if i < tail {
                for p in 0..4 {
                    r = r.max(lp[p][i + 6].abs()).max(rp[p][i + 6].abs());
                }
            }
            max_diff = max_diff.max((actual[i] - r).abs());
        }
        assert!(max_diff < 1e-6, "max_diff={max_diff}");

        let (mut l, mut r) = sine_wave(440.0, -20.0, 2.0);
        for i in 40_000..50_000 {
            l[i] *= 10.0;
            r[i] *= 10.0;
        }
        let ceiling = 10.0f32.powf(-3.0 / 20.0);
        let (out_l, out_r) = Limiter::limited(&l, &r, ceiling, 0.005, 0.05).unwrap();
        assert!(Loudness::true_peak(&out_l, &out_r, 0, None) <= -3.0 + 0.05);
    }

    #[cfg(target_arch = "aarch64")]
    #[test]
    fn neon_fir12_and_kweight_match_scalar_within_1e5() {
        let tables = oversampler_tables();
        let n = 16_389;
        let left: Vec<f32> = (0..n)
            .map(|i| {
                let t = i as f64 / SAMPLE_RATE;
                (0.55 * (2.0 * PI * 9_500.0 * t + 0.4).sin() + 0.25 * (2.0 * PI * 310.0 * t).sin()) as f32
            })
            .collect();
        let right: Vec<f32> = (0..n)
            .map(|i| {
                let t = i as f64 / SAMPLE_RATE;
                (0.45 * (2.0 * PI * 11_200.0 * t + 0.9).cos() - 0.3 * (2.0 * PI * 520.0 * t).sin()) as f32
            })
            .collect();

        // FIR12 envelope parity (including unaligned length)
        let out_len = n - OVERSAMPLER_TAPS + 1;
        let mut env_neon = vec![0.0f32; out_len];
        let mut env_scalar = vec![0.0f32; out_len];
        fir12_envelope_neon(&left, &tables.filters, &mut env_neon);
        fir12_envelope_scalar(&left, &tables.filters, &mut env_scalar);
        let mut max_env_diff = 0.0f32;
        for (a, b) in env_neon.iter().zip(env_scalar.iter()) {
            max_env_diff = max_env_diff.max((a - b).abs());
        }
        assert!(max_env_diff < 1e-5, "max_env_diff={max_env_diff}");

        // FIR12 true_peak parity
        let tp_neon = fir12_true_peak_neon(&right, &tables.filters, out_len, 0.0);
        let tp_scalar = fir12_true_peak_scalar(&right, &tables.filters, out_len, 0.0);
        assert!((tp_neon - tp_scalar).abs() < 1e-5, "tp_neon={tp_neon} vs tp_scalar={tp_scalar}");

        // BS.1770-4 K-weighting stereo float64x2_t parity
        let step = 4_800usize;
        let steps = (48_000 * 4) / step;
        let (kl, kr) = sine_wave(1_000.0, -18.0, 4.0);
        let mut e_neon = vec![0.0f64; steps];
        let mut e_scalar = vec![0.0f64; steps];
        Loudness::kweight_step_energies_neon(&kl, &kr, 0, step, &mut e_neon);
        Loudness::kweight_step_energies_scalar(&kl, &kr, 0, step, &mut e_scalar);
        let mut max_e_diff = 0.0f64;
        for (a, b) in e_neon.iter().zip(e_scalar.iter()) {
            max_e_diff = max_e_diff.max((a - b).abs());
        }
        assert!(max_e_diff < 1e-10, "max_e_diff={max_e_diff}");

        // Waveform peaks, mix_stem, and duck_envelope
        let peaks = Waveform::peaks(&left, &right, None, 37);
        assert_eq!(peaks.len(), 37);
        let clip = ClipMixInput {
            at: 0.0,
            gain: -3.0,
            fade_in: 0.05,
            fade_out: 0.05,
            from: 0.0,
            length: Some(0.3),
            loop_clip: false,
            src_left: &left,
            src_right: &right,
            duck_env: None,
        };
        let (sl, sr) = mix_stem(&[clip], n);
        assert_eq!(sl.len(), n);
        assert_eq!(sr.len(), n);
        let duck = duck_envelope(&[(0.05, 0.2)], 12.0, n);
        assert_eq!(duck.len(), n);
    }

    #[test]
    #[ignore = "manual release benchmark: cargo test --release -p dolly-audio-dsp -- --ignored --nocapture"]
    fn bench_simd_vs_scalar() {
        use std::hint::black_box;
        use std::time::Instant;

        // 1. 4x Oversampler 12-tap FIR (10 seconds stereo @ 48kHz = 480,000 samples)
        let n = 480_000usize;
        let tables = oversampler_tables();
        let left: Vec<f32> = (0..n).map(|i| (i as f32 * 0.013).sin() * 0.6).collect();
        let right: Vec<f32> = (0..n).map(|i| (i as f32 * 0.017).cos() * 0.5).collect();
        let out_len = n - OVERSAMPLER_TAPS + 1;
        let mut env_buf = vec![0.0f32; out_len];

        let t0 = Instant::now();
        for _ in 0..5 {
            fir12_envelope_scalar(black_box(&left), &tables.filters, black_box(&mut env_buf));
        }
        let fir_scalar = t0.elapsed().as_secs_f64() / 5.0;

        #[cfg(target_arch = "aarch64")]
        let fir_neon = {
            let t1 = Instant::now();
            for _ in 0..5 {
                fir12_envelope_neon(black_box(&left), &tables.filters, black_box(&mut env_buf));
            }
            t1.elapsed().as_secs_f64() / 5.0
        };
        #[cfg(not(target_arch = "aarch64"))]
        let fir_neon = fir_scalar;

        let env_full_s = {
            let t = Instant::now();
            for _ in 0..5 {
                black_box(Oversampler::envelope(black_box(&left), black_box(&right)));
            }
            t.elapsed().as_secs_f64() / 5.0
        };

        // 2. BS.1770-4 K-weighting (30 seconds stereo @ 48kHz = 1,440,000 frames)
        let n_lufs = 48_000 * 30;
        let lufs_l: Vec<f32> = (0..n_lufs).map(|i| (i as f32 * 0.031).sin() * 0.2).collect();
        let lufs_r: Vec<f32> = (0..n_lufs).map(|i| (i as f32 * 0.043).cos() * 0.2).collect();
        let step = 4_800usize;
        let mut energies = vec![0.0f64; n_lufs / step];

        let t2 = Instant::now();
        for _ in 0..5 {
            energies.fill(0.0);
            Loudness::kweight_step_energies_scalar(black_box(&lufs_l), black_box(&lufs_r), 0, step, black_box(&mut energies));
        }
        let kw_scalar = t2.elapsed().as_secs_f64() / 5.0;

        #[cfg(target_arch = "aarch64")]
        let kw_neon = {
            let t3 = Instant::now();
            for _ in 0..5 {
                energies.fill(0.0);
                Loudness::kweight_step_energies_neon(black_box(&lufs_l), black_box(&lufs_r), 0, step, black_box(&mut energies));
            }
            t3.elapsed().as_secs_f64() / 5.0
        };
        #[cfg(not(target_arch = "aarch64"))]
        let kw_neon = kw_scalar;

        eprintln!(
            "FIR12 envelope (480k samples): scalar={:.3} ms, neon={:.3} ms ({:.2}x); full stereo envelope={:.3} ms",
            fir_scalar * 1e3,
            fir_neon * 1e3,
            fir_scalar / fir_neon,
            env_full_s * 1e3
        );
        eprintln!(
            "BS.1770 K-weight (30s stereo): scalar={:.3} ms, neon={:.3} ms ({:.2}x)",
            kw_scalar * 1e3,
            kw_neon * 1e3,
            kw_scalar / kw_neon
        );
    }
}
