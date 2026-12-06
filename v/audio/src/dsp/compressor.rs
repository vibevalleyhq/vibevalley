// compressor.rs: Chromium/WebKit DynamicsCompressorNode port in f32.

use std::f32::consts::FRAC_PI_2;

use crate::dsp::codes::ParamDefault;
use crate::dsp::param::{AudioParam, ParamEvaluator};

const PRE_DELAY_TIME: f32 = 0.006;
const RELEASE_ZONE1: f32 = 0.09;
const RELEASE_ZONE2: f32 = 0.16;
const RELEASE_ZONE3: f32 = 0.42;
const RELEASE_ZONE4: f32 = 0.98;
const SAT_RELEASE_TIME: f32 = 0.0025;
const MAX_PRE_DELAY_FRAMES: usize = 1024;
const MAX_PRE_DELAY_FRAMES_MASK: usize = 1023;
const DEFAULT_PRE_DELAY_FRAMES: usize = 256;
const DIVISION_FRAMES: usize = 32;

#[inline]
fn two_db_linear() -> f32 {
    10.0f32.powf(-0.1)
}

#[inline]
fn linear_to_decibels(linear: f32) -> f32 {
    20.0 * linear.max(1e-8).log10()
}

#[inline]
fn decibels_to_linear(db: f32) -> f32 {
    10.0f32.powf(0.05 * db)
}

#[inline]
fn ensure_finite(x: f32, fallback: f32) -> f32 {
    if x.is_finite() { x } else { fallback }
}

pub struct DynamicsCompressor {
    sample_rate: f32,
    sat_release_frames: f32,
    min_sat_release_rate: f32,
    pre_delay: Vec<f32>,
    pre_delay_channels: usize,
    pre_delay_read_index: usize,
    pre_delay_write_index: usize,
    last_pre_delay_frames: usize,
    detector_average: f32,
    compressor_gain: f32,
    db_max_attack_compression_diff: f32,

    db_threshold: f32,
    db_knee: f32,
    ratio: f32,
    linear_threshold: f32,
    slope: f32,
    db_knee_threshold: f32,
    knee_threshold_linear: f32,
    db_y_knee_threshold: f32,
    k: f32,
    linear_post_gain: f32,

    cached_release_time: f32,
    poly_a: f32,
    poly_b: f32,
    poly_c: f32,
    poly_d: f32,
    poly_e: f32,

    angle_scratch: [f32; DIVISION_FRAMES],
    warp_scratch: [f32; DIVISION_FRAMES],
}

impl DynamicsCompressor {
    pub fn new(sample_rate: f64, channels: usize) -> Self {
        let sr = sample_rate as f32;
        let sat_frames = SAT_RELEASE_TIME * sr;
        let min_sat_release_rate = decibels_to_linear(2.0 / sat_frames) - 1.0;
        let pd_channels = channels.max(2);
        let mut comp = Self {
            sample_rate: sr,
            sat_release_frames: sat_frames,
            min_sat_release_rate,
            pre_delay: vec![0.0; pd_channels * MAX_PRE_DELAY_FRAMES],
            pre_delay_channels: pd_channels,
            pre_delay_read_index: 0,
            pre_delay_write_index: DEFAULT_PRE_DELAY_FRAMES,
            last_pre_delay_frames: DEFAULT_PRE_DELAY_FRAMES,
            detector_average: 0.0,
            compressor_gain: 1.0,
            db_max_attack_compression_diff: -1.0,
            db_threshold: f32::NAN,
            db_knee: f32::NAN,
            ratio: f32::NAN,
            linear_threshold: 0.0,
            slope: 0.0,
            db_knee_threshold: 0.0,
            knee_threshold_linear: 0.0,
            db_y_knee_threshold: 0.0,
            k: 5.0,
            linear_post_gain: 1.0,
            cached_release_time: f32::NAN,
            poly_a: 0.0,
            poly_b: 0.0,
            poly_c: 0.0,
            poly_d: 0.0,
            poly_e: 0.0,
            angle_scratch: [0.0; DIVISION_FRAMES],
            warp_scratch: [0.0; DIVISION_FRAMES],
        };
        comp.set_pre_delay_time(PRE_DELAY_TIME);
        comp
    }

