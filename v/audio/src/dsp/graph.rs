// graph.rs: offline Web Audio graph registry, cycle breaking at DelayNode, slab-pooled 128-frame quantum execution.

use std::collections::{HashMap, HashSet};
use std::fmt;
use std::sync::Arc;

use crate::dsp::biquad::BiquadNode;
use crate::dsp::buffer_source::{BufferSourceNode, SampleBuffer};
use crate::dsp::codes::{BiquadType, NodeKind, OscillatorType, ParamCode, ParamDefault};
use crate::dsp::compressor::CompressorNode;
use crate::dsp::convolver::ConvolverNode;
use crate::dsp::delay::{DEFAULT_MAX_DELAY_TIME, DelayNode, MAX_ALLOWED_DELAY_TIME};
use crate::dsp::oscillator::OscillatorNode;
use crate::dsp::panner::PannerNode;
use crate::dsp::param::{AudioParam, ParamEvaluator};

pub const MAX_CHANNELS: usize = 32;
pub const MIN_SAMPLE_RATE: f64 = 3000.0;
pub const MAX_SAMPLE_RATE: f64 = 768_000.0;
pub const MAX_BUFFER_BYTES: usize = 512 * 1024 * 1024;
pub const DESTINATION_ID: isize = 0;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AudioGraphError {
    pub description: String,
}

impl AudioGraphError {
    pub fn new(description: impl Into<String>) -> Self {
        Self {
            description: description.into(),
        }
    }
}

impl fmt::Display for AudioGraphError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.description)
    }
}

impl std::error::Error for AudioGraphError {}

struct GainNode {
    gain: AudioParam,
    scratch: Vec<f32>,
}

impl GainNode {
    fn new() -> Self {
        Self {
            gain: AudioParam::new(ParamDefault::GAIN_GAIN),
            scratch: vec![0.0; 128],
        }
    }

    fn process_block(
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
        gain_eval: &mut ParamEvaluator,
    ) -> bool {
        let Some(src_base) = in_base else {
            return true;
        };
        if is_silent || count == 0 {
            return true;
        }
        let t0 = (start_frame as f64) / sample_rate;
        if let Some(constant) = gain_eval.constant_value(t0, count, sample_rate) {
            if constant == 0.0 {
                return true;
            }
            if constant == 1.0 {
                for c in 0..in_channels {
                    out_base[c * out_stride..c * out_stride + count].copy_from_slice(&src_base[c * in_stride..c * in_stride + count]);
                }
                return false;
            }
            let factor = constant as f32;
            for c in 0..in_channels {
                let src = &src_base[c * in_stride..c * in_stride + count];
                let dst = &mut out_base[c * out_stride..c * out_stride + count];
                for i in 0..count {
                    dst[i] = src[i] * factor;
                }
            }
            return false;
        }
        if self.scratch.len() < count {
            self.scratch.resize(count, 0.0);
        }
        gain_eval.render(t0, count, sample_rate, &mut self.scratch[..count]);
        for c in 0..in_channels {
            let src = &src_base[c * in_stride..c * in_stride + count];
            let dst = &mut out_base[c * out_stride..c * out_stride + count];
            for i in 0..count {
                dst[i] = src[i] * self.scratch[i];
            }
        }
        false
    }
}

enum GraphNode {
    Destination,
    Gain(GainNode),
    Oscillator(OscillatorNode),
    Biquad(BiquadNode),
    Panner(PannerNode),
    Compressor(CompressorNode),
    Convolver(ConvolverNode),
    BufferSource(BufferSourceNode),
    Delay(DelayNode),
}

impl GraphNode {
    fn type_name(&self) -> &'static str {
        match self {
            Self::Destination => "DestinationGraphNode",
            Self::Gain(_) => "GainGraphNode",
            Self::Oscillator(_) => "OscillatorGraphNode",
            Self::Biquad(_) => "BiquadGraphNode",
            Self::Panner(_) => "PannerGraphNode",
            Self::Compressor(_) => "CompressorGraphNode",
            Self::Convolver(_) => "ConvolverGraphNode",
            Self::BufferSource(_) => "BufferSourceGraphNode",
            Self::Delay(_) => "DelayGraphNode",
        }
    }

    fn clamp_channels(&self) -> Option<usize> {
        match self {
            Self::Panner(_) | Self::Compressor(_) | Self::Destination => Some(2),
            _ => None,
        }
    }

    fn audio_param(&self, code: ParamCode) -> Option<AudioParam> {
        match self {
            Self::Gain(n) => (code == ParamCode::Gain).then(|| n.gain.clone()),
            Self::Oscillator(n) => match code {
                ParamCode::Frequency => Some(n.frequency.clone()),
                ParamCode::Detune => Some(n.detune.clone()),
                _ => None,
            },
            Self::Biquad(n) => match code {
                ParamCode::Frequency => Some(n.frequency.clone()),
                ParamCode::Q => Some(n.q.clone()),
                ParamCode::Gain => Some(n.gain.clone()),
                ParamCode::Detune => Some(n.detune.clone()),
                _ => None,
            },
            Self::Panner(n) => (code == ParamCode::Pan).then(|| n.pan.clone()),
            Self::Compressor(n) => match code {
                ParamCode::Threshold => Some(n.threshold.clone()),
                ParamCode::Knee => Some(n.knee.clone()),
                ParamCode::Ratio => Some(n.ratio.clone()),
                ParamCode::Attack => Some(n.attack.clone()),
                ParamCode::Release => Some(n.release.clone()),
                _ => None,
            },
            Self::BufferSource(n) => match code {
                ParamCode::PlaybackRate => Some(n.playback_rate.clone()),
                ParamCode::Detune => Some(n.detune.clone()),
                _ => None,
            },
            Self::Delay(n) => (code == ParamCode::DelayTime).then(|| n.delay_time.clone()),
            Self::Destination | Self::Convolver(_) => None,
        }
    }
}

pub struct AudioGraph {
    pub sample_rate: f64,
    pub length: usize,
    pub number_of_channels: usize,
    nodes: HashMap<isize, GraphNode>,
    next_node_id: isize,
    inputs: HashMap<isize, Vec<isize>>,
    param_inputs: HashMap<isize, Vec<(ParamCode, isize)>>,
    buffers: HashMap<isize, Arc<SampleBuffer>>,
    next_buffer_id: isize,
}

impl AudioGraph {
    pub fn validate_spec(number_of_channels: isize, length: isize, sample_rate: f64, what: &str) -> Result<(), AudioGraphError> {
        if !(1..=MAX_CHANNELS as isize).contains(&number_of_channels) {
            return Err(AudioGraphError::new(format!(
                "{what}: numberOfChannels ({number_of_channels}) must be in 1...{MAX_CHANNELS}"
            )));
        }
        if !sample_rate.is_finite() || !(MIN_SAMPLE_RATE..=MAX_SAMPLE_RATE).contains(&sample_rate) {
            return Err(AudioGraphError::new(format!(
                "{what}: sampleRate ({sample_rate}) must be in {MIN_SAMPLE_RATE:.1}...{MAX_SAMPLE_RATE:.1}"
            )));
        }
        if length < 1 {
            return Err(AudioGraphError::new(format!("{what}: length ({length}) must be >= 1")));
        }
        let ch = number_of_channels as usize;
        let len = length as usize;
        let bytes = ch.checked_mul(len).and_then(|s| s.checked_mul(std::mem::size_of::<f32>()));
        match bytes {
            Some(b) if b <= MAX_BUFFER_BYTES => Ok(()),
            _ => Err(AudioGraphError::new(format!(
                "{what}: {number_of_channels}ch x {length} frames exceeds {MAX_BUFFER_BYTES} byte limit"
            ))),
        }
    }

