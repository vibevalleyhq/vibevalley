//! Backend-agnostic query specification ([`QuerySpec`] / [`CursorPage`]) and
//! dialect-aware parameterized SQL builder ([`SqlQueryBuilder`]).
//!
//! Designed with zero ORM entities:
//! - [`QuerySpec`] and [`CursorPage`] evaluate identically across in-memory, JSONL,
//!   and SQL storage backends, with deterministic [`OrderSpec`] tie-breaking.
//! - [`SqlQueryBuilder`] accepts only compile-time `&'static str` table and column
//!   identifiers (validated & quoted), renders `?` for [`DbBackendKind::Sqlite`] and
//!   `$1..$N` for [`DbBackendKind::Postgres`], and enforces [`MAX_SQL_BIND_PARAMS`]
//!   (`900`) with chunked `IN (...)` support.

use std::cmp::Ordering;
use std::fmt::Write as _;

use serde::{Deserialize, Serialize};

use crate::db::engine::DbBackendKind;
use crate::db::schema::MAX_SQL_BIND_PARAMS;

/// Sort direction for deterministic [`OrderSpec`] clauses.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub enum SortDir {
    Asc,
    Desc,
}

impl SortDir {
    pub const fn as_sql(self) -> &'static str {
        match self {
            Self::Asc => "ASC",
            Self::Desc => "DESC",
        }
    }
}

/// Compile-time column sort clause.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub struct OrderSpec {
    pub column: &'static str,
    pub dir: SortDir,
}

impl OrderSpec {
    pub const fn new(column: &'static str, dir: SortDir) -> Self {
        Self { column, dir }
    }

    pub const fn asc(column: &'static str) -> Self {
        Self { column, dir: SortDir::Asc }
    }

    pub const fn desc(column: &'static str) -> Self {
        Self { column, dir: SortDir::Desc }
    }
}

/// Appends a deterministic ID tie-breaker to `order_by` if `id_col` is not already present.
pub fn with_id_tiebreaker(order_by: &mut Vec<OrderSpec>, id_col: &'static str, dir: SortDir) {
    if !order_by.iter().any(|spec| spec.column == id_col) {
        order_by.push(OrderSpec::new(id_col, dir));
    }
}

/// Backend-agnostic predicate operator.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub enum FilterOp {
    Eq,
    Ne,
    Gt,
    Gte,
    Lt,
    Lte,
    In,
    IsNull,
    IsNotNull,
}

/// Typed value for [`FilterExpr`] predicates.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub enum FilterValue {
    Text(String),
    Int(i64),
    Bool(bool),
    Null,
    TextList(Vec<String>),
    IntList(Vec<i64>),
}

impl FilterValue {
    /// Evaluates `self <op> target` using SQL-aligned null semantics
    /// (`Null` matches only `IsNull`, never `Eq`/`Ne`/ordering/`In`).
    pub fn matches(&self, op: FilterOp, target: &Self) -> bool {
        match op {
            FilterOp::IsNull => matches!(self, Self::Null),
            FilterOp::IsNotNull => !matches!(self, Self::Null),
            FilterOp::Eq => !matches!(self, Self::Null) && !matches!(target, Self::Null) && self == target,
            FilterOp::Ne => !matches!(self, Self::Null) && !matches!(target, Self::Null) && self != target,
            FilterOp::Gt => self.compare_scalar(target) == Some(Ordering::Greater),
            FilterOp::Gte => matches!(self.compare_scalar(target), Some(Ordering::Greater | Ordering::Equal)),
            FilterOp::Lt => self.compare_scalar(target) == Some(Ordering::Less),
            FilterOp::Lte => matches!(self.compare_scalar(target), Some(Ordering::Less | Ordering::Equal)),
            FilterOp::In => match (self, target) {
                (Self::Text(lhs), Self::TextList(rhs)) => rhs.iter().any(|item| item == lhs),
                (Self::Int(lhs), Self::IntList(rhs)) => rhs.contains(lhs),
                _ => false,
            },
        }
    }

    /// Compares two scalar values for sorting; returns `None` for non-scalar or mismatched types.
    pub fn compare_scalar(&self, other: &Self) -> Option<Ordering> {
        match (self, other) {
            (Self::Text(a), Self::Text(b)) => Some(a.cmp(b)),
            (Self::Int(a), Self::Int(b)) => Some(a.cmp(b)),
            (Self::Bool(a), Self::Bool(b)) => Some(a.cmp(b)),
            _ => None,
        }
    }

    fn compare_for_sort(&self, other: &Self) -> Ordering {
        match (self, other) {
            (Self::Null, Self::Null) => Ordering::Equal,
            (Self::Null, _) => Ordering::Less,
            (_, Self::Null) => Ordering::Greater,
            _ => self.compare_scalar(other).unwrap_or(Ordering::Equal),
        }
    }
}

