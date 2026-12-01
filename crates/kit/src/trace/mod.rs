//! Structured tracing subscriber initialization, span propagation, and lock-free observer slots.

pub mod hook;
pub mod span;
pub mod subscriber;

pub use hook::{JsonlSink, MemorySink, Observer, ObserverSlot};
pub use span::{spawn_blocking_traced, spawn_traced};
pub use subscriber::{
    DEFAULT_LOG_FILTER, DEFAULT_MAX_LOG_AGE_DAYS, DEFAULT_MAX_LOG_BYTES, DEFAULT_MAX_LOG_FILES, LogInitError, LogProfile, LogTarget, MAX_RECENT_LOG_LINES,
    RedactingMakeWriter, RedactingWriter, RotatingFileLayer, RotatingLogConfig, RotatingLogSink, init, init_with_layer, installed_target, log_file_path,
    recent_lines, resolve_filter,
};