    #[inline]
    fn knee_curve(&self, x: f32, k: f32) -> f32 {
        if x < self.linear_threshold {
            return x;
        }
        self.linear_threshold + (1.0 - (-k * (x - self.linear_threshold)).exp()) / k
    }

    #[inline]
    fn saturate(&self, x: f32, k: f32) -> f32 {
        if x < self.knee_threshold_linear {
            return self.knee_curve(x, k);
        }
        let db_x = linear_to_decibels(x);
        let db_y = self.db_y_knee_threshold + self.slope * (db_x - self.db_knee_threshold);
        decibels_to_linear(db_y)
    }

    fn k_at_slope(&self, desired_slope: f32) -> f32 {
        let db_x = self.db_threshold + self.db_knee;
        let x = decibels_to_linear(db_x);
        let mut x2 = 1.0f32;
        let mut db_x2 = 0.0f32;
        if !(x < self.linear_threshold) {
            x2 = x * 1.001;
            db_x2 = linear_to_decibels(x2);
        }
        let mut min_k = 0.1f32;
        let mut max_k = 10000.0f32;
        let mut kk = 5.0f32;
        let mut slope_at = 1.0f32;
        for _ in 0..15 {
            if !(x < self.linear_threshold) {
                let db_y = linear_to_decibels(self.knee_curve(x, kk));
                let db_y2 = linear_to_decibels(self.knee_curve(x2, kk));
                slope_at = (db_y2 - db_y) / (db_x2 - db_x);
            }
            if slope_at < desired_slope {
                max_k = kk;
            } else {
                min_k = kk;
            }
            kk = (min_k * max_k).sqrt();
        }
        kk
    }

    fn update_static_curve_parameters(&mut self, db_threshold: f32, db_knee: f32, ratio: f32) {
        if db_threshold == self.db_threshold && db_knee == self.db_knee && ratio == self.ratio {
            return;
        }
        self.db_threshold = db_threshold;
        self.linear_threshold = decibels_to_linear(db_threshold);
        self.db_knee = db_knee;
        self.ratio = ratio;
        self.slope = 1.0 / ratio;
        let kk = self.k_at_slope(1.0 / ratio);
        self.db_knee_threshold = db_threshold + db_knee;
        self.knee_threshold_linear = decibels_to_linear(self.db_knee_threshold);
        self.db_y_knee_threshold = linear_to_decibels(self.knee_curve(self.knee_threshold_linear, kk));
        self.k = kk;
        self.linear_post_gain = (1.0 / self.saturate(1.0, kk)).powf(0.6);
    }

    fn update_release_polynomial(&mut self, release_time: f32) {
        if release_time == self.cached_release_time {
            return;
        }
        self.cached_release_time = release_time;
        let release_frames = self.sample_rate * release_time;
        let y1 = release_frames * RELEASE_ZONE1;
        let y2 = release_frames * RELEASE_ZONE2;
        let y3 = release_frames * RELEASE_ZONE3;
        let y4 = release_frames * RELEASE_ZONE4;
        self.poly_a = 0.9999999999999998 * y1 + 1.8432219684323923e-16 * y2 - 1.9373394351676423e-16 * y3 + 8.824516011816245e-18 * y4;
        self.poly_b = -1.5788320352845888 * y1 + 2.3305837032074286 * y2 - 0.9141194204840429 * y3 + 0.1623677525612032 * y4;
        self.poly_c = 0.5334142869106424 * y1 - 1.272736789213631 * y2 + 0.9258856042207512 * y3 - 0.18656310191776226 * y4;
        self.poly_d = 0.08783463138207234 * y1 - 0.1694162967925622 * y2 + 0.08588057951595272 * y3 - 0.00429891410546283 * y4;
        self.poly_e = -0.042416883008123074 * y1 + 0.1115693827987602 * y2 - 0.09764676325265872 * y3 + 0.028494263462021576 * y4;
    }