    pub fn new(number_of_channels: usize, length: usize, sample_rate: f64) -> Self {
        let mut nodes = HashMap::new();
        nodes.insert(DESTINATION_ID, GraphNode::Destination);
        Self {
            sample_rate,
            length,
            number_of_channels,
            nodes,
            next_node_id: 1,
            inputs: HashMap::new(),
            param_inputs: HashMap::new(),
            buffers: HashMap::new(),
            next_buffer_id: 1,
        }
    }

    pub fn create_node(&mut self, kind: NodeKind) -> isize {
        let id = self.next_node_id;
        self.next_node_id += 1;
        let node = match kind {
            NodeKind::Gain => GraphNode::Gain(GainNode::new()),
            NodeKind::Oscillator => GraphNode::Oscillator(OscillatorNode::new()),
            NodeKind::Biquad => GraphNode::Biquad(BiquadNode::new()),
            NodeKind::Panner => GraphNode::Panner(PannerNode::new()),
            NodeKind::Compressor => GraphNode::Compressor(CompressorNode::new()),
            NodeKind::Convolver => GraphNode::Convolver(ConvolverNode::new()),
            NodeKind::BufferSource => GraphNode::BufferSource(BufferSourceNode::new()),
            NodeKind::Delay => GraphNode::Delay(DelayNode::new(DEFAULT_MAX_DELAY_TIME, self.sample_rate)),
        };
        self.nodes.insert(id, node);
        id
    }

    pub fn create_delay(&mut self, max_delay_time: f64) -> Result<isize, AudioGraphError> {
        if !max_delay_time.is_finite() || max_delay_time <= 0.0 || max_delay_time > MAX_ALLOWED_DELAY_TIME {
            return Err(AudioGraphError::new(format!(
                "createDelay: maxDelayTime ({max_delay_time}) must be > 0 and <= {MAX_ALLOWED_DELAY_TIME:.1}"
            )));
        }
        let id = self.next_node_id;
        self.next_node_id += 1;
        self.nodes.insert(id, GraphNode::Delay(DelayNode::new(max_delay_time, self.sample_rate)));
        Ok(id)
    }

    fn require_node(&self, id: isize, what: &str) -> Result<&GraphNode, AudioGraphError> {
        self.nodes.get(&id).ok_or_else(|| AudioGraphError::new(format!("{what}: no node {id}")))
    }

    fn require_node_mut(&mut self, id: isize, what: &str) -> Result<&mut GraphNode, AudioGraphError> {
        self.nodes.get_mut(&id).ok_or_else(|| AudioGraphError::new(format!("{what}: no node {id}")))
    }

    pub fn connect(&mut self, from: isize, to: isize) -> Result<(), AudioGraphError> {
        self.require_node(from, "connect")?;
        self.require_node(to, "connect")?;
        self.inputs.entry(to).or_default().push(from);
        Ok(())
    }

    pub fn connect_param(&mut self, from: isize, to: isize, code: ParamCode) -> Result<(), AudioGraphError> {
        self.require_node(from, "connect")?;
        let target = self.require_node(to, "connect")?;
        let p = target
            .audio_param(code)
            .ok_or_else(|| AudioGraphError::new(format!("connect: node {to} (a {}) has no param {}", target.type_name(), code.as_str())))?;
        self.param_inputs.entry(to).or_default().push((code, from));
        p.set_has_modulators(true);
        Ok(())
    }

    pub fn disconnect_all(&mut self, from: isize) -> Result<(), AudioGraphError> {
        self.require_node(from, "disconnect")?;
        for list in self.inputs.values_mut() {
            list.retain(|&id| id != from);
        }
        for (&to, list) in self.param_inputs.iter_mut() {
            let mut removed_codes = Vec::new();
            list.retain(|&(code, src)| {
                if src == from {
                    removed_codes.push(code);
                    false
                } else {
                    true
                }
            });
            if !removed_codes.is_empty()
                && let Some(target) = self.nodes.get(&to)
            {
                for code in removed_codes {
                    if !list.iter().any(|&(c, _)| c == code)
                        && let Some(p) = target.audio_param(code)
                    {
                        p.set_has_modulators(false);
                    }
                }
            }
        }
        Ok(())
    }

    pub fn param(&self, node_id: isize, code: ParamCode) -> Result<AudioParam, AudioGraphError> {
        let n = self.require_node(node_id, "automate")?;
        n.audio_param(code)
            .ok_or_else(|| AudioGraphError::new(format!("automate: node {node_id} (a {}) has no param {}", n.type_name(), code.as_str())))
    }

    pub fn set_oscillator_type(&mut self, node_id: isize, osc_type: OscillatorType) -> Result<(), AudioGraphError> {
        let n = self.require_node_mut(node_id, "an oscillator's type")?;
        match n {
            GraphNode::Oscillator(osc) => {
                osc.osc_type = osc_type;
                Ok(())
            }
            other => Err(AudioGraphError::new(format!("an oscillator's type: node {node_id} is a {}", other.type_name()))),
        }
    }

    pub fn set_biquad_type(&mut self, node_id: isize, filter_type: BiquadType) -> Result<(), AudioGraphError> {
        let n = self.require_node_mut(node_id, "a filter's type")?;
        match n {
            GraphNode::Biquad(bq) => {
                bq.filter_type = filter_type;
                Ok(())
            }
            other => Err(AudioGraphError::new(format!("a filter's type: node {node_id} is a {}", other.type_name()))),
        }
    }

    pub fn set_loop(&mut self, node_id: isize, loop_enabled: bool) -> Result<(), AudioGraphError> {
        let n = self.require_node_mut(node_id, "loop")?;
        match n {
            GraphNode::BufferSource(bs) => {
                bs.loop_enabled = loop_enabled;
                Ok(())
            }
            other => Err(AudioGraphError::new(format!("loop: node {node_id} is a {}", other.type_name()))),
        }
    }

    pub fn set_normalize(&mut self, node_id: isize, normalize: bool) -> Result<(), AudioGraphError> {
        let n = self.require_node_mut(node_id, "normalize")?;
        match n {
            GraphNode::Convolver(conv) => {
                conv.normalize = normalize;
                Ok(())
            }
            other => Err(AudioGraphError::new(format!("normalize: node {node_id} is a {}", other.type_name()))),
        }
    }

    fn frame_index(&self, when: f64, what: &str) -> Result<i64, AudioGraphError> {
        if !when.is_finite() {
            return Err(AudioGraphError::new(format!("{what}: time ({when}) must be finite")));
        }
        let limit = (1i64 << 52) as f64;
        let scaled = (when * self.sample_rate).round();
        if scaled >= limit {
            return Ok(1i64 << 52);
        }
        if scaled <= -limit {
            return Ok(-(1i64 << 52));
        }
        Ok(scaled as i64)
    }

