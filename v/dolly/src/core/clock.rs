use std::time::Instant;

use serde::{Deserialize, Serialize};

/// Time span of a single project scene in seconds.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct SceneBand {
    pub name: String,
    pub start: f64,
    pub duration: f64,
}

impl SceneBand {
    /// End timestamp of this scene in seconds.
    pub fn end(&self) -> f64 {
        self.start + self.duration
    }
}

/// Named cue timestamp in project seconds (`timeline.until` event).
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct TimeEventCue {
    pub name: String,
    pub t: f64,
}

/// Inclusive frame range used for work-area loop playback.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub struct LoopRange {
    pub start: i64,
    pub end: i64,
}

/// Monotonic playback transport clock with loop-range wrapping, gentle audio drift sync,
/// and magnetic timeline snapping.
#[derive(Debug, Clone)]
pub struct PlaybackClock {
    pub fps: u32,
    pub total_frames: i64,
    pub frame: i64,
    pub playing: bool,
    pub loop_enabled: bool,
    pub loop_range: Option<LoopRange>,
    anchor_time: Instant,
    anchor_media_secs: f64,
    highest_frame: i64,
}

impl PlaybackClock {
    const MAX_AUDIO_DRIFT_JUMP_SECS: f64 = 0.5;
    const AUDIO_DRIFT_CLAMP_SECS: f64 = 0.04;

    pub fn new(fps: u32, total_frames: i64) -> Self {
        let fps = fps.max(1);
        let total_frames = total_frames.max(1);
        Self {
            fps,
            total_frames,
            frame: 0,
            playing: false,
            loop_enabled: false,
            loop_range: None,
            anchor_time: Instant::now(),
            anchor_media_secs: 0.0,
            highest_frame: 0,
        }
    }

    pub fn duration(&self) -> f64 {
        self.total_frames as f64 / self.fps as f64
    }

    pub fn frame_time(&self, frame: i64) -> f64 {
        frame.clamp(0, self.total_frames - 1) as f64 / self.fps as f64
    }

    /// Continuous project time in seconds reached at wall time `now`.
    pub fn media_time(&self, now: Instant) -> f64 {
        if !self.playing {
            return self.anchor_media_secs;
        }
        let elapsed = now.saturating_duration_since(self.anchor_time).as_secs_f64();
        self.anchor_media_secs + elapsed
    }

    /// Starts playback anchored at `Instant::now()`.
    pub fn play(&mut self) {
        self.play_at(Instant::now());
    }

    /// Starts playback anchored at `now`, wrapping from the start of the active span
    /// when currently positioned at or past the end.
    pub fn play_at(&mut self, now: Instant) {
        let start_frame = if self.loop_enabled
            && let Some(range) = self.loop_range
        {
            if self.frame < range.start || self.frame >= range.end {
                range.start
            } else {
                self.frame
            }
        } else if self.frame >= self.total_frames - 1 {
            0
        } else {
            self.frame
        };

        self.frame = start_frame;
        self.highest_frame = start_frame;
        self.anchor_time = now;
        self.anchor_media_secs = start_frame as f64 / self.fps as f64;
        self.playing = true;
    }

    pub fn pause(&mut self) {
        if self.playing {
            self.anchor_media_secs = self.frame as f64 / self.fps as f64;
            self.playing = false;
        }
    }

    /// Seeks to `frame` (clamped to valid range) anchored at `Instant::now()`.
    pub fn seek(&mut self, frame: i64) {
        self.seek_at(frame, Instant::now());
    }

    /// Seeks to `frame` (clamped to valid range) anchored at `now`.
    pub fn seek_at(&mut self, frame: i64, now: Instant) {
        let clamped = frame.clamp(0, self.total_frames - 1);
        self.frame = clamped;
        self.highest_frame = clamped;
        self.anchor_time = now;
        self.anchor_media_secs = clamped as f64 / self.fps as f64;
    }

    /// Configures looping and optional clamped work-area loop range.
    pub fn set_loop(&mut self, enabled: bool, range: Option<LoopRange>) {
        self.loop_enabled = enabled;
        self.loop_range = range.map(|r| {
            let max_frame = self.total_frames - 1;
            let a = r.start.clamp(0, max_frame);
            let b = r.end.clamp(0, max_frame);
            LoopRange {
                start: a.min(b),
                end: a.max(b),
            }
        });
    }

