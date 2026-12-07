//! Always-on lock-free atomic metrics registry (typed counters, gauges, and fixed-bucket latency histograms).
//!
//! All metric identities are compile-time enums indexed directly into fixed-size atomic arrays —
//! zero heap allocations, zero string keys, and zero lock contention on hot paths.

use std::collections::BTreeMap;
use std::sync::OnceLock;
use std::sync::atomic::{AtomicI64, AtomicU64, Ordering};

use serde::Serialize;

/// Fixed latency histogram bucket upper bounds in microseconds:
/// `<1ms`, `<5ms`, `<20ms`, `<100ms`, `<500ms`, `<2s`, `>=2s`.
pub const LATENCY_BOUNDS_US: [u64; 6] = [1_000, 5_000, 20_000, 100_000, 500_000, 2_000_000];

/// Compile-time catalog of monotonic counters.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
#[repr(usize)]
pub enum CounterId {
    RpcTotal = 0,
    RpcErrors = 1,
    ProjectionRuns = 2,
    UiHitches = 3,
    FaultsSwallowed = 4,
}

impl CounterId {
    pub const COUNT: usize = 5;
    pub const ALL: [Self; Self::COUNT] = [Self::RpcTotal, Self::RpcErrors, Self::ProjectionRuns, Self::UiHitches, Self::FaultsSwallowed];

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::RpcTotal => "rpc.total",
            Self::RpcErrors => "rpc.errors",
            Self::ProjectionRuns => "projection.runs",
            Self::UiHitches => "ui.hitches",
            Self::FaultsSwallowed => "faults.swallowed",
        }
    }

    const fn is_builtin_field(self) -> bool {
        matches!(self, Self::RpcTotal | Self::RpcErrors | Self::ProjectionRuns)
    }
}

/// Compile-time catalog of point-in-time gauges.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
#[repr(usize)]
pub enum GaugeId {
    UiLiveHostedViews = 0,
}

impl GaugeId {
    pub const COUNT: usize = 1;
    pub const ALL: [Self; Self::COUNT] = [Self::UiLiveHostedViews];

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::UiLiveHostedViews => "ui.live_hosted_views",
        }
    }
}

/// Compile-time catalog of microsecond latency histograms.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
#[repr(usize)]
pub enum HistogramId {
    RpcLatency = 0,
    ProjectionLatency = 1,
    UiResizeToCommit = 2,
    UiInputToPaint = 3,
    UiMainThreadHeartbeatDrift = 4,
    UiHostOpSync = 5,
    UiShellRender = 6,
    UiFrameGap = 7,
    UiRailClickToRoute = 8,
    UiRouteCommit = 9,
}

impl HistogramId {
    pub const COUNT: usize = 10;
    pub const ALL: [Self; Self::COUNT] = [
        Self::RpcLatency,
        Self::ProjectionLatency,
        Self::UiResizeToCommit,
        Self::UiInputToPaint,
        Self::UiMainThreadHeartbeatDrift,
        Self::UiHostOpSync,
        Self::UiShellRender,
        Self::UiFrameGap,
        Self::UiRailClickToRoute,
        Self::UiRouteCommit,
    ];

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::RpcLatency => "rpc.latency",
            Self::ProjectionLatency => "projection.latency",
            Self::UiResizeToCommit => "ui.resize_to_commit",
            Self::UiInputToPaint => "ui.input_to_paint",
            Self::UiMainThreadHeartbeatDrift => "ui.main_thread_heartbeat_drift",
            Self::UiHostOpSync => "ui.host_op_sync",
            Self::UiShellRender => "ui.shell_render",
            Self::UiFrameGap => "ui.frame_gap",
            Self::UiRailClickToRoute => "ui.rail_click_to_route",
            Self::UiRouteCommit => "ui.route_commit",
        }
    }

    const fn is_builtin_field(self) -> bool {
        matches!(self, Self::RpcLatency | Self::ProjectionLatency)
    }
}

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

/// Always-on process-wide lock-free metrics registry indexed by [`CounterId`], [`GaugeId`], and [`HistogramId`].
pub struct MetricsRegistry {
    counters: [AtomicU64; CounterId::COUNT],
    gauges: [AtomicI64; GaugeId::COUNT],
    histograms: [LatencyHistogram; HistogramId::COUNT],
}

