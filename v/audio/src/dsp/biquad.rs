// biquad.rs: BiquadFilterNode's 8 types per Web Audio "Filters Characteristics" and Direct Form I processing.

use std::f64::consts::PI;

use crate::dsp::codes::{BiquadType, ParamDefault};
use crate::dsp::param::{AudioParam, ParamEvaluator};

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct BiquadCoefficients {
    pub b0: f64,
    pub b1: f64,
    pub b2: f64,
    pub a1: f64,
    pub a2: f64,
}

impl BiquadCoefficients {
    pub const IDENTITY: Self = Self {
        b0: 1.0,
        b1: 0.0,
        b2: 0.0,
        a1: 0.0,
        a2: 0.0,
    };

    pub fn compute(filter_type: BiquadType, freq: f64, q: f64, gain_db: f64, sample_rate: f64) -> Self {
        let nyquist = sample_rate * 0.5;
        let f0 = freq.clamp(1e-6, nyquist * 0.9999);
        let w0 = 2.0 * PI * f0 / sample_rate;
        let (sinw0, cosw0) = w0.sin_cos();

        match filter_type {
            BiquadType::Lowpass => {
                let alpha = sinw0 / (2.0 * 10.0f64.powf(q / 20.0));
                let a0 = 1.0 + alpha;
                let b1 = 1.0 - cosw0;
                Self {
                    b0: (b1 * 0.5) / a0,
                    b1: b1 / a0,
                    b2: (b1 * 0.5) / a0,
                    a1: (-2.0 * cosw0) / a0,
                    a2: (1.0 - alpha) / a0,
                }
            }
            BiquadType::Highpass => {
                let alpha = sinw0 / (2.0 * 10.0f64.powf(q / 20.0));
                let a0 = 1.0 + alpha;
                let b1 = -(1.0 + cosw0);
                Self {
                    b0: (-b1 * 0.5) / a0,
                    b1: b1 / a0,
                    b2: (-b1 * 0.5) / a0,
                    a1: (-2.0 * cosw0) / a0,
                    a2: (1.0 - alpha) / a0,
                }
            }
            BiquadType::Bandpass => {
                let alpha = sinw0 / (2.0 * q);
                let a0 = 1.0 + alpha;
                Self {
                    b0: alpha / a0,
                    b1: 0.0,
                    b2: -alpha / a0,
                    a1: (-2.0 * cosw0) / a0,
                    a2: (1.0 - alpha) / a0,
                }
            }
            BiquadType::Notch => {
                let alpha = sinw0 / (2.0 * q);
                let a0 = 1.0 + alpha;
                Self {
                    b0: 1.0 / a0,
                    b1: (-2.0 * cosw0) / a0,
                    b2: 1.0 / a0,
                    a1: (-2.0 * cosw0) / a0,
                    a2: (1.0 - alpha) / a0,
                }
            }
            BiquadType::Allpass => {
                let alpha = sinw0 / (2.0 * q);
                let a0 = 1.0 + alpha;
                Self {
                    b0: (1.0 - alpha) / a0,
                    b1: (-2.0 * cosw0) / a0,
                    b2: (1.0 + alpha) / a0,
                    a1: (-2.0 * cosw0) / a0,
                    a2: (1.0 - alpha) / a0,
                }
            }
            BiquadType::Peaking => {
                let amp = 10.0f64.powf(gain_db / 40.0);
                let alpha = sinw0 / (2.0 * q);
                let a0 = 1.0 + alpha / amp;
                Self {
                    b0: (1.0 + alpha * amp) / a0,
                    b1: (-2.0 * cosw0) / a0,
                    b2: (1.0 - alpha * amp) / a0,
                    a1: (-2.0 * cosw0) / a0,
                    a2: (1.0 - alpha / amp) / a0,
                }
            }
            BiquadType::Lowshelf => {
                let amp = 10.0f64.powf(gain_db / 40.0);
                let two_sqrt_a_alpha = sinw0 * (2.0 * amp).sqrt();
                let a0 = (amp + 1.0) + (amp - 1.0) * cosw0 + two_sqrt_a_alpha;
                Self {
                    b0: amp * ((amp + 1.0) - (amp - 1.0) * cosw0 + two_sqrt_a_alpha) / a0,
                    b1: 2.0 * amp * ((amp - 1.0) - (amp + 1.0) * cosw0) / a0,
                    b2: amp * ((amp + 1.0) - (amp - 1.0) * cosw0 - two_sqrt_a_alpha) / a0,
                    a1: -2.0 * ((amp - 1.0) + (amp + 1.0) * cosw0) / a0,
                    a2: ((amp + 1.0) + (amp - 1.0) * cosw0 - two_sqrt_a_alpha) / a0,
                }
            }
            BiquadType::Highshelf => {
                let amp = 10.0f64.powf(gain_db / 40.0);
                let two_sqrt_a_alpha = sinw0 * (2.0 * amp).sqrt();
                let a0 = (amp + 1.0) - (amp - 1.0) * cosw0 + two_sqrt_a_alpha;
                Self {
                    b0: amp * ((amp + 1.0) + (amp - 1.0) * cosw0 + two_sqrt_a_alpha) / a0,
                    b1: -2.0 * amp * ((amp - 1.0) + (amp + 1.0) * cosw0) / a0,
                    b2: amp * ((amp + 1.0) + (amp - 1.0) * cosw0 - two_sqrt_a_alpha) / a0,
                    a1: 2.0 * ((amp - 1.0) - (amp + 1.0) * cosw0) / a0,
                    a2: ((amp + 1.0) - (amp - 1.0) * cosw0 - two_sqrt_a_alpha) / a0,
                }
            }
        }
    }