impl From<&str> for FilterValue {
    fn from(value: &str) -> Self {
        Self::Text(value.to_owned())
    }
}

impl From<String> for FilterValue {
    fn from(value: String) -> Self {
        Self::Text(value)
    }
}

impl From<i64> for FilterValue {
    fn from(value: i64) -> Self {
        Self::Int(value)
    }
}

impl From<i32> for FilterValue {
    fn from(value: i32) -> Self {
        Self::Int(i64::from(value))
    }
}

impl From<bool> for FilterValue {
    fn from(value: bool) -> Self {
        Self::Bool(value)
    }
}

impl From<Vec<String>> for FilterValue {
    fn from(value: Vec<String>) -> Self {
        Self::TextList(value)
    }
}

impl From<Vec<i64>> for FilterValue {
    fn from(value: Vec<i64>) -> Self {
        Self::IntList(value)
    }
}

/// Single typed filter predicate targeting a compile-time column name.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FilterExpr {
    pub column: &'static str,
    pub op: FilterOp,
    pub value: FilterValue,
}

impl FilterExpr {
    pub fn new(column: &'static str, op: FilterOp, value: impl Into<FilterValue>) -> Self {
        Self {
            column,
            op,
            value: value.into(),
        }
    }

    pub fn eq(column: &'static str, value: impl Into<FilterValue>) -> Self {
        Self::new(column, FilterOp::Eq, value)
    }

    pub fn ne(column: &'static str, value: impl Into<FilterValue>) -> Self {
        Self::new(column, FilterOp::Ne, value)
    }

    pub fn gt(column: &'static str, value: impl Into<FilterValue>) -> Self {
        Self::new(column, FilterOp::Gt, value)
    }

    pub fn gte(column: &'static str, value: impl Into<FilterValue>) -> Self {
        Self::new(column, FilterOp::Gte, value)
    }

    pub fn lt(column: &'static str, value: impl Into<FilterValue>) -> Self {
        Self::new(column, FilterOp::Lt, value)
    }

    pub fn lte(column: &'static str, value: impl Into<FilterValue>) -> Self {
        Self::new(column, FilterOp::Lte, value)
    }

    pub fn is_in(column: &'static str, value: impl Into<FilterValue>) -> Self {
        Self::new(column, FilterOp::In, value)
    }

    pub const fn is_null(column: &'static str) -> Self {
        Self {
            column,
            op: FilterOp::IsNull,
            value: FilterValue::Null,
        }
    }

    pub const fn is_not_null(column: &'static str) -> Self {
        Self {
            column,
            op: FilterOp::IsNotNull,
            value: FilterValue::Null,
        }
    }

    pub fn matches(&self, actual: &FilterValue) -> bool {
        actual.matches(self.op, &self.value)
    }
}

/// Backend-agnostic query specification shareable across in-memory, JSONL, and SQL backends.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct QuerySpec {
    pub filters: Vec<FilterExpr>,
    pub order_by: Vec<OrderSpec>,
    pub limit: Option<usize>,
    pub offset: Option<usize>,
    pub cursor: Option<String>,
}

impl QuerySpec {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn filter(mut self, expr: FilterExpr) -> Self {
        self.filters.push(expr);
        self
    }

    pub fn where_eq(self, col: &'static str, val: impl Into<FilterValue>) -> Self {
        self.filter(FilterExpr::eq(col, val))
    }

    pub fn where_ne(self, col: &'static str, val: impl Into<FilterValue>) -> Self {
        self.filter(FilterExpr::ne(col, val))
    }

    pub fn where_gt(self, col: &'static str, val: impl Into<FilterValue>) -> Self {
        self.filter(FilterExpr::gt(col, val))
    }

    pub fn where_gte(self, col: &'static str, val: impl Into<FilterValue>) -> Self {
        self.filter(FilterExpr::gte(col, val))
    }

    pub fn where_lt(self, col: &'static str, val: impl Into<FilterValue>) -> Self {
        self.filter(FilterExpr::lt(col, val))
    }

    pub fn where_lte(self, col: &'static str, val: impl Into<FilterValue>) -> Self {
        self.filter(FilterExpr::lte(col, val))
    }

    pub fn where_in(self, col: &'static str, vals: impl Into<FilterValue>) -> Self {
        self.filter(FilterExpr::is_in(col, vals))
    }

    pub fn where_is_null(self, col: &'static str) -> Self {
        self.filter(FilterExpr::is_null(col))
    }

