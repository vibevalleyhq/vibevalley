//! Unified `QuerySpec` / `CursorPage` / `SqlQueryBuilder` execution engine shared by
//! `MemoryStorage` (`MemoryState`), `JsonlStorage`, and `SeaOrmStorage`.

use std::cmp::Ordering;

use vibevalley_kit::db::engine::DbBackendKind;
use vibevalley_kit::db::query::{
    BuiltSql, Col, CursorPage, FilterExpr, FilterOp, OrderSpec, Predicate, QueryBuildError, QuerySpec, QueryValue, SortDir, SqlQueryBuilder, with_id_tiebreaker,
};

use crate::durable::{Conversation, Document, Entry, Error, Result, Signal, Submission, Task, TaskStatus, WaitMode};

/// Typed column handles for `durable_task` queries.
pub(crate) mod task_col {
    use super::Col;

    pub const ID: Col<&'static str> = Col::new("id");
    pub const CONVERSATION_ID: Col<&'static str> = Col::new("conversation_id");
    pub const OWNER_TASK_ID: Col<&'static str> = Col::new("owner_task_id");
    pub const STATUS: Col<&'static str> = Col::new("status");
    pub const CREATED_AT_MS: Col<i64> = Col::new("created_at_ms");
}

/// Typed column handles for `durable_signal` queries.
pub(crate) mod signal_col {
    use super::Col;

    pub const TASK_ID: Col<&'static str> = Col::new("task_id");
    pub const CONSUMED: Col<bool> = Col::new("consumed");
    pub const INSERT_SEQ: Col<i64> = Col::new("insert_seq");
}

#[derive(Debug, Clone, Copy)]
pub(crate) struct EntityQuerySchema {
    pub table: &'static str,
    pub select_columns: &'static [&'static str],
    pub queryable_columns: &'static [&'static str],
    pub default_order: &'static [OrderSpec],
    pub tiebreakers: &'static [&'static str],
}

pub(crate) const CONVERSATION_SCHEMA: EntityQuerySchema = EntityQuerySchema {
    table: "durable_conversation",
    select_columns: &[
        "id",
        "owner_task_id",
        "parent_id",
        "fork_entry_seq",
        "head_seq",
        "next_seq",
        "provider_affinity",
        "metadata_json",
        "created_at_ms",
        "updated_at_ms",
    ],
    queryable_columns: &[
        "id",
        "owner_task_id",
        "parent_id",
        "fork_entry_seq",
        "head_seq",
        "next_seq",
        "provider_affinity",
        "created_at_ms",
        "updated_at_ms",
    ],
    default_order: &[OrderSpec::asc("created_at_ms"), OrderSpec::asc("id")],
    tiebreakers: &["id"],
};

pub(crate) const TASK_SCHEMA: EntityQuerySchema = EntityQuerySchema {
    table: "durable_task",
    select_columns: &[
        "id",
        "conversation_id",
        "owner_task_id",
        "dedup_key",
        "kind",
        "is_model_task",
        "status",
        "terminal_reason",
        "restart_count",
        "restart_limit",
        "phase_name",
        "checkpoint_json",
        "wake_until_ms",
        "wait_mode",
        "wait_task_ids_json",
        "wait_signal_name",
        "memo_json",
        "result_json",
        "error_text",
        "created_at_ms",
        "updated_at_ms",
    ],
    queryable_columns: &[
        "id",
        "conversation_id",
        "owner_task_id",
        "dedup_key",
        "kind",
        "is_model_task",
        "status",
        "terminal_reason",
        "restart_count",
        "restart_limit",
        "phase_name",
        "wake_until_ms",
        "wait_mode",
        "wait_signal_name",
        "created_at_ms",
        "updated_at_ms",
    ],
    default_order: &[task_col::CREATED_AT_MS.asc(), task_col::ID.asc()],
    tiebreakers: &["id"],
};

pub(crate) const SUBMISSION_SCHEMA: EntityQuerySchema = EntityQuerySchema {
    table: "durable_submission",
    select_columns: &[
        "id",
        "conversation_id",
        "request_id",
        "kind",
        "status",
        "payload_json",
        "notify_task_id",
        "result_json",
        "created_at_ms",
        "updated_at_ms",
    ],
    queryable_columns: &[
        "id",
        "conversation_id",
        "request_id",
        "kind",
        "status",
        "notify_task_id",
        "created_at_ms",
        "updated_at_ms",
    ],
    default_order: &[OrderSpec::asc("created_at_ms"), OrderSpec::asc("id")],
    tiebreakers: &["id"],
};

