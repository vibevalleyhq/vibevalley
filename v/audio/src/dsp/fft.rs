// fft.rs: pure-Rust radix-2 Cooley-Tukey complex and real FFT/IFFT plans (no external crates).

use std::f64::consts::PI;

#[repr(C)]
#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub struct Complex32 {
    pub re: f32,
    pub im: f32,
}

impl Complex32 {
    #[inline]
    pub const fn new(re: f32, im: f32) -> Self {
        Self { re, im }
    }

    #[inline]
    pub fn conj(self) -> Self {
        Self { re: self.re, im: -self.im }
    }

    #[inline]
    pub fn mul(self, rhs: Self) -> Self {
        Self {
            re: self.re * rhs.re - self.im * rhs.im,
            im: self.re * rhs.im + self.im * rhs.re,
        }
    }
}

#[repr(C)]
#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub struct Complex64 {
    pub re: f64,
    pub im: f64,
}

impl Complex64 {
    #[inline]
    pub const fn new(re: f64, im: f64) -> Self {
        Self { re, im }
    }

    #[inline]
    pub fn conj(self) -> Self {
        Self { re: self.re, im: -self.im }
    }

    #[inline]
    pub fn mul(self, rhs: Self) -> Self {
        Self {
            re: self.re * rhs.re - self.im * rhs.im,
            im: self.re * rhs.im + self.im * rhs.re,
        }
    }
}

/// Precomputed radix-2 Cooley-Tukey complex FFT plan (`f32`) with pre-reversed permutation and twiddles.
pub struct FftPlan32 {
    n: usize,
    bit_rev: Vec<usize>,
    twiddles_fwd: Vec<Complex32>,
    twiddles_inv: Vec<Complex32>,
}

impl FftPlan32 {
    pub fn new(n: usize) -> Self {
        assert!(n.is_power_of_two() && n >= 1, "FFT size must be a power of 2");
        let log2n = n.trailing_zeros() as usize;
        let mut bit_rev = vec![0usize; n];
        for (i, slot) in bit_rev.iter_mut().enumerate() {
            let mut x = i;
            let mut r = 0usize;
            for _ in 0..log2n {
                r = (r << 1) | (x & 1);
                x >>= 1;
            }
            *slot = r;
        }
        // Store twiddles packed per stage: stage len `half` starts at offset `half`.
        let mut twiddles_fwd = vec![Complex32::default(); n];
        let mut twiddles_inv = vec![Complex32::default(); n];
        let mut half = 1;
        while half < n {
            let step = PI / (half as f64);
            for k in 0..half {
                let angle = (k as f64) * step;
                let (s, c) = angle.sin_cos();
                twiddles_fwd[half + k] = Complex32::new(c as f32, (-s) as f32);
                twiddles_inv[half + k] = Complex32::new(c as f32, s as f32);
            }
            half <<= 1;
        }
        Self {
            n,
            bit_rev,
            twiddles_fwd,
            twiddles_inv,
        }
    }

    #[inline]
    pub fn len(&self) -> usize {
        self.n
    }

    pub fn forward(&self, buf: &mut [Complex32]) {
        self.transform(buf, &self.twiddles_fwd);
    }

    pub fn inverse_unscaled(&self, buf: &mut [Complex32]) {
        self.transform(buf, &self.twiddles_inv);
    }

    pub fn inverse(&self, buf: &mut [Complex32]) {
        self.transform(buf, &self.twiddles_inv);
        let scale = 1.0f32 / (self.n as f32);
        Self::scale_complex(buf, scale);
    }

    #[inline]
    fn scale_complex(buf: &mut [Complex32], scale: f32) {
        #[cfg(target_arch = "aarch64")]
        {
            use core::arch::aarch64::*;
            let floats = buf.len() * 2;
            let ptr = buf.as_mut_ptr() as *mut f32;
            let mut i = 0usize;
            unsafe {
                let vs = vdupq_n_f32(scale);
                while i + 8 <= floats {
                    let v0 = vld1q_f32(ptr.add(i));
                    let v1 = vld1q_f32(ptr.add(i + 4));
                    vst1q_f32(ptr.add(i), vmulq_f32(v0, vs));
                    vst1q_f32(ptr.add(i + 4), vmulq_f32(v1, vs));
                    i += 8;
                }
                while i + 4 <= floats {
                    let v = vld1q_f32(ptr.add(i));
                    vst1q_f32(ptr.add(i), vmulq_f32(v, vs));
                    i += 4;
                }
            }
            while i < floats {
                unsafe {
                    *ptr.add(i) *= scale;
                }
                i += 1;
            }
        }
        #[cfg(not(target_arch = "aarch64"))]
        {
            for x in buf.iter_mut() {
                x.re *= scale;
                x.im *= scale;
            }
        }
    }

