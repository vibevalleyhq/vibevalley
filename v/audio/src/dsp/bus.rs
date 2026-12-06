// bus.rs: multi-channel audio blocks, silence tracking, and Web Audio speaker up/down mixing.

use std::f32::consts::FRAC_1_SQRT_2;

#[derive(Debug, Clone)]
pub struct Bus {
    pub channels: Vec<Vec<f32>>,
    pub is_silent: bool,
}

impl Bus {
    pub fn new(channel_count: usize, count: usize) -> Self {
        let n = channel_count.max(1);
        Self {
            channels: vec![vec![0.0; count]; n],
            is_silent: false,
        }
    }

    pub fn silence(channel_count: usize, count: usize) -> Self {
        let n = channel_count.max(1);
        Self {
            channels: vec![vec![0.0; count]; n],
            is_silent: true,
        }
    }

    #[inline]
    pub fn channel_count(&self) -> usize {
        self.channels.len()
    }

    #[inline]
    pub fn count(&self) -> usize {
        self.channels.first().map_or(0, Vec::len)
    }

    pub fn prepare(&mut self, channel_count: usize, count: usize, zero: bool) {
        let n = channel_count.max(1);
        self.is_silent = false;
        if self.channels.len() > n {
            self.channels.truncate(n);
        }
        for ch in &mut self.channels {
            if ch.len() != count {
                ch.resize(count, 0.0);
            }
            if zero {
                ch.fill(0.0);
            }
        }
        while self.channels.len() < n {
            self.channels.push(vec![0.0; count]);
        }
    }

    pub fn set_silent(&mut self, channel_count: usize, count: usize) {
        let n = channel_count.max(1);
        self.is_silent = true;
        if self.channels.len() > n {
            self.channels.truncate(n);
        }
        for ch in &mut self.channels {
            if ch.len() != count {
                ch.resize(count, 0.0);
            }
        }
        while self.channels.len() < n {
            self.channels.push(vec![0.0; count]);
        }
    }
}

#[cfg(any(not(target_arch = "aarch64"), test))]
#[inline]
fn add_scaled_sum2_scalar(dst: &mut [f32], a: &[f32], b: &[f32], scale: f32) {
    let n = dst.len().min(a.len()).min(b.len());
    for i in 0..n {
        dst[i] += scale * (a[i] + b[i]);
    }
}

#[inline]
fn add_scaled_sum2(dst: &mut [f32], a: &[f32], b: &[f32], scale: f32) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let n = dst.len().min(a.len()).min(b.len());
        let dp = dst.as_mut_ptr();
        let ap = a.as_ptr();
        let bp = b.as_ptr();
        let mut i = 0usize;
        unsafe {
            let vs = vdupq_n_f32(scale);
            while i + 4 <= n {
                let sum = vaddq_f32(vld1q_f32(ap.add(i)), vld1q_f32(bp.add(i)));
                let d = vld1q_f32(dp.add(i));
                vst1q_f32(dp.add(i), vfmaq_f32(d, sum, vs));
                i += 4;
            }
        }
        while i < n {
            dst[i] += scale * (a[i] + b[i]);
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        add_scaled_sum2_scalar(dst, a, b, scale);
    }
}

#[inline]
fn add_scaled_sum4(dst: &mut [f32], a: &[f32], b: &[f32], c: &[f32], d_in: &[f32], scale: f32) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let n = dst.len().min(a.len()).min(b.len()).min(c.len()).min(d_in.len());
        let dp = dst.as_mut_ptr();
        let ap = a.as_ptr();
        let bp = b.as_ptr();
        let cp = c.as_ptr();
        let d_ptr = d_in.as_ptr();
        let mut i = 0usize;
        unsafe {
            let vs = vdupq_n_f32(scale);
            while i + 4 <= n {
                let s0 = vaddq_f32(vld1q_f32(ap.add(i)), vld1q_f32(bp.add(i)));
                let s1 = vaddq_f32(vld1q_f32(cp.add(i)), vld1q_f32(d_ptr.add(i)));
                let d = vld1q_f32(dp.add(i));
                vst1q_f32(dp.add(i), vfmaq_f32(d, vaddq_f32(s0, s1), vs));
                i += 4;
            }
        }
        while i < n {
            dst[i] += scale * (a[i] + b[i] + c[i] + d_in[i]);
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        let n = dst.len().min(a.len()).min(b.len()).min(c.len()).min(d_in.len());
        for i in 0..n {
            dst[i] += scale * (a[i] + b[i] + c[i] + d_in[i]);
        }
    }
}

