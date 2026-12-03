//! Typed SQL bind values and JSON column wrapper for [`crate::db::qb`].

use serde::Serialize;

use crate::db::query::QueryValue;

use super::exec::QbError;

/// Typed JSON column wrapper: serializes via `serde_json` on bind and deserializes on decode.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Json<T>(pub T);

impl<T> Json<T> {
    pub fn into_inner(self) -> T {
        self.0
    }
}

/// Wire type tag for SQL `NULL` binds so PostgreSQL receives the matching column OID.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SqlNullKind {
    Text,
    Int32,
    Int64,
    Float,
    Bool,
    Bytes,
}

/// Maps a non-null Rust column type to its [`SqlNullKind`] for typed `Option<T>` NULL binds.
pub trait SqlNullType {
    const NULL_KIND: SqlNullKind;
}

impl SqlNullType for String {
    const NULL_KIND: SqlNullKind = SqlNullKind::Text;
}

impl SqlNullType for &str {
    const NULL_KIND: SqlNullKind = SqlNullKind::Text;
}

impl SqlNullType for i32 {
    const NULL_KIND: SqlNullKind = SqlNullKind::Int32;
}

impl SqlNullType for i64 {
    const NULL_KIND: SqlNullKind = SqlNullKind::Int64;
}

impl SqlNullType for f64 {
    const NULL_KIND: SqlNullKind = SqlNullKind::Float;
}

impl SqlNullType for bool {
    const NULL_KIND: SqlNullKind = SqlNullKind::Bool;
}

impl SqlNullType for Vec<u8> {
    const NULL_KIND: SqlNullKind = SqlNullKind::Bytes;
}

impl SqlNullType for &[u8] {
    const NULL_KIND: SqlNullKind = SqlNullKind::Bytes;
}

impl<T> SqlNullType for Json<T> {
    const NULL_KIND: SqlNullKind = SqlNullKind::Text;
}

/// Owned scalar value bound onto a `sqlx` query.
#[derive(Debug, Clone, PartialEq)]
pub enum SqlVal {
    Null(SqlNullKind),
    Bool(bool),
    Int32(i32),
    Int(i64),
    Float(f64),
    Text(String),
    Bytes(Vec<u8>),
}

impl SqlVal {
    /// Converts a scalar [`QueryValue`] into a [`SqlVal`]; rejects list variants.
    pub fn try_from_query_value(value: QueryValue) -> Result<Self, QbError> {
        match value {
            QueryValue::Text(s) => Ok(Self::Text(s)),
            QueryValue::Int(n) => Ok(Self::Int(n)),
            QueryValue::Bool(b) => Ok(Self::Bool(b)),
            QueryValue::Null => Ok(Self::Null(SqlNullKind::Text)),
            QueryValue::TextList(_) | QueryValue::IntList(_) => {
                Err(QbError::Codec("list QueryValue cannot be bound as a single SqlVal".into()))
            }
        }
    }
}

/// Converts a Rust value into a [`SqlVal`] matching a column's phantom type `ColType`.
pub trait IntoSqlVal<ColType> {
    fn into_sql_val(self) -> Result<SqlVal, QbError>;
}

impl IntoSqlVal<String> for String {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Text(self))
    }
}

impl IntoSqlVal<String> for &str {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Text(self.to_owned()))
    }
}

impl IntoSqlVal<String> for &String {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Text(self.clone()))
    }
}

impl IntoSqlVal<i64> for i64 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Int(self))
    }
}

impl IntoSqlVal<i64> for &i64 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Int(*self))
    }
}

impl IntoSqlVal<i64> for i32 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Int(i64::from(self)))
    }
}

impl IntoSqlVal<i32> for i32 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Int32(self))
    }
}

impl IntoSqlVal<i32> for &i32 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Int32(*self))
    }
}

impl IntoSqlVal<f64> for f64 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Float(self))
    }
}

impl IntoSqlVal<f64> for &f64 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Float(*self))
    }
}

impl IntoSqlVal<bool> for bool {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Bool(self))
    }
}

impl IntoSqlVal<bool> for &bool {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Bool(*self))
    }
}

impl IntoSqlVal<Vec<u8>> for Vec<u8> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Bytes(self))
    }
}

