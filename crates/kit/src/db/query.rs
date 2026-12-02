//! Backend-agnostic query specification ([`QuerySpec`] / [`CursorPage`]),
//! typed column predicates ([`Col`] / [`Predicate`]), and dialect-aware
//! parameterized SQL builder ([`SqlQueryBuilder`]).
//!
//! Designed with zero ORM entities:
//! - [`QuerySpec`], [`Predicate`], and [`CursorPage`] evaluate identically across
//!   in-memory, JSONL, and SQL storage backends, with deterministic [`OrderSpec`]
//!   tie-breaking.
//! - [`SqlQueryBuilder`] accepts only compile-time `&'static str` table and column
//!   identifiers (validated & quoted), renders `?` for [`DbBackendKind::Sqlite`] and
//!   `$1..$N` for [`DbBackendKind::Postgres`], and enforces [`MAX_SQL_BIND_PARAMS`]
//!   (`900`) with chunked `IN (...)` support.

use std::cmp::Ordering;
use std::fmt::Write as _;
use std::hash::{Hash, Hasher};
use std::marker::PhantomData;
use std::ops::{BitAnd, BitOr, Not};

use serde::{Deserialize, Serialize};

use crate::db::engine::DbBackendKind;
use crate::db::schema::MAX_SQL_BIND_PARAMS;

/// Escapes SQL `LIKE` wildcard characters (`\`, `%`, `_`) using `\` as the escape character.
pub fn escape_like(value: &str) -> String {
    let mut out = String::with_capacity(value.len());
    for ch in value.chars() {
        match ch {
            '\\' | '%' | '_' => {
                out.push('\\');
                out.push(ch);
            }
            _ => out.push(ch),
        }
    }
    out
}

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
    StartsWith,
    IsNull,
    IsNotNull,
}

impl FilterOp {
    const fn compare_sql(self) -> Option<&'static str> {
        match self {
            Self::Eq => Some("="),
            Self::Ne => Some("<>"),
            Self::Gt => Some(">"),
            Self::Gte => Some(">="),
            Self::Lt => Some("<"),
            Self::Lte => Some("<="),
            Self::In | Self::StartsWith | Self::IsNull | Self::IsNotNull => None,
        }
    }
}

/// Unified typed value for [`FilterExpr`] predicates and [`BuiltSql`] bind parameters.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub enum QueryValue {
    Text(String),
    Int(i64),
    Bool(bool),
    Null,
    TextList(Vec<String>),
    IntList(Vec<i64>),
}

impl QueryValue {
    /// Returns `true` if this value is a bindable scalar (`Text`, `Int`, `Bool`, or `Null`).
    pub const fn is_scalar(&self) -> bool {
        matches!(self, Self::Text(_) | Self::Int(_) | Self::Bool(_) | Self::Null)
    }

    /// Evaluates `self <op> target` using SQL-aligned null semantics
    /// (`Null` matches only `IsNull`, never `Eq`/`Ne`/ordering/`In`/`StartsWith`).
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
            FilterOp::StartsWith => match (self, target) {
                (Self::Text(lhs), Self::Text(rhs)) => lhs.starts_with(rhs.as_str()),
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

impl From<&str> for QueryValue {
    fn from(value: &str) -> Self {
        Self::Text(value.to_owned())
    }
}

impl From<String> for QueryValue {
    fn from(value: String) -> Self {
        Self::Text(value)
    }
}

impl From<i64> for QueryValue {
    fn from(value: i64) -> Self {
        Self::Int(value)
    }
}

impl From<i32> for QueryValue {
    fn from(value: i32) -> Self {
        Self::Int(i64::from(value))
    }
}

impl From<bool> for QueryValue {
    fn from(value: bool) -> Self {
        Self::Bool(value)
    }
}

impl From<Vec<String>> for QueryValue {
    fn from(value: Vec<String>) -> Self {
        Self::TextList(value)
    }
}

impl From<Vec<i64>> for QueryValue {
    fn from(value: Vec<i64>) -> Self {
        Self::IntList(value)
    }
}

impl<T: Into<Self>> From<Option<T>> for QueryValue {
    fn from(value: Option<T>) -> Self {
        match value {
            Some(v) => v.into(),
            None => Self::Null,
        }
    }
}

/// Associates a typed [`Col`] marker `T` with accepted scalar filter values.
pub trait ColValue<T> {
    fn into_query_value(self) -> QueryValue;
}

impl ColValue<&'static str> for &str {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Text(self.to_owned())
    }
}

impl ColValue<&'static str> for String {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Text(self)
    }
}

impl ColValue<&'static str> for &String {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Text(self.clone())
    }
}

impl ColValue<String> for &str {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Text(self.to_owned())
    }
}

