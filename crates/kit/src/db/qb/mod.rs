//! Laravel-style fluent, compile-time typed SQL query builder over `sqlx` (SQLite + PostgreSQL).

mod exec;
mod row;
mod select;
#[cfg(test)]
mod tests;
mod value;
mod write;

pub use exec::{ExecRef, IntoExec, QbError, SqlTx, exec_raw_sql, query_scalar};
pub use row::{FromSqlCell, FromSqlRow, SqlRow, TableDef};
pub use select::{TableQuery, table};
pub use value::{IntoSqlVal, Json, SqlVal};
pub use write::{InsertBuilder, RowSetter, UpdateBuilder, UpdateCasBuilder, UpsertBuilder, UpsertSpec};