    #[inline]
    pub fn compute_precomputed(filter_type: BiquadType, cosw0: f64, sinw0: f64, inv_2q: f64, amp: f64, sqrt_a2: f64) -> Self {
        match filter_type {
            BiquadType::Lowpass => {
                let alpha = sinw0 * inv_2q;
                let inv_a0 = 1.0 / (1.0 + alpha);
                let b1 = 1.0 - cosw0;
                let b0 = b1 * 0.5 * inv_a0;
                Self {
                    b0,
                    b1: b1 * inv_a0,
                    b2: b0,
                    a1: (-2.0 * cosw0) * inv_a0,
                    a2: (1.0 - alpha) * inv_a0,
                }
            }
            BiquadType::Highpass => {
                let alpha = sinw0 * inv_2q;
                let inv_a0 = 1.0 / (1.0 + alpha);
                let b1 = -(1.0 + cosw0);
                let b0 = -b1 * 0.5 * inv_a0;
                Self {
                    b0,
                    b1: b1 * inv_a0,
                    b2: b0,
                    a1: (-2.0 * cosw0) * inv_a0,
                    a2: (1.0 - alpha) * inv_a0,
                }
            }
            BiquadType::Bandpass => {
                let alpha = sinw0 * inv_2q;
                let inv_a0 = 1.0 / (1.0 + alpha);
                Self {
                    b0: alpha * inv_a0,
                    b1: 0.0,
                    b2: -alpha * inv_a0,
                    a1: (-2.0 * cosw0) * inv_a0,
                    a2: (1.0 - alpha) * inv_a0,
                }
            }
            BiquadType::Notch => {
                let alpha = sinw0 * inv_2q;
                let inv_a0 = 1.0 / (1.0 + alpha);
                let a1 = (-2.0 * cosw0) * inv_a0;
                Self {
                    b0: inv_a0,
                    b1: a1,
                    b2: inv_a0,
                    a1,
                    a2: (1.0 - alpha) * inv_a0,
                }
            }
            BiquadType::Allpass => {
                let alpha = sinw0 * inv_2q;
                let inv_a0 = 1.0 / (1.0 + alpha);
                let a1 = (-2.0 * cosw0) * inv_a0;
                let a2 = (1.0 - alpha) * inv_a0;
                Self {
                    b0: a2,
                    b1: a1,
                    b2: (1.0 + alpha) * inv_a0,
                    a1,
                    a2,
                }
            }
            BiquadType::Peaking => {
                let alpha = sinw0 * inv_2q;
                let alpha_div_amp = alpha / amp;
                let alpha_mul_amp = alpha * amp;
                let inv_a0 = 1.0 / (1.0 + alpha_div_amp);
                let a1 = (-2.0 * cosw0) * inv_a0;
                Self {
                    b0: (1.0 + alpha_mul_amp) * inv_a0,
                    b1: a1,
                    b2: (1.0 - alpha_mul_amp) * inv_a0,
                    a1,
                    a2: (1.0 - alpha_div_amp) * inv_a0,
                }
            }
            BiquadType::Lowshelf => {
                let two_sqrt_a_alpha = sinw0 * sqrt_a2;
                let a_plus_1 = amp + 1.0;
                let a_minus_1 = amp - 1.0;
                let a_minus_cos = a_minus_1 * cosw0;
                let a_plus_cos = a_plus_1 * cosw0;
                let inv_a0 = 1.0 / (a_plus_1 + a_minus_cos + two_sqrt_a_alpha);
                Self {
                    b0: amp * (a_plus_1 - a_minus_cos + two_sqrt_a_alpha) * inv_a0,
                    b1: 2.0 * amp * (a_minus_1 - a_plus_cos) * inv_a0,
                    b2: amp * (a_plus_1 - a_minus_cos - two_sqrt_a_alpha) * inv_a0,
                    a1: -2.0 * (a_minus_1 + a_plus_cos) * inv_a0,
                    a2: (a_plus_1 + a_minus_cos - two_sqrt_a_alpha) * inv_a0,
                }
            }
            BiquadType::Highshelf => {
                let two_sqrt_a_alpha = sinw0 * sqrt_a2;
                let a_plus_1 = amp + 1.0;
                let a_minus_1 = amp - 1.0;
                let a_minus_cos = a_minus_1 * cosw0;
                let a_plus_cos = a_plus_1 * cosw0;
                let inv_a0 = 1.0 / (a_plus_1 - a_minus_cos + two_sqrt_a_alpha);
                Self {
                    b0: amp * (a_plus_1 + a_minus_cos + two_sqrt_a_alpha) * inv_a0,
                    b1: -2.0 * amp * (a_minus_1 + a_plus_cos) * inv_a0,
                    b2: amp * (a_plus_1 + a_minus_cos - two_sqrt_a_alpha) * inv_a0,
                    a1: 2.0 * (a_minus_1 - a_plus_cos) * inv_a0,
                    a2: (a_plus_1 - a_minus_cos - two_sqrt_a_alpha) * inv_a0,
                }
            }
        }
    }