pub(crate) const ENTRY_SCHEMA: EntityQuerySchema = EntityQuerySchema {
    table: "durable_entry",
    select_columns: &["conversation_id", "seq", "kind", "payload_json", "created_at_ms"],
    queryable_columns: &["conversation_id", "seq", "kind", "created_at_ms"],
    default_order: &[OrderSpec::asc("conversation_id"), OrderSpec::asc("seq")],
    tiebreakers: &["conversation_id", "seq"],
};

pub(crate) const DOCUMENT_SCHEMA: EntityQuerySchema = EntityQuerySchema {
    table: "durable_document",
    select_columns: &["scope_kind", "scope_id", "doc_kind", "rev", "state_json", "updated_at_ms"],
    queryable_columns: &["scope_kind", "scope_id", "doc_kind", "rev", "updated_at_ms"],
    default_order: &[OrderSpec::asc("scope_kind"), OrderSpec::asc("scope_id"), OrderSpec::asc("doc_kind")],
    tiebreakers: &["scope_kind", "scope_id", "doc_kind"],
};

pub(crate) const SIGNAL_SCHEMA: EntityQuerySchema = EntityQuerySchema {
    table: "durable_signal",
    select_columns: &[
        "id",
        "insert_seq",
        "task_id",
        "signal_name",
        "signal_key",
        "payload_json",
        "consumed",
        "consumed_at_ms",
        "created_at_ms",
    ],
    queryable_columns: &[
        "id",
        "insert_seq",
        "task_id",
        "signal_name",
        "signal_key",
        "consumed",
        "consumed_at_ms",
        "created_at_ms",
    ],
    default_order: &[signal_col::INSERT_SEQ.asc(), OrderSpec::asc("id")],
    tiebreakers: &["id"],
};

pub(crate) fn conversation_field(c: &Conversation, col: &'static str) -> QueryValue {
    match col {
        "id" => QueryValue::from(c.id.as_str()),
        "owner_task_id" => QueryValue::from(c.owner_task_id.as_str()),
        "parent_id" => QueryValue::from(c.parent_id.as_str()),
        "fork_entry_seq" => QueryValue::Int(c.fork_entry_seq),
        "head_seq" => QueryValue::Int(c.head_seq),
        "next_seq" => QueryValue::Int(c.next_seq),
        "provider_affinity" => QueryValue::from(c.provider_affinity.as_str()),
        "created_at_ms" => QueryValue::Int(c.created_at_ms),
        "updated_at_ms" => QueryValue::Int(c.updated_at_ms),
        _ => QueryValue::Null,
    }
}

pub(crate) fn task_field(t: &Task, col: &'static str) -> QueryValue {
    match col {
        "id" => QueryValue::from(t.id.as_str()),
        "conversation_id" => QueryValue::from(t.conversation_id.as_str()),
        "owner_task_id" => QueryValue::from(t.owner_task_id.as_str()),
        "dedup_key" => QueryValue::from(t.dedup_key.as_str()),
        "kind" => QueryValue::from(t.kind.as_str()),
        "is_model_task" => QueryValue::Bool(t.is_model_task),
        "status" => QueryValue::from(t.status.as_str()),
        "terminal_reason" => QueryValue::from(t.terminal_reason.as_str()),
        "restart_count" => QueryValue::Int(i64::from(t.restart_count)),
        "restart_limit" => QueryValue::Int(i64::from(t.restart_limit)),
        "phase_name" => QueryValue::from(t.phase_name.as_str()),
        "wake_until_ms" => QueryValue::Int(t.wake_until_ms),
        "wait_mode" => QueryValue::from(t.wait_mode.map_or("", WaitMode::as_str)),
        "wait_signal_name" => QueryValue::from(t.wait_signal_name.as_str()),
        "created_at_ms" => QueryValue::Int(t.created_at_ms),
        "updated_at_ms" => QueryValue::Int(t.updated_at_ms),
        _ => QueryValue::Null,
    }
}