    pub fn where_is_not_null(self, col: &'static str) -> Self {
        self.filter(FilterExpr::is_not_null(col))
    }

    pub fn order_by(mut self, col: &'static str, dir: SortDir) -> Self {
        self.order_by.push(OrderSpec::new(col, dir));
        self
    }

    /// Ensures deterministic pagination by appending `id_col` if not already in `order_by`.
    pub fn with_id_tiebreaker(mut self, id_col: &'static str, dir: SortDir) -> Self {
        with_id_tiebreaker(&mut self.order_by, id_col, dir);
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

    pub fn cursor(mut self, cursor: impl Into<String>) -> Self {
        self.cursor = Some(cursor.into());
        self
    }

    /// Evaluates all filters against an in-memory row field accessor.
    pub fn matches_row<F>(&self, lookup: F) -> bool
    where
        F: Fn(&'static str) -> FilterValue,
    {
        self.filters.iter().all(|expr| expr.matches(&lookup(expr.column)))
    }

    /// Compares two in-memory rows according to `self.order_by`.
    pub fn compare_rows<T, F>(&self, lhs: &T, rhs: &T, lookup: F) -> Ordering
    where
        F: Fn(&T, &'static str) -> FilterValue,
    {
        for spec in &self.order_by {
            let lval = lookup(lhs, spec.column);
            let rval = lookup(rhs, spec.column);
            let ord = match spec.dir {
                SortDir::Asc => lval.compare_for_sort(&rval),
                SortDir::Desc => rval.compare_for_sort(&lval),
            };
            if ord != Ordering::Equal {
                return ord;
            }
        }
        Ordering::Equal
    }
}

/// Keyset / cursor-paginated result page.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct CursorPage<T> {
    pub items: Vec<T>,
    pub next_cursor: Option<String>,
    pub has_more: bool,
}

impl<T> CursorPage<T> {
    pub const fn empty() -> Self {
        Self {
            items: Vec::new(),
            next_cursor: None,
            has_more: false,
        }
    }

    /// Builds a [`CursorPage`] from a query that fetched `limit + 1` rows.
    ///
    /// If `items.len() > limit`, truncates to `limit`, marks `has_more = true`,
    /// and computes `next_cursor` from the last retained item.
    pub fn from_overfetched<F>(mut items: Vec<T>, limit: usize, cursor_of: F) -> Self
    where
        F: FnOnce(&T) -> String,
    {
        if limit == 0 {
            let has_more = !items.is_empty();
            items.clear();
            return Self {
                items,
                next_cursor: None,
                has_more,
            };
        }
        if items.len() > limit {
            items.truncate(limit);
            let next_cursor = items.last().map(cursor_of);
            Self {
                items,
                next_cursor,
                has_more: true,
            }
        } else {
            Self {
                items,
                next_cursor: None,
                has_more: false,
            }
        }
    }
}

/// Typed SQL bind parameter emitted by [`SqlQueryBuilder`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum SqlParam {
    Text(String),
    Int(i64),
    Bool(bool),
    Null,
}

impl From<&str> for SqlParam {
    fn from(value: &str) -> Self {
        Self::Text(value.to_owned())
    }
}

impl From<String> for SqlParam {
    fn from(value: String) -> Self {
        Self::Text(value)
    }
}

impl From<i64> for SqlParam {
    fn from(value: i64) -> Self {
        Self::Int(value)
    }
}

impl From<i32> for SqlParam {
    fn from(value: i32) -> Self {
        Self::Int(i64::from(value))
    }
}

impl From<bool> for SqlParam {
    fn from(value: bool) -> Self {
        Self::Bool(value)
    }
}

impl From<Option<String>> for SqlParam {
    fn from(value: Option<String>) -> Self {
        match value {
            Some(v) => Self::Text(v),
            None => Self::Null,
        }
    }
}

impl From<Option<&str>> for SqlParam {
    fn from(value: Option<&str>) -> Self {
        match value {
            Some(v) => Self::Text(v.to_owned()),
            None => Self::Null,
        }
    }
}

impl From<Option<i64>> for SqlParam {
    fn from(value: Option<i64>) -> Self {
        match value {
            Some(v) => Self::Int(v),
            None => Self::Null,
        }
    }
}

impl From<Option<bool>> for SqlParam {
    fn from(value: Option<bool>) -> Self {
        match value {
            Some(v) => Self::Bool(v),
            None => Self::Null,
        }
    }
}

/// Rendered parameterized SQL statement and its ordered bind parameters.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BuiltSql {
    pub sql: String,
    pub params: Vec<SqlParam>,
}

