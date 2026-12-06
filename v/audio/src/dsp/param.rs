// param.rs: Web Audio AudioParam automation timeline and audio-rate modulation accumulator.

use std::sync::{Arc, Mutex};

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum EventKind {
    SetValue,
    LinearRamp,
    ExponentialRamp,
    SetTarget,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct AutomationEvent {
    pub kind: EventKind,
    pub time: f64,
    pub value: f64,
    pub time_constant: f64,
}

impl AutomationEvent {
    pub const fn new(kind: EventKind, time: f64, value: f64, time_constant: f64) -> Self {
        Self {
            kind,
            time,
            value,
            time_constant,
        }
    }
}

#[derive(Debug, Clone)]
pub struct AudioParamInner {
    pub default_value: f64,
    pub events: Vec<AutomationEvent>,
    pub has_modulators: bool,
    pub modulation_buffer: Vec<f32>,
    pub modulation_count: usize,
}

impl AudioParamInner {
    pub fn new(default_value: f64) -> Self {
        Self {
            default_value,
            events: Vec::new(),
            has_modulators: false,
            modulation_buffer: Vec::new(),
            modulation_count: 0,
        }
    }

    pub fn set_value(&mut self, v: f64) {
        self.set_value_at_time(v, 0.0);
    }

    pub fn set_value_at_time(&mut self, value: f64, time: f64) {
        self.insert(AutomationEvent::new(EventKind::SetValue, time, value, 0.0));
    }

    pub fn linear_ramp_to_value_at_time(&mut self, value: f64, end_time: f64) {
        self.seed_if_empty();
        self.insert(AutomationEvent::new(EventKind::LinearRamp, end_time, value, 0.0));
    }

    pub fn exponential_ramp_to_value_at_time(&mut self, value: f64, end_time: f64) {
        self.seed_if_empty();
        self.insert(AutomationEvent::new(EventKind::ExponentialRamp, end_time, value, 0.0));
    }

    pub fn set_target_at_time(&mut self, target: f64, start_time: f64, time_constant: f64) {
        self.insert(AutomationEvent::new(EventKind::SetTarget, start_time, target, time_constant));
    }

    pub fn is_constant(&self) -> bool {
        self.events.is_empty() && !self.has_modulators
    }

    pub fn is_effectively_constant(&self) -> bool {
        !self.has_modulators && (self.events.is_empty() || (self.events.len() == 1 && self.events[0].kind == EventKind::SetValue && self.events[0].time <= 0.0))
    }

    pub fn constant_value_raw(&self) -> f64 {
        self.events.first().map_or(self.default_value, |e| e.value)
    }

    fn seed_if_empty(&mut self) {
        if self.events.is_empty() {
            self.events.push(AutomationEvent::new(EventKind::SetValue, 0.0, self.default_value, 0.0));
        }
    }

    fn insert(&mut self, e: AutomationEvent) {
        let mut i = self.events.len();
        while i > 0 && self.events[i - 1].time > e.time {
            i -= 1;
        }
        self.events.insert(i, e);
    }

    fn value_at(&self, i: usize) -> f64 {
        match self.events[i].kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => self.events[i].value,
            EventKind::SetTarget => self.value_just_before(i),
        }
    }

    fn value_just_before(&self, i: usize) -> f64 {
        if i == 0 {
            return self.default_value;
        }
        let prev = self.events[i - 1];
        match prev.kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => prev.value,
            EventKind::SetTarget => {
                let v0 = self.value_just_before(i - 1);
                let dt = self.events[i].time - prev.time;
                if prev.time_constant > 0.0 {
                    prev.value + (v0 - prev.value) * (-dt / prev.time_constant).exp()
                } else {
                    prev.value
                }
            }
        }
    }

    fn set_target_value(&self, i: usize, t: f64) -> f64 {
        let e = self.events[i];
        let v0 = self.value_just_before(i);
        if e.time_constant <= 0.0 {
            e.value
        } else {
            e.value + (v0 - e.value) * (-(t - e.time) / e.time_constant).exp()
        }
    }

    fn segment_index(&self, t: f64) -> usize {
        let last = self.events.len() - 1;
        if t >= self.events[last].time {
            return last;
        }
        let mut lo = 0usize;
        let mut hi = last;
        let mut p = 0usize;
        while lo <= hi {
            let mid = (lo + hi) >> 1;
            if self.events[mid].time <= t {
                p = mid;
                lo = mid + 1;
            } else {
                if mid == 0 {
                    break;
                }
                hi = mid - 1;
            }
        }
        p
    }

    pub fn computed_value(&self, t: f64) -> f64 {
        if self.events.is_empty() || t < self.events[0].time {
            return self.default_value;
        }
        let p = self.segment_index(t);
        if p == self.events.len() - 1 {
            let e = self.events[p];
            return match e.kind {
                EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => e.value,
                EventKind::SetTarget => self.set_target_value(p, t),
            };
        }
        let next = self.events[p + 1];
        if next.kind == EventKind::LinearRamp || next.kind == EventKind::ExponentialRamp {
            let t0 = self.events[p].time;
            let v0 = self.value_at(p);
            let t1 = next.time;
            let v1 = next.value;
            if t >= t1 {
                return v1;
            }
            let frac = if t1 > t0 { (t - t0) / (t1 - t0) } else { 1.0 };
            if next.kind == EventKind::LinearRamp {
                return v0 + (v1 - v0) * frac;
            }
            if v0 == 0.0 || (v0 < 0.0) != (v1 < 0.0) {
                return v0;
            }
            return v0 * (v1 / v0).powf(frac);
        }
        match self.events[p].kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => self.events[p].value,
            EventKind::SetTarget => self.set_target_value(p, t),
        }
    }

    pub fn render(&self, t0: f64, sample_rate: f64, out: &mut [f32]) {
        let count = out.len();
        if count == 0 {
            return;
        }
        let mut eval = ParamEvaluator::from_inner(self, Vec::new());
        eval.render(t0, count, sample_rate, out);
    }
}

