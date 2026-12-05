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

/// Decodes a single non-null or nullable typed value from a [`SqlRow`].
///
/// Downstream crates implement this trait for custom column types (e.g. enums, JSON wrappers);
/// blanket [`FromSqlCell`] impls automatically provide both `T` and `Option<T>` decoding
/// without tripping Rust's orphan rule.
pub trait FromSqlValue: Sized {
    fn from_sql_col_opt(row: &SqlRow, col: &'static str) -> Result<Option<Self>, QbError>;
    fn from_sql_index_opt(row: &SqlRow, index: usize) -> Result<Option<Self>, QbError>;
}

/// Decodes a single typed cell from a [`SqlRow`] by column name or positional index.
pub trait FromSqlCell: Sized {
    fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError>;
    fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError>;
}

impl<T: FromSqlValue> FromSqlCell for T {
    fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError> {
        T::from_sql_col_opt(row, col)?.ok_or_else(|| QbError::Codec(format!("unexpected NULL in column `{col}`")))
    }

    fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError> {
        T::from_sql_index_opt(row, index)?.ok_or_else(|| QbError::Codec(format!("unexpected NULL in column #{index}")))
    }
}

impl<T: FromSqlValue> FromSqlCell for Option<T> {
    fn from_sql_col(row: &SqlRow, col: &'static str) -> Result<Self, QbError> {
        T::from_sql_col_opt(row, col)
    }