    /// Advances the clock to `now`. Returns `Some(frame)` when the active frame changed
    /// (including loop wraps), or `None` when paused, still on the same frame, or stopped.
    pub fn step(&mut self, now: Instant) -> Option<i64> {
        if !self.playing {
            return None;
        }

        // 1 ns tolerance absorbs binary64 rounding for non-dyadic frame rates (24/30/60 fps).
        let elapsed = now.saturating_duration_since(self.anchor_time).as_secs_f64() + 1e-9;
        let raw = ((self.anchor_media_secs + elapsed) * self.fps as f64).floor() as i64;

        if self.loop_enabled
            && let Some(range) = self.loop_range
        {
            if raw >= range.start && raw <= range.end && self.highest_frame <= range.end {
                let next = self.highest_frame.max(raw);
                self.highest_frame = next;
                if next != self.frame {
                    self.frame = next;
                    return Some(next);
                }
                return None;
            }
            self.anchor_time = now;
            self.anchor_media_secs = range.start as f64 / self.fps as f64;
            self.highest_frame = range.start;
            if self.frame != range.start {
                self.frame = range.start;
                return Some(range.start);
            }
            return None;
        }

        if raw < self.total_frames {
            let next = self.highest_frame.max(raw);
            self.highest_frame = next;
            if next != self.frame {
                self.frame = next;
                return Some(next);
            }
            return None;
        }

        if self.loop_enabled {
            self.anchor_time = now;
            self.anchor_media_secs = 0.0;
            self.highest_frame = 0;
            if self.frame != 0 {
                self.frame = 0;
                return Some(0);
            }
            return None;
        }

        self.playing = false;
        let last = self.total_frames - 1;
        self.highest_frame = last;
        self.anchor_media_secs = last as f64 / self.fps as f64;
        if self.frame != last {
            self.frame = last;
            Some(last)
        } else {
            None
        }
    }

    /// Gently nudges the clock anchor toward live audio playback position (`±0.04s` clamp),
    /// ignoring sub-deadband jitter or implausible jumps (> 0.5s).
    pub fn sync_audio_drift(&mut self, audio_seconds: f64, now: Instant) {
        if !self.playing || !audio_seconds.is_finite() || audio_seconds < 0.0 || audio_seconds >= self.duration() {
            return;
        }

        let frame_len = 1.0 / self.fps as f64;
        if self.loop_enabled
            && let Some(range) = self.loop_range
        {
            let range_start = range.start as f64 * frame_len;
            let range_end = (range.end + 1) as f64 * frame_len;
            if audio_seconds < range_start - frame_len || audio_seconds > range_end {
                return;
            }
        }

        let drift = audio_seconds - self.media_time(now);
        let deadband = (frame_len * 0.5).max(0.015);
        if drift.abs() > Self::MAX_AUDIO_DRIFT_JUMP_SECS || drift.abs() <= deadband {
            return;
        }

        let correction = drift.clamp(-Self::AUDIO_DRIFT_CLAMP_SECS, Self::AUDIO_DRIFT_CLAMP_SECS);
        self.anchor_media_secs += correction;
    }