pub(crate) fn submission_field(s: &Submission, col: &'static str) -> QueryValue {
    match col {
        "id" => QueryValue::from(s.id.as_str()),
        "conversation_id" => QueryValue::from(s.conversation_id.as_str()),
        "request_id" => QueryValue::from(s.request_id.as_str()),
        "kind" => QueryValue::from(s.kind.as_str()),
        "status" => QueryValue::from(s.status.as_str()),
        "notify_task_id" => QueryValue::from(s.notify_task_id.as_str()),
        "created_at_ms" => QueryValue::Int(s.created_at_ms),
        "updated_at_ms" => QueryValue::Int(s.updated_at_ms),
        _ => QueryValue::Null,
    }
}

pub(crate) fn entry_field(e: &Entry, col: &'static str) -> QueryValue {
    match col {
        "conversation_id" => QueryValue::from(e.conversation_id.as_str()),
        "seq" => QueryValue::Int(e.seq),
        "kind" => QueryValue::from(e.kind.as_str()),
        "created_at_ms" => QueryValue::Int(e.created_at_ms),
        _ => QueryValue::Null,
    }
}

pub(crate) fn document_field(d: &Document, col: &'static str) -> QueryValue {
    match col {
        "scope_kind" => QueryValue::from(d.scope_kind.as_str()),
        "scope_id" => QueryValue::from(d.scope_id.as_str()),
        "doc_kind" => QueryValue::from(d.doc_kind.as_str()),
        "rev" => QueryValue::Int(d.rev),
        "updated_at_ms" => QueryValue::Int(d.updated_at_ms),
        _ => QueryValue::Null,
    }
}

pub(crate) fn signal_field(row: &(u64, Signal), col: &'static str) -> QueryValue {
    let (insert_seq, s) = row;
    match col {
        "id" => QueryValue::from(s.id.as_str()),
        "insert_seq" => QueryValue::Int(i64::try_from(*insert_seq).unwrap_or(i64::MAX)),
        "task_id" => QueryValue::from(s.task_id.as_str()),
        "signal_name" => QueryValue::from(s.signal_name.as_str()),
        "signal_key" => QueryValue::from(s.signal_key.as_str()),
        "consumed" => QueryValue::Bool(s.consumed),
        "consumed_at_ms" => QueryValue::Int(s.consumed_at_ms),
        "created_at_ms" => QueryValue::Int(s.created_at_ms),
        _ => QueryValue::Null,
    }
}

/// Canonical query specs for standard list operations shared across all backends.
pub(crate) fn spec_documents_by_kind(scope: &str, kind: &str) -> QuerySpec {
    QuerySpec::new().where_eq("scope_kind", scope).where_eq("doc_kind", kind).oldest("scope_id")
}

pub(crate) fn spec_documents_by_scope(scope: &str, id: &str) -> QuerySpec {
    QuerySpec::new().where_eq("scope_kind", scope).where_eq("scope_id", id).oldest("doc_kind")
}

pub(crate) fn spec_conversations() -> QuerySpec {
    QuerySpec::new().oldest("created_at_ms").with_id_tiebreaker("id", SortDir::Asc)
}

pub(crate) fn spec_conversations_by_owner_task(owner_task_id: &str) -> QuerySpec {
    QuerySpec::new()
        .where_eq("owner_task_id", owner_task_id)
        .oldest("created_at_ms")
        .with_id_tiebreaker("id", SortDir::Asc)
}

pub(crate) fn spec_entries_from(conv: &str, from_seq: i64) -> QuerySpec {
    QuerySpec::new().where_eq("conversation_id", conv).where_gte("seq", from_seq).oldest("seq")
}

pub(crate) fn spec_entries_within(conv: &str, first_seq: i64, last_seq: i64) -> QuerySpec {
    QuerySpec::new()
        .where_eq("conversation_id", conv)
        .where_gte("seq", first_seq)
        .where_lte("seq", last_seq)
        .oldest("seq")
}

pub(crate) fn spec_submissions(conv: &str) -> QuerySpec {
    QuerySpec::new()
        .where_eq("conversation_id", conv)
        .oldest("created_at_ms")
        .with_id_tiebreaker("id", SortDir::Asc)
}