    fn from_sql_index(row: &SqlRow, index: usize) -> Result<Self, QbError> {
        T::from_sql_index_opt(row, index)
    }
}

macro_rules! impl_scalar_cell {
    ($($ty:ty),+ $(,)?) => {
        $(
            impl FromSqlValue for $ty {
                fn from_sql_col_opt(row: &SqlRow, col: &'static str) -> Result<Option<Self>, QbError> {
                    match &row.inner {
                        SqlRowInner::Sqlite(r) => r.try_get::<Option<$ty>, _>(col).map_err(QbError::Sqlx),
                        #[cfg(feature = "postgres")]
                        SqlRowInner::Postgres(r) => r.try_get::<Option<$ty>, _>(col).map_err(QbError::Sqlx),
                    }
                }

                fn from_sql_index_opt(row: &SqlRow, index: usize) -> Result<Option<Self>, QbError> {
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

impl<T: DeserializeOwned> FromSqlValue for Json<T> {
    fn from_sql_col_opt(row: &SqlRow, col: &'static str) -> Result<Option<Self>, QbError> {
        let raw = String::from_sql_col_opt(row, col)?;
        raw.map(|s| {
            serde_json::from_str(&s).map(Json).map_err(|err| {
                tracing::error!(column = col, type_name = std::any::type_name::<T>(), error = %err, "failed to decode Json SQL column");
                QbError::Codec(format!("failed to decode JSON column `{col}`: {err}"))
            })
        })
        .transpose()
    }

    fn from_sql_index_opt(row: &SqlRow, index: usize) -> Result<Option<Self>, QbError> {
        let raw = String::from_sql_index_opt(row, index)?;
        raw.map(|s| {
            serde_json::from_str(&s).map(Json).map_err(|err| {
                tracing::error!(column_index = index, type_name = std::any::type_name::<T>(), error = %err, "failed to decode Json SQL column");
                QbError::Codec(format!("failed to decode JSON column #{index}: {err}"))
            })
        })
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
/// [`FromSqlRow`] plus a companion module holding `TABLE`, `COLUMNS`, and typed [`crate::Col`] tokens.
/// Supports optional SQL column renames via `pub field as "sql_col": Ty`.
#[macro_export]
macro_rules! sql_table {
    (@col_name $col:ident) => { stringify!($col) };
    (@col_name $col:ident $sql_name:literal) => { $sql_name };
    (
        $vis:vis $mod_name:ident ($table_name:literal) -> $row_name:ident {
            $( $fvis:vis $col:ident $(as $sql_name:literal)? : $ty:ty ),+ $(,)?
        }
    ) => {
        #[derive(Debug, Clone, PartialEq)]
        $vis struct $row_name {
            $( $fvis $col : $ty, )+
        }

        impl $crate::qb::FromSqlRow for $row_name {
            fn from_sql_row(row: &$crate::qb::SqlRow) -> ::std::result::Result<Self, $crate::qb::QbError> {
                Ok(Self {
                    $( $col: row.get::<$ty>($crate::sql_table!(@col_name $col $($sql_name)?))?, )+
                })
            }
        }

        #[allow(non_upper_case_globals, unused_imports, dead_code)]
        $vis mod $mod_name {
            use super::*;

            pub const NAME: &'static str = $table_name;
            pub const COLUMNS: &'static [&'static str] = &[ $( $crate::sql_table!(@col_name $col $($sql_name)?), )+ ];
            pub const TABLE: $crate::qb::TableDef<$row_name> =
                $crate::qb::TableDef::new($table_name, COLUMNS);

            $( pub const $col: $crate::Col<$ty> = $crate::Col::new($crate::sql_table!(@col_name $col $($sql_name)?)); )+
        }
    };
}

/// Zero-proc-macro string-backed SQL enum: implements `as_str`, `from_str_db`,
/// [`FromSqlCell`] (for `T` and `Option<T>`), [`IntoSqlVal`](crate::qb::IntoSqlVal) (for `T` and `&T`),
/// [`SqlNullType`](crate::qb::SqlNullType) (`Text`), and optional bidirectional `From<Domain>`.
#[macro_export]
macro_rules! sql_enum {
    (
        $(#[$meta:meta])*
        $vis:vis enum $Db:ident <=> $Domain:ty {
            $($Variant:ident = $str:literal),+ $(,)?
        }
    ) => {
        $crate::sql_enum! {
            $(#[$meta])*
            $vis enum $Db {
                $($Variant = $str),+
            }
        }

        impl ::std::convert::From<$Domain> for $Db {
            fn from(value: $Domain) -> Self {
                match value {
                    $(<$Domain>::$Variant => Self::$Variant,)+
                }
            }
        }

        impl ::std::convert::From<$Db> for $Domain {
            fn from(value: $Db) -> Self {
                match value {
                    $($Db::$Variant => <$Domain>::$Variant,)+
                }
            }
        }
    };
    (
        $(#[$meta:meta])*
        $vis:vis enum $Db:ident {
            $($Variant:ident = $str:literal),+ $(,)?
        }
    ) => {
        $(#[$meta])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
        $vis enum $Db {
            $($Variant,)+
        }

        impl $Db {
            #[allow(dead_code)]
            $vis const fn as_str(self) -> &'static str {
                match self {
                    $(Self::$Variant => $str,)+
                }
            }

            #[allow(dead_code)]
            $vis fn from_str_db(raw: &str) -> ::std::result::Result<Self, $crate::qb::QbError> {
                match raw {
                    $($str => ::std::result::Result::Ok(Self::$Variant),)+
                    other => ::std::result::Result::Err($crate::qb::QbError::Codec(
                        ::std::format!("invalid {} value: `{other}`", stringify!($Db)),
                    )),
                }
            }
        }

        impl $crate::qb::SqlNullType for $Db {
            const NULL_KIND: $crate::qb::SqlNullKind = $crate::qb::SqlNullKind::Text;
        }

        impl $crate::qb::IntoSqlVal<$Db> for $Db {
            fn into_sql_val(self) -> ::std::result::Result<$crate::qb::SqlVal, $crate::qb::QbError> {
                ::std::result::Result::Ok($crate::qb::SqlVal::Text(self.as_str().to_owned()))
            }
        }

        impl $crate::qb::IntoSqlVal<$Db> for &$Db {
            fn into_sql_val(self) -> ::std::result::Result<$crate::qb::SqlVal, $crate::qb::QbError> {
                ::std::result::Result::Ok($crate::qb::SqlVal::Text(self.as_str().to_owned()))
            }
        }

        impl $crate::query::ColValue<$Db> for $Db {
            fn into_query_value(self) -> $crate::query::QueryValue {
                $crate::query::QueryValue::Text(self.as_str().to_owned())
            }
        }

        impl $crate::query::ColValue<$Db> for &$Db {
            fn into_query_value(self) -> $crate::query::QueryValue {
                $crate::query::QueryValue::Text(self.as_str().to_owned())
            }
        }

        impl $crate::qb::FromSqlValue for $Db {
            fn from_sql_col_opt(
                row: &$crate::qb::SqlRow,
                col: &'static str,
            ) -> ::std::result::Result<::std::option::Option<Self>, $crate::qb::QbError> {
                let raw = <::std::string::String as $crate::qb::FromSqlValue>::from_sql_col_opt(row, col)?;
                raw.as_deref().map($Db::from_str_db).transpose()
            }

            fn from_sql_index_opt(
                row: &$crate::qb::SqlRow,
                index: usize,
            ) -> ::std::result::Result<::std::option::Option<Self>, $crate::qb::QbError> {
                let raw = <::std::string::String as $crate::qb::FromSqlValue>::from_sql_index_opt(row, index)?;
                raw.as_deref().map($Db::from_str_db).transpose()
            }
        }
    };
}