    fn set_pre_delay_time(&mut self, pre_delay_time: f32) {
        let frames = ((pre_delay_time * self.sample_rate) as usize).min(MAX_PRE_DELAY_FRAMES - 1);
        if frames == self.last_pre_delay_frames {
            return;
        }
        self.last_pre_delay_frames = frames;
        self.pre_delay.fill(0.0);
        self.pre_delay_read_index = 0;
        self.pre_delay_write_index = frames;
    }

    #[inline]
    fn division_envelope(&mut self, attack_frames: f32) -> (f32, f32) {
        self.detector_average = ensure_finite(self.detector_average, 1.0);
        let desired_gain = self.detector_average;
        let scaled_desired_gain = if desired_gain == 1.0 {
            1.0
        } else {
            desired_gain.asin() / std::f32::consts::PI * 2.0
        };

        let is_releasing = scaled_desired_gain > self.compressor_gain;
        let mut db_compression_diff = if scaled_desired_gain == 0.0 {
            if is_releasing { -1.0 } else { 1.0 }
        } else if self.compressor_gain == scaled_desired_gain {
            0.0
        } else {
            linear_to_decibels(self.compressor_gain / scaled_desired_gain)
        };

        let envelope_rate = if is_releasing {
            self.db_max_attack_compression_diff = -1.0;
            db_compression_diff = ensure_finite(db_compression_diff, -1.0);
            let mut x = db_compression_diff.clamp(-12.0, 0.0);
            x = 0.25 * (x + 12.0);
            let x2 = x * x;
            let x3 = x2 * x;
            let x4 = x2 * x2;
            let calc_release_frames = self.poly_a + self.poly_b * x + self.poly_c * x2 + self.poly_d * x3 + self.poly_e * x4;
            let db_per_frame = 5.0 / calc_release_frames;
            decibels_to_linear(db_per_frame)
        } else {
            db_compression_diff = ensure_finite(db_compression_diff, 1.0);
            if self.db_max_attack_compression_diff == -1.0 || self.db_max_attack_compression_diff < db_compression_diff {
                self.db_max_attack_compression_diff = db_compression_diff;
            }
            let db_eff_atten_diff = self.db_max_attack_compression_diff.max(0.5);
            let x = 0.25 / db_eff_atten_diff;
            1.0 - x.powf(1.0 / attack_frames)
        };
        (scaled_desired_gain, envelope_rate)
    }

