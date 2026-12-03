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

        impl $crate::db::qb::FromSqlRow for $row_name {
            fn from_sql_row(row: &$crate::db::qb::SqlRow) -> ::std::result::Result<Self, $crate::db::qb::QbError> {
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
            pub const TABLE: $crate::db::qb::TableDef<$row_name> =
                $crate::db::qb::TableDef::new($table_name, COLUMNS);

            $( pub const $col: $crate::db::Col<$ty> = $crate::db::Col::new($crate::sql_table!(@col_name $col $($sql_name)?)); )+
        }
    };
}

/// Zero-proc-macro string-backed SQL enum: implements `as_str`, `from_str_db`,
/// [`FromSqlCell`] (for `T` and `Option<T>`), [`IntoSqlVal`](crate::db::qb::IntoSqlVal) (for `T` and `&T`),
/// [`SqlNullType`](crate::db::qb::SqlNullType) (`Text`), and optional bidirectional `From<Domain>`.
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
            $vis fn from_str_db(raw: &str) -> ::std::result::Result<Self, $crate::db::qb::QbError> {
                match raw {
                    $($str => ::std::result::Result::Ok(Self::$Variant),)+
                    other => ::std::result::Result::Err($crate::db::qb::QbError::Codec(
                        ::std::format!("invalid {} value: `{other}`", stringify!($Db)),
                    )),
                }
            }
        }

        impl $crate::db::qb::SqlNullType for $Db {
            const NULL_KIND: $crate::db::qb::SqlNullKind = $crate::db::qb::SqlNullKind::Text;
        }

        impl $crate::db::qb::IntoSqlVal<$Db> for $Db {
            fn into_sql_val(self) -> ::std::result::Result<$crate::db::qb::SqlVal, $crate::db::qb::QbError> {
                ::std::result::Result::Ok($crate::db::qb::SqlVal::Text(self.as_str().to_owned()))
            }
        }

        impl $crate::db::qb::IntoSqlVal<$Db> for &$Db {
            fn into_sql_val(self) -> ::std::result::Result<$crate::db::qb::SqlVal, $crate::db::qb::QbError> {
                ::std::result::Result::Ok($crate::db::qb::SqlVal::Text(self.as_str().to_owned()))
            }
        }

        impl $crate::db::query::ColValue<$Db> for $Db {
            fn into_query_value(self) -> $crate::db::query::QueryValue {
                $crate::db::query::QueryValue::Text(self.as_str().to_owned())
            }
        }

        impl $crate::db::query::ColValue<$Db> for &$Db {
            fn into_query_value(self) -> $crate::db::query::QueryValue {
                $crate::db::query::QueryValue::Text(self.as_str().to_owned())
            }
        }

        impl $crate::db::qb::FromSqlCell for $Db {
            fn from_sql_col(row: &$crate::db::qb::SqlRow, col: &'static str) -> ::std::result::Result<Self, $crate::db::qb::QbError> {
                let raw = <::std::string::String as $crate::db::qb::FromSqlCell>::from_sql_col(row, col)?;
                Self::from_str_db(&raw)
            }

            fn from_sql_index(row: &$crate::db::qb::SqlRow, index: usize) -> ::std::result::Result<Self, $crate::db::qb::QbError> {
                let raw = <::std::string::String as $crate::db::qb::FromSqlCell>::from_sql_index(row, index)?;
                Self::from_str_db(&raw)
            }
        }

        impl $crate::db::qb::FromSqlCell for ::std::option::Option<$Db> {
            fn from_sql_col(row: &$crate::db::qb::SqlRow, col: &'static str) -> ::std::result::Result<Self, $crate::db::qb::QbError> {
                let raw = <::std::option::Option<::std::string::String> as $crate::db::qb::FromSqlCell>::from_sql_col(row, col)?;
                raw.as_deref().map($Db::from_str_db).transpose()
            }

            fn from_sql_index(row: &$crate::db::qb::SqlRow, index: usize) -> ::std::result::Result<Self, $crate::db::qb::QbError> {
                let raw = <::std::option::Option<::std::string::String> as $crate::db::qb::FromSqlCell>::from_sql_index(row, index)?;
                raw.as_deref().map($Db::from_str_db).transpose()
            }
        }
    };
}