    #[cfg(any(not(target_arch = "aarch64"), test))]
    fn transform_scalar(&self, buf: &mut [Complex32], twiddles: &[Complex32]) {
        debug_assert_eq!(buf.len(), self.n);
        let n = self.n;
        for (i, &j) in self.bit_rev.iter().enumerate() {
            if i < j {
                buf.swap(i, j);
            }
        }
        let mut half = 1;
        while half < n {
            let step = half << 1;
            let tw = &twiddles[half..step];
            let mut start = 0;
            while start < n {
                for k in 0..half {
                    let i0 = start + k;
                    let i1 = i0 + half;
                    let a = buf[i0];
                    let b = buf[i1].mul(tw[k]);
                    buf[i0] = Complex32::new(a.re + b.re, a.im + b.im);
                    buf[i1] = Complex32::new(a.re - b.re, a.im - b.im);
                }
                start += step;
            }
            half = step;
        }
    }

    fn transform(&self, buf: &mut [Complex32], twiddles: &[Complex32]) {
        #[cfg(target_arch = "aarch64")]
        {
            use core::arch::aarch64::*;
            debug_assert_eq!(buf.len(), self.n);
            let n = self.n;
            for (i, &j) in self.bit_rev.iter().enumerate() {
                if i < j {
                    buf.swap(i, j);
                }
            }
            if n < 2 {
                return;
            }
            // Stage half = 1: tw[0] = (1, 0), so no complex multiply needed.
            let mut start = 0;
            while start < n {
                let a = buf[start];
                let b = buf[start + 1];
                buf[start] = Complex32::new(a.re + b.re, a.im + b.im);
                buf[start + 1] = Complex32::new(a.re - b.re, a.im - b.im);
                start += 2;
            }
            let mut half = 2;
            while half < 4 && half < n {
                let step = half << 1;
                let tw = &twiddles[half..step];
                let mut start = 0;
                while start < n {
                    for k in 0..half {
                        let i0 = start + k;
                        let i1 = i0 + half;
                        let a = buf[i0];
                        let b = buf[i1].mul(tw[k]);
                        buf[i0] = Complex32::new(a.re + b.re, a.im + b.im);
                        buf[i1] = Complex32::new(a.re - b.re, a.im - b.im);
                    }
                    start += step;
                }
                half = step;
            }
            let buf_ptr = buf.as_mut_ptr();
            while half < n {
                let step = half << 1;
                let tw_ptr = unsafe { twiddles.as_ptr().add(half) };
                debug_assert!(half >= 4 && half.is_multiple_of(4));
                let mut start = 0;
                while start < n {
                    let mut k = 0;
                    unsafe {
                        while k < half {
                            let i0 = start + k;
                            let i1 = i0 + half;
                            let a = vld2q_f32(buf_ptr.add(i0) as *const f32);
                            let b = vld2q_f32(buf_ptr.add(i1) as *const f32);
                            let w = vld2q_f32(tw_ptr.add(k) as *const f32);
                            let prod_re = vfmsq_f32(vmulq_f32(b.0, w.0), b.1, w.1);
                            let prod_im = vfmaq_f32(vmulq_f32(b.0, w.1), b.1, w.0);
                            let out0_re = vaddq_f32(a.0, prod_re);
                            let out0_im = vaddq_f32(a.1, prod_im);
                            let out1_re = vsubq_f32(a.0, prod_re);
                            let out1_im = vsubq_f32(a.1, prod_im);
                            vst2q_f32(buf_ptr.add(i0) as *mut f32, float32x4x2_t(out0_re, out0_im));
                            vst2q_f32(buf_ptr.add(i1) as *mut f32, float32x4x2_t(out1_re, out1_im));
                            k += 4;
                        }
                    }
                    start += step;
                }
                half = step;
            }
        }
        #[cfg(not(target_arch = "aarch64"))]
        {
            self.transform_scalar(buf, twiddles);
        }
    }
}

