//! Fluent write builders for [`TableQuery`]: `INSERT`, chunked `insert_all`, `UPSERT`, `UPDATE`, and `UPDATE CAS`.

use std::fmt::Write as _;

use crate::db::engine::DbBackendKind;
use crate::db::query::{Col, QueryBuildError};
use crate::db::schema::MAX_SQL_BIND_PARAMS;

use super::exec::{IntoExec, QbError, run_exec, run_fetch_all, run_fetch_optional};
use super::row::{FromSqlRow, TableDef};
use super::select::{TableQuery, WhereClause, push_placeholder, push_returning_cols, render_where, validate_ident};
use super::value::{IntoSqlVal, SqlVal};

#[derive(Debug, Clone)]
pub(crate) enum SetOp {
    Value { col: &'static str, val: SqlVal },
    Increment { col: &'static str, delta: i64 },
    Column { col: &'static str, src: &'static str },
}

/// Fluent column-assignment collector used by `insert`, `insert_all`, `upsert`, `update`, and `update_cas`.
#[derive(Debug, Default)]
pub struct RowSetter {
    pub(crate) ops: Vec<SetOp>,
    pub(crate) err: Option<QbError>,
}

impl RowSetter {
    pub(crate) fn new() -> Self {
        Self::default()
    }

    pub fn set<T>(mut self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        if self.err.is_none() {
            match val.into_sql_val() {
                Ok(v) => self.ops.push(SetOp::Value { col: col.name(), val: v }),
                Err(e) => self.err = Some(e),
            }
        }
        self
    }

    /// Emits `"col" = "col" + delta` (valid in `UPDATE` statements).
    pub fn increment(mut self, col: Col<i64>, delta: i64) -> Self {
        self.ops.push(SetOp::Increment { col: col.name(), delta });
        self
    }

    /// Emits `"dst" = "src"` (valid in `UPDATE` statements).
    pub fn set_col<T>(mut self, dst: Col<T>, src: Col<T>) -> Self {
        self.ops.push(SetOp::Column {
            col: dst.name(),
            src: src.name(),
        });
        self
    }

    pub fn when(self, cond: bool, f: impl FnOnce(Self) -> Self) -> Self {
        if cond { f(self) } else { self }
    }

    pub fn when_some<V>(self, opt: Option<V>, f: impl FnOnce(Self, V) -> Self) -> Self {
        match opt {
            Some(v) => f(self, v),
            None => self,
        }
    }

    fn take_err(&mut self) -> Result<(), QbError> {
        if let Some(err) = self.err.take() {
            return Err(err);
        }
        Ok(())
    }
}

/// Builder for `INSERT INTO <table> (...) VALUES (...) [RETURNING ...]`.
pub struct InsertBuilder<R> {
    def: TableDef<R>,
    setter: RowSetter,
}

impl<R: FromSqlRow> InsertBuilder<R> {
    pub(crate) fn new(def: TableDef<R>, setter: RowSetter) -> Self {
        Self { def, setter }
    }

    pub fn build(&self, backend: DbBackendKind, returning: bool) -> Result<(String, Vec<SqlVal>), QbError> {
        validate_ident(self.def.name)?;
        let mut cols = Vec::with_capacity(self.setter.ops.len());
        let mut params = Vec::with_capacity(self.setter.ops.len());
        for op in &self.setter.ops {
            let SetOp::Value { col, val } = op else {
                return Err(QbError::Codec("only set() is valid inside INSERT".into()));
            };
            validate_ident(col)?;
            cols.push(*col);
            params.push(val.clone());
        }
        if cols.is_empty() {
            return Err(QbError::Codec("INSERT requires at least one column".into()));
        }
        let mut sql = format!("INSERT INTO \"{}\" (", self.def.name);
        for (i, col) in cols.iter().enumerate() {
            if i > 0 {
                sql.push_str(", ");
            }
            let _ = write!(sql, "\"{col}\"");
        }
        sql.push_str(") VALUES (");
        for i in 0..params.len() {
            if i > 0 {
                sql.push_str(", ");
            }
            push_placeholder(&mut sql, backend, i + 1);
        }
        sql.push(')');
        if returning {
            push_returning_cols(&mut sql, self.def.columns)?;
        }
        Ok((sql, params))
    }

    pub async fn exec<'a>(mut self, db: impl IntoExec<'a>) -> Result<u64, QbError> {
        self.setter.take_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build(exec.backend(), false)?;
        run_exec(exec, &sql, &params).await
    }

    /// Executes `INSERT ... RETURNING <all table columns>` and decodes the inserted row.
    pub async fn returning_one<'a>(mut self, db: impl IntoExec<'a>) -> Result<R, QbError> {
        self.setter.take_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build(exec.backend(), true)?;
        let row = run_fetch_optional(exec, &sql, &params).await?.ok_or(QbError::RowNotFound)?;
        R::from_sql_row(&row)
    }
}