pub(crate) fn spec_tasks_by_conversation(conv: &str) -> QuerySpec {
    QuerySpec::new()
        .where_pred(task_col::CONVERSATION_ID.eq(conv))
        .order(task_col::CREATED_AT_MS.asc())
        .with_id_tiebreaker(task_col::ID.name(), SortDir::Asc)
}

pub(crate) fn spec_children(owner: &str) -> QuerySpec {
    QuerySpec::new()
        .where_pred(task_col::OWNER_TASK_ID.eq(owner))
        .order(task_col::CREATED_AT_MS.asc())
        .with_id_tiebreaker(task_col::ID.name(), SortDir::Asc)
}

pub(crate) fn spec_tasks_by_status(status: TaskStatus) -> QuerySpec {
    QuerySpec::new()
        .where_pred(task_col::STATUS.eq(status.as_str()))
        .order(task_col::CREATED_AT_MS.asc())
        .with_id_tiebreaker(task_col::ID.name(), SortDir::Asc)
}

pub(crate) fn spec_active_tasks() -> QuerySpec {
    QuerySpec::new()
        .where_pred(task_col::STATUS.ne(TaskStatus::Terminal.as_str()))
        .order(task_col::CREATED_AT_MS.asc())
        .with_id_tiebreaker(task_col::ID.name(), SortDir::Asc)
}

pub(crate) fn spec_signals(task_id: &str, include_consumed: bool) -> QuerySpec {
    QuerySpec::new()
        .where_pred(signal_col::TASK_ID.eq(task_id))
        .when(!include_consumed, |q| q.where_pred(signal_col::CONSUMED.eq(false)))
        .order(signal_col::INSERT_SEQ.asc())
}

/// Validated, tie-broken query plan shared by in-memory and SQL execution paths.
#[derive(Debug, Clone)]
pub(crate) struct PreparedQuery {
    pub spec: QuerySpec,
    pub cursor_values: Option<Vec<QueryValue>>,
}

pub(crate) fn prepare_query(schema: &EntityQuerySchema, raw: &QuerySpec) -> Result<PreparedQuery> {
    for pred in &raw.predicates {
        pred.try_visit_leaves(&mut |expr| {
            validate_column(schema, expr.column)?;
            expr.validate().map_err(map_query_build_err)
        })?;
    }
    for order in &raw.order_by {
        validate_column(schema, order.column)?;
    }

    let mut normalized = raw.clone();
    if normalized.order_by.is_empty() {
        normalized.order_by.extend_from_slice(schema.default_order);
    } else {
        let tie_dir = normalized.order_by.last().map_or(SortDir::Asc, |o| o.dir);
        for &tie_col in schema.tiebreakers {
            with_id_tiebreaker(&mut normalized.order_by, tie_col, tie_dir);
        }
    }

    let cursor_values = match &raw.cursor {
        Some(encoded) => Some(decode_cursor(encoded, normalized.order_by.len())?),
        None => None,
    };

    Ok(PreparedQuery {
        spec: normalized,
        cursor_values,
    })
}

fn validate_column(schema: &EntityQuerySchema, col: &'static str) -> Result<()> {
    if schema.queryable_columns.contains(&col) {
        Ok(())
    } else {
        Err(Error::Invalid(format!("unknown query column `{col}` for table `{}`", schema.table)))
    }
}

