//! Dual-backend persistence for agent sessions (`session`), runs (`session_run`),
//! cursor-paged event trajectories (`session_event`), and durable delivery mailboxes (`session_mailbox`).

use std::collections::{HashMap, HashSet};
use std::num::NonZeroUsize;
use std::sync::Arc;

use parking_lot::Mutex;
use sea_orm::sea_query::{Alias, Condition, Expr, Func, OnConflict, Order, Query, SelectStatement};
use sea_orm::{
    ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, FromQueryResult, PaginatorTrait, QueryFilter, QueryOrder, QuerySelect, Update,
};
use vibevalley_core::{apply_session_telemetry, fold_session_telemetry};
pub use vibevalley_execution::store_types::{MailboxEntry, MailboxSource, MailboxStatus, SessionConfig, SessionExtra};
use vibevalley_kit::cache::LruCache;
use vibevalley_protocol::{
    ContextRef, ExecutionPolicy, LastRun, Phase, Run, RunTrigger, Session, SessionEvent, SessionSubagents, SessionTelemetry, Spent, ToolConnection,
};

use super::{batch_chunk_rows, with_write_tx};
use crate::db::column::DbJson;
use crate::db::entity::{session, session_event, session_mailbox, session_run};
use crate::db::enums::{DbAgentRole, DbMailboxSource, DbMailboxStatus, DbMissing, DbOutcome, DbSessionController, DbSessionPermissionMode};
use crate::db::{Database, DbError, DbResult, Tx};

#[derive(FromQueryResult)]
struct SessionQueryRow {
    id: String,
    controller: DbSessionController,
    role: Option<DbAgentRole>,
    name: String,
    profile: Option<String>,
    runtime: String,
    brief: String,
    cwd: Option<String>,
    policy: DbJson<ExecutionPolicy>,
    bindings: DbJson<Vec<ContextRef>>,
    hired_at: i64,
    runs: i64,
    last_run: Option<DbJson<LastRun>>,
    spent: Option<DbJson<Spent>>,
    tool_connections: Option<DbJson<Vec<ToolConnection>>>,
    machine: Option<String>,
    phase: DbJson<Phase>,
}

#[derive(FromQueryResult)]
struct RunQueryRow {
    id: String,
    session: String,
    triggered_by: DbJson<RunTrigger>,
    heard: DbJson<Vec<String>>,
    started_at: i64,
    ended_at: Option<i64>,
    outcome: Option<DbOutcome>,
    summary: String,
    spent: Option<DbJson<Spent>>,
    subagents: Option<DbJson<SessionSubagents>>,
    needs_reconciliation: bool,
    fix: Option<DbMissing>,
}

fn read_session(r: SessionQueryRow, subagents: Option<SessionSubagents>) -> Session {
    Session {
        id: r.id,
        controller: r.controller.into(),
        role: r.role.map(Into::into),
        name: r.name,
        profile: r.profile,
        runtime: r.runtime,
        brief: r.brief,
        cwd: r.cwd,
        policy: r.policy.into_inner(),
        bindings: r.bindings.into_inner(),
        hired_at: r.hired_at,
        runs: r.runs,
        last_run: r.last_run.map(DbJson::into_inner),
        spent: r.spent.map(DbJson::into_inner),
        subagents,
        tool_connections: r.tool_connections.map(DbJson::into_inner),
        telemetry: None,
        machine: r.machine,
        phase: r.phase.into_inner(),
    }
}

fn read_run(r: RunQueryRow) -> Run {
    Run {
        id: r.id,
        session: r.session,
        summary: r.summary,
        started_at: r.started_at,
        ended_at: r.ended_at,
        triggered_by: r.triggered_by.into_inner(),
        heard: r.heard.into_inner(),
        outcome: r.outcome.map(Into::into),
        spent: r.spent.map(DbJson::into_inner),
        subagents: r.subagents.map(DbJson::into_inner),
        needs_reconciliation: r.needs_reconciliation,
        fix: r.fix.map(Into::into),
    }
}

fn read_mailbox_row(r: session_mailbox::Model) -> MailboxEntry {
    MailboxEntry {
        id: r.id,
        session_id: r.session_id,
        idempotency_key: r.idempotency_key,
        source: r.source.into(),
        source_message_id: r.source_message_id,
        payload: r.payload,
        status: r.status.into(),
        created_at: r.created_at,
        updated_at: r.updated_at,
        result: r.result,
    }
}

fn session_select(departed: bool, id: Option<&str>) -> SelectStatement {
    let mut q = Query::select();
    q.columns([
        (session::Entity, session::Column::Id),
        (session::Entity, session::Column::Controller),
        (session::Entity, session::Column::Role),
        (session::Entity, session::Column::Name),
        (session::Entity, session::Column::Profile),
        (session::Entity, session::Column::Runtime),
        (session::Entity, session::Column::Brief),
        (session::Entity, session::Column::Cwd),
        (session::Entity, session::Column::Policy),
        (session::Entity, session::Column::Bindings),
        (session::Entity, session::Column::HiredAt),
        (session::Entity, session::Column::Runs),
        (session::Entity, session::Column::LastRun),
        (session::Entity, session::Column::Spent),
        (session::Entity, session::Column::ToolConnections),
        (session::Entity, session::Column::Machine),
        (session::Entity, session::Column::Phase),
    ])
    .from(session::Entity)
    .and_where(Expr::col((session::Entity, session::Column::Departed)).eq(departed));

    if let Some(id) = id {
        q.and_where(Expr::col((session::Entity, session::Column::Id)).eq(id));
    } else {
        q.order_by((session::Entity, session::Column::HiredAt), Order::Asc)
            .order_by((session::Entity, session::Column::Id), Order::Asc);
    }
    q
}

async fn latest_subagents_for_sessions_impl<C: ConnectionTrait>(db: &C, ids: &[String]) -> DbResult<HashMap<String, SessionSubagents>> {
    if ids.is_empty() {
        return Ok(HashMap::new());
    }
    if ids.len() == 1 {
        let stmt = Query::select()
            .column(session_run::Column::SubagentSummary)
            .from(session_run::Entity)
            .and_where(session_run::Column::Session.eq(ids[0].as_str()))
            .order_by(session_run::Column::StartedAt, Order::Desc)
            .order_by_expr(Expr::expr(Func::char_length(Expr::col(session_run::Column::Id))), Order::Desc)
            .order_by(session_run::Column::Id, Order::Desc)
            .limit(1)
            .to_owned();
        let mut out = HashMap::new();
        if let Some(row) = db.query_one(&stmt).await?
            && let Some(summary) = row.try_get::<Option<DbJson<SessionSubagents>>>("", "subagent_summary")?
        {
            out.insert(ids[0].clone(), summary.into_inner());
        }
        return Ok(out);
    }

    let mut out = HashMap::new();
    for chunk in ids.chunks(super::MAX_SQL_BIND_PARAMS) {
        let ranked = Alias::new("ranked");
        let inner = Query::select()
            .column(session_run::Column::Session)
            .column(session_run::Column::SubagentSummary)
            .expr_as(
                Expr::cust("ROW_NUMBER() OVER (PARTITION BY session ORDER BY started_at DESC, LENGTH(id) DESC, id DESC)"),
                "rn",
            )
            .from(session_run::Entity)
            .and_where(session_run::Column::Session.is_in(chunk.iter().cloned()))
            .to_owned();
        let stmt = Query::select()
            .column((ranked.clone(), Alias::new("session")))
            .column((ranked.clone(), Alias::new("subagent_summary")))
            .from_subquery(inner, ranked.clone())
            .and_where(Expr::col((ranked.clone(), Alias::new("rn"))).eq(1i64))
            .and_where(Expr::col((ranked, Alias::new("subagent_summary"))).is_not_null())
            .to_owned();
        for row in db.query_all(&stmt).await? {
            let session_id: String = row.try_get("", "session")?;
            let summary: DbJson<SessionSubagents> = row.try_get("", "subagent_summary")?;
            out.insert(session_id, summary.into_inner());
        }
    }
    Ok(out)
}

