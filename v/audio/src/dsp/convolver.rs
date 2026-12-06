// convolver.rs: ConvolverNode using UPOLS (uniformly-partitioned overlap-save) FFT convolution.

use std::sync::Arc;

use crate::dsp::fft::{Complex32, RealFftPlan32};

pub struct ConvolverNormalization;

impl ConvolverNormalization {
    /// https://www.w3.org/TR/webaudio/#dfn-calculatenormalizationscale
    pub fn scale(channels: &[&[f32]], sample_rate: f64) -> f32 {
        let gain_calibration: f32 = 0.00125;
        let gain_calibration_sample_rate: f32 = 44100.0;
        let min_power: f32 = 0.000125;
        let mut power: f32 = 0.0;
        for ch in channels {
            let mut ch_power: f32 = 0.0;
            for &x in *ch {
                ch_power += x * x;
            }
            power += ch_power;
        }
        let length = channels.first().map_or(1, |c| c.len()) as f32;
        power = (power / ((channels.len() as f32) * length)).sqrt();
        if !power.is_finite() || power < min_power {
            power = min_power;
        }
        let mut scale = 1.0 / power;
        scale *= gain_calibration;
        if sample_rate > 0.0 {
            scale *= gain_calibration_sample_rate / (sample_rate as f32);
        }
        if channels.len() == 4 {
            scale *= 0.5;
        }
        scale
    }
}

/// One input channel convolved with one impulse-response channel, streamed a quantum at a time.
pub struct ConvolutionEngine {
    block_size: usize,
    fft_size: usize,
    fft: RealFftPlan32,
    partitions: usize,

    tile_count: usize,
    tile_part_stride: usize,
    // Per tile (4 bins) x partition: [re[4], im[4]]
    h_tiled: Vec<[f32; 4]>,
    hist_tiled: Vec<[f32; 4]>,
    h_dc: Vec<f32>,
    h_nyq: Vec<f32>,
    x_dc: Vec<f32>,
    x_nyq: Vec<f32>,
    hist_non_zero: Vec<bool>,
    newest_slot: usize,

    input_accum: Vec<f32>,
    accum_count: usize,
    accum_non_zero: bool,
    pending_output: Vec<f32>,
    pending_read_pos: usize,
    pending_write_pos: usize,
    tail: Vec<f32>,

    padded_buf: Vec<f32>,
    fft_scratch: Vec<Complex32>,
    bins_buf: Vec<Complex32>,
    active_h_part: Vec<usize>,
    active_x_part: Vec<usize>,
    time_domain: Vec<f32>,
    non_zero_blocks_remaining: usize,
}

impl ConvolutionEngine {
    pub fn new(impulse: &[f32], block_size: usize) -> Self {
        assert!(block_size.is_power_of_two() && block_size >= 4);
        let fft_size = block_size * 2;
        let fft = RealFftPlan32::new(fft_size);
        let partitions = ((impulse.len() as f64) / (block_size as f64)).ceil().max(1.0) as usize;

        let tile_count = block_size / 4;
        let tile_part_stride = partitions * 2; // 2 `[f32; 4]` (re, im) per partition per tile
        let total_vecs = tile_count * tile_part_stride;

        let mut engine = Self {
            block_size,
            fft_size,
            fft,
            partitions,
            tile_count,
            tile_part_stride,
            h_tiled: vec![[0.0; 4]; total_vecs],
            hist_tiled: vec![[0.0; 4]; total_vecs],
            h_dc: vec![0.0; partitions],
            h_nyq: vec![0.0; partitions],
            x_dc: vec![0.0; partitions],
            x_nyq: vec![0.0; partitions],
            hist_non_zero: vec![false; partitions],
            newest_slot: 0,
            input_accum: vec![0.0; block_size],
            accum_count: 0,
            accum_non_zero: false,
            pending_output: vec![0.0; block_size],
            pending_read_pos: 0,
            pending_write_pos: 0,
            tail: vec![0.0; block_size],
            padded_buf: vec![0.0; fft_size],
            fft_scratch: vec![Complex32::default(); block_size],
            bins_buf: vec![Complex32::default(); block_size + 1],
            active_h_part: vec![0; partitions],
            active_x_part: vec![0; partitions],
            time_domain: vec![0.0; fft_size],
            non_zero_blocks_remaining: 0,
        };

        let mut padded = vec![0.0f32; fft_size];
        for p in 0..partitions {
            padded.fill(0.0);
            let start = p * block_size;
            let end = impulse.len().min(start + block_size);
            if start < end {
                let len = end - start;
                padded[..len].copy_from_slice(&impulse[start..end]);
            }
            engine.fft.forward(&padded, &mut engine.fft_scratch, &mut engine.bins_buf);
            engine.h_dc[p] = engine.bins_buf[0].re;
            engine.h_nyq[p] = engine.bins_buf[block_size].re;
            Self::pack_bins_into_tiled(&engine.bins_buf, block_size, engine.tile_count, engine.tile_part_stride, &mut engine.h_tiled, p);
        }

        engine
    }

