// oscillator.rs: band-limited OscillatorNode with 8192-sample IFFT wavetables and u64 fixed-point phase.

use std::collections::HashMap;
use std::f64::consts::PI;
use std::sync::{Arc, Mutex, OnceLock};

use crate::dsp::codes::{OscillatorType, ParamDefault};
use crate::dsp::fft::{Complex64, FftPlan64};
use crate::dsp::param::{AudioParam, ParamEvaluator};

const TABLE_SIZE: usize = 8192;
const HALF_SIZE: usize = TABLE_SIZE / 2;
const MAX_HARMONICS: usize = 512;
const TWO_TO_64: f64 = 18446744073709551616.0; // 2^64
const INV_24: f32 = 1.0 / 16777216.0; // 2^-24

#[repr(C)]
#[derive(Debug, Clone, Copy, Default)]
struct WaveEntry {
    val: f32,
    delta: f32,
}

type WaveTableVec = Arc<[WaveEntry]>;

fn build_wave_entries(samples: &[f32]) -> WaveTableVec {
    let mut entries = Vec::with_capacity(TABLE_SIZE);
    for i in 0..TABLE_SIZE {
        let s0 = samples[i];
        let s1 = samples[if i + 1 < TABLE_SIZE { i + 1 } else { 0 }];
        entries.push(WaveEntry { val: s0, delta: s1 - s0 });
    }
    Arc::from(entries)
}

fn sine_table() -> &'static WaveTableVec {
    static SINE: OnceLock<WaveTableVec> = OnceLock::new();
    SINE.get_or_init(|| {
        let step = 2.0 * PI / (TABLE_SIZE as f64);
        let mut samples = vec![0.0f32; TABLE_SIZE];
        for (i, s) in samples.iter_mut().enumerate() {
            *s = ((i as f64) * step).sin() as f32;
        }
        build_wave_entries(&samples)
    })
}

fn table_cache() -> &'static Mutex<HashMap<i32, WaveTableVec>> {
    static CACHE: OnceLock<Mutex<HashMap<i32, WaveTableVec>>> = OnceLock::new();
    CACHE.get_or_init(|| Mutex::new(HashMap::new()))
}

fn ifft_plan() -> &'static FftPlan64 {
    static PLAN: OnceLock<FftPlan64> = OnceLock::new();
    PLAN.get_or_init(|| FftPlan64::new(TABLE_SIZE))
}

fn wavetable_for(osc_type: OscillatorType, harmonics: usize) -> WaveTableVec {
    if osc_type == OscillatorType::Sine {
        return Arc::clone(sine_table());
    }
    let bucket = ((harmonics + 3) / 4) * 4;
    let key = (osc_type as i32) * 100_000 + (bucket as i32);
    if let Some(cached) = table_cache().lock().unwrap().get(&key) {
        return Arc::clone(cached);
    }

    let limit = bucket.clamp(1, HALF_SIZE - 1);
    let mut spectrum = vec![Complex64::default(); TABLE_SIZE];
    let n_scale = -0.5 * (TABLE_SIZE as f64);
    let set_harmonic = |spec: &mut [Complex64], k: usize, amp: f64| {
        let im = n_scale * amp;
        spec[k] = Complex64::new(0.0, im);
        spec[TABLE_SIZE - k] = Complex64::new(0.0, -im);
    };

    match osc_type {
        OscillatorType::Sine => set_harmonic(&mut spectrum, 1, 1.0),
        OscillatorType::Square => {
            let mut k = 1usize;
            while k <= limit {
                set_harmonic(&mut spectrum, k, 4.0 / (PI * (k as f64)));
                k += 2;
            }
        }
        OscillatorType::Sawtooth => {
            for k in 1..=limit {
                let sign = if (k & 1) == 0 { -1.0 } else { 1.0 };
                set_harmonic(&mut spectrum, k, (2.0 / PI) * sign / (k as f64));
            }
        }
        OscillatorType::Triangle => {
            let mut k = 1usize;
            let mut sign = 1.0;
            while k <= limit {
                set_harmonic(&mut spectrum, k, (8.0 / (PI * PI)) * sign / ((k * k) as f64));
                k += 2;
                sign = -sign;
            }
        }
    }

    ifft_plan().inverse(&mut spectrum);
    let samples: Vec<f32> = spectrum.iter().map(|c| c.re as f32).collect();
    let table = build_wave_entries(&samples);

    let mut guard = table_cache().lock().unwrap();
    if let Some(existing) = guard.get(&key) {
        Arc::clone(existing)
    } else {
        guard.insert(key, Arc::clone(&table));
        table
    }
}

