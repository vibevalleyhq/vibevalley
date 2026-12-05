//! Low-level dual-backend database layer (SQLite + PostgreSQL):
//! connection pools ([`Database`]), schema migrations (`migration/`),
//! one-table-per-file typed table descriptors (`entity/`),
//! opaque errors ([`DbError`]), and shared transaction handle ([`Tx`]).
//!
//! Business-oriented data operations live in `crate::service::Service`.
//! No module outside `crate::db` and `crate::service` imports `db::entity`.

mod database;
pub(crate) mod entity;
pub(crate) mod enums;
pub mod error;
pub mod migration;
pub mod verify;

pub(crate) use database::begin_read_tx;
#[cfg(feature = "postgres")]
#[doc(hidden)]
pub use database::test_pg;
pub use database::{
    DEFAULT_POSTGRES_ACQUIRE_TIMEOUT, DEFAULT_POSTGRES_IDLE_TIMEOUT, DEFAULT_POSTGRES_MAX_CONNECTIONS, DEFAULT_POSTGRES_MAX_LIFETIME,
    DEFAULT_POSTGRES_MIN_CONNECTIONS, Database, DatabaseConfig, Tx, commit_tx, rollback_tx,
};
pub use error::{DbError, DbResult, internal_db};
pub use v_db::DbBackendKind as DbBackend;
pub use v_db::telemetry::{DEFAULT_SLOW_QUERY_THRESHOLD, QueryMetrics, QueryStatsSnapshot, redact_sql_literals};
pub use v_db::tx::{EventTxBuilder, PostCommitHooks, TxBuilder, TxContext};
pub use verify::{SchemaMismatchReport, TableDrift};