fn encode_cursor<T, F>(row: &T, order_by: &[OrderSpec], lookup: &F) -> String
where
    F: Fn(&T, &'static str) -> QueryValue,
{
    let values: Vec<QueryValue> = order_by.iter().map(|spec| lookup(row, spec.column)).collect();
    serde_json::to_string(&values).expect("QueryValue cursor serialization is infallible")
}

fn decode_cursor(cursor: &str, expected_len: usize) -> Result<Vec<QueryValue>> {
    let values: Vec<QueryValue> = serde_json::from_str(cursor).map_err(|e| Error::Invalid(format!("invalid query cursor: {e}")))?;
    if values.len() != expected_len {
        return Err(Error::Invalid(format!(
            "query cursor arity mismatch: expected {expected_len}, got {}",
            values.len()
        )));
    }
    for value in &values {
        if !matches!(value, QueryValue::Text(_) | QueryValue::Int(_) | QueryValue::Bool(_)) {
            return Err(Error::Invalid("query cursor must contain only scalar values".into()));
        }
    }
    Ok(values)
}

fn is_after_cursor<T, F>(row: &T, order_by: &[OrderSpec], cursor: &[QueryValue], lookup: &F) -> bool
where
    F: Fn(&T, &'static str) -> QueryValue,
{
    for (spec, cval) in order_by.iter().zip(cursor.iter()) {
        let rval = lookup(row, spec.column);
        let ord = match spec.dir {
            SortDir::Asc => rval.compare_scalar(cval),
            SortDir::Desc => cval.compare_scalar(&rval),
        };
        match ord {
            Some(Ordering::Greater) => return true,
            Some(Ordering::Less) => return false,
            Some(Ordering::Equal) => continue,
            None => return false,
        }
    }
    false
}

/// Evaluates a [`QuerySpec`] over an in-memory row iterator (`MemoryState` / `JsonlStorage`).
pub(crate) fn eval_memory_query<T, I, F>(rows: I, schema: &EntityQuerySchema, spec: &QuerySpec, lookup: F) -> Result<CursorPage<T>>
where
    I: IntoIterator<Item = T>,
    F: Fn(&T, &'static str) -> QueryValue,
{
    let prepared = prepare_query(schema, spec)?;
    let mut matched: Vec<T> = rows.into_iter().filter(|row| prepared.spec.matches_row(|col| lookup(row, col))).collect();
    matched.sort_by(|lhs, rhs| prepared.spec.compare_rows(lhs, rhs, &lookup));
    paginate_rows(matched, &prepared, &lookup, true)
}

/// Builds a dialect-aware parameterized SQL statement via [`SqlQueryBuilder`] for `SeaOrmStorage`.
///
/// Returns `(built_sql, needs_post_cursor_filter)`. When `needs_post_cursor_filter` is `true`,
/// the caller passes the fetched rows through [`paginate_sql_rows`] to apply exact composite
/// keyset cursor filtering, `offset`, and `limit` identically to [`eval_memory_query`].
pub(crate) fn build_sql_query(schema: &EntityQuerySchema, prepared: &PreparedQuery, backend: DbBackendKind) -> Result<(BuiltSql, bool)> {
    let mut sql_spec = QuerySpec {
        predicates: prepared.spec.predicates.clone(),
        order_by: prepared.spec.order_by.clone(),
        limit: None,
        offset: None,
        cursor: None,
    };

    let needs_post_cursor_filter = match &prepared.cursor_values {
        None => {
            if prepared.spec.offset.is_some() && prepared.spec.limit.is_none() {
                true
            } else {
                sql_spec.offset = prepared.spec.offset;
                sql_spec.limit = prepared.spec.limit.map(|n| n.saturating_add(1));
                false
            }
        }
        Some(cvals) if prepared.spec.order_by.len() == 1 => {
            let only = prepared.spec.order_by[0];
            let op = match only.dir {
                SortDir::Asc => FilterOp::Gt,
                SortDir::Desc => FilterOp::Lt,
            };
            sql_spec.predicates.push(Predicate::Leaf(FilterExpr::new(only.column, op, cvals[0].clone())));
            if prepared.spec.offset.is_some() && prepared.spec.limit.is_none() {
                true
            } else {
                sql_spec.offset = prepared.spec.offset;
                sql_spec.limit = prepared.spec.limit.map(|n| n.saturating_add(1));
                false
            }
        }
        Some(cvals) => {
            // Push the leading sort key bound into SQL so indexes still prune earlier ranges,
            // then apply exact multi-column tuple keyset filtering in Rust.
            let first = prepared.spec.order_by[0];
            let op = match first.dir {
                SortDir::Asc => FilterOp::Gte,
                SortDir::Desc => FilterOp::Lte,
            };
            sql_spec.predicates.push(Predicate::Leaf(FilterExpr::new(first.column, op, cvals[0].clone())));
            true
        }
    };

    let built = SqlQueryBuilder::select(schema.table, schema.select_columns)
        .apply_spec(&sql_spec)
        .and_then(|builder| builder.build(backend))
        .map_err(map_query_build_err)?;
    Ok((built, needs_post_cursor_filter))
}

/// Paginates rows returned by SQL execution into a [`CursorPage`].
pub(crate) fn paginate_sql_rows<T, F>(rows: Vec<T>, prepared: &PreparedQuery, lookup: F, needs_post_cursor_filter: bool) -> Result<CursorPage<T>>
where
    F: Fn(&T, &'static str) -> QueryValue,
{
    paginate_rows(rows, prepared, &lookup, needs_post_cursor_filter)
}

fn paginate_rows<T, F>(mut rows: Vec<T>, prepared: &PreparedQuery, lookup: &F, apply_cursor_and_offset: bool) -> Result<CursorPage<T>>
where
    F: Fn(&T, &'static str) -> QueryValue,
{
    if apply_cursor_and_offset {
        if let Some(cvals) = &prepared.cursor_values {
            rows.retain(|row| is_after_cursor(row, &prepared.spec.order_by, cvals, lookup));
        }
        if let Some(offset) = prepared.spec.offset {
            if offset >= rows.len() {
                rows.clear();
            } else {
                rows.drain(..offset);
            }
        }
    }

    match prepared.spec.limit {
        Some(limit) => Ok(CursorPage::from_overfetched(rows, limit, |last| {
            encode_cursor(last, &prepared.spec.order_by, lookup)
        })),
        None => Ok(CursorPage {
            items: rows,
            next_cursor: None,
            has_more: false,
        }),
    }
}

fn map_query_build_err(err: QueryBuildError) -> Error {
    Error::Invalid(err.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sql_query_builder_renders_sqlite_and_postgres_dialects() {
        let spec = QuerySpec::new()
            .where_pred(task_col::CONVERSATION_ID.eq("conv-1"))
            .where_pred(task_col::STATUS.in_list(["pending", "running"]))
            .order(task_col::CREATED_AT_MS.desc())
            .limit(10);
        let prepared = prepare_query(&TASK_SCHEMA, &spec).expect("prepare");

        let (sqlite, post_sqlite) = build_sql_query(&TASK_SCHEMA, &prepared, DbBackendKind::Sqlite).expect("sqlite sql");
        assert!(!post_sqlite);
        assert!(
            sqlite
                .sql
                .contains("FROM \"durable_task\" WHERE \"conversation_id\" = ? AND \"status\" IN (?, ?)")
        );
        assert!(sqlite.sql.ends_with("ORDER BY \"created_at_ms\" DESC, \"id\" DESC LIMIT 11"));
        assert_eq!(
            sqlite.params,
            vec![
                QueryValue::Text("conv-1".into()),
                QueryValue::Text("pending".into()),
                QueryValue::Text("running".into()),
            ]
        );

        let (pg, post_pg) = build_sql_query(&TASK_SCHEMA, &prepared, DbBackendKind::Postgres).expect("postgres sql");
        assert!(!post_pg);
        assert!(
            pg.sql
                .contains("FROM \"durable_task\" WHERE \"conversation_id\" = $1 AND \"status\" IN ($2, $3)")
        );
        assert!(pg.sql.ends_with("ORDER BY \"created_at_ms\" DESC, \"id\" DESC LIMIT 11"));
        assert_eq!(pg.params, sqlite.params);
    }

    #[test]
    fn spec_signals_when_toggles_consumed_predicate() {
        let unconsumed = spec_signals("task-1", false);
        let prepared = prepare_query(&SIGNAL_SCHEMA, &unconsumed).expect("prepare");
        let (sql, _) = build_sql_query(&SIGNAL_SCHEMA, &prepared, DbBackendKind::Sqlite).expect("sql");
        assert!(sql.sql.contains("WHERE \"task_id\" = ? AND \"consumed\" = ?"));
        assert_eq!(sql.params, vec![QueryValue::Text("task-1".into()), QueryValue::Bool(false)]);

        let all = spec_signals("task-1", true);
        let prepared_all = prepare_query(&SIGNAL_SCHEMA, &all).expect("prepare all");
        let (sql_all, _) = build_sql_query(&SIGNAL_SCHEMA, &prepared_all, DbBackendKind::Sqlite).expect("sql all");
        assert!(sql_all.sql.contains("WHERE \"task_id\" = ? ORDER BY"));
        assert_eq!(sql_all.params, vec![QueryValue::Text("task-1".into())]);
    }
}