/// Shared handle to an `AudioParam` (used by `AudioGraph` nodes and standalone FFI callers).
#[derive(Debug, Clone)]
pub struct AudioParam {
    pub inner: Arc<Mutex<AudioParamInner>>,
}

impl AudioParam {
    pub fn new(default_value: f64) -> Self {
        Self {
            inner: Arc::new(Mutex::new(AudioParamInner::new(default_value))),
        }
    }

    pub fn default_value(&self) -> f64 {
        self.inner.lock().unwrap().default_value
    }

    pub fn set_value(&self, v: f64) {
        self.inner.lock().unwrap().set_value(v);
    }

    pub fn set_value_at_time(&self, value: f64, time: f64) {
        self.inner.lock().unwrap().set_value_at_time(value, time);
    }

    pub fn linear_ramp_to_value_at_time(&self, value: f64, end_time: f64) {
        self.inner.lock().unwrap().linear_ramp_to_value_at_time(value, end_time);
    }

    pub fn exponential_ramp_to_value_at_time(&self, value: f64, end_time: f64) {
        self.inner.lock().unwrap().exponential_ramp_to_value_at_time(value, end_time);
    }

    pub fn set_target_at_time(&self, target: f64, start_time: f64, time_constant: f64) {
        self.inner.lock().unwrap().set_target_at_time(target, start_time, time_constant);
    }

    pub fn computed_value(&self, at: f64) -> f64 {
        self.inner.lock().unwrap().computed_value(at)
    }

    pub fn is_constant(&self) -> bool {
        self.inner.lock().unwrap().is_constant()
    }

    pub fn set_has_modulators(&self, has: bool) {
        self.inner.lock().unwrap().has_modulators = has;
    }

    pub fn render(&self, t0: f64, sample_rate: f64, out: &mut [f32]) {
        self.inner.lock().unwrap().render(t0, sample_rate, out);
    }

    pub fn make_evaluator(&self, max_quantum: usize) -> ParamEvaluator {
        let g = self.inner.lock().unwrap();
        let mod_buf = if g.has_modulators { vec![0.0f32; max_quantum] } else { Vec::new() };
        ParamEvaluator::from_inner(&g, mod_buf)
    }
}

/// Snapshot of an `AudioParam` for one offline render pass, with monotonic cursor and inline modulation buffer.
#[derive(Debug, Clone)]
pub struct ParamEvaluator {
    pub default_value: f64,
    pub events: Vec<AutomationEvent>,
    pub is_static_constant: bool,
    pub static_value: f64,
    pub has_modulators: bool,
    pub modulation_buffer: Vec<f32>,
    pub modulation_count: usize,
    pub cursor: usize,
}