#[inline]
fn add_ch_plus_scaled_sum2(dst: &mut [f32], ch: &[f32], a: &[f32], b: &[f32], scale: f32) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let n = dst.len().min(ch.len()).min(a.len()).min(b.len());
        let dp = dst.as_mut_ptr();
        let chp = ch.as_ptr();
        let ap = a.as_ptr();
        let bp = b.as_ptr();
        let mut i = 0usize;
        unsafe {
            let vs = vdupq_n_f32(scale);
            while i + 4 <= n {
                let sum = vaddq_f32(vld1q_f32(ap.add(i)), vld1q_f32(bp.add(i)));
                let d = vaddq_f32(vld1q_f32(dp.add(i)), vld1q_f32(chp.add(i)));
                vst1q_f32(dp.add(i), vfmaq_f32(d, sum, vs));
                i += 4;
            }
        }
        while i < n {
            dst[i] += ch[i] + scale * (a[i] + b[i]);
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        let n = dst.len().min(ch.len()).min(a.len()).min(b.len());
        for i in 0..n {
            dst[i] += ch[i] + scale * (a[i] + b[i]);
        }
    }
}

#[inline]
fn add_ch_plus_scaled(dst: &mut [f32], ch: &[f32], s: &[f32], scale: f32) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let n = dst.len().min(ch.len()).min(s.len());
        let dp = dst.as_mut_ptr();
        let chp = ch.as_ptr();
        let sp = s.as_ptr();
        let mut i = 0usize;
        unsafe {
            let vs = vdupq_n_f32(scale);
            while i + 4 <= n {
                let d = vaddq_f32(vld1q_f32(dp.add(i)), vld1q_f32(chp.add(i)));
                vst1q_f32(dp.add(i), vfmaq_f32(d, vld1q_f32(sp.add(i)), vs));
                i += 4;
            }
        }
        while i < n {
            dst[i] += ch[i] + scale * s[i];
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        let n = dst.len().min(ch.len()).min(s.len());
        for i in 0..n {
            dst[i] += ch[i] + scale * s[i];
        }
    }
}

#[inline]
fn add_surround_6to1(dst: &mut [f32], l: &[f32], r: &[f32], c: &[f32], sl: &[f32], sr: &[f32]) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let n = dst.len().min(l.len()).min(r.len()).min(c.len()).min(sl.len()).min(sr.len());
        let dp = dst.as_mut_ptr();
        let lp = l.as_ptr();
        let rp = r.as_ptr();
        let cp = c.as_ptr();
        let slp = sl.as_ptr();
        let srp = sr.as_ptr();
        let mut i = 0usize;
        unsafe {
            let vsqrt2 = vdupq_n_f32(FRAC_1_SQRT_2);
            let vhalf = vdupq_n_f32(0.5);
            while i + 4 <= n {
                let lr = vaddq_f32(vld1q_f32(lp.add(i)), vld1q_f32(rp.add(i)));
                let slr = vaddq_f32(vld1q_f32(slp.add(i)), vld1q_f32(srp.add(i)));
                let d = vaddq_f32(vld1q_f32(dp.add(i)), vld1q_f32(cp.add(i)));
                let acc = vfmaq_f32(d, lr, vsqrt2);
                vst1q_f32(dp.add(i), vfmaq_f32(acc, slr, vhalf));
                i += 4;
            }
        }
        while i < n {
            dst[i] += FRAC_1_SQRT_2 * (l[i] + r[i]) + c[i] + 0.5 * (sl[i] + sr[i]);
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        let n = dst.len().min(l.len()).min(r.len()).min(c.len()).min(sl.len()).min(sr.len());
        for i in 0..n {
            dst[i] += FRAC_1_SQRT_2 * (l[i] + r[i]) + c[i] + 0.5 * (sl[i] + sr[i]);
        }
    }
}

