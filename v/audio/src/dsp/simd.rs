/// Shared NEON vector primitives with scalar fallbacks for non-aarch64 targets and parity tests.
#[cfg(any(not(target_arch = "aarch64"), test))]
#[inline]
pub(crate) fn peak_abs_f32_scalar(xs: &[f32]) -> f32 {
    let mut peak = 0.0f32;
    for &x in xs {
        peak = peak.max(x.abs());
    }
    peak
}

#[inline]
pub(crate) fn peak_abs_f32(xs: &[f32]) -> f32 {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let len = xs.len();
        let ptr = xs.as_ptr();
        let mut i = 0usize;
        let mut peak = unsafe {
            let mut v0 = vdupq_n_f32(0.0);
            let mut v1 = vdupq_n_f32(0.0);
            while i + 8 <= len {
                v0 = vmaxq_f32(v0, vabsq_f32(vld1q_f32(ptr.add(i))));
                v1 = vmaxq_f32(v1, vabsq_f32(vld1q_f32(ptr.add(i + 4))));
                i += 8;
            }
            v0 = vmaxq_f32(v0, v1);
            while i + 4 <= len {
                v0 = vmaxq_f32(v0, vabsq_f32(vld1q_f32(ptr.add(i))));
                i += 4;
            }
            vmaxvq_f32(v0)
        };
        while i < len {
            peak = peak.max(xs[i].abs());
            i += 1;
        }
        peak
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        peak_abs_f32_scalar(xs)
    }
}

#[cfg(any(not(target_arch = "aarch64"), test))]
#[inline]
pub(crate) fn peak_abs_stereo_f32_scalar(left: &[f32], right: &[f32]) -> f32 {
    let len = left.len().min(right.len());
    let mut peak = 0.0f32;
    for i in 0..len {
        peak = peak.max(left[i].abs()).max(right[i].abs());
    }
    peak
}

#[inline]
pub(crate) fn peak_abs_stereo_f32(left: &[f32], right: &[f32]) -> f32 {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let len = left.len().min(right.len());
        let lp = left.as_ptr();
        let rp = right.as_ptr();
        let mut i = 0usize;
        let mut peak = unsafe {
            let mut v0 = vdupq_n_f32(0.0);
            let mut v1 = vdupq_n_f32(0.0);
            while i + 8 <= len {
                let l0 = vabsq_f32(vld1q_f32(lp.add(i)));
                let r0 = vabsq_f32(vld1q_f32(rp.add(i)));
                let l1 = vabsq_f32(vld1q_f32(lp.add(i + 4)));
                let r1 = vabsq_f32(vld1q_f32(rp.add(i + 4)));
                v0 = vmaxq_f32(v0, vmaxq_f32(l0, r0));
                v1 = vmaxq_f32(v1, vmaxq_f32(l1, r1));
                i += 8;
            }
            v0 = vmaxq_f32(v0, v1);
            while i + 4 <= len {
                let l = vabsq_f32(vld1q_f32(lp.add(i)));
                let r = vabsq_f32(vld1q_f32(rp.add(i)));
                v0 = vmaxq_f32(v0, vmaxq_f32(l, r));
                i += 4;
            }
            vmaxvq_f32(v0)
        };
        while i < len {
            peak = peak.max(left[i].abs()).max(right[i].abs());
            i += 1;
        }
        peak
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        peak_abs_stereo_f32_scalar(left, right)
    }
}

#[cfg(any(not(target_arch = "aarch64"), test))]
#[inline]
pub(crate) fn add_into_f32_scalar(dst: &mut [f32], src: &[f32]) {
    let len = dst.len().min(src.len());
    for i in 0..len {
        dst[i] += src[i];
    }
}

#[inline]
pub(crate) fn add_into_f32(dst: &mut [f32], src: &[f32]) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let len = dst.len().min(src.len());
        let dp = dst.as_mut_ptr();
        let sp = src.as_ptr();
        let mut i = 0usize;
        unsafe {
            while i + 8 <= len {
                let d0 = vld1q_f32(dp.add(i));
                let s0 = vld1q_f32(sp.add(i));
                let d1 = vld1q_f32(dp.add(i + 4));
                let s1 = vld1q_f32(sp.add(i + 4));
                vst1q_f32(dp.add(i), vaddq_f32(d0, s0));
                vst1q_f32(dp.add(i + 4), vaddq_f32(d1, s1));
                i += 8;
            }
            while i + 4 <= len {
                let d = vld1q_f32(dp.add(i));
                let s = vld1q_f32(sp.add(i));
                vst1q_f32(dp.add(i), vaddq_f32(d, s));
                i += 4;
            }
        }
        while i < len {
            dst[i] += src[i];
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        add_into_f32_scalar(dst, src);
    }
}