    /// Magnetically snaps `raw` to the nearest scene start/end or time event within
    /// `threshold_frames`, otherwise returns `raw` clamped to `[0, total_frames - 1]`.
    pub fn snap_frame(&self, raw: i64, scenes: &[SceneBand], events: &[TimeEventCue], threshold_frames: i64) -> i64 {
        let max_frame = self.total_frames - 1;
        let clamped_raw = raw.clamp(0, max_frame);
        if threshold_frames <= 0 {
            return clamped_raw;
        }

        let fps = self.fps as f64;
        let to_frame = |secs: f64| -> Option<i64> {
            if secs.is_finite() {
                Some(((secs * fps).round() as i64).clamp(0, max_frame))
            } else {
                None
            }
        };

        let mut best: Option<(i64, i64)> = None;
        let mut consider = |candidate: i64| {
            let dist = (candidate - clamped_raw).abs();
            if dist <= threshold_frames {
                match best {
                    Some((best_dist, _)) if dist >= best_dist => {}
                    _ => best = Some((dist, candidate)),
                }
            }
        };

        for scene in scenes {
            if let Some(f) = to_frame(scene.start) {
                consider(f);
            }
            if let Some(f) = to_frame(scene.end()) {
                consider(f);
            }
        }
        for event in events {
            if let Some(f) = to_frame(event.t) {
                consider(f);
            }
        }

        best.map(|(_, frame)| frame).unwrap_or(clamped_raw)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Duration;

    #[test]
    fn steps_and_stops_at_end_when_loop_disabled() {
        let mut clock = PlaybackClock::new(60, 120);
        let t0 = Instant::now();
        clock.play_at(t0);

        assert_eq!(clock.step(t0 + Duration::from_millis(5)), None);
        assert_eq!(clock.step(t0 + Duration::from_millis(500)), Some(30));
        assert_eq!(clock.frame, 30);
        assert!(clock.playing);

        // Reaching past total_frames stops on last frame (119).
        assert_eq!(clock.step(t0 + Duration::from_secs(3)), Some(119));
        assert_eq!(clock.frame, 119);
        assert!(!clock.playing);
        assert_eq!(clock.step(t0 + Duration::from_secs(4)), None);
    }

    #[test]
    fn wraps_whole_timeline_and_loop_range_when_enabled() {
        let mut clock = PlaybackClock::new(60, 100);
        clock.set_loop(true, None);
        let t0 = Instant::now();
        clock.play_at(t0);

        assert_eq!(clock.step(t0 + Duration::from_millis(1000)), Some(60));
        assert_eq!(clock.step(t0 + Duration::from_millis(2000)), Some(0));
        assert!(clock.playing);

        // Work-area loop range [20, 40].
        clock.set_loop(true, Some(LoopRange { start: 20, end: 40 }));
        let t1 = t0 + Duration::from_secs(3);
        clock.seek_at(25, t1);
        assert_eq!(clock.step(t1 + Duration::from_millis(200)), Some(37));
        assert_eq!(clock.step(t1 + Duration::from_millis(400)), Some(20));
        assert_eq!(clock.frame, 20);
    }

    #[test]
    fn syncs_audio_drift_with_gentle_clamp_and_deadband() {
        let mut clock = PlaybackClock::new(60, 600);
        let t0 = Instant::now();
        clock.play_at(t0);

        let t1 = t0 + Duration::from_secs(2);
        // Drift 10ms is within 15ms deadband -> untouched.
        clock.sync_audio_drift(2.010, t1);
        assert!((clock.media_time(t1) - 2.0).abs() < 1e-6);

        // Drift +200ms is clamped to +0.04s per sync tick.
        clock.sync_audio_drift(2.200, t1);
        assert!((clock.media_time(t1) - 2.04).abs() < 1e-6);

        // Drift -150ms from 2.04s -> clamped to -0.04s.
        clock.sync_audio_drift(1.890, t1);
        assert!((clock.media_time(t1) - 2.00).abs() < 1e-6);

        // Implausible jump (> 0.5s) is ignored.
        clock.sync_audio_drift(4.0, t1);
        assert!((clock.media_time(t1) - 2.00).abs() < 1e-6);
    }

    #[test]
    fn snaps_magnetically_to_scenes_and_time_events() {
        let clock = PlaybackClock::new(60, 600);
        let scenes = vec![
            SceneBand {
                name: "intro".into(),
                start: 0.0,
                duration: 2.0,
            },
            SceneBand {
                name: "main".into(),
                start: 2.0,
                duration: 5.0,
            },
        ];
        let events = vec![TimeEventCue {
            name: "main.beat".into(),
            t: 3.5,
        }];

        // Scene boundary at 2.0s = frame 120.
        assert_eq!(clock.snap_frame(117, &scenes, &events, 4), 120);
        // Event cue at 3.5s = frame 210.
        assert_eq!(clock.snap_frame(213, &scenes, &events, 4), 210);
        // Outside threshold -> stays at raw frame.
        assert_eq!(clock.snap_frame(150, &scenes, &events, 4), 150);
    }
}
