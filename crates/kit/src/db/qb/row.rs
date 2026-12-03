//! Backend-agnostic row decoding (`SqlRow`, `FromSqlCell`, `FromSqlRow`),
//! typed table descriptor (`TableDef`), and zero-proc-macro [`sql_table!`] macro.

use std::marker::PhantomData;

use serde::de::DeserializeOwned;
use sqlx::Row as _;

use super::exec::QbError;
use super::value::Json;

/// Opaque dual-backend row wrapper so downstream crates decode typed rows without depending on `sqlx`.
pub struct SqlRow {
    inner: SqlRowInner,
}

enum SqlRowInner {
    Sqlite(sqlx::sqlite::SqliteRow),
    #[cfg(feature = "postgres")]
    Postgres(sqlx::postgres::PgRow),
}

impl SqlRow {
    pub(crate) fn from_sqlite(row: sqlx::sqlite::SqliteRow) -> Self {
        Self {
            inner: SqlRowInner::Sqlite(row),
        }
    }

    #[cfg(feature = "postgres")]
    pub(crate) fn from_postgres(row: sqlx::postgres::PgRow) -> Self {
        Self {
            inner: SqlRowInner::Postgres(row),
        }
    }

    /// Decodes a named column into `T`.
    pub fn get<T: FromSqlCell>(&self, col: &'static str) -> Result<T, QbError> {
        T::from_sql_col(self, col)
    }

    /// Decodes the 0-indexed column into `T` (used by scalar/aggregate queries).
    pub fn get_index<T: FromSqlCell>(&self, index: usize) -> Result<T, QbError> {
        T::from_sql_index(self, index)
    }
}

/// Decodes a single typed cell from a [`SqlRow`] by column name or positional index.
pub trait FromSqlCell: Sized {
    fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError>;
    fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError>;
}

macro_rules! impl_scalar_cell {
    ($($ty:ty),+ $(,)?) => {
        $(
            impl FromSqlCell for $ty {
                fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError> {
                    match &row.inner {
                        SqlRowInner::Sqlite(r) => r.try_get::<$ty, _>(col).map_err(QbError::Sqlx),
                        #[cfg(feature = "postgres")]
                        SqlRowInner::Postgres(r) => r.try_get::<$ty, _>(col).map_err(QbError::Sqlx),
                    }
                }

                fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError> {
                    match &row.inner {
                        SqlRowInner::Sqlite(r) => r.try_get::<$ty, _>(index).map_err(QbError::Sqlx),
                        #[cfg(feature = "postgres")]
                        SqlRowInner::Postgres(r) => r.try_get::<$ty, _>(index).map_err(QbError::Sqlx),
                    }
                }
            }

            impl FromSqlCell for Option<$ty> {
                fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError> {
                    match &row.inner {
                        SqlRowInner::Sqlite(r) => r.try_get::<Option<$ty>, _>(col).map_err(QbError::Sqlx),
                        #[cfg(feature = "postgres")]
                        SqlRowInner::Postgres(r) => r.try_get::<Option<$ty>, _>(col).map_err(QbError::Sqlx),
                    }
                }

                fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError> {
                    match &row.inner {
                        SqlRowInner::Sqlite(r) => r.try_get::<Option<$ty>, _>(index).map_err(QbError::Sqlx),
                        #[cfg(feature = "postgres")]
                        SqlRowInner::Postgres(r) => r.try_get::<Option<$ty>, _>(index).map_err(QbError::Sqlx),
                    }
                }
            }
        )+
    };
}

impl_scalar_cell!(i64, i32, f64, bool, String, Vec<u8>);

impl<T: DeserializeOwned> FromSqlCell for Json<T> {
    fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError> {
        let raw = String::from_sql_col(row, col)?;
        let decoded = serde_json::from_str(&raw).map_err(|e| QbError::Codec(format!("column `{col}` json: {e}")))?;
        Ok(Json(decoded))
    }

    fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError> {
        let raw = String::from_sql_index(row, index)?;
        let decoded = serde_json::from_str(&raw).map_err(|e| QbError::Codec(format!("column #{index} json: {e}")))?;
        Ok(Json(decoded))
    }
}

impl<T: DeserializeOwned> FromSqlCell for Option<Json<T>> {
    fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError> {
        let raw = Option::<String>::from_sql_col(row, col)?;
        raw.map(|s| serde_json::from_str(&s).map(Json).map_err(|e| QbError::Codec(format!("column `{col}` json: {e}"))))
            .transpose()
    }

    fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError> {
        let raw = Option::<String>::from_sql_index(row, index)?;
        raw.map(|s| serde_json::from_str(&s).map(Json).map_err(|e| QbError::Codec(format!("column #{index} json: {e}"))))
            .transpose()
    }
}

/// Decodes a complete typed row struct from a [`SqlRow`].
pub trait FromSqlRow: Sized {
    fn from_sql_row(row: &SqlRow) -> Result<Self, QbError>;
}

/// Compile-time table metadata pairing a SQL table name, column list, and typed row decoder.
#[derive(Debug)]
pub struct TableDef<R> {
    pub name: &'static str,
    pub columns: &'static [&'static str],
    _row: PhantomData<fn() -> R>,
}

impl<R> Copy for TableDef<R> {}

impl<R> Clone for TableDef<R> {
    fn clone(&self) -> Self {
        *self
    }
}

impl<R> TableDef<R> {
    pub const fn new(name: &'static str, columns: &'static [&'static str]) -> Self {
        Self {
            name,
            columns,
            _row: PhantomData,
        }
    }
}

/// Zero-proc-macro declarative table schema: defines a typed `Row` struct implementing
/// [`FromSqlRow`] plus a companion module holding `TABLE`, `COLUMNS`, and typed [`crate::db::Col`] tokens.
#[macro_export]
macro_rules! sql_table {
    (
        $vis:vis $mod_name:ident ($table_name:literal) -> $row_name:ident {
            $( $fvis:vis $col:ident : $ty:ty ),+ $(,)?
        }
    ) => {
        #[derive(Debug, Clone, PartialEq)]
        $vis struct $row_name {
            $( $fvis $col : $ty, )+
        }

        impl $crate::db::qb::FromSqlRow for $row_name {
            fn from_sql_row(row: &$crate::db::qb::SqlRow) -> ::std::result::Result<Self, $crate::db::qb::QbError> {
                Ok(Self {
                    $( $col: row.get::<$ty>(stringify!($col))?, )+
                })
            }
        }

        #[allow(non_upper_case_globals, unused_imports, dead_code)]
        $vis mod $mod_name {
            use super::*;

            pub const NAME: &'static str = $table_name;
            pub const COLUMNS: &'static [&'static str] = &[ $( stringify!($col), )+ ];
            pub const TABLE: $crate::db::qb::TableDef<$row_name> =
                $crate::db::qb::TableDef::new($table_name, COLUMNS);

            $( pub const $col: $crate::db::Col<$ty> = $crate::db::Col::new(stringify!($col)); )+
        }
    };
}
