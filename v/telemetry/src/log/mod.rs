//! Global `tracing_subscriber` formatter and rotating file log setup.

mod init;
mod rotate;

pub use init::{
    DEFAULT_LOG_FILTER, LogInitError, LogProfile, LogTarget, PERF_TRACE_DIRECTIVES, RedactingMakeWriter, RedactingWriter, init, init_with_layer,
    installed_target, resolve_filter,
};
pub use rotate::{
    DEFAULT_MAX_LOG_AGE_DAYS, DEFAULT_MAX_LOG_BYTES, DEFAULT_MAX_LOG_FILES, MAX_RECENT_LOG_LINES, RotatingFileLayer, RotatingLogConfig, RotatingLogSink,
    log_file_path, recent_lines,
};
