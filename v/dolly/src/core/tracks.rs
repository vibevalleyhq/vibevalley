//! Timeline keyframe time-order, settle-time, segment lookup, easing, and spring solver.

use crate::core::easing::ease_raw;

/// Closed-form 2nd-order unit step response from rest at `seconds` (overshoot retained; 0 for `seconds <= 0`).
/// Uses non-FMA arithmetic (`a * b + c`) to stay bit-exact with Swift/JS reference curves.
pub fn spring_response(seconds: f64, mass: f64, stiffness: f64, damping: f64) -> f64 {
    if !(seconds > 0.0 && mass > 0.0 && stiffness > 0.0 && damping >= 0.0) {
        return 0.0;
    }
    let decay = damping / (2.0 * mass);
    let omega2 = stiffness / mass;
    let discriminant = omega2 - decay * decay;
    if discriminant > 0.0 {
        let wd = discriminant.sqrt();
        return 1.0 - (-decay * seconds).exp() * ((wd * seconds).cos() + (decay / wd) * (wd * seconds).sin());
    }
    if discriminant == 0.0 {
        return 1.0 - (1.0 + decay * seconds) * (-decay * seconds).exp();
    }
    let root = (-discriminant).sqrt();
    let slow = -omega2 / (decay + root);
    let fast = -decay - root;
    1.0 - (fast * (slow * seconds).exp() - slow * (fast * seconds).exp()) / (fast - slow)
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub enum TrackKeyKind {
    Set,
    Unset,
    Tween { duration: f64, easing_raw: i32 },
    Spring { duration: f64, mass: f64, stiffness: f64, damping: f64 },
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct TrackKeyMeta {
    pub time: f64,
    pub kind: TrackKeyKind,
}

impl TrackKeyMeta {
    #[inline]
    pub fn settle_time(&self) -> f64 {
        match self.kind {
            TrackKeyKind::Set | TrackKeyKind::Unset => self.time,
            TrackKeyKind::Tween { duration, .. } | TrackKeyKind::Spring { duration, .. } => {
                if duration > 0.0 {
                    self.time + duration
                } else {
                    self.time
                }
            }
        }
    }

    #[inline]
    pub fn is_continuous(&self) -> bool {
        matches!(self.kind, TrackKeyKind::Tween { .. } | TrackKeyKind::Spring { .. })
    }
}

/// Evaluation mode for a keyframe segment at a given time.
#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum EvalMode {
    /// Instant key (`set` / `unset`): use the state's `current` value directly.
    Current = 0,
    /// Continuous key past end (`t >= start + duration`, `duration <= 0`, or eased `u >= 1`): use `to` directly.
    ExactTo = 1,
    /// Active continuous key: blend `(from, to)` by `weight`.
    Blend = 2,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct TrackInsertOutcome {
    pub insert_index: usize,
    pub is_append: bool,
    pub truncated_states: bool,
    pub new_compiled_count: usize,
    pub became_uncompiled: bool,
    pub first_time: f64,
    pub settle_time: f64,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct TrackEvalOutcome {
    pub mode: EvalMode,
    pub weight: f64,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct TrackQueryOutcome {
    pub skip: bool,
    /// `-1` means before first key (use track `base`); `>= 0` is key/state index.
    pub key_index: isize,
    pub mode: EvalMode,
    pub weight: f64,
}

/// Per-track timing metadata and keyframe order solver; generic `Value` storage remains in Swift.
#[derive(Clone, Debug, Default)]
pub struct TrackTimeline {
    keys: Vec<TrackKeyMeta>,
    compiled_count: usize,
    first_time: f64,
    settle_time: f64,
}

impl TrackTimeline {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn len(&self) -> usize {
        self.keys.len()
    }

    pub fn is_empty(&self) -> bool {
        self.keys.is_empty()
    }

    pub fn compiled_count(&self) -> usize {
        self.compiled_count
    }

    pub fn first_time(&self) -> f64 {
        self.first_time
    }

    pub fn settle_time(&self) -> f64 {
        self.settle_time
    }

    pub fn key(&self, index: usize) -> Option<TrackKeyMeta> {
        self.keys.get(index).copied()
    }

    pub fn mark_compiled(&mut self, count: usize) {
        self.compiled_count = count.min(self.keys.len());
    }

    /// Inserts a keyframe in stable time order (preserving insertion order for equal timestamps)
    /// and updates `first_time`, `settle_time`, and `compiled_count`.
    pub fn record(&mut self, meta: TrackKeyMeta) -> TrackInsertOutcome {
        let was_compiled = self.compiled_count == self.keys.len();
        let count = self.keys.len();
        let settle = meta.settle_time();
        let (insert_index, is_append, truncated_states) = if count == 0 || self.keys[count - 1].time <= meta.time {
            if count == 0 {
                self.first_time = meta.time;
            }
            self.keys.push(meta);
            self.settle_time = settle;
            (count, true, false)
        } else {
            let mut lo = 0usize;
            let mut hi = count;
            while lo < hi {
                let mid = (lo + hi) >> 1;
                if self.keys[mid].time <= meta.time {
                    lo = mid + 1;
                } else {
                    hi = mid;
                }
            }
            self.keys.insert(lo, meta);
            if lo == 0 {
                self.first_time = meta.time;
            }
            let mut truncated = false;
            if self.compiled_count > lo {
                self.compiled_count = lo;
                truncated = true;
            }
            if let Some(last) = self.keys.last() {
                self.settle_time = last.settle_time();
            }
            (lo, false, truncated)
        };

        TrackInsertOutcome {
            insert_index,
            is_append,
            truncated_states,
            new_compiled_count: self.compiled_count,
            became_uncompiled: was_compiled,
            first_time: self.first_time,
            settle_time: self.settle_time,
        }
    }

    /// Index of the last keyframe at or before `t`, or `-1`.
    pub fn last_key(&self, t: f64) -> isize {
        let mut lo = 0usize;
        let mut hi = self.keys.len();
        while lo < hi {
            let mid = (lo + hi) >> 1;
            if self.keys[mid].time <= t {
                lo = mid + 1;
            } else {
                hi = mid;
            }
        }
        (lo as isize) - 1
    }

    /// Evaluates key `index` at time `t` (assumed `t >= keys[index].time`).
    pub fn eval_key(&self, index: usize, t: f64) -> TrackEvalOutcome {
        let Some(meta) = self.keys.get(index) else {
            return TrackEvalOutcome {
                mode: EvalMode::Current,
                weight: 0.0,
            };
        };
        let start = meta.time;
        match meta.kind {
            TrackKeyKind::Set | TrackKeyKind::Unset => TrackEvalOutcome {
                mode: EvalMode::Current,
                weight: 0.0,
            },
            TrackKeyKind::Tween { duration, easing_raw } => {
                if t >= start + duration || duration <= 0.0 {
                    return TrackEvalOutcome {
                        mode: EvalMode::ExactTo,
                        weight: 1.0,
                    };
                }
                let u = ((t - start) / duration).max(0.0).min(1.0);
                if u >= 1.0 {
                    TrackEvalOutcome {
                        mode: EvalMode::ExactTo,
                        weight: 1.0,
                    }
                } else {
                    TrackEvalOutcome {
                        mode: EvalMode::Blend,
                        weight: ease_raw(easing_raw, u),
                    }
                }
            }
            TrackKeyKind::Spring {
                duration,
                mass,
                stiffness,
                damping,
            } => {
                if t >= start + duration || duration <= 0.0 {
                    return TrackEvalOutcome {
                        mode: EvalMode::ExactTo,
                        weight: 1.0,
                    };
                }
                TrackEvalOutcome {
                    mode: EvalMode::Blend,
                    weight: spring_response((t - start).max(0.0), mass, stiffness, damping),
                }
            }
        }
    }

    /// Evaluates the track at `t`.
    pub fn eval_at(&self, t: f64) -> TrackQueryOutcome {
        if self.keys.is_empty() || t < self.first_time {
            return TrackQueryOutcome {
                skip: false,
                key_index: -1,
                mode: EvalMode::Current,
                weight: 0.0,
            };
        }
        let idx = self.last_key(t);
        if idx < 0 {
            return TrackQueryOutcome {
                skip: false,
                key_index: -1,
                mode: EvalMode::Current,
                weight: 0.0,
            };
        }
        let ev = self.eval_key(idx as usize, t);
        TrackQueryOutcome {
            skip: false,
            key_index: idx,
            mode: ev.mode,
            weight: ev.weight,
        }
    }

    /// Evaluates the track at `t` relative to `since`, returning `skip = true` when unchanged.
    pub fn eval_since(&self, t: f64, since: f64, dirty: bool) -> TrackQueryOutcome {
        if !dirty && !self.keys.is_empty() {
            if t < self.first_time && since < self.first_time {
                return TrackQueryOutcome {
                    skip: true,
                    key_index: -1,
                    mode: EvalMode::Current,
                    weight: 0.0,
                };
            }
            if t >= self.settle_time && since >= self.settle_time {
                return TrackQueryOutcome {
                    skip: true,
                    key_index: -1,
                    mode: EvalMode::Current,
                    weight: 0.0,
                };
            }
        }
        let i = self.last_key(t);
        if !dirty && self.last_key(since) == i {
            if i < 0 {
                return TrackQueryOutcome {
                    skip: true,
                    key_index: -1,
                    mode: EvalMode::Current,
                    weight: 0.0,
                };
            }
            let meta = self.keys[i as usize];
            match meta.kind {
                TrackKeyKind::Set | TrackKeyKind::Unset => {
                    return TrackQueryOutcome {
                        skip: true,
                        key_index: i,
                        mode: EvalMode::Current,
                        weight: 0.0,
                    };
                }
                TrackKeyKind::Tween { duration, .. } | TrackKeyKind::Spring { duration, .. } => {
                    if t >= meta.time + duration && since >= meta.time + duration {
                        return TrackQueryOutcome {
                            skip: true,
                            key_index: i,
                            mode: EvalMode::ExactTo,
                            weight: 1.0,
                        };
                    }
                }
            }
        }
        if i < 0 {
            return TrackQueryOutcome {
                skip: false,
                key_index: -1,
                mode: EvalMode::Current,
                weight: 0.0,
            };
        }
        let ev = self.eval_key(i as usize, t);
        TrackQueryOutcome {
            skip: false,
            key_index: i,
            mode: ev.mode,
            weight: ev.weight,
        }
    }

    /// Returns compilation step info for key `index`: `(time, prev_mode, prev_weight, cur_kind)`.
    pub fn compile_step(&self, index: usize) -> Option<(f64, EvalMode, f64, u8)> {
        let meta = self.keys.get(index)?;
        let time = meta.time;
        let (prev_mode, prev_weight) = if index > 0 {
            let ev = self.eval_key(index - 1, time);
            (ev.mode, ev.weight)
        } else {
            (EvalMode::Current, 0.0)
        };
        let cur_kind = match meta.kind {
            TrackKeyKind::Set => 0,
            TrackKeyKind::Unset => 1,
            TrackKeyKind::Tween { .. } => 2,
            TrackKeyKind::Spring { .. } => 3,
        };
        Some((time, prev_mode, prev_weight, cur_kind))
    }
}

pub mod ffi {
    use super::*;

    pub struct DollyTrackTimeline {
        inner: TrackTimeline,
    }

    #[repr(C)]
    #[derive(Clone, Copy)]
    pub struct DollyTrackInsertResult {
        pub insert_index: usize,
        pub is_append: bool,
        pub truncated_states: bool,
        pub new_compiled_count: usize,
        pub became_uncompiled: bool,
        pub first_time: f64,
        pub settle_time: f64,
    }

    #[repr(C)]
    #[derive(Clone, Copy)]
    pub struct DollyTrackEval {
        pub mode: u8,
        pub weight: f64,
    }

    #[repr(C)]
    #[derive(Clone, Copy)]
    pub struct DollyTrackQuery {
        pub skip: bool,
        pub key_index: isize,
        pub mode: u8,
        pub weight: f64,
    }

    #[repr(C)]
    #[derive(Clone, Copy)]
    pub struct DollyTrackKeyInfo {
        pub found: bool,
        pub time: f64,
        pub kind: u8,
        pub duration: f64,
        pub easing_raw: i32,
        pub mass: f64,
        pub stiffness: f64,
        pub damping: f64,
    }

    #[repr(C)]
    #[derive(Clone, Copy)]
    pub struct DollyTrackCompileStep {
        pub found: bool,
        pub time: f64,
        pub prev_mode: u8,
        pub prev_weight: f64,
        pub cur_kind: u8,
    }

    #[unsafe(no_mangle)]
    pub extern "C" fn dolly_tracks_ease(easing_raw: i32, x: f64) -> f64 {
        ease_raw(easing_raw, x)
    }

    #[unsafe(no_mangle)]
    pub extern "C" fn dolly_tracks_spring_response(seconds: f64, mass: f64, stiffness: f64, damping: f64) -> f64 {
        spring_response(seconds, mass, stiffness, damping)
    }

    #[unsafe(no_mangle)]
    pub extern "C" fn dolly_track_timeline_new() -> *mut DollyTrackTimeline {
        Box::into_raw(Box::new(DollyTrackTimeline { inner: TrackTimeline::new() }))
    }

    /// # Safety
    /// `timeline` must be null or a valid pointer returned by `dolly_track_timeline_new`/`_clone`.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_clone(timeline: *const DollyTrackTimeline) -> *mut DollyTrackTimeline {
        if timeline.is_null() {
            return dolly_track_timeline_new();
        }
        let cloned = unsafe { &*timeline }.inner.clone();
        Box::into_raw(Box::new(DollyTrackTimeline { inner: cloned }))
    }

    /// # Safety
    /// `timeline` must be null or a pointer returned by `dolly_track_timeline_new`/`_clone`, freed at most once.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_free(timeline: *mut DollyTrackTimeline) {
        if !timeline.is_null() {
            unsafe {
                drop(Box::from_raw(timeline));
            }
        }
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_record(
        timeline: *mut DollyTrackTimeline,
        time: f64,
        kind: u8,
        duration: f64,
        easing_raw: i32,
        mass: f64,
        stiffness: f64,
        damping: f64,
    ) -> DollyTrackInsertResult {
        let key_kind = match kind {
            0 => TrackKeyKind::Set,
            1 => TrackKeyKind::Unset,
            2 => TrackKeyKind::Tween { duration, easing_raw },
            3 => TrackKeyKind::Spring {
                duration,
                mass,
                stiffness,
                damping,
            },
            _ => TrackKeyKind::Set,
        };
        let out = unsafe { &mut *timeline }.inner.record(TrackKeyMeta { time, kind: key_kind });
        DollyTrackInsertResult {
            insert_index: out.insert_index,
            is_append: out.is_append,
            truncated_states: out.truncated_states,
            new_compiled_count: out.new_compiled_count,
            became_uncompiled: out.became_uncompiled,
            first_time: out.first_time,
            settle_time: out.settle_time,
        }
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_mark_compiled(timeline: *mut DollyTrackTimeline, count: usize) {
        if !timeline.is_null() {
            unsafe { &mut *timeline }.inner.mark_compiled(count);
        }
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_last_key(timeline: *const DollyTrackTimeline, t: f64) -> isize {
        if timeline.is_null() {
            return -1;
        }
        unsafe { &*timeline }.inner.last_key(t)
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_eval_key(timeline: *const DollyTrackTimeline, index: usize, t: f64) -> DollyTrackEval {
        if timeline.is_null() {
            return DollyTrackEval {
                mode: EvalMode::Current as u8,
                weight: 0.0,
            };
        }
        let out = unsafe { &*timeline }.inner.eval_key(index, t);
        DollyTrackEval {
            mode: out.mode as u8,
            weight: out.weight,
        }
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_eval_at(timeline: *const DollyTrackTimeline, t: f64) -> DollyTrackQuery {
        if timeline.is_null() {
            return DollyTrackQuery {
                skip: false,
                key_index: -1,
                mode: EvalMode::Current as u8,
                weight: 0.0,
            };
        }
        let out = unsafe { &*timeline }.inner.eval_at(t);
        DollyTrackQuery {
            skip: out.skip,
            key_index: out.key_index,
            mode: out.mode as u8,
            weight: out.weight,
        }
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_eval_since(timeline: *const DollyTrackTimeline, t: f64, since: f64, dirty: bool) -> DollyTrackQuery {
        if timeline.is_null() {
            return DollyTrackQuery {
                skip: true,
                key_index: -1,
                mode: EvalMode::Current as u8,
                weight: 0.0,
            };
        }
        let out = unsafe { &*timeline }.inner.eval_since(t, since, dirty);
        DollyTrackQuery {
            skip: out.skip,
            key_index: out.key_index,
            mode: out.mode as u8,
            weight: out.weight,
        }
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_key_info(timeline: *const DollyTrackTimeline, index: usize) -> DollyTrackKeyInfo {
        let empty = DollyTrackKeyInfo {
            found: false,
            time: 0.0,
            kind: 0,
            duration: 0.0,
            easing_raw: 0,
            mass: 0.0,
            stiffness: 0.0,
            damping: 0.0,
        };
        if timeline.is_null() {
            return empty;
        }
        let Some(meta) = unsafe { &*timeline }.inner.key(index) else {
            return empty;
        };
        match meta.kind {
            TrackKeyKind::Set => DollyTrackKeyInfo {
                found: true,
                time: meta.time,
                kind: 0,
                ..empty
            },
            TrackKeyKind::Unset => DollyTrackKeyInfo {
                found: true,
                time: meta.time,
                kind: 1,
                ..empty
            },
            TrackKeyKind::Tween { duration, easing_raw } => DollyTrackKeyInfo {
                found: true,
                time: meta.time,
                kind: 2,
                duration,
                easing_raw,
                ..empty
            },
            TrackKeyKind::Spring {
                duration,
                mass,
                stiffness,
                damping,
            } => DollyTrackKeyInfo {
                found: true,
                time: meta.time,
                kind: 3,
                duration,
                mass,
                stiffness,
                damping,
                ..empty
            },
        }
    }

    /// # Safety
    /// `timeline` must be non-null and valid.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_track_timeline_compile_step(timeline: *const DollyTrackTimeline, index: usize) -> DollyTrackCompileStep {
        if timeline.is_null() {
            return DollyTrackCompileStep {
                found: false,
                time: 0.0,
                prev_mode: 0,
                prev_weight: 0.0,
                cur_kind: 0,
            };
        }
        match unsafe { &*timeline }.inner.compile_step(index) {
            Some((time, prev_mode, prev_weight, cur_kind)) => DollyTrackCompileStep {
                found: true,
                time,
                prev_mode: prev_mode as u8,
                prev_weight,
                cur_kind,
            },
            None => DollyTrackCompileStep {
                found: false,
                time: 0.0,
                prev_mode: 0,
                prev_weight: 0.0,
                cur_kind: 0,
            },
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::core::easing::{Easing, ease};

    #[test]
    fn easings_start_at_zero_and_end_at_one() {
        for raw in 0..=29 {
            let e = Easing::from_i32(raw).unwrap();
            assert!(ease(e, 0.0).abs() < 1e-9, "{e:?} at 0");
            assert!((ease(e, 1.0) - 1.0).abs() < 1e-9, "{e:?} at 1");
        }
        assert_eq!(ease_raw(999, 0.42), 0.42);
    }

    #[test]
    fn spring_response_handles_underdamped_critical_overdamped_and_guards() {
        assert_eq!(spring_response(0.0, 1.0, 180.0, 14.0), 0.0);
        assert_eq!(spring_response(-0.2, 1.0, 180.0, 14.0), 0.0);
        assert_eq!(spring_response(0.2, 0.0, 180.0, 14.0), 0.0);
        assert_eq!(spring_response(0.2, 1.0, 0.0, 14.0), 0.0);
        assert_eq!(spring_response(0.2, 1.0, 180.0, -1.0), 0.0);

        let peak = spring_response(0.25, 1.0, 180.0, 12.0);
        assert!(peak > 1.0);

        let crit = spring_response(0.1, 1.0, 100.0, 20.0);
        assert!((crit - (1.0 - 2.0 * (-1.0_f64).exp())).abs() < 1e-12);

        let over = spring_response(0.2, 1.0, 100.0, 30.0);
        assert!(over > 0.0 && over < 1.0);
    }

    #[test]
    fn timeline_orders_keys_preserves_ties_and_computes_settle_and_since_skips() {
        let mut tl = TrackTimeline::new();
        let r0 = tl.record(TrackKeyMeta {
            time: 0.0,
            kind: TrackKeyKind::Tween {
                duration: 2.0,
                easing_raw: Easing::Linear as i32,
            },
        });
        assert!(r0.is_append && r0.insert_index == 0);
        assert_eq!(r0.first_time, 0.0);
        assert_eq!(r0.settle_time, 2.0);

        let r1 = tl.record(TrackKeyMeta {
            time: 1.0,
            kind: TrackKeyKind::Tween {
                duration: 1.0,
                easing_raw: Easing::Linear as i32,
            },
        });
        assert!(r1.is_append && r1.insert_index == 1);
        assert_eq!(r1.settle_time, 2.0);
        tl.mark_compiled(2);

        // Out-of-order splice at t = 0.5 truncates compiled states from index 1 onward.
        let r2 = tl.record(TrackKeyMeta {
            time: 0.5,
            kind: TrackKeyKind::Set,
        });
        assert!(!r2.is_append && r2.insert_index == 1 && r2.truncated_states);
        assert_eq!(r2.new_compiled_count, 1);

        // Same timestamp keeps insertion order (goes after existing t=0.5).
        let r3 = tl.record(TrackKeyMeta {
            time: 0.5,
            kind: TrackKeyKind::Unset,
        });
        assert_eq!(r3.insert_index, 2);
        tl.mark_compiled(4);

        assert_eq!(tl.last_key(-0.1), -1);
        assert_eq!(tl.last_key(0.0), 0);
        assert_eq!(tl.last_key(0.5), 2);
        assert_eq!(tl.last_key(1.5), 3);

        // Before first key on both -> skip.
        assert!(tl.eval_since(-0.5, -1.0, false).skip);
        // Past settle on both -> skip.
        assert!(tl.eval_since(2.5, 2.0, false).skip);
        // Dirty bypasses skip.
        assert!(!tl.eval_since(2.5, 2.0, true).skip);

        // Exact end rounding guard: 4.4 + 0.1 = 4.5 where (4.5 - 4.4)/0.1 < 1.0.
        let mut end_tl = TrackTimeline::new();
        end_tl.record(TrackKeyMeta {
            time: 4.4,
            kind: TrackKeyKind::Tween {
                duration: 0.1,
                easing_raw: Easing::Linear as i32,
            },
        });
        let q = end_tl.eval_at(4.4 + 0.1);
        assert_eq!(q.mode, EvalMode::ExactTo);
        assert!(end_tl.eval_since(4.6, 4.5, false).skip);
    }
}
