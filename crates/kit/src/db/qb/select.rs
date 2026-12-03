//! Laravel-style fluent `TableQuery` builder: filtering, `.when()` / `.when_some()`, ordering, and read terminals.

use std::fmt::Write as _;

use crate::db::engine::DbBackendKind;
use crate::db::query::{Col, CursorPage, OrderSpec, QueryBuildError, escape_like};
use crate::db::schema::MAX_SQL_BIND_PARAMS;

use super::exec::{IntoExec, QbError, run_exec, run_fetch_all, run_fetch_optional};
use super::row::{FromSqlCell, FromSqlRow, TableDef};
use super::value::{IntoSqlVal, SqlVal};
use super::write::{InsertBuilder, RowSetter, UpdateBuilder, UpdateCasBuilder, UpsertBuilder, UpsertSpec};

#[derive(Debug, Clone)]
pub(crate) enum WhereClause {
    Compare { col: &'static str, op: &'static str, val: SqlVal },
    In { col: &'static str, vals: Vec<SqlVal> },
    IsNull { col: &'static str },
    IsNotNull { col: &'static str },
    Like { col: &'static str, pattern: String, escape: bool },
    And(Vec<WhereClause>),
    Or(Vec<WhereClause>),
    Not(Box<WhereClause>),
}

/// Validates a compile-time SQL identifier (`[A-Za-z0-9_]+`).
pub(crate) fn validate_ident(ident: &'static str) -> Result<(), QbError> {
    if ident.is_empty() || !ident.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_') {
        return Err(QbError::Build(QueryBuildError::InvalidIdentifier(ident)));
    }
    Ok(())
}

/// Appends a dialect-appropriate positional bind placeholder (`?` for SQLite, `$N` for PostgreSQL).
pub(crate) fn push_placeholder(sql: &mut String, backend: DbBackendKind, index_1based: usize) {
    match backend {
        DbBackendKind::Sqlite => sql.push('?'),
        DbBackendKind::Postgres => {
            let _ = write!(sql, "${index_1based}");
        }
    }
}

fn render_clause(sql: &mut String, params: &mut Vec<SqlVal>, backend: DbBackendKind, clause: &WhereClause) -> Result<(), QbError> {
    match clause {
        WhereClause::Compare { col, op, val } => {
            validate_ident(col)?;
            params.push(val.clone());
            let _ = write!(sql, "\"{col}\" {op} ");
            push_placeholder(sql, backend, params.len());
        }
        WhereClause::In { col, vals } => {
            validate_ident(col)?;
            if vals.is_empty() {
                sql.push_str("1 = 0");
            } else {
                let _ = write!(sql, "\"{col}\" IN (");
                for (vi, val) in vals.iter().enumerate() {
                    if vi > 0 {
                        sql.push_str(", ");
                    }
                    params.push(val.clone());
                    push_placeholder(sql, backend, params.len());
                }
                sql.push(')');
            }
        }
        WhereClause::IsNull { col } => {
            validate_ident(col)?;
            let _ = write!(sql, "\"{col}\" IS NULL");
        }
        WhereClause::IsNotNull { col } => {
            validate_ident(col)?;
            let _ = write!(sql, "\"{col}\" IS NOT NULL");
        }
        WhereClause::Like { col, pattern, escape } => {
            validate_ident(col)?;
            params.push(SqlVal::Text(pattern.clone()));
            let _ = write!(sql, "\"{col}\" LIKE ");
            push_placeholder(sql, backend, params.len());
            if *escape {
                sql.push_str(" ESCAPE '\\'");
            }
        }
        WhereClause::And(items) => {
            if items.is_empty() {
                sql.push_str("1 = 1");
            } else if items.len() == 1 {
                render_clause(sql, params, backend, &items[0])?;
            } else {
                sql.push('(');
                for (idx, item) in items.iter().enumerate() {
                    if idx > 0 {
                        sql.push_str(" AND ");
                    }
                    render_clause(sql, params, backend, item)?;
                }
                sql.push(')');
            }
        }
        WhereClause::Or(items) => {
            if items.is_empty() {
                sql.push_str("1 = 0");
            } else if items.len() == 1 {
                render_clause(sql, params, backend, &items[0])?;
            } else {
                sql.push('(');
                for (idx, item) in items.iter().enumerate() {
                    if idx > 0 {
                        sql.push_str(" OR ");
                    }
                    render_clause(sql, params, backend, item)?;
                }
                sql.push(')');
            }
        }
        WhereClause::Not(inner) => {
            sql.push_str("NOT (");
            render_clause(sql, params, backend, inner)?;
            sql.push(')');
        }
    }
    Ok(())
}

/// Renders `WHERE ...` from `clauses`, pushing bound parameters into `params`.
pub(crate) fn render_where(sql: &mut String, params: &mut Vec<SqlVal>, backend: DbBackendKind, clauses: &[WhereClause]) -> Result<(), QbError> {
    if clauses.is_empty() {
        return Ok(());
    }
    sql.push_str(" WHERE ");
    for (idx, clause) in clauses.iter().enumerate() {
        if idx > 0 {
            sql.push_str(" AND ");
        }
        render_clause(sql, params, backend, clause)?;
    }
    if params.len() > MAX_SQL_BIND_PARAMS {
        return Err(QbError::Build(QueryBuildError::TooManyBindParams {
            count: params.len(),
            max: MAX_SQL_BIND_PARAMS,
        }));
    }
    Ok(())
}

/// Starts a Laravel-style fluent query targeting `def`.
pub fn table<R: FromSqlRow>(def: TableDef<R>) -> TableQuery<R> {
    TableQuery {
        def,
        distinct: false,
        wheres: Vec::new(),
        orders: Vec::new(),
        limit: None,
        offset: None,
        deferred_err: None,
    }
}

/// Fluent Laravel-style typed query builder bound to a [`TableDef<R>`].
pub struct TableQuery<R> {
    pub(crate) def: TableDef<R>,
    pub(crate) distinct: bool,
    pub(crate) wheres: Vec<WhereClause>,
    pub(crate) orders: Vec<OrderSpec>,
    pub(crate) limit: Option<usize>,
    pub(crate) offset: Option<usize>,
    pub(crate) deferred_err: Option<QbError>,
}

impl<R: FromSqlRow> TableQuery<R> {
    fn push_cmp<T>(mut self, col: Col<T>, op: &'static str, val: impl IntoSqlVal<T>) -> Self {
        if self.deferred_err.is_none() {
            match val.into_sql_val() {
                Ok(v) => self.wheres.push(WhereClause::Compare {
                    col: col.name(),
                    op,
                    val: v,
                }),
                Err(e) => self.deferred_err = Some(e),
            }
        }
        self
    }

    pub fn where_eq<T>(self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        self.push_cmp(col, "=", val)
    }

    pub fn where_ne<T>(self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        self.push_cmp(col, "<>", val)
    }

    pub fn where_gt<T>(self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        self.push_cmp(col, ">", val)
    }

    pub fn where_gte<T>(self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        self.push_cmp(col, ">=", val)
    }

    pub fn where_lt<T>(self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        self.push_cmp(col, "<", val)
    }

    pub fn where_lte<T>(self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        self.push_cmp(col, "<=", val)
    }

    pub fn where_in<T, V>(mut self, col: Col<T>, vals: impl IntoIterator<Item = V>) -> Self
    where
        V: IntoSqlVal<T>,
    {
        if self.deferred_err.is_none() {
            let mut bound = Vec::new();
            for item in vals {
                match item.into_sql_val() {
                    Ok(v) => bound.push(v),
                    Err(e) => {
                        self.deferred_err = Some(e);
                        return self;
                    }
                }
            }
            self.wheres.push(WhereClause::In {
                col: col.name(),
                vals: bound,
            });
        }
        self
    }

    pub fn where_null<T>(mut self, col: Col<T>) -> Self {
        self.wheres.push(WhereClause::IsNull { col: col.name() });
        self
    }

    pub fn where_not_null<T>(mut self, col: Col<T>) -> Self {
        self.wheres.push(WhereClause::IsNotNull { col: col.name() });
        self
    }

    pub fn where_like<T>(mut self, col: Col<T>, pattern: impl Into<String>) -> Self {
        self.wheres.push(WhereClause::Like {
            col: col.name(),
            pattern: pattern.into(),
            escape: false,
        });
        self
    }

    pub fn where_starts_with<T>(mut self, col: Col<T>, prefix: &str) -> Self {
        self.wheres.push(WhereClause::Like {
            col: col.name(),
            pattern: format!("{}%", escape_like(prefix)),
            escape: true,
        });
        self
    }

    /// Groups sub-clauses with logical `OR`: `(a OR b OR ...)`.
    pub fn where_any(mut self, f: impl FnOnce(Self) -> Self) -> Self {
        let sub = f(table(self.def));
        if self.deferred_err.is_none() && sub.deferred_err.is_some() {
            self.deferred_err = sub.deferred_err;
        }
        if !sub.wheres.is_empty() {
            self.wheres.push(WhereClause::Or(sub.wheres));
        }
        self
    }

    /// Groups sub-clauses with logical `AND`: `(a AND b AND ...)`.
    pub fn where_all(mut self, f: impl FnOnce(Self) -> Self) -> Self {
        let sub = f(table(self.def));
        if self.deferred_err.is_none() && sub.deferred_err.is_some() {
            self.deferred_err = sub.deferred_err;
        }
        if !sub.wheres.is_empty() {
            self.wheres.push(WhereClause::And(sub.wheres));
        }
        self
    }

    /// Negates a group of sub-clauses: `NOT (...)`.
    pub fn where_not(mut self, f: impl FnOnce(Self) -> Self) -> Self {
        let sub = f(table(self.def));
        if self.deferred_err.is_none() && sub.deferred_err.is_some() {
            self.deferred_err = sub.deferred_err;
        }
        if !sub.wheres.is_empty() {
            let inner = if sub.wheres.len() == 1 {
                sub.wheres.into_iter().next().unwrap()
            } else {
                WhereClause::And(sub.wheres)
            };
            self.wheres.push(WhereClause::Not(Box::new(inner)));
        }
        self
    }

    /// Emits `SELECT DISTINCT` for read terminals (`get`, `first`, `pluck`, `value`).
    pub fn distinct(mut self) -> Self {
        self.distinct = true;
        self
    }

    /// Conditionally applies `f` when `cond` is `true` (Laravel-style fluent branching).
    pub fn when(self, cond: bool, f: impl FnOnce(Self) -> Self) -> Self {
        if cond { f(self) } else { self }
    }

    /// Conditionally applies `f` when `opt` is `Some(v)` (Laravel-style optional filter chaining).
    pub fn when_some<V>(self, opt: Option<V>, f: impl FnOnce(Self, V) -> Self) -> Self {
        match opt {
            Some(v) => f(self, v),
            None => self,
        }
    }

    pub fn order_asc<T>(mut self, col: Col<T>) -> Self {
        self.orders.push(OrderSpec::asc(col.name()));
        self
    }

    pub fn order_desc<T>(mut self, col: Col<T>) -> Self {
        self.orders.push(OrderSpec::desc(col.name()));
        self
    }

    pub fn limit(mut self, n: usize) -> Self {
        self.limit = Some(n);
        self
    }

    pub fn offset(mut self, n: usize) -> Self {
        self.offset = Some(n);
        self
    }

    pub(crate) fn check_err(&mut self) -> Result<(), QbError> {
        if let Some(err) = self.deferred_err.take() {
            return Err(err);
        }
        Ok(())
    }

    /// Renders `SELECT <cols> FROM <table> ...` for the target backend (exposed for testing & diagnostics).
    pub fn build_select(&self, backend: DbBackendKind, cols: &[&'static str]) -> Result<(String, Vec<SqlVal>), QbError> {
        if cols.is_empty() {
            return Err(QbError::Build(QueryBuildError::EmptySelectColumns));
        }
        validate_ident(self.def.name)?;
        let mut sql = String::from(if self.distinct { "SELECT DISTINCT " } else { "SELECT " });
        for (idx, col) in cols.iter().enumerate() {
            validate_ident(col)?;
            if idx > 0 {
                sql.push_str(", ");
            }
            let _ = write!(sql, "\"{col}\"");
        }
        let _ = write!(sql, " FROM \"{}\"", self.def.name);
        let mut params = Vec::new();
        render_where(&mut sql, &mut params, backend, &self.wheres)?;
        if !self.orders.is_empty() {
            sql.push_str(" ORDER BY ");
            for (idx, spec) in self.orders.iter().enumerate() {
                validate_ident(spec.column)?;
                if idx > 0 {
                    sql.push_str(", ");
                }
                let _ = write!(sql, "\"{}\" {}", spec.column, spec.dir.as_sql());
            }
        }
        if let Some(limit) = self.limit {
            let _ = write!(sql, " LIMIT {limit}");
        }
        if let Some(offset) = self.offset {
            let _ = write!(sql, " OFFSET {offset}");
        }
        Ok((sql, params))
    }

    /// Fetches all matching rows decoded into `Vec<R>`.
    pub async fn get<'a>(mut self, db: impl IntoExec<'a>) -> Result<Vec<R>, QbError> {
        self.check_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build_select(exec.backend(), self.def.columns)?;
        let rows = run_fetch_all(exec, &sql, &params).await?;
        rows.iter().map(R::from_sql_row).collect()
    }

    /// Fetches up to `limit` rows using `limit + 1` overfetching and wraps them in a [`CursorPage<R>`].
    pub async fn fetch_cursor_page<'a>(
        mut self,
        limit: usize,
        cursor_of: impl FnOnce(&R) -> String,
        db: impl IntoExec<'a>,
    ) -> Result<CursorPage<R>, QbError> {
        self.limit = Some(limit.saturating_add(1));
        let rows = self.get(db).await?;
        Ok(CursorPage::from_overfetched(rows, limit, cursor_of))
    }

    /// Fetches the first matching row (`LIMIT 1`), if any.
    pub async fn first<'a>(mut self, db: impl IntoExec<'a>) -> Result<Option<R>, QbError> {
        self.check_err()?;
        self.limit = Some(1);
        let exec = db.into_exec();
        let (sql, params) = self.build_select(exec.backend(), self.def.columns)?;
        let row = run_fetch_optional(exec, &sql, &params).await?;
        row.as_ref().map(R::from_sql_row).transpose()
    }

    /// Fetches the first matching row or returns [`QbError::RowNotFound`].
    pub async fn first_or_not_found<'a>(self, db: impl IntoExec<'a>) -> Result<R, QbError> {
        self.first(db).await?.ok_or(QbError::RowNotFound)
    }