    pub fn schedule_start(&mut self, node_id: isize, when: f64, offset: f64) -> Result<(), AudioGraphError> {
        if !offset.is_finite() {
            return Err(AudioGraphError::new(format!("start: offset ({offset}) must be finite")));
        }
        let frame = self.frame_index(when, "start")?;
        let sr = self.sample_rate;
        let n = self.require_node_mut(node_id, "start")?;
        match n {
            GraphNode::Oscillator(o) => {
                o.schedule_start(frame);
                Ok(())
            }
            GraphNode::BufferSource(b) => {
                b.schedule_start(frame, offset, sr);
                Ok(())
            }
            other => Err(AudioGraphError::new(format!("start: node {node_id} (a {}) is not a source", other.type_name()))),
        }
    }

    pub fn schedule_stop(&mut self, node_id: isize, when: f64) -> Result<(), AudioGraphError> {
        let frame = self.frame_index(when, "stop")?;
        let n = self.require_node_mut(node_id, "stop")?;
        match n {
            GraphNode::Oscillator(o) => {
                o.schedule_stop(frame);
                Ok(())
            }
            GraphNode::BufferSource(b) => {
                b.schedule_stop(frame);
                Ok(())
            }
            other => Err(AudioGraphError::new(format!("stop: node {node_id} (a {}) is not a source", other.type_name()))),
        }
    }

    pub fn create_buffer(&mut self, number_of_channels: usize, length: usize, sample_rate: f64) -> isize {
        let id = self.next_buffer_id;
        self.next_buffer_id += 1;
        self.buffers.insert(id, Arc::new(SampleBuffer::new(number_of_channels, length, sample_rate)));
        id
    }

    pub fn fill_buffer_channel(&self, buffer_id: isize, channel: isize, data: &[f32]) -> Result<(), AudioGraphError> {
        let buf = self
            .buffers
            .get(&buffer_id)
            .ok_or_else(|| AudioGraphError::new(format!("a buffer's channel: no channel {channel} of buffer {buffer_id}")))?;
        let mut guard = buf.inner.write().unwrap_or_else(|e| e.into_inner());
        if channel < 0 || (channel as usize) >= guard.channels.len() {
            return Err(AudioGraphError::new(format!("a buffer's channel: no channel {channel} of buffer {buffer_id}")));
        }
        let ch = &mut guard.channels[channel as usize];
        let n = data.len().min(ch.len());
        if n > 0 {
            ch[..n].copy_from_slice(&data[..n]);
        }
        Ok(())
    }

    pub fn set_source_buffer(&mut self, node_id: isize, buffer: Option<Arc<SampleBuffer>>) -> Result<(), AudioGraphError> {
        let n = self.require_node_mut(node_id, "buffer")?;
        match n {
            GraphNode::BufferSource(s) => {
                s.buffer = buffer;
                Ok(())
            }
            GraphNode::Convolver(c) => {
                c.buffer = buffer;
                Ok(())
            }
            other => Err(AudioGraphError::new(format!(
                "buffer: node {node_id} (a {}) takes no buffer",
                other.type_name()
            ))),
        }
    }

    pub fn buffer(&self, buffer_id: isize) -> Option<Arc<SampleBuffer>> {
        self.buffers.get(&buffer_id).cloned()
    }

    pub fn reserve_buffer_id(&mut self) -> isize {
        let id = self.next_buffer_id;
        self.next_buffer_id += 1;
        id
    }

    pub fn store_rendered_buffer(&mut self, id: isize, buffer: Arc<SampleBuffer>) {
        self.buffers.insert(id, buffer);
    }

    pub fn referenced_buffer_ids(&self) -> Vec<usize> {
        let mut ids = Vec::new();
        for node in self.nodes.values() {
            match node {
                GraphNode::BufferSource(s) => {
                    if let Some(buf) = &s.buffer {
                        ids.push(Arc::as_ptr(buf) as usize);
                    }
                }
                GraphNode::Convolver(c) => {
                    if let Some(buf) = &c.buffer {
                        ids.push(Arc::as_ptr(buf) as usize);
                    }
                }
                _ => {}
            }
        }
        ids
    }

    pub fn live_bytes(&self) -> usize {
        self.buffers.values().map(|b| b.bytes()).sum()
    }

    fn render_plan(&self) -> (Vec<isize>, Vec<isize>) {
        let mut cyclic_delays = HashSet::new();
        let mut visiting = HashSet::new();
        let mut visited = HashSet::new();
        let mut stack = Vec::new();

        fn detect_cycles(
            n: isize,
            nodes: &HashMap<isize, GraphNode>,
            inputs: &HashMap<isize, Vec<isize>>,
            param_inputs: &HashMap<isize, Vec<(ParamCode, isize)>>,
            visiting: &mut HashSet<isize>,
            visited: &mut HashSet<isize>,
            stack: &mut Vec<isize>,
            cyclic_delays: &mut HashSet<isize>,
        ) {
            if visiting.contains(&n) {
                if let Some(idx) = stack.iter().rposition(|&x| x == n) {
                    for &node_id in &stack[idx..] {
                        if matches!(nodes.get(&node_id), Some(GraphNode::Delay(_))) {
                            cyclic_delays.insert(node_id);
                        }
                    }
                }
                return;
            }
            if visited.contains(&n) {
                return;
            }
            visiting.insert(n);
            stack.push(n);
            if let Some(deps) = inputs.get(&n) {
                for &dep in deps {
                    detect_cycles(dep, nodes, inputs, param_inputs, visiting, visited, stack, cyclic_delays);
                }
            }
            if let Some(edges) = param_inputs.get(&n) {
                for &(_, from) in edges {
                    detect_cycles(from, nodes, inputs, param_inputs, visiting, visited, stack, cyclic_delays);
                }
            }
            stack.pop();
            visiting.remove(&n);
            visited.insert(n);
        }

        detect_cycles(
            DESTINATION_ID,
            &self.nodes,
            &self.inputs,
            &self.param_inputs,
            &mut visiting,
            &mut visited,
            &mut stack,
            &mut cyclic_delays,
        );

        let mut order_visited = HashSet::new();
        let mut order = Vec::new();

        fn visit(
            n: isize,
            inputs: &HashMap<isize, Vec<isize>>,
            param_inputs: &HashMap<isize, Vec<(ParamCode, isize)>>,
            cyclic_delays: &HashSet<isize>,
            order_visited: &mut HashSet<isize>,
            order: &mut Vec<isize>,
        ) {
            if !order_visited.insert(n) {
                return;
            }
            if let Some(edges) = param_inputs.get(&n) {
                for &(_, from) in edges {
                    visit(from, inputs, param_inputs, cyclic_delays, order_visited, order);
                }
            }
            if !cyclic_delays.contains(&n)
                && let Some(deps) = inputs.get(&n)
            {
                for &dep in deps {
                    visit(dep, inputs, param_inputs, cyclic_delays, order_visited, order);
                }
            }
            order.push(n);
        }

        visit(DESTINATION_ID, &self.inputs, &self.param_inputs, &cyclic_delays, &mut order_visited, &mut order);
        let mut cyclic_list: Vec<isize> = cyclic_delays.into_iter().collect();
        cyclic_list.sort_unstable();
        let cyclic_set: HashSet<isize> = cyclic_list.iter().copied().collect();
        for &d in &cyclic_list {
            if let Some(deps) = self.inputs.get(&d) {
                for &dep in deps {
                    visit(dep, &self.inputs, &self.param_inputs, &cyclic_set, &mut order_visited, &mut order);
                }
            }
        }
        (order, cyclic_list)
    }