/// Mixes `src_channels` planar channels (stride `src_stride`, `count` frames) into `dst` planar channels
/// (stride `dst_stride`) using Web Audio "speakers" up-mixing and down-mixing rules, either overwriting (`accumulate == false`)
/// or adding (`accumulate == true`).
pub fn mix_speakers_planar(
    src: &[f32],
    src_stride: usize,
    src_channels: usize,
    dst: &mut [f32],
    dst_stride: usize,
    dst_channels: usize,
    count: usize,
    accumulate: bool,
) {
    if count == 0 || src_channels == 0 || dst_channels == 0 {
        return;
    }

    if !accumulate {
        for c in 0..dst_channels {
            dst[c * dst_stride..c * dst_stride + count].fill(0.0);
        }
    }

    if src_channels == dst_channels {
        for c in 0..dst_channels {
            let s = &src[c * src_stride..c * src_stride + count];
            let d = &mut dst[c * dst_stride..c * dst_stride + count];
            if accumulate {
                crate::dsp::simd::add_into_f32(d, s);
            } else {
                d.copy_from_slice(s);
            }
        }
        return;
    }

    match (src_channels, dst_channels) {
        // Up-mixing: 1 -> 2, 1 -> 4, 1 -> 6, 2 -> 4, 2 -> 6, 4 -> 6
        (1, 2) | (1, 4) => {
            let s0 = &src[..count];
            for c in 0..2 {
                let d = &mut dst[c * dst_stride..c * dst_stride + count];
                crate::dsp::simd::add_into_f32(d, s0);
            }
        }
        (1, 6) => {
            // Center channel = index 2
            let s0 = &src[..count];
            let d2 = &mut dst[2 * dst_stride..2 * dst_stride + count];
            crate::dsp::simd::add_into_f32(d2, s0);
        }
        (2, 4) | (2, 6) => {
            for c in 0..2 {
                let s = &src[c * src_stride..c * src_stride + count];
                let d = &mut dst[c * dst_stride..c * dst_stride + count];
                crate::dsp::simd::add_into_f32(d, s);
            }
        }
        (4, 6) => {
            for (sc, dc) in [(0, 0), (1, 1), (2, 4), (3, 5)] {
                let s = &src[sc * src_stride..sc * src_stride + count];
                let d = &mut dst[dc * dst_stride..dc * dst_stride + count];
                crate::dsp::simd::add_into_f32(d, s);
            }
        }
        // Down-mixing: 2 -> 1, 4 -> 1, 6 -> 1, 4 -> 2, 6 -> 2, 6 -> 4
        (2, 1) => {
            let s0 = &src[..count];
            let s1 = &src[src_stride..src_stride + count];
            add_scaled_sum2(&mut dst[..count], s0, s1, 0.5);
        }
        (4, 1) => {
            let s0 = &src[..count];
            let s1 = &src[src_stride..src_stride + count];
            let s2 = &src[2 * src_stride..2 * src_stride + count];
            let s3 = &src[3 * src_stride..3 * src_stride + count];
            add_scaled_sum4(&mut dst[..count], s0, s1, s2, s3, 0.25);
        }
        (6, 1) => {
            let l = &src[..count];
            let r = &src[src_stride..src_stride + count];
            let c = &src[2 * src_stride..2 * src_stride + count];
            let sl = &src[4 * src_stride..4 * src_stride + count];
            let sr = &src[5 * src_stride..5 * src_stride + count];
            add_surround_6to1(&mut dst[..count], l, r, c, sl, sr);
        }
        (4, 2) => {
            let l = &src[..count];
            let r = &src[src_stride..src_stride + count];
            let sl = &src[2 * src_stride..2 * src_stride + count];
            let sr = &src[3 * src_stride..3 * src_stride + count];
            add_scaled_sum2(&mut dst[..count], l, sl, 0.5);
            add_scaled_sum2(&mut dst[dst_stride..dst_stride + count], r, sr, 0.5);
        }
        (6, 2) => {
            let l = &src[..count];
            let r = &src[src_stride..src_stride + count];
            let c = &src[2 * src_stride..2 * src_stride + count];
            let sl = &src[4 * src_stride..4 * src_stride + count];
            let sr = &src[5 * src_stride..5 * src_stride + count];
            add_ch_plus_scaled_sum2(&mut dst[..count], l, c, sl, FRAC_1_SQRT_2);
            add_ch_plus_scaled_sum2(&mut dst[dst_stride..dst_stride + count], r, c, sr, FRAC_1_SQRT_2);
        }
        (6, 4) => {
            let l = &src[..count];
            let r = &src[src_stride..src_stride + count];
            let c = &src[2 * src_stride..2 * src_stride + count];
            let sl = &src[4 * src_stride..4 * src_stride + count];
            let sr = &src[5 * src_stride..5 * src_stride + count];
            add_ch_plus_scaled(&mut dst[..count], l, c, FRAC_1_SQRT_2);
            add_ch_plus_scaled(&mut dst[dst_stride..dst_stride + count], r, c, FRAC_1_SQRT_2);
            crate::dsp::simd::add_into_f32(&mut dst[2 * dst_stride..2 * dst_stride + count], sl);
            crate::dsp::simd::add_into_f32(&mut dst[3 * dst_stride..3 * dst_stride + count], sr);
        }
        // Discrete / arbitrary channel counts
        _ => {
            let copy_ch = src_channels.min(dst_channels);
            for c in 0..copy_ch {
                let s = &src[c * src_stride..c * src_stride + count];
                let d = &mut dst[c * dst_stride..c * dst_stride + count];
                crate::dsp::simd::add_into_f32(d, s);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn speaker_mixing_up_and_down() {
        let mut dst = vec![0.0f32; 4];
        // 4 -> 2
        let src4 = [1.0f32, 0.5, 0.25, 0.75];
        mix_speakers_planar(&src4, 1, 4, &mut dst, 1, 2, 1, false);
        assert!((dst[0] - 0.625).abs() < 1e-6);
        assert!((dst[1] - 0.625).abs() < 1e-6);

        // 1 -> 2
        let src1 = [0.4f32];
        mix_speakers_planar(&src1, 1, 1, &mut dst, 1, 2, 1, false);
        assert!((dst[0] - 0.4).abs() < 1e-6);
        assert!((dst[1] - 0.4).abs() < 1e-6);

        // 6 -> 1
        let src6 = [1.0f32, 1.0, 0.5, 0.9, 0.2, 0.4];
        mix_speakers_planar(&src6, 1, 6, &mut dst, 1, 1, 1, false);
        let expected = FRAC_1_SQRT_2 * 2.0 + 0.5 + 0.5 * 0.6;
        assert!((dst[0] - expected).abs() < 1e-6);
    }

    #[test]
    fn speaker_mixing_vector_lengths_match_scalar() {
        let count = 131;
        let stride = 136;
        for (sc, dc) in [(1, 2), (2, 1), (4, 1), (6, 1), (4, 2), (6, 2), (6, 4), (2, 2)] {
            let mut src = vec![0.0f32; sc * stride];
            for c in 0..sc {
                for i in 0..count {
                    src[c * stride + i] = ((i as f32) * 0.13 + (c as f32) * 0.7).sin() * 0.5;
                }
            }
            let mut dst = vec![0.0f32; dc * stride];
            for c in 0..dc {
                for i in 0..count {
                    dst[c * stride + i] = ((i as f32) * 0.09 - (c as f32) * 0.3).cos() * 0.2;
                }
            }
            let mut dst_ref = dst.clone();
            mix_speakers_planar(&src, stride, sc, &mut dst, stride, dc, count, true);

            // Compare against single-sample scalar invocations.
            for i in 0..count {
                let mut s_one = vec![0.0f32; sc];
                let mut d_one = vec![0.0f32; dc];
                for c in 0..sc {
                    s_one[c] = src[c * stride + i];
                }
                for c in 0..dc {
                    d_one[c] = dst_ref[c * stride + i];
                }
                mix_speakers_planar(&s_one, 1, sc, &mut d_one, 1, dc, 1, true);
                for c in 0..dc {
                    dst_ref[c * stride + i] = d_one[c];
                    assert!((dst[c * stride + i] - dst_ref[c * stride + i]).abs() < 1e-6, "sc={sc} dc={dc} c={c} i={i}");
                }
            }

            if (sc, dc) == (2, 1) {
                let mut a = vec![0.1f32; count];
                let mut b = a.clone();
                add_scaled_sum2(&mut a, &src[..count], &src[stride..stride + count], 0.5);
                add_scaled_sum2_scalar(&mut b, &src[..count], &src[stride..stride + count], 0.5);
                for (x, y) in a.iter().zip(b.iter()) {
                    assert!((x - y).abs() < 1e-6);
                }
            }
        }
    }
}