impl Default for MetricsRegistry {
    fn default() -> Self {
        Self {
            counters: std::array::from_fn(|_| AtomicU64::new(0)),
            gauges: std::array::from_fn(|_| AtomicI64::new(0)),
            histograms: std::array::from_fn(|_| LatencyHistogram::default()),
        }
    }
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
    pub latencies: BTreeMap<&'static str, HistogramSnapshot>,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub counters: BTreeMap<&'static str, u64>,
    #[serde(default, skip_serializing_if = "BTreeMap::is_empty")]
    pub gauges: BTreeMap<&'static str, i64>,
}

impl MetricsRegistry {
    #[inline]
    pub fn record_rpc(&self, duration_us: u64, is_error: bool) {
        self.inc_counter(CounterId::RpcTotal);
        if is_error {
            self.inc_counter(CounterId::RpcErrors);
        }
        self.record_latency(HistogramId::RpcLatency, duration_us);
    }

    #[inline]
    pub fn record_projection(&self, duration_us: u64) {
        self.inc_counter(CounterId::ProjectionRuns);
        self.record_latency(HistogramId::ProjectionLatency, duration_us);
    }

    /// Records a latency sample in microseconds under a typed histogram.
    #[inline]
    pub fn record_latency(&self, id: HistogramId, duration_us: u64) {
        self.histograms[id as usize].record_us(duration_us);
    }

    /// Increments a typed monotonic counter by 1.
    #[inline]
    pub fn inc_counter(&self, id: CounterId) {
        self.counters[id as usize].fetch_add(1, Ordering::Relaxed);
    }

    /// Increments a typed monotonic counter by `delta`.
    #[inline]
    pub fn add_counter(&self, id: CounterId, delta: u64) {
        self.counters[id as usize].fetch_add(delta, Ordering::Relaxed);
    }

    /// Sets a typed point-in-time gauge value.
    #[inline]
    pub fn set_gauge(&self, id: GaugeId, value: i64) {
        self.gauges[id as usize].store(value, Ordering::Relaxed);
    }

    pub fn snapshot(&self) -> MetricsSnapshot {
        let mut latencies = BTreeMap::new();
        for id in HistogramId::ALL {
            if !id.is_builtin_field() {
                let snap = self.histograms[id as usize].snapshot();
                if snap.count > 0 {
                    latencies.insert(id.as_str(), snap);
                }
            }
        }
        let mut counters = BTreeMap::new();
        for id in CounterId::ALL {
            if !id.is_builtin_field() {
                let value = self.counters[id as usize].load(Ordering::Relaxed);
                if value > 0 {
                    counters.insert(id.as_str(), value);
                }
            }
        }
        let mut gauges = BTreeMap::new();
        for id in GaugeId::ALL {
            let value = self.gauges[id as usize].load(Ordering::Relaxed);
            if value != 0 {
                gauges.insert(id.as_str(), value);
            }
        }
        MetricsSnapshot {
            rpc_total: self.counters[CounterId::RpcTotal as usize].load(Ordering::Relaxed),
            rpc_errors: self.counters[CounterId::RpcErrors as usize].load(Ordering::Relaxed),
            rpc_latency: self.histograms[HistogramId::RpcLatency as usize].snapshot(),
            projection_runs: self.counters[CounterId::ProjectionRuns as usize].load(Ordering::Relaxed),
            projection_latency: self.histograms[HistogramId::ProjectionLatency as usize].snapshot(),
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
    fn registry_records_typed_metrics_without_locks() {
        let reg = MetricsRegistry::default();
        reg.record_rpc(500, false);
        reg.record_rpc(15_000, true);
        reg.record_rpc(3_000_000, false);
        reg.record_projection(2_500);
        reg.record_latency(HistogramId::UiInputToPaint, 14_200);
        reg.add_counter(CounterId::UiHitches, 2);
        reg.set_gauge(GaugeId::UiLiveHostedViews, 1);

        let snap = reg.snapshot();
        assert_eq!(snap.rpc_total, 3);
        assert_eq!(snap.rpc_errors, 1);
        assert_eq!(snap.rpc_latency.count, 3);
        assert_eq!(snap.rpc_latency.max_us, 3_000_000);
        assert_eq!(snap.rpc_latency.buckets[0], 1);
        assert_eq!(snap.latencies["ui.input_to_paint"].max_us, 14_200);
        assert_eq!(snap.counters["ui.hitches"], 2);
        assert_eq!(snap.gauges["ui.live_hosted_views"], 1);
    }
}