impl ColValue<String> for String {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Text(self)
    }
}

impl ColValue<String> for &String {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Text(self.clone())
    }
}

impl ColValue<i64> for i64 {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Int(self)
    }
}

impl ColValue<i64> for i32 {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Int(i64::from(self))
    }
}

impl ColValue<bool> for bool {
    fn into_query_value(self) -> QueryValue {
        QueryValue::Bool(self)
    }
}

/// Associates a typed [`Col`] marker `T` with accepted `IN (...)` list values.
pub trait ColListValue<T> {
    fn into_query_list(self) -> QueryValue;
}

impl<I, S> ColListValue<&'static str> for I
where
    I: IntoIterator<Item = S>,
    S: AsRef<str>,
{
    fn into_query_list(self) -> QueryValue {
        QueryValue::TextList(self.into_iter().map(|s| s.as_ref().to_owned()).collect())
    }
}

impl<I, S> ColListValue<String> for I
where
    I: IntoIterator<Item = S>,
    S: AsRef<str>,
{
    fn into_query_list(self) -> QueryValue {
        QueryValue::TextList(self.into_iter().map(|s| s.as_ref().to_owned()).collect())
    }
}

impl<I, N> ColListValue<i64> for I
where
    I: IntoIterator<Item = N>,
    N: Into<i64>,
{
    fn into_query_list(self) -> QueryValue {
        QueryValue::IntList(self.into_iter().map(Into::into).collect())
    }
}

/// Compile-time typed column handle for building type-checked [`Predicate`] and [`OrderSpec`] clauses.
#[derive(Debug)]
pub struct Col<T> {
    name: &'static str,
    _ty: PhantomData<fn() -> T>,
}

impl<T> Copy for Col<T> {}

impl<T> Clone for Col<T> {
    fn clone(&self) -> Self {
        *self
    }
}

impl<T> PartialEq for Col<T> {
    fn eq(&self, other: &Self) -> bool {
        self.name == other.name
    }
}

impl<T> Eq for Col<T> {}

impl<T> Hash for Col<T> {
    fn hash<H: Hasher>(&self, state: &mut H) {
        self.name.hash(state);
    }
}

impl<T> Col<T> {
    pub const fn new(name: &'static str) -> Self {
        Self { name, _ty: PhantomData }
    }

    pub const fn name(self) -> &'static str {
        self.name
    }

    pub fn eq(self, val: impl ColValue<T>) -> Predicate {
        Predicate::Leaf(FilterExpr::eq(self.name, val.into_query_value()))
    }

    pub fn ne(self, val: impl ColValue<T>) -> Predicate {
        Predicate::Leaf(FilterExpr::ne(self.name, val.into_query_value()))
    }

    pub fn gt(self, val: impl ColValue<T>) -> Predicate {
        Predicate::Leaf(FilterExpr::gt(self.name, val.into_query_value()))
    }

    pub fn ge(self, val: impl ColValue<T>) -> Predicate {
        Predicate::Leaf(FilterExpr::gte(self.name, val.into_query_value()))
    }

    pub fn lt(self, val: impl ColValue<T>) -> Predicate {
        Predicate::Leaf(FilterExpr::lt(self.name, val.into_query_value()))
    }

    pub fn le(self, val: impl ColValue<T>) -> Predicate {
        Predicate::Leaf(FilterExpr::lte(self.name, val.into_query_value()))
    }

    pub fn in_list(self, vals: impl ColListValue<T>) -> Predicate {
        Predicate::Leaf(FilterExpr::is_in(self.name, vals.into_query_list()))
    }

    pub const fn is_null(self) -> Predicate {
        Predicate::Leaf(FilterExpr::is_null(self.name))
    }

    pub const fn is_not_null(self) -> Predicate {
        Predicate::Leaf(FilterExpr::is_not_null(self.name))
    }

    pub const fn asc(self) -> OrderSpec {
        OrderSpec::asc(self.name)
    }

    pub const fn desc(self) -> OrderSpec {
        OrderSpec::desc(self.name)
    }
}

impl Col<&'static str> {
    /// Matches rows where this text column begins with `prefix`.
    ///
    /// Evaluates via [`str::starts_with`] in memory and `"col" LIKE ? ESCAPE '\'` in SQL.
    pub fn starts_with(self, prefix: impl AsRef<str>) -> Predicate {
        Predicate::Leaf(FilterExpr::starts_with(self.name, prefix.as_ref()))
    }
}

/// Single typed filter predicate targeting a compile-time column name.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FilterExpr {
    pub column: &'static str,
    pub op: FilterOp,
    pub value: QueryValue,
}

impl FilterExpr {
    pub fn new(column: &'static str, op: FilterOp, value: impl Into<QueryValue>) -> Self {
        Self {
            column,
            op,
            value: value.into(),
        }
    }