    pub fn render(&mut self) -> Vec<Vec<f32>> {
        let (order, cyclic_delays) = self.render_plan();
        let cyclic_set: HashSet<isize> = cyclic_delays.iter().copied().collect();
        let mut result = vec![vec![0.0f32; self.length]; self.number_of_channels];
        let quantum = 128usize;

        struct ModSlot {
            eval_idx: usize,
            source_indices: Vec<usize>,
        }

        enum NodePayload {
            Oscillator { node_id: isize, eval_offset: usize },
            BufferSource { node_id: isize, eval_offset: usize },
            Gain { node_id: isize, eval_offset: usize },
            Biquad { node_id: isize, eval_offset: usize },
            Panner { node_id: isize, eval_offset: usize },
            Compressor { node_id: isize, eval_offset: usize },
            Convolver { node_id: isize },
            Delay { node_id: isize, eval_offset: usize, cyclic: bool },
            Destination,
        }

        struct CompiledNode {
            payload: NodePayload,
            input_indices: Vec<usize>,
            clamp_channels: Option<usize>,
            modulations: Vec<ModSlot>,
            audio_consumers: Vec<usize>,
            awake_inputs: Vec<usize>,
            live_non_done_inputs: usize,
            inactive_ch2_count: usize,
            inactive_high_ch: Vec<usize>,
            initial_channels: usize,
            wake_quantum: usize,
            out_buf: Vec<f32>,
            out_channels: usize,
            is_silent: bool,
        }

        let mut index_by_id: HashMap<isize, usize> = HashMap::with_capacity(order.len());
        for (idx, &node_id) in order.iter().enumerate() {
            index_by_id.insert(node_id, idx);
        }

        let mut param_evals: Vec<ParamEvaluator> = Vec::with_capacity(order.len() * 2);
        let mut compiled: Vec<CompiledNode> = Vec::with_capacity(order.len());

        for &node_id in &order {
            let Some(node) = self.nodes.get(&node_id) else {
                continue;
            };
            let in_indices: Vec<usize> = self
                .inputs
                .get(&node_id)
                .map(|list| list.iter().filter_map(|id| index_by_id.get(id).copied()).collect())
                .unwrap_or_default();

            let (payload, mut mods) = match node {
                GraphNode::Oscillator(osc) => {
                    let off = param_evals.len();
                    param_evals.push(osc.frequency.make_evaluator(quantum));
                    param_evals.push(osc.detune.make_evaluator(quantum));
                    (
                        NodePayload::Oscillator { node_id, eval_offset: off },
                        vec![(ParamCode::Frequency, off), (ParamCode::Detune, off + 1)],
                    )
                }
                GraphNode::BufferSource(bs) => {
                    let off = param_evals.len();
                    param_evals.push(bs.playback_rate.make_evaluator(quantum));
                    param_evals.push(bs.detune.make_evaluator(quantum));
                    (
                        NodePayload::BufferSource { node_id, eval_offset: off },
                        vec![(ParamCode::PlaybackRate, off), (ParamCode::Detune, off + 1)],
                    )
                }
                GraphNode::Gain(g) => {
                    let off = param_evals.len();
                    param_evals.push(g.gain.make_evaluator(quantum));
                    (NodePayload::Gain { node_id, eval_offset: off }, vec![(ParamCode::Gain, off)])
                }
                GraphNode::Biquad(bq) => {
                    let off = param_evals.len();
                    param_evals.push(bq.frequency.make_evaluator(quantum));
                    param_evals.push(bq.q.make_evaluator(quantum));
                    param_evals.push(bq.gain.make_evaluator(quantum));
                    param_evals.push(bq.detune.make_evaluator(quantum));
                    (
                        NodePayload::Biquad { node_id, eval_offset: off },
                        vec![
                            (ParamCode::Frequency, off),
                            (ParamCode::Q, off + 1),
                            (ParamCode::Gain, off + 2),
                            (ParamCode::Detune, off + 3),
                        ],
                    )
                }
                GraphNode::Panner(p) => {
                    let off = param_evals.len();
                    param_evals.push(p.pan.make_evaluator(quantum));
                    (NodePayload::Panner { node_id, eval_offset: off }, vec![(ParamCode::Pan, off)])
                }
                GraphNode::Compressor(comp) => {
                    let off = param_evals.len();
                    param_evals.push(comp.threshold.make_evaluator(quantum));
                    param_evals.push(comp.knee.make_evaluator(quantum));
                    param_evals.push(comp.ratio.make_evaluator(quantum));
                    param_evals.push(comp.attack.make_evaluator(quantum));
                    param_evals.push(comp.release.make_evaluator(quantum));
                    (
                        NodePayload::Compressor { node_id, eval_offset: off },
                        vec![
                            (ParamCode::Threshold, off),
                            (ParamCode::Knee, off + 1),
                            (ParamCode::Ratio, off + 2),
                            (ParamCode::Attack, off + 3),
                            (ParamCode::Release, off + 4),
                        ],
                    )
                }
                GraphNode::Convolver(_) => (NodePayload::Convolver { node_id }, Vec::new()),
                GraphNode::Delay(d) => {
                    let off = param_evals.len();
                    param_evals.push(d.delay_time.make_evaluator(quantum));
                    (
                        NodePayload::Delay {
                            node_id,
                            eval_offset: off,
                            cyclic: cyclic_set.contains(&node_id),
                        },
                        vec![(ParamCode::DelayTime, off)],
                    )
                }
                GraphNode::Destination => (NodePayload::Destination, Vec::new()),
            };

            let mut modulations = Vec::new();
            if let Some(edges) = self.param_inputs.get(&node_id) {
                for &(code, from) in edges {
                    let Some(&src_idx) = index_by_id.get(&from) else {
                        continue;
                    };
                    if let Some(&(_, eval_idx)) = mods.iter().find(|&&(c, _)| c == code) {
                        if let Some(slot) = modulations.iter_mut().find(|s: &&mut ModSlot| s.eval_idx == eval_idx) {
                            slot.source_indices.push(src_idx);
                        } else {
                            modulations.push(ModSlot {
                                eval_idx,
                                source_indices: vec![src_idx],
                            });
                        }
                    }
                }
            }
            mods.clear();

            compiled.push(CompiledNode {
                payload,
                input_indices: in_indices,
                clamp_channels: node.clamp_channels(),
                modulations,
                audio_consumers: Vec::new(),
                awake_inputs: Vec::new(),
                live_non_done_inputs: 0,
                inactive_ch2_count: 0,
                inactive_high_ch: Vec::new(),
                initial_channels: 1,
                wake_quantum: usize::MAX,
                out_buf: Vec::new(),
                out_channels: 1,
                is_silent: true,
            });
        }

        let node_count = compiled.len();
        let dest_index = index_by_id.get(&DESTINATION_ID).copied();

        for i in 0..node_count {
            let in_list = compiled[i].input_indices.clone();
            for src in in_list {
                compiled[src].audio_consumers.push(i);
            }
            let (init_ch, wake_q) = match compiled[i].payload {
                NodePayload::Oscillator { node_id, .. } => {
                    let Some(GraphNode::Oscillator(osc)) = self.nodes.get(&node_id) else {
                        unreachable!()
                    };
                    let wq = if let Some(start_f) = osc.start_frame {
                        let stop_f = osc.stop_frame.unwrap_or(i64::MAX);
                        if stop_f <= start_f { usize::MAX } else { (start_f.max(0) as usize) / quantum }
                    } else {
                        usize::MAX
                    };
                    (1, wq)
                }
                NodePayload::BufferSource { node_id, .. } => {
                    let Some(GraphNode::BufferSource(bs)) = self.nodes.get(&node_id) else {
                        unreachable!()
                    };
                    if let (Some(buf), Some(start_f)) = (&bs.buffer, bs.start_frame) {
                        let len = buf.length();
                        if len > 0 {
                            let ch = buf.number_of_channels();
                            let stop_f = bs.stop_frame.unwrap_or(i64::MAX);
                            let wq = if stop_f <= start_f { usize::MAX } else { (start_f.max(0) as usize) / quantum };
                            (ch, wq)
                        } else {
                            (1, usize::MAX)
                        }
                    } else {
                        (1, usize::MAX)
                    }
                }
                NodePayload::Panner { .. } => {
                    let min_q = compiled[i]
                        .input_indices
                        .iter()
                        .map(|&src| compiled[src].wake_quantum)
                        .min()
                        .unwrap_or(usize::MAX);
                    (2, min_q)
                }
                NodePayload::Compressor { .. } => (2, 0),
                NodePayload::Convolver { .. } => (1, 0),
                NodePayload::Delay { cyclic, .. } => {
                    let mut max_ch = 1;
                    let mut min_q = usize::MAX;
                    for &src in &compiled[i].input_indices {
                        max_ch = max_ch.max(compiled[src].initial_channels);
                        min_q = min_q.min(compiled[src].wake_quantum);
                    }
                    (max_ch, if cyclic { 0 } else { min_q })
                }
                NodePayload::Destination => {
                    let min_q = compiled[i]
                        .input_indices
                        .iter()
                        .map(|&src| compiled[src].wake_quantum)
                        .min()
                        .unwrap_or(usize::MAX);
                    (2, min_q)
                }
                NodePayload::Gain { .. } | NodePayload::Biquad { .. } => {
                    let mut max_ch = 1;
                    let mut min_q = usize::MAX;
                    for &src in &compiled[i].input_indices {
                        max_ch = max_ch.max(compiled[src].initial_channels);
                        min_q = min_q.min(compiled[src].wake_quantum);
                    }
                    if let Some(clamp) = compiled[i].clamp_channels {
                        max_ch = max_ch.min(clamp);
                    }
                    (max_ch.max(1), min_q)
                }
            };
            compiled[i].initial_channels = init_ch;
            compiled[i].out_channels = init_ch;
            compiled[i].wake_quantum = wake_q;
        }

        for i in 0..node_count {
            let mut ch2 = 0usize;
            let mut high_ch = Vec::new();
            let mut live_count = 0usize;
            for &src in &compiled[i].input_indices {
                let ch = compiled[src].initial_channels;
                if ch == 2 {
                    ch2 += 1;
                } else if ch > 2 {
                    high_ch.push(ch);
                }
                if compiled[src].wake_quantum < usize::MAX {
                    live_count += 1;
                }
            }
            compiled[i].inactive_ch2_count = ch2;
            compiled[i].inactive_high_ch = high_ch;
            compiled[i].live_non_done_inputs = live_count;
        }

        let mut wake_schedule: Vec<(usize, usize)> = compiled
            .iter()
            .enumerate()
            .filter_map(|(i, c)| (c.wake_quantum < usize::MAX).then_some((c.wake_quantum, i)))
            .collect();
        wake_schedule.sort_unstable();

        struct CyclicWrite {
            node_id: isize,
            input_indices: Vec<usize>,
            clamp_channels: Option<usize>,
        }
        let cyclic_writes: Vec<CyclicWrite> = cyclic_delays
            .iter()
            .filter_map(|&node_id| {
                let clamp_channels = self.nodes.get(&node_id)?.clamp_channels();
                let input_indices = self
                    .inputs
                    .get(&node_id)
                    .map(|list| list.iter().filter_map(|id| index_by_id.get(id).copied()).collect())
                    .unwrap_or_default();
                Some(CyclicWrite {
                    node_id,
                    input_indices,
                    clamp_channels,
                })
            })
            .collect();

        let mut mix_scratch = vec![0.0f32; MAX_CHANNELS * quantum];
        let mut node_out_scratch = Vec::<f32>::new();

        #[derive(Clone, Copy)]
        enum MixedInput {
            Silent(usize),
            SingleSrc { src_idx: usize, ch: usize },
            Scratch(usize),
        }

        fn mix_inputs(
            compiled: &[CompiledNode],
            indices: &[usize],
            inactive_ch2_count: usize,
            inactive_high_ch: &[usize],
            clamp: Option<usize>,
            count: usize,
            quantum: usize,
            mix_scratch: &mut [f32],
        ) -> MixedInput {
            let mut max_ch = if inactive_ch2_count > 0 { 2 } else { 1 };
            for &h in inactive_high_ch {
                if h > max_ch {
                    max_ch = h;
                }
            }
            let mut active_count = 0usize;
            let mut single_src = 0usize;
            for &src in indices {
                let ch = compiled[src].out_channels;
                if ch > max_ch {
                    max_ch = ch;
                }
                if !compiled[src].is_silent {
                    active_count += 1;
                    single_src = src;
                }
            }
            if let Some(c) = clamp {
                max_ch = max_ch.min(c);
            }
            max_ch = max_ch.max(1);
            if active_count == 0 {
                return MixedInput::Silent(max_ch);
            }
            if active_count == 1 {
                let src_ch = compiled[single_src].out_channels;
                if src_ch == max_ch {
                    return MixedInput::SingleSrc {
                        src_idx: single_src,
                        ch: max_ch,
                    };
                }
                let src_buf = &compiled[single_src].out_buf;
                for c in 0..max_ch {
                    let s_ch = c.min(src_ch - 1);
                    mix_scratch[c * quantum..c * quantum + count].copy_from_slice(&src_buf[s_ch * quantum..s_ch * quantum + count]);
                }
                return MixedInput::Scratch(max_ch);
            }
            let mut copied_first = false;
            for &src in indices {
                if compiled[src].is_silent {
                    continue;
                }
                let src_ch = compiled[src].out_channels;
                let src_buf = &compiled[src].out_buf;
                if !copied_first {
                    for c in 0..max_ch {
                        let s_ch = c.min(src_ch - 1);
                        mix_scratch[c * quantum..c * quantum + count].copy_from_slice(&src_buf[s_ch * quantum..s_ch * quantum + count]);
                    }
                    copied_first = true;
                } else {
                    for c in 0..max_ch {
                        let s_ch = c.min(src_ch - 1);
                        let src_s = &src_buf[s_ch * quantum..s_ch * quantum + count];
                        let dst_s = &mut mix_scratch[c * quantum..c * quantum + count];
                        for i in 0..count {
                            dst_s[i] += src_s[i];
                        }
                    }
                }
            }
            MixedInput::Scratch(max_ch)
        }

        fn resolve_input<'a>(mixed: MixedInput, compiled: &'a [CompiledNode], mix_scratch: &'a [f32]) -> (Option<&'a [f32]>, usize, bool) {
            match mixed {
                MixedInput::Silent(ch) => (None, ch, true),
                MixedInput::SingleSrc { src_idx, ch } => (Some(compiled[src_idx].out_buf.as_slice()), ch, false),
                MixedInput::Scratch(ch) => (Some(mix_scratch), ch, false),
            }
        }