/// Precomputed radix-2 Cooley-Tukey complex FFT plan (`f64`).
pub struct FftPlan64 {
    n: usize,
    bit_rev: Vec<usize>,
    twiddles_fwd: Vec<Complex64>,
    twiddles_inv: Vec<Complex64>,
}

impl FftPlan64 {
    pub fn new(n: usize) -> Self {
        assert!(n.is_power_of_two() && n >= 1, "FFT size must be a power of 2");
        let log2n = n.trailing_zeros() as usize;
        let mut bit_rev = vec![0usize; n];
        for (i, slot) in bit_rev.iter_mut().enumerate() {
            let mut x = i;
            let mut r = 0usize;
            for _ in 0..log2n {
                r = (r << 1) | (x & 1);
                x >>= 1;
            }
            *slot = r;
        }
        let mut twiddles_fwd = vec![Complex64::default(); n];
        let mut twiddles_inv = vec![Complex64::default(); n];
        let mut half = 1;
        while half < n {
            let step = PI / (half as f64);
            for k in 0..half {
                let angle = (k as f64) * step;
                let (s, c) = angle.sin_cos();
                twiddles_fwd[half + k] = Complex64::new(c, -s);
                twiddles_inv[half + k] = Complex64::new(c, s);
            }
            half <<= 1;
        }
        Self {
            n,
            bit_rev,
            twiddles_fwd,
            twiddles_inv,
        }
    }

    pub fn forward(&self, buf: &mut [Complex64]) {
        self.transform(buf, &self.twiddles_fwd);
    }

    pub fn inverse(&self, buf: &mut [Complex64]) {
        self.transform(buf, &self.twiddles_inv);
        let scale = 1.0 / (self.n as f64);
        for x in buf.iter_mut() {
            x.re *= scale;
            x.im *= scale;
        }
    }

    fn transform(&self, buf: &mut [Complex64], twiddles: &[Complex64]) {
        debug_assert_eq!(buf.len(), self.n);
        let n = self.n;
        for (i, &j) in self.bit_rev.iter().enumerate() {
            if i < j {
                buf.swap(i, j);
            }
        }
        let mut half = 1;
        while half < n {
            let step = half << 1;
            let tw = &twiddles[half..step];
            let mut start = 0;
            while start < n {
                for k in 0..half {
                    let i0 = start + k;
                    let i1 = i0 + half;
                    let a = buf[i0];
                    let b = buf[i1].mul(tw[k]);
                    buf[i0] = Complex64::new(a.re + b.re, a.im + b.im);
                    buf[i1] = Complex64::new(a.re - b.re, a.im - b.im);
                }
                start += step;
            }
            half = step;
        }
    }
}

/// Real-to-complex / complex-to-real FFT plan (`f32`) of size `N` using an `N/2`-point complex FFT.
/// Forward produces `N/2 + 1` bins (`X[0..=N/2]`) matching exact DFT `sum_{n=0}^{N-1} x[n] e^{-j 2*pi*k*n/N}`.
/// Inverse consumes `N/2 + 1` bins and writes `N` real samples scaled by `1/N`.
pub struct RealFftPlan32 {
    n: usize,
    half: usize,
    cfft: FftPlan32,
    tw_fwd: Vec<Complex32>,
    tw_inv: Vec<Complex32>,
}

impl RealFftPlan32 {
    pub fn new(n: usize) -> Self {
        assert!(n.is_power_of_two() && n >= 4, "RealFFT size must be power of 2 >= 4");
        let half = n / 2;
        let cfft = FftPlan32::new(half);
        let mut tw_fwd = Vec::with_capacity(half);
        let mut tw_inv = Vec::with_capacity(half);
        let step = 2.0 * PI / (n as f64);
        for k in 0..half {
            let (s, c) = ((k as f64) * step).sin_cos();
            tw_fwd.push(Complex32::new(c as f32, (-s) as f32));
            tw_inv.push(Complex32::new(c as f32, s as f32));
        }
        Self { n, half, cfft, tw_fwd, tw_inv }
    }

    #[inline]
    pub fn len(&self) -> usize {
        self.n
    }

    #[inline]
    pub fn half_len(&self) -> usize {
        self.half
    }