/// Chunked multi-row `INSERT INTO <table> (...) VALUES (...), (...)` obeying `MAX_SQL_BIND_PARAMS`.
pub(crate) async fn exec_insert_all<'a, R: FromSqlRow, T>(
    def: TableDef<R>,
    items: &[T],
    build: impl Fn(RowSetter, &T) -> RowSetter,
    db: impl IntoExec<'a>,
) -> Result<u64, QbError> {
    if items.is_empty() {
        return Ok(0);
    }
    validate_ident(def.name)?;
    let mut rows: Vec<Vec<(&'static str, SqlVal)>> = Vec::with_capacity(items.len());
    for item in items {
        let mut setter = build(RowSetter::new(), item);
        setter.take_err()?;
        let mut pairs = Vec::with_capacity(setter.ops.len());
        for op in setter.ops {
            let SetOp::Value { col, val } = op else {
                return Err(QbError::Codec("only set() is valid inside insert_all".into()));
            };
            validate_ident(col)?;
            pairs.push((col, val));
        }
        rows.push(pairs);
    }
    let cols: Vec<&'static str> = rows[0].iter().map(|(c, _)| *c).collect();
    if cols.is_empty() {
        return Err(QbError::Codec("insert_all requires at least one column".into()));
    }
    for row in &rows {
        if row.len() != cols.len() || row.iter().zip(&cols).any(|((c, _), expected)| c != expected) {
            return Err(QbError::Codec("insert_all rows must set identical columns in the same order".into()));
        }
    }
    let max_rows_per_chunk = (MAX_SQL_BIND_PARAMS / cols.len()).max(1);
    let mut exec = db.into_exec();
    let backend = exec.backend();
    let mut total = 0u64;
    for chunk in rows.chunks(max_rows_per_chunk) {
        let mut sql = format!("INSERT INTO \"{}\" (", def.name);
        for (i, col) in cols.iter().enumerate() {
            if i > 0 {
                sql.push_str(", ");
            }
            let _ = write!(sql, "\"{col}\"");
        }
        sql.push_str(") VALUES ");
        let mut params = Vec::with_capacity(chunk.len() * cols.len());
        for (ri, row) in chunk.iter().enumerate() {
            if ri > 0 {
                sql.push_str(", ");
            }
            sql.push('(');
            for (ci, (_, val)) in row.iter().enumerate() {
                if ci > 0 {
                    sql.push_str(", ");
                }
                params.push(val.clone());
                push_placeholder(&mut sql, backend, params.len());
            }
            sql.push(')');
        }
        total += run_exec(exec.reborrow(), &sql, &params).await?;
    }
    Ok(total)
}

/// Chunked multi-row `INSERT INTO <table> (...) VALUES (...), (...) ON CONFLICT ...` obeying `MAX_SQL_BIND_PARAMS`.
pub(crate) async fn exec_insert_all_on_conflict<'a, R: FromSqlRow, T>(
    def: TableDef<R>,
    items: &[T],
    conflict_cols: &[&'static str],
    build_row: impl Fn(RowSetter, &T) -> RowSetter,
    build_conflict: impl FnOnce(UpsertSpec) -> UpsertSpec,
    db: impl IntoExec<'a>,
) -> Result<u64, QbError> {
    if items.is_empty() {
        return Ok(0);
    }
    validate_ident(def.name)?;
    let mut spec = build_conflict(UpsertSpec::new());
    spec.take_err()?;
    let mut rows: Vec<Vec<(&'static str, SqlVal)>> = Vec::with_capacity(items.len());
    for item in items {
        let mut setter = build_row(RowSetter::new(), item);
        setter.take_err()?;
        let mut pairs = Vec::with_capacity(setter.ops.len());
        for op in setter.ops {
            let SetOp::Value { col, val } = op else {
                return Err(QbError::Codec("only set() is valid inside insert_all_on_conflict".into()));
            };
            validate_ident(col)?;
            pairs.push((col, val));
        }
        rows.push(pairs);
    }
    let cols: Vec<&'static str> = rows[0].iter().map(|(c, _)| *c).collect();
    if cols.is_empty() {
        return Err(QbError::Codec("insert_all_on_conflict requires at least one column".into()));
    }
    for row in &rows {
        if row.len() != cols.len() || row.iter().zip(&cols).any(|((c, _), expected)| c != expected) {
            return Err(QbError::Codec(
                "insert_all_on_conflict rows must set identical columns in the same order".into(),
            ));
        }
    }
    let available_binds = MAX_SQL_BIND_PARAMS.saturating_sub(spec.bind_count());
    let max_rows_per_chunk = (available_binds / cols.len()).max(1);
    let mut exec = db.into_exec();
    let backend = exec.backend();
    let mut total = 0u64;
    for chunk in rows.chunks(max_rows_per_chunk) {
        let mut sql = format!("INSERT INTO \"{}\" (", def.name);
        for (i, col) in cols.iter().enumerate() {
            if i > 0 {
                sql.push_str(", ");
            }
            let _ = write!(sql, "\"{col}\"");
        }
        sql.push_str(") VALUES ");
        let mut params = Vec::with_capacity(chunk.len() * cols.len() + spec.bind_count());
        for (ri, row) in chunk.iter().enumerate() {
            if ri > 0 {
                sql.push_str(", ");
            }
            sql.push('(');
            for (ci, (_, val)) in row.iter().enumerate() {
                if ci > 0 {
                    sql.push_str(", ");
                }
                params.push(val.clone());
                push_placeholder(&mut sql, backend, params.len());
            }
            sql.push(')');
        }
        render_on_conflict(&mut sql, &mut params, backend, def.name, conflict_cols, &spec)?;
        total += run_exec(exec.reborrow(), &sql, &params).await?;
    }
    Ok(total)
}

#[derive(Debug, Clone)]
enum ConflictSetOp {
    Excluded(&'static str),
    Increment { col: &'static str, delta: i64 },
    Value { col: &'static str, val: SqlVal },
    Raw { col: &'static str, expr: &'static str },
}

/// Configures the `ON CONFLICT (...) [WHERE ...] DO UPDATE SET ...` action for [`UpsertBuilder`].
#[derive(Debug, Default)]
pub struct UpsertSpec {
    target_where: Option<&'static str>,
    ops: Vec<ConflictSetOp>,
    err: Option<QbError>,
}

impl UpsertSpec {
    pub(crate) fn new() -> Self {
        Self::default()
    }

    /// Adds a partial unique index predicate: `ON CONFLICT (...) WHERE <predicate>`.
    pub fn target_where(mut self, predicate: &'static str) -> Self {
        self.target_where = Some(predicate);
        self
    }

    /// Overwrites each listed column with `EXCLUDED."<col>"` on conflict.
    pub fn update_cols(mut self, cols: &[&'static str]) -> Self {
        self.ops.extend(cols.iter().copied().map(ConflictSetOp::Excluded));
        self
    }

    /// Overwrites a single typed column with `EXCLUDED."<col>"` on conflict.
    pub fn update_col<T>(mut self, col: Col<T>) -> Self {
        self.ops.push(ConflictSetOp::Excluded(col.name()));
        self
    }

    /// Increments `"<table>"."<col>" = "<table>"."<col>" + delta` on conflict.
    pub fn increment(mut self, col: Col<i64>, delta: i64) -> Self {
        self.ops.push(ConflictSetOp::Increment { col: col.name(), delta });
        self
    }

    /// Assigns a bound literal or typed `NULL` value to `"<col>"` on conflict.
    pub fn set_val<T>(mut self, col: Col<T>, val: impl IntoSqlVal<T>) -> Self {
        if self.err.is_none() {
            match val.into_sql_val() {
                Ok(v) => self.ops.push(ConflictSetOp::Value { col: col.name(), val: v }),
                Err(e) => self.err = Some(e),
            }
        }
        self
    }

    /// Assigns a static SQL expression to `"<col>"` on conflict (e.g. `COALESCE(...)`, `CASE WHEN ...`).
    pub fn set_raw<T>(mut self, col: Col<T>, sql_expr: &'static str) -> Self {
        self.ops.push(ConflictSetOp::Raw {
            col: col.name(),
            expr: sql_expr,
        });
        self
    }

    fn take_err(&mut self) -> Result<(), QbError> {
        if let Some(err) = self.err.take() {
            return Err(err);
        }
        Ok(())
    }

    fn bind_count(&self) -> usize {
        self.ops
            .iter()
            .filter(|op| matches!(op, ConflictSetOp::Increment { .. } | ConflictSetOp::Value { .. }))
            .count()
    }
}

fn render_on_conflict(
    sql: &mut String,
    params: &mut Vec<SqlVal>,
    backend: DbBackendKind,
    table_name: &'static str,
    conflict_cols: &[&'static str],
    spec: &UpsertSpec,
) -> Result<(), QbError> {
    if conflict_cols.is_empty() {
        sql.push_str(" ON CONFLICT");
    } else {
        sql.push_str(" ON CONFLICT (");
        for (i, col) in conflict_cols.iter().enumerate() {
            validate_ident(col)?;
            if i > 0 {
                sql.push_str(", ");
            }
            let _ = write!(sql, "\"{col}\"");
        }
        sql.push(')');
    }
    if let Some(predicate) = spec.target_where {
        let _ = write!(sql, " WHERE {predicate}");
    }
    if spec.ops.is_empty() {
        sql.push_str(" DO NOTHING");
    } else {
        sql.push_str(" DO UPDATE SET ");
        for (idx, op) in spec.ops.iter().enumerate() {
            if idx > 0 {
                sql.push_str(", ");
            }
            match op {
                ConflictSetOp::Excluded(col) => {
                    validate_ident(col)?;
                    let _ = write!(sql, "\"{col}\" = EXCLUDED.\"{col}\"");
                }
                ConflictSetOp::Increment { col, delta } => {
                    validate_ident(col)?;
                    params.push(SqlVal::Int(*delta));
                    let _ = write!(sql, "\"{col}\" = \"{table_name}\".\"{col}\" + ");
                    push_placeholder(sql, backend, params.len());
                }
                ConflictSetOp::Value { col, val } => {
                    validate_ident(col)?;
                    params.push(val.clone());
                    let _ = write!(sql, "\"{col}\" = ");
                    push_placeholder(sql, backend, params.len());
                }
                ConflictSetOp::Raw { col, expr } => {
                    validate_ident(col)?;
                    let _ = write!(sql, "\"{col}\" = {expr}");
                }
            }
        }
    }
    if params.len() > MAX_SQL_BIND_PARAMS {
        return Err(QbError::Build(QueryBuildError::TooManyBindParams {
            count: params.len(),
            max: MAX_SQL_BIND_PARAMS,
        }));
    }
    Ok(())
}

/// Builder for `INSERT ... ON CONFLICT (...) DO UPDATE SET ... [RETURNING ...]`.
pub struct UpsertBuilder<R> {
    def: TableDef<R>,
    conflict_cols: Vec<&'static str>,
    setter: RowSetter,
    spec: UpsertSpec,
}

impl<R: FromSqlRow> UpsertBuilder<R> {
    pub(crate) fn new(def: TableDef<R>, conflict_cols: Vec<&'static str>, setter: RowSetter, spec: UpsertSpec) -> Self {
        Self {
            def,
            conflict_cols,
            setter,
            spec,
        }
    }

    pub fn build(&self, backend: DbBackendKind, returning: bool) -> Result<(String, Vec<SqlVal>), QbError> {
        let insert = InsertBuilder {
            def: self.def,
            setter: RowSetter {
                ops: self.setter.ops.clone(),
                err: None,
            },
        };
        let (mut sql, mut params) = insert.build(backend, false)?;
        render_on_conflict(&mut sql, &mut params, backend, self.def.name, &self.conflict_cols, &self.spec)?;
        if returning {
            push_returning_cols(&mut sql, self.def.columns)?;
        }
        Ok((sql, params))
    }

    pub async fn exec<'a>(mut self, db: impl IntoExec<'a>) -> Result<u64, QbError> {
        self.setter.take_err()?;
        self.spec.take_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build(exec.backend(), false)?;
        run_exec(exec, &sql, &params).await
    }

    pub async fn returning_one<'a>(mut self, db: impl IntoExec<'a>) -> Result<R, QbError> {
        self.setter.take_err()?;
        self.spec.take_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build(exec.backend(), true)?;
        let row = run_fetch_optional(exec, &sql, &params).await?.ok_or(QbError::RowNotFound)?;
        R::from_sql_row(&row)
    }
}

/// Builder for `UPDATE <table> SET ... WHERE ... [RETURNING ...]`.
pub struct UpdateBuilder<R> {
    query: TableQuery<R>,
    setter: RowSetter,
}

impl<R: FromSqlRow> UpdateBuilder<R> {
    pub(crate) fn new(query: TableQuery<R>, setter: RowSetter) -> Self {
        Self { query, setter }
    }

    pub fn build(&self, backend: DbBackendKind) -> Result<(String, Vec<SqlVal>), QbError> {
        self.build_inner(backend, false)
    }

    fn build_inner(&self, backend: DbBackendKind, returning: bool) -> Result<(String, Vec<SqlVal>), QbError> {
        validate_ident(self.query.def.name)?;
        if self.setter.ops.is_empty() {
            return Err(QbError::Codec("UPDATE requires at least one assignment".into()));
        }
        let mut sql = format!("UPDATE \"{}\" SET ", self.query.def.name);
        let mut params = Vec::new();
        for (idx, op) in self.setter.ops.iter().enumerate() {
            if idx > 0 {
                sql.push_str(", ");
            }
            match op {
                SetOp::Value { col, val } => {
                    validate_ident(col)?;
                    params.push(val.clone());
                    let _ = write!(sql, "\"{col}\" = ");
                    push_placeholder(&mut sql, backend, params.len());
                }
                SetOp::Increment { col, delta } => {
                    validate_ident(col)?;
                    params.push(SqlVal::Int(*delta));
                    let _ = write!(sql, "\"{col}\" = \"{col}\" + ");
                    push_placeholder(&mut sql, backend, params.len());
                }
                SetOp::Column { col, src } => {
                    validate_ident(col)?;
                    validate_ident(src)?;
                    let _ = write!(sql, "\"{col}\" = \"{src}\"");
                }
            }
        }
        render_where(&mut sql, &mut params, backend, &self.query.wheres)?;
        if params.len() > MAX_SQL_BIND_PARAMS {
            return Err(QbError::Build(QueryBuildError::TooManyBindParams {
                count: params.len(),
                max: MAX_SQL_BIND_PARAMS,
            }));
        }
        if returning {
            push_returning_cols(&mut sql, self.query.def.columns)?;
        }
        Ok((sql, params))
    }

    pub async fn exec<'a>(mut self, db: impl IntoExec<'a>) -> Result<u64, QbError> {
        self.query.check_err()?;
        self.setter.take_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build_inner(exec.backend(), false)?;
        run_exec(exec, &sql, &params).await
    }

    /// Executes `UPDATE ... RETURNING <all table columns>` and decodes the first updated row, if any.
    pub async fn returning_one<'a>(mut self, db: impl IntoExec<'a>) -> Result<Option<R>, QbError> {
        self.query.check_err()?;
        self.setter.take_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build_inner(exec.backend(), true)?;
        let row = run_fetch_optional(exec, &sql, &params).await?;
        row.as_ref().map(R::from_sql_row).transpose()
    }

    /// Executes `UPDATE ... RETURNING <all table columns>` and decodes all updated rows.
    pub async fn returning_all<'a>(mut self, db: impl IntoExec<'a>) -> Result<Vec<R>, QbError> {
        self.query.check_err()?;
        self.setter.take_err()?;
        let exec = db.into_exec();
        let (sql, params) = self.build_inner(exec.backend(), true)?;
        let rows = run_fetch_all(exec, &sql, &params).await?;
        rows.iter().map(R::from_sql_row).collect()
    }
}

/// Optimistic-locking CAS update builder (`WHERE rev = expected`, `SET rev = expected + 1`).
pub struct UpdateCasBuilder<R> {
    query: TableQuery<R>,
    rev_col: Col<i64>,
    expected: i64,
    setter: RowSetter,
}

impl<R: FromSqlRow> UpdateCasBuilder<R> {
    pub(crate) fn new(query: TableQuery<R>, rev_col: Col<i64>, expected: i64, setter: RowSetter) -> Self {
        Self {
            query,
            rev_col,
            expected,
            setter,
        }
    }

    /// Executes the CAS update, returning `expected + 1` on success or [`QbError::RevisionConflict`] on mismatch.
    pub async fn exec<'a>(mut self, db: impl IntoExec<'a>) -> Result<i64, QbError> {
        self.query.check_err()?;
        self.setter.take_err()?;
        let next_rev = self.expected.saturating_add(1);
        let table_name = self.query.def.name;
        let base_wheres = self.query.wheres.clone();
        self.query.wheres.push(WhereClause::Compare {
            col: self.rev_col.name(),
            op: "=",
            val: SqlVal::Int(self.expected),
        });
        let setter = self.setter.set(self.rev_col, next_rev);
        let mut exec = db.into_exec();
        let (sql, params) = UpdateBuilder::new(self.query, setter).build(exec.backend())?;
        let affected = run_exec(exec.reborrow(), &sql, &params).await?;
        if affected > 0 {
            return Ok(next_rev);
        }
        // Row was either missing or at a different revision: query actual revision for diagnostics.
        let mut probe_sql = format!("SELECT \"{}\" FROM \"{}\"", self.rev_col.name(), table_name);
        let mut probe_params = Vec::new();
        render_where(&mut probe_sql, &mut probe_params, exec.backend(), &base_wheres)?;
        probe_sql.push_str(" LIMIT 1");
        let actual = run_fetch_optional(exec, &probe_sql, &probe_params)
            .await?
            .map(|r| r.get_index::<i64>(0))
            .transpose()?;
        Err(QbError::RevisionConflict {
            table: table_name,
            expected: self.expected,
            actual,
        })
    }
}
