// buffer_source.rs: SampleBuffer shared storage and AudioBufferSourceNode playback/resampling.

use std::sync::{Arc, RwLock};

use crate::dsp::codes::ParamDefault;
use crate::dsp::param::{AudioParam, ParamEvaluator};

#[derive(Debug)]
pub struct SampleBufferData {
    pub channels: Vec<Vec<f32>>,
    pub sample_rate: f64,
}

#[derive(Debug)]
pub struct SampleBuffer {
    pub inner: RwLock<SampleBufferData>,
}

impl SampleBuffer {
    pub fn new(number_of_channels: usize, length: usize, sample_rate: f64) -> Self {
        let ch = number_of_channels.max(1);
        Self {
            inner: RwLock::new(SampleBufferData {
                channels: vec![vec![0.0; length]; ch],
                sample_rate,
            }),
        }
    }

    pub fn from_channels(channels: Vec<Vec<f32>>, sample_rate: f64) -> Self {
        Self {
            inner: RwLock::new(SampleBufferData { channels, sample_rate }),
        }
    }

    pub fn number_of_channels(&self) -> usize {
        self.inner.read().unwrap_or_else(|e| e.into_inner()).channels.len()
    }

    pub fn length(&self) -> usize {
        self.inner.read().unwrap_or_else(|e| e.into_inner()).channels.first().map_or(0, Vec::len)
    }

    pub fn sample_rate(&self) -> f64 {
        self.inner.read().unwrap_or_else(|e| e.into_inner()).sample_rate
    }

    pub fn bytes(&self) -> usize {
        self.inner
            .read()
            .unwrap_or_else(|e| e.into_inner())
            .channels
            .iter()
            .map(|c| c.len() * std::mem::size_of::<f32>())
            .sum()
    }
}

/// Cubic Hermite interpolation helper for smooth fractional resampling.
#[inline]
pub fn cubic_hermite(y_m1: f32, y0: f32, y1: f32, y2: f32, t: f32) -> f32 {
    let c0 = y0;
    let c1 = 0.5 * (y1 - y_m1);
    let c2 = y_m1 - 2.5 * y0 + 2.0 * y1 - 0.5 * y2;
    let c3 = 0.5 * (y2 - y_m1) + 1.5 * (y0 - y1);
    ((c3 * t + c2) * t + c1) * t + c0
}

pub struct BufferSourceNode {
    pub playback_rate: AudioParam,
    pub detune: AudioParam,
    pub buffer: Option<Arc<SampleBuffer>>,
    pub loop_enabled: bool,
    pub start_frame: Option<i64>,
    pub stop_frame: Option<i64>,
    pub is_exhausted: bool,
    offset_frames: f64,
    playhead: f64,
    rate_scratch: Vec<f32>,
    rr_scratch: Vec<f32>,
    dd_scratch: Vec<f32>,
}

impl BufferSourceNode {
    pub fn new() -> Self {
        Self {
            playback_rate: AudioParam::new(ParamDefault::BUFFER_SOURCE_PLAYBACK_RATE),
            detune: AudioParam::new(ParamDefault::BUFFER_SOURCE_DETUNE),
            buffer: None,
            loop_enabled: false,
            start_frame: None,
            stop_frame: None,
            is_exhausted: false,
            offset_frames: 0.0,
            playhead: -1.0,
            rate_scratch: Vec::new(),
            rr_scratch: Vec::new(),
            dd_scratch: Vec::new(),
        }
    }

    pub fn schedule_start(&mut self, at_frame: i64, offset_seconds: f64, sample_rate: f64) {
        self.start_frame = Some(at_frame);
        self.offset_frames = offset_seconds * sample_rate;
    }

    pub fn schedule_stop(&mut self, at_frame: i64) {
        self.stop_frame = Some(at_frame);
    }