/// Errors produced by [`SqlQueryBuilder`].
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum QueryBuildError {
    #[error("invalid SQL identifier `{0}`")]
    InvalidIdentifier(&'static str),

    #[error("SELECT query requires at least one column")]
    EmptySelectColumns,

    #[error("query has {count} bind parameters, exceeding MAX_SQL_BIND_PARAMS ({max})")]
    TooManyBindParams { count: usize, max: usize },

    #[error("invalid filter value for column `{column}` with operator {op:?}")]
    InvalidFilterValue { column: &'static str, op: FilterOp },

    #[error("DELETE query does not support ORDER BY, LIMIT, or OFFSET clauses")]
    UnsupportedClauseForDelete,
}

#[derive(Debug, Clone)]
enum QueryKind {
    Select { columns: &'static [&'static str] },
    Delete,
}

#[derive(Debug, Clone)]
enum SqlPredicate {
    Compare { column: &'static str, op: &'static str, value: SqlParam },
    In { column: &'static str, values: Vec<SqlParam> },
    IsNull { column: &'static str },
    IsNotNull { column: &'static str },
}

impl SqlPredicate {
    fn param_count(&self) -> usize {
        match self {
            Self::Compare { .. } => 1,
            Self::In { values, .. } => values.len(),
            Self::IsNull { .. } | Self::IsNotNull { .. } => 0,
        }
    }
}

/// Dialect-aware parameterized SQL builder using compile-time `&'static str` identifiers.
#[derive(Debug, Clone)]
pub struct SqlQueryBuilder {
    kind: QueryKind,
    table: &'static str,
    predicates: Vec<SqlPredicate>,
    order_by: Vec<OrderSpec>,
    limit: Option<usize>,
    offset: Option<usize>,
}

impl SqlQueryBuilder {
    /// Starts a `SELECT <cols> FROM <table>` query.
    pub fn select(table: &'static str, cols: &'static [&'static str]) -> Self {
        Self {
            kind: QueryKind::Select { columns: cols },
            table,
            predicates: Vec::new(),
            order_by: Vec::new(),
            limit: None,
            offset: None,
        }
    }

    /// Starts a `DELETE FROM <table>` query.
    pub fn delete(table: &'static str) -> Self {
        Self {
            kind: QueryKind::Delete,
            table,
            predicates: Vec::new(),
            order_by: Vec::new(),
            limit: None,
            offset: None,
        }
    }

    /// Convenience builder for `DELETE FROM <table> WHERE <ts_col> < <cutoff_ms>`.
    pub fn prune_by_cutoff(table: &'static str, ts_col: &'static str, cutoff_ms: i64) -> Self {
        Self::delete(table).where_lt(ts_col, cutoff_ms)
    }

    pub fn where_eq(mut self, col: &'static str, val: impl Into<SqlParam>) -> Self {
        self.predicates.push(SqlPredicate::Compare {
            column: col,
            op: "=",
            value: val.into(),
        });
        self
    }

    pub fn where_ne(mut self, col: &'static str, val: impl Into<SqlParam>) -> Self {
        self.predicates.push(SqlPredicate::Compare {
            column: col,
            op: "<>",
            value: val.into(),
        });
        self
    }

    pub fn where_gt(mut self, col: &'static str, val: impl Into<SqlParam>) -> Self {
        self.predicates.push(SqlPredicate::Compare {
            column: col,
            op: ">",
            value: val.into(),
        });
        self
    }

    pub fn where_gte(mut self, col: &'static str, val: impl Into<SqlParam>) -> Self {
        self.predicates.push(SqlPredicate::Compare {
            column: col,
            op: ">=",
            value: val.into(),
        });
        self
    }

    pub fn where_lt(mut self, col: &'static str, val: impl Into<SqlParam>) -> Self {
        self.predicates.push(SqlPredicate::Compare {
            column: col,
            op: "<",
            value: val.into(),
        });
        self
    }

    pub fn where_lte(mut self, col: &'static str, val: impl Into<SqlParam>) -> Self {
        self.predicates.push(SqlPredicate::Compare {
            column: col,
            op: "<=",
            value: val.into(),
        });
        self
    }

    pub fn where_is_null(mut self, col: &'static str) -> Self {
        self.predicates.push(SqlPredicate::IsNull { column: col });
        self
    }

    pub fn where_is_not_null(mut self, col: &'static str) -> Self {
        self.predicates.push(SqlPredicate::IsNotNull { column: col });
        self
    }

    /// Adds a `col IN (...)` predicate.
    ///
    /// An empty iterator renders `1 = 0` so the statement stays valid SQL.
    /// Exceeding [`MAX_SQL_BIND_PARAMS`] (`900`) returns [`QueryBuildError::TooManyBindParams`]
    /// at [`Self::build`] time; use [`Self::build_chunked_in`] for larger sets.
    pub fn where_in<I, P>(mut self, col: &'static str, vals: I) -> Self
    where
        I: IntoIterator<Item = P>,
        P: Into<SqlParam>,
    {
        let values = vals.into_iter().map(Into::into).collect();
        self.predicates.push(SqlPredicate::In { column: col, values });
        self
    }

    /// Applies all filters, ordering, limit, and offset from a backend-agnostic [`QuerySpec`].
    pub fn apply_spec(mut self, spec: &QuerySpec) -> Result<Self, QueryBuildError> {
        for expr in &spec.filters {
            self = match expr.op {
                FilterOp::IsNull => self.where_is_null(expr.column),
                FilterOp::IsNotNull => self.where_is_not_null(expr.column),
                FilterOp::In => match &expr.value {
                    FilterValue::TextList(xs) => self.where_in(expr.column, xs.iter().cloned().map(SqlParam::Text)),
                    FilterValue::IntList(xs) => self.where_in(expr.column, xs.iter().copied().map(SqlParam::Int)),
                    _ => {
                        return Err(QueryBuildError::InvalidFilterValue {
                            column: expr.column,
                            op: expr.op,
                        });
                    }
                },
                FilterOp::Eq | FilterOp::Ne | FilterOp::Gt | FilterOp::Gte | FilterOp::Lt | FilterOp::Lte => {
                    let param = match &expr.value {
                        FilterValue::Text(s) => SqlParam::Text(s.clone()),
                        FilterValue::Int(i) => SqlParam::Int(*i),
                        FilterValue::Bool(b) => SqlParam::Bool(*b),
                        FilterValue::Null => SqlParam::Null,
                        FilterValue::TextList(_) | FilterValue::IntList(_) => {
                            return Err(QueryBuildError::InvalidFilterValue {
                                column: expr.column,
                                op: expr.op,
                            });
                        }
                    };
                    match expr.op {
                        FilterOp::Eq => self.where_eq(expr.column, param),
                        FilterOp::Ne => self.where_ne(expr.column, param),
                        FilterOp::Gt => self.where_gt(expr.column, param),
                        FilterOp::Gte => self.where_gte(expr.column, param),
                        FilterOp::Lt => self.where_lt(expr.column, param),
                        FilterOp::Lte => self.where_lte(expr.column, param),
                        FilterOp::In | FilterOp::IsNull | FilterOp::IsNotNull => unreachable!(),
                    }
                }
            };
        }
        for order in &spec.order_by {
            self = self.order_by(order.column, order.dir);
        }
        if let Some(limit) = spec.limit {
            self = self.limit(limit);
        }
        if let Some(offset) = spec.offset {
            self = self.offset(offset);
        }
        Ok(self)
    }

    pub fn order_by(mut self, col: &'static str, dir: SortDir) -> Self {
        self.order_by.push(OrderSpec::new(col, dir));
        self
    }

    /// Appends a deterministic ID tie-breaker if `id_col` is not already in `order_by`.
    pub fn with_id_tiebreaker(mut self, id_col: &'static str, dir: SortDir) -> Self {
        with_id_tiebreaker(&mut self.order_by, id_col, dir);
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

    /// Renders this query into dialect-specific parameterized SQL.
    pub fn build(self, backend: DbBackendKind) -> Result<BuiltSql, QueryBuildError> {
        validate_ident(self.table)?;

        let total_params: usize = self.predicates.iter().map(SqlPredicate::param_count).sum();
        if total_params > MAX_SQL_BIND_PARAMS {
            return Err(QueryBuildError::TooManyBindParams {
                count: total_params,
                max: MAX_SQL_BIND_PARAMS,
            });
        }

        let mut sql = String::new();
        match self.kind {
            QueryKind::Select { columns } => {
                if columns.is_empty() {
                    return Err(QueryBuildError::EmptySelectColumns);
                }
                sql.push_str("SELECT ");
                for (idx, col) in columns.iter().enumerate() {
                    if idx > 0 {
                        sql.push_str(", ");
                    }
                    push_select_col(&mut sql, col)?;
                }
                let _ = write!(sql, " FROM \"{}\"", self.table);
            }
            QueryKind::Delete => {
                if !self.order_by.is_empty() || self.limit.is_some() || self.offset.is_some() {
                    return Err(QueryBuildError::UnsupportedClauseForDelete);
                }
                let _ = write!(sql, "DELETE FROM \"{}\"", self.table);
            }
        }

        let mut params = Vec::with_capacity(total_params);
        if !self.predicates.is_empty() {
            sql.push_str(" WHERE ");
            for (idx, pred) in self.predicates.into_iter().enumerate() {
                if idx > 0 {
                    sql.push_str(" AND ");
                }
                match pred {
                    SqlPredicate::Compare { column, op, value } => {
                        validate_ident(column)?;
                        let ph = next_placeholder(backend, params.len() + 1);
                        let _ = write!(sql, "\"{column}\" {op} {ph}");
                        params.push(value);
                    }
                    SqlPredicate::In { column, values } => {
                        validate_ident(column)?;
                        if values.is_empty() {
                            sql.push_str("1 = 0");
                        } else {
                            let _ = write!(sql, "\"{column}\" IN (");
                            for (i, val) in values.into_iter().enumerate() {
                                if i > 0 {
                                    sql.push_str(", ");
                                }
                                let ph = next_placeholder(backend, params.len() + 1);
                                sql.push_str(&ph);
                                params.push(val);
                            }
                            sql.push(')');
                        }
                    }
                    SqlPredicate::IsNull { column } => {
                        validate_ident(column)?;
                        let _ = write!(sql, "\"{column}\" IS NULL");
                    }
                    SqlPredicate::IsNotNull { column } => {
                        validate_ident(column)?;
                        let _ = write!(sql, "\"{column}\" IS NOT NULL");
                    }
                }
            }
        }

        if !self.order_by.is_empty() {
            sql.push_str(" ORDER BY ");
            for (idx, spec) in self.order_by.iter().enumerate() {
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

        Ok(BuiltSql { sql, params })
    }

    /// Splits a large `col IN (...)` list into chunks respecting [`MAX_SQL_BIND_PARAMS`]
    /// (`900`), accounting for any bind parameters already present on `self`.
    ///
    /// Returns an empty `Vec` if `vals` is empty.
    pub fn build_chunked_in(self, backend: DbBackendKind, col: &'static str, vals: &[SqlParam]) -> Result<Vec<BuiltSql>, QueryBuildError> {
        validate_ident(self.table)?;
        validate_ident(col)?;
        if vals.is_empty() {
            return Ok(Vec::new());
        }
        let base_params: usize = self.predicates.iter().map(SqlPredicate::param_count).sum();
        if base_params >= MAX_SQL_BIND_PARAMS {
            return Err(QueryBuildError::TooManyBindParams {
                count: base_params.saturating_add(vals.len()),
                max: MAX_SQL_BIND_PARAMS,
            });
        }
        let chunk_size = MAX_SQL_BIND_PARAMS - base_params;
        let mut out = Vec::with_capacity(vals.len().div_ceil(chunk_size));
        for chunk in vals.chunks(chunk_size) {
            let built = self.clone().where_in(col, chunk.iter().cloned()).build(backend)?;
            out.push(built);
        }
        Ok(out)
    }
}

fn next_placeholder(backend: DbBackendKind, index: usize) -> String {
    match backend {
        DbBackendKind::Sqlite => "?".to_owned(),
        DbBackendKind::Postgres => format!("${index}"),
    }
}

fn validate_ident(ident: &'static str) -> Result<(), QueryBuildError> {
    if ident.is_empty() || !ident.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_') {
        return Err(QueryBuildError::InvalidIdentifier(ident));
    }
    Ok(())
}

fn push_select_col(sql: &mut String, col: &'static str) -> Result<(), QueryBuildError> {
    if col == "*" {
        sql.push('*');
        return Ok(());
    }
    validate_ident(col)?;
    let _ = write!(sql, "\"{col}\"");
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::db::engine::{SqlitePoolConfig, connect_sqlite_pool};

    #[test]
    fn sqlite_and_postgres_render_distinct_placeholders() {
        let base = SqlQueryBuilder::select("issues", &["id", "title", "priority"])
            .where_eq("status", "open")
            .where_ne("kind", "archived")
            .where_gte("priority", 2)
            .where_lt("created_at", 1_700_000_000_i64)
            .where_is_null("deleted_at")
            .where_is_not_null("assignee_id")
            .where_in("team", ["core", "infra"])
            .order_by("created_at", SortDir::Desc)
            .with_id_tiebreaker("id", SortDir::Desc)
            .limit(25)
            .offset(50);

        let sqlite = base.clone().build(DbBackendKind::Sqlite).expect("sqlite build");
        assert_eq!(
            sqlite.sql,
            "SELECT \"id\", \"title\", \"priority\" FROM \"issues\" \
             WHERE \"status\" = ? AND \"kind\" <> ? AND \"priority\" >= ? AND \"created_at\" < ? \
             AND \"deleted_at\" IS NULL AND \"assignee_id\" IS NOT NULL AND \"team\" IN (?, ?) \
             ORDER BY \"created_at\" DESC, \"id\" DESC LIMIT 25 OFFSET 50"
        );
        assert_eq!(
            sqlite.params,
            vec![
                SqlParam::Text("open".into()),
                SqlParam::Text("archived".into()),
                SqlParam::Int(2),
                SqlParam::Int(1_700_000_000),
                SqlParam::Text("core".into()),
                SqlParam::Text("infra".into()),
            ]
        );

        let pg = base.build(DbBackendKind::Postgres).expect("postgres build");
        assert_eq!(
            pg.sql,
            "SELECT \"id\", \"title\", \"priority\" FROM \"issues\" \
             WHERE \"status\" = $1 AND \"kind\" <> $2 AND \"priority\" >= $3 AND \"created_at\" < $4 \
             AND \"deleted_at\" IS NULL AND \"assignee_id\" IS NOT NULL AND \"team\" IN ($5, $6) \
             ORDER BY \"created_at\" DESC, \"id\" DESC LIMIT 25 OFFSET 50"
        );
        assert_eq!(pg.params, sqlite.params);
    }

    #[test]
    fn tiebreaker_does_not_duplicate_existing_id_column() {
        let spec = QuerySpec::new()
            .order_by("updated_at", SortDir::Desc)
            .order_by("id", SortDir::Asc)
            .with_id_tiebreaker("id", SortDir::Desc);
        assert_eq!(spec.order_by, vec![OrderSpec::desc("updated_at"), OrderSpec::asc("id")]);

        let added = QuerySpec::new().order_by("updated_at", SortDir::Desc).with_id_tiebreaker("id", SortDir::Desc);
        assert_eq!(added.order_by, vec![OrderSpec::desc("updated_at"), OrderSpec::desc("id")]);
    }

    #[test]
    fn where_in_enforces_900_param_cap_and_build_chunked_in_splits() {
        let vals: Vec<SqlParam> = (0..901_i64).map(SqlParam::Int).collect();
        let err = SqlQueryBuilder::select("runs", &["id"])
            .where_in("id", vals.clone())
            .build(DbBackendKind::Sqlite)
            .unwrap_err();
        assert_eq!(
            err,
            QueryBuildError::TooManyBindParams {
                count: 901,
                max: MAX_SQL_BIND_PARAMS
            }
        );

        // Base builder already has 1 bind param, so each chunk holds at most 899 IN values.
        let chunks = SqlQueryBuilder::select("runs", &["id"])
            .where_eq("status", "done")
            .build_chunked_in(DbBackendKind::Postgres, "id", &vals)
            .expect("chunked build");
        assert_eq!(chunks.len(), 2);
        assert_eq!(chunks[0].params.len(), MAX_SQL_BIND_PARAMS);
        assert_eq!(chunks[1].params.len(), 1 + 2);
        assert!(chunks[0].sql.contains("\"status\" = $1 AND \"id\" IN ($2, "));
        assert!(chunks[0].sql.ends_with("$900)"));
        assert!(chunks[1].sql.ends_with("\"id\" IN ($2, $3)"));

        let empty_chunks = SqlQueryBuilder::delete("runs")
            .build_chunked_in(DbBackendKind::Sqlite, "id", &[])
            .expect("empty chunked");
        assert!(empty_chunks.is_empty());
    }

    #[test]
    fn empty_where_in_renders_false_predicate() {
        let empty: [i64; 0] = [];
        let built = SqlQueryBuilder::select("runs", &["id"])
            .where_in("id", empty)
            .build(DbBackendKind::Sqlite)
            .expect("empty in");
        assert_eq!(built.sql, "SELECT \"id\" FROM \"runs\" WHERE 1 = 0");
        assert!(built.params.is_empty());
    }

    #[test]
    fn delete_and_prune_by_cutoff_reject_unsupported_clauses() {
        let prune = SqlQueryBuilder::prune_by_cutoff("outbox_item", "created_at", 12345)
            .where_eq("status", "done")
            .build(DbBackendKind::Postgres)
            .expect("prune sql");
        assert_eq!(prune.sql, "DELETE FROM \"outbox_item\" WHERE \"created_at\" < $1 AND \"status\" = $2");
        assert_eq!(prune.params, vec![SqlParam::Int(12345), SqlParam::Text("done".into())]);

        let err = SqlQueryBuilder::delete("outbox_item").limit(10).build(DbBackendKind::Sqlite).unwrap_err();
        assert_eq!(err, QueryBuildError::UnsupportedClauseForDelete);
    }

    #[test]
    fn cursor_page_from_overfetched_handles_exact_overfetched_and_zero_limit() {
        let page = CursorPage::from_overfetched(vec!["a", "b", "c"], 2, |item| (*item).to_owned());
        assert_eq!(page.items, vec!["a", "b"]);
        assert_eq!(page.next_cursor.as_deref(), Some("b"));
        assert!(page.has_more);

        let exact = CursorPage::from_overfetched(vec!["a", "b"], 2, |item| (*item).to_owned());
        assert_eq!(exact.items, vec!["a", "b"]);
        assert_eq!(exact.next_cursor, None);
        assert!(!exact.has_more);

        let zero = CursorPage::from_overfetched(vec!["a"], 0, |item| (*item).to_owned());
        assert!(zero.items.is_empty());
        assert_eq!(zero.next_cursor, None);
        assert!(zero.has_more);

        let empty = CursorPage::<String>::empty();
        assert!(empty.items.is_empty());
        assert_eq!(empty.next_cursor, None);
        assert!(!empty.has_more);
    }

    #[test]
    fn query_spec_in_memory_evaluation_matches_sql_semantics() {
        #[derive(Debug, Clone)]
        struct Row {
            id: &'static str,
            score: i64,
            deleted_at: Option<i64>,
            tag: &'static str,
        }

        let rows = [
            Row {
                id: "01",
                score: 10,
                deleted_at: None,
                tag: "a",
            },
            Row {
                id: "02",
                score: 20,
                deleted_at: None,
                tag: "b",
            },
            Row {
                id: "03",
                score: 20,
                deleted_at: None,
                tag: "a",
            },
            Row {
                id: "04",
                score: 30,
                deleted_at: Some(99),
                tag: "a",
            },
        ];

        let spec = QuerySpec::new()
            .where_is_null("deleted_at")
            .where_in("tag", vec!["a".to_owned(), "b".to_owned()])
            .where_gte("score", 10)
            .order_by("score", SortDir::Desc)
            .with_id_tiebreaker("id", SortDir::Asc);

        let lookup = |r: &Row, col: &'static str| match col {
            "id" => FilterValue::from(r.id),
            "score" => FilterValue::from(r.score),
            "deleted_at" => r.deleted_at.map_or(FilterValue::Null, FilterValue::Int),
            "tag" => FilterValue::from(r.tag),
            _ => FilterValue::Null,
        };

        let mut matched: Vec<&Row> = rows.iter().filter(|r| spec.matches_row(|c| lookup(r, c))).collect();
        matched.sort_by(|a, b| spec.compare_rows(*a, *b, lookup));
        let ids: Vec<&str> = matched.iter().map(|r| r.id).collect();
        assert_eq!(ids, vec!["02", "03", "01"]);

        // Applying the exact same QuerySpec to SqlQueryBuilder succeeds.
        let built = SqlQueryBuilder::select("rows", &["id"])
            .apply_spec(&spec)
            .expect("apply_spec")
            .build(DbBackendKind::Sqlite)
            .expect("build");
        assert_eq!(
            built.sql,
            "SELECT \"id\" FROM \"rows\" WHERE \"deleted_at\" IS NULL AND \"tag\" IN (?, ?) AND \"score\" >= ? ORDER BY \"score\" DESC, \"id\" ASC"
        );
    }

    #[tokio::test]
    async fn built_sqlite_queries_execute_end_to_end() {
        let pool = connect_sqlite_pool(&SqlitePoolConfig::in_memory()).await.unwrap();
        sqlx::query("CREATE TABLE items (id TEXT PRIMARY KEY, score BIGINT NOT NULL, note TEXT)")
            .execute(&pool)
            .await
            .unwrap();
        for (id, score, note) in [("a", 10_i64, None), ("b", 20, Some("hi")), ("c", 20, None)] {
            sqlx::query("INSERT INTO items (id, score, note) VALUES (?, ?, ?)")
                .bind(id)
                .bind(score)
                .bind(note)
                .execute(&pool)
                .await
                .unwrap();
        }

        let built = SqlQueryBuilder::select("items", &["id"])
            .where_is_null("note")
            .where_gte("score", 10)
            .order_by("score", SortDir::Desc)
            .with_id_tiebreaker("id", SortDir::Asc)
            .build(DbBackendKind::Sqlite)
            .unwrap();

        let mut q = sqlx::query_scalar::<_, String>(sqlx::AssertSqlSafe(built.sql));
        for p in built.params {
            q = match p {
                SqlParam::Text(v) => q.bind(v),
                SqlParam::Int(v) => q.bind(v),
                SqlParam::Bool(v) => q.bind(v),
                SqlParam::Null => q.bind(Option::<String>::None),
            };
        }
        let ids: Vec<String> = q.fetch_all(&pool).await.unwrap();
        assert_eq!(ids, vec!["c".to_owned(), "a".to_owned()]);

        pool.close().await;
    }
}