    pub fn response(&self, w: f64) -> (f64, f64) {
        let (s1, c1) = (-w).sin_cos();
        let (s2, c2) = (-2.0 * w).sin_cos();
        let num_re = self.b0 + self.b1 * c1 + self.b2 * c2;
        let num_im = self.b1 * s1 + self.b2 * s2;
        let den_re = 1.0 + self.a1 * c1 + self.a2 * c2;
        let den_im = self.a1 * s1 + self.a2 * s2;
        let denom_sq = den_re * den_re + den_im * den_im;
        ((num_re * den_re + num_im * den_im) / denom_sq, (num_im * den_re - num_re * den_im) / denom_sq)
    }
}

#[derive(Debug, Clone, Copy, Default)]
pub struct BiquadState {
    pub x1: f64,
    pub x2: f64,
    pub y1: f64,
    pub y2: f64,
}

impl BiquadState {
    #[inline]
    pub fn is_settled(&self) -> bool {
        self.x1.abs() + self.x2.abs() + self.y1.abs() + self.y2.abs() < 1e-9
    }

    #[inline]
    pub fn process(&mut self, x0: f64, c: &BiquadCoefficients) -> f64 {
        let ff = (c.b2 * self.x2).mul_add(1.0, c.b1.mul_add(self.x1, c.b0 * x0));
        let y0 = (-c.a1).mul_add(self.y1, (-c.a2).mul_add(self.y2, ff));
        self.x2 = self.x1;
        self.x1 = x0;
        self.y2 = self.y1;
        self.y1 = y0;
        y0
    }
}

pub struct BiquadNode {
    pub filter_type: BiquadType,
    pub frequency: AudioParam,
    pub q: AudioParam,
    pub gain: AudioParam,
    pub detune: AudioParam,

    s0: BiquadState,
    s1: BiquadState,
    extra_states: Vec<BiquadState>,
    state_channels: usize,

    has_cached_coeffs: bool,
    cached_type: BiquadType,
    cached_freq: f64,
    cached_q: f64,
    cached_gain: f64,
    cached_rate: f64,
    cached_coeffs: BiquadCoefficients,

    fr_scratch: Vec<f32>,
    q_scratch: Vec<f32>,
    g_scratch: Vec<f32>,
    d_scratch: Vec<f32>,
    sin_buf: Vec<f64>,
    cos_buf: Vec<f64>,
}

impl BiquadNode {
    pub fn new() -> Self {
        Self {
            filter_type: BiquadType::Lowpass,
            frequency: AudioParam::new(ParamDefault::BIQUAD_FREQUENCY),
            q: AudioParam::new(ParamDefault::BIQUAD_Q),
            gain: AudioParam::new(ParamDefault::BIQUAD_GAIN),
            detune: AudioParam::new(ParamDefault::BIQUAD_DETUNE),
            s0: BiquadState::default(),
            s1: BiquadState::default(),
            extra_states: Vec::new(),
            state_channels: 0,
            has_cached_coeffs: false,
            cached_type: BiquadType::Lowpass,
            cached_freq: 0.0,
            cached_q: 0.0,
            cached_gain: 0.0,
            cached_rate: 0.0,
            cached_coeffs: BiquadCoefficients::IDENTITY,
            fr_scratch: vec![0.0; 128],
            q_scratch: vec![0.0; 128],
            g_scratch: vec![0.0; 128],
            d_scratch: vec![0.0; 128],
            sin_buf: vec![0.0; 128],
            cos_buf: vec![0.0; 128],
        }
    }

    pub fn is_settled(&self) -> bool {
        if self.state_channels == 0 {
            return true;
        }
        if !self.s0.is_settled() {
            return false;
        }
        if self.state_channels >= 2 && !self.s1.is_settled() {
            return false;
        }
        if self.state_channels > 2 {
            for s in &self.extra_states {
                if !s.is_settled() {
                    return false;
                }
            }
        }
        true
    }