    #[inline]
    fn pack_bins_into_tiled(bins: &[Complex32], block_size: usize, tile_count: usize, tile_part_stride: usize, tiled_out: &mut [[f32; 4]], partition: usize) {
        let p_off = partition * 2;
        for t in 0..tile_count {
            let k_base = t * 4;
            let mut re = [0.0f32; 4];
            let mut im = [0.0f32; 4];
            for lane in 0..4 {
                let k = k_base + lane;
                if k > 0 && k < block_size {
                    re[lane] = bins[k].re;
                    im[lane] = bins[k].im;
                }
            }
            let dst = t * tile_part_stride + p_off;
            tiled_out[dst] = re;
            tiled_out[dst + 1] = im;
        }
    }

    #[inline]
    pub fn is_idle(&self) -> bool {
        self.non_zero_blocks_remaining == 0 && !self.accum_non_zero && self.pending_read_pos == self.pending_write_pos
    }

    #[inline]
    pub fn will_run_heavy_block(&self, count: usize) -> bool {
        !self.is_idle() && self.partitions >= 8 && self.accum_count + count >= self.block_size
    }

    pub fn process(&mut self, input: &[f32], out: &mut [f32]) {
        let count = input.len().min(out.len());
        self.process_raw(Some(&input[..count]), false, count, &mut out[..count]);
    }

    pub fn process_raw(&mut self, src_base: Option<&[f32]>, is_silent: bool, count: usize, out_base: &mut [f32]) -> bool {
        if is_silent && self.is_idle() {
            let total = self.accum_count + count;
            if total >= self.block_size {
                let blocks = total / self.block_size;
                for _ in 0..blocks {
                    self.hist_non_zero[self.newest_slot] = false;
                    self.newest_slot += 1;
                    if self.newest_slot == self.partitions {
                        self.newest_slot = 0;
                    }
                }
                self.accum_count = total % self.block_size;
            } else {
                self.accum_count = total;
            }
            return true;
        }

        let mut in_offset = 0usize;
        let mut remaining = count;
        while remaining > 0 {
            let take = (self.block_size - self.accum_count).min(remaining);
            if is_silent || src_base.is_none() {
                self.input_accum[self.accum_count..self.accum_count + take].fill(0.0);
            } else {
                let src = src_base.unwrap();
                self.input_accum[self.accum_count..self.accum_count + take].copy_from_slice(&src[in_offset..in_offset + take]);
                self.accum_non_zero = true;
            }
            self.accum_count += take;
            in_offset += take;
            remaining -= take;
            if self.accum_count == self.block_size {
                self.run_block();
                self.accum_count = 0;
                self.accum_non_zero = false;
            }
        }

        let avail = count.min(self.pending_write_pos - self.pending_read_pos);
        if avail > 0 {
            out_base[..avail].copy_from_slice(&self.pending_output[self.pending_read_pos..self.pending_read_pos + avail]);
            self.pending_read_pos += avail;
            if self.pending_read_pos == self.pending_write_pos {
                self.pending_read_pos = 0;
                self.pending_write_pos = 0;
            }
        }
        if avail < count {
            out_base[avail..count].fill(0.0);
        }
        false
    }