#[derive(Clone)]
pub struct OscillatorState {
    phase64: u64,
    cached_key: i32,
    cached_table: WaveTableVec,
}

impl Default for OscillatorState {
    fn default() -> Self {
        Self::new()
    }
}

impl OscillatorState {
    pub fn new() -> Self {
        Self {
            phase64: 0,
            cached_key: -1,
            cached_table: Arc::clone(sine_table()),
        }
    }

    pub fn phase(&self) -> f64 {
        (self.phase64 as f64) / TWO_TO_64
    }

    pub fn set_phase(&mut self, turns: f64) {
        self.phase64 = Self::turns_to_u64(turns);
    }

    #[inline]
    fn turns_to_u64(turns: f64) -> u64 {
        if !turns.is_finite() {
            return 0;
        }
        let inc = turns - turns.floor();
        if !(0.0..1.0).contains(&inc) {
            return 0;
        }
        let scaled = (inc * TWO_TO_64).round();
        if scaled >= TWO_TO_64 { 0 } else { scaled as u64 }
    }

    #[inline]
    fn harmonic_count(peak_freq: f64, sample_rate: f64) -> usize {
        if !peak_freq.is_finite() || peak_freq <= 0.0 {
            return 1;
        }
        let ratio = (sample_rate * 0.5) / peak_freq;
        if !(ratio < MAX_HARMONICS as f64) {
            return MAX_HARMONICS;
        }
        (ratio as usize).max(1)
    }

    #[inline]
    fn table_for(&mut self, osc_type: OscillatorType, harmonics: usize) -> &[WaveEntry] {
        if osc_type == OscillatorType::Sine {
            return sine_table();
        }
        let bucket = ((harmonics + 3) / 4) * 4;
        let key = (osc_type as i32) * 100_000 + (bucket as i32);
        if key != self.cached_key {
            self.cached_table = wavetable_for(osc_type, harmonics);
            self.cached_key = key;
        }
        &self.cached_table
    }

    pub fn render(&mut self, osc_type: OscillatorType, freq_hz: &[f32], sample_rate: f64, out: &mut [f32]) {
        let count = freq_hz.len().min(out.len());
        if count == 0 {
            return;
        }
        let peak_freq = if osc_type != OscillatorType::Sine {
            crate::dsp::simd::peak_abs_f32(&freq_hz[..count])
        } else {
            0.0f32
        };
        let harmonics = Self::harmonic_count(peak_freq as f64, sample_rate);
        let inv_rate = 1.0 / sample_rate;
        let inv_rate_scaled = TWO_TO_64 * inv_rate;
        let mut p = self.phase64;

        let tbl = if osc_type == OscillatorType::Sine {
            sine_table().as_ref()
        } else {
            self.table_for(osc_type, harmonics)
        };

        for i in 0..count {
            let f = freq_hz[i] as f64;
            if f >= 0.0 && f < sample_rate {
                let scaled = f * inv_rate_scaled;
                let inc = if scaled >= TWO_TO_64 { 0 } else { scaled as u64 };
                p = p.wrapping_add(inc);
            } else {
                p = p.wrapping_add(Self::turns_to_u64(f * inv_rate));
            }
            let e = tbl[(p >> 51) as usize];
            let frac = (((p >> 27) as u32) & 0x00FF_FFFF) as f32 * INV_24;
            out[i] = e.val.mul_add(1.0, e.delta * frac);
        }
        self.phase64 = p;
    }