    /// Plucks a single typed column across all matching rows.
    pub async fn pluck<'a, T: FromSqlCell>(mut self, col: Col<T>, db: impl IntoExec<'a>) -> Result<Vec<T>, QbError> {
        self.check_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build_select(exec.backend(), &[col.name()])?;
        let rows = run_fetch_all(exec, &sql, &params).await?;
        rows.iter().map(|r| r.get_index::<T>(0)).collect()
    }

    /// Fetches a single typed column from the first matching row (`LIMIT 1`).
    pub async fn value<'a, T: FromSqlCell>(mut self, col: Col<T>, db: impl IntoExec<'a>) -> Result<Option<T>, QbError> {
        self.check_err()?;
        self.limit = Some(1);
        let exec = db.into_exec();
        let (sql, params) = self.build_select(exec.backend(), &[col.name()])?;
        let row = run_fetch_optional(exec, &sql, &params).await?;
        row.map(|r| r.get_index::<T>(0)).transpose()
    }

    /// Returns `true` if at least one row matches the query.
    pub async fn exists<'a>(mut self, db: impl IntoExec<'a>) -> Result<bool, QbError> {
        self.check_err()?;
        validate_ident(self.def.name)?;
        let exec = db.into_exec();
        let mut sql = format!("SELECT 1 FROM \"{}\"", self.def.name);
        let mut params = Vec::new();
        render_where(&mut sql, &mut params, exec.backend(), &self.wheres)?;
        sql.push_str(" LIMIT 1");
        Ok(run_fetch_optional(exec, &sql, &params).await?.is_some())
    }

    /// Counts matching rows (`SELECT COUNT(*)`).
    pub async fn count<'a>(mut self, db: impl IntoExec<'a>) -> Result<i64, QbError> {
        self.check_err()?;
        validate_ident(self.def.name)?;
        let exec = db.into_exec();
        let mut sql = format!("SELECT COUNT(*) FROM \"{}\"", self.def.name);
        let mut params = Vec::new();
        render_where(&mut sql, &mut params, exec.backend(), &self.wheres)?;
        let row = run_fetch_optional(exec, &sql, &params).await?.ok_or(QbError::RowNotFound)?;
        row.get_index::<i64>(0)
    }

    /// Computes `SELECT MAX("<col>")` over matching rows.
    pub async fn max<'a, T: FromSqlCell>(mut self, col: Col<T>, db: impl IntoExec<'a>) -> Result<Option<T>, QbError>
    where
        Option<T>: FromSqlCell,
    {
        self.check_err()?;
        validate_ident(self.def.name)?;
        validate_ident(col.name())?;
        let exec = db.into_exec();
        let mut sql = format!("SELECT MAX(\"{}\") FROM \"{}\"", col.name(), self.def.name);
        let mut params = Vec::new();
        render_where(&mut sql, &mut params, exec.backend(), &self.wheres)?;
        let row = run_fetch_optional(exec, &sql, &params).await?;
        match row {
            Some(r) => r.get_index::<Option<T>>(0),
            None => Ok(None),
        }
    }

    /// Deletes matching rows and returns `rows_affected`.
    pub async fn delete<'a>(mut self, db: impl IntoExec<'a>) -> Result<u64, QbError> {
        self.check_err()?;
        if !self.orders.is_empty() || self.limit.is_some() || self.offset.is_some() {
            return Err(QbError::Build(QueryBuildError::UnsupportedClauseForDelete));
        }
        validate_ident(self.def.name)?;
        let exec = db.into_exec();
        let mut sql = format!("DELETE FROM \"{}\"", self.def.name);
        let mut params = Vec::new();
        render_where(&mut sql, &mut params, exec.backend(), &self.wheres)?;
        run_exec(exec, &sql, &params).await
    }

    /// Starts an `INSERT INTO <table>` statement.
    pub fn insert(self, build: impl FnOnce(RowSetter) -> RowSetter) -> InsertBuilder<R> {
        InsertBuilder::new(self.def, build(RowSetter::new()))
    }

    /// Batch-inserts all `items`, automatically chunking rows to respect [`MAX_SQL_BIND_PARAMS`] (`900`).
    pub async fn insert_all<'a, T>(
        self,
        items: &[T],
        build: impl Fn(RowSetter, &T) -> RowSetter,
        db: impl IntoExec<'a>,
    ) -> Result<u64, QbError> {
        super::write::exec_insert_all(self.def, items, build, db).await
    }

    /// Batch-upserts all `items` with `ON CONFLICT`, automatically chunking rows to respect [`MAX_SQL_BIND_PARAMS`] (`900`).
    pub async fn insert_all_on_conflict<'a, T>(
        self,
        items: &[T],
        conflict_cols: &[&'static str],
        build_row: impl Fn(RowSetter, &T) -> RowSetter,
        build_conflict: impl FnOnce(UpsertSpec) -> UpsertSpec,
        db: impl IntoExec<'a>,
    ) -> Result<u64, QbError> {
        super::write::exec_insert_all_on_conflict(self.def, items, conflict_cols, build_row, build_conflict, db).await
    }

    /// Starts an `INSERT ... ON CONFLICT (...) DO UPDATE SET ...` statement.
    pub fn upsert(
        self,
        conflict_cols: &[&'static str],
        build_row: impl FnOnce(RowSetter) -> RowSetter,
        build_conflict: impl FnOnce(UpsertSpec) -> UpsertSpec,
    ) -> UpsertBuilder<R> {
        UpsertBuilder::new(self.def, conflict_cols.to_vec(), build_row(RowSetter::new()), build_conflict(UpsertSpec::new()))
    }

    /// Starts an `UPDATE <table> SET ... WHERE ...` statement inheriting this query's `WHERE` clauses.
    pub fn update(self, build: impl FnOnce(RowSetter) -> RowSetter) -> UpdateBuilder<R> {
        UpdateBuilder::new(self, build(RowSetter::new()))
    }

    /// Starts an optimistic-lock CAS update (`WHERE <rev_col> = expected`, `SET <rev_col> = expected + 1`).
    pub fn update_cas(self, rev_col: Col<i64>, expected: i64, build: impl FnOnce(RowSetter) -> RowSetter) -> UpdateCasBuilder<R> {
        UpdateCasBuilder::new(self, rev_col, expected, build(RowSetter::new()))
    }
}

pub(crate) fn push_returning_cols(sql: &mut String, cols: &[&'static str]) -> Result<(), QbError> {
    sql.push_str(" RETURNING ");
    for (idx, col) in cols.iter().enumerate() {
        validate_ident(col)?;
        if idx > 0 {
            sql.push_str(", ");
        }
        let _ = write!(sql, "\"{col}\"");
    }
    Ok(())
}