    #[inline]
    fn ensure_state_channels(&mut self, channel_count: usize) {
        if self.state_channels == channel_count {
            return;
        }
        self.state_channels = channel_count;
        self.s0 = BiquadState::default();
        self.s1 = BiquadState::default();
        if channel_count > 2 {
            self.extra_states.resize(channel_count - 2, BiquadState::default());
            self.extra_states.fill(BiquadState::default());
        } else {
            self.extra_states.clear();
        }
    }

    #[inline]
    fn constant_coefficients(&mut self, freq: f64, q: f64, gain_db: f64, sample_rate: f64) -> BiquadCoefficients {
        if self.has_cached_coeffs
            && self.cached_type == self.filter_type
            && self.cached_freq == freq
            && self.cached_q == q
            && self.cached_gain == gain_db
            && self.cached_rate == sample_rate
        {
            return self.cached_coeffs;
        }
        let coeffs = BiquadCoefficients::compute(self.filter_type, freq, q, gain_db, sample_rate);
        self.has_cached_coeffs = true;
        self.cached_type = self.filter_type;
        self.cached_freq = freq;
        self.cached_q = q;
        self.cached_gain = gain_db;
        self.cached_rate = sample_rate;
        self.cached_coeffs = coeffs;
        coeffs
    }

    pub fn process_block(
        &mut self,
        in_base: Option<&[f32]>,
        in_stride: usize,
        in_channels: usize,
        is_silent: bool,
        out_base: &mut [f32],
        out_stride: usize,
        count: usize,
        start_frame: usize,
        sample_rate: f64,
        freq_eval: &mut ParamEvaluator,
        q_eval: &mut ParamEvaluator,
        gain_eval: &mut ParamEvaluator,
        detune_eval: &mut ParamEvaluator,
    ) -> bool {
        self.ensure_state_channels(in_channels);
        if is_silent && self.is_settled() {
            return true;
        }
        if count == 0 {
            return true;
        }

        let t0 = (start_frame as f64) / sample_rate;
        let const_f = freq_eval.constant_value(t0, count, sample_rate);
        let const_q = q_eval.constant_value(t0, count, sample_rate);
        let const_g = gain_eval.constant_value(t0, count, sample_rate);
        let const_d = detune_eval.constant_value(t0, count, sample_rate);

        if let (Some(cf), Some(cq), Some(cg), Some(cd)) = (const_f, const_q, const_g, const_d) {
            let f = if cd == 0.0 { cf } else { cf * 2.0f64.powf(cd / 1200.0) };
            let coeffs = self.constant_coefficients(f, cq, cg, sample_rate);
            let b0 = coeffs.b0;
            let b1 = coeffs.b1;
            let b2 = coeffs.b2;
            let na1 = -coeffs.a1;
            let na2 = -coeffs.a2;

            if in_channels == 1 {
                let mut x1 = self.s0.x1;
                let mut x2 = self.s0.x2;
                let mut y1 = self.s0.y1;
                let mut y2 = self.s0.y2;
                let dst = &mut out_base[..count];
                if !is_silent && let Some(src_all) = in_base {
                    let src = &src_all[..count];
                    for i in 0..count {
                        let x0 = src[i] as f64;
                        let ff = b0.mul_add(x0, b1.mul_add(x1, b2 * x2));
                        let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                        x2 = x1;
                        x1 = x0;
                        y2 = y1;
                        y1 = y0;
                        dst[i] = y0 as f32;
                    }
                } else {
                    for out in dst.iter_mut() {
                        let ff = b1.mul_add(x1, b2 * x2);
                        let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                        x2 = x1;
                        x1 = 0.0;
                        y2 = y1;
                        y1 = y0;
                        *out = y0 as f32;
                    }
                }
                self.s0 = BiquadState { x1, x2, y1, y2 };
            } else if in_channels == 2 {
                #[cfg(target_arch = "aarch64")]
                if !is_silent && let Some(base) = in_base {
                    self.process_stereo_const_neon(&base[..count], &base[in_stride..in_stride + count], out_base, out_stride, count, &coeffs);
                    return false;
                }
                for c in 0..2 {
                    let st = if c == 0 { self.s0 } else { self.s1 };
                    let mut x1 = st.x1;
                    let mut x2 = st.x2;
                    let mut y1 = st.y1;
                    let mut y2 = st.y2;
                    let dst = &mut out_base[c * out_stride..c * out_stride + count];
                    if !is_silent && let Some(base) = in_base {
                        let src = &base[c * in_stride..c * in_stride + count];
                        for i in 0..count {
                            let x0 = src[i] as f64;
                            let ff = b0.mul_add(x0, b1.mul_add(x1, b2 * x2));
                            let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                            x2 = x1;
                            x1 = x0;
                            y2 = y1;
                            y1 = y0;
                            dst[i] = y0 as f32;
                        }
                    } else {
                        for out in dst.iter_mut() {
                            let ff = b1.mul_add(x1, b2 * x2);
                            let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                            x2 = x1;
                            x1 = 0.0;
                            y2 = y1;
                            y1 = y0;
                            *out = y0 as f32;
                        }
                    }
                    let updated = BiquadState { x1, x2, y1, y2 };
                    if c == 0 {
                        self.s0 = updated;
                    } else {
                        self.s1 = updated;
                    }
                }
            } else {
                for c in 0..in_channels {
                    let st = if c == 0 {
                        self.s0
                    } else if c == 1 {
                        self.s1
                    } else {
                        self.extra_states[c - 2]
                    };
                    let mut x1 = st.x1;
                    let mut x2 = st.x2;
                    let mut y1 = st.y1;
                    let mut y2 = st.y2;
                    let dst = &mut out_base[c * out_stride..c * out_stride + count];
                    if !is_silent && let Some(base) = in_base {
                        let src = &base[c * in_stride..c * in_stride + count];
                        for i in 0..count {
                            let x0 = src[i] as f64;
                            let ff = b0.mul_add(x0, b1.mul_add(x1, b2 * x2));
                            let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                            x2 = x1;
                            x1 = x0;
                            y2 = y1;
                            y1 = y0;
                            dst[i] = y0 as f32;
                        }
                    } else {
                        for out in dst.iter_mut() {
                            let ff = b1.mul_add(x1, b2 * x2);
                            let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                            x2 = x1;
                            x1 = 0.0;
                            y2 = y1;
                            y1 = y0;
                            *out = y0 as f32;
                        }
                    }
                    let updated = BiquadState { x1, x2, y1, y2 };
                    if c == 0 {
                        self.s0 = updated;
                    } else if c == 1 {
                        self.s1 = updated;
                    } else {
                        self.extra_states[c - 2] = updated;
                    }
                }
            }
            return false;
        }

        if const_f.is_none() {
            if self.fr_scratch.len() < count {
                self.fr_scratch.resize(count, 0.0);
            }
            freq_eval.render(t0, count, sample_rate, &mut self.fr_scratch[..count]);
        }
        if const_q.is_none() {
            if self.q_scratch.len() < count {
                self.q_scratch.resize(count, 0.0);
            }
            q_eval.render(t0, count, sample_rate, &mut self.q_scratch[..count]);
        }
        if const_g.is_none() {
            if self.g_scratch.len() < count {
                self.g_scratch.resize(count, 0.0);
            }
            gain_eval.render(t0, count, sample_rate, &mut self.g_scratch[..count]);
        }
        if const_d.is_none() {
            if self.d_scratch.len() < count {
                self.d_scratch.resize(count, 0.0);
            }
            detune_eval.render(t0, count, sample_rate, &mut self.d_scratch[..count]);
        }

        let detune_mult = const_d.map(|d| if d == 0.0 { 1.0 } else { 2.0f64.powf(d / 1200.0) });

        if let (Some(cq), Some(cg)) = (const_q, const_g) {
            if self.sin_buf.len() < count {
                self.sin_buf.resize(count, 0.0);
                self.cos_buf.resize(count, 0.0);
            }
            let min_freq = 1e-6;
            let max_freq = (sample_rate * 0.5) * 0.9999;
            let two_pi_over_sr = 2.0 * PI / sample_rate;
            for i in 0..count {
                let base_f = const_f.unwrap_or_else(|| self.fr_scratch[i] as f64);
                let raw_f = if let Some(dm) = detune_mult {
                    base_f * dm
                } else {
                    base_f * 2.0f64.powf((self.d_scratch[i] as f64) / 1200.0)
                };
                let w0 = two_pi_over_sr * raw_f.clamp(min_freq, max_freq);
                let (s, c) = w0.sin_cos();
                self.sin_buf[i] = s;
                self.cos_buf[i] = c;
            }

            let (inv_2q, amp, sqrt_a2) = match self.filter_type {
                BiquadType::Lowpass | BiquadType::Highpass => (1.0 / (2.0 * 10.0f64.powf(cq / 20.0)), 1.0, 0.0),
                BiquadType::Bandpass | BiquadType::Notch | BiquadType::Allpass => (1.0 / (2.0 * cq), 1.0, 0.0),
                BiquadType::Peaking => (1.0 / (2.0 * cq), 10.0f64.powf(cg / 40.0), 0.0),
                BiquadType::Lowshelf | BiquadType::Highshelf => {
                    let a = 10.0f64.powf(cg / 40.0);
                    (0.0, a, (2.0 * a).sqrt())
                }
            };

            let ftype = self.filter_type;
            if in_channels == 1
                && !is_silent
                && let Some(src0) = in_base
            {
                let mut x1 = self.s0.x1;
                let mut x2 = self.s0.x2;
                let mut y1 = self.s0.y1;
                let mut y2 = self.s0.y2;
                match ftype {
                    BiquadType::Lowpass => {
                        for i in 0..count {
                            let cosw0 = self.cos_buf[i];
                            let alpha = self.sin_buf[i] * inv_2q;
                            let inv_a0 = 1.0 / (1.0 + alpha);
                            let b1 = (1.0 - cosw0) * inv_a0;
                            let b0 = b1 * 0.5;
                            let na1 = (2.0 * cosw0) * inv_a0;
                            let na2 = (alpha - 1.0) * inv_a0;
                            let x0 = src0[i] as f64;
                            let ff = b0 * (x0 + x2) + b1 * x1;
                            let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                            x2 = x1;
                            x1 = x0;
                            y2 = y1;
                            y1 = y0;
                            out_base[i] = y0 as f32;
                        }
                    }
                    BiquadType::Bandpass => {
                        for i in 0..count {
                            let cosw0 = self.cos_buf[i];
                            let alpha = self.sin_buf[i] * inv_2q;
                            let inv_a0 = 1.0 / (1.0 + alpha);
                            let b0 = alpha * inv_a0;
                            let na1 = (2.0 * cosw0) * inv_a0;
                            let na2 = (alpha - 1.0) * inv_a0;
                            let x0 = src0[i] as f64;
                            let ff = b0 * (x0 - x2);
                            let y0 = na1.mul_add(y1, na2.mul_add(y2, ff));
                            x2 = x1;
                            x1 = x0;
                            y2 = y1;
                            y1 = y0;
                            out_base[i] = y0 as f32;
                        }
                    }
                    _ => {
                        for i in 0..count {
                            let c = BiquadCoefficients::compute_precomputed(ftype, self.cos_buf[i], self.sin_buf[i], inv_2q, amp, sqrt_a2);
                            let x0 = src0[i] as f64;
                            let ff = c.b0.mul_add(x0, c.b1.mul_add(x1, c.b2 * x2));
                            let y0 = (-c.a1).mul_add(y1, (-c.a2).mul_add(y2, ff));
                            x2 = x1;
                            x1 = x0;
                            y2 = y1;
                            y1 = y0;
                            out_base[i] = y0 as f32;
                        }
                    }
                }
                self.s0 = BiquadState { x1, x2, y1, y2 };
            } else if in_channels == 1 {
                let mut st0 = self.s0;
                for i in 0..count {
                    let c = BiquadCoefficients::compute_precomputed(ftype, self.cos_buf[i], self.sin_buf[i], inv_2q, amp, sqrt_a2);
                    out_base[i] = st0.process(0.0, &c) as f32;
                }
                self.s0 = st0;
            } else if in_channels == 2 {
                let mut st0 = self.s0;
                let mut st1 = self.s1;
                for i in 0..count {
                    let c = BiquadCoefficients::compute_precomputed(ftype, self.cos_buf[i], self.sin_buf[i], inv_2q, amp, sqrt_a2);
                    let (x0, x1) = if !is_silent && let Some(base) = in_base {
                        (base[i] as f64, base[in_stride + i] as f64)
                    } else {
                        (0.0, 0.0)
                    };
                    out_base[i] = st0.process(x0, &c) as f32;
                    out_base[out_stride + i] = st1.process(x1, &c) as f32;
                }
                self.s0 = st0;
                self.s1 = st1;
            } else {
                for i in 0..count {
                    let c = BiquadCoefficients::compute_precomputed(ftype, self.cos_buf[i], self.sin_buf[i], inv_2q, amp, sqrt_a2);
                    let x0 = if is_silent || in_base.is_none() { 0.0 } else { in_base.unwrap()[i] as f64 };
                    out_base[i] = self.s0.process(x0, &c) as f32;
                    let x1 = if is_silent || in_base.is_none() {
                        0.0
                    } else {
                        in_base.unwrap()[in_stride + i] as f64
                    };
                    out_base[out_stride + i] = self.s1.process(x1, &c) as f32;
                    for ch in 2..in_channels {
                        let xc = if is_silent || in_base.is_none() {
                            0.0
                        } else {
                            in_base.unwrap()[ch * in_stride + i] as f64
                        };
                        out_base[ch * out_stride + i] = self.extra_states[ch - 2].process(xc, &c) as f32;
                    }
                }
            }
            return false;
        }

        // General path
        for i in 0..count {
            let base_f = const_f.unwrap_or_else(|| self.fr_scratch[i] as f64);
            let f = if let Some(dm) = detune_mult {
                base_f * dm
            } else {
                base_f * 2.0f64.powf((self.d_scratch[i] as f64) / 1200.0)
            };
            let q_val = const_q.unwrap_or_else(|| self.q_scratch[i] as f64);
            let g_val = const_g.unwrap_or_else(|| self.g_scratch[i] as f64);
            let coeffs = BiquadCoefficients::compute(self.filter_type, f, q_val, g_val, sample_rate);
            let x0 = if is_silent || in_base.is_none() { 0.0 } else { in_base.unwrap()[i] as f64 };
            out_base[i] = self.s0.process(x0, &coeffs) as f32;
            if in_channels >= 2 {
                let x1 = if is_silent || in_base.is_none() {
                    0.0
                } else {
                    in_base.unwrap()[in_stride + i] as f64
                };
                out_base[out_stride + i] = self.s1.process(x1, &coeffs) as f32;
            }
            for ch in 2..in_channels {
                let xc = if is_silent || in_base.is_none() {
                    0.0
                } else {
                    in_base.unwrap()[ch * in_stride + i] as f64
                };
                out_base[ch * out_stride + i] = self.extra_states[ch - 2].process(xc, &coeffs) as f32;
            }
        }
        false
    }