    pub fn render_constant(&mut self, osc_type: OscillatorType, freq_hz: f64, sample_rate: f64, out: &mut [f32]) {
        let count = out.len();
        if count == 0 {
            return;
        }
        let harmonics = if osc_type == OscillatorType::Sine {
            1
        } else {
            Self::harmonic_count(freq_hz.abs(), sample_rate)
        };
        let inc64 = Self::turns_to_u64(freq_hz / sample_rate);
        let inc2 = inc64.wrapping_add(inc64);
        let inc3 = inc2.wrapping_add(inc64);
        let inc4 = inc2.wrapping_add(inc2);
        let mut p = self.phase64;

        let tbl = if osc_type == OscillatorType::Sine {
            sine_table().as_ref()
        } else {
            self.table_for(osc_type, harmonics)
        };

        let mut i = 0;
        while i + 4 <= count {
            let p0 = p.wrapping_add(inc64);
            let p1 = p.wrapping_add(inc2);
            let p2 = p.wrapping_add(inc3);
            let p3 = p.wrapping_add(inc4);
            p = p3;
            let e0 = tbl[(p0 >> 51) as usize];
            let e1 = tbl[(p1 >> 51) as usize];
            let e2 = tbl[(p2 >> 51) as usize];
            let e3 = tbl[(p3 >> 51) as usize];
            let f0 = (((p0 >> 27) as u32) & 0x00FF_FFFF) as f32 * INV_24;
            let f1 = (((p1 >> 27) as u32) & 0x00FF_FFFF) as f32 * INV_24;
            let f2 = (((p2 >> 27) as u32) & 0x00FF_FFFF) as f32 * INV_24;
            let f3 = (((p3 >> 27) as u32) & 0x00FF_FFFF) as f32 * INV_24;
            out[i] = e0.delta.mul_add(f0, e0.val);
            out[i + 1] = e1.delta.mul_add(f1, e1.val);
            out[i + 2] = e2.delta.mul_add(f2, e2.val);
            out[i + 3] = e3.delta.mul_add(f3, e3.val);
            i += 4;
        }
        while i < count {
            p = p.wrapping_add(inc64);
            let e = tbl[(p >> 51) as usize];
            let t = (((p >> 27) as u32) & 0x00FF_FFFF) as f32 * INV_24;
            out[i] = e.delta.mul_add(t, e.val);
            i += 1;
        }
        self.phase64 = p;
    }
}

pub struct OscillatorNode {
    pub osc_type: OscillatorType,
    pub frequency: AudioParam,
    pub detune: AudioParam,
    pub start_frame: Option<i64>,
    pub stop_frame: Option<i64>,
    state: OscillatorState,
    freq_scratch: Vec<f32>,
    detune_scratch: Vec<f32>,
    cached_detune_val: f64,
    cached_detune_mult: f64,
}

impl OscillatorNode {
    pub fn new() -> Self {
        Self {
            osc_type: OscillatorType::Sine,
            frequency: AudioParam::new(ParamDefault::OSCILLATOR_FREQUENCY),
            detune: AudioParam::new(ParamDefault::OSCILLATOR_DETUNE),
            start_frame: None,
            stop_frame: None,
            state: OscillatorState::new(),
            freq_scratch: vec![0.0; 128],
            detune_scratch: vec![0.0; 128],
            cached_detune_val: 0.0,
            cached_detune_mult: 1.0,
        }
    }

    pub fn schedule_start(&mut self, at_frame: i64) {
        self.start_frame = Some(at_frame);
    }

    pub fn schedule_stop(&mut self, at_frame: i64) {
        self.stop_frame = Some(at_frame);
    }

