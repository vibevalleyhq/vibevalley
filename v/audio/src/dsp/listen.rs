//! STFT, Hann windowing, spectral flux onset detection, and spectrogram rendering for `dolly listen`.

use std::f64::consts::PI;

use crate::dsp::fft::{Complex32, RealFftPlan32};

/// Periodic (denormalized) Hann window of length `n`: `0.5 * (1 - cos(2*pi*k/n))`.
/// Matches `vDSP.window(ofType: Float.self, usingSequence: .hanningDenormalized, count: n, isHalfWindow: false)`.
pub fn hann_window(n: usize) -> Vec<f32> {
    if n == 0 {
        return Vec::new();
    }
    let step = 2.0 * PI / (n as f64);
    (0..n).map(|k| (0.5 * (1.0 - ((k as f64) * step).cos())) as f32).collect()
}

/// Spectral-flux onset detection matching `Listen.swift`'s `detectOnsets`.
pub fn detect_onsets(mono: &[f32], sample_rate: f64) -> Vec<f64> {
    let n = 1024usize;
    let half = n / 2;
    if mono.len() <= n || sample_rate <= 0.0 {
        return Vec::new();
    }
    let hop = (sample_rate / 200.0) as usize;
    if hop == 0 {
        return Vec::new();
    }
    let fft = RealFftPlan32::new(n);
    let window = hann_window(n);
    let mut frame = vec![0.0f32; n];
    let mut scratch = vec![Complex32::default(); half];
    let mut bins = vec![Complex32::default(); half + 1];
    let mut previous = vec![0.0f32; half];
    let mut flux = Vec::new();
    let mut levels = Vec::new();

    let mut i = 0usize;
    while i + n <= mono.len() {
        let mut energy = 0.0f32;
        for j in 0..n {
            let v = mono[i + j] * window[j];
            frame[j] = v;
            energy += v * v;
        }
        energy /= n as f32;
        fft.forward(&frame, &mut scratch, &mut bins);

        let mut f = 0.0f32;
        for b in 1..half {
            // vDSP_fft_zrip magnitudes are twice the exact DFT magnitudes.
            let mag = 2.0f32 * bins[b].re.hypot(bins[b].im);
            let m = mag.ln_1p();
            f += (m - previous[b]).max(0.0);
            previous[b] = m;
        }
        flux.push(f);
        levels.push(10.0 * (energy as f64).max(1e-12).log10());
        i += hop;
    }

    if flux.is_empty() {
        return Vec::new();
    }

    let max_level = levels.iter().copied().fold(f64::NEG_INFINITY, f64::max);
    let gate = max_level - 45.0;
    let loud: Vec<bool> = levels.iter().map(|&l| l > gate).collect();

    let mut sorted_flux = flux.clone();
    sorted_flux.sort_by(f32::total_cmp);
    let floor = sorted_flux[((sorted_flux.len() - 1) as f64 * 0.95) as usize] * 0.02;

    let mut times = Vec::new();
    let mut last = -1.0f64;
    let mut around = Vec::with_capacity(41);
    for k in 0..flux.len() {
        let loud_end = (k + 3).min(loud.len() - 1);
        if !loud[k..=loud_end].contains(&true) {
            continue;
        }
        let near_start = k.saturating_sub(3);
        let near_end = (k + 3).min(flux.len() - 1);
        let near_max = flux[near_start..=near_end].iter().copied().fold(f32::NEG_INFINITY, f32::max);
        if flux[k] != near_max {
            continue;
        }
        let around_start = k.saturating_sub(20);
        let around_end = (k + 20).min(flux.len() - 1);
        around.clear();
        around.extend_from_slice(&flux[around_start..=around_end]);
        around.sort_by(f32::total_cmp);
        let median = around[around.len() / 2];
        let t = ((k * hop) as f64 + (n as f64) / 2.0) / sample_rate;
        if flux[k] > median * 1.5 + floor && t - last >= 0.03 {
            times.push(t);
            last = t;
        }
    }
    times
}

/// Colour ramp from 0..=1: black, violet, red, yellow, white.
#[inline]
pub fn intensity_rgb(x: f64) -> [u8; 3] {
    const STOPS: [[f64; 3]; 5] = [[0.0, 0.0, 0.0], [0.35, 0.05, 0.55], [0.85, 0.1, 0.2], [1.0, 0.8, 0.1], [1.0, 1.0, 1.0]];
    let t = x * ((STOPS.len() - 1) as f64);
    let i = (STOPS.len() - 2).min((t as isize).max(0) as usize);
    let f = t - (i as f64);
    let mix = |a: f64, b: f64| -> u8 { ((a + (b - a) * f) * 255.0).max(0.0).min(255.0) as u8 };
    [
        mix(STOPS[i][0], STOPS[i + 1][0]),
        mix(STOPS[i][1], STOPS[i + 1][1]),
        mix(STOPS[i][2], STOPS[i + 1][2]),
    ]
}