    pub fn eq(column: &'static str, value: impl Into<QueryValue>) -> Self {
        Self::new(column, FilterOp::Eq, value)
    }

    pub fn ne(column: &'static str, value: impl Into<QueryValue>) -> Self {
        Self::new(column, FilterOp::Ne, value)
    }

    pub fn gt(column: &'static str, value: impl Into<QueryValue>) -> Self {
        Self::new(column, FilterOp::Gt, value)
    }

    pub fn gte(column: &'static str, value: impl Into<QueryValue>) -> Self {
        Self::new(column, FilterOp::Gte, value)
    }

    pub fn lt(column: &'static str, value: impl Into<QueryValue>) -> Self {
        Self::new(column, FilterOp::Lt, value)
    }

    pub fn lte(column: &'static str, value: impl Into<QueryValue>) -> Self {
        Self::new(column, FilterOp::Lte, value)
    }

    pub fn is_in(column: &'static str, value: impl Into<QueryValue>) -> Self {
        Self::new(column, FilterOp::In, value)
    }

    pub fn starts_with(column: &'static str, prefix: impl Into<String>) -> Self {
        Self {
            column,
            op: FilterOp::StartsWith,
            value: QueryValue::Text(prefix.into()),
        }
    }

    pub const fn is_null(column: &'static str) -> Self {
        Self {
            column,
            op: FilterOp::IsNull,
            value: QueryValue::Null,
        }
    }

    pub const fn is_not_null(column: &'static str) -> Self {
        Self {
            column,
            op: FilterOp::IsNotNull,
            value: QueryValue::Null,
        }
    }

    pub fn matches(&self, actual: &QueryValue) -> bool {
        actual.matches(self.op, &self.value)
    }

    pub fn validate(&self) -> Result<(), QueryBuildError> {
        match self.op {
            FilterOp::IsNull | FilterOp::IsNotNull => Ok(()),
            FilterOp::In => match self.value {
                QueryValue::TextList(_) | QueryValue::IntList(_) => Ok(()),
                _ => Err(QueryBuildError::InvalidFilterValue {
                    column: self.column,
                    op: self.op,
                }),
            },
            FilterOp::StartsWith => match self.value {
                QueryValue::Text(_) => Ok(()),
                _ => Err(QueryBuildError::InvalidFilterValue {
                    column: self.column,
                    op: self.op,
                }),
            },
            FilterOp::Eq | FilterOp::Ne | FilterOp::Gt | FilterOp::Gte | FilterOp::Lt | FilterOp::Lte => {
                if self.value.is_scalar() {
                    Ok(())
                } else {
                    Err(QueryBuildError::InvalidFilterValue {
                        column: self.column,
                        op: self.op,
                    })
                }
            }
        }
    }

    fn param_count(&self) -> usize {
        match self.op {
            FilterOp::IsNull | FilterOp::IsNotNull => 0,
            FilterOp::In => match &self.value {
                QueryValue::TextList(xs) => xs.len(),
                QueryValue::IntList(xs) => xs.len(),
                _ => 0,
            },
            FilterOp::Eq | FilterOp::Ne | FilterOp::Gt | FilterOp::Gte | FilterOp::Lt | FilterOp::Lte | FilterOp::StartsWith => 1,
        }
    }
}

/// Composable boolean predicate tree supporting `&`, `|`, and `!`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Predicate {
    Leaf(FilterExpr),
    And(Vec<Predicate>),
    Or(Vec<Predicate>),
    Not(Box<Predicate>),
}

impl Predicate {
    /// Evaluates this predicate tree against an in-memory row field accessor.
    pub fn matches_row<F>(&self, lookup: &F) -> bool
    where
        F: Fn(&'static str) -> QueryValue,
    {
        match self {
            Self::Leaf(expr) => expr.matches(&lookup(expr.column)),
            Self::And(preds) => preds.iter().all(|p| p.matches_row(lookup)),
            Self::Or(preds) => preds.iter().any(|p| p.matches_row(lookup)),
            Self::Not(inner) => !inner.matches_row(lookup),
        }
    }

    /// Visits every leaf [`FilterExpr`] in depth-first order, short-circuiting on error.
    pub fn try_visit_leaves<E>(&self, f: &mut impl FnMut(&FilterExpr) -> Result<(), E>) -> Result<(), E> {
        match self {
            Self::Leaf(expr) => f(expr),
            Self::And(preds) | Self::Or(preds) => {
                for p in preds {
                    p.try_visit_leaves(f)?;
                }
                Ok(())
            }
            Self::Not(inner) => inner.try_visit_leaves(f),
        }
    }

    pub fn validate(&self) -> Result<(), QueryBuildError> {
        self.try_visit_leaves(&mut FilterExpr::validate)
    }

    fn param_count(&self) -> usize {
        match self {
            Self::Leaf(expr) => expr.param_count(),
            Self::And(preds) | Self::Or(preds) => preds.iter().map(Self::param_count).sum(),
            Self::Not(inner) => inner.param_count(),
        }
    }

    fn is_parenthesized(&self) -> bool {
        match self {
            Self::And(preds) | Self::Or(preds) => preds.len() > 1,
            Self::Leaf(_) | Self::Not(_) => false,
        }
    }
}

impl From<FilterExpr> for Predicate {
    fn from(expr: FilterExpr) -> Self {
        Self::Leaf(expr)
    }
}

impl BitAnd for Predicate {
    type Output = Self;

