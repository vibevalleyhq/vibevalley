//! Shared SQL query-builder operations for `StorageRead` and `StorageWrite`.
//!
//! Written once against `v_db::qb` (`SqlTx` + `table` + `RawQuery`) for `SqlStorage` (SQLite + PostgreSQL).

use std::collections::{HashMap, HashSet};

use serde_json::{Value, json};
use v_db::qb::{FromSqlRow, RawQuery, SqlTx, SqlVal, fetch_built_sql, table};
use v_db::query::{CursorPage, QuerySpec, QueryValue};

use super::PruneReport;
use super::query::{
    self, CONVERSATION_SCHEMA, DOCUMENT_SCHEMA, ENTRY_SCHEMA, EntityQuerySchema, SIGNAL_SCHEMA, SUBMISSION_SCHEMA, TASK_SCHEMA, conversation_field,
    document_field, entry_field, signal_field, submission_field, task_field,
};
use crate::durable::entities::{durable_conversation, durable_document, durable_entry, durable_signal, durable_submission, durable_task};
use crate::durable::{Conversation, Document, Entry, Error, Result, Signal, Submission, SubmissionStatus, Task, TaskStatus, WaitMode};

impl TryFrom<durable_document::Row> for Document {
    type Error = Error;

    fn try_from(row: durable_document::Row) -> Result<Self> {
        Ok(Self {
            scope_kind: row.scope_kind,
            scope_id: row.scope_id,
            doc_kind: row.doc_kind,
            rev: row.rev,
            state: serde_json::from_str(&row.state_json)?,
            updated_at_ms: row.updated_at_ms,
        })
    }
}

impl TryFrom<durable_conversation::Row> for Conversation {
    type Error = Error;

    fn try_from(r: durable_conversation::Row) -> Result<Self> {
        Ok(Self {
            id: r.id,
            owner_task_id: r.owner_task_id,
            parent_id: r.parent_id,
            fork_entry_seq: r.fork_entry_seq,
            head_seq: r.head_seq,
            next_seq: r.next_seq,
            provider_affinity: r.provider_affinity,
            metadata: serde_json::from_str(&r.metadata_json)?,
            created_at_ms: r.created_at_ms,
            updated_at_ms: r.updated_at_ms,
        })
    }
}

impl TryFrom<durable_entry::Row> for Entry {
    type Error = Error;

    fn try_from(r: durable_entry::Row) -> Result<Self> {
        Ok(Self {
            conversation_id: r.conversation_id,
            seq: r.seq,
            kind: r.kind,
            payload: serde_json::from_str(&r.payload_json)?,
            created_at_ms: r.created_at_ms,
        })
    }
}

impl TryFrom<durable_submission::Row> for Submission {
    type Error = Error;

    fn try_from(r: durable_submission::Row) -> Result<Self> {
        Ok(Self {
            id: r.id,
            conversation_id: r.conversation_id,
            request_id: r.request_id,
            kind: r.kind,
            status: r.status.parse()?,
            payload: serde_json::from_str(&r.payload_json)?,
            notify_task_id: r.notify_task_id,
            result: serde_json::from_str(&r.result_json)?,
            created_at_ms: r.created_at_ms,
            updated_at_ms: r.updated_at_ms,
        })
    }
}

impl TryFrom<durable_task::Row> for Task {
    type Error = Error;

    fn try_from(r: durable_task::Row) -> Result<Self> {
        Ok(Self {
            id: r.id,
            conversation_id: r.conversation_id,
            owner_task_id: r.owner_task_id,
            dedup_key: r.dedup_key,
            kind: r.kind,
            is_model_task: r.is_model_task,
            status: r.status.parse()?,
            terminal_reason: r.terminal_reason,
            restart_count: r.restart_count.try_into().map_err(|_| Error::Invalid("invalid restart count".into()))?,
            restart_limit: r.restart_limit.try_into().map_err(|_| Error::Invalid("invalid restart limit".into()))?,
            phase_name: r.phase_name,
            checkpoint: serde_json::from_str(&r.checkpoint_json)?,
            wake_until_ms: r.wake_until_ms,
            wait_mode: if r.wait_mode.is_empty() { None } else { Some(r.wait_mode.parse()?) },
            wait_task_ids: serde_json::from_str(&r.wait_task_ids_json)?,
            wait_signal_name: r.wait_signal_name,
            memo: serde_json::from_str(&r.memo_json)?,
            result: serde_json::from_str(&r.result_json)?,
            error_text: r.error_text,
            created_at_ms: r.created_at_ms,
            updated_at_ms: r.updated_at_ms,
        })
    }
}