        fn retire_node(compiled: &mut [CompiledNode], idx: usize) {
            compiled[idx].is_silent = true;
            let final_ch = compiled[idx].out_channels;
            let consumers = compiled[idx].audio_consumers.clone();
            for dst in consumers {
                if let Some(rm_idx) = compiled[dst].awake_inputs.iter().position(|&x| x == idx) {
                    compiled[dst].awake_inputs.swap_remove(rm_idx);
                }
                compiled[dst].live_non_done_inputs -= 1;
                if final_ch == 2 {
                    compiled[dst].inactive_ch2_count += 1;
                } else if final_ch > 2 {
                    compiled[dst].inactive_high_ch.push(final_ch);
                }
            }
        }

        let mut active_nodes: Vec<usize> = Vec::with_capacity(node_count.min(256));
        let mut merged_nodes: Vec<usize> = Vec::with_capacity(node_count.min(256));
        let mut waking_batch: Vec<usize> = Vec::new();
        let mut wake_cursor = 0usize;
        let wake_total = wake_schedule.len();
        let mut quantum_start = 0usize;
        let mut quantum_idx = 0usize;

        while quantum_start < self.length {
            let count = quantum.min(self.length - quantum_start);

            if wake_cursor < wake_total && wake_schedule[wake_cursor].0 <= quantum_idx {
                waking_batch.clear();
                while wake_cursor < wake_total && wake_schedule[wake_cursor].0 <= quantum_idx {
                    let idx = wake_schedule[wake_cursor].1;
                    wake_cursor += 1;
                    waking_batch.push(idx);
                    let init_ch = compiled[idx].initial_channels;
                    let consumers = compiled[idx].audio_consumers.clone();
                    for dst in consumers {
                        compiled[dst].awake_inputs.push(idx);
                        if init_ch == 2 {
                            compiled[dst].inactive_ch2_count -= 1;
                        } else if init_ch > 2
                            && let Some(hi) = compiled[dst].inactive_high_ch.iter().position(|&x| x == init_ch)
                        {
                            compiled[dst].inactive_high_ch.remove(hi);
                        }
                    }
                }
                if active_nodes.is_empty() {
                    active_nodes.extend_from_slice(&waking_batch);
                } else {
                    merged_nodes.clear();
                    let (mut a, mut b) = (0usize, 0usize);
                    while a < active_nodes.len() && b < waking_batch.len() {
                        if active_nodes[a] < waking_batch[b] {
                            merged_nodes.push(active_nodes[a]);
                            a += 1;
                        } else {
                            merged_nodes.push(waking_batch[b]);
                            b += 1;
                        }
                    }
                    merged_nodes.extend_from_slice(&active_nodes[a..]);
                    merged_nodes.extend_from_slice(&waking_batch[b..]);
                    std::mem::swap(&mut active_nodes, &mut merged_nodes);
                }
            }

            let mut retired_positions = Vec::new();
            for pos in 0..active_nodes.len() {
                let idx = active_nodes[pos];
                for mod_slot in &compiled[idx].modulations {
                    let eval = &mut param_evals[mod_slot.eval_idx];
                    eval.clear_modulation(count);
                    for &src_idx in &mod_slot.source_indices {
                        if !compiled[src_idx].is_silent && !compiled[src_idx].out_buf.is_empty() {
                            eval.add_modulation_planar(&compiled[src_idx].out_buf, quantum, compiled[src_idx].out_channels, count);
                        }
                    }
                }

                match compiled[idx].payload {
                    NodePayload::Oscillator { node_id, eval_offset } => {
                        let Some(GraphNode::Oscillator(osc)) = self.nodes.get_mut(&node_id) else {
                            unreachable!()
                        };
                        if let Some(stop_f) = osc.stop_frame
                            && (quantum_start as i64) >= stop_f
                        {
                            compiled[idx].out_channels = 1;
                            retire_node(&mut compiled, idx);
                            retired_positions.push(pos);
                            continue;
                        }
                        if compiled[idx].out_buf.len() < quantum {
                            compiled[idx].out_buf.resize(quantum, 0.0);
                        }
                        let (f_eval, d_eval) = {
                            let (_, rest) = param_evals.split_at_mut(eval_offset);
                            let (a, b) = rest.split_at_mut(1);
                            (&mut a[0], &mut b[0])
                        };
                        let silent = osc.process_block(&mut compiled[idx].out_buf, count, quantum_start as i64, self.sample_rate, f_eval, d_eval);
                        compiled[idx].out_channels = 1;
                        compiled[idx].is_silent = silent;
                    }

                    NodePayload::BufferSource { node_id, eval_offset } => {
                        let Some(GraphNode::BufferSource(bs)) = self.nodes.get_mut(&node_id) else {
                            unreachable!()
                        };
                        let ch = bs.buffer.as_ref().map_or(1, |b| b.number_of_channels());
                        if bs.stop_frame.is_some_and(|stop_f| (quantum_start as i64) >= stop_f) || bs.is_exhausted {
                            compiled[idx].out_channels = ch;
                            retire_node(&mut compiled, idx);
                            retired_positions.push(pos);
                            continue;
                        }
                        let need_len = ch * quantum;
                        if compiled[idx].out_buf.len() < need_len {
                            compiled[idx].out_buf.resize(need_len, 0.0);
                        }
                        let (r_eval, d_eval) = {
                            let (_, rest) = param_evals.split_at_mut(eval_offset);
                            let (a, b) = rest.split_at_mut(1);
                            (&mut a[0], &mut b[0])
                        };
                        let silent = bs.process_block(
                            &mut compiled[idx].out_buf,
                            quantum,
                            count,
                            quantum_start as i64,
                            self.sample_rate,
                            r_eval,
                            d_eval,
                        );
                        compiled[idx].out_channels = ch;
                        compiled[idx].is_silent = silent;
                        if silent && bs.is_exhausted {
                            retire_node(&mut compiled, idx);
                            retired_positions.push(pos);
                        }
                    }

                    NodePayload::Gain { node_id, eval_offset } => {
                        if compiled[idx].live_non_done_inputs == 0 {
                            retire_node(&mut compiled, idx);
                            retired_positions.push(pos);
                            continue;
                        }
                        let mixed = mix_inputs(
                            &compiled,
                            &compiled[idx].awake_inputs,
                            compiled[idx].inactive_ch2_count,
                            &compiled[idx].inactive_high_ch,
                            compiled[idx].clamp_channels,
                            count,
                            quantum,
                            &mut mix_scratch,
                        );
                        let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                        if in_silent {
                            compiled[idx].out_channels = in_ch;
                            compiled[idx].is_silent = true;
                            continue;
                        }
                        let need_len = in_ch * quantum;
                        if node_out_scratch.len() < need_len {
                            node_out_scratch.resize(need_len, 0.0);
                        }
                        let Some(GraphNode::Gain(g_node)) = self.nodes.get_mut(&node_id) else {
                            unreachable!()
                        };
                        let silent = g_node.process_block(
                            in_base,
                            quantum,
                            in_ch,
                            false,
                            &mut node_out_scratch[..need_len],
                            quantum,
                            count,
                            quantum_start,
                            self.sample_rate,
                            &mut param_evals[eval_offset],
                        );
                        compiled[idx].out_channels = in_ch;
                        compiled[idx].is_silent = silent;
                        if !silent {
                            if compiled[idx].out_buf.len() < need_len {
                                compiled[idx].out_buf.resize(need_len, 0.0);
                            }
                            compiled[idx].out_buf[..need_len].copy_from_slice(&node_out_scratch[..need_len]);
                        }
                    }

                    NodePayload::Biquad { node_id, eval_offset } => {
                        let mixed = mix_inputs(
                            &compiled,
                            &compiled[idx].awake_inputs,
                            compiled[idx].inactive_ch2_count,
                            &compiled[idx].inactive_high_ch,
                            compiled[idx].clamp_channels,
                            count,
                            quantum,
                            &mut mix_scratch,
                        );
                        let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                        let Some(GraphNode::Biquad(bq)) = self.nodes.get_mut(&node_id) else {
                            unreachable!()
                        };
                        if in_silent && bq.is_settled() {
                            compiled[idx].out_channels = in_ch;
                            compiled[idx].is_silent = true;
                            if compiled[idx].live_non_done_inputs == 0 {
                                retire_node(&mut compiled, idx);
                                retired_positions.push(pos);
                            }
                            continue;
                        }
                        let need_len = in_ch * quantum;
                        if node_out_scratch.len() < need_len {
                            node_out_scratch.resize(need_len, 0.0);
                        }
                        let (_, rest) = param_evals.split_at_mut(eval_offset);
                        let (fe, rest) = rest.split_at_mut(1);
                        let (qe, rest) = rest.split_at_mut(1);
                        let (ge, de) = rest.split_at_mut(1);
                        let silent = bq.process_block(
                            in_base,
                            quantum,
                            in_ch,
                            in_silent,
                            &mut node_out_scratch[..need_len],
                            quantum,
                            count,
                            quantum_start,
                            self.sample_rate,
                            &mut fe[0],
                            &mut qe[0],
                            &mut ge[0],
                            &mut de[0],
                        );
                        compiled[idx].out_channels = in_ch;
                        compiled[idx].is_silent = silent;
                        if !silent {
                            if compiled[idx].out_buf.len() < need_len {
                                compiled[idx].out_buf.resize(need_len, 0.0);
                            }
                            compiled[idx].out_buf[..need_len].copy_from_slice(&node_out_scratch[..need_len]);
                        }
                    }

                    NodePayload::Panner { node_id, eval_offset } => {
                        if compiled[idx].live_non_done_inputs == 0 {
                            compiled[idx].out_channels = 2;
                            retire_node(&mut compiled, idx);
                            retired_positions.push(pos);
                            continue;
                        }
                        let mixed = mix_inputs(
                            &compiled,
                            &compiled[idx].awake_inputs,
                            compiled[idx].inactive_ch2_count,
                            &compiled[idx].inactive_high_ch,
                            compiled[idx].clamp_channels,
                            count,
                            quantum,
                            &mut mix_scratch,
                        );
                        let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                        if in_silent {
                            compiled[idx].out_channels = 2;
                            compiled[idx].is_silent = true;
                            continue;
                        }
                        let need_len = 2 * quantum;
                        if node_out_scratch.len() < need_len {
                            node_out_scratch.resize(need_len, 0.0);
                        }
                        let Some(GraphNode::Panner(panner)) = self.nodes.get_mut(&node_id) else {
                            unreachable!()
                        };
                        let silent = panner.process_block(
                            in_base,
                            quantum,
                            in_ch,
                            false,
                            &mut node_out_scratch[..need_len],
                            quantum,
                            count,
                            quantum_start,
                            self.sample_rate,
                            &mut param_evals[eval_offset],
                        );
                        compiled[idx].out_channels = 2;
                        compiled[idx].is_silent = silent;
                        if !silent {
                            if compiled[idx].out_buf.len() < need_len {
                                compiled[idx].out_buf.resize(need_len, 0.0);
                            }
                            compiled[idx].out_buf[..need_len].copy_from_slice(&node_out_scratch[..need_len]);
                        }
                    }

                    NodePayload::Compressor { node_id, eval_offset } => {
                        let mixed = mix_inputs(
                            &compiled,
                            &compiled[idx].awake_inputs,
                            compiled[idx].inactive_ch2_count,
                            &compiled[idx].inactive_high_ch,
                            compiled[idx].clamp_channels,
                            count,
                            quantum,
                            &mut mix_scratch,
                        );
                        let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                        let need_len = 2 * quantum;
                        if node_out_scratch.len() < need_len {
                            node_out_scratch.resize(need_len, 0.0);
                        }
                        let Some(GraphNode::Compressor(comp)) = self.nodes.get_mut(&node_id) else {
                            unreachable!()
                        };
                        let (_, rest) = param_evals.split_at_mut(eval_offset);
                        let (te, rest) = rest.split_at_mut(1);
                        let (ke, rest) = rest.split_at_mut(1);
                        let (re, rest) = rest.split_at_mut(1);
                        let (ae, rel_e) = rest.split_at_mut(1);
                        let silent = comp.process_block(
                            in_base,
                            quantum,
                            in_ch,
                            in_silent,
                            &mut node_out_scratch[..need_len],
                            quantum,
                            count,
                            quantum_start,
                            self.sample_rate,
                            &mut te[0],
                            &mut ke[0],
                            &mut re[0],
                            &mut ae[0],
                            &mut rel_e[0],
                        );
                        compiled[idx].out_channels = 2;
                        compiled[idx].is_silent = silent;
                        if !silent {
                            if compiled[idx].out_buf.len() < need_len {
                                compiled[idx].out_buf.resize(need_len, 0.0);
                            }
                            compiled[idx].out_buf[..need_len].copy_from_slice(&node_out_scratch[..need_len]);
                        }
                    }

                    NodePayload::Convolver { node_id } => {
                        let mixed = mix_inputs(
                            &compiled,
                            &compiled[idx].awake_inputs,
                            compiled[idx].inactive_ch2_count,
                            &compiled[idx].inactive_high_ch,
                            compiled[idx].clamp_channels,
                            count,
                            quantum,
                            &mut mix_scratch,
                        );
                        let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                        let Some(GraphNode::Convolver(conv_node)) = self.nodes.get_mut(&node_id) else {
                            unreachable!()
                        };
                        let Some(conv) = conv_node.prepare(in_ch, self.sample_rate) else {
                            compiled[idx].out_channels = 1;
                            compiled[idx].is_silent = true;
                            continue;
                        };
                        let out_ch = conv.output_channel_count;
                        let need_len = out_ch * quantum;
                        if node_out_scratch.len() < need_len {
                            node_out_scratch.resize(need_len, 0.0);
                        }
                        let silent = conv.process_block(in_base, quantum, in_ch, in_silent, &mut node_out_scratch[..need_len], quantum, count);
                        compiled[idx].out_channels = out_ch;
                        compiled[idx].is_silent = silent;
                        if !silent {
                            if compiled[idx].out_buf.len() < need_len {
                                compiled[idx].out_buf.resize(need_len, 0.0);
                            }
                            compiled[idx].out_buf[..need_len].copy_from_slice(&node_out_scratch[..need_len]);
                        }
                    }

                    NodePayload::Delay { node_id, eval_offset, cyclic } => {
                        if cyclic {
                            let Some(GraphNode::Delay(delay)) = self.nodes.get_mut(&node_id) else {
                                unreachable!()
                            };
                            let out_ch = delay.output_channel_count();
                            compiled[idx].out_channels = out_ch;
                            let need_len = out_ch * quantum;
                            if compiled[idx].out_buf.len() < need_len {
                                compiled[idx].out_buf.resize(need_len, 0.0);
                            }
                            let silent = delay.read_cycle_block(
                                &mut compiled[idx].out_buf,
                                quantum,
                                count,
                                quantum_start,
                                self.sample_rate,
                                &mut param_evals[eval_offset],
                            );
                            compiled[idx].is_silent = silent;
                        } else {
                            let mixed = mix_inputs(
                                &compiled,
                                &compiled[idx].awake_inputs,
                                compiled[idx].inactive_ch2_count,
                                &compiled[idx].inactive_high_ch,
                                compiled[idx].clamp_channels,
                                count,
                                quantum,
                                &mut mix_scratch,
                            );
                            let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                            let Some(GraphNode::Delay(delay)) = self.nodes.get_mut(&node_id) else {
                                unreachable!()
                            };
                            if in_silent && delay.is_drained() {
                                compiled[idx].out_channels = in_ch;
                                compiled[idx].is_silent = true;
                                if compiled[idx].live_non_done_inputs == 0 {
                                    retire_node(&mut compiled, idx);
                                    retired_positions.push(pos);
                                }
                                continue;
                            }
                            let need_len = in_ch * quantum;
                            if node_out_scratch.len() < need_len {
                                node_out_scratch.resize(need_len, 0.0);
                            }
                            let silent = delay.process_block(
                                in_base,
                                quantum,
                                in_ch,
                                in_silent,
                                &mut node_out_scratch[..need_len],
                                quantum,
                                count,
                                quantum_start,
                                self.sample_rate,
                                &mut param_evals[eval_offset],
                            );
                            compiled[idx].out_channels = in_ch;
                            compiled[idx].is_silent = silent;
                            if !silent {
                                if compiled[idx].out_buf.len() < need_len {
                                    compiled[idx].out_buf.resize(need_len, 0.0);
                                }
                                compiled[idx].out_buf[..need_len].copy_from_slice(&node_out_scratch[..need_len]);
                            }
                        }
                    }

                    NodePayload::Destination => {
                        let mixed = mix_inputs(
                            &compiled,
                            &compiled[idx].awake_inputs,
                            compiled[idx].inactive_ch2_count,
                            &compiled[idx].inactive_high_ch,
                            compiled[idx].clamp_channels,
                            count,
                            quantum,
                            &mut mix_scratch,
                        );
                        let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                        if in_silent || in_base.is_none() {
                            compiled[idx].out_channels = 2;
                            compiled[idx].is_silent = true;
                            continue;
                        }
                        let Some(src) = in_base else {
                            continue;
                        };
                        let need_len = 2 * quantum;
                        if node_out_scratch.len() < need_len {
                            node_out_scratch.resize(need_len, 0.0);
                        }
                        node_out_scratch[..count].copy_from_slice(&src[..count]);
                        let r_off = if in_ch >= 2 { quantum } else { 0 };
                        node_out_scratch[quantum..quantum + count].copy_from_slice(&src[r_off..r_off + count]);
                        compiled[idx].out_channels = 2;
                        compiled[idx].is_silent = false;
                        if compiled[idx].out_buf.len() < need_len {
                            compiled[idx].out_buf.resize(need_len, 0.0);
                        }
                        compiled[idx].out_buf[..need_len].copy_from_slice(&node_out_scratch[..need_len]);
                    }
                }
            }

            if !retired_positions.is_empty() {
                for pos in retired_positions.into_iter().rev() {
                    active_nodes.remove(pos);
                }
            }

            for cw in &cyclic_writes {
                let mixed = mix_inputs(&compiled, &cw.input_indices, 0, &[], cw.clamp_channels, count, quantum, &mut mix_scratch);
                let (in_base, in_ch, in_silent) = resolve_input(mixed, &compiled, &mix_scratch);
                let Some(GraphNode::Delay(delay)) = self.nodes.get_mut(&cw.node_id) else {
                    continue;
                };
                delay.write_cycle_block(in_base, quantum, in_ch, in_silent, count);
            }

            if let Some(d_idx) = dest_index
                && !compiled[d_idx].is_silent
                && !compiled[d_idx].out_buf.is_empty()
            {
                let ch_count = self.number_of_channels.min(compiled[d_idx].out_channels);
                for c in 0..ch_count {
                    result[c][quantum_start..quantum_start + count].copy_from_slice(&compiled[d_idx].out_buf[c * quantum..c * quantum + count]);
                }
            }

            quantum_start += count;
            quantum_idx += 1;
        }