    fn ensure_pending_capacity(&mut self, extra: usize) {
        let unread = self.pending_write_pos - self.pending_read_pos;
        if self.pending_write_pos + extra <= self.pending_output.len() {
            return;
        }
        if unread == 0 {
            self.pending_read_pos = 0;
            self.pending_write_pos = 0;
            if extra > self.pending_output.len() {
                self.pending_output.resize(extra, 0.0);
            }
            return;
        }
        let needed = unread + extra;
        if needed <= self.pending_output.len() {
            self.pending_output.copy_within(self.pending_read_pos..self.pending_write_pos, 0);
            self.pending_read_pos = 0;
            self.pending_write_pos = unread;
        } else {
            let new_len = needed.max(self.pending_output.len() * 2);
            let mut grown = vec![0.0f32; new_len];
            grown[..unread].copy_from_slice(&self.pending_output[self.pending_read_pos..self.pending_write_pos]);
            self.pending_output = grown;
            self.pending_read_pos = 0;
            self.pending_write_pos = unread;
        }
    }

    fn run_block(&mut self) {
        let peak = if self.accum_non_zero {
            crate::dsp::simd::peak_abs_f32(&self.input_accum)
        } else {
            0.0f32
        };
        if peak > 0.0 {
            self.non_zero_blocks_remaining = self.partitions + 1;
            self.hist_non_zero[self.newest_slot] = true;
        } else if self.non_zero_blocks_remaining == 0 {
            self.hist_non_zero[self.newest_slot] = false;
            self.ensure_pending_capacity(self.block_size);
            self.pending_output[self.pending_write_pos..self.pending_write_pos + self.block_size].fill(0.0);
            self.pending_write_pos += self.block_size;
            self.newest_slot += 1;
            if self.newest_slot == self.partitions {
                self.newest_slot = 0;
            }
            return;
        } else {
            self.hist_non_zero[self.newest_slot] = false;
            self.non_zero_blocks_remaining -= 1;
        }

        if self.hist_non_zero[self.newest_slot] {
            self.padded_buf[..self.block_size].copy_from_slice(&self.input_accum);
            self.padded_buf[self.block_size..].fill(0.0);
            self.fft.forward(&self.padded_buf, &mut self.fft_scratch, &mut self.bins_buf);
            self.x_dc[self.newest_slot] = self.bins_buf[0].re;
            self.x_nyq[self.newest_slot] = self.bins_buf[self.block_size].re;
            Self::pack_bins_into_tiled(
                &self.bins_buf,
                self.block_size,
                self.tile_count,
                self.tile_part_stride,
                &mut self.hist_tiled,
                self.newest_slot,
            );
        }

        let mut active_count = 0usize;
        let mut dc = 0.0f32;
        let mut nyq = 0.0f32;
        let mut slot = self.newest_slot;
        for p in 0..self.partitions {
            if self.hist_non_zero[slot] {
                dc += self.h_dc[p] * self.x_dc[slot];
                nyq += self.h_nyq[p] * self.x_nyq[slot];
                self.active_h_part[active_count] = p * 2;
                self.active_x_part[active_count] = slot * 2;
                active_count += 1;
            }
            if slot == 0 {
                slot = self.partitions - 1;
            } else {
                slot -= 1;
            }
        }

        if active_count == 0 {
            self.ensure_pending_capacity(self.block_size);
            self.pending_output[self.pending_write_pos..self.pending_write_pos + self.block_size].copy_from_slice(&self.tail);
            self.tail.fill(0.0);
            self.pending_write_pos += self.block_size;
            self.newest_slot += 1;
            if self.newest_slot == self.partitions {
                self.newest_slot = 0;
            }
            return;
        }

        // Bin-tiled complex MAC over active partitions
        #[cfg(target_arch = "aarch64")]
        self.run_block_mac_neon(active_count);
        #[cfg(not(target_arch = "aarch64"))]
        self.run_block_mac_scalar(active_count);

        self.bins_buf[0] = Complex32::new(dc, 0.0);
        self.bins_buf[self.block_size] = Complex32::new(nyq, 0.0);

        self.fft.inverse(&self.bins_buf, &mut self.fft_scratch, &mut self.time_domain);

        self.ensure_pending_capacity(self.block_size);
        let out_slice = &mut self.pending_output[self.pending_write_pos..self.pending_write_pos + self.block_size];
        crate::dsp::simd::add_arrays_into_f32(out_slice, &self.time_domain[..self.block_size], &self.tail);
        self.tail.copy_from_slice(&self.time_domain[self.block_size..self.fft_size]);
        self.pending_write_pos += self.block_size;
        self.newest_slot += 1;
        if self.newest_slot == self.partitions {
            self.newest_slot = 0;
        }
    }

