//! Persistent conversations, submissions, wakeups, pluggable storage backends, and phase execution.
pub mod conformance;
mod conversation;
pub mod entities;
pub mod export;
pub mod graph;
pub mod migration;
mod rows;
mod scheduler;
pub mod storage;
mod store;
mod task;
pub mod telemetry;

pub use entities::DurableTable;
pub use export::{ExportManifest, ExportOptions};
pub use graph::{TaskGraph, TaskGraphNode};
pub use rows::*;
pub use scheduler::*;
pub use storage::{
    BoxFuture, CursorPage, DbTx, FilterExpr, FilterOp, FilterValue, JsonlOptions, JsonlStorage, MemoryStorage, OrderSpec, PruneReport, QuerySpec, ReadAsyncOp,
    SortDir, SqlStorage, StorageBackend, StorageRead, StorageWrite, WriteAsyncOp, WriteOutcome,
};
pub use store::{Read, Store, Tx};
pub use telemetry::{JsonlTelemetrySink, MemoryTelemetrySink, NoopTelemetrySink, TelemetryEvent, TelemetrySink, read_telemetry_jsonl};

pub const CONVERSATION_SCOPE: &str = "conversation";
pub const TASK_SCOPE: &str = "task";

pub type Result<T> = std::result::Result<T, Error>;

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error(transparent)]
    Qb(#[from] vibevalley_kit::db::QbError),
    #[error(transparent)]
    Sql(#[from] sqlx::Error),
    #[error(transparent)]
    Json(#[from] serde_json::Error),
    #[error("{0}")]
    Invalid(String),
    #[error("no API key is set for the model")]
    MissingApiKey,
    #[error("missing durable record {0}")]
    Missing(String),
    #[error("durable store is closed")]
    Closed,
    #[error("transaction commit failed: {0}")]
    Commit(String),
    #[error("waiting for task timed out")]
    Timeout,
}

impl From<vibevalley_kit::db::DbEngineError> for Error {
    fn from(err: vibevalley_kit::db::DbEngineError) -> Self {
        match err {
            vibevalley_kit::db::DbEngineError::Sqlx(e) => Self::Sql(e),
            other => Self::Invalid(other.to_string()),
        }
    }
}

pub fn now_ms() -> i64 {
    vibevalley_kit::time::now_ms()
}

/// Generates a monotonic, lexicographically time-ordered RFC 9562 UUID v7 identifier.
pub fn new_id() -> String {
    vibevalley_kit::id::new_v7()
}

/// Generates a prefixed monotonic UUID v7 identifier (`{prefix}_{uuid}`).
pub fn new_prefixed_id(prefix: &str) -> String {
    vibevalley_kit::id::new_v7_prefixed(prefix)
}

fn id() -> String {
    new_id()
}