impl ParamEvaluator {
    pub fn from_inner(inner: &AudioParamInner, modulation_buffer: Vec<f32>) -> Self {
        Self {
            default_value: inner.default_value,
            events: inner.events.clone(),
            is_static_constant: inner.is_effectively_constant(),
            static_value: inner.constant_value_raw(),
            has_modulators: inner.has_modulators,
            modulation_buffer,
            modulation_count: 0,
            cursor: 0,
        }
    }

    #[inline]
    pub fn clear_modulation(&mut self, count: usize) {
        self.modulation_count = count;
        if self.modulation_buffer.len() < count {
            self.modulation_buffer.resize(count, 0.0);
        }
        self.modulation_buffer[..count].fill(0.0);
    }

    #[inline]
    pub fn add_modulation_planar(&mut self, base: &[f32], stride: usize, channels: usize, count: usize) {
        if count == 0 || channels == 0 {
            return;
        }
        let d = &mut self.modulation_buffer[..count];
        if channels == 1 {
            let s = &base[..count];
            for i in 0..count {
                d[i] += s[i];
            }
        } else if channels == 2 {
            let s0 = &base[..count];
            let s1 = &base[stride..stride + count];
            for i in 0..count {
                d[i] += 0.5 * (s0[i] + s1[i]);
            }
        } else {
            let scale = 1.0f32 / (channels as f32);
            for c in 0..channels {
                let s = &base[c * stride..c * stride + count];
                for i in 0..count {
                    d[i] += s[i] * scale;
                }
            }
        }
    }