impl TryFrom<durable_signal::Row> for Signal {
    type Error = Error;

    fn try_from(r: durable_signal::Row) -> Result<Self> {
        Ok(Self {
            id: r.id,
            task_id: r.task_id,
            signal_name: r.signal_name,
            signal_key: r.signal_key,
            payload: serde_json::from_str(&r.payload_json)?,
            consumed: r.consumed,
            consumed_at_ms: r.consumed_at_ms,
            created_at_ms: r.created_at_ms,
        })
    }
}

async fn exec_sql_query<R, T, Conv, Lookup>(
    db: &mut SqlTx,
    schema: &EntityQuerySchema,
    spec: &QuerySpec,
    convert: Conv,
    lookup: Lookup,
) -> Result<CursorPage<T>>
where
    R: FromSqlRow,
    Conv: Fn(R) -> Result<T>,
    Lookup: Fn(&T, &'static str) -> QueryValue,
{
    let prepared = query::prepare_query(schema, spec)?;
    let (built, needs_post_cursor_filter) = query::build_sql_query(schema, &prepared, db.backend())?;
    let rows = fetch_built_sql::<R>(db, &built).await?;
    let mut items = Vec::with_capacity(rows.len());
    for row in rows {
        items.push(convert(row)?);
    }
    query::paginate_sql_rows(items, &prepared, lookup, needs_post_cursor_filter)
}

pub(crate) async fn query_documents(db: &mut SqlTx, spec: &QuerySpec) -> Result<CursorPage<Document>> {
    exec_sql_query::<durable_document::Row, _, _, _>(db, &DOCUMENT_SCHEMA, spec, TryInto::try_into, document_field).await
}

pub(crate) async fn query_conversations(db: &mut SqlTx, spec: &QuerySpec) -> Result<CursorPage<Conversation>> {
    exec_sql_query::<durable_conversation::Row, _, _, _>(db, &CONVERSATION_SCHEMA, spec, TryInto::try_into, conversation_field).await
}

pub(crate) async fn query_entries(db: &mut SqlTx, spec: &QuerySpec) -> Result<CursorPage<Entry>> {
    exec_sql_query::<durable_entry::Row, _, _, _>(db, &ENTRY_SCHEMA, spec, TryInto::try_into, entry_field).await
}

pub(crate) async fn query_submissions(db: &mut SqlTx, spec: &QuerySpec) -> Result<CursorPage<Submission>> {
    exec_sql_query::<durable_submission::Row, _, _, _>(db, &SUBMISSION_SCHEMA, spec, TryInto::try_into, submission_field).await
}

pub(crate) async fn query_tasks(db: &mut SqlTx, spec: &QuerySpec) -> Result<CursorPage<Task>> {
    exec_sql_query::<durable_task::Row, _, _, _>(db, &TASK_SCHEMA, spec, TryInto::try_into, task_field).await
}

pub(crate) async fn query_signals(db: &mut SqlTx, spec: &QuerySpec) -> Result<CursorPage<Signal>> {
    let page = exec_sql_query::<durable_signal::Row, _, _, _>(
        db,
        &SIGNAL_SCHEMA,
        spec,
        |row| {
            let insert_seq = u64::try_from(row.insert_seq).unwrap_or(0);
            let sig: Signal = row.try_into()?;
            Ok((insert_seq, sig))
        },
        signal_field,
    )
    .await?;
    Ok(page.map(|(_, s)| s))
}

pub(crate) async fn document(db: &mut SqlTx, scope: &str, id: &str, kind: &str) -> Result<Option<Document>> {
    table(durable_document::TABLE)
        .where_eq(durable_document::scope_kind, scope)
        .where_eq(durable_document::scope_id, id)
        .where_eq(durable_document::doc_kind, kind)
        .first(db)
        .await?
        .map(TryInto::try_into)
        .transpose()
}

pub(crate) async fn documents_by_kind(db: &mut SqlTx, scope: &str, kind: &str) -> Result<Vec<Document>> {
    Ok(query_documents(db, &query::spec_documents_by_kind(scope, kind)).await?.items)
}

pub(crate) async fn documents_by_scope(db: &mut SqlTx, scope: &str, id: &str) -> Result<Vec<Document>> {
    Ok(query_documents(db, &query::spec_documents_by_scope(scope, id)).await?.items)
}

pub(crate) async fn put_document(db: &mut SqlTx, scope: &str, id: &str, kind: &str, state: &Value, now_ms: i64) -> Result<i64> {
    let saved = table(durable_document::TABLE)
        .upsert(
            &["scope_kind", "scope_id", "doc_kind"],
            |r| {
                r.set(durable_document::scope_kind, scope)
                    .set(durable_document::scope_id, id)
                    .set(durable_document::doc_kind, kind)
                    .set(durable_document::rev, 1i64)
                    .set(durable_document::state_json, state.to_string())
                    .set(durable_document::updated_at_ms, now_ms)
            },
            |c| {
                c.increment(durable_document::rev, 1)
                    .update_col(durable_document::state_json)
                    .update_col(durable_document::updated_at_ms)
            },
        )
        .returning_one(db)
        .await?;
    Ok(saved.rev)
}

pub(crate) async fn delete_document(db: &mut SqlTx, scope: &str, id: &str, kind: &str) -> Result<()> {
    table(durable_document::TABLE)
        .where_eq(durable_document::scope_kind, scope)
        .where_eq(durable_document::scope_id, id)
        .where_eq(durable_document::doc_kind, kind)
        .delete(db)
        .await?;
    Ok(())
}

pub(crate) async fn conversation(db: &mut SqlTx, id: &str) -> Result<Option<Conversation>> {
    table(durable_conversation::TABLE)
        .where_eq(durable_conversation::id, id)
        .first(db)
        .await?
        .map(TryInto::try_into)
        .transpose()
}

pub(crate) async fn conversations(db: &mut SqlTx) -> Result<Vec<Conversation>> {
    Ok(query_conversations(db, &query::spec_conversations()).await?.items)
}

pub(crate) async fn conversations_by_owner_task(db: &mut SqlTx, owner_task_id: &str) -> Result<Vec<Conversation>> {
    Ok(query_conversations(db, &query::spec_conversations_by_owner_task(owner_task_id)).await?.items)
}

pub(crate) async fn entries_from(db: &mut SqlTx, conv: &str, from_seq: i64) -> Result<Vec<Entry>> {
    Ok(query_entries(db, &query::spec_entries_from(conv, from_seq)).await?.items)
}

pub(crate) async fn entries_within(db: &mut SqlTx, conv: &str, first_seq: i64, last_seq: i64) -> Result<Vec<Entry>> {
    if last_seq < first_seq {
        return Ok(Vec::new());
    }
    Ok(query_entries(db, &query::spec_entries_within(conv, first_seq, last_seq)).await?.items)
}

pub(crate) async fn insert_conversation(db: &mut SqlTx, conv: &Conversation) -> Result<()> {
    table(durable_conversation::TABLE)
        .insert(|r| {
            r.set(durable_conversation::id, conv.id.as_str())
                .set(durable_conversation::owner_task_id, conv.owner_task_id.as_str())
                .set(durable_conversation::parent_id, conv.parent_id.as_str())
                .set(durable_conversation::fork_entry_seq, conv.fork_entry_seq)
                .set(durable_conversation::head_seq, conv.head_seq)
                .set(durable_conversation::next_seq, conv.next_seq)
                .set(durable_conversation::provider_affinity, conv.provider_affinity.as_str())
                .set(durable_conversation::metadata_json, conv.metadata.to_string())
                .set(durable_conversation::created_at_ms, conv.created_at_ms)
                .set(durable_conversation::updated_at_ms, conv.updated_at_ms)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn advance_sequence(db: &mut SqlTx, conv: &str, now_ms: i64) -> Result<Option<i64>> {
    let row = table(durable_conversation::TABLE)
        .where_eq(durable_conversation::id, conv)
        .update(|r| r.increment(durable_conversation::next_seq, 1).set(durable_conversation::updated_at_ms, now_ms))
        .returning_one(db)
        .await?;
    Ok(row.map(|r| r.next_seq))
}

pub(crate) async fn insert_entry(db: &mut SqlTx, entry: &Entry) -> Result<()> {
    table(durable_entry::TABLE)
        .insert(|r| {
            r.set(durable_entry::conversation_id, entry.conversation_id.as_str())
                .set(durable_entry::seq, entry.seq)
                .set(durable_entry::kind, entry.kind.as_str())
                .set(durable_entry::payload_json, entry.payload.to_string())
                .set(durable_entry::created_at_ms, entry.created_at_ms)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn set_head(db: &mut SqlTx, conv: &str, head_seq: i64) -> Result<()> {
    table(durable_conversation::TABLE)
        .where_eq(durable_conversation::id, conv)
        .update(|r| r.set(durable_conversation::head_seq, head_seq))
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn reset_head(db: &mut SqlTx, conv: &str) -> Result<()> {
    table(durable_conversation::TABLE)
        .where_eq(durable_conversation::id, conv)
        .update(|r| r.set_col(durable_conversation::head_seq, durable_conversation::next_seq))
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn submission(db: &mut SqlTx, id: &str) -> Result<Option<Submission>> {
    table(durable_submission::TABLE)
        .where_eq(durable_submission::id, id)
        .first(db)
        .await?
        .map(TryInto::try_into)
        .transpose()
}

pub(crate) async fn submission_by_request(db: &mut SqlTx, conv: &str, request_id: &str) -> Result<Option<Submission>> {
    table(durable_submission::TABLE)
        .where_eq(durable_submission::conversation_id, conv)
        .where_eq(durable_submission::request_id, request_id)
        .first(db)
        .await?
        .map(TryInto::try_into)
        .transpose()
}

pub(crate) async fn submissions(db: &mut SqlTx, conv: &str) -> Result<Vec<Submission>> {
    Ok(query_submissions(db, &query::spec_submissions(conv)).await?.items)
}

pub(crate) async fn insert_submission(db: &mut SqlTx, sub: &Submission) -> Result<()> {
    table(durable_submission::TABLE)
        .insert(|r| {
            r.set(durable_submission::id, sub.id.as_str())
                .set(durable_submission::conversation_id, sub.conversation_id.as_str())
                .set(durable_submission::request_id, sub.request_id.as_str())
                .set(durable_submission::kind, sub.kind.as_str())
                .set(durable_submission::status, SubmissionStatus::Queued.as_str())
                .set(durable_submission::payload_json, sub.payload.to_string())
                .set(durable_submission::notify_task_id, sub.notify_task_id.as_str())
                .set(durable_submission::result_json, sub.result.to_string())
                .set(durable_submission::created_at_ms, sub.created_at_ms)
                .set(durable_submission::updated_at_ms, sub.created_at_ms)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn set_submission_status(db: &mut SqlTx, id: &str, status: SubmissionStatus, now_ms: i64) -> Result<()> {
    table(durable_submission::TABLE)
        .where_eq(durable_submission::id, id)
        .update(|r| {
            r.set(durable_submission::status, status.as_str())
                .set(durable_submission::updated_at_ms, now_ms)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn settle_submission(db: &mut SqlTx, id: &str, status: SubmissionStatus, result: &Value, now_ms: i64) -> Result<()> {
    table(durable_submission::TABLE)
        .where_eq(durable_submission::id, id)
        .update(|r| {
            r.set(durable_submission::status, status.as_str())
                .set(durable_submission::result_json, result.to_string())
                .set(durable_submission::updated_at_ms, now_ms)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn task(db: &mut SqlTx, id: &str) -> Result<Option<Task>> {
    table(durable_task::TABLE)
        .where_eq(durable_task::id, id)
        .first(db)
        .await?
        .map(TryInto::try_into)
        .transpose()
}

pub(crate) async fn task_by_dedup(db: &mut SqlTx, owner: &str, key: &str) -> Result<Option<Task>> {
    if key.is_empty() {
        return Ok(None);
    }
    table(durable_task::TABLE)
        .where_eq(durable_task::owner_task_id, owner)
        .where_eq(durable_task::dedup_key, key)
        .where_ne(durable_task::dedup_key, "")
        .first(db)
        .await?
        .map(TryInto::try_into)
        .transpose()
}

pub(crate) async fn tasks_by_conversation(db: &mut SqlTx, conv: &str) -> Result<Vec<Task>> {
    Ok(query_tasks(db, &query::spec_tasks_by_conversation(conv)).await?.items)
}

pub(crate) async fn children(db: &mut SqlTx, owner: &str) -> Result<Vec<Task>> {
    Ok(query_tasks(db, &query::spec_children(owner)).await?.items)
}

pub(crate) async fn tasks_by_status(db: &mut SqlTx, status: TaskStatus) -> Result<Vec<Task>> {
    Ok(query_tasks(db, &query::spec_tasks_by_status(status)).await?.items)
}

pub(crate) async fn active_tasks(db: &mut SqlTx) -> Result<Vec<Task>> {
    Ok(query_tasks(db, &query::spec_active_tasks()).await?.items)
}

pub(crate) async fn insert_task(db: &mut SqlTx, t: &Task) -> Result<()> {
    let restart_count = i32::try_from(t.restart_count).map_err(|_| Error::Invalid("restart_count out of range".into()))?;
    let restart_limit = i32::try_from(t.restart_limit).map_err(|_| Error::Invalid("restart_limit out of range".into()))?;
    table(durable_task::TABLE)
        .insert(|r| {
            r.set(durable_task::id, t.id.as_str())
                .set(durable_task::conversation_id, t.conversation_id.as_str())
                .set(durable_task::owner_task_id, t.owner_task_id.as_str())
                .set(durable_task::dedup_key, t.dedup_key.as_str())
                .set(durable_task::kind, t.kind.as_str())
                .set(durable_task::is_model_task, t.is_model_task)
                .set(durable_task::status, t.status.as_str())
                .set(durable_task::terminal_reason, t.terminal_reason.as_str())
                .set(durable_task::restart_count, restart_count)
                .set(durable_task::restart_limit, restart_limit)
                .set(durable_task::phase_name, t.phase_name.as_str())
                .set(durable_task::checkpoint_json, t.checkpoint.to_string())
                .set(durable_task::wake_until_ms, t.wake_until_ms)
                .set(durable_task::wait_mode, t.wait_mode.map_or("", WaitMode::as_str))
                .set(durable_task::wait_task_ids_json, json!(t.wait_task_ids).to_string())
                .set(durable_task::wait_signal_name, t.wait_signal_name.as_str())
                .set(durable_task::memo_json, t.memo.to_string())
                .set(durable_task::result_json, t.result.to_string())
                .set(durable_task::error_text, t.error_text.as_str())
                .set(durable_task::created_at_ms, t.created_at_ms)
                .set(durable_task::updated_at_ms, t.updated_at_ms)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(crate) async fn update_task(db: &mut SqlTx, t: &Task, now_ms: i64) -> Result<bool> {
    let restart_count = i32::try_from(t.restart_count).map_err(|_| Error::Invalid("restart_count out of range".into()))?;
    let restart_limit = i32::try_from(t.restart_limit).map_err(|_| Error::Invalid("restart_limit out of range".into()))?;
    let affected = table(durable_task::TABLE)
        .where_eq(durable_task::id, t.id.as_str())
        .update(|r| {
            r.set(durable_task::status, t.status.as_str())
                .set(durable_task::terminal_reason, t.terminal_reason.as_str())
                .set(durable_task::restart_count, restart_count)
                .set(durable_task::restart_limit, restart_limit)
                .set(durable_task::phase_name, t.phase_name.as_str())
                .set(durable_task::checkpoint_json, t.checkpoint.to_string())
                .set(durable_task::wake_until_ms, t.wake_until_ms)
                .set(durable_task::wait_mode, t.wait_mode.map_or("", WaitMode::as_str))
                .set(durable_task::wait_task_ids_json, json!(t.wait_task_ids).to_string())
                .set(durable_task::wait_signal_name, t.wait_signal_name.as_str())
                .set(durable_task::memo_json, t.memo.to_string())
                .set(durable_task::result_json, t.result.to_string())
                .set(durable_task::error_text, t.error_text.as_str())
                .set(durable_task::updated_at_ms, now_ms)
        })
        .exec(db)
        .await?;
    Ok(affected > 0)
}

pub(crate) async fn signals(db: &mut SqlTx, task_id: &str, include_consumed: bool) -> Result<Vec<Signal>> {
    Ok(query_signals(db, &query::spec_signals(task_id, include_consumed)).await?.items)
}

pub(crate) async fn signal_by_key(db: &mut SqlTx, task_id: &str, name: &str, key: &str) -> Result<Option<Signal>> {
    if key.is_empty() {
        return Ok(None);
    }
    table(durable_signal::TABLE)
        .where_eq(durable_signal::task_id, task_id)
        .where_eq(durable_signal::signal_name, name)
        .where_eq(durable_signal::signal_key, key)
        .first(db)
        .await?
        .map(TryInto::try_into)
        .transpose()
}

pub(crate) async fn insert_signal(db: &mut SqlTx, signal: &Signal) -> Result<Signal> {
    let mut q = RawQuery::new(db.backend());
    q.sql(
        r#"INSERT INTO "durable_signal" ("id", "task_id", "signal_name", "signal_key", "payload_json", "insert_seq", "consumed", "consumed_at_ms", "created_at_ms") VALUES ("#,
    )
    .bind(SqlVal::Text(signal.id.clone()))
    .sql(", ")
    .bind(SqlVal::Text(signal.task_id.clone()))
    .sql(", ")
    .bind(SqlVal::Text(signal.signal_name.clone()))
    .sql(", ")
    .bind(SqlVal::Text(signal.signal_key.clone()))
    .sql(", ")
    .bind(SqlVal::Text(signal.payload.to_string()))
    .sql(r#", (SELECT COALESCE(MAX("insert_seq"), 0) + 1 FROM "durable_signal"), "#)
    .bind(SqlVal::Bool(false))
    .sql(", ")
    .bind(SqlVal::Int(0))
    .sql(", ")
    .bind(SqlVal::Int(signal.created_at_ms))
    .sql(
        r#") RETURNING "id", "insert_seq", "task_id", "signal_name", "signal_key", "payload_json", "consumed", "consumed_at_ms", "created_at_ms""#,
    );
    let row = q
        .fetch_optional::<durable_signal::Row>(db)
        .await?
        .ok_or_else(|| Error::Commit("insert_signal returned no row".into()))?;
    row.try_into()
}

pub(crate) async fn consume_first_signal(db: &mut SqlTx, task_id: &str, name: &str, now_ms: i64) -> Result<Option<Signal>> {
    let mut q = RawQuery::new(db.backend());
    q.sql(r#"UPDATE "durable_signal" SET "consumed" = "#)
        .bind(SqlVal::Bool(true))
        .sql(r#", "consumed_at_ms" = "#)
        .bind(SqlVal::Int(now_ms))
        .sql(r#" WHERE "id" IN (SELECT "id" FROM "durable_signal" WHERE "task_id" = "#)
        .bind(SqlVal::Text(task_id.to_owned()))
        .sql(r#" AND "signal_name" = "#)
        .bind(SqlVal::Text(name.to_owned()))
        .sql(r#" AND "consumed" = "#)
        .bind(SqlVal::Bool(false))
        .sql(
            r#" ORDER BY "insert_seq" ASC LIMIT 1) RETURNING "id", "insert_seq", "task_id", "signal_name", "signal_key", "payload_json", "consumed", "consumed_at_ms", "created_at_ms""#,
        );
    q.fetch_optional::<durable_signal::Row>(db).await?.map(TryInto::try_into).transpose()
}

const MAX_IN_PARAMS: usize = 500;

/// Deletes up to `limit` expired rows per durable table (`durable_signal`, `durable_submission`,
/// `durable_task`, `durable_entry`, and unreferenced stale `durable_conversation`).
pub(crate) async fn prune_expired_batch(db: &mut SqlTx, before_ms: i64, limit: u64) -> Result<PruneReport> {
    if limit == 0 {
        return Ok(PruneReport::default());
    }
    let limit_usize = usize::try_from(limit).unwrap_or(usize::MAX);
    let mut report = PruneReport::default();

    // 1. Consumed signals older than `before_ms`.
    let expired_signals: Vec<String> = table(durable_signal::TABLE)
        .where_eq(durable_signal::consumed, true)
        .where_any(|q| {
            q.where_all(|a| {
                a.where_gt(durable_signal::consumed_at_ms, 0)
                    .where_lt(durable_signal::consumed_at_ms, before_ms)
            })
            .where_all(|a| a.where_eq(durable_signal::consumed_at_ms, 0).where_lt(durable_signal::created_at_ms, before_ms))
        })
        .order_asc(durable_signal::insert_seq)
        .limit(limit_usize)
        .pluck(durable_signal::id, &mut *db)
        .await?;
    for chunk in expired_signals.chunks(MAX_IN_PARAMS) {
        let deleted = table(durable_signal::TABLE)
            .where_in(durable_signal::id, chunk.iter().map(String::as_str))
            .delete(&mut *db)
            .await?;
        report.signals = report.signals.saturating_add(deleted);
    }

    // 2. Settled submissions (`done` or `unanswered`) older than `before_ms`.
    let expired_subs: Vec<String> = table(durable_submission::TABLE)
        .where_in(
            durable_submission::status,
            [SubmissionStatus::Done.as_str(), SubmissionStatus::Unanswered.as_str()],
        )
        .where_lt(durable_submission::updated_at_ms, before_ms)
        .order_asc(durable_submission::updated_at_ms)
        .limit(limit_usize)
        .pluck(durable_submission::id, &mut *db)
        .await?;
    for chunk in expired_subs.chunks(MAX_IN_PARAMS) {
        let deleted = table(durable_submission::TABLE)
            .where_in(durable_submission::id, chunk.iter().map(String::as_str))
            .delete(&mut *db)
            .await?;
        report.submissions = report.submissions.saturating_add(deleted);
    }

    // 3. Terminal tasks older than `before_ms` that are not owners of any still-active task.
    let active_owners: HashSet<String> = table(durable_task::TABLE)
        .where_ne(durable_task::status, TaskStatus::Terminal.as_str())
        .where_ne(durable_task::owner_task_id, "")
        .pluck(durable_task::owner_task_id, &mut *db)
        .await?
        .into_iter()
        .collect();
    let candidate_tasks: Vec<String> = table(durable_task::TABLE)
        .where_eq(durable_task::status, TaskStatus::Terminal.as_str())
        .where_lt(durable_task::updated_at_ms, before_ms)
        .order_asc(durable_task::updated_at_ms)
        .limit(limit_usize.saturating_add(active_owners.len()))
        .pluck(durable_task::id, &mut *db)
        .await?;
    let prunable_tasks: Vec<String> = candidate_tasks.into_iter().filter(|id| !active_owners.contains(id)).take(limit_usize).collect();
    for chunk in prunable_tasks.chunks(MAX_IN_PARAMS) {
        let deleted = table(durable_task::TABLE)
            .where_in(durable_task::id, chunk.iter().map(String::as_str))
            .delete(&mut *db)
            .await?;
        report.tasks = report.tasks.saturating_add(deleted);
    }

    // 4. Compacted entries (`seq < head_seq`) older than `before_ms` not referenced by any child fork.
    let convs = table(durable_conversation::TABLE).get(&mut *db).await?;
    let mut min_child_fork: HashMap<&str, i64> = HashMap::new();
    let mut parent_has_children: HashSet<&str> = HashSet::new();
    for conv in &convs {
        if !conv.parent_id.is_empty() {
            parent_has_children.insert(conv.parent_id.as_str());
            min_child_fork
                .entry(conv.parent_id.as_str())
                .and_modify(|prev| *prev = Ord::min(*prev, conv.fork_entry_seq))
                .or_insert(conv.fork_entry_seq);
        }
    }

    let mut entries_remaining = limit_usize;
    for conv in &convs {
        if entries_remaining == 0 {
            break;
        }
        let safe_before_seq = match min_child_fork.get(conv.id.as_str()) {
            Some(&fork_seq) => Ord::min(conv.head_seq, fork_seq),
            None => conv.head_seq,
        };
        if safe_before_seq <= 1 {
            continue;
        }
        let seqs: Vec<i64> = table(durable_entry::TABLE)
            .where_eq(durable_entry::conversation_id, conv.id.as_str())
            .where_lt(durable_entry::seq, safe_before_seq)
            .where_lt(durable_entry::created_at_ms, before_ms)
            .order_asc(durable_entry::seq)
            .limit(entries_remaining)
            .pluck(durable_entry::seq, &mut *db)
            .await?;
        if seqs.is_empty() {
            continue;
        }
        entries_remaining = entries_remaining.saturating_sub(seqs.len());
        for chunk in seqs.chunks(MAX_IN_PARAMS) {
            let deleted = table(durable_entry::TABLE)
                .where_eq(durable_entry::conversation_id, conv.id.as_str())
                .where_in(durable_entry::seq, chunk.iter().copied())
                .delete(&mut *db)
                .await?;
            report.entries = report.entries.saturating_add(deleted);
        }
    }

    // 5. Stale, unreferenced conversations (no tasks, no submissions, no child forks, no recently updated conversation docs).
    let stale_conv_candidates: Vec<&str> = convs
        .iter()
        .filter(|c| c.updated_at_ms < before_ms && !parent_has_children.contains(c.id.as_str()))
        .map(|c| c.id.as_str())
        .collect();
    if !stale_conv_candidates.is_empty() {
        let task_convs: HashSet<String> = table(durable_task::TABLE)
            .distinct()
            .pluck(durable_task::conversation_id, &mut *db)
            .await?
            .into_iter()
            .collect();
        let sub_convs: HashSet<String> = table(durable_submission::TABLE)
            .distinct()
            .pluck(durable_submission::conversation_id, &mut *db)
            .await?
            .into_iter()
            .collect();
        // Only protect conversations whose conversation-scoped documents were updated at or after `before_ms`;
        // older documents (e.g. `pi.route`, `pi.inbox`) are pruned alongside their stale conversation.
        let active_doc_convs: HashSet<String> = table(durable_document::TABLE)
            .where_eq(durable_document::scope_kind, crate::durable::CONVERSATION_SCOPE)
            .where_gte(durable_document::updated_at_ms, before_ms)
            .distinct()
            .pluck(durable_document::scope_id, &mut *db)
            .await?
            .into_iter()
            .collect();

        let prunable_convs: Vec<String> = stale_conv_candidates
            .into_iter()
            .filter(|id| !task_convs.contains(*id) && !sub_convs.contains(*id) && !active_doc_convs.contains(*id))
            .take(limit_usize)
            .map(str::to_owned)
            .collect();
        for chunk in prunable_convs.chunks(MAX_IN_PARAMS) {
            let deleted_docs = table(durable_document::TABLE)
                .where_eq(durable_document::scope_kind, crate::durable::CONVERSATION_SCOPE)
                .where_in(durable_document::scope_id, chunk.iter().map(String::as_str))
                .delete(&mut *db)
                .await?;
            report.documents = report.documents.saturating_add(deleted_docs);
            let deleted_entries = table(durable_entry::TABLE)
                .where_in(durable_entry::conversation_id, chunk.iter().map(String::as_str))
                .delete(&mut *db)
                .await?;
            report.entries = report.entries.saturating_add(deleted_entries);
            let deleted_convs = table(durable_conversation::TABLE)
                .where_in(durable_conversation::id, chunk.iter().map(String::as_str))
                .delete(&mut *db)
                .await?;
            report.conversations = report.conversations.saturating_add(deleted_convs);
        }
    }

    Ok(report)
}