fn run_select() -> SelectStatement {
    let r_alias = Alias::new("r");
    let mut q = Query::select();
    q.columns([
        (r_alias.clone(), session_run::Column::Id),
        (r_alias.clone(), session_run::Column::Session),
        (r_alias.clone(), session_run::Column::TriggeredBy),
        (r_alias.clone(), session_run::Column::Heard),
        (r_alias.clone(), session_run::Column::StartedAt),
        (r_alias.clone(), session_run::Column::EndedAt),
        (r_alias.clone(), session_run::Column::Outcome),
        (r_alias.clone(), session_run::Column::Summary),
        (r_alias.clone(), session_run::Column::Spent),
    ])
    .expr_as(Expr::col((r_alias.clone(), session_run::Column::SubagentSummary)), Alias::new("subagents"))
    .column((r_alias.clone(), session_run::Column::NeedsReconciliation))
    .column((r_alias.clone(), session_run::Column::Fix))
    .from_as(session_run::Entity, r_alias);
    q
}

fn event_payload_query(session_id: &str, run_id: &str) -> sea_orm::Select<session_event::Entity> {
    let mut query = session_event::Entity::find()
        .select_only()
        .column(session_event::Column::Payload)
        .filter(session_event::Column::SessionId.eq(session_id));
    if !run_id.is_empty() {
        query = query.filter(session_event::Column::RunId.eq(run_id));
    }
    query
}

async fn all_impl<C: ConnectionTrait>(db: &C) -> DbResult<Vec<Session>> {
    let stmt = session_select(false, None);
    let rows = db.query_all(&stmt).await?;
    let parsed: Vec<SessionQueryRow> = rows
        .into_iter()
        .map(|row| SessionQueryRow::from_query_result(&row, "").map_err(DbError::from))
        .collect::<DbResult<_>>()?;
    let ids: Vec<String> = parsed.iter().map(|row| row.id.clone()).collect();
    let mut subagents = latest_subagents_for_sessions_impl(db, &ids).await?;
    Ok(parsed
        .into_iter()
        .map(|row| {
            let sub = subagents.remove(&row.id);
            read_session(row, sub)
        })
        .collect())
}

async fn find_by_departed_impl<C: ConnectionTrait>(db: &C, id: &str, departed: bool) -> DbResult<Option<Session>> {
    let stmt = session_select(departed, Some(id));
    let Some(row) = db.query_one(&stmt).await? else {
        return Ok(None);
    };
    let parsed = SessionQueryRow::from_query_result(&row, "").map_err(DbError::from)?;
    let mut subagents = latest_subagents_for_sessions_impl(db, std::slice::from_ref(&parsed.id)).await?;
    let sub = subagents.remove(&parsed.id);
    Ok(Some(read_session(parsed, sub)))
}

async fn put_impl<C: ConnectionTrait>(db: &C, s: &Session, departed: bool) -> DbResult<()> {
    let model = session::ActiveModel {
        id: Set(s.id.clone()),
        controller: Set(s.controller.into()),
        role: Set(s.role.map(Into::into)),
        name: Set(s.name.clone()),
        profile: Set(s.profile.clone()),
        runtime: Set(s.runtime.clone()),
        brief: Set(s.brief.clone()),
        cwd: Set(s.cwd.clone()),
        policy: Set(DbJson(s.policy.clone())),
        bindings: Set(DbJson(s.bindings.clone())),
        hired_at: Set(s.hired_at),
        runs: Set(s.runs),
        last_run: Set(s.last_run.clone().map(DbJson)),
        spent: Set(s.spent.clone().map(DbJson)),
        tool_connections: Set(s.tool_connections.clone().map(DbJson)),
        machine: Set(s.machine.clone()),
        phase: Set(DbJson(s.phase.clone())),
        departed: Set(departed),
        ..Default::default()
    };
    let on_conflict = OnConflict::column(session::Column::Id)
        .update_columns([
            session::Column::Controller,
            session::Column::Role,
            session::Column::Name,
            session::Column::Profile,
            session::Column::Runtime,
            session::Column::Brief,
            session::Column::Cwd,
            session::Column::Policy,
            session::Column::Bindings,
            session::Column::HiredAt,
            session::Column::Runs,
            session::Column::LastRun,
            session::Column::Spent,
            session::Column::ToolConnections,
            session::Column::Machine,
            session::Column::Phase,
            session::Column::Departed,
        ])
        .to_owned();
    session::Entity::insert(model).on_conflict(on_conflict).exec(db).await?;
    Ok(())
}

async fn put_subagents_impl<C: ConnectionTrait>(db: &C, summary: &SessionSubagents) -> DbResult<()> {
    Update::many(session_run::Entity)
        .col_expr(session_run::Column::SubagentSummary, Expr::value(Some(DbJson(summary.clone()))))
        .filter(session_run::Column::Id.eq(&summary.run))
        .exec(db)
        .await?;
    Ok(())
}

async fn config_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<SessionConfig>> {
    let row = session::Entity::find_by_id(id.to_owned())
        .select_only()
        .columns([
            session::Column::Title,
            session::Column::Model,
            session::Column::Effort,
            session::Column::PermissionMode,
        ])
        .into_tuple::<(Option<String>, Option<String>, Option<String>, Option<DbSessionPermissionMode>)>()
        .one(db)
        .await?;
    Ok(row.map(|(title, model, effort, permission_mode)| SessionConfig {
        title,
        model,
        effort,
        permission_mode: permission_mode.map(Into::into),
    }))
}

async fn configs_impl<C: ConnectionTrait>(db: &C) -> DbResult<HashMap<String, SessionConfig>> {
    let rows = session::Entity::find()
        .select_only()
        .columns([
            session::Column::Id,
            session::Column::Title,
            session::Column::Model,
            session::Column::Effort,
            session::Column::PermissionMode,
        ])
        .into_tuple::<(String, Option<String>, Option<String>, Option<String>, Option<DbSessionPermissionMode>)>()
        .all(db)
        .await?;
    let mut out = HashMap::new();
    for (id, title, model, effort, permission_mode) in rows {
        if title.is_some() || model.is_some() || effort.is_some() || permission_mode.is_some() {
            out.insert(
                id,
                SessionConfig {
                    title,
                    model,
                    effort,
                    permission_mode: permission_mode.map(Into::into),
                },
            );
        }
    }
    Ok(out)
}