    /// Forward real FFT: `input.len() == N`, `scratch.len() == N/2`, `out_bins.len() == N/2 + 1`.
    pub fn forward(&self, input: &[f32], scratch: &mut [Complex32], out_bins: &mut [Complex32]) {
        let m = self.half;
        debug_assert_eq!(input.len(), self.n);
        debug_assert_eq!(scratch.len(), m);
        debug_assert_eq!(out_bins.len(), m + 1);

        for (k, dst) in scratch.iter_mut().enumerate() {
            *dst = Complex32::new(input[2 * k], input[2 * k + 1]);
        }
        self.cfft.forward(scratch);

        let z0 = scratch[0];
        out_bins[0] = Complex32::new(z0.re + z0.im, 0.0);
        out_bins[m] = Complex32::new(z0.re - z0.im, 0.0);

        let quarter = m / 2;
        for k in 1..quarter {
            let mk = m - k;
            let zk = scratch[k];
            let zmk = scratch[mk].conj();
            let fe = Complex32::new(0.5 * (zk.re + zmk.re), 0.5 * (zk.im + zmk.im));
            let fo = Complex32::new(0.5 * (zk.im - zmk.im), -0.5 * (zk.re - zmk.re));
            let rot = fo.mul(self.tw_fwd[k]);
            out_bins[k] = Complex32::new(fe.re + rot.re, fe.im + rot.im);

            let fe_mk = fe.conj();
            let rot_mk = fo.conj().mul(self.tw_fwd[mk]);
            out_bins[mk] = Complex32::new(fe_mk.re + rot_mk.re, fe_mk.im + rot_mk.im);
        }
        let zq = scratch[quarter];
        out_bins[quarter] = Complex32::new(zq.re, -zq.im);
    }

