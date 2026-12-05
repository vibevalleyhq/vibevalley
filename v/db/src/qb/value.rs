//! Typed SQL bind values and JSON column wrapper for [`crate::qb`].

use std::ops::{Deref, DerefMut};

use serde::{Deserialize, Serialize};

use crate::query::QueryValue;

use super::exec::QbError;

/// Typed JSON column wrapper: serializes via `serde_json` on bind and deserializes on decode.
#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(transparent)]
pub struct Json<T>(pub T);

impl<T> Json<T> {
    pub fn into_inner(self) -> T {
        self.0
    }
}

impl<T> From<T> for Json<T> {
    fn from(value: T) -> Self {
        Self(value)
    }
}

impl<T> Deref for Json<T> {
    type Target = T;

    fn deref(&self) -> &Self::Target {
        &self.0
    }
}

impl<T> DerefMut for Json<T> {
    fn deref_mut(&mut self) -> &mut Self::Target {
        &mut self.0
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

macro_rules! impl_sql_null_type {
    ($($ty:ty => $kind:ident),+ $(,)?) => {
        $(impl SqlNullType for $ty { const NULL_KIND: SqlNullKind = SqlNullKind::$kind; })+
    };
}

impl_sql_null_type!(
    String => Text, &str => Text, i32 => Int32, i64 => Int64,
    f64 => Float, bool => Bool, Vec<u8> => Bytes, &[u8] => Bytes,
);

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
            QueryValue::TextList(_) | QueryValue::IntList(_) => Err(QbError::Codec("list QueryValue cannot be bound as a single SqlVal".into())),
        }
    }
}

/// Converts a Rust value into a [`SqlVal`] matching a column's phantom type `ColType`.
pub trait IntoSqlVal<ColType> {
    fn into_sql_val(self) -> Result<SqlVal, QbError>;
}

macro_rules! impl_into_sql_val {
    ($(($col:ty, $src:ty) => |$v:ident| $expr:expr),+ $(,)?) => {
        $(impl IntoSqlVal<$col> for $src {
            fn into_sql_val(self) -> Result<SqlVal, QbError> { let $v = self; Ok($expr) }
        })+
    };
}

impl_into_sql_val!(
    (String, String) => |v| SqlVal::Text(v),
    (String, &str) => |v| SqlVal::Text(v.to_owned()),
    (String, &String) => |v| SqlVal::Text(v.clone()),
    (i64, i64) => |v| SqlVal::Int(v),
    (i64, &i64) => |v| SqlVal::Int(*v),
    (i64, i32) => |v| SqlVal::Int(i64::from(v)),
    (i32, i32) => |v| SqlVal::Int32(v),
    (i32, &i32) => |v| SqlVal::Int32(*v),
    (f64, f64) => |v| SqlVal::Float(v),
    (f64, &f64) => |v| SqlVal::Float(*v),
    (bool, bool) => |v| SqlVal::Bool(v),
    (bool, &bool) => |v| SqlVal::Bool(*v),
    (Vec<u8>, Vec<u8>) => |v| SqlVal::Bytes(v),
    (Vec<u8>, &Vec<u8>) => |v| SqlVal::Bytes(v.clone()),
    (Vec<u8>, &[u8]) => |v| SqlVal::Bytes(v.to_vec()),
);

impl<T: Serialize> IntoSqlVal<Json<T>> for Json<T> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        (&self).into_sql_val()
    }
}

impl<T: Serialize> IntoSqlVal<Json<T>> for &Json<T> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        let encoded = serde_json::to_string(&self.0).map_err(|err| {
            tracing::error!(error = %err, type_name = std::any::type_name::<T>(), "failed to serialize Json SQL column");
            QbError::Codec(err.to_string())
        })?;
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