async fn put_config_impl<C: ConnectionTrait>(db: &C, id: &str, cfg: &SessionConfig) -> DbResult<()> {
    let permission_mode = cfg.permission_mode.map(DbSessionPermissionMode::from);
    Update::many(session::Entity)
        .col_expr(session::Column::Title, Expr::value(cfg.title.clone()))
        .col_expr(session::Column::Model, Expr::value(cfg.model.clone()))
        .col_expr(session::Column::Effort, Expr::value(cfg.effort.clone()))
        .col_expr(session::Column::PermissionMode, Expr::value(permission_mode))
        .filter(session::Column::Id.eq(id))
        .exec(db)
        .await?;
    Ok(())
}

async fn extras_impl<C: ConnectionTrait>(db: &C) -> DbResult<HashMap<String, SessionExtra>> {
    let rows = session::Entity::find()
        .select_only()
        .columns([session::Column::Id, session::Column::AgentSession, session::Column::Base, session::Column::Run])
        .filter(
            Condition::any()
                .add(session::Column::AgentSession.is_not_null())
                .add(session::Column::Base.is_not_null())
                .add(session::Column::Run.is_not_null()),
        )
        .into_tuple::<(String, Option<String>, Option<String>, Option<String>)>()
        .all(db)
        .await?;
    Ok(rows
        .into_iter()
        .map(|(id, agent_session, base, run)| (id, SessionExtra { agent_session, base, run }))
        .collect())
}

async fn put_extra_impl<C: ConnectionTrait>(db: &C, session_id: &str, extra: &SessionExtra) -> DbResult<()> {
    Update::many(session::Entity)
        .col_expr(session::Column::AgentSession, Expr::value(extra.agent_session.clone()))
        .col_expr(session::Column::Base, Expr::value(extra.base.clone()))
        .col_expr(session::Column::Run, Expr::value(extra.run.clone()))
        .filter(session::Column::Id.eq(session_id))
        .exec(db)
        .await?;
    Ok(())
}

async fn remove_extra_impl<C: ConnectionTrait>(db: &C, session_id: &str) -> DbResult<()> {
    Update::many(session::Entity)
        .col_expr(session::Column::AgentSession, Expr::value(Option::<String>::None))
        .col_expr(session::Column::Base, Expr::value(Option::<String>::None))
        .col_expr(session::Column::Run, Expr::value(Option::<String>::None))
        .filter(session::Column::Id.eq(session_id))
        .exec(db)
        .await?;
    Ok(())
}

async fn clear_run_impl<C: ConnectionTrait>(db: &C, session_id: &str, run_id: &str) -> DbResult<()> {
    Update::many(session::Entity)
        .col_expr(session::Column::Run, Expr::value(Option::<String>::None))
        .filter(session::Column::Id.eq(session_id))
        .filter(session::Column::Run.eq(run_id))
        .exec(db)
        .await?;
    Ok(())
}

async fn active_run_impl<C: ConnectionTrait>(db: &C, session_id: &str, run_id: &str, root: &str) -> DbResult<bool> {
    let count = session::Entity::find()
        .filter(session::Column::Id.eq(session_id))
        .filter(session::Column::Run.eq(run_id))
        .filter(session::Column::AgentSession.eq(root))
        .count(db)
        .await?;
    Ok(count > 0)
}

async fn run_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<Run>> {
    let mut stmt = run_select();
    stmt.and_where(Expr::col((Alias::new("r"), session_run::Column::Id)).eq(id));
    db.query_one(&stmt)
        .await?
        .map(|row| RunQueryRow::from_query_result(&row, "").map_err(DbError::from).map(read_run))
        .transpose()
}

async fn runs_for_sessions_impl<C: ConnectionTrait>(db: &C, session_ids: &[String]) -> DbResult<Vec<Run>> {
    if session_ids.is_empty() {
        return Ok(Vec::new());
    }
    let r_alias = Alias::new("r");
    let mut all = Vec::new();
    for chunk in session_ids.chunks(super::MAX_SQL_BIND_PARAMS) {
        let mut stmt = run_select();
        stmt.and_where(Expr::col((r_alias.clone(), session_run::Column::Session)).is_in(chunk.iter().cloned()));
        let rows = db.query_all(&stmt).await?;
        for row in rows {
            all.push(read_run(RunQueryRow::from_query_result(&row, "").map_err(DbError::from)?));
        }
    }
    all.sort_by(|a, b| a.started_at.cmp(&b.started_at).then(a.id.len().cmp(&b.id.len())).then(a.id.cmp(&b.id)));
    Ok(all)
}

async fn put_run_impl<C: ConnectionTrait>(db: &C, r: &Run) -> DbResult<()> {
    let model = session_run::ActiveModel {
        id: Set(r.id.clone()),
        session: Set(r.session.clone()),
        triggered_by: Set(DbJson(r.triggered_by.clone())),
        heard: Set(DbJson(r.heard.clone())),
        started_at: Set(r.started_at),
        ended_at: Set(r.ended_at),
        outcome: Set(r.outcome.map(Into::into)),
        summary: Set(r.summary.clone()),
        spent: Set(r.spent.clone().map(DbJson)),
        needs_reconciliation: Set(r.needs_reconciliation),
        fix: Set(r.fix.map(Into::into)),
        ..Default::default()
    };
    let mut on_conflict = OnConflict::column(session_run::Column::Id);
    on_conflict.update_columns([
        session_run::Column::Session,
        session_run::Column::TriggeredBy,
        session_run::Column::Heard,
        session_run::Column::StartedAt,
        session_run::Column::EndedAt,
        session_run::Column::Outcome,
        session_run::Column::Summary,
        session_run::Column::Spent,
        session_run::Column::NeedsReconciliation,
        session_run::Column::Fix,
    ]);
    if r.ended_at.is_some() {
        on_conflict.value(session_run::Column::Pgid, Expr::value(Option::<i64>::None));
    }
    session_run::Entity::insert(model).on_conflict(on_conflict.to_owned()).exec(db).await?;
    Ok(())
}

const SESSION_EVENT_BATCH_ROWS: usize = batch_chunk_rows(5);
const TELEMETRY_EVENT_TYPES: [&str; 3] = ["llm/usage", "llm/retry", "run/error"];

