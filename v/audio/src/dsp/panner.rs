// panner.rs: StereoPannerNode equal-power panning per Web Audio spec.

use std::f64::consts::FRAC_PI_2;

use crate::dsp::codes::ParamDefault;
use crate::dsp::param::{AudioParam, ParamEvaluator};

#[inline]
pub fn panner_gains(pan: f64, stereo_input: bool) -> (f64, f64) {
    let p = pan.clamp(-1.0, 1.0);
    let x = if stereo_input { if p <= 0.0 { p + 1.0 } else { p } } else { (p + 1.0) * 0.5 };
    let angle = x * FRAC_PI_2;
    (angle.cos(), angle.sin())
}

#[inline]
pub fn apply_mono(pan: f64, sample: f64) -> (f64, f64) {
    let (gl, gr) = panner_gains(pan, false);
    (sample * gl, sample * gr)
}

#[inline]
pub fn apply_stereo(pan: f64, left: f64, right: f64) -> (f64, f64) {
    let p = pan.clamp(-1.0, 1.0);
    let (gl, gr) = panner_gains(p, true);
    if p <= 0.0 {
        (left + right * gl, right * gr)
    } else {
        (left * gl, right + left * gr)
    }
}

pub struct PannerNode {
    pub pan: AudioParam,
    scratch: Vec<f32>,
    has_cached_pan: bool,
    cached_pan: f64,
    cached_stereo_in: bool,
    cached_gl: f32,
    cached_gr: f32,
}

impl PannerNode {
    pub fn new() -> Self {
        Self {
            pan: AudioParam::new(ParamDefault::PANNER_PAN),
            scratch: vec![0.0; 128],
            has_cached_pan: false,
            cached_pan: 0.0,
            cached_stereo_in: false,
            cached_gl: 0.0,
            cached_gr: 0.0,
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
        pan_eval: &mut ParamEvaluator,
    ) -> bool {
        let Some(src) = in_base else {
            return true;
        };
        if is_silent || count == 0 {
            return true;
        }
        let stereo_in = in_channels >= 2;
        let in_l = &src[..count];
        let in_r = if stereo_in { Some(&src[in_stride..in_stride + count]) } else { None };
        let (out_l, out_rest) = out_base.split_at_mut(out_stride);
        let out_l = &mut out_l[..count];
        let out_r = &mut out_rest[..count];

        let t0 = (start_frame as f64) / sample_rate;
        if let Some(constant_pan) = pan_eval.constant_value(t0, count, sample_rate) {
            let p = constant_pan.clamp(-1.0, 1.0);
            let (gl, gr) = if self.has_cached_pan && self.cached_pan == p && self.cached_stereo_in == stereo_in {
                (self.cached_gl, self.cached_gr)
            } else {
                let (gl_d, gr_d) = panner_gains(p, stereo_in);
                let gl = gl_d as f32;
                let gr = gr_d as f32;
                self.has_cached_pan = true;
                self.cached_pan = p;
                self.cached_stereo_in = stereo_in;
                self.cached_gl = gl;
                self.cached_gr = gr;
                (gl, gr)
            };
            if let Some(in_r) = in_r {
                if p <= 0.0 {
                    for i in 0..count {
                        out_l[i] = in_l[i] + in_r[i] * gl;
                        out_r[i] = in_r[i] * gr;
                    }
                } else {
                    for i in 0..count {
                        out_l[i] = in_l[i] * gl;
                        out_r[i] = in_r[i] + in_l[i] * gr;
                    }
                }
            } else {
                for i in 0..count {
                    out_l[i] = in_l[i] * gl;
                    out_r[i] = in_l[i] * gr;
                }
            }
            return false;
        }

        if self.scratch.len() < count {
            self.scratch.resize(count, 0.0);
        }
        pan_eval.render(t0, count, sample_rate, &mut self.scratch[..count]);
        if let Some(in_r) = in_r {
            for i in 0..count {
                let (l, r) = apply_stereo(self.scratch[i] as f64, in_l[i] as f64, in_r[i] as f64);
                out_l[i] = l as f32;
                out_r[i] = r as f32;
            }
        } else {
            for i in 0..count {
                let (l, r) = apply_mono(self.scratch[i] as f64, in_l[i] as f64);
                out_l[i] = l as f32;
                out_r[i] = r as f32;
            }
        }
        false
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn equal_power_and_stereo_laws() {
        let (l, r) = panner_gains(0.0, false);
        assert!((l - r).abs() < 1e-12);
        assert!((l * l + r * r - 1.0).abs() < 1e-9);
        assert!((l - std::f64::consts::FRAC_1_SQRT_2).abs() < 1e-9);

        let (sl, sr) = apply_stereo(0.0, 0.4, 0.6);
        assert!((sl - 0.4).abs() < 1e-9 && (sr - 0.6).abs() < 1e-9);

        let (pl, pr) = apply_stereo(0.5, 1.0, 0.0);
        let (gl, gr) = panner_gains(0.5, true);
        assert!((pl - gl).abs() < 1e-9 && (pr - gr).abs() < 1e-9);
    }
}