/// Renders the master spectrogram as tightly packed RGBA8 pixels (`width * height * 4`).
#[allow(clippy::too_many_arguments)]
pub fn spectrogram_rgba(left: &[f32], right: &[f32], sample_rate: f64, from: f64, to: f64, width: usize, height: usize) -> Option<Vec<u8>> {
    let count = left.len().min(right.len());
    if width == 0 || height == 0 || sample_rate <= 0.0 {
        return None;
    }
    let a = ((from * sample_rate) as isize).max(0) as usize;
    let b = ((to * sample_rate) as isize).max(0).min(count as isize) as usize;
    if b <= a {
        return None;
    }
    let mono: Vec<f32> = (a..b).map(|i| 0.5 * left[i] + 0.5 * right[i]).collect();

    let n = 4096usize;
    let half = n / 2;
    let fft = RealFftPlan32::new(n);
    let window = hann_window(n);
    let scale = 2.0f32 / window.iter().sum::<f32>();

    let denom = height.saturating_sub(1).max(1) as f64;
    let rows: Vec<f64> = (0..height)
        .map(|r| {
            let f = 20.0 * 1000.0_f64.powf(((height - 1 - r) as f64) / denom);
            f / sample_rate * (n as f64)
        })
        .collect();

    let mut frame = vec![0.0f32; n];
    let mut scratch = vec![Complex32::default(); half];
    let mut bins = vec![Complex32::default(); half + 1];
    let mut mags = vec![0.0f32; half];
    let mut pixels = vec![0u8; width * height * 4];

    for col in 0..width {
        let centre = (mono.len() * col / width + mono.len() / (2 * width)) as isize;
        for i in 0..n {
            let j = centre - (half as isize) + (i as isize);
            frame[i] = if j >= 0 && (j as usize) < mono.len() {
                mono[j as usize] * window[i]
            } else {
                0.0
            };
        }
        fft.forward(&frame, &mut scratch, &mut bins);
        for (dst, &bin) in mags.iter_mut().zip(&bins[..half]) {
            *dst = bin.re.hypot(bin.im);
        }
        for (r, &bin) in rows.iter().enumerate() {
            let k = (bin.round() as isize).max(1).min((half - 1) as isize) as usize;
            let m = mags[k].max(mags[(k - 1).max(1)]).max(mags[(k + 1).min(half - 1)]) * scale;
            let level = ((20.0 * (m.max(1e-9) as f64).log10() + 100.0) / 100.0).max(0.0).min(1.0);
            let [red, green, blue] = intensity_rgb(level);
            let o = (r * width + col) * 4;
            pixels[o] = red;
            pixels[o + 1] = green;
            pixels[o + 2] = blue;
            pixels[o + 3] = 255;
        }
    }

    Some(pixels)
}

pub mod ffi {
    use std::ffi::c_void;
    use std::ptr;
    use std::slice;

    use super::{detect_onsets, spectrogram_rgba};

    struct OwnedOnsets {
        times: Vec<f64>,
    }

    #[repr(C)]
    pub struct DollyAudioOnsets {
        pub ptr: *const f64,
        pub len: usize,
        pub owner: *mut c_void,
    }

    struct OwnedSpectrogram {
        pixels: Vec<u8>,
    }

    #[repr(C)]
    pub struct DollyAudioSpectrogram {
        pub pixels_ptr: *const u8,
        pub pixels_len: usize,
        pub width: usize,
        pub height: usize,
        pub owner: *mut c_void,
    }

    /// # Safety
    /// `mono_ptr` must be valid for `mono_len` `f32` values (or null when `mono_len == 0`).
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_audio_listen_detect_onsets(mono_ptr: *const f32, mono_len: usize, sample_rate: f64) -> DollyAudioOnsets {
        let mono = if mono_len == 0 || mono_ptr.is_null() {
            &[]
        } else {
            unsafe { slice::from_raw_parts(mono_ptr, mono_len) }
        };
        let times = detect_onsets(mono, sample_rate);
        let owned = Box::new(OwnedOnsets { times });
        let ptr = owned.times.as_ptr();
        let len = owned.times.len();
        let owner = Box::into_raw(owned) as *mut c_void;
        DollyAudioOnsets { ptr, len, owner }
    }