impl IntoSqlVal<Vec<u8>> for &Vec<u8> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Bytes(self.clone()))
    }
}

impl IntoSqlVal<Vec<u8>> for &[u8] {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Bytes(self.to_vec()))
    }
}

impl<T: Serialize> IntoSqlVal<Json<T>> for Json<T> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        let encoded = serde_json::to_string(&self.0).map_err(|e| QbError::Codec(e.to_string()))?;
        Ok(SqlVal::Text(encoded))
    }
}

impl<T: Serialize> IntoSqlVal<Json<T>> for &Json<T> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        let encoded = serde_json::to_string(&self.0).map_err(|e| QbError::Codec(e.to_string()))?;
        Ok(SqlVal::Text(encoded))
    }
}

impl<T, V> IntoSqlVal<Option<T>> for Option<V>
where
    T: SqlNullType,
    V: IntoSqlVal<T>,
{
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        match self {
            Some(v) => v.into_sql_val(),
            None => Ok(SqlVal::Null(T::NULL_KIND)),
        }
    }
}

impl<T, V> IntoSqlVal<Option<T>> for &Option<V>
where
    T: SqlNullType,
    for<'a> &'a V: IntoSqlVal<T>,
{
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        match self {
            Some(v) => v.into_sql_val(),
            None => Ok(SqlVal::Null(T::NULL_KIND)),
        }
    }
}

/// Binds a slice of [`SqlVal`] onto a `sqlx` SQLite query in positional order.
pub(crate) fn bind_sqlite<'q>(
    mut q: sqlx::query::Query<'q, sqlx::Sqlite, sqlx::sqlite::SqliteArguments>,
    params: &'q [SqlVal],
) -> sqlx::query::Query<'q, sqlx::Sqlite, sqlx::sqlite::SqliteArguments> {
    for val in params {
        q = match val {
            SqlVal::Null(SqlNullKind::Text) => q.bind(Option::<&str>::None),
            SqlVal::Null(SqlNullKind::Int32) => q.bind(Option::<i32>::None),
            SqlVal::Null(SqlNullKind::Int64) => q.bind(Option::<i64>::None),
            SqlVal::Null(SqlNullKind::Float) => q.bind(Option::<f64>::None),
            SqlVal::Null(SqlNullKind::Bool) => q.bind(Option::<bool>::None),
            SqlVal::Null(SqlNullKind::Bytes) => q.bind(Option::<&[u8]>::None),
            SqlVal::Bool(b) => q.bind(*b),
            SqlVal::Int32(n) => q.bind(*n),
            SqlVal::Int(n) => q.bind(*n),
            SqlVal::Float(f) => q.bind(*f),
            SqlVal::Text(s) => q.bind(s.as_str()),
            SqlVal::Bytes(b) => q.bind(b.as_slice()),
        };
    }
    q
}

/// Binds a slice of [`SqlVal`] onto a `sqlx` PostgreSQL query in positional order.
#[cfg(feature = "postgres")]
pub(crate) fn bind_postgres<'q>(
    mut q: sqlx::query::Query<'q, sqlx::Postgres, sqlx::postgres::PgArguments>,
    params: &'q [SqlVal],
) -> sqlx::query::Query<'q, sqlx::Postgres, sqlx::postgres::PgArguments> {
    for val in params {
        q = match val {
            SqlVal::Null(SqlNullKind::Text) => q.bind(Option::<&str>::None),
            SqlVal::Null(SqlNullKind::Int32) => q.bind(Option::<i32>::None),
            SqlVal::Null(SqlNullKind::Int64) => q.bind(Option::<i64>::None),
            SqlVal::Null(SqlNullKind::Float) => q.bind(Option::<f64>::None),
            SqlVal::Null(SqlNullKind::Bool) => q.bind(Option::<bool>::None),
            SqlVal::Null(SqlNullKind::Bytes) => q.bind(Option::<&[u8]>::None),
            SqlVal::Bool(b) => q.bind(*b),
            SqlVal::Int32(n) => q.bind(*n),
            SqlVal::Int(n) => q.bind(*n),
            SqlVal::Float(f) => q.bind(*f),
            SqlVal::Text(s) => q.bind(s.as_str()),
            SqlVal::Bytes(b) => q.bind(b.as_slice()),
        };
    }
    q
}