    #[cfg(any(not(target_arch = "aarch64"), test))]
    fn run_block_mac_scalar(&mut self, active_count: usize) {
        for t in 0..self.tile_count {
            let tile_off = t * self.tile_part_stride;
            let mut acc_rp = [0.0f32; 4];
            let mut acc_rn = [0.0f32; 4];
            let mut acc_i = [0.0f32; 4];
            for a in 0..active_count {
                let h_idx = tile_off + self.active_h_part[a];
                let x_idx = tile_off + self.active_x_part[a];
                let hr = self.h_tiled[h_idx];
                let hi = self.h_tiled[h_idx + 1];
                let xr = self.hist_tiled[x_idx];
                let xi = self.hist_tiled[x_idx + 1];
                for lane in 0..4 {
                    acc_rp[lane] += hr[lane] * xr[lane];
                    acc_rn[lane] += hi[lane] * xi[lane];
                    acc_i[lane] += hr[lane] * xi[lane] + hi[lane] * xr[lane];
                }
            }
            let k_base = t * 4;
            for lane in 0..4 {
                let k = k_base + lane;
                self.bins_buf[k] = Complex32::new(acc_rp[lane] - acc_rn[lane], acc_i[lane]);
            }
        }
    }

    #[cfg(target_arch = "aarch64")]
    fn run_block_mac_neon(&mut self, active_count: usize) {
        use core::arch::aarch64::*;
        assert!(self.tile_count * self.tile_part_stride <= self.h_tiled.len());
        assert!(self.h_tiled.len() == self.hist_tiled.len());
        assert!(self.tile_count * 4 <= self.bins_buf.len());
        assert!(active_count <= self.active_h_part.len());
        assert!(active_count <= self.active_x_part.len());
        for &hp in &self.active_h_part[..active_count] {
            assert!(hp + 1 < self.tile_part_stride);
        }
        for &xp in &self.active_x_part[..active_count] {
            assert!(xp + 1 < self.tile_part_stride);
        }

        let h_ptr = self.h_tiled.as_ptr();
        let x_ptr = self.hist_tiled.as_ptr();
        let ah_ptr = self.active_h_part.as_ptr();
        let ax_ptr = self.active_x_part.as_ptr();
        let bins_ptr = self.bins_buf.as_mut_ptr();

        for t in 0..self.tile_count {
            let tile_off = t * self.tile_part_stride;
            let k_base = t * 4;
            unsafe {
                let mut acc_rp = vdupq_n_f32(0.0);
                let mut acc_rn = vdupq_n_f32(0.0);
                let mut acc_i0 = vdupq_n_f32(0.0);
                let mut acc_i1 = vdupq_n_f32(0.0);
                for a in 0..active_count {
                    let h_idx = tile_off + *ah_ptr.add(a);
                    let x_idx = tile_off + *ax_ptr.add(a);
                    let hr = vld1q_f32((*h_ptr.add(h_idx)).as_ptr());
                    let hi = vld1q_f32((*h_ptr.add(h_idx + 1)).as_ptr());
                    let xr = vld1q_f32((*x_ptr.add(x_idx)).as_ptr());
                    let xi = vld1q_f32((*x_ptr.add(x_idx + 1)).as_ptr());
                    acc_rp = vfmaq_f32(acc_rp, hr, xr);
                    acc_rn = vfmaq_f32(acc_rn, hi, xi);
                    acc_i0 = vfmaq_f32(acc_i0, hr, xi);
                    acc_i1 = vfmaq_f32(acc_i1, hi, xr);
                }
                let re = vsubq_f32(acc_rp, acc_rn);
                let im = vaddq_f32(acc_i0, acc_i1);
                vst2q_f32(bins_ptr.add(k_base) as *mut f32, float32x4x2_t(re, im));
            }
        }
    }
}

