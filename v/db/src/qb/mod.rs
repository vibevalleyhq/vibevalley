//! Laravel-style fluent, compile-time typed SQL query builder over `sqlx` (SQLite + PostgreSQL).

mod exec;
mod row;
mod select;
#[cfg(test)]
mod tests;
mod value;
mod write;

pub use exec::{
    ExecRef, IntoExec, QbError, RawQuery, SharedTx, SqlTx, exec_raw_sql, exec_sql, fetch_all_sql, fetch_built_sql, fetch_optional_sql, query_all,
    query_optional, query_scalar, query_scalar_params,
};
pub use row::{FromSqlCell, FromSqlRow, FromSqlValue, SqlRow, TableDef};
pub use select::{TableQuery, table};
pub use value::{IntoSqlVal, Json, SqlNullKind, SqlNullType, SqlVal};
pub use write::{InsertBuilder, RowSetter, UpdateBuilder, UpdateCasBuilder, UpsertBuilder, UpsertSpec};