    /// Inverse real FFT: `in_bins.len() == N/2 + 1`, `scratch.len() == N/2`, `output.len() == N`.
    pub fn inverse(&self, in_bins: &[Complex32], scratch: &mut [Complex32], output: &mut [f32]) {
        let m = self.half;
        debug_assert_eq!(in_bins.len(), m + 1);
        debug_assert_eq!(scratch.len(), m);
        debug_assert_eq!(output.len(), self.n);

        let x0 = in_bins[0].re;
        let xm = in_bins[m].re;
        scratch[0] = Complex32::new(0.5 * (x0 + xm), 0.5 * (x0 - xm));

        let quarter = m / 2;
        for k in 1..quarter {
            let mk = m - k;
            let xk = in_bins[k];
            let xmk_c = in_bins[mk].conj();
            let fe = Complex32::new(0.5 * (xk.re + xmk_c.re), 0.5 * (xk.im + xmk_c.im));
            let diff = Complex32::new(0.5 * (xk.re - xmk_c.re), 0.5 * (xk.im - xmk_c.im));
            let fo = diff.mul(self.tw_inv[k]);
            // Z[k] = Fe + j * Fo, Z[M-k] = Fe.conj() + j * Fo.conj()
            scratch[k] = Complex32::new(fe.re - fo.im, fe.im + fo.re);
            scratch[mk] = Complex32::new(fe.re + fo.im, -fe.im + fo.re);
        }
        let xq = in_bins[quarter];
        scratch[quarter] = Complex32::new(xq.re, -xq.im);

        self.cfft.inverse(scratch);
        for (k, &z) in scratch.iter().enumerate() {
            output[2 * k] = z.re;
            output[2 * k + 1] = z.im;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn real_fft32_roundtrip_and_dft_parity() {
        let n = 64;
        let plan = RealFftPlan32::new(n);
        let mut input = vec![0.0f32; n];
        for (i, x) in input.iter_mut().enumerate() {
            *x = (0.37 * i as f32).sin() + 0.5 * (0.19 * i as f32).cos();
        }
        let mut scratch = vec![Complex32::default(); n / 2];
        let mut bins = vec![Complex32::default(); n / 2 + 1];
        plan.forward(&input, &mut scratch, &mut bins);

        // Verify against brute-force DFT on every bin 0..=n/2.
        for (k, actual) in bins.iter().enumerate() {
            let mut re = 0.0f64;
            let mut im = 0.0f64;
            for (idx, &x) in input.iter().enumerate() {
                let angle = -2.0 * PI * (k as f64) * (idx as f64) / (n as f64);
                re += (x as f64) * angle.cos();
                im += (x as f64) * angle.sin();
            }
            assert!(
                (actual.re as f64 - re).abs() < 1e-4 && (actual.im as f64 - im).abs() < 1e-4,
                "bin {k} mismatch: got ({}, {}), expected ({re}, {im})",
                actual.re,
                actual.im
            );
        }

        let mut recovered = vec![0.0f32; n];
        plan.inverse(&bins, &mut scratch, &mut recovered);
        for (i, (&a, &b)) in input.iter().zip(recovered.iter()).enumerate() {
            assert!((a - b).abs() < 1e-5, "roundtrip sample {i}: {a} vs {b}");
        }
    }

    #[test]
    fn fft64_roundtrip() {
        let n = 128;
        let plan = FftPlan64::new(n);
        let orig: Vec<Complex64> = (0..n).map(|i| Complex64::new((i as f64 * 0.2).sin(), (i as f64 * 0.13).cos())).collect();
        let mut buf = orig.clone();
        plan.forward(&mut buf);
        plan.inverse(&mut buf);
        for (a, b) in orig.iter().zip(buf.iter()) {
            assert!((a.re - b.re).abs() < 1e-12 && (a.im - b.im).abs() < 1e-12);
        }
    }

    #[cfg(target_arch = "aarch64")]
    #[test]
    fn fft32_neon_matches_scalar_within_1e5() {
        for n in [8usize, 16, 64, 256, 2048, 4096] {
            let plan = FftPlan32::new(n);
            let orig: Vec<Complex32> = (0..n).map(|i| Complex32::new((i as f32 * 0.23).sin(), (i as f32 * 0.17).cos())).collect();

            let mut fwd_neon = orig.clone();
            let mut fwd_scalar = orig.clone();
            plan.forward(&mut fwd_neon);
            plan.transform_scalar(&mut fwd_scalar, &plan.twiddles_fwd);

            let mut max_fwd_norm = 0.0f32;
            let norm = 1.0f32 / (n as f32);
            for (a, b) in fwd_neon.iter().zip(fwd_scalar.iter()) {
                max_fwd_norm = max_fwd_norm.max((a.re - b.re).abs() * norm).max((a.im - b.im).abs() * norm);
            }
            assert!(max_fwd_norm < 1e-6, "n={n} max_fwd_norm={max_fwd_norm}");

            let mut inv_neon = fwd_neon.clone();
            let mut inv_scalar = fwd_scalar.clone();
            plan.inverse(&mut inv_neon);
            plan.transform_scalar(&mut inv_scalar, &plan.twiddles_inv);
            let scale = 1.0f32 / (n as f32);
            for x in &mut inv_scalar {
                x.re *= scale;
                x.im *= scale;
            }

            let mut max_inv = 0.0f32;
            for (a, b) in inv_neon.iter().zip(inv_scalar.iter()) {
                max_inv = max_inv.max((a.re - b.re).abs()).max((a.im - b.im).abs());
            }
            assert!(max_inv < 1e-5, "n={n} max_inv={max_inv}");
        }
    }

    #[test]
    #[ignore = "manual release benchmark: cargo test --release -p dolly-audio-dsp -- --ignored --nocapture"]
    fn bench_fft32_simd_vs_scalar() {
        use std::hint::black_box;
        use std::time::Instant;

        let n = 4096usize;
        let plan = FftPlan32::new(n);
        let orig: Vec<Complex32> = (0..n).map(|i| Complex32::new((i as f32 * 0.23).sin(), (i as f32 * 0.17).cos())).collect();
        let mut buf = orig.clone();
        let iters = 2000usize;

        let t0 = Instant::now();
        for _ in 0..iters {
            buf.copy_from_slice(&orig);
            plan.transform_scalar(black_box(&mut buf), &plan.twiddles_fwd);
        }
        let scalar_s = t0.elapsed().as_secs_f64();

        let t1 = Instant::now();
        for _ in 0..iters {
            buf.copy_from_slice(&orig);
            plan.forward(black_box(&mut buf));
        }
        let neon_s = t1.elapsed().as_secs_f64();

        eprintln!(
            "FFT4096 ({iters}x): scalar={:.3} ms, neon={:.3} ms ({:.2}x)",
            scalar_s * 1e3,
            neon_s * 1e3,
            scalar_s / neon_s
        );
    }
}