async fn upsert_events_batch_impl<C: ConnectionTrait>(db: &C, writes: &[(String, Vec<SessionEvent>)]) -> DbResult<()> {
    let total_events: usize = writes.iter().map(|(_, events)| events.len()).sum();
    if total_events == 0 {
        return Ok(());
    }

    // Deduplicate `(session_id, seq)` within a batch while preserving `COALESCE(excluded.run_id, existing.run_id)`
    // semantics so PostgreSQL never hits "ON CONFLICT DO UPDATE command cannot affect row a second time".
    type SessionEventWriteRow<'a> = (&'a str, i64, Option<String>, String, DbJson<SessionEvent>);
    let mut index_by_key: HashMap<(&str, i64), usize> = HashMap::with_capacity(total_events);
    let mut rows: Vec<SessionEventWriteRow<'_>> = Vec::with_capacity(total_events);
    for (session_id, events) in writes {
        for e in events {
            let event_type = e.event_type().as_str().to_owned();
            let payload = DbJson(e.clone());
            let key = (session_id.as_str(), e.seq);
            if let Some(&idx) = index_by_key.get(&key) {
                let existing = &mut rows[idx];
                if e.run.is_some() {
                    existing.2 = e.run.clone();
                }
                existing.3 = event_type;
                existing.4 = payload;
            } else {
                index_by_key.insert(key, rows.len());
                rows.push((session_id.as_str(), e.seq, e.run.clone(), event_type, payload));
            }
        }
    }

    let on_conflict = OnConflict::columns([session_event::Column::SessionId, session_event::Column::Seq])
        .value(
            session_event::Column::RunId,
            Expr::expr(Func::coalesce([
                Expr::col((Alias::new("excluded"), session_event::Column::RunId)),
                Expr::col((session_event::Entity, session_event::Column::RunId)),
            ])),
        )
        .update_columns([session_event::Column::EventType, session_event::Column::Payload])
        .to_owned();

    let mut iter = rows
        .into_iter()
        .map(|(session_id, seq, run_id, event_type, payload)| session_event::ActiveModel {
            session_id: Set(session_id.to_owned()),
            seq: Set(seq),
            run_id: Set(run_id),
            event_type: Set(Some(event_type)),
            payload: Set(payload),
        });
    loop {
        let chunk: Vec<session_event::ActiveModel> = iter.by_ref().take(SESSION_EVENT_BATCH_ROWS).collect();
        if chunk.is_empty() {
            break;
        }
        session_event::Entity::insert_many(chunk)
            .on_conflict(on_conflict.clone())
            .exec_without_returning(db)
            .await?;
    }
    Ok(())
}

async fn delete_events_impl<C: ConnectionTrait>(db: &C, session_id: &str) -> DbResult<()> {
    session_event::Entity::delete_many()
        .filter(session_event::Column::SessionId.eq(session_id))
        .exec(db)
        .await?;
    Ok(())
}

/// Default crash-recovery lease duration for claimed `session_mailbox` rows (5 minutes).
pub const DEFAULT_MAILBOX_LEASE_MS: i64 = 5 * 60 * 1000;

fn mailbox_claimable_condition(at: i64) -> Condition {
    Condition::any().add(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending)).add(
        Condition::all().add(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed)).add(
            Condition::any()
                .add(session_mailbox::Column::LockedUntil.is_null())
                .add(session_mailbox::Column::LockedUntil.lte(at)),
        ),
    )
}

async fn enqueue_mailbox_impl<C: ConnectionTrait>(
    db: &C,
    session_id: &str,
    idempotency_key: &str,
    source: MailboxSource,
    source_message_id: Option<&str>,
    payload: &str,
    at: i64,
) -> DbResult<MailboxEntry> {
    let model = session_mailbox::ActiveModel {
        session_id: Set(session_id.to_owned()),
        idempotency_key: Set(idempotency_key.to_owned()),
        source: Set(source.into()),
        source_message_id: Set(source_message_id.map(str::to_owned)),
        payload: Set(payload.to_owned()),
        status: Set(DbMailboxStatus::Pending),
        created_at: Set(at),
        updated_at: Set(at),
        result: Set(None),
        locked_until: Set(None),
        ..Default::default()
    };
    session_mailbox::Entity::insert(model)
        .on_conflict_do_nothing_on([session_mailbox::Column::IdempotencyKey])
        .exec(db)
        .await?;
    let row = session_mailbox::Entity::find()
        .filter(session_mailbox::Column::IdempotencyKey.eq(idempotency_key))
        .one(db)
        .await?
        .ok_or_else(|| DbError::not_found(format!("mailbox entry {idempotency_key} missing")))?;
    Ok(read_mailbox_row(row))
}

async fn transition_mailbox_by_key_impl<C: ConnectionTrait>(db: &C, idempotency_key: &str, to_status: DbMailboxStatus, at: i64) -> DbResult<bool> {
    let res = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(to_status))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
        .filter(session_mailbox::Column::IdempotencyKey.eq(idempotency_key))
        .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
        .exec(db)
        .await?;
    Ok(res.rows_affected > 0)
}

async fn claim_mailbox_by_key_impl<C: ConnectionTrait>(db: &C, idempotency_key: &str, at: i64, lease_ms: i64) -> DbResult<bool> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let res = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Claimed))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Some(locked_until)))
        .filter(session_mailbox::Column::IdempotencyKey.eq(idempotency_key))
        .filter(mailbox_claimable_condition(at))
        .exec(db)
        .await?;
    Ok(res.rows_affected > 0)
}

async fn withdraw_mailbox_by_message_impl<C: ConnectionTrait>(db: &C, message_id: &str, at: i64) -> DbResult<u64> {
    let res = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Withdrawn))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
        .filter(session_mailbox::Column::SourceMessageId.eq(message_id))
        .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
        .exec(db)
        .await?;
    Ok(res.rows_affected)
}

async fn claim_next_mailbox_impl<C: ConnectionTrait>(db: &C, session_id: &str, at: i64, lease_ms: i64) -> DbResult<Option<MailboxEntry>> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let next_id_subquery = Query::select()
        .column(session_mailbox::Column::Id)
        .from(session_mailbox::Entity)
        .and_where(session_mailbox::Column::SessionId.eq(session_id))
        .cond_where(mailbox_claimable_condition(at))
        .order_by(session_mailbox::Column::Id, Order::Asc)
        .limit(1)
        .to_owned();
    let rows = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Claimed))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Some(locked_until)))
        .filter(session_mailbox::Column::Id.in_subquery(next_id_subquery))
        .filter(mailbox_claimable_condition(at))
        .exec_with_returning(db)
        .await?;
    Ok(rows.into_iter().next().map(read_mailbox_row))
}

async fn settle_mailbox_impl<C: ConnectionTrait>(db: &C, id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> {
    let status = if ok { DbMailboxStatus::Done } else { DbMailboxStatus::Failed };
    Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(status))
        .col_expr(session_mailbox::Column::Result, Expr::value(result.map(str::to_owned)))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
        .filter(session_mailbox::Column::Id.eq(id))
        .exec(db)
        .await?;
    Ok(())
}

async fn list_mailbox_impl<C: ConnectionTrait>(db: &C, session_id: &str) -> DbResult<Vec<MailboxEntry>> {
    Ok(session_mailbox::Entity::find()
        .filter(session_mailbox::Column::SessionId.eq(session_id))
        .order_by_asc(session_mailbox::Column::Id)
        .all(db)
        .await?
        .into_iter()
        .map(read_mailbox_row)
        .collect())
}