    fn bitand(self, rhs: Self) -> Self::Output {
        match (self, rhs) {
            (Self::And(mut lhs), Self::And(rhs)) => {
                lhs.extend(rhs);
                Self::And(lhs)
            }
            (Self::And(mut lhs), rhs) => {
                lhs.push(rhs);
                Self::And(lhs)
            }
            (lhs, Self::And(mut rhs)) => {
                rhs.insert(0, lhs);
                Self::And(rhs)
            }
            (lhs, rhs) => Self::And(vec![lhs, rhs]),
        }
    }
}

impl BitOr for Predicate {
    type Output = Self;

    fn bitor(self, rhs: Self) -> Self::Output {
        match (self, rhs) {
            (Self::Or(mut lhs), Self::Or(rhs)) => {
                lhs.extend(rhs);
                Self::Or(lhs)
            }
            (Self::Or(mut lhs), rhs) => {
                lhs.push(rhs);
                Self::Or(lhs)
            }
            (lhs, Self::Or(mut rhs)) => {
                rhs.insert(0, lhs);
                Self::Or(rhs)
            }
            (lhs, rhs) => Self::Or(vec![lhs, rhs]),
        }
    }
}

impl Not for Predicate {
    type Output = Self;

    fn not(self) -> Self::Output {
        Self::Not(Box::new(self))
    }
}

/// Backend-agnostic query specification shareable across in-memory, JSONL, and SQL backends.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct QuerySpec {
    pub predicates: Vec<Predicate>,
    pub order_by: Vec<OrderSpec>,
    pub limit: Option<usize>,
    pub offset: Option<usize>,
    pub cursor: Option<String>,
}

impl QuerySpec {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn filter(mut self, expr: impl Into<Predicate>) -> Self {
        self.predicates.push(expr.into());
        self
    }

    pub fn where_pred(mut self, pred: Predicate) -> Self {
        self.predicates.push(pred);
        self
    }

    pub fn where_eq(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.filter(FilterExpr::eq(col, val))
    }

    pub fn where_ne(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.filter(FilterExpr::ne(col, val))
    }

    pub fn where_gt(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.filter(FilterExpr::gt(col, val))
    }

    pub fn where_gte(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.filter(FilterExpr::gte(col, val))
    }

    pub fn where_lt(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.filter(FilterExpr::lt(col, val))
    }

    pub fn where_lte(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.filter(FilterExpr::lte(col, val))
    }

    pub fn where_in(self, col: &'static str, vals: impl Into<QueryValue>) -> Self {
        self.filter(FilterExpr::is_in(col, vals))
    }

    pub fn where_starts_with(self, col: &'static str, prefix: impl Into<String>) -> Self {
        self.filter(FilterExpr::starts_with(col, prefix))
    }

    pub fn where_is_null(self, col: &'static str) -> Self {
        self.filter(FilterExpr::is_null(col))
    }

    pub fn where_is_not_null(self, col: &'static str) -> Self {
        self.filter(FilterExpr::is_not_null(col))
    }

    /// Conditionally transforms this specification when `condition` is `true`.
    pub fn when(self, condition: bool, f: impl FnOnce(Self) -> Self) -> Self {
        if condition { f(self) } else { self }
    }

    /// Conditionally transforms this specification when `opt` is `Some(v)`.
    pub fn when_some<V>(self, opt: Option<V>, f: impl FnOnce(Self, V) -> Self) -> Self {
        match opt {
            Some(v) => f(self, v),
            None => self,
        }
    }

    pub fn order_by(mut self, col: &'static str, dir: SortDir) -> Self {
        self.order_by.push(OrderSpec::new(col, dir));
        self
    }

    pub fn order(mut self, spec: OrderSpec) -> Self {
        self.order_by.push(spec);
        self
    }

    pub fn latest(self, col: &'static str) -> Self {
        self.order_by(col, SortDir::Desc)
    }