    /// # Safety
    /// `onsets.owner` must be null or a pointer returned by `dolly_audio_listen_detect_onsets`, freed at most once.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_audio_listen_onsets_free(onsets: DollyAudioOnsets) {
        if !onsets.owner.is_null() {
            unsafe {
                drop(Box::from_raw(onsets.owner as *mut OwnedOnsets));
            }
        }
    }

    /// # Safety
    /// `left_ptr` and `right_ptr` must each be valid for `sample_len` `f32` values (or null when `sample_len == 0`).
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_audio_listen_spectrogram_rgba(
        left_ptr: *const f32,
        right_ptr: *const f32,
        sample_len: usize,
        sample_rate: f64,
        from: f64,
        to: f64,
        width: usize,
        height: usize,
    ) -> DollyAudioSpectrogram {
        if sample_len == 0 || left_ptr.is_null() || right_ptr.is_null() {
            return DollyAudioSpectrogram {
                pixels_ptr: ptr::null(),
                pixels_len: 0,
                width: 0,
                height: 0,
                owner: ptr::null_mut(),
            };
        }
        let left = unsafe { slice::from_raw_parts(left_ptr, sample_len) };
        let right = unsafe { slice::from_raw_parts(right_ptr, sample_len) };
        let Some(pixels) = spectrogram_rgba(left, right, sample_rate, from, to, width, height) else {
            return DollyAudioSpectrogram {
                pixels_ptr: ptr::null(),
                pixels_len: 0,
                width: 0,
                height: 0,
                owner: ptr::null_mut(),
            };
        };
        let owned = Box::new(OwnedSpectrogram { pixels });
        let pixels_ptr = owned.pixels.as_ptr();
        let pixels_len = owned.pixels.len();
        let owner = Box::into_raw(owned) as *mut c_void;
        DollyAudioSpectrogram {
            pixels_ptr,
            pixels_len,
            width,
            height,
            owner,
        }
    }

    /// # Safety
    /// `spec.owner` must be null or a pointer returned by `dolly_audio_listen_spectrogram_rgba`, freed at most once.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_audio_listen_spectrogram_free(spec: DollyAudioSpectrogram) {
        if !spec.owner.is_null() {
            unsafe {
                drop(Box::from_raw(spec.owner as *mut OwnedSpectrogram));
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hann_window_matches_periodic_denormalized_hann() {
        let w = hann_window(8);
        let expected = [0.0f32, 0.14644662, 0.5, 0.8535534, 1.0, 0.8535534, 0.5, 0.14644662];
        for (a, b) in w.iter().zip(expected.iter()) {
            assert!((a - b).abs() < 1e-6, "{a} vs {b}");
        }
    }

    #[test]
    fn detect_onsets_finds_synthetic_impulses() {
        let rate = 48_000.0;
        let len = (rate * 2.0) as usize;
        let mut mono = vec![0.0f32; len];
        let targets = [0.3, 0.55, 0.9, 1.2, 1.5];
        for &t in &targets {
            let start = (t * rate) as usize;
            for k in 0..800 {
                if start + k < len {
                    let env = (-(k as f32) / 160.0).exp();
                    let s = ((k as f32) * 0.25).sin() * 0.8 + ((k as f32) * 0.7).sin() * 0.4;
                    mono[start + k] += env * s;
                }
            }
        }
        let onsets = detect_onsets(&mono, rate);
        assert_eq!(onsets.len(), targets.len(), "onsets: {onsets:?}");
        for &t in &targets {
            assert!(onsets.iter().any(|&o| (o - t).abs() < 0.015), "missing onset near {t}: {onsets:?}");
        }
    }

    #[test]
    fn spectrogram_renders_sine_brighter_near_tone_frequency() {
        let rate = 48_000.0;
        let len = rate as usize;
        let freq = 1000.0;
        let sine: Vec<f32> = (0..len).map(|i| (2.0 * PI * freq * (i as f64) / rate).sin() as f32).collect();
        let width = 32;
        let height = 64;
        let pixels = spectrogram_rgba(&sine, &sine, rate, 0.0, 1.0, width, height).unwrap();
        assert_eq!(pixels.len(), width * height * 4);
        // Find brightest row in middle column (freq 1kHz sits near middle on 20Hz..20kHz log scale).
        let col = width / 2;
        let mut max_row = 0usize;
        let mut max_sum = 0u32;
        for r in 0..height {
            let o = (r * width + col) * 4;
            let sum = pixels[o] as u32 + pixels[o + 1] as u32 + pixels[o + 2] as u32;
            if sum > max_sum {
                max_sum = sum;
                max_row = r;
            }
        }
        assert!(max_sum > 500, "expected bright 1kHz bin, got {max_sum}");
        assert!(max_row > 10 && max_row < height - 10, "row {max_row}");
    }
}