    pub fn process_stereo_raw(
        &mut self,
        in_l: Option<&[f32]>,
        in_r: Option<&[f32]>,
        out_l: &mut [f32],
        out_r: &mut [f32],
        count: usize,
        db_threshold: f32,
        db_knee: f32,
        ratio: f32,
        attack_time: f32,
        release_time: f32,
    ) {
        if self.pre_delay_channels < 2 {
            self.pre_delay_channels = 2;
            self.pre_delay = vec![0.0; 2 * MAX_PRE_DELAY_FRAMES];
        }
        self.update_static_curve_parameters(db_threshold, db_knee, ratio);
        self.update_release_polynomial(release_time);

        let kk = self.k;
        let post_gain = self.linear_post_gain;
        let attack_frames = attack_time.max(0.001) * self.sample_rate;
        let inv_sat_release = 1.0 / self.sat_release_frames;
        let min_sat_rate = self.min_sat_release_rate;
        let linear_thresh = self.linear_threshold.min(self.knee_threshold_linear);
        let two_db_lin = two_db_linear();

        let mut frame_index = 0usize;
        while frame_index < count {
            let (scaled_desired_gain, envelope_rate) = self.division_envelope(attack_frames);
            let mut pre_read_index = self.pre_delay_read_index;
            let mut pre_write_index = self.pre_delay_write_index;
            let mut local_detector = self.detector_average;
            let mut local_gain = self.compressor_gain;
            let loop_frames = DIVISION_FRAMES.min(count - frame_index);
            let start_frame = frame_index;
            let end_frame = frame_index + loop_frames;
            let env_lt_1 = envelope_rate < 1.0;

            // Phase 1: push into pre-delay ring & update detector
            if let (Some(src_l), Some(src_r)) = (in_l, in_r) {
                let mut max_l = 0.0f32;
                let mut max_r = 0.0f32;
                for f in start_frame..end_frame {
                    max_l = max_l.max(src_l[f].abs());
                    max_r = max_r.max(src_r[f].abs());
                }
                if max_l.max(max_r) < linear_thresh {
                    let mut w = pre_write_index;
                    for f in start_frame..end_frame {
                        self.pre_delay[w] = src_l[f];
                        self.pre_delay[MAX_PRE_DELAY_FRAMES + w] = src_r[f];
                        w = (w + 1) & MAX_PRE_DELAY_FRAMES_MASK;
                    }
                    pre_write_index = w;
                    if local_detector < 1.0 {
                        for _ in 0..loop_frames {
                            local_detector += (1.0 - local_detector) * min_sat_rate;
                            local_detector = local_detector.min(1.0);
                            if !local_detector.is_finite() {
                                local_detector = 1.0;
                            }
                        }
                    }
                } else {
                    let mut w = pre_write_index;
                    for f in start_frame..end_frame {
                        let ul = src_l[f];
                        let ur = src_r[f];
                        self.pre_delay[w] = ul;
                        self.pre_delay[MAX_PRE_DELAY_FRAMES + w] = ur;
                        w = (w + 1) & MAX_PRE_DELAY_FRAMES_MASK;
                        let abs_input = ul.abs().max(ur.abs());
                        let attenuation = if abs_input < linear_thresh {
                            1.0
                        } else if abs_input <= 0.0001 {
                            1.0
                        } else {
                            self.saturate(abs_input, kk) / abs_input
                        };
                        if attenuation > local_detector {
                            let sat_rate = if attenuation >= two_db_lin {
                                min_sat_rate
                            } else {
                                decibels_to_linear(-linear_to_decibels(attenuation) * inv_sat_release) - 1.0
                            };
                            local_detector += (attenuation - local_detector) * sat_rate;
                        } else {
                            local_detector = attenuation;
                        }
                        local_detector = local_detector.min(1.0);
                        if !local_detector.is_finite() {
                            local_detector = 1.0;
                        }
                    }
                    pre_write_index = w;
                }
            } else {
                let mut w = pre_write_index;
                for _ in 0..loop_frames {
                    self.pre_delay[w] = 0.0;
                    self.pre_delay[MAX_PRE_DELAY_FRAMES + w] = 0.0;
                    w = (w + 1) & MAX_PRE_DELAY_FRAMES_MASK;
                }
                pre_write_index = w;
                if local_detector < 1.0 {
                    for _ in 0..loop_frames {
                        local_detector += (1.0 - local_detector) * min_sat_rate;
                        local_detector = local_detector.min(1.0);
                        if !local_detector.is_finite() {
                            local_detector = 1.0;
                        }
                    }
                }
            }

            // Phase 2: gain ramp & warp
            if local_gain == 1.0 && (!env_lt_1 || scaled_desired_gain == 1.0) {
                let mut r = pre_read_index;
                for f in start_frame..end_frame {
                    out_l[f] = self.pre_delay[r] * post_gain;
                    out_r[f] = self.pre_delay[MAX_PRE_DELAY_FRAMES + r] * post_gain;
                    r = (r + 1) & MAX_PRE_DELAY_FRAMES_MASK;
                }
                pre_read_index = r;
            } else {
                if env_lt_1 {
                    for j in 0..loop_frames {
                        local_gain += (scaled_desired_gain - local_gain) * envelope_rate;
                        self.angle_scratch[j] = FRAC_PI_2 * local_gain;
                    }
                } else {
                    for j in 0..loop_frames {
                        local_gain = (local_gain * envelope_rate).min(1.0);
                        self.angle_scratch[j] = FRAC_PI_2 * local_gain;
                    }
                }
                for j in 0..loop_frames {
                    self.warp_scratch[j] = self.angle_scratch[j].sin() * post_gain;
                }
                let mut r = pre_read_index;
                for j in 0..loop_frames {
                    let g = self.warp_scratch[j];
                    out_l[start_frame + j] = self.pre_delay[r] * g;
                    out_r[start_frame + j] = self.pre_delay[MAX_PRE_DELAY_FRAMES + r] * g;
                    r = (r + 1) & MAX_PRE_DELAY_FRAMES_MASK;
                }
                pre_read_index = r;
            }

            frame_index = end_frame;
            self.pre_delay_read_index = pre_read_index;
            self.pre_delay_write_index = pre_write_index;
            self.detector_average = local_detector;
            self.compressor_gain = local_gain;
        }
    }
}