    #[inline]
    fn value_at(&self, i: usize) -> f64 {
        match self.events[i].kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => self.events[i].value,
            EventKind::SetTarget => self.value_just_before(i),
        }
    }

    fn value_just_before(&self, i: usize) -> f64 {
        if i == 0 {
            return self.default_value;
        }
        let prev = self.events[i - 1];
        match prev.kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => prev.value,
            EventKind::SetTarget => {
                let v0 = self.value_just_before(i - 1);
                let dt = self.events[i].time - prev.time;
                if prev.time_constant > 0.0 {
                    prev.value + (v0 - prev.value) * (-dt / prev.time_constant).exp()
                } else {
                    prev.value
                }
            }
        }
    }

    #[inline]
    fn advance_cursor(&mut self, t: f64) -> usize {
        let last = self.events.len() - 1;
        if t >= self.events[last].time {
            self.cursor = last;
            return last;
        }
        let mut p = self.cursor;
        if p <= last && self.events[p].time <= t {
            while p < last && self.events[p + 1].time <= t {
                p += 1;
            }
            self.cursor = p;
            return p;
        }
        let mut lo = 0usize;
        let mut hi = last;
        p = 0;
        while lo <= hi {
            let mid = (lo + hi) >> 1;
            if self.events[mid].time <= t {
                p = mid;
                lo = mid + 1;
            } else {
                if mid == 0 {
                    break;
                }
                hi = mid - 1;
            }
        }
        self.cursor = p;
        p
    }

    #[inline]
    fn computed_value(&mut self, t: f64) -> f64 {
        if self.events.is_empty() || t < self.events[0].time {
            return self.default_value;
        }
        let p = self.advance_cursor(t);
        if p == self.events.len() - 1 {
            let e = self.events[p];
            return match e.kind {
                EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => e.value,
                EventKind::SetTarget => {
                    if e.time_constant <= 0.0 {
                        e.value
                    } else {
                        let v0 = self.value_just_before(p);
                        e.value + (v0 - e.value) * (-(t - e.time) / e.time_constant).exp()
                    }
                }
            };
        }
        let next = self.events[p + 1];
        if next.kind == EventKind::LinearRamp || next.kind == EventKind::ExponentialRamp {
            let t0 = self.events[p].time;
            let v0 = self.value_at(p);
            let t1 = next.time;
            let v1 = next.value;
            if t >= t1 {
                return v1;
            }
            let frac = if t1 > t0 { (t - t0) / (t1 - t0) } else { 1.0 };
            if next.kind == EventKind::LinearRamp {
                return v0 + (v1 - v0) * frac;
            }
            if v0 == 0.0 || (v0 < 0.0) != (v1 < 0.0) {
                return v0;
            }
            return v0 * (v1 / v0).powf(frac);
        }
        let e = self.events[p];
        match e.kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => e.value,
            EventKind::SetTarget => {
                if e.time_constant <= 0.0 {
                    e.value
                } else {
                    let v0 = self.value_just_before(p);
                    e.value + (v0 - e.value) * (-(t - e.time) / e.time_constant).exp()
                }
            }
        }
    }

    #[inline]
    pub fn k_rate_value(&mut self, t: f64) -> f64 {
        let base = if self.is_static_constant { self.static_value } else { self.computed_value(t) };
        if self.has_modulators && self.modulation_count > 0 {
            base + (self.modulation_buffer[0] as f64)
        } else {
            base
        }
    }

    #[inline]
    pub fn constant_value(&mut self, t0: f64, count: usize, sample_rate: f64) -> Option<f64> {
        if self.is_static_constant {
            return Some(self.static_value);
        }
        if self.has_modulators {
            return None;
        }
        if self.events.is_empty() {
            return Some(self.default_value);
        }
        let t_end = if count > 1 { t0 + ((count - 1) as f64) / sample_rate } else { t0 };
        if t_end < self.events[0].time {
            return Some(self.default_value);
        }
        if t0 < self.events[0].time {
            return None;
        }
        let p = self.advance_cursor(t0);
        if p == self.events.len() - 1 {
            let e = self.events[p];
            return match e.kind {
                EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => Some(e.value),
                EventKind::SetTarget => {
                    if e.time_constant <= 0.0 {
                        Some(e.value)
                    } else {
                        None
                    }
                }
            };
        }
        if t_end >= self.events[p + 1].time {
            return None;
        }
        let next = self.events[p + 1];
        if next.kind == EventKind::LinearRamp || next.kind == EventKind::ExponentialRamp {
            return None;
        }
        let e = self.events[p];
        match e.kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => Some(e.value),
            EventKind::SetTarget => {
                if e.time_constant <= 0.0 {
                    Some(e.value)
                } else {
                    None
                }
            }
        }
    }

    pub fn render(&mut self, t0: f64, count: usize, sample_rate: f64, dst: &mut [f32]) {
        if count == 0 {
            return;
        }
        let dst = &mut dst[..count];
        if self.is_static_constant {
            dst.fill(self.static_value as f32);
            return;
        }
        if self.events.is_empty() {
            dst.fill(self.default_value as f32);
        } else {
            let dt = 1.0 / sample_rate;
            let t_end = t0 + ((count - 1) as f64) * dt;
            if t_end < self.events[0].time {
                dst.fill(self.default_value as f32);
            } else if t0 >= self.events[0].time {
                let p = self.advance_cursor(t0);
                if p == self.events.len() - 1 {
                    self.render_hold_or_target(p, t0, dt, dst);
                } else if t_end < self.events[p + 1].time {
                    let next = self.events[p + 1];
                    if next.kind == EventKind::LinearRamp {
                        let t_start = self.events[p].time;
                        let v0 = self.value_at(p);
                        let t1 = next.time;
                        let v1 = next.value;
                        if t1 > t_start {
                            let slope = (v1 - v0) / (t1 - t_start);
                            let mut v = v0 + slope * (t0 - t_start);
                            let step = slope * dt;
                            for out in dst.iter_mut() {
                                *out = v as f32;
                                v += step;
                            }
                        } else {
                            dst.fill(v1 as f32);
                        }
                    } else if next.kind == EventKind::ExponentialRamp {
                        let t_start = self.events[p].time;
                        let v0 = self.value_at(p);
                        let t1 = next.time;
                        let v1 = next.value;
                        if v0 == 0.0 || (v0 < 0.0) != (v1 < 0.0) {
                            dst.fill(v0 as f32);
                        } else if t1 > t_start {
                            let ratio = v1 / v0;
                            let inv_dur = 1.0 / (t1 - t_start);
                            let mult = ratio.powf(dt * inv_dur);
                            let v_start = v0 * ratio.powf((t0 - t_start) * inv_dur);
                            let mut a0 = v_start;
                            let mut a1 = a0 * mult;
                            let mut a2 = a1 * mult;
                            let mut a3 = a2 * mult;
                            let m2 = mult * mult;
                            let m4 = m2 * m2;
                            let mut i = 0;
                            while i + 4 <= count {
                                dst[i] = a0 as f32;
                                dst[i + 1] = a1 as f32;
                                dst[i + 2] = a2 as f32;
                                dst[i + 3] = a3 as f32;
                                a0 *= m4;
                                a1 *= m4;
                                a2 *= m4;
                                a3 *= m4;
                                i += 4;
                            }
                            while i < count {
                                dst[i] = a0 as f32;
                                a0 *= mult;
                                i += 1;
                            }
                        } else {
                            dst.fill(v1 as f32);
                        }
                    } else {
                        self.render_hold_or_target(p, t0, dt, dst);
                    }
                } else {
                    for (i, out) in dst.iter_mut().enumerate() {
                        *out = self.computed_value(t0 + (i as f64) * dt) as f32;
                    }
                }
            } else {
                for (i, out) in dst.iter_mut().enumerate() {
                    *out = self.computed_value(t0 + (i as f64) * dt) as f32;
                }
            }
        }
        if self.has_modulators && self.modulation_count >= count {
            for (d, &m) in dst.iter_mut().zip(&self.modulation_buffer[..count]) {
                *d += m;
            }
        }
    }

    #[inline]
    fn render_hold_or_target(&self, p: usize, t0: f64, dt: f64, dst: &mut [f32]) {
        let e = self.events[p];
        match e.kind {
            EventKind::SetValue | EventKind::LinearRamp | EventKind::ExponentialRamp => {
                dst.fill(e.value as f32);
            }
            EventKind::SetTarget => {
                if e.time_constant <= 0.0 {
                    dst.fill(e.value as f32);
                } else {
                    let v0 = self.value_just_before(p);
                    let target = e.value;
                    let decay = (-dt / e.time_constant).exp();
                    let mut d0 = (v0 - target) * (-(t0 - e.time) / e.time_constant).exp();
                    let mut d1 = d0 * decay;
                    let mut d2 = d1 * decay;
                    let mut d3 = d2 * decay;
                    let dec2 = decay * decay;
                    let dec4 = dec2 * dec2;
                    let count = dst.len();
                    let mut i = 0;
                    while i + 4 <= count {
                        dst[i] = (target + d0) as f32;
                        dst[i + 1] = (target + d1) as f32;
                        dst[i + 2] = (target + d2) as f32;
                        dst[i + 3] = (target + d3) as f32;
                        d0 *= dec4;
                        d1 *= dec4;
                        d2 *= dec4;
                        d3 *= dec4;
                        i += 4;
                    }
                    while i < count {
                        dst[i] = (target + d0) as f32;
                        d0 *= decay;
                        i += 1;
                    }
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn segment_render_matches_computed_value() {
        let p = AudioParam::new(0.25);
        p.set_value_at_time(0.5, 0.01);
        p.linear_ramp_to_value_at_time(1.5, 0.03);
        p.exponential_ramp_to_value_at_time(0.1, 0.06);
        p.set_target_at_time(0.8, 0.065, 0.012);
        p.set_value_at_time(0.4, 0.09);

        let rate = 48_000.0;
        let quantum = 128;
        let mut buf = vec![0.0f32; quantum];
        let mut eval = p.make_evaluator(quantum);
        for start_frame in (0..5120).step_by(quantum) {
            let t0 = (start_frame as f64) / rate;
            eval.render(t0, quantum, rate, &mut buf);
            for (i, &val) in buf.iter().enumerate() {
                let expected = p.computed_value(t0 + (i as f64) / rate) as f32;
                assert!((val - expected).abs() < 1e-4, "frame {}: {val} vs {expected}", start_frame + i);
            }
        }
    }

    #[test]
    fn ramp_after_set_target_and_tie_break() {
        let p = AudioParam::new(0.0);
        p.set_value_at_time(2.0, 0.0);
        p.set_target_at_time(0.0, 1.0, 10.0);
        p.linear_ramp_to_value_at_time(6.0, 3.0);
        assert_eq!(p.computed_value(1.0), 2.0);
        assert!((p.computed_value(2.0) - 4.0).abs() < 1e-9);
        assert_eq!(p.computed_value(3.0), 6.0);

        let tie = AudioParam::new(0.0);
        tie.set_value_at_time(1.0, 1.0);
        tie.set_value_at_time(2.0, 1.0);
        assert_eq!(tie.computed_value(1.0), 2.0);
    }
}