    pub fn oldest(self, col: &'static str) -> Self {
        self.order_by(col, SortDir::Asc)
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

    /// Evaluates all predicates against an in-memory row field accessor.
    pub fn matches_row<F>(&self, lookup: F) -> bool
    where
        F: Fn(&'static str) -> QueryValue,
    {
        self.predicates.iter().all(|pred| pred.matches_row(&lookup))
    }

    /// Compares two in-memory rows according to `self.order_by`.
    pub fn compare_rows<T, F>(&self, lhs: &T, rhs: &T, lookup: F) -> Ordering
    where
        F: Fn(&T, &'static str) -> QueryValue,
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

    /// Transforms each item in this page while preserving `next_cursor` and `has_more`.
    pub fn map<U>(self, f: impl FnMut(T) -> U) -> CursorPage<U> {
        CursorPage {
            items: self.items.into_iter().map(f).collect(),
            next_cursor: self.next_cursor,
            has_more: self.has_more,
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

/// Rendered parameterized SQL statement and its ordered bind parameters.
///
/// All values in `params` are validated scalars (`Text`, `Int`, `Bool`, or `Null`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BuiltSql {
    pub sql: String,
    pub params: Vec<QueryValue>,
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

/// Dialect-aware parameterized SQL builder using compile-time `&'static str` identifiers.
#[derive(Debug, Clone)]
pub struct SqlQueryBuilder {
    kind: QueryKind,
    table: &'static str,
    predicates: Vec<Predicate>,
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

    /// Appends a composable [`Predicate`] (`&`, `|`, `!`, or typed [`Col`] leaf).
    pub fn where_pred(mut self, pred: Predicate) -> Self {
        self.predicates.push(pred);
        self
    }

    pub fn where_eq(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::eq(col, val)))
    }

    pub fn where_ne(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::ne(col, val)))
    }

    pub fn where_gt(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::gt(col, val)))
    }

