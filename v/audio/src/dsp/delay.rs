// delay.rs: deterministic ring-buffer delay line with linear fractional-sample interpolation and 128-frame cycle support.

use crate::dsp::codes::ParamDefault;
use crate::dsp::param::{AudioParam, ParamEvaluator};

pub const DEFAULT_MAX_DELAY_TIME: f64 = 1.0;
pub const MAX_ALLOWED_DELAY_TIME: f64 = 180.0;
const CYCLE_MIN_DELAY_SAMPLES: f64 = 128.0;

pub struct DelayNode {
    pub max_delay_time: f64,
    pub delay_time: AudioParam,
    buffer_length: usize,
    ring: Vec<Vec<f32>>,
    active_channels: usize,
    write_index: usize,
    non_zero_remaining: usize,
    delay_scratch: Vec<f32>,
}

impl DelayNode {
    pub fn new(max_delay_time: f64, sample_rate: f64) -> Self {
        let max_samples = ((max_delay_time * sample_rate).ceil() as isize).max(1) as usize;
        let buf_len = max_samples.max(128) + 2;
        Self {
            max_delay_time,
            delay_time: AudioParam::new(ParamDefault::DELAY_DELAY_TIME),
            buffer_length: buf_len,
            ring: vec![vec![0.0; buf_len]; 2],
            active_channels: 1,
            write_index: 0,
            non_zero_remaining: 0,
            delay_scratch: vec![0.0; 128],
        }
    }

    #[inline]
    pub fn is_drained(&self) -> bool {
        self.non_zero_remaining == 0
    }

    #[inline]
    pub fn output_channel_count(&self) -> usize {
        self.active_channels
    }

    fn ensure_channels(&mut self, count: usize) {
        let needed = count.max(1);
        while self.ring.len() < needed {
            self.ring.push(vec![0.0; self.buffer_length]);
        }
        if needed > self.active_channels {
            self.active_channels = needed;
        }
    }