    pub fn process_block(
        &mut self,
        out_base: &mut [f32],
        count: usize,
        quantum_start: i64,
        sample_rate: f64,
        freq_eval: &mut ParamEvaluator,
        detune_eval: &mut ParamEvaluator,
    ) -> bool {
        let Some(start_f) = self.start_frame else {
            return true;
        };
        let stop_f = self.stop_frame.unwrap_or(i64::MAX);
        if quantum_start + (count as i64) <= start_f || quantum_start >= stop_f {
            return true;
        }

        let t0 = (quantum_start as f64) / sample_rate;
        let const_freq = freq_eval.constant_value(t0, count, sample_rate);
        let const_detune = detune_eval.constant_value(t0, count, sample_rate);

        if let (Some(f), Some(d)) = (const_freq, const_detune) {
            let effective_freq = if d == 0.0 {
                f
            } else {
                if d != self.cached_detune_val {
                    self.cached_detune_val = d;
                    self.cached_detune_mult = 2.0f64.powf(d / 1200.0);
                }
                f * self.cached_detune_mult
            };
            self.state.render_constant(self.osc_type, effective_freq, sample_rate, &mut out_base[..count]);
        } else {
            if self.freq_scratch.len() < count {
                self.freq_scratch.resize(count, 0.0);
            }
            if let Some(f) = const_freq {
                self.freq_scratch[..count].fill(f as f32);
            } else {
                freq_eval.render(t0, count, sample_rate, &mut self.freq_scratch[..count]);
            }
            if let Some(d) = const_detune {
                if d != 0.0 {
                    let mult = 2.0f64.powf(d / 1200.0) as f32;
                    for v in &mut self.freq_scratch[..count] {
                        *v *= mult;
                    }
                }
            } else {
                if self.detune_scratch.len() < count {
                    self.detune_scratch.resize(count, 0.0);
                }
                detune_eval.render(t0, count, sample_rate, &mut self.detune_scratch[..count]);
                for i in 0..count {
                    let det = self.detune_scratch[i];
                    if det != 0.0 {
                        self.freq_scratch[i] *= 2.0f64.powf((det as f64) / 1200.0) as f32;
                    }
                }
            }
            self.state
                .render(self.osc_type, &self.freq_scratch[..count], sample_rate, &mut out_base[..count]);
        }

        if quantum_start < start_f {
            let lead = count.min((start_f - quantum_start) as usize);
            out_base[..lead].fill(0.0);
        }
        if quantum_start + (count as i64) > stop_f {
            let keep = (stop_f - quantum_start).max(0) as usize;
            if keep < count {
                out_base[keep..count].fill(0.0);
            }
        }
        false
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn harmonic_accuracy_and_nan_safety() {
        let sr = 48_000.0;
        let count = 2048;
        let cases = [
            (OscillatorType::Sine, 440.0),
            (OscillatorType::Square, 220.0),
            (OscillatorType::Sawtooth, 110.0),
            (OscillatorType::Triangle, 330.0),
        ];
        for (osc_type, freq) in cases {
            let mut state = OscillatorState::new();
            let mut actual = vec![0.0f32; count];
            state.render_constant(osc_type, freq, sr, &mut actual);

            let nyquist = sr * 0.5;
            let raw_harmonics = ((nyquist / freq) as usize).clamp(1, MAX_HARMONICS);
            let bucket = if osc_type == OscillatorType::Sine { 1 } else { ((raw_harmonics + 3) / 4) * 4 };

            let mut max_err = 0.0f64;
            for (i, &sample) in actual.iter().enumerate() {
                let phase = (((i + 1) as f64) * freq / sr) % 1.0;
                let theta = 2.0 * PI * phase;
                let expected = match osc_type {
                    OscillatorType::Sine => theta.sin(),
                    OscillatorType::Square => {
                        let mut s = 0.0;
                        let mut k = 1;
                        while k <= bucket {
                            s += (4.0 / (PI * k as f64)) * ((k as f64) * theta).sin();
                            k += 2;
                        }
                        s
                    }
                    OscillatorType::Sawtooth => {
                        let mut s = 0.0;
                        for k in 1..=bucket {
                            let sign = if k % 2 == 0 { -1.0 } else { 1.0 };
                            s += (2.0 / PI) * sign / (k as f64) * ((k as f64) * theta).sin();
                        }
                        s
                    }
                    OscillatorType::Triangle => {
                        let mut s = 0.0;
                        let mut k = 1;
                        let mut sign = 1.0;
                        while k <= bucket {
                            s += (8.0 / (PI * PI)) * sign / ((k * k) as f64) * ((k as f64) * theta).sin();
                            k += 2;
                            sign = -sign;
                        }
                        s
                    }
                };
                max_err = max_err.max((sample as f64 - expected).abs());
            }
            let tol = if osc_type == OscillatorType::Sine { 1e-5 } else { 3e-3 };
            assert!(max_err < tol, "{osc_type:?} max_err={max_err} >= {tol}");
        }

        // NaN/Inf/negative/near-sampleRate safety
        let mut state = OscillatorState::new();
        for p in [f64::NAN, f64::INFINITY, f64::NEG_INFINITY, -1e-30, 1.0 - 1e-17, 1.0] {
            state.set_phase(p);
            let ph = state.phase();
            assert!(ph.is_finite() && (0.0..1.0).contains(&ph));
        }
        let mut out = vec![0.0f32; 64];
        for freq in [f64::NAN, f64::INFINITY, f64::NEG_INFINITY, sr - 1e-11, -1e-30, 1e-300] {
            for t in [OscillatorType::Sine, OscillatorType::Sawtooth] {
                state.render_constant(t, freq, sr, &mut out);
                assert!(out.iter().all(|x| x.is_finite()));
            }
        }
        let nasty = [f32::NAN, f32::INFINITY, f32::NEG_INFINITY, sr as f32, -1e-30, 440.0, 1e-30];
        let mut fm_out = vec![0.0f32; nasty.len()];
        for t in [OscillatorType::Sine, OscillatorType::Sawtooth] {
            state.render(t, &nasty, sr, &mut fm_out);
            assert!(fm_out.iter().all(|x| x.is_finite()));
        }
    }
}
