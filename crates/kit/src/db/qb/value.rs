//! Typed SQL bind values and JSON column wrapper for [`crate::db::qb`].

use serde::Serialize;

use super::exec::QbError;

/// Typed JSON column wrapper: serializes via `serde_json` on bind and deserializes on decode.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Json<T>(pub T);

impl<T> Json<T> {
    pub fn into_inner(self) -> T {
        self.0
    }
}

/// Owned scalar value bound onto a `sqlx` query.
#[derive(Debug, Clone, PartialEq)]
pub enum SqlVal {
    Null,
    Bool(bool),
    Int(i64),
    Float(f64),
    Text(String),
    Bytes(Vec<u8>),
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

impl IntoSqlVal<i64> for i32 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Int(i64::from(self)))
    }
}

impl IntoSqlVal<i32> for i32 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Int(i64::from(self)))
    }
}

impl IntoSqlVal<f64> for f64 {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Float(self))
    }
}

impl IntoSqlVal<bool> for bool {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Bool(self))
    }
}

impl IntoSqlVal<Vec<u8>> for Vec<u8> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        Ok(SqlVal::Bytes(self))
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
    V: IntoSqlVal<T>,
{
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        match self {
            Some(v) => v.into_sql_val(),
            None => Ok(SqlVal::Null),
        }
    }
}

impl<T, V> IntoSqlVal<Option<T>> for &Option<V>
where
    for<'a> &'a V: IntoSqlVal<T>,
{
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        match self {
            Some(v) => v.into_sql_val(),
            None => Ok(SqlVal::Null),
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
            SqlVal::Null => q.bind(Option::<String>::None),
            SqlVal::Bool(b) => q.bind(*b),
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
            SqlVal::Null => q.bind(Option::<String>::None),
            SqlVal::Bool(b) => q.bind(*b),
            SqlVal::Int(n) => q.bind(*n),
            SqlVal::Float(f) => q.bind(*f),
            SqlVal::Text(s) => q.bind(s.as_str()),
            SqlVal::Bytes(b) => q.bind(b.as_slice()),
        };
    }
    q
}