async fn drain_passive_context_impl<C: ConnectionTrait>(db: &C, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
    let mut rows = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Done))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .filter(session_mailbox::Column::SessionId.eq(session_id))
        .filter(session_mailbox::Column::Source.eq(DbMailboxSource::PassiveContext))
        .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
        .exec_with_returning(db)
        .await?;
    rows.sort_by_key(|r| r.id);
    Ok(rows.into_iter().map(read_mailbox_row).collect())
}

const TELEMETRY_CACHE_CAP: NonZeroUsize = NonZeroUsize::new(512).expect("non-zero capacity");
const TELEMETRY_SESSION_CHUNK: usize = super::MAX_SQL_BIND_PARAMS - TELEMETRY_EVENT_TYPES.len();

struct TelemetryCache {
    generation: u64,
    entries: LruCache<String, Option<SessionTelemetry>>,
}

impl TelemetryCache {
    fn new() -> Self {
        Self {
            generation: 0,
            entries: LruCache::new(TELEMETRY_CACHE_CAP),
        }
    }

    fn invalidate(&mut self, session_id: &str) {
        self.generation = self.generation.wrapping_add(1);
        self.entries.remove(session_id);
    }

    fn invalidate_many<'a>(&mut self, session_ids: impl IntoIterator<Item = &'a str>) {
        let mut any = false;
        for id in session_ids {
            self.entries.remove(id);
            any = true;
        }
        if any {
            self.generation = self.generation.wrapping_add(1);
        }
    }
}

#[derive(Clone)]
pub struct SessionService {
    db: Arc<Database>,
    telemetry_cache: Arc<Mutex<TelemetryCache>>,
}

