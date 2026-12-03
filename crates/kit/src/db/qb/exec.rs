//! Unified dual-backend `sqlx` execution targets (`SqlPool`, `SqlTx`), raw DDL/PRAGMA helpers, and [`QbError`].

use crate::core::fault::{ErrorClass, Reportable};
use crate::db::engine::{DbBackendKind, SqlPool};
use crate::db::query::QueryBuildError;

use super::row::{FromSqlCell, SqlRow};
use super::value::{SqlVal, bind_sqlite};
#[cfg(feature = "postgres")]
use super::value::bind_postgres;

/// Errors returned by the Laravel-style query builder and transaction helpers.
#[derive(Debug, thiserror::Error)]
pub enum QbError {
    #[error("sqlx: {0}")]
    Sqlx(#[from] sqlx::Error),

    #[error("query build: {0}")]
    Build(#[from] QueryBuildError),

    #[error("codec: {0}")]
    Codec(String),

    #[error("record not found")]
    RowNotFound,

    #[error("optimistic lock conflict on `{table}`: expected revision {expected}, actual {actual:?}")]
    RevisionConflict {
        table: &'static str,
        expected: i64,
        actual: Option<i64>,
    },
}

impl Reportable for QbError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::RowNotFound => ErrorClass::NotFound,
            Self::RevisionConflict { .. } => ErrorClass::Conflict,
            Self::Build(_) | Self::Codec(_) => ErrorClass::InvalidInput,
            Self::Sqlx(_) => ErrorClass::Internal,
        }
    }
}

/// Dual-backend write transaction (`BEGIN IMMEDIATE` on SQLite, standard `BEGIN` on PostgreSQL).
/// Automatically rolls back on drop if neither [`commit`](Self::commit) nor [`rollback`](Self::rollback) was called.
pub struct SqlTx {
    inner: SqlTxInner,
}

enum SqlTxInner {
    Sqlite(sqlx::Transaction<'static, sqlx::Sqlite>),
    #[cfg(feature = "postgres")]
    Postgres(sqlx::Transaction<'static, sqlx::Postgres>),
}

impl SqlTx {
    /// Begins a write transaction (`BEGIN IMMEDIATE` on SQLite to avoid mid-transaction lock upgrades).
    pub async fn begin_write(pool: &SqlPool) -> Result<Self, QbError> {
        match pool {
            SqlPool::Sqlite(p) => {
                let tx = p.begin_with("BEGIN IMMEDIATE").await?;
                Ok(Self {
                    inner: SqlTxInner::Sqlite(tx),
                })
            }
            #[cfg(feature = "postgres")]
            SqlPool::Postgres(p) => {
                let tx = p.begin().await?;
                Ok(Self {
                    inner: SqlTxInner::Postgres(tx),
                })
            }
        }
    }

    pub fn backend(&self) -> DbBackendKind {
        match &self.inner {
            SqlTxInner::Sqlite(_) => DbBackendKind::Sqlite,
            #[cfg(feature = "postgres")]
            SqlTxInner::Postgres(_) => DbBackendKind::Postgres,
        }
    }

    pub async fn commit(self) -> Result<(), QbError> {
        match self.inner {
            SqlTxInner::Sqlite(tx) => tx.commit().await?,
            #[cfg(feature = "postgres")]
            SqlTxInner::Postgres(tx) => tx.commit().await?,
        }
        Ok(())
    }

    pub async fn rollback(self) -> Result<(), QbError> {
        match self.inner {
            SqlTxInner::Sqlite(tx) => tx.rollback().await?,
            #[cfg(feature = "postgres")]
            SqlTxInner::Postgres(tx) => tx.rollback().await?,
        }
        Ok(())
    }
}

/// Internal borrowed execution handle for either a shared [`SqlPool`] or an open [`SqlTx`].
pub enum ExecRef<'a> {
    Pool(&'a SqlPool),
    SqliteTx(&'a mut sqlx::Transaction<'static, sqlx::Sqlite>),
    #[cfg(feature = "postgres")]
    PostgresTx(&'a mut sqlx::Transaction<'static, sqlx::Postgres>),
}

impl ExecRef<'_> {
    pub fn backend(&self) -> DbBackendKind {
        match self {
            Self::Pool(p) => p.backend(),
            Self::SqliteTx(_) => DbBackendKind::Sqlite,
            #[cfg(feature = "postgres")]
            Self::PostgresTx(_) => DbBackendKind::Postgres,
        }
    }

    pub(crate) fn reborrow(&mut self) -> ExecRef<'_> {
        match self {
            Self::Pool(p) => ExecRef::Pool(p),
            Self::SqliteTx(tx) => ExecRef::SqliteTx(tx),
            #[cfg(feature = "postgres")]
            Self::PostgresTx(tx) => ExecRef::PostgresTx(tx),
        }
    }
}

/// Implemented for `&SqlPool` and `&mut SqlTx` so query terminals accept both identically.
pub trait IntoExec<'a> {
    fn into_exec(self) -> ExecRef<'a>;
}

impl<'a> IntoExec<'a> for &'a SqlPool {
    fn into_exec(self) -> ExecRef<'a> {
        ExecRef::Pool(self)
    }
}

impl<'a> IntoExec<'a> for &'a mut SqlTx {
    fn into_exec(self) -> ExecRef<'a> {
        match &mut self.inner {
            SqlTxInner::Sqlite(tx) => ExecRef::SqliteTx(tx),
            #[cfg(feature = "postgres")]
            SqlTxInner::Postgres(tx) => ExecRef::PostgresTx(tx),
        }
    }
}