    /// Raw non-cyclic processing for `AudioGraph::render()`. Returns `true` when output is silent.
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
        delay_eval: &mut ParamEvaluator,
    ) -> bool {
        self.ensure_channels(in_channels);
        if is_silent && self.non_zero_remaining == 0 {
            return true;
        }
        if !is_silent {
            self.non_zero_remaining = self.buffer_length;
        } else {
            self.non_zero_remaining = self.non_zero_remaining.saturating_sub(count);
        }

        let max_samples = self.max_delay_time * sample_rate;
        let buf_len = self.buffer_length;
        let t0 = (start_frame as f64) / sample_rate;

        if let Some(const_delay) = delay_eval.constant_value(t0, count, sample_rate) {
            let d = (const_delay * sample_rate).clamp(0.0, max_samples);
            let i0 = d as usize;
            let frac = (d - (i0 as f64)) as f32;
            let w = self.write_index;
            for c in 0..in_channels {
                let in_ch = if !is_silent && let Some(base) = in_base {
                    Some(&base[c * in_stride..c * in_stride + count])
                } else {
                    None
                };
                let out_ch = &mut out_base[c * out_stride..c * out_stride + count];
                let r = &mut self.ring[c];
                let mut wc = w;
                for i in 0..count {
                    r[wc] = in_ch.map_or(0.0, |src| src[i]);
                    let idx0 = if wc >= i0 { wc - i0 } else { wc + buf_len - i0 };
                    let idx1 = if idx0 >= 1 { idx0 - 1 } else { buf_len - 1 };
                    let s0 = r[idx0];
                    out_ch[i] = s0 + (r[idx1] - s0) * frac;
                    wc += 1;
                    if wc == buf_len {
                        wc = 0;
                    }
                }
            }
            let mut w_next = w + count;
            while w_next >= buf_len {
                w_next -= buf_len;
            }
            self.write_index = w_next;
            return false;
        }

        if self.delay_scratch.len() < count {
            self.delay_scratch.resize(count, 0.0);
        }
        delay_eval.render(t0, count, sample_rate, &mut self.delay_scratch[..count]);
        let w = self.write_index;
        for c in 0..in_channels {
            let in_ch = if !is_silent && let Some(base) = in_base {
                Some(&base[c * in_stride..c * in_stride + count])
            } else {
                None
            };
            let out_ch = &mut out_base[c * out_stride..c * out_stride + count];
            let r = &mut self.ring[c];
            let mut wc = w;
            for i in 0..count {
                let d = ((self.delay_scratch[i] as f64) * sample_rate).clamp(0.0, max_samples);
                let i0 = d as usize;
                let frac = (d - (i0 as f64)) as f32;
                let idx0 = if wc >= i0 { wc - i0 } else { wc + buf_len - i0 };
                let idx1 = if idx0 >= 1 { idx0 - 1 } else { buf_len - 1 };
                r[wc] = in_ch.map_or(0.0, |src| src[i]);
                let s0 = r[idx0];
                out_ch[i] = s0 + (r[idx1] - s0) * frac;
                wc += 1;
                if wc == buf_len {
                    wc = 0;
                }
            }
        }
        let mut w_next = w + count;
        while w_next >= buf_len {
            w_next -= buf_len;
        }
        self.write_index = w_next;
        false
    }

    /// Cyclic Phase 1 read (enforcing 128-sample minimum delay in feedback cycles) without advancing `write_index`.
    pub fn read_cycle_block(
        &mut self,
        out_base: &mut [f32],
        out_stride: usize,
        count: usize,
        start_frame: usize,
        sample_rate: f64,
        delay_eval: &mut ParamEvaluator,
    ) -> bool {
        if self.non_zero_remaining == 0 {
            return true;
        }
        let channels = self.active_channels;
        let min_samples = CYCLE_MIN_DELAY_SAMPLES;
        let max_samples = (self.max_delay_time * sample_rate).max(min_samples);
        let buf_len = self.buffer_length;
        let t0 = (start_frame as f64) / sample_rate;
        let w = self.write_index;

        if let Some(const_delay) = delay_eval.constant_value(t0, count, sample_rate) {
            let d = (const_delay * sample_rate).clamp(min_samples, max_samples);
            let i0 = d as usize;
            let frac = (d - (i0 as f64)) as f32;
            for c in 0..channels {
                let out_ch = &mut out_base[c * out_stride..c * out_stride + count];
                let r = &self.ring[c];
                let mut wc = w;
                for out in out_ch.iter_mut() {
                    let idx0 = if wc >= i0 { wc - i0 } else { wc + buf_len - i0 };
                    let idx1 = if idx0 >= 1 { idx0 - 1 } else { buf_len - 1 };
                    let s0 = r[idx0];
                    *out = s0 + (r[idx1] - s0) * frac;
                    wc += 1;
                    if wc == buf_len {
                        wc = 0;
                    }
                }
            }
            return false;
        }

        if self.delay_scratch.len() < count {
            self.delay_scratch.resize(count, 0.0);
        }
        delay_eval.render(t0, count, sample_rate, &mut self.delay_scratch[..count]);
        for c in 0..channels {
            let out_ch = &mut out_base[c * out_stride..c * out_stride + count];
            let r = &self.ring[c];
            let mut wc = w;
            for i in 0..count {
                let d = ((self.delay_scratch[i] as f64) * sample_rate).clamp(min_samples, max_samples);
                let i0 = d as usize;
                let frac = (d - (i0 as f64)) as f32;
                let idx0 = if wc >= i0 { wc - i0 } else { wc + buf_len - i0 };
                let idx1 = if idx0 >= 1 { idx0 - 1 } else { buf_len - 1 };
                let s0 = r[idx0];
                out_ch[i] = s0 + (r[idx1] - s0) * frac;
                wc += 1;
                if wc == buf_len {
                    wc = 0;
                }
            }
        }
        false
    }

    /// Cyclic Phase 2 write: writes mixed input into ring buffer and advances `write_index`.
    pub fn write_cycle_block(&mut self, in_base: Option<&[f32]>, in_stride: usize, in_channels: usize, is_silent: bool, count: usize) {
        self.ensure_channels(in_channels);
        if is_silent && self.non_zero_remaining == 0 {
            return;
        }
        if !is_silent {
            self.non_zero_remaining = self.buffer_length;
        } else {
            self.non_zero_remaining = self.non_zero_remaining.saturating_sub(count);
        }
        let buf_len = self.buffer_length;
        let channels = self.active_channels;
        let w = self.write_index;
        for c in 0..channels {
            let src_ch = c.min(in_channels - 1);
            let in_ch = if !is_silent && let Some(base) = in_base {
                Some(&base[src_ch * in_stride..src_ch * in_stride + count])
            } else {
                None
            };
            let r = &mut self.ring[c];
            let mut wc = w;
            if let Some(src) = in_ch {
                for &v in src {
                    r[wc] = v;
                    wc += 1;
                    if wc == buf_len {
                        wc = 0;
                    }
                }
            } else {
                for _ in 0..count {
                    r[wc] = 0.0;
                    wc += 1;
                    if wc == buf_len {
                        wc = 0;
                    }
                }
            }
        }
        let mut w_next = w + count;
        while w_next >= buf_len {
            w_next -= buf_len;
        }
        self.write_index = w_next;
    }
}