impl SessionService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self {
            db,
            telemetry_cache: Arc::new(Mutex::new(TelemetryCache::new())),
        }
    }

    pub async fn all(&self) -> DbResult<Vec<Session>> {
        all_impl(self.db.read_conn()).await
    }

    pub(super) async fn all_in_tx(&self, tx: &Tx) -> DbResult<Vec<Session>> {
        all_impl(tx).await
    }

    pub async fn get(&self, id: &str) -> DbResult<Option<Session>> {
        find_by_departed_impl(self.db.read_conn(), id, false).await
    }

    pub async fn get_in_tx(&self, tx: &Tx, id: &str) -> DbResult<Option<Session>> {
        find_by_departed_impl(tx, id, false).await
    }

    pub async fn past(&self, id: &str) -> DbResult<Option<Session>> {
        find_by_departed_impl(self.db.read_conn(), id, true).await
    }

    #[cfg(any(test, feature = "fake"))]
    pub async fn put(&self, session: &Session, departed: bool) -> DbResult<()> {
        put_impl(self.db.write_conn(), session, departed).await
    }

    pub async fn put_in_tx(&self, tx: &Tx, session: &Session, departed: bool) -> DbResult<()> {
        put_impl(tx, session, departed).await
    }

    pub async fn put_subagents_in_tx(&self, tx: &Tx, summary: &SessionSubagents) -> DbResult<()> {
        put_subagents_impl(tx, summary).await
    }

    pub async fn config(&self, id: &str) -> DbResult<Option<SessionConfig>> {
        config_impl(self.db.read_conn(), id).await
    }

    pub async fn configs(&self) -> DbResult<HashMap<String, SessionConfig>> {
        configs_impl(self.db.read_conn()).await
    }

    pub async fn put_config(&self, id: &str, cfg: &SessionConfig) -> DbResult<()> {
        put_config_impl(self.db.write_conn(), id, cfg).await
    }

    pub async fn extras(&self) -> DbResult<HashMap<String, SessionExtra>> {
        extras_impl(self.db.read_conn()).await
    }

    pub async fn extras_in_tx(&self, tx: &Tx) -> DbResult<HashMap<String, SessionExtra>> {
        extras_impl(tx).await
    }

    pub async fn put_extra(&self, session_id: &str, extra: &SessionExtra) -> DbResult<()> {
        put_extra_impl(self.db.write_conn(), session_id, extra).await
    }

    pub async fn put_extra_in_tx(&self, tx: &Tx, session_id: &str, extra: &SessionExtra) -> DbResult<()> {
        put_extra_impl(tx, session_id, extra).await
    }

    pub async fn remove_extra(&self, session_id: &str) -> DbResult<()> {
        remove_extra_impl(self.db.write_conn(), session_id).await
    }

    pub async fn remove_extra_in_tx(&self, tx: &Tx, session_id: &str) -> DbResult<()> {
        remove_extra_impl(tx, session_id).await
    }

    pub async fn clear_run_in_tx(&self, tx: &Tx, session_id: &str, run_id: &str) -> DbResult<()> {
        clear_run_impl(tx, session_id, run_id).await
    }

    pub async fn active_run_in_tx(&self, tx: &Tx, session_id: &str, run_id: &str, root: &str) -> DbResult<bool> {
        active_run_impl(tx, session_id, run_id, root).await
    }

    pub async fn run(&self, id: &str) -> DbResult<Option<Run>> {
        run_impl(self.db.read_conn(), id).await
    }

    pub async fn run_in_tx(&self, tx: &Tx, id: &str) -> DbResult<Option<Run>> {
        run_impl(tx, id).await
    }

    pub async fn runs_for_sessions(&self, session_ids: &[String]) -> DbResult<Vec<Run>> {
        runs_for_sessions_impl(self.db.read_conn(), session_ids).await
    }

    pub async fn put_run_in_tx(&self, tx: &Tx, run: &Run) -> DbResult<()> {
        put_run_impl(tx, run).await
    }

    pub async fn set_run_pgid(&self, run_id: &str, pgid: Option<u32>) -> DbResult<()> {
        let value = pgid.map(i64::from);
        Update::many(session_run::Entity)
            .col_expr(session_run::Column::Pgid, Expr::value(value))
            .filter(session_run::Column::Id.eq(run_id))
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    pub async fn active_run_pgids(&self) -> DbResult<Vec<(String, u32)>> {
        let rows: Vec<(String, Option<i64>)> = session_run::Entity::find()
            .select_only()
            .columns([session_run::Column::Id, session_run::Column::Pgid])
            .filter(session_run::Column::Pgid.is_not_null())
            .into_tuple()
            .all(self.db.read_conn())
            .await?;
        Ok(rows
            .into_iter()
            .filter_map(|(id, pgid)| pgid.and_then(|p| u32::try_from(p).ok()).map(|p| (id, p)))
            .collect())
    }

    /// Atomically persists batched dirty events across multiple sessions in one write transaction.
    pub async fn upsert_events_batch(&self, writes: &[(String, Vec<SessionEvent>)]) -> DbResult<()> {
        if writes.iter().all(|(_, events)| events.is_empty()) {
            return Ok(());
        }
        with_write_tx(&self.db, async |tx| upsert_events_batch_impl(tx, writes).await).await?;
        self.telemetry_cache
            .lock()
            .invalidate_many(writes.iter().filter(|(_, events)| !events.is_empty()).map(|(id, _)| id.as_str()));
        Ok(())
    }

    pub async fn delete_events(&self, session_id: &str) -> DbResult<()> {
        delete_events_impl(self.db.write_conn(), session_id).await?;
        self.telemetry_cache.lock().invalidate(session_id);
        Ok(())
    }

    pub async fn max_event_seq(&self, session_id: &str) -> DbResult<i64> {
        let row = session_event::Entity::find()
            .select_only()
            .expr_as(Func::coalesce([Expr::col(session_event::Column::Seq).max(), Expr::val(-1i64)]), "max_seq")
            .filter(session_event::Column::SessionId.eq(session_id))
            .into_tuple::<i64>()
            .one(self.db.read_conn())
            .await?;
        Ok(row.unwrap_or(-1))
    }

    async fn list_events_desc(&self, session_id: &str, run_id: &str, before_seq: Option<i64>, limit: i64) -> DbResult<Vec<SessionEvent>> {
        let mut query = event_payload_query(session_id, run_id);
        if let Some(seq) = before_seq {
            query = query.filter(session_event::Column::Seq.lt(seq));
        }
        let mut rows: Vec<SessionEvent> = query
            .order_by_desc(session_event::Column::Seq)
            .limit(u64::try_from(limit).unwrap_or(0))
            .into_tuple::<DbJson<SessionEvent>>()
            .all(self.db.read_conn())
            .await?
            .into_iter()
            .map(DbJson::into_inner)
            .collect();
        rows.reverse();
        Ok(rows)
    }

    pub async fn list_events_tail(&self, session_id: &str, run_id: &str, limit: i64) -> DbResult<Vec<SessionEvent>> {
        self.list_events_desc(session_id, run_id, None, limit).await
    }

    pub async fn list_events_before(&self, session_id: &str, run_id: &str, before_seq: i64, limit: i64) -> DbResult<Vec<SessionEvent>> {
        self.list_events_desc(session_id, run_id, Some(before_seq), limit).await
    }

    pub async fn list_events_after(&self, session_id: &str, run_id: &str, after_seq: i64, limit: i64) -> DbResult<Vec<SessionEvent>> {
        Ok(event_payload_query(session_id, run_id)
            .filter(session_event::Column::Seq.gt(after_seq))
            .order_by_asc(session_event::Column::Seq)
            .limit(u64::try_from(limit).unwrap_or(0))
            .into_tuple::<DbJson<SessionEvent>>()
            .all(self.db.read_conn())
            .await?
            .into_iter()
            .map(DbJson::into_inner)
            .collect())
    }

    pub async fn telemetry_for_session(&self, session_id: &str) -> DbResult<Option<SessionTelemetry>> {
        let read_gen = {
            let mut cache = self.telemetry_cache.lock();
            if let Some(hit) = cache.entries.get(session_id) {
                return Ok(hit.clone());
            }
            cache.generation
        };
        let rows = self
            .db
            .query_metrics()
            .observe(
                "session.telemetry_for_session",
                "SELECT payload FROM session_event WHERE session_id = ? AND event_type IN (...)",
                session_event::Entity::find()
                    .select_only()
                    .column(session_event::Column::Payload)
                    .filter(session_event::Column::SessionId.eq(session_id))
                    .filter(session_event::Column::EventType.is_in(TELEMETRY_EVENT_TYPES))
                    .order_by_asc(session_event::Column::Seq)
                    .into_tuple::<DbJson<SessionEvent>>()
                    .all(self.db.read_conn()),
            )
            .await?;
        let events: Vec<SessionEvent> = rows.into_iter().map(DbJson::into_inner).collect();
        let folded = fold_session_telemetry(&events);
        let mut cache = self.telemetry_cache.lock();
        if cache.generation == read_gen {
            cache.entries.insert(session_id.to_owned(), folded.clone());
        }
        Ok(folded)
    }

    /// Loads folded telemetry only for the requested resting `session_ids` (excluding sessions
    /// whose live overlay already provides telemetry), serving warm resting entries from a
    /// bounded generation-guarded LRU cache invalidated on every `session_event` write.
    pub async fn telemetry_by_session_for(&self, session_ids: &[String]) -> DbResult<HashMap<String, SessionTelemetry>> {
        self.db
            .query_metrics()
            .observe(
                "session.telemetry_by_session",
                "SELECT session_id, payload FROM session_event WHERE session_id IN (...) AND event_type IN (...)",
                self.telemetry_by_session_for_inner(session_ids),
            )
            .await
    }

    async fn telemetry_by_session_for_inner(&self, session_ids: &[String]) -> DbResult<HashMap<String, SessionTelemetry>> {
        if session_ids.is_empty() {
            return Ok(HashMap::new());
        }
        let mut out: HashMap<String, SessionTelemetry> = HashMap::new();
        let mut missing: Vec<String> = Vec::new();
        let read_gen = {
            let mut cache = self.telemetry_cache.lock();
            for id in session_ids {
                if let Some(hit) = cache.entries.get(id.as_str()) {
                    if let Some(tel) = hit {
                        out.insert(id.clone(), tel.clone());
                    }
                } else {
                    missing.push(id.clone());
                }
            }
            cache.generation
        };
        if missing.is_empty() {
            return Ok(out);
        }

        let mut fetched: HashMap<String, SessionTelemetry> = HashMap::new();
        for chunk in missing.chunks(TELEMETRY_SESSION_CHUNK) {
            let rows = session_event::Entity::find()
                .select_only()
                .columns([session_event::Column::SessionId, session_event::Column::Payload])
                .filter(session_event::Column::SessionId.is_in(chunk.iter().cloned()))
                .filter(session_event::Column::EventType.is_in(TELEMETRY_EVENT_TYPES))
                .order_by_asc(session_event::Column::SessionId)
                .order_by_asc(session_event::Column::Seq)
                .into_tuple::<(String, DbJson<SessionEvent>)>()
                .all(self.db.read_conn())
                .await?;
            for (session_id, payload) in rows {
                let event = payload.into_inner();
                let mut candidate = fetched.get(&session_id).cloned().unwrap_or_default();
                if apply_session_telemetry(&mut candidate, &event) {
                    fetched.insert(session_id, candidate);
                }
            }
        }

        {
            let mut cache = self.telemetry_cache.lock();
            if cache.generation == read_gen {
                for id in &missing {
                    cache.entries.insert(id.clone(), fetched.get(id).cloned());
                }
            }
        }
        out.extend(fetched);
        Ok(out)
    }

    pub async fn telemetry_by_session(&self) -> DbResult<HashMap<String, SessionTelemetry>> {
        let active_ids: Vec<String> = session::Entity::find()
            .select_only()
            .column(session::Column::Id)
            .filter(session::Column::Departed.eq(false))
            .into_tuple()
            .all(self.db.read_conn())
            .await?;
        self.telemetry_by_session_for(&active_ids).await
    }

    #[allow(clippy::too_many_arguments)]
    pub async fn enqueue_mailbox(
        &self,
        session_id: &str,
        idempotency_key: &str,
        source: MailboxSource,
        source_message_id: Option<&str>,
        payload: &str,
        at: i64,
    ) -> DbResult<MailboxEntry> {
        enqueue_mailbox_impl(self.db.write_conn(), session_id, idempotency_key, source, source_message_id, payload, at).await
    }

    pub async fn withdraw_mailbox(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        transition_mailbox_by_key_impl(self.db.write_conn(), idempotency_key, DbMailboxStatus::Withdrawn, at).await
    }

    pub async fn withdraw_mailbox_by_message(&self, message_id: &str, at: i64) -> DbResult<u64> {
        withdraw_mailbox_by_message_impl(self.db.write_conn(), message_id, at).await
    }

    pub async fn claim_next_mailbox(&self, session_id: &str, at: i64) -> DbResult<Option<MailboxEntry>> {
        claim_next_mailbox_impl(self.db.write_conn(), session_id, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn claim_mailbox_by_key(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        claim_mailbox_by_key_impl(self.db.write_conn(), idempotency_key, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn settle_mailbox(&self, id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> {
        settle_mailbox_impl(self.db.write_conn(), id, ok, result, at).await
    }

    pub async fn list_mailbox(&self, session_id: &str) -> DbResult<Vec<MailboxEntry>> {
        list_mailbox_impl(self.db.read_conn(), session_id).await
    }

    pub async fn drain_passive_context(&self, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
        drain_passive_context_impl(self.db.write_conn(), session_id, at).await
    }

    pub async fn has_pending_issue_comments(&self, session_id: &str) -> DbResult<bool> {
        let count = session_mailbox::Entity::find()
            .filter(session_mailbox::Column::SessionId.eq(session_id))
            .filter(session_mailbox::Column::Source.eq(DbMailboxSource::IssueComment))
            .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
            .count(self.db.read_conn())
            .await?;
        Ok(count > 0)
    }

    pub async fn claim_pending_issue_comments(&self, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
        let locked_until = at.saturating_add(DEFAULT_MAILBOX_LEASE_MS);
        let rows = Update::many(session_mailbox::Entity)
            .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Claimed))
            .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
            .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Some(locked_until)))
            .filter(session_mailbox::Column::SessionId.eq(session_id))
            .filter(session_mailbox::Column::Source.eq(DbMailboxSource::IssueComment))
            .filter(mailbox_claimable_condition(at))
            .exec_with_returning(self.db.write_conn())
            .await?;
        let mut entries: Vec<MailboxEntry> = rows.into_iter().map(read_mailbox_row).collect();
        entries.sort_by_key(|e| e.id);
        Ok(entries)
    }

    pub async fn requeue_claimed_mailboxes(&self, ids: &[i64], at: i64) -> DbResult<()> {
        if ids.is_empty() {
            return Ok(());
        }
        for chunk in ids.chunks(super::MAX_SQL_BIND_PARAMS) {
            Update::many(session_mailbox::Entity)
                .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Pending))
                .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
                .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
                .filter(session_mailbox::Column::Id.is_in(chunk.iter().copied()))
                .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed))
                .exec(self.db.write_conn())
                .await?;
        }
        Ok(())
    }

    /// Requeues every `claimed` mailbox row left over from an unclean shutdown back to `pending`.
    pub async fn recover_claimed_mailboxes(&self, at: i64) -> DbResult<u64> {
        let res = Update::many(session_mailbox::Entity)
            .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Pending))
            .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
            .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed))
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected)
    }

    /// Requeues `claimed` mailbox rows whose `locked_until` lease has expired (`<= at`) back to `pending`.
    pub async fn reclaim_expired_mailboxes(&self, at: i64) -> DbResult<u64> {
        let res = Update::many(session_mailbox::Entity)
            .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Pending))
            .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
            .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed))
            .filter(
                Condition::any()
                    .add(session_mailbox::Column::LockedUntil.is_null())
                    .add(session_mailbox::Column::LockedUntil.lte(at)),
            )
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected)
    }

    /// Deletes up to `limit` settled mailbox rows (`status NOT IN ('pending', 'claimed')` and `updated_at < before_ms`).
    pub async fn prune_settled_mailbox_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        if limit == 0 {
            return Ok(0);
        }
        with_write_tx(&self.db, async |tx| {
            let ids: Vec<i64> = session_mailbox::Entity::find()
                .select_only()
                .column(session_mailbox::Column::Id)
                .filter(session_mailbox::Column::Status.is_not_in([DbMailboxStatus::Pending, DbMailboxStatus::Claimed]))
                .filter(session_mailbox::Column::UpdatedAt.lt(before_ms))
                .order_by_asc(session_mailbox::Column::Id)
                .limit(limit)
                .into_tuple()
                .all(tx)
                .await?;
            if ids.is_empty() {
                return Ok(0);
            }
            let mut deleted = 0u64;
            for chunk in ids.chunks(super::MAX_SQL_BIND_PARAMS) {
                let res = session_mailbox::Entity::delete_many()
                    .filter(session_mailbox::Column::Id.is_in(chunk.iter().copied()))
                    .exec(tx)
                    .await?;
                deleted += res.rows_affected;
            }
            Ok(deleted)
        })
        .await
    }

    pub async fn helper_modes(&self) -> DbResult<HashMap<String, String>> {
        let rows = session::Entity::find()
            .select_only()
            .columns([session::Column::Id, session::Column::HelperMode])
            .filter(session::Column::HelperMode.is_not_null())
            .into_tuple::<(String, Option<String>)>()
            .all(self.db.read_conn())
            .await?;
        Ok(rows.into_iter().filter_map(|(id, mode)| mode.map(|m| (id, m))).collect())
    }

    pub async fn helper_mode(&self, session_id: &str) -> DbResult<Option<String>> {
        let row = session::Entity::find_by_id(session_id.to_owned())
            .select_only()
            .column(session::Column::HelperMode)
            .into_tuple::<Option<String>>()
            .one(self.db.read_conn())
            .await?;
        Ok(row.flatten())
    }

    pub async fn put_helper_mode_in_tx(&self, tx: &Tx, session_id: &str, mode: Option<&str>) -> DbResult<()> {
        super::update_col_by_id::<session::Entity, _, _>(tx, session::Column::Id, session_id, session::Column::HelperMode, mode.map(str::to_owned)).await
    }

    /// Deletes up to `limit` historical `session_event` rows for departed sessions whose
    /// most recent activity (`MAX(session_run.ended_at)` or `session.hired_at`) is `< before_ms`.
    pub async fn prune_departed_events_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        if limit == 0 {
            return Ok(0);
        }
        with_write_tx(&self.db, async |tx| {
            let departed: Vec<(String, i64)> = session::Entity::find()
                .select_only()
                .columns([session::Column::Id, session::Column::HiredAt])
                .filter(session::Column::Departed.eq(true))
                .into_tuple()
                .all(tx)
                .await?;
            if departed.is_empty() {
                return Ok((0, Vec::new()));
            }
            let departed_ids: Vec<String> = departed.iter().map(|(id, _)| id.clone()).collect();
            let mut latest_ended: HashMap<String, i64> = HashMap::new();
            for chunk in departed_ids.chunks(super::MAX_SQL_BIND_PARAMS) {
                let runs: Vec<(String, Option<i64>, i64)> = session_run::Entity::find()
                    .select_only()
                    .columns([session_run::Column::Session, session_run::Column::EndedAt, session_run::Column::StartedAt])
                    .filter(session_run::Column::Session.is_in(chunk.iter().cloned()))
                    .into_tuple()
                    .all(tx)
                    .await?;
                for (sid, ended_at, started_at) in runs {
                    let ts = ended_at.unwrap_or(started_at);
                    latest_ended.entry(sid).and_modify(|prev| *prev = std::cmp::Ord::max(*prev, ts)).or_insert(ts);
                }
            }
            let expired_ids: Vec<String> = departed
                .into_iter()
                .filter(|(sid, hired_at)| latest_ended.get(sid).copied().unwrap_or(*hired_at) < before_ms)
                .map(|(sid, _)| sid)
                .collect();
            if expired_ids.is_empty() {
                return Ok((0, Vec::new()));
            }

            let mut remaining = usize::try_from(limit).unwrap_or(usize::MAX);
            let mut pairs: Vec<(String, i64)> = Vec::new();
            for chunk in expired_ids.chunks(super::MAX_SQL_BIND_PARAMS) {
                if remaining == 0 {
                    break;
                }
                let batch: Vec<(String, i64)> = session_event::Entity::find()
                    .select_only()
                    .columns([session_event::Column::SessionId, session_event::Column::Seq])
                    .filter(session_event::Column::SessionId.is_in(chunk.iter().cloned()))
                    .order_by_asc(session_event::Column::SessionId)
                    .order_by_asc(session_event::Column::Seq)
                    .limit(remaining as u64)
                    .into_tuple()
                    .all(tx)
                    .await?;
                remaining = remaining.saturating_sub(batch.len());
                pairs.extend(batch);
            }
            if pairs.is_empty() {
                return Ok((0, Vec::new()));
            }
            let mut by_session: HashMap<String, Vec<i64>> = HashMap::new();
            for (sid, seq) in pairs {
                by_session.entry(sid).or_default().push(seq);
            }
            let mut deleted = 0u64;
            let mut pruned_sessions: Vec<String> = Vec::with_capacity(by_session.len());
            for (sid, seqs) in by_session {
                let mut sid_deleted = 0u64;
                for seq_chunk in seqs.chunks(super::MAX_SQL_BIND_PARAMS - 1) {
                    let res = session_event::Entity::delete_many()
                        .filter(session_event::Column::SessionId.eq(&sid))
                        .filter(session_event::Column::Seq.is_in(seq_chunk.iter().copied()))
                        .exec(tx)
                        .await?;
                    sid_deleted += res.rows_affected;
                }
                if sid_deleted > 0 {
                    deleted += sid_deleted;
                    pruned_sessions.push(sid);
                }
            }
            Ok((deleted, pruned_sessions))
        })
        .await
        .map(|(deleted, pruned_sessions)| {
            if !pruned_sessions.is_empty() {
                self.telemetry_cache.lock().invalidate_many(pruned_sessions.iter().map(String::as_str));
            }
            deleted
        })
    }

    /// Caps long-lived (non-departed) sessions to at most `keep_per_session` newest `session_event`
    /// rows each, deleting up to `limit` oldest excess rows per batch.
    pub async fn prune_excess_active_events_batch(&self, keep_per_session: u64, limit: u64) -> DbResult<u64> {
        if keep_per_session == 0 || limit == 0 {
            return Ok(0);
        }
        with_write_tx(&self.db, async |tx| {
            let session_ids: Vec<String> = session_event::Entity::find()
                .select_only()
                .column(session_event::Column::SessionId)
                .distinct()
                .into_tuple()
                .all(tx)
                .await?;
            if session_ids.is_empty() {
                return Ok((0, Vec::new()));
            }
            let mut remaining = usize::try_from(limit).unwrap_or(usize::MAX);
            let mut deleted = 0u64;
            let mut pruned_sessions = Vec::new();
            for sid in session_ids {
                if remaining == 0 {
                    break;
                }
                let excess_seqs: Vec<i64> = session_event::Entity::find()
                    .select_only()
                    .column(session_event::Column::Seq)
                    .filter(session_event::Column::SessionId.eq(&sid))
                    .order_by_desc(session_event::Column::Seq)
                    .offset(keep_per_session)
                    .limit(remaining as u64)
                    .into_tuple()
                    .all(tx)
                    .await?;
                if excess_seqs.is_empty() {
                    continue;
                }
                remaining = remaining.saturating_sub(excess_seqs.len());
                let mut sid_deleted = 0u64;
                for chunk in excess_seqs.chunks(super::MAX_SQL_BIND_PARAMS - 1) {
                    let res = session_event::Entity::delete_many()
                        .filter(session_event::Column::SessionId.eq(&sid))
                        .filter(session_event::Column::Seq.is_in(chunk.iter().copied()))
                        .exec(tx)
                        .await?;
                    sid_deleted += res.rows_affected;
                }
                if sid_deleted > 0 {
                    deleted += sid_deleted;
                    pruned_sessions.push(sid);
                }
            }
            Ok((deleted, pruned_sessions))
        })
        .await
        .map(|(deleted, pruned_sessions)| {
            if !pruned_sessions.is_empty() {
                self.telemetry_cache.lock().invalidate_many(pruned_sessions.iter().map(String::as_str));
            }
            deleted
        })
    }

    /// Returns session IDs that are still active (`departed = false`) or whose latest activity
    /// (`MAX(session_run.ended_at)` / `hired_at`) is `>= cutoff_ms`.
    pub async fn list_live_or_recent_session_ids(&self, cutoff_ms: i64) -> DbResult<HashSet<String>> {
        let rows: Vec<(String, bool, i64)> = session::Entity::find()
            .select_only()
            .columns([session::Column::Id, session::Column::Departed, session::Column::HiredAt])
            .into_tuple()
            .all(self.db.read_conn())
            .await?;
        let mut protected = HashSet::new();
        let mut departed = Vec::new();
        for (id, is_departed, hired_at) in rows {
            if !is_departed {
                protected.insert(id);
            } else {
                departed.push((id, hired_at));
            }
        }
        if departed.is_empty() {
            return Ok(protected);
        }
        let departed_ids: Vec<String> = departed.iter().map(|(id, _)| id.clone()).collect();
        let mut latest_ended: HashMap<String, i64> = HashMap::new();
        for chunk in departed_ids.chunks(super::MAX_SQL_BIND_PARAMS) {
            let runs: Vec<(String, Option<i64>, i64)> = session_run::Entity::find()
                .select_only()
                .columns([session_run::Column::Session, session_run::Column::EndedAt, session_run::Column::StartedAt])
                .filter(session_run::Column::Session.is_in(chunk.iter().cloned()))
                .into_tuple()
                .all(self.db.read_conn())
                .await?;
            for (sid, ended_at, started_at) in runs {
                let ts = ended_at.unwrap_or(started_at);
                latest_ended.entry(sid).and_modify(|prev| *prev = std::cmp::Ord::max(*prev, ts)).or_insert(ts);
            }
        }
        for (sid, hired_at) in departed {
            if latest_ended.get(&sid).copied().unwrap_or(hired_at) >= cutoff_ms {
                protected.insert(sid);
            }
        }
        Ok(protected)
    }
}