#[cfg(any(not(target_arch = "aarch64"), test))]
#[inline]
pub(crate) fn mul_add_into_f32_scalar(dst: &mut [f32], src: &[f32], gain: f32) {
    let len = dst.len().min(src.len());
    for i in 0..len {
        dst[i] += src[i] * gain;
    }
}

#[inline]
pub(crate) fn mul_add_into_f32(dst: &mut [f32], src: &[f32], gain: f32) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let len = dst.len().min(src.len());
        let dp = dst.as_mut_ptr();
        let sp = src.as_ptr();
        let mut i = 0usize;
        unsafe {
            let vg = vdupq_n_f32(gain);
            while i + 8 <= len {
                let d0 = vld1q_f32(dp.add(i));
                let s0 = vld1q_f32(sp.add(i));
                let d1 = vld1q_f32(dp.add(i + 4));
                let s1 = vld1q_f32(sp.add(i + 4));
                vst1q_f32(dp.add(i), vfmaq_f32(d0, s0, vg));
                vst1q_f32(dp.add(i + 4), vfmaq_f32(d1, s1, vg));
                i += 8;
            }
            while i + 4 <= len {
                let d = vld1q_f32(dp.add(i));
                let s = vld1q_f32(sp.add(i));
                vst1q_f32(dp.add(i), vfmaq_f32(d, s, vg));
                i += 4;
            }
        }
        while i < len {
            dst[i] += src[i] * gain;
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        mul_add_into_f32_scalar(dst, src, gain);
    }
}

#[cfg(any(not(target_arch = "aarch64"), test))]
#[inline]
pub(crate) fn add_arrays_into_f32_scalar(dst: &mut [f32], a: &[f32], b: &[f32]) {
    let len = dst.len().min(a.len()).min(b.len());
    for i in 0..len {
        dst[i] = a[i] + b[i];
    }
}

#[inline]
pub(crate) fn add_arrays_into_f32(dst: &mut [f32], a: &[f32], b: &[f32]) {
    #[cfg(target_arch = "aarch64")]
    {
        use core::arch::aarch64::*;
        let len = dst.len().min(a.len()).min(b.len());
        let dp = dst.as_mut_ptr();
        let ap = a.as_ptr();
        let bp = b.as_ptr();
        let mut i = 0usize;
        unsafe {
            while i + 8 <= len {
                let a0 = vld1q_f32(ap.add(i));
                let b0 = vld1q_f32(bp.add(i));
                let a1 = vld1q_f32(ap.add(i + 4));
                let b1 = vld1q_f32(bp.add(i + 4));
                vst1q_f32(dp.add(i), vaddq_f32(a0, b0));
                vst1q_f32(dp.add(i + 4), vaddq_f32(a1, b1));
                i += 8;
            }
            while i + 4 <= len {
                let a0 = vld1q_f32(ap.add(i));
                let b0 = vld1q_f32(bp.add(i));
                vst1q_f32(dp.add(i), vaddq_f32(a0, b0));
                i += 4;
            }
        }
        while i < len {
            dst[i] = a[i] + b[i];
            i += 1;
        }
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        add_arrays_into_f32_scalar(dst, a, b);
    }
}

#[cfg(test)]
mod simd_tests {
    use super as simd;

    #[test]
    fn simd_slice_helpers_match_scalar_across_lengths() {
        for len in [0usize, 1, 3, 4, 7, 8, 15, 1025] {
            let a: Vec<f32> = (0..len).map(|i| ((i as f32) * 0.37).sin() * 2.5 - 0.1).collect();
            let b: Vec<f32> = (0..len).map(|i| ((i as f32) * 0.19).cos() * 1.7 + 0.3).collect();

            assert_eq!(simd::peak_abs_f32(&a), simd::peak_abs_f32_scalar(&a));
            assert_eq!(simd::peak_abs_stereo_f32(&a, &b), simd::peak_abs_stereo_f32_scalar(&a, &b));

            let mut d_simd = a.clone();
            let mut d_scalar = a.clone();
            simd::add_into_f32(&mut d_simd, &b);
            simd::add_into_f32_scalar(&mut d_scalar, &b);
            for (x, y) in d_simd.iter().zip(d_scalar.iter()) {
                assert!((x - y).abs() < 1e-6);
            }

            let mut m_simd = a.clone();
            let mut m_scalar = a.clone();
            simd::mul_add_into_f32(&mut m_simd, &b, 0.73);
            simd::mul_add_into_f32_scalar(&mut m_scalar, &b, 0.73);
            for (x, y) in m_simd.iter().zip(m_scalar.iter()) {
                assert!((x - y).abs() < 1e-6);
            }

            let mut s_simd = vec![0.0f32; len];
            let mut s_scalar = vec![0.0f32; len];
            simd::add_arrays_into_f32(&mut s_simd, &a, &b);
            simd::add_arrays_into_f32_scalar(&mut s_scalar, &a, &b);
            assert_eq!(s_simd, s_scalar);
        }
    }
}
