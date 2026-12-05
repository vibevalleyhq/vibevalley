//! Always-on lightweight atomic metrics registry (counters + fixed-bucket latency histograms).

use std::sync::OnceLock;
use std::sync::atomic::{AtomicU64, Ordering};

use serde::Serialize;

/// Fixed latency histogram bucket upper bounds in microseconds:
/// `<1ms`, `<5ms`, `<20ms`, `<100ms`, `<500ms`, `<2s`, `>=2s`.
pub const LATENCY_BOUNDS_US: [u64; 6] = [1_000, 5_000, 20_000, 100_000, 500_000, 2_000_000];

/// Lock-free fixed-bucket latency histogram (microseconds).
#[derive(Default)]
pub struct LatencyHistogram {
    buckets: [AtomicU64; 7],
    count: AtomicU64,
    sum_us: AtomicU64,
    max_us: AtomicU64,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct HistogramSnapshot {
    pub count: u64,
    pub sum_us: u64,
    pub max_us: u64,
    pub bounds_us: [u64; 6],
    pub buckets: [u64; 7],
}

impl LatencyHistogram {
    pub fn record_us(&self, us: u64) {
        let idx = LATENCY_BOUNDS_US.iter().position(|&b| us < b).unwrap_or(LATENCY_BOUNDS_US.len());
        self.buckets[idx].fetch_add(1, Ordering::Relaxed);
        self.count.fetch_add(1, Ordering::Relaxed);
        self.sum_us.fetch_add(us, Ordering::Relaxed);
        self.max_us.fetch_max(us, Ordering::Relaxed);
    }

    pub fn snapshot(&self) -> HistogramSnapshot {
        HistogramSnapshot {
            count: self.count.load(Ordering::Relaxed),
            sum_us: self.sum_us.load(Ordering::Relaxed),
            max_us: self.max_us.load(Ordering::Relaxed),
            bounds_us: LATENCY_BOUNDS_US,
            buckets: std::array::from_fn(|i| self.buckets[i].load(Ordering::Relaxed)),
        }
    }
}

/// Always-on process-wide metrics registry.
#[derive(Default)]
pub struct MetricsRegistry {
    rpc_total: AtomicU64,
    rpc_errors: AtomicU64,
    rpc_latency: LatencyHistogram,
    projection_runs: AtomicU64,
    projection_latency: LatencyHistogram,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct MetricsSnapshot {
    pub rpc_total: u64,
    pub rpc_errors: u64,
    pub rpc_latency: HistogramSnapshot,
    pub projection_runs: u64,
    pub projection_latency: HistogramSnapshot,
}

impl MetricsRegistry {
    pub fn record_rpc(&self, duration_us: u64, is_error: bool) {
        self.rpc_total.fetch_add(1, Ordering::Relaxed);
        if is_error {
            self.rpc_errors.fetch_add(1, Ordering::Relaxed);
        }
        self.rpc_latency.record_us(duration_us);
    }

    pub fn record_projection(&self, duration_us: u64) {
        self.projection_runs.fetch_add(1, Ordering::Relaxed);
        self.projection_latency.record_us(duration_us);
    }

    pub fn snapshot(&self) -> MetricsSnapshot {
        MetricsSnapshot {
            rpc_total: self.rpc_total.load(Ordering::Relaxed),
            rpc_errors: self.rpc_errors.load(Ordering::Relaxed),
            rpc_latency: self.rpc_latency.snapshot(),
            projection_runs: self.projection_runs.load(Ordering::Relaxed),
            projection_latency: self.projection_latency.snapshot(),
        }
    }
}

static GLOBAL_METRICS: OnceLock<MetricsRegistry> = OnceLock::new();

/// Returns the always-on process-wide [`MetricsRegistry`].
pub fn global_metrics() -> &'static MetricsRegistry {
    GLOBAL_METRICS.get_or_init(MetricsRegistry::default)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn registry_records_counters_and_histogram_buckets() {
        let reg = MetricsRegistry::default();
        reg.record_rpc(500, false);
        reg.record_rpc(15_000, true);
        reg.record_rpc(3_000_000, false);
        reg.record_projection(2_500);

        let snap = reg.snapshot();
        assert_eq!(snap.rpc_total, 3);
        assert_eq!(snap.rpc_errors, 1);
        assert_eq!(snap.rpc_latency.count, 3);
        assert_eq!(snap.rpc_latency.max_us, 3_000_000);
        assert_eq!(snap.rpc_latency.buckets[0], 1); // <1ms
        assert_eq!(snap.rpc_latency.buckets[2], 1); // <20ms
        assert_eq!(snap.rpc_latency.buckets[6], 1); // >=2s
        assert_eq!(snap.projection_runs, 1);
        assert_eq!(snap.projection_latency.buckets[1], 1); // <5ms
    }
}
