//! Re-exports lock-free database query metrics and redacted slow-SQL logging from `vibevalley-kit`.

pub use v_db::telemetry::{DEFAULT_SLOW_QUERY_THRESHOLD, QueryMetrics, QueryStatsSnapshot, redact_sql_literals};
