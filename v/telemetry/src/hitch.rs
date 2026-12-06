//! L0 always-on black-box hitch recorder.
//!
//! Fast operations pay a single float comparison; only operations exceeding
//! their budget allocate and append a structured [`HitchRecord`] into a bounded
//! in-memory ring buffer for live inspection and diagnostic exports.

use std::collections::VecDeque;
use std::sync::OnceLock;

use parking_lot::Mutex;
use serde::Serialize;
use serde_json::Value;

use crate::baseline::round2;

pub const DEFAULT_HITCH_CAPACITY: usize = 64;

/// One captured slow frame, stall, or budget overrun.
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct HitchRecord {
    pub seq: u64,
    pub at_ms: i64,
    pub category: String,
    pub name: String,
    pub duration_ms: f64,
    pub threshold_ms: f64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub context: Option<Value>,
}

struct HitchInner {
    capacity: usize,
    seq: u64,
    records: VecDeque<HitchRecord>,
}

/// Thread-safe bounded ring buffer of captured hitches.
pub struct HitchRecorder {
    inner: Mutex<HitchInner>,
}

impl HitchRecorder {
    pub fn new(capacity: usize) -> Self {
        let cap = capacity.max(1);
        Self {
            inner: Mutex::new(HitchInner {
                capacity: cap,
                seq: 0,
                records: VecDeque::with_capacity(cap),
            }),
        }
    }

    /// Records a hitch if and only if `duration_ms >= threshold_ms`.
    pub fn record_if_slow(&self, category: &str, name: &str, duration_ms: f64, threshold_ms: f64, context: impl FnOnce() -> Option<Value>) -> bool {
        if duration_ms < threshold_ms {
            return false;
        }
        let ctx = context();
        let mut guard = self.inner.lock();
        guard.seq = guard.seq.saturating_add(1);
        let record = HitchRecord {
            seq: guard.seq,
            at_ms: v_core::time::now_ms(),
            category: category.to_string(),
            name: name.to_string(),
            duration_ms: round2(duration_ms),
            threshold_ms: round2(threshold_ms),
            context: ctx,
        };
        if guard.records.len() >= guard.capacity {
            guard.records.pop_front();
        }
        guard.records.push_back(record);
        true
    }

    pub fn snapshot(&self) -> Vec<HitchRecord> {
        self.inner.lock().records.iter().cloned().collect()
    }

    pub fn since(&self, after_seq: u64) -> Vec<HitchRecord> {
        self.inner.lock().records.iter().filter(|r| r.seq > after_seq).cloned().collect()
    }

    pub fn latest_seq(&self) -> u64 {
        self.inner.lock().seq
    }
}

static GLOBAL_HITCHES: OnceLock<HitchRecorder> = OnceLock::new();

/// Returns the process-wide L0 hitch black-box recorder.
pub fn global_hitches() -> &'static HitchRecorder {
    GLOBAL_HITCHES.get_or_init(|| HitchRecorder::new(DEFAULT_HITCH_CAPACITY))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hitch_recorder_ignores_fast_ops_and_caps_slow_ring() {
        let rec = HitchRecorder::new(2);
        assert!(!rec.record_if_slow("ui", "render", 4.0, 50.0, || None));
        assert!(rec.snapshot().is_empty());

        assert!(rec.record_if_slow("ui", "nav:/workspace", 120.5, 50.0, || Some(serde_json::json!({"vms": 3}))));
        assert!(rec.record_if_slow("boot", "first_render", 926.1, 150.0, || None));
        assert!(rec.record_if_slow("ui", "nav:/library", 1046.2, 50.0, || None));

        let all = rec.snapshot();
        assert_eq!(all.len(), 2);
        assert_eq!(all[0].name, "first_render");
        assert_eq!(all[1].name, "nav:/library");
        assert_eq!(rec.since(2).len(), 1);
    }
}
