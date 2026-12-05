//! Unified dual-backend `sqlx` execution targets (`SqlPool`, `SqlTx`), raw DDL/PRAGMA helpers, and [`QbError`].

use crate::engine::{DbBackendKind, SqlPool};
use crate::query::{BuiltSql, QueryBuildError};
use v_core::core::fault::{ErrorClass, Reportable};

use super::row::{FromSqlCell, FromSqlRow, SqlRow};
use super::select::push_placeholder;
#[cfg(feature = "postgres")]
use super::value::bind_postgres;
use super::value::{SqlVal, bind_sqlite};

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
    RevisionConflict { table: &'static str, expected: i64, actual: Option<i64> },
}

impl QbError {
    /// Returns `true` when the underlying database rejected a write due to a `UNIQUE` / primary-key constraint.
    pub fn is_unique_violation(&self) -> bool {
        let Self::Sqlx(sqlx::Error::Database(db_err)) = self else {
            return false;
        };
        db_err.is_unique_violation() || db_err.code().is_some_and(|c| matches!(c.as_ref(), "1555" | "2067" | "23505"))
    }

    /// Returns `true` when the underlying database rejected a write due to a `FOREIGN KEY` constraint.
    pub fn is_foreign_key_violation(&self) -> bool {
        let Self::Sqlx(sqlx::Error::Database(db_err)) = self else {
            return false;
        };
        db_err.is_foreign_key_violation() || db_err.code().is_some_and(|c| matches!(c.as_ref(), "787" | "23503"))
    }
}

impl Reportable for QbError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::RowNotFound => ErrorClass::NotFound,
            Self::RevisionConflict { .. } => ErrorClass::Conflict,
            Self::Sqlx(_) if self.is_unique_violation() => ErrorClass::Conflict,
            Self::Sqlx(_) if self.is_foreign_key_violation() => ErrorClass::InvalidInput,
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
                Ok(Self { inner: SqlTxInner::Sqlite(tx) })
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

    /// Begins a read-only snapshot transaction (`BEGIN` deferred on SQLite, `BEGIN TRANSACTION READ ONLY` on PostgreSQL).
    pub async fn begin_read(pool: &SqlPool) -> Result<Self, QbError> {
        match pool {
            SqlPool::Sqlite(p) => {
                let tx = p.begin().await?;
                Ok(Self { inner: SqlTxInner::Sqlite(tx) })
            }
            #[cfg(feature = "postgres")]
            SqlPool::Postgres(p) => {
                let tx = p.begin_with("BEGIN TRANSACTION READ ONLY").await?;
                Ok(Self {
                    inner: SqlTxInner::Postgres(tx),
                })
            }
        }
    }

    /// Runs `f` inside a named savepoint on PostgreSQL (releasing on `Ok`, rolling back + releasing on `Err`),
    /// or directly on SQLite where statement-level errors do not abort the enclosing transaction.
    pub async fn with_savepoint<T, E, F>(&mut self, name: &str, f: F) -> Result<T, E>
    where
        E: From<QbError>,
        F: AsyncFnOnce(&mut SqlTx) -> Result<T, E>,
    {
        if !matches!(self.backend(), DbBackendKind::Postgres) {
            return f(self).await;
        }
        if name.is_empty() || !name.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_') {
            return Err(QbError::Codec(format!("invalid savepoint name: `{name}`")).into());
        }
        let save_sql = format!("SAVEPOINT \"{name}\"");
        exec_raw_sql(&mut *self, &save_sql).await?;
        match f(self).await {
            Ok(val) => {
                let release_sql = format!("RELEASE SAVEPOINT \"{name}\"");
                exec_raw_sql(&mut *self, &release_sql).await?;
                Ok(val)
            }
            Err(err) => {
                let rollback_sql = format!("ROLLBACK TO SAVEPOINT \"{name}\"");
                let _ = exec_raw_sql(&mut *self, &rollback_sql).await;
                let release_sql = format!("RELEASE SAVEPOINT \"{name}\"");
                let _ = exec_raw_sql(&mut *self, &release_sql).await;
                Err(err)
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

/// Interior-mutable transaction handle wrapping [`SqlTx`] behind a `tokio::sync::Mutex` so shared
/// `&SharedTx` references compose across domain services and `v-agent` durable storage.
pub struct SharedTx {
    inner: tokio::sync::Mutex<SqlTx>,
    backend: DbBackendKind,
}

impl SharedTx {
    pub fn from_sql_tx(tx: SqlTx) -> Self {
        let backend = tx.backend();
        Self {
            inner: tokio::sync::Mutex::new(tx),
            backend,
        }
    }

    pub async fn begin_write(pool: &SqlPool) -> Result<Self, QbError> {
        SqlTx::begin_write(pool).await.map(Self::from_sql_tx)
    }

    pub async fn begin_read(pool: &SqlPool) -> Result<Self, QbError> {
        SqlTx::begin_read(pool).await.map(Self::from_sql_tx)
    }

    pub async fn lock(&self) -> tokio::sync::MutexGuard<'_, SqlTx> {
        self.inner.lock().await
    }

    pub fn backend(&self) -> DbBackendKind {
        self.backend
    }

    pub fn into_sql_tx(self) -> SqlTx {
        self.inner.into_inner()
    }

    pub async fn commit(self) -> Result<(), QbError> {
        self.inner.into_inner().commit().await
    }

    pub async fn rollback(self) -> Result<(), QbError> {
        self.inner.into_inner().rollback().await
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

/// Executes a parameterized SQL statement and returns `rows_affected`.
pub async fn exec_sql<'a>(db: impl IntoExec<'a>, sql: &str, params: &[SqlVal]) -> Result<u64, QbError> {
    run_exec(db.into_exec(), sql, params).await
}

/// Executes a parameterized SQL query and returns all raw [`SqlRow`] rows.
pub async fn query_all<'a>(db: impl IntoExec<'a>, sql: &str, params: &[SqlVal]) -> Result<Vec<SqlRow>, QbError> {
    run_fetch_all(db.into_exec(), sql, params).await
}

/// Executes a parameterized SQL query and returns at most one raw [`SqlRow`].
pub async fn query_optional<'a>(db: impl IntoExec<'a>, sql: &str, params: &[SqlVal]) -> Result<Option<SqlRow>, QbError> {
    run_fetch_optional(db.into_exec(), sql, params).await
}