    #[cfg(target_arch = "aarch64")]
    fn process_stereo_const_neon(&mut self, src_l: &[f32], src_r: &[f32], out_base: &mut [f32], out_stride: usize, count: usize, c: &BiquadCoefficients) {
        use core::arch::aarch64::*;
        assert!(src_l.len() >= count && src_r.len() >= count);
        assert!(out_base.len() >= out_stride + count);
        let lp = src_l.as_ptr();
        let rp = src_r.as_ptr();
        let olp = out_base.as_mut_ptr();
        let orp = unsafe { out_base.as_mut_ptr().add(out_stride) };

        unsafe {
            let b0 = vdupq_n_f64(c.b0);
            let b1 = vdupq_n_f64(c.b1);
            let b2 = vdupq_n_f64(c.b2);
            let na1 = vdupq_n_f64(-c.a1);
            let na2 = vdupq_n_f64(-c.a2);

            let mut x1 = vsetq_lane_f64::<1>(self.s1.x1, vdupq_n_f64(self.s0.x1));
            let mut x2 = vsetq_lane_f64::<1>(self.s1.x2, vdupq_n_f64(self.s0.x2));
            let mut y1 = vsetq_lane_f64::<1>(self.s1.y1, vdupq_n_f64(self.s0.y1));
            let mut y2 = vsetq_lane_f64::<1>(self.s1.y2, vdupq_n_f64(self.s0.y2));

            macro_rules! step_lr {
                ($x0:expr) => {{
                    let x0 = $x0;
                    let mut acc = vmulq_f64(b0, x0);
                    acc = vfmaq_f64(acc, b1, x1);
                    acc = vfmaq_f64(acc, b2, x2);
                    acc = vfmaq_f64(acc, na1, y1);
                    let y0 = vfmaq_f64(acc, na2, y2);
                    x2 = x1;
                    x1 = x0;
                    y2 = y1;
                    y1 = y0;
                    y0
                }};
            }

            let mut i = 0usize;
            while i + 4 <= count {
                let l4 = vld1q_f32(lp.add(i));
                let r4 = vld1q_f32(rp.add(i));
                let l01 = vcvt_f64_f32(vget_low_f32(l4));
                let l23 = vcvt_high_f64_f32(l4);
                let r01 = vcvt_f64_f32(vget_low_f32(r4));
                let r23 = vcvt_high_f64_f32(r4);
                let y0 = step_lr!(vtrn1q_f64(l01, r01));
                let y1_v = step_lr!(vtrn2q_f64(l01, r01));
                let y2_v = step_lr!(vtrn1q_f64(l23, r23));
                let y3 = step_lr!(vtrn2q_f64(l23, r23));

                let out_l01 = vcvt_f32_f64(vtrn1q_f64(y0, y1_v));
                let out_r01 = vcvt_f32_f64(vtrn2q_f64(y0, y1_v));
                let out_l23 = vcvt_f32_f64(vtrn1q_f64(y2_v, y3));
                let out_r23 = vcvt_f32_f64(vtrn2q_f64(y2_v, y3));
                vst1q_f32(olp.add(i), vcombine_f32(out_l01, out_l23));
                vst1q_f32(orp.add(i), vcombine_f32(out_r01, out_r23));
                i += 4;
            }
            while i < count {
                let x0 = vsetq_lane_f64::<1>(*rp.add(i) as f64, vdupq_n_f64(*lp.add(i) as f64));
                let y0 = step_lr!(x0);
                *olp.add(i) = vgetq_lane_f64::<0>(y0) as f32;
                *orp.add(i) = vgetq_lane_f64::<1>(y0) as f32;
                i += 1;
            }

            self.s0 = BiquadState {
                x1: vgetq_lane_f64::<0>(x1),
                x2: vgetq_lane_f64::<0>(x2),
                y1: vgetq_lane_f64::<0>(y1),
                y2: vgetq_lane_f64::<0>(y2),
            };
            self.s1 = BiquadState {
                x1: vgetq_lane_f64::<1>(x1),
                x2: vgetq_lane_f64::<1>(x2),
                y1: vgetq_lane_f64::<1>(y1),
                y2: vgetq_lane_f64::<1>(y2),
            };
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn mag(c: &BiquadCoefficients, w: f64) -> f64 {
        let (re, im) = c.response(w);
        re.hypot(im)
    }

    #[test]
    fn cookbook_properties_all_8_types() {
        let sr = 48_000.0;
        for q in [0.3, 1.0, 5.0, 12.0] {
            let lp = BiquadCoefficients::compute(BiquadType::Lowpass, 1000.0, q, 0.0, sr);
            assert!((mag(&lp, 0.0) - 1.0).abs() < 1e-9);
            assert!(mag(&lp, PI) < 1e-9);

            let hp = BiquadCoefficients::compute(BiquadType::Highpass, 1000.0, q, 0.0, sr);
            assert!(mag(&hp, 0.0) < 1e-9);
            assert!((mag(&hp, PI) - 1.0).abs() < 1e-9);
        }
        let w0 = 2.0 * PI * 1000.0 / sr;
        let bp = BiquadCoefficients::compute(BiquadType::Bandpass, 1000.0, 2.0, 0.0, sr);
        assert!(mag(&bp, 0.0) < 1e-6 && mag(&bp, PI) < 1e-6);
        assert!(mag(&bp, w0) > mag(&bp, w0 * 2.0) && mag(&bp, w0) > mag(&bp, w0 * 0.5));

        let notch = BiquadCoefficients::compute(BiquadType::Notch, 1000.0, 2.0, 0.0, sr);
        assert!(mag(&notch, w0) < 0.2 && (mag(&notch, 0.0) - 1.0).abs() < 1e-6 && (mag(&notch, PI) - 1.0).abs() < 1e-6);

        let ap = BiquadCoefficients::compute(BiquadType::Allpass, 1000.0, 1.0, 0.0, sr);
        for k in 1..10 {
            assert!((mag(&ap, (k as f64) * 0.3) - 1.0).abs() < 1e-6);
        }

        let pk0 = BiquadCoefficients::compute(BiquadType::Peaking, 1200.0, 1.0, 0.0, sr);
        assert!((mag(&pk0, 0.5) - 1.0).abs() < 1e-9);

        let ls = BiquadCoefficients::compute(BiquadType::Lowshelf, 500.0, 1.0, 12.0, sr);
        assert!(mag(&ls, 0.0) > 3.5 && (mag(&ls, PI) - 1.0).abs() < 0.05);

        let hs = BiquadCoefficients::compute(BiquadType::Highshelf, 4000.0, 1.0, 12.0, sr);
        assert!(mag(&hs, PI) > 3.5 && (mag(&hs, 0.0) - 1.0).abs() < 0.05);
    }

    #[cfg(target_arch = "aarch64")]
    #[test]
    fn stereo_const_neon_matches_scalar_within_1e6() {
        let sr = 48_000.0;
        let count = 131;
        let in_l: Vec<f32> = (0..count).map(|i| (i as f32 * 0.17).sin() * 0.6).collect();
        let in_r: Vec<f32> = (0..count).map(|i| (i as f32 * 0.29).cos() * 0.5).collect();
        let mut in_buf = Vec::with_capacity(count * 2);
        in_buf.extend_from_slice(&in_l);
        in_buf.extend_from_slice(&in_r);

        for ftype in [
            BiquadType::Lowpass,
            BiquadType::Highpass,
            BiquadType::Bandpass,
            BiquadType::Notch,
            BiquadType::Allpass,
            BiquadType::Peaking,
            BiquadType::Lowshelf,
            BiquadType::Highshelf,
        ] {
            let mut node = BiquadNode::new();
            node.filter_type = ftype;
            node.frequency.set_value_at_time(1200.0, 0.0);
            node.q.set_value_at_time(1.5, 0.0);
            node.gain.set_value_at_time(6.0, 0.0);
            let const_eval = |val: f64| ParamEvaluator {
                default_value: val,
                events: Vec::new(),
                is_static_constant: true,
                static_value: val,
                has_modulators: false,
                modulation_buffer: Vec::new(),
                modulation_count: 0,
                cursor: 0,
            };
            let mut out_neon = vec![0.0f32; count * 2];
            let mut fe = const_eval(1200.0);
            let mut qe = const_eval(1.5);
            let mut ge = const_eval(6.0);
            let mut de = const_eval(0.0);
            node.process_block(
                Some(&in_buf),
                count,
                2,
                false,
                &mut out_neon,
                count,
                count,
                0,
                sr,
                &mut fe,
                &mut qe,
                &mut ge,
                &mut de,
            );

            let coeffs = BiquadCoefficients::compute(ftype, 1200.0, 1.5, 6.0, sr);
            let mut st_l = BiquadState::default();
            let mut st_r = BiquadState::default();
            for i in 0..count {
                let ref_l = st_l.process(in_l[i] as f64, &coeffs) as f32;
                let ref_r = st_r.process(in_r[i] as f64, &coeffs) as f32;
                assert!((out_neon[i] - ref_l).abs() < 1e-6);
                assert!((out_neon[count + i] - ref_r).abs() < 1e-6);
            }
        }
    }
}
