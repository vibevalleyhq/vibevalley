//! `v-telemetry`: domain-agnostic observability & quantitative performance kit.
//!
//! Zero business or UI-framework dependencies:
//! - [`log`]: unified redacted tracing subscriber, day/size log rotation, and profile-aware `EnvFilter`.
//! - [`metrics`]: always-on lock-free atomic counters, gauges, and fixed-bucket latency histograms.
//! - [`timeline`]: cross-thread RAII span recorder with Chrome Trace / Perfetto JSON export.
//! - [`hitch`]: L0 always-on black-box ring buffer capturing slow frames/ops with sub-span context.
//! - [`baseline`]: percentile (`p50/p95/p99/max`), `1% Low FPS`, and hitch-ratio summary primitives.
//! - [`span`]: async task-local `trace_id` propagation re-exported from `v-core`.
//! - [`hook`]: zero-overhead [`hook::ObserverSlot`] plus bounded [`hook::MemorySink`] / [`hook::JsonlSink`].
//! - [`panic`]: redacted process crash report writer and panic hook installer.

pub mod baseline;
pub mod hitch;
pub mod hook;
pub mod log;
pub mod metrics;
pub mod panic;
pub mod timeline;

/// Async task-local `trace_id` propagation primitives.
pub mod span {
    pub use v_core::task::{current_trace_id, spawn_blocking_traced, spawn_traced, with_trace_id};
}

pub use baseline::{StatSummary, TimedSample, round2, summarize_ms};
pub use hitch::{HitchRecord, HitchRecorder, global_hitches};
pub use hook::{JsonlSink, MemorySink, Observer, ObserverSlot};
pub use log::{
    DEFAULT_LOG_FILTER, DEFAULT_MAX_LOG_AGE_DAYS, DEFAULT_MAX_LOG_BYTES, DEFAULT_MAX_LOG_FILES, LogInitError, LogProfile, LogTarget, MAX_RECENT_LOG_LINES,
    PERF_TRACE_DIRECTIVES, RedactingMakeWriter, RedactingWriter, RotatingFileLayer, RotatingLogConfig, RotatingLogSink, init, init_with_layer,
    installed_target, log_file_path, recent_lines, resolve_filter,
};
pub use metrics::{CounterId, GaugeId, HistogramId, HistogramSnapshot, LATENCY_BOUNDS_US, LatencyHistogram, MetricsRegistry, MetricsSnapshot, global_metrics};
pub use panic::{crash_dir, install_panic_hook, latest_crash_report, list_crash_reports, panic_hook_installed, write_crash_report};
pub use span::{current_trace_id, spawn_blocking_traced, spawn_traced, with_trace_id};
pub use timeline::{SpanGuard, Timeline, TimelineLayer, global_timeline};