        result
    }

    pub fn render_to_buffer(&mut self) -> isize {
        let id = self.reserve_buffer_id();
        let channels = self.render();
        self.store_rendered_buffer(id, Arc::new(SampleBuffer::from_channels(channels, self.sample_rate)));
        id
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sine_gain_and_error_prefixes() {
        let sr = 48_000.0;
        let mut g = AudioGraph::new(2, sr as usize, sr);
        let osc = g.create_node(NodeKind::Oscillator);
        g.set_oscillator_type(osc, OscillatorType::Sine).unwrap();
        g.param(osc, ParamCode::Frequency).unwrap().set_value(440.0);
        let gain = g.create_node(NodeKind::Gain);
        g.param(gain, ParamCode::Gain).unwrap().set_value(0.5);
        g.connect(osc, gain).unwrap();
        g.connect(gain, DESTINATION_ID).unwrap();
        g.schedule_start(osc, 0.0, 0.0).unwrap();

        let res = g.render();
        assert_eq!(res.len(), 2);
        let sum_sq: f32 = res[0].iter().map(|x| x * x).sum();
        let rms = (sum_sq / (res[0].len() as f32)).sqrt();
        assert!((rms - (0.5 / std::f32::consts::SQRT_2)).abs() < 0.01);

        let err = g.set_loop(gain, true).unwrap_err();
        assert!(err.description.starts_with(&format!("loop: node {gain} is a")));
        let err2 = g.connect(gain, 999).unwrap_err();
        assert!(err2.description.starts_with("connect: no node 999"));
    }

    #[test]
    fn feedback_delay_cycle_decays_geometrically() {
        let sr = 48_000.0;
        let delay_samples = 480;
        let total = 4800;
        let mut g = AudioGraph::new(1, total, sr);
        let buf_id = g.create_buffer(1, total, sr);
        let mut impulse = vec![0.0f32; total];
        impulse[0] = 1.0;
        g.fill_buffer_channel(buf_id, 0, &impulse).unwrap();

        let src = g.create_node(NodeKind::BufferSource);
        g.set_source_buffer(src, g.buffer(buf_id)).unwrap();
        let delay = g.create_delay(1.0).unwrap();
        g.param(delay, ParamCode::DelayTime).unwrap().set_value((delay_samples as f64) / sr);
        let fb = g.create_node(NodeKind::Gain);
        g.param(fb, ParamCode::Gain).unwrap().set_value(0.5);

        g.connect(src, delay).unwrap();
        g.connect(delay, fb).unwrap();
        g.connect(fb, delay).unwrap();
        g.connect(delay, DESTINATION_ID).unwrap();
        g.schedule_start(src, 0.0, 0.0).unwrap();

        let out = g.render();
        for k in 1..=6 {
            let expected = 0.5f32.powi(k - 1);
            let actual = out[0][(k as usize) * delay_samples];
            assert!((actual - expected).abs() < 1e-5, "echo {k}: {actual} vs {expected}");
        }
    }
}