/// Executes a parameterized SQL query and decodes all rows into `Vec<R>`.
pub async fn fetch_all_sql<'a, R: FromSqlRow>(db: impl IntoExec<'a>, sql: &str, params: &[SqlVal]) -> Result<Vec<R>, QbError> {
    let rows = run_fetch_all(db.into_exec(), sql, params).await?;
    rows.iter().map(R::from_sql_row).collect()
}

/// Executes a parameterized SQL query and decodes at most one row into `Option<R>`.
pub async fn fetch_optional_sql<'a, R: FromSqlRow>(db: impl IntoExec<'a>, sql: &str, params: &[SqlVal]) -> Result<Option<R>, QbError> {
    let row = run_fetch_optional(db.into_exec(), sql, params).await?;
    row.as_ref().map(R::from_sql_row).transpose()
}

/// Executes a [`BuiltSql`] produced by [`crate::SqlQueryBuilder`] and decodes all rows into `Vec<R>`.
pub async fn fetch_built_sql<'a, R: FromSqlRow>(db: impl IntoExec<'a>, built: &BuiltSql) -> Result<Vec<R>, QbError> {
    let mut params = Vec::with_capacity(built.params.len());
    for val in &built.params {
        params.push(SqlVal::try_from_query_value(val.clone())?);
    }
    fetch_all_sql(db, &built.sql, &params).await
}

/// Executes a parameterized SQL query and decodes the first column of the first row into `Option<T>`.
pub async fn query_scalar_params<'a, T: FromSqlCell>(db: impl IntoExec<'a>, sql: &str, params: &[SqlVal]) -> Result<Option<T>, QbError> {
    let row = run_fetch_optional(db.into_exec(), sql, params).await?;
    row.map(|r| r.get_index::<T>(0)).transpose()
}

/// Lightweight dialect-aware parameterized raw SQL builder (`?` on SQLite, `$1..$N` on PostgreSQL).
#[derive(Debug, Clone)]
pub struct RawQuery {
    backend: DbBackendKind,
    sql: String,
    params: Vec<SqlVal>,
}

impl RawQuery {
    pub fn new(backend: DbBackendKind) -> Self {
        Self {
            backend,
            sql: String::new(),
            params: Vec::new(),
        }
    }

    /// Appends raw SQL text verbatim.
    pub fn sql(&mut self, fragment: &str) -> &mut Self {
        self.sql.push_str(fragment);
        self
    }

    /// Appends a single bind parameter and its dialect placeholder (`?` or `$N`).
    pub fn bind(&mut self, val: SqlVal) -> &mut Self {
        self.params.push(val);
        push_placeholder(&mut self.sql, self.backend, self.params.len());
        self
    }

    /// Appends comma-separated bind placeholders for `vals` (caller supplies surrounding `(...)`).
    pub fn bind_in(&mut self, vals: &[SqlVal]) -> &mut Self {
        for (idx, val) in vals.iter().enumerate() {
            if idx > 0 {
                self.sql.push_str(", ");
            }
            self.bind(val.clone());
        }
        self
    }

    pub fn as_sql(&self) -> &str {
        &self.sql
    }

    pub fn params(&self) -> &[SqlVal] {
        &self.params
    }

    pub fn finish(self) -> (String, Vec<SqlVal>) {
        (self.sql, self.params)
    }

    pub async fn exec<'a>(&self, db: impl IntoExec<'a>) -> Result<u64, QbError> {
        run_exec(db.into_exec(), &self.sql, &self.params).await
    }

    pub async fn query_all<'a>(&self, db: impl IntoExec<'a>) -> Result<Vec<SqlRow>, QbError> {
        run_fetch_all(db.into_exec(), &self.sql, &self.params).await
    }

    pub async fn query_optional<'a>(&self, db: impl IntoExec<'a>) -> Result<Option<SqlRow>, QbError> {
        run_fetch_optional(db.into_exec(), &self.sql, &self.params).await
    }

    pub async fn fetch_all<'a, R: FromSqlRow>(&self, db: impl IntoExec<'a>) -> Result<Vec<R>, QbError> {
        fetch_all_sql(db, &self.sql, &self.params).await
    }

    pub async fn fetch_optional<'a, R: FromSqlRow>(&self, db: impl IntoExec<'a>) -> Result<Option<R>, QbError> {
        fetch_optional_sql(db, &self.sql, &self.params).await
    }

    pub async fn query_scalar<'a, T: FromSqlCell>(&self, db: impl IntoExec<'a>) -> Result<Option<T>, QbError> {
        query_scalar_params(db, &self.sql, &self.params).await
    }
}
