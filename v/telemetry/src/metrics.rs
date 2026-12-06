//! Always-on lightweight atomic metrics registry (counters, gauges, and fixed-bucket latency histograms).

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};
use std::sync::{Arc, OnceLock};

use parking_lot::RwLock;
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

/// Always-on process-wide metrics registry supporting both hot-path built-ins and
/// arbitrary named counters, gauges, and latency histograms.
#[derive(Default)]
pub struct MetricsRegistry {
    rpc_total: AtomicU64,
    rpc_errors: AtomicU64,
    rpc_latency: LatencyHistogram,
    projection_runs: AtomicU64,
    projection_latency: LatencyHistogram,
    named_latencies: RwLock<BTreeMap<String, Arc<LatencyHistogram>>>,
    named_counters: RwLock<BTreeMap<String, Arc<AtomicU64>>>,
    named_gauges: RwLock<BTreeMap<String, Arc<AtomicI64>>>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct MetricsSnapshot {
    pub rpc_total: u64,
    pub rpc_errors: u64,
    pub rpc_latency: HistogramSnapshot,
    pub projection_runs: u64,
    pub projection_latency: HistogramSnapshot,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub latencies: BTreeMap<String, HistogramSnapshot>,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub counters: BTreeMap<String, u64>,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub gauges: BTreeMap<String, i64>,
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

    /// Records a latency sample in microseconds under a named histogram.
    pub fn record_latency(&self, name: &str, duration_us: u64) {
        if let Some(hist) = self.named_latencies.read().get(name) {
            hist.record_us(duration_us);
            return;
        }
        let hist = self
            .named_latencies
            .write()
            .entry(name.to_string())
            .or_insert_with(|| Arc::new(LatencyHistogram::default()))
            .clone();
        hist.record_us(duration_us);
    }

    /// Increments a named monotonic counter by `delta`.
    pub fn add_counter(&self, name: &str, delta: u64) {
        if let Some(counter) = self.named_counters.read().get(name) {
            counter.fetch_add(delta, Ordering::Relaxed);
            return;
        }
        let counter = self
            .named_counters
            .write()
            .entry(name.to_string())
            .or_insert_with(|| Arc::new(AtomicU64::new(0)))
            .clone();
        counter.fetch_add(delta, Ordering::Relaxed);
    }

    /// Sets a named point-in-time gauge value.
    pub fn set_gauge(&self, name: &str, value: i64) {
        if let Some(gauge) = self.named_gauges.read().get(name) {
            gauge.store(value, Ordering::Relaxed);
            return;
        }
        let gauge = self
            .named_gauges
            .write()
            .entry(name.to_string())
            .or_insert_with(|| Arc::new(AtomicI64::new(0)))
            .clone();
        gauge.store(value, Ordering::Relaxed);
    }

    pub fn snapshot(&self) -> MetricsSnapshot {
        let latencies = self.named_latencies.read().iter().map(|(k, v)| (k.clone(), v.snapshot())).collect();
        let counters = self.named_counters.read().iter().map(|(k, v)| (k.clone(), v.load(Ordering::Relaxed))).collect();
        let gauges = self.named_gauges.read().iter().map(|(k, v)| (k.clone(), v.load(Ordering::Relaxed))).collect();
        MetricsSnapshot {
            rpc_total: self.rpc_total.load(Ordering::Relaxed),
            rpc_errors: self.rpc_errors.load(Ordering::Relaxed),
            rpc_latency: self.rpc_latency.snapshot(),
            projection_runs: self.projection_runs.load(Ordering::Relaxed),
            projection_latency: self.projection_latency.snapshot(),
            latencies,
            counters,
            gauges,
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
    fn registry_records_builtins_and_named_metrics() {
        let reg = MetricsRegistry::default();
        reg.record_rpc(500, false);
        reg.record_rpc(15_000, true);
        reg.record_rpc(3_000_000, false);
        reg.record_projection(2_500);
        reg.record_latency("ui.inp", 14_200);
        reg.add_counter("ui.hitches", 2);
        reg.set_gauge("ui.live_vms", 1);

        let snap = reg.snapshot();
        assert_eq!(snap.rpc_total, 3);
        assert_eq!(snap.rpc_errors, 1);
        assert_eq!(snap.rpc_latency.count, 3);
        assert_eq!(snap.rpc_latency.max_us, 3_000_000);
        assert_eq!(snap.rpc_latency.buckets[0], 1);
        assert_eq!(snap.latencies["ui.inp"].max_us, 14_200);
        assert_eq!(snap.counters["ui.hitches"], 2);
        assert_eq!(snap.gauges["ui.live_vms"], 1);
    }
}