pub struct ConvolverDSP {
    engines: Vec<(usize, ConvolutionEngine)>,
    pub output_channel_count: usize,
}

impl ConvolverDSP {
    pub fn new(impulse: &[Vec<f32>], normalize: bool, sample_rate: f64, input_channels: usize, block_size: usize) -> Option<Self> {
        if impulse.is_empty() || impulse[0].is_empty() {
            return None;
        }
        let ch_refs: Vec<&[f32]> = impulse.iter().map(Vec::as_slice).collect();
        let scale = if normalize {
            ConvolverNormalization::scale(&ch_refs, sample_rate)
        } else {
            1.0
        };
        let scaled: Vec<Vec<f32>> = if scale == 1.0 {
            impulse.to_vec()
        } else {
            impulse.iter().map(|ch| ch.iter().map(|&x| x * scale).collect()).collect()
        };
        let ir_channels = scaled.len();
        let make_engine = |ch: usize| -> ConvolutionEngine { ConvolutionEngine::new(&scaled[ch.min(ir_channels - 1)], block_size) };
        let (engines, output_channel_count) = if input_channels <= 1 && ir_channels <= 1 {
            (vec![(0, make_engine(0))], 1)
        } else if input_channels <= 1 {
            (vec![(0, make_engine(0)), (0, make_engine(1))], 2)
        } else if ir_channels <= 1 {
            (vec![(0, make_engine(0)), (1, make_engine(0))], 2)
        } else {
            (vec![(0, make_engine(0)), (1, make_engine(1))], 2)
        };
        Some(Self { engines, output_channel_count })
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
    ) -> bool {
        if self.engines.len() == 2
            && (!is_silent || !self.engines[0].1.is_idle() || !self.engines[1].1.is_idle())
            && (self.engines[0].1.will_run_heavy_block(count) || self.engines[1].1.will_run_heavy_block(count))
        {
            let src0_ch = if self.engines[0].0 < in_channels { self.engines[0].0 } else { 0 };
            let src1_ch = if self.engines[1].0 < in_channels { self.engines[1].0 } else { 0 };
            let in0 = if is_silent {
                None
            } else {
                in_base.map(|b| &b[src0_ch * in_stride..src0_ch * in_stride + count])
            };
            let in1 = if is_silent {
                None
            } else {
                in_base.map(|b| &b[src1_ch * in_stride..src1_ch * in_stride + count])
            };
            let (e0, e1) = {
                let (left, right) = self.engines.split_at_mut(1);
                (&mut left[0].1, &mut right[0].1)
            };
            let (out0, out_rest) = out_base.split_at_mut(out_stride);
            let out0 = &mut out0[..count];
            let out1 = &mut out_rest[..count];
            let (s0, s1) = std::thread::scope(|scope| {
                let h0 = scope.spawn(move || e0.process_raw(in0, is_silent, count, out0));
                let s1 = e1.process_raw(in1, is_silent, count, out1);
                let s0 = h0.join().unwrap();
                (s0, s1)
            });
            return s0 && s1;
        }

        let mut all_silent = true;
        for (i, (src_channel, engine)) in self.engines.iter_mut().enumerate() {
            let src_ch = if *src_channel < in_channels { *src_channel } else { 0 };
            let src_slice = if is_silent {
                None
            } else {
                in_base.map(|b| &b[src_ch * in_stride..src_ch * in_stride + count])
            };
            let out_slice = &mut out_base[i * out_stride..i * out_stride + count];
            if !engine.process_raw(src_slice, is_silent, count, out_slice) {
                all_silent = false;
            }
        }
        all_silent
    }
}

