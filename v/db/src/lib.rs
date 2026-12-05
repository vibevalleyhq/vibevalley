//! `v-db`: domain-agnostic SQL database engineering primitives (zero ORM entities):
//! - [`engine`]: unified SQLite (WAL, pragmas, split read/write pools) & PostgreSQL pool builders.
//! - [`query`]: backend-agnostic [`QuerySpec`] / [`CursorPage`] and dialect-aware [`SqlQueryBuilder`].
//! - [`tx`]: [`PostCommitHooks`] dirty-mask + commit-only callback queue and generic transaction runner.
//! - [`outbox`]: parameterized SQL transactional outbox store ([`SqlOutbox`]).
//! - [`seq`]: [`SeqAllocator`] atomic monotonic sequence generator over parameterized SQL.
//! - [`schema`]: column codecs, 900-parameter batch chunking, and startup schema drift verification.
//! - [`telemetry`]: lock-free [`QueryMetrics`] counters/histograms and redacted slow-SQL logging.

pub mod engine;
pub mod migrate;
pub mod outbox;
pub mod qb;
pub mod query;
pub mod schema;
pub mod seq;
pub mod telemetry;
pub mod tx;

use v_core::core::fault::{ErrorClass, Reportable};

#[cfg(feature = "postgres")]
pub use engine::connect_postgres_pool;
pub use engine::{
    DEFAULT_POSTGRES_ACQUIRE_TIMEOUT, DEFAULT_POSTGRES_IDLE_TIMEOUT, DEFAULT_POSTGRES_MAX_CONNECTIONS, DEFAULT_POSTGRES_MAX_LIFETIME,
    DEFAULT_POSTGRES_MIN_CONNECTIONS, DatabaseConfig, DbBackendKind, DbEngineError, PostgresPoolConfig, SqlPool, SqlitePoolConfig, SqliteSplitPools,
    connect_sqlite_pool, connect_sqlite_split_pools, connect_sqlite_url, parse_sqlite_url, redact_db_url, sqlite_file_url,
};
pub use migrate::{SqlMigration, has_pending_migrations, pending_migrations, run_migrations};
pub use outbox::{DEFAULT_OUTBOX_TABLE, OutboxLeaseMode, SqlOutbox, enqueue_outbox_sql, ensure_outbox_table_sql};
pub use qb::{
    ExecRef, FromSqlCell, FromSqlRow, FromSqlValue, InsertBuilder, IntoExec, IntoSqlVal, Json, QbError, RawQuery, RowSetter, SharedTx, SqlNullKind,
    SqlNullType, SqlRow, SqlTx, SqlVal, TableDef, TableQuery, UpdateBuilder, UpdateCasBuilder, UpsertBuilder, UpsertSpec, exec_raw_sql, exec_sql,
    fetch_all_sql, fetch_built_sql, fetch_optional_sql, query_all, query_optional, query_scalar, query_scalar_params, table,
};
pub use query::{
    BuiltSql, Col, ColListValue, ColValue, CursorPage, FilterExpr, FilterOp, OrderSpec, Predicate, QueryBuildError, QuerySpec, QueryValue, SortDir,
    SqlQueryBuilder, escape_like, with_id_tiebreaker,
};
pub use schema::{
    ActualColumn, CodecError, ExpectedTable, MAX_SQL_BIND_PARAMS, SchemaMismatchReport, TableDrift, batch_chunk_rows, chunk_slice, collect_drifts, decode_json,
    decode_word, encode_json, encode_word, is_sqlite_fts_auxiliary_table, list_tables_sql, postgres_columns_sql, sqlite_table_info_sql,
};
pub use seq::{DEFAULT_SEQ_TABLE, SeqAllocator, SeqError, ensure_seq_table_sql, next_seq_sql};
pub use telemetry::{DEFAULT_SLOW_QUERY_THRESHOLD, QueryMetrics, QueryStatsSnapshot, redact_sql_literals};
pub use tx::{ConflictCheck, EventTxBuilder, FnConflict, NeverConflict, PostCommitHooks, TxBackend, TxBuilder, TxContext, TxHooks, tx};

impl Reportable for DbEngineError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::Config(_) => ErrorClass::InvalidInput,
            Self::Io(_) | Self::Sqlx(_) => ErrorClass::Internal,
        }
    }
}

impl Reportable for SeqError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::InvalidTableName(_) => ErrorClass::InvalidInput,
            Self::Sqlx(_) => ErrorClass::Internal,
        }
    }
}

impl Reportable for QueryBuildError {
    fn error_class(&self) -> ErrorClass {
        ErrorClass::InvalidInput
    }
}