    pub fn process_block(
        &mut self,
        out_base: &mut [f32],
        out_stride: usize,
        count: usize,
        quantum_start: i64,
        sample_rate: f64,
        rate_eval: &mut ParamEvaluator,
        detune_eval: &mut ParamEvaluator,
    ) -> bool {
        let Some(buf_arc) = self.buffer.as_ref() else {
            self.is_exhausted = true;
            return true;
        };
        let Some(start_f) = self.start_frame else {
            self.is_exhausted = true;
            return true;
        };
        let buf_guard = buf_arc.inner.read().unwrap_or_else(|e| e.into_inner());
        let buf_len = buf_guard.channels.first().map_or(0, Vec::len);
        let channels = buf_guard.channels.len();
        if buf_len == 0 || channels == 0 {
            self.is_exhausted = true;
            return true;
        }
        let stop_f = self.stop_frame.unwrap_or(i64::MAX);
        if stop_f <= start_f || quantum_start >= stop_f {
            self.is_exhausted = true;
            return true;
        }
        if quantum_start + (count as i64) <= start_f {
            return true;
        }

        if self.playhead < 0.0 {
            self.playhead = self.offset_frames;
        }

        let t0 = (quantum_start as f64) / sample_rate;
        let const_rate = rate_eval.constant_value(t0, count, sample_rate);
        let const_detune = detune_eval.constant_value(t0, count, sample_rate);
        let unit_rate = const_rate == Some(1.0) && const_detune == Some(0.0);

        if unit_rate {
            let i_start = (start_f - quantum_start).max(0) as usize;
            let i_end = ((stop_f - quantum_start).min(count as i64)).max(0) as usize;
            if i_end <= i_start {
                return true;
            }
            let active_frames = i_end - i_start;

            if !self.loop_enabled {
                if self.playhead >= (buf_len as f64) {
                    if rate_eval.is_static_constant && detune_eval.is_static_constant {
                        self.is_exhausted = true;
                    }
                    return true;
                }
                if self.playhead >= 0.0 {
                    let i0_start = self.playhead as usize;
                    let frac = (self.playhead - (i0_start as f64)) as f32;
                    let avail = buf_len.saturating_sub(i0_start);
                    let copy_count = active_frames.min(avail);
                    self.playhead += active_frames as f64;
                    if copy_count == 0 {
                        if rate_eval.is_static_constant && detune_eval.is_static_constant && self.playhead >= (buf_len as f64) {
                            self.is_exhausted = true;
                        }
                        return true;
                    }
                    for c in 0..channels {
                        let dst = &mut out_base[c * out_stride..c * out_stride + count];
                        if i_start > 0 {
                            dst[..i_start].fill(0.0);
                        }
                        let src = &buf_guard.channels[c];
                        if frac == 0.0 {
                            dst[i_start..i_start + copy_count].copy_from_slice(&src[i0_start..i0_start + copy_count]);
                        } else {
                            let interp_end = copy_count.min(buf_len.saturating_sub(1 + i0_start));
                            for k in 0..interp_end {
                                let s0 = src[i0_start + k];
                                dst[i_start + k] = s0 + (src[i0_start + k + 1] - s0) * frac;
                            }
                            if interp_end < copy_count {
                                dst[i_start + interp_end] = src[buf_len - 1];
                            }
                        }
                        let filled_end = i_start + copy_count;
                        if filled_end < count {
                            dst[filled_end..count].fill(0.0);
                        }
                    }
                    return false;
                }
            } else {
                let buf_len_d = buf_len as f64;
                let mut pos = self.playhead % buf_len_d;
                if pos < 0.0 {
                    pos += buf_len_d;
                }
                let i0_init = pos as usize;
                let frac = (pos - (i0_init as f64)) as f32;
                self.playhead = pos + (active_frames as f64);
                if self.playhead >= buf_len_d {
                    self.playhead %= buf_len_d;
                }
                for c in 0..channels {
                    let dst = &mut out_base[c * out_stride..c * out_stride + count];
                    if i_start > 0 {
                        dst[..i_start].fill(0.0);
                    }
                    let src = &buf_guard.channels[c];
                    let mut idx = i0_init;
                    if frac == 0.0 {
                        let mut out_pos = i_start;
                        let mut rem = active_frames;
                        while rem > 0 {
                            let take = rem.min(buf_len - idx);
                            dst[out_pos..out_pos + take].copy_from_slice(&src[idx..idx + take]);
                            out_pos += take;
                            rem -= take;
                            idx += take;
                            if idx == buf_len {
                                idx = 0;
                            }
                        }
                    } else {
                        for out_pos in i_start..(i_start + active_frames) {
                            let next_idx = if idx + 1 == buf_len { 0 } else { idx + 1 };
                            let s0 = src[idx];
                            dst[out_pos] = s0 + (src[next_idx] - s0) * frac;
                            idx = next_idx;
                        }
                    }
                    if i_end < count {
                        dst[i_end..count].fill(0.0);
                    }
                }
                return false;
            }
        }

        // General path
        if self.rate_scratch.len() < count {
            self.rate_scratch.resize(count, 0.0);
        }
        if let (Some(r), Some(d)) = (const_rate, const_detune) {
            let eff = (if d == 0.0 { r } else { r * 2.0f64.powf(d / 1200.0) }) as f32;
            self.rate_scratch[..count].fill(eff);
        } else {
            if self.rr_scratch.len() < count {
                self.rr_scratch.resize(count, 0.0);
            }
            if self.dd_scratch.len() < count {
                self.dd_scratch.resize(count, 0.0);
            }
            rate_eval.render(t0, count, sample_rate, &mut self.rr_scratch[..count]);
            detune_eval.render(t0, count, sample_rate, &mut self.dd_scratch[..count]);
            for i in 0..count {
                let d = self.dd_scratch[i];
                self.rate_scratch[i] = if d == 0.0 {
                    self.rr_scratch[i]
                } else {
                    self.rr_scratch[i] * (2.0f64.powf((d as f64) / 1200.0) as f32)
                };
            }
        }

        for c in 0..channels {
            out_base[c * out_stride..c * out_stride + count].fill(0.0);
        }
        let mut wrote_any = false;
        let buf_len_d = buf_len as f64;
        for i in 0..count {
            let g = quantum_start + (i as i64);
            if g < start_f || g >= stop_f {
                continue;
            }
            let step = self.rate_scratch[i] as f64;
            let mut pos = self.playhead;
            if self.loop_enabled {
                pos %= buf_len_d;
                if pos < 0.0 {
                    pos += buf_len_d;
                }
            }
            if pos < 0.0 || pos >= buf_len_d {
                self.playhead += step;
                continue;
            }
            wrote_any = true;
            let i0 = pos as usize;
            let frac = (pos - (i0 as f64)) as f32;
            let i1 = if self.loop_enabled {
                if i0 + 1 == buf_len { 0 } else { i0 + 1 }
            } else {
                (i0 + 1).min(buf_len - 1)
            };
            for c in 0..channels {
                let s0 = buf_guard.channels[c][i0];
                let s1 = buf_guard.channels[c][i1];
                out_base[c * out_stride + i] = s0 + (s1 - s0) * frac;
            }
            self.playhead += step;
        }
        if !wrote_any {
            if !self.loop_enabled && rate_eval.is_static_constant && detune_eval.is_static_constant {
                let fixed_step = rate_eval.static_value
                    * (if detune_eval.static_value == 0.0 {
                        1.0
                    } else {
                        2.0f64.powf(detune_eval.static_value / 1200.0)
                    });
                if (fixed_step >= 0.0 && self.playhead >= buf_len_d) || (fixed_step <= 0.0 && self.playhead < 0.0) {
                    self.is_exhausted = true;
                }
            }
            return true;
        }
        false
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn inverted_stop_window_safe_and_marks_exhausted() {
        let mut node = BufferSourceNode::new();
        node.buffer = Some(Arc::new(SampleBuffer::from_channels(vec![vec![0.5; 256]], 48_000.0)));
        node.schedule_start(100, 0.0, 48_000.0);
        node.schedule_stop(50);
        let mut r_eval = node.playback_rate.make_evaluator(128);
        let mut d_eval = node.detune.make_evaluator(128);
        let mut out = vec![0.0f32; 128];
        let silent = node.process_block(&mut out, 128, 128, 0, 48_000.0, &mut r_eval, &mut d_eval);
        assert!(silent);
        assert!(node.is_exhausted);
    }
}