pub struct ConvolverNode {
    pub normalize: bool,
    pub buffer: Option<Arc<crate::dsp::buffer_source::SampleBuffer>>,
    dsp: Option<ConvolverDSP>,
    bound_input_channels: isize,
}

impl ConvolverNode {
    pub fn new() -> Self {
        Self {
            normalize: true,
            buffer: None,
            dsp: None,
            bound_input_channels: -1,
        }
    }

    pub fn prepare(&mut self, input_channels: usize, sample_rate: f64) -> Option<&mut ConvolverDSP> {
        let buf = self.buffer.as_ref()?;
        let ic = input_channels as isize;
        if self.dsp.is_none() || self.bound_input_channels != ic {
            let data = buf.inner.read().unwrap();
            self.dsp = ConvolverDSP::new(&data.channels, self.normalize, sample_rate, input_channels, 2048);
            self.bound_input_channels = ic;
        }
        self.dsp.as_mut()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn direct_convolve(input: &[f32], kernel: &[f32]) -> Vec<f32> {
        let mut out = vec![0.0f32; input.len()];
        for n in 0..input.len() {
            let mut s = 0.0f32;
            for k in 0..kernel.len().min(n + 1) {
                s += input[n - k] * kernel[k];
            }
            out[n] = s;
        }
        out
    }

    #[test]
    fn upols_matches_direct_convolution_and_wraparound() {
        let block_size = 256;
        let partitions = 10;
        let ir_len = block_size * partitions - 37;
        let ir: Vec<f32> = (0..ir_len)
            .map(|i| (((i as f64 * 0.27).sin() + 0.35 * (i as f64 * 0.083).cos()) * (-(i as f64) / 420.0).exp()) as f32)
            .collect();
        let n = block_size * 20;
        let input: Vec<f32> = (0..n)
            .map(|i| {
                if i >= block_size * 12 && i < block_size * 14 {
                    0.0
                } else {
                    (0.45 * (i as f64 * 0.19).sin() + 0.3 * (i as f64 * 0.041).cos()) as f32
                }
            })
            .collect();

        let mut engine = ConvolutionEngine::new(&ir, block_size);
        let chunk = 128;
        let mut produced = vec![0.0f32; n];
        for offset in (0..n).step_by(chunk) {
            let len = chunk.min(n - offset);
            engine.process(&input[offset..offset + len], &mut produced[offset..offset + len]);
        }

        let reference = direct_convolve(&input, &ir);
        let latency = block_size - chunk;
        let mut max_err = 0.0f32;
        for i in 0..(n - latency) {
            max_err = max_err.max((produced[i + latency] - reference[i]).abs());
        }
        assert!(max_err < 2e-3, "max_err={max_err}");
    }

    #[test]
    fn normalization_scale_matches_hand_computed() {
        let ch = vec![0.1f32; 100];
        let scale = ConvolverNormalization::scale(&[&ch], 44100.0);
        let expected = (1.0 / 0.1) * 0.00125;
        assert!((scale - expected).abs() / expected < 1e-3);

        let silent = vec![0.0f32; 50];
        let s_scale = ConvolverNormalization::scale(&[&silent], 44100.0);
        assert!(s_scale.is_finite() && s_scale > 0.0);
    }

    #[cfg(target_arch = "aarch64")]
    #[test]
    fn mac_neon_matches_scalar_within_1e5() {
        let block_size = 2048;
        let partitions = 16;
        let ir: Vec<f32> = (0..block_size * partitions)
            .map(|i| (((i as f64 * 0.13).sin()) * (-(i as f64) / 8000.0).exp()) as f32)
            .collect();
        let mut engine_neon = ConvolutionEngine::new(&ir, block_size);
        let mut engine_scalar = ConvolutionEngine::new(&ir, block_size);

        for slot in 0..partitions {
            let input: Vec<f32> = (0..block_size).map(|i| ((i as f64 * 0.07 + slot as f64).cos() * 0.4) as f32).collect();
            for eng in [&mut engine_neon, &mut engine_scalar] {
                eng.padded_buf[..block_size].copy_from_slice(&input);
                eng.padded_buf[block_size..].fill(0.0);
                eng.fft.forward(&eng.padded_buf, &mut eng.fft_scratch, &mut eng.bins_buf);
                ConvolutionEngine::pack_bins_into_tiled(&eng.bins_buf, block_size, eng.tile_count, eng.tile_part_stride, &mut eng.hist_tiled, slot);
                eng.active_h_part[slot] = slot * 2;
                eng.active_x_part[slot] = ((partitions - 1 - slot) % partitions) * 2;
            }
        }

        engine_neon.run_block_mac_neon(partitions);
        engine_scalar.run_block_mac_scalar(partitions);

        let inv_fft_n = 1.0f32 / (engine_neon.fft_size as f32);
        let mut max_norm_diff = 0.0f32;
        for (a, b) in engine_neon.bins_buf.iter().take(block_size).zip(engine_scalar.bins_buf.iter().take(block_size)) {
            max_norm_diff = max_norm_diff.max((a.re - b.re).abs() * inv_fft_n).max((a.im - b.im).abs() * inv_fft_n);
        }
        assert!(max_norm_diff < 1e-6, "max_norm_diff={max_norm_diff}");

        // Also compare IFFT time-domain output directly (both scaled by 1 / fft_size).
        engine_neon
            .fft
            .inverse(&engine_neon.bins_buf, &mut engine_neon.fft_scratch, &mut engine_neon.time_domain);
        engine_scalar
            .fft
            .inverse(&engine_scalar.bins_buf, &mut engine_scalar.fft_scratch, &mut engine_scalar.time_domain);
        let mut max_time_diff = 0.0f32;
        for (a, b) in engine_neon.time_domain.iter().zip(engine_scalar.time_domain.iter()) {
            max_time_diff = max_time_diff.max((a - b).abs());
        }
        assert!(max_time_diff < 1e-5, "max_time_diff={max_time_diff}");
    }

    #[test]
    fn stereo_heavy_convolver_parallel_matches_mono_channels() {
        let block_size = 256;
        let partitions = 10;
        let ir_l: Vec<f32> = (0..block_size * partitions)
            .map(|i| ((i as f64 * 0.21).sin() * (-(i as f64) / 600.0).exp()) as f32)
            .collect();
        let ir_r: Vec<f32> = (0..block_size * partitions)
            .map(|i| ((i as f64 * 0.17).cos() * (-(i as f64) / 700.0).exp()) as f32)
            .collect();

        let total = block_size * 14;
        let stride = 128;
        let in_l: Vec<f32> = (0..total).map(|i| (i as f32 * 0.05).sin() * 0.5).collect();
        let in_r: Vec<f32> = (0..total).map(|i| (i as f32 * 0.09).cos() * 0.4).collect();

        let mut dsp = ConvolverDSP::new(&[ir_l.clone(), ir_r.clone()], false, 48_000.0, 2, block_size).unwrap();
        let mut eng_l = ConvolutionEngine::new(&ir_l, block_size);
        let mut eng_r = ConvolutionEngine::new(&ir_r, block_size);

        let mut out_stereo = vec![0.0f32; stride * 2];
        let mut in_stereo = vec![0.0f32; stride * 2];
        let mut ref_l = vec![0.0f32; stride];
        let mut ref_r = vec![0.0f32; stride];

        for off in (0..total).step_by(stride) {
            in_stereo[..stride].copy_from_slice(&in_l[off..off + stride]);
            in_stereo[stride..].copy_from_slice(&in_r[off..off + stride]);
            dsp.process_block(Some(&in_stereo), stride, 2, false, &mut out_stereo, stride, stride);
            eng_l.process(&in_l[off..off + stride], &mut ref_l);
            eng_r.process(&in_r[off..off + stride], &mut ref_r);
            for i in 0..stride {
                assert!((out_stereo[i] - ref_l[i]).abs() < 1e-6);
                assert!((out_stereo[stride + i] - ref_r[i]).abs() < 1e-6);
            }
        }
    }

    #[test]
    #[ignore = "manual release benchmark: cargo test --release -p dolly-audio-dsp -- --ignored --nocapture"]
    fn bench_convolver_and_fft_simd_vs_scalar() {
        use std::hint::black_box;
        use std::time::Instant;

        let block_size = 2048;
        let partitions = 32;
        let ir: Vec<f32> = (0..block_size * partitions)
            .map(|i| (((i as f64 * 0.13).sin()) * (-(i as f64) / 16000.0).exp()) as f32)
            .collect();
        let mut eng = ConvolutionEngine::new(&ir, block_size);
        for slot in 0..partitions {
            eng.active_h_part[slot] = slot * 2;
            eng.active_x_part[slot] = slot * 2;
        }

        let iters = 400usize;
        let t0 = Instant::now();
        for _ in 0..iters {
            eng.run_block_mac_scalar(partitions);
            black_box(&eng.bins_buf);
        }
        let mac_scalar = t0.elapsed().as_secs_f64();

        #[cfg(target_arch = "aarch64")]
        let mac_neon = {
            let t1 = Instant::now();
            for _ in 0..iters {
                eng.run_block_mac_neon(partitions);
                black_box(&eng.bins_buf);
            }
            t1.elapsed().as_secs_f64()
        };
        #[cfg(not(target_arch = "aarch64"))]
        let mac_neon = mac_scalar;

        // Full stereo ConvolverDSP heavy render (10s @ 48kHz, 32-partition stereo IR)
        let frames = 48_000 * 10;
        let stride = 128;
        let in_s = vec![0.25f32; stride * 2];
        let mut out_s = vec![0.0f32; stride * 2];
        let mut dsp = ConvolverDSP::new(&[ir.clone(), ir.clone()], false, 48_000.0, 2, block_size).unwrap();
        let mut eng_l = ConvolutionEngine::new(&ir, block_size);
        let mut eng_r = ConvolutionEngine::new(&ir, block_size);

        let t3 = Instant::now();
        for _ in (0..frames).step_by(stride) {
            eng_l.process(&in_s[..stride], &mut out_s[..stride]);
            eng_r.process(&in_s[stride..], &mut out_s[stride..]);
        }
        let seq_stereo = t3.elapsed().as_secs_f64();

        let t4 = Instant::now();
        for _ in (0..frames).step_by(stride) {
            dsp.process_block(Some(&in_s), stride, 2, false, &mut out_s, stride, stride);
        }
        let par_stereo = t4.elapsed().as_secs_f64();

        eprintln!(
            "Convolver MAC (400x32 parts): scalar={:.3} ms, neon={:.3} ms ({:.2}x)",
            mac_scalar * 1e3,
            mac_neon * 1e3,
            mac_scalar / mac_neon
        );
        eprintln!(
            "Stereo 10s 32-part Convolver: seq_engines={:.3} ms, parallel_dsp={:.3} ms ({:.2}x)",
            seq_stereo * 1e3,
            par_stereo * 1e3,
            seq_stereo / par_stereo
        );
    }
}