pub struct CompressorNode {
    pub threshold: AudioParam,
    pub knee: AudioParam,
    pub ratio: AudioParam,
    pub attack: AudioParam,
    pub release: AudioParam,
    dsp: Option<DynamicsCompressor>,
}

impl CompressorNode {
    pub fn new() -> Self {
        Self {
            threshold: AudioParam::new(ParamDefault::COMPRESSOR_THRESHOLD),
            knee: AudioParam::new(ParamDefault::COMPRESSOR_KNEE),
            ratio: AudioParam::new(ParamDefault::COMPRESSOR_RATIO),
            attack: AudioParam::new(ParamDefault::COMPRESSOR_ATTACK),
            release: AudioParam::new(ParamDefault::COMPRESSOR_RELEASE),
            dsp: None,
        }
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
        thresh_eval: &mut ParamEvaluator,
        knee_eval: &mut ParamEvaluator,
        ratio_eval: &mut ParamEvaluator,
        attack_eval: &mut ParamEvaluator,
        release_eval: &mut ParamEvaluator,
    ) -> bool {
        let dsp = self.dsp.get_or_insert_with(|| DynamicsCompressor::new(sample_rate, 2));
        let t0 = (start_frame as f64) / sample_rate;
        let in_l = if is_silent { None } else { in_base.map(|b| &b[..count]) };
        let in_r = if is_silent {
            None
        } else {
            in_base.map(|b| if in_channels >= 2 { &b[in_stride..in_stride + count] } else { &b[..count] })
        };
        let (out_l, out_rest) = out_base.split_at_mut(out_stride);
        dsp.process_stereo_raw(
            in_l,
            in_r,
            &mut out_l[..count],
            &mut out_rest[..count],
            count,
            thresh_eval.k_rate_value(t0) as f32,
            knee_eval.k_rate_value(t0) as f32,
            ratio_eval.k_rate_value(t0) as f32,
            attack_eval.k_rate_value(t0) as f32,
            release_eval.k_rate_value(t0) as f32,
        );
        false
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn rms(xs: &[f32]) -> f32 {
        let s: f32 = xs.iter().map(|x| x * x).sum();
        (s / xs.len() as f32).sqrt()
    }

    fn run_sine(amplitude: f32) -> Vec<f32> {
        let sr = 48_000.0;
        let mut comp = DynamicsCompressor::new(sr, 2);
        let n = (0.5 * sr) as usize;
        let signal: Vec<f32> = (0..n)
            .map(|i| amplitude * ((2.0 * std::f64::consts::PI * 300.0 * i as f64 / sr).sin() as f32))
            .collect();
        let mut out = vec![0.0f32; n];
        let mut out_r = vec![0.0f32; 128];
        for i in (0..n).step_by(128) {
            let count = 128.min(n - i);
            let slice = &signal[i..i + count];
            comp.process_stereo_raw(
                Some(slice),
                Some(slice),
                &mut out[i..i + count],
                &mut out_r[..count],
                count,
                -24.0,
                30.0,
                12.0,
                0.003,
                0.25,
            );
        }
        out
    }

    #[test]
    fn compressor_attenuates_loud_more_than_quiet() {
        let quiet = run_sine(0.05);
        let loud = run_sine(0.9);
        let quiet_tail = &quiet[quiet.len() * 3 / 4..];
        let loud_tail = &loud[loud.len() * 3 / 4..];
        assert!(rms(quiet_tail) / 0.05 > rms(loud_tail) / 0.9);

        let hot = run_sine(1.0);
        assert!(hot.iter().all(|x| x.is_finite() && x.abs() < 1.5));
    }
}
