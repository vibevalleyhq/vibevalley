//! Structured tracing subscriber initialization, span propagation, and lock-free observer slots.

pub mod hook;
pub mod metrics;
pub mod panic;
pub mod span;
pub mod subscriber;

pub use hook::{JsonlSink, MemorySink, Observer, ObserverSlot};
pub use metrics::{HistogramSnapshot, LATENCY_BOUNDS_US, LatencyHistogram, MetricsRegistry, MetricsSnapshot, global_metrics};
pub use panic::{crash_dir, install_panic_hook, latest_crash_report, list_crash_reports, panic_hook_installed, write_crash_report};
pub use span::{current_trace_id, spawn_blocking_traced, spawn_traced, with_trace_id};
pub use subscriber::{
    DEFAULT_LOG_FILTER, DEFAULT_MAX_LOG_AGE_DAYS, DEFAULT_MAX_LOG_BYTES, DEFAULT_MAX_LOG_FILES, LogInitError, LogProfile, LogTarget, MAX_RECENT_LOG_LINES,
    RedactingMakeWriter, RedactingWriter, RotatingFileLayer, RotatingLogConfig, RotatingLogSink, init, init_with_layer, installed_target, log_file_path,
    recent_lines, resolve_filter,
};