    pub fn where_gte(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::gte(col, val)))
    }

    pub fn where_lt(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::lt(col, val)))
    }

    pub fn where_lte(self, col: &'static str, val: impl Into<QueryValue>) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::lte(col, val)))
    }

    pub fn where_starts_with(self, col: &'static str, prefix: impl Into<String>) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::starts_with(col, prefix)))
    }

    pub fn where_is_null(self, col: &'static str) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::is_null(col)))
    }

    pub fn where_is_not_null(self, col: &'static str) -> Self {
        self.where_pred(Predicate::Leaf(FilterExpr::is_not_null(col)))
    }

    /// Adds a `col IN (...)` predicate.
    ///
    /// An empty iterator renders `1 = 0` so the statement stays valid SQL.
    /// Exceeding [`MAX_SQL_BIND_PARAMS`] (`900`) returns [`QueryBuildError::TooManyBindParams`]
    /// at [`Self::build`] time; use [`Self::build_chunked_in`] for larger sets.
    pub fn where_in<I, P>(self, col: &'static str, vals: I) -> Self
    where
        I: IntoIterator<Item = P>,
        P: Into<QueryValue>,
    {
        let list = collect_in_list(vals);
        self.where_pred(Predicate::Leaf(FilterExpr::is_in(col, list)))
    }

    /// Conditionally transforms this builder when `condition` is `true`.
    pub fn when(self, condition: bool, f: impl FnOnce(Self) -> Self) -> Self {
        if condition { f(self) } else { self }
    }

    /// Conditionally transforms this builder when `opt` is `Some(v)`.
    pub fn when_some<V>(self, opt: Option<V>, f: impl FnOnce(Self, V) -> Self) -> Self {
        match opt {
            Some(v) => f(self, v),
            None => self,
        }
    }

    /// Applies all predicates, ordering, limit, and offset from a backend-agnostic [`QuerySpec`].
    pub fn apply_spec(mut self, spec: &QuerySpec) -> Result<Self, QueryBuildError> {
        for pred in &spec.predicates {
            pred.validate()?;
            self = self.where_pred(pred.clone());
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

    pub fn order(mut self, spec: OrderSpec) -> Self {
        self.order_by.push(spec);
        self
    }

    pub fn latest(self, col: &'static str) -> Self {
        self.order_by(col, SortDir::Desc)
    }

    pub fn oldest(self, col: &'static str) -> Self {
        self.order_by(col, SortDir::Asc)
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

        for pred in &self.predicates {
            pred.validate()?;
        }

        let total_params: usize = self.predicates.iter().map(Predicate::param_count).sum();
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
                render_predicate(pred, backend, &mut sql, &mut params)?;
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
    pub fn build_chunked_in(self, backend: DbBackendKind, col: &'static str, vals: &[QueryValue]) -> Result<Vec<BuiltSql>, QueryBuildError> {
        validate_ident(self.table)?;
        validate_ident(col)?;
        if vals.is_empty() {
            return Ok(Vec::new());
        }
        let base_params: usize = self.predicates.iter().map(Predicate::param_count).sum();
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

fn collect_in_list<I, P>(vals: I) -> QueryValue
where
    I: IntoIterator<Item = P>,
    P: Into<QueryValue>,
{
    let mut iter = vals.into_iter().map(Into::into);
    let Some(first) = iter.next() else {
        return QueryValue::TextList(Vec::new());
    };
    match first {
        QueryValue::Text(s) => {
            let mut out = vec![s];
            for item in iter {
                match item {
                    QueryValue::Text(s) => out.push(s),
                    _ => return QueryValue::Null,
                }
            }
            QueryValue::TextList(out)
        }
        QueryValue::Int(i) => {
            let mut out = vec![i];
            for item in iter {
                match item {
                    QueryValue::Int(i) => out.push(i),
                    _ => return QueryValue::Null,
                }
            }
            QueryValue::IntList(out)
        }
        _ => QueryValue::Null,
    }
}

fn render_predicate(pred: Predicate, backend: DbBackendKind, sql: &mut String, params: &mut Vec<QueryValue>) -> Result<(), QueryBuildError> {
    match pred {
        Predicate::Leaf(expr) => render_filter_expr(expr, backend, sql, params),
        Predicate::And(preds) => render_compound(preds, " AND ", "1 = 1", backend, sql, params),
        Predicate::Or(preds) => render_compound(preds, " OR ", "1 = 0", backend, sql, params),
        Predicate::Not(inner) => {
            if inner.is_parenthesized() {
                sql.push_str("NOT ");
                render_predicate(*inner, backend, sql, params)
            } else {
                sql.push_str("NOT (");
                render_predicate(*inner, backend, sql, params)?;
                sql.push(')');
                Ok(())
            }
        }
    }
}

fn render_compound(
    preds: Vec<Predicate>,
    sep: &'static str,
    empty_sql: &'static str,
    backend: DbBackendKind,
    sql: &mut String,
    params: &mut Vec<QueryValue>,
) -> Result<(), QueryBuildError> {
    match preds.len() {
        0 => {
            sql.push_str(empty_sql);
            Ok(())
        }
        1 => {
            let only = preds.into_iter().next().expect("len == 1");
            render_predicate(only, backend, sql, params)
        }
        _ => {
            sql.push('(');
            for (idx, pred) in preds.into_iter().enumerate() {
                if idx > 0 {
                    sql.push_str(sep);
                }
                render_predicate(pred, backend, sql, params)?;
            }
            sql.push(')');
            Ok(())
        }
    }
}

fn render_filter_expr(expr: FilterExpr, backend: DbBackendKind, sql: &mut String, params: &mut Vec<QueryValue>) -> Result<(), QueryBuildError> {
    validate_ident(expr.column)?;
    match expr.op {
        FilterOp::IsNull => {
            let _ = write!(sql, "\"{}\" IS NULL", expr.column);
            Ok(())
        }
        FilterOp::IsNotNull => {
            let _ = write!(sql, "\"{}\" IS NOT NULL", expr.column);
            Ok(())
        }
        FilterOp::StartsWith => {
            let QueryValue::Text(prefix) = expr.value else {
                return Err(QueryBuildError::InvalidFilterValue {
                    column: expr.column,
                    op: expr.op,
                });
            };
            let ph = next_placeholder(backend, params.len() + 1);
            let _ = write!(sql, "\"{}\" LIKE {ph} ESCAPE '\\'", expr.column);
            params.push(QueryValue::Text(format!("{}%", escape_like(&prefix))));
            Ok(())
        }
        FilterOp::In => match expr.value {
            QueryValue::TextList(xs) => render_in_list(expr.column, xs.into_iter().map(QueryValue::Text), backend, sql, params),
            QueryValue::IntList(xs) => render_in_list(expr.column, xs.into_iter().map(QueryValue::Int), backend, sql, params),
            _ => Err(QueryBuildError::InvalidFilterValue {
                column: expr.column,
                op: expr.op,
            }),
        },
        FilterOp::Eq | FilterOp::Ne | FilterOp::Gt | FilterOp::Gte | FilterOp::Lt | FilterOp::Lte => {
            if !expr.value.is_scalar() {
                return Err(QueryBuildError::InvalidFilterValue {
                    column: expr.column,
                    op: expr.op,
                });
            }
            let op_sql = expr.op.compare_sql().expect("compare op has SQL");
            let ph = next_placeholder(backend, params.len() + 1);
            let _ = write!(sql, "\"{}\" {op_sql} {ph}", expr.column);
            params.push(expr.value);
            Ok(())
        }
    }
}

fn render_in_list<I>(column: &'static str, values: I, backend: DbBackendKind, sql: &mut String, params: &mut Vec<QueryValue>) -> Result<(), QueryBuildError>
where
    I: ExactSizeIterator<Item = QueryValue>,
{
    if values.len() == 0 {
        sql.push_str("1 = 0");
        return Ok(());
    }
    let _ = write!(sql, "\"{column}\" IN (");
    for (i, val) in values.enumerate() {
        if i > 0 {
            sql.push_str(", ");
        }
        let ph = next_placeholder(backend, params.len() + 1);
        sql.push_str(&ph);
        params.push(val);
    }
    sql.push(')');
    Ok(())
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
            .latest("created_at")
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
                QueryValue::Text("open".into()),
                QueryValue::Text("archived".into()),
                QueryValue::Int(2),
                QueryValue::Int(1_700_000_000),
                QueryValue::Text("core".into()),
                QueryValue::Text("infra".into()),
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
    fn typed_col_and_composable_predicates_match_in_memory_and_sql() {
        const STATUS: Col<&'static str> = Col::new("status");
        const TITLE: Col<&'static str> = Col::new("title");
        const SCORE: Col<i64> = Col::new("score");
        const ACTIVE: Col<bool> = Col::new("active");

        let pred = ((STATUS.eq("open") | STATUS.eq("review")) & !ACTIVE.eq(false)) & (SCORE.ge(10) | TITLE.starts_with("100%_fix\\"));

        let sqlite = SqlQueryBuilder::select("issues", &["id"])
            .where_pred(pred.clone())
            .build(DbBackendKind::Sqlite)
            .expect("sqlite");
        assert_eq!(
            sqlite.sql,
            "SELECT \"id\" FROM \"issues\" WHERE ((\"status\" = ? OR \"status\" = ?) AND NOT (\"active\" = ?) AND (\"score\" >= ? OR \"title\" LIKE ? ESCAPE '\\'))"
        );
        assert_eq!(
            sqlite.params,
            vec![
                QueryValue::Text("open".into()),
                QueryValue::Text("review".into()),
                QueryValue::Bool(false),
                QueryValue::Int(10),
                QueryValue::Text("100\\%\\_fix\\\\%".into()),
            ]
        );

        let pg = SqlQueryBuilder::select("issues", &["id"])
            .where_pred(pred.clone())
            .build(DbBackendKind::Postgres)
            .expect("postgres");
        assert_eq!(
            pg.sql,
            "SELECT \"id\" FROM \"issues\" WHERE ((\"status\" = $1 OR \"status\" = $2) AND NOT (\"active\" = $3) AND (\"score\" >= $4 OR \"title\" LIKE $5 ESCAPE '\\'))"
        );
        assert_eq!(pg.params, sqlite.params);

        let row_match_score = |col: &'static str| match col {
            "status" => QueryValue::from("review"),
            "active" => QueryValue::from(true),
            "score" => QueryValue::from(15_i64),
            "title" => QueryValue::from("other"),
            _ => QueryValue::Null,
        };
        assert!(pred.matches_row(&row_match_score));

        let row_match_prefix = |col: &'static str| match col {
            "status" => QueryValue::from("open"),
            "active" => QueryValue::from(true),
            "score" => QueryValue::from(1_i64),
            "title" => QueryValue::from("100%_fix\\now"),
            _ => QueryValue::Null,
        };
        assert!(pred.matches_row(&row_match_prefix));

        let row_inactive = |col: &'static str| match col {
            "status" => QueryValue::from("open"),
            "active" => QueryValue::from(false),
            "score" => QueryValue::from(50_i64),
            "title" => QueryValue::from("100%_fix\\now"),
            _ => QueryValue::Null,
        };
        assert!(!pred.matches_row(&row_inactive));
    }

    #[test]
    fn fluent_when_when_some_latest_oldest_and_cursor_map() {
        const PRIORITY: Col<i64> = Col::new("priority");
        let spec = QuerySpec::new()
            .when(true, |q| q.where_eq("status", "open"))
            .when(false, |q| q.where_eq("status", "closed"))
            .when_some(Some(3_i64), |q, min_p| q.where_pred(PRIORITY.ge(min_p)))
            .when_some(Option::<&str>::None, |q, team| q.where_eq("team", team))
            .oldest("created_at");

        let built = SqlQueryBuilder::select("issues", &["id"])
            .apply_spec(&spec)
            .expect("apply")
            .when(true, |b| b.limit(5))
            .when_some(Some(10usize), SqlQueryBuilder::offset)
            .build(DbBackendKind::Sqlite)
            .expect("build");
        assert_eq!(
            built.sql,
            "SELECT \"id\" FROM \"issues\" WHERE \"status\" = ? AND \"priority\" >= ? ORDER BY \"created_at\" ASC LIMIT 5 OFFSET 10"
        );
        assert_eq!(built.params, vec![QueryValue::Text("open".into()), QueryValue::Int(3)]);

        let page = CursorPage::from_overfetched(vec![1_i64, 2, 3], 2, |n| n.to_string()).map(|n| n * 10);
        assert_eq!(page.items, vec![10, 20]);
        assert_eq!(page.next_cursor.as_deref(), Some("2"));
        assert!(page.has_more);
    }

    #[test]
    fn option_from_impl_maps_none_to_null() {
        assert_eq!(QueryValue::from(Some("abc")), QueryValue::Text("abc".into()));
        assert_eq!(QueryValue::from(Option::<&str>::None), QueryValue::Null);
        assert_eq!(QueryValue::from(Some(42_i64)), QueryValue::Int(42));
        assert_eq!(QueryValue::from(Option::<i64>::None), QueryValue::Null);
        assert_eq!(QueryValue::from(Some(true)), QueryValue::Bool(true));
        assert_eq!(QueryValue::from(Option::<bool>::None), QueryValue::Null);
    }

    #[test]
    fn tiebreaker_does_not_duplicate_existing_id_column() {
        let spec = QuerySpec::new().latest("updated_at").oldest("id").with_id_tiebreaker("id", SortDir::Desc);
        assert_eq!(spec.order_by, vec![OrderSpec::desc("updated_at"), OrderSpec::asc("id")]);

        let added = QuerySpec::new().latest("updated_at").with_id_tiebreaker("id", SortDir::Desc);
        assert_eq!(added.order_by, vec![OrderSpec::desc("updated_at"), OrderSpec::desc("id")]);
    }

    #[test]
    fn where_in_enforces_900_param_cap_and_build_chunked_in_splits() {
        let vals: Vec<QueryValue> = (0..901_i64).map(QueryValue::Int).collect();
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
        assert_eq!(prune.params, vec![QueryValue::Int(12345), QueryValue::Text("done".into())]);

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
            .latest("score")
            .with_id_tiebreaker("id", SortDir::Asc);

        let lookup = |r: &Row, col: &'static str| match col {
            "id" => QueryValue::from(r.id),
            "score" => QueryValue::from(r.score),
            "deleted_at" => QueryValue::from(r.deleted_at),
            "tag" => QueryValue::from(r.tag),
            _ => QueryValue::Null,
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
        for (id, score, note) in [("a", 10_i64, None), ("b", 20, Some("hi_50%")), ("c", 20, None)] {
            sqlx::query("INSERT INTO items (id, score, note) VALUES (?, ?, ?)")
                .bind(id)
                .bind(score)
                .bind(note)
                .execute(&pool)
                .await
                .unwrap();
        }

        const NOTE: Col<&'static str> = Col::new("note");
        const SCORE: Col<i64> = Col::new("score");

        let built = SqlQueryBuilder::select("items", &["id"])
            .where_pred(NOTE.is_null() & SCORE.ge(10))
            .latest("score")
            .with_id_tiebreaker("id", SortDir::Asc)
            .build(DbBackendKind::Sqlite)
            .unwrap();

        let mut q = sqlx::query_scalar::<_, String>(sqlx::AssertSqlSafe(built.sql));
        for p in built.params {
            q = match p {
                QueryValue::Text(v) => q.bind(v),
                QueryValue::Int(v) => q.bind(v),
                QueryValue::Bool(v) => q.bind(v),
                QueryValue::Null => q.bind(Option::<String>::None),
                QueryValue::TextList(_) | QueryValue::IntList(_) => unreachable!("validated scalar"),
            };
        }
        let ids: Vec<String> = q.fetch_all(&pool).await.unwrap();
        assert_eq!(ids, vec!["c".to_owned(), "a".to_owned()]);

        // Verify escaped LIKE prefix query end-to-end on SQLite.
        let prefix_built = SqlQueryBuilder::select("items", &["id"])
            .where_pred(NOTE.starts_with("hi_50%"))
            .build(DbBackendKind::Sqlite)
            .unwrap();
        let mut pq = sqlx::query_scalar::<_, String>(sqlx::AssertSqlSafe(prefix_built.sql));
        for p in prefix_built.params {
            pq = match p {
                QueryValue::Text(v) => pq.bind(v),
                _ => unreachable!(),
            };
        }
        let prefix_ids: Vec<String> = pq.fetch_all(&pool).await.unwrap();
        assert_eq!(prefix_ids, vec!["b".to_owned()]);

        pool.close().await;
    }
}