impl<'a> IntoExec<'a> for ExecRef<'a> {
    fn into_exec(self) -> ExecRef<'a> {
        self
    }
}

/// Executes a parameterized SQL statement and returns `rows_affected`.
pub(crate) async fn run_exec<'a>(exec: ExecRef<'a>, sql: &str, params: &[SqlVal]) -> Result<u64, QbError> {
    match exec {
        ExecRef::Pool(SqlPool::Sqlite(pool)) => {
            let res = bind_sqlite(sqlx::query(sqlx::AssertSqlSafe(sql)), params).execute(pool).await?;
            Ok(res.rows_affected())
        }
        ExecRef::SqliteTx(tx) => {
            let res = bind_sqlite(sqlx::query(sqlx::AssertSqlSafe(sql)), params).execute(&mut **tx).await?;
            Ok(res.rows_affected())
        }
        #[cfg(feature = "postgres")]
        ExecRef::Pool(SqlPool::Postgres(pool)) => {
            let res = bind_postgres(sqlx::query(sqlx::AssertSqlSafe(sql)), params).execute(pool).await?;
            Ok(res.rows_affected())
        }
        #[cfg(feature = "postgres")]
        ExecRef::PostgresTx(tx) => {
            let res = bind_postgres(sqlx::query(sqlx::AssertSqlSafe(sql)), params).execute(&mut **tx).await?;
            Ok(res.rows_affected())
        }
    }
}

/// Executes a parameterized SQL query and returns all rows as opaque [`SqlRow`] values.
pub(crate) async fn run_fetch_all<'a>(exec: ExecRef<'a>, sql: &str, params: &[SqlVal]) -> Result<Vec<SqlRow>, QbError> {
    match exec {
        ExecRef::Pool(SqlPool::Sqlite(pool)) => {
            let rows = bind_sqlite(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_all(pool).await?;
            Ok(rows.into_iter().map(SqlRow::from_sqlite).collect())
        }
        ExecRef::SqliteTx(tx) => {
            let rows = bind_sqlite(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_all(&mut **tx).await?;
            Ok(rows.into_iter().map(SqlRow::from_sqlite).collect())
        }
        #[cfg(feature = "postgres")]
        ExecRef::Pool(SqlPool::Postgres(pool)) => {
            let rows = bind_postgres(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_all(pool).await?;
            Ok(rows.into_iter().map(SqlRow::from_postgres).collect())
        }
        #[cfg(feature = "postgres")]
        ExecRef::PostgresTx(tx) => {
            let rows = bind_postgres(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_all(&mut **tx).await?;
            Ok(rows.into_iter().map(SqlRow::from_postgres).collect())
        }
    }
}

/// Executes a parameterized SQL query and returns at most one [`SqlRow`].
pub(crate) async fn run_fetch_optional<'a>(exec: ExecRef<'a>, sql: &str, params: &[SqlVal]) -> Result<Option<SqlRow>, QbError> {
    match exec {
        ExecRef::Pool(SqlPool::Sqlite(pool)) => {
            let row = bind_sqlite(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_optional(pool).await?;
            Ok(row.map(SqlRow::from_sqlite))
        }
        ExecRef::SqliteTx(tx) => {
            let row = bind_sqlite(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_optional(&mut **tx).await?;
            Ok(row.map(SqlRow::from_sqlite))
        }
        #[cfg(feature = "postgres")]
        ExecRef::Pool(SqlPool::Postgres(pool)) => {
            let row = bind_postgres(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_optional(pool).await?;
            Ok(row.map(SqlRow::from_postgres))
        }
        #[cfg(feature = "postgres")]
        ExecRef::PostgresTx(tx) => {
            let row = bind_postgres(sqlx::query(sqlx::AssertSqlSafe(sql)), params).fetch_optional(&mut **tx).await?;
            Ok(row.map(SqlRow::from_postgres))
        }
    }
}

/// Executes a raw multi-statement SQL script (e.g. DDL migration or PRAGMA batch) without parameters.
pub async fn exec_raw_sql<'a>(db: impl IntoExec<'a>, sql: &str) -> Result<(), QbError> {
    match db.into_exec() {
        ExecRef::Pool(SqlPool::Sqlite(pool)) => {
            sqlx::raw_sql(sqlx::AssertSqlSafe(sql)).execute(pool).await?;
        }
        ExecRef::SqliteTx(tx) => {
            sqlx::raw_sql(sqlx::AssertSqlSafe(sql)).execute(&mut **tx).await?;
        }
        #[cfg(feature = "postgres")]
        ExecRef::Pool(SqlPool::Postgres(pool)) => {
            sqlx::raw_sql(sqlx::AssertSqlSafe(sql)).execute(pool).await?;
        }
        #[cfg(feature = "postgres")]
        ExecRef::PostgresTx(tx) => {
            sqlx::raw_sql(sqlx::AssertSqlSafe(sql)).execute(&mut **tx).await?;
        }
    }
    Ok(())
}

/// Queries a single scalar value from a raw SQL statement (e.g. `PRAGMA user_version` or `PRAGMA journal_mode`).
pub async fn query_scalar<'a, T: FromSqlCell>(db: impl IntoExec<'a>, sql: &str) -> Result<Option<T>, QbError> {
    let row = run_fetch_optional(db.into_exec(), sql, &[]).await?;
    row.map(|r| r.get_index::<T>(0)).transpose()
}
