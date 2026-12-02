//! Session, configuration, run, and helper-mode persistence (`session`, `session_run`).

use std::collections::HashMap;

use sea_orm::sea_query::{Alias, Condition, Expr, Func, OnConflict, Order, Query, SelectStatement};
use sea_orm::{ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, FromQueryResult, PaginatorTrait, QueryFilter, QuerySelect, Update};
use vibevalley_protocol::{ContextRef, ExecutionPolicy, LastRun, Phase, Run, RunTrigger, Session, SessionSubagents, Spent, ToolConnection};

use super::{SessionConfig, SessionExtra, SessionService};
use crate::db::column::DbJson;
use crate::db::entity::{session, session_run};
use crate::db::enums::{DbAgentRole, DbMissing, DbOutcome, DbSessionController, DbSessionPermissionMode};
use crate::db::{DbError, DbResult, Tx};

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
    for chunk in ids.chunks(super::super::MAX_SQL_BIND_PARAMS) {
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

pub(super) async fn all_impl<C: ConnectionTrait>(db: &C) -> DbResult<Vec<Session>> {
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

pub(super) async fn find_by_departed_impl<C: ConnectionTrait>(db: &C, id: &str, departed: bool) -> DbResult<Option<Session>> {
    let stmt = session_select(departed, Some(id));
    let Some(row) = db.query_one(&stmt).await? else {
        return Ok(None);
    };
    let parsed = SessionQueryRow::from_query_result(&row, "").map_err(DbError::from)?;
    let mut subagents = latest_subagents_for_sessions_impl(db, std::slice::from_ref(&parsed.id)).await?;
    let sub = subagents.remove(&parsed.id);
    Ok(Some(read_session(parsed, sub)))
}

pub(super) async fn put_impl<C: ConnectionTrait>(db: &C, s: &Session, departed: bool) -> DbResult<()> {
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

pub(super) async fn put_subagents_impl<C: ConnectionTrait>(db: &C, summary: &SessionSubagents) -> DbResult<()> {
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

pub(super) async fn extras_impl<C: ConnectionTrait>(db: &C) -> DbResult<HashMap<String, SessionExtra>> {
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

pub(super) async fn put_extra_impl<C: ConnectionTrait>(db: &C, session_id: &str, extra: &SessionExtra) -> DbResult<()> {
    Update::many(session::Entity)
        .col_expr(session::Column::AgentSession, Expr::value(extra.agent_session.clone()))
        .col_expr(session::Column::Base, Expr::value(extra.base.clone()))
        .col_expr(session::Column::Run, Expr::value(extra.run.clone()))
        .filter(session::Column::Id.eq(session_id))
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn remove_extra_impl<C: ConnectionTrait>(db: &C, session_id: &str) -> DbResult<()> {
    Update::many(session::Entity)
        .col_expr(session::Column::AgentSession, Expr::value(Option::<String>::None))
        .col_expr(session::Column::Base, Expr::value(Option::<String>::None))
        .col_expr(session::Column::Run, Expr::value(Option::<String>::None))
        .filter(session::Column::Id.eq(session_id))
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn clear_run_impl<C: ConnectionTrait>(db: &C, session_id: &str, run_id: &str) -> DbResult<()> {
    Update::many(session::Entity)
        .col_expr(session::Column::Run, Expr::value(Option::<String>::None))
        .filter(session::Column::Id.eq(session_id))
        .filter(session::Column::Run.eq(run_id))
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn active_run_impl<C: ConnectionTrait>(db: &C, session_id: &str, run_id: &str, root: &str) -> DbResult<bool> {
    let count = session::Entity::find()
        .filter(session::Column::Id.eq(session_id))
        .filter(session::Column::Run.eq(run_id))
        .filter(session::Column::AgentSession.eq(root))
        .count(db)
        .await?;
    Ok(count > 0)
}

pub(super) async fn run_impl<C: ConnectionTrait>(db: &C, id: &str) -> DbResult<Option<Run>> {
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
    for chunk in session_ids.chunks(super::super::MAX_SQL_BIND_PARAMS) {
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

pub(super) async fn put_run_impl<C: ConnectionTrait>(db: &C, r: &Run) -> DbResult<()> {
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

pub(super) async fn put_helper_mode_impl<C: ConnectionTrait>(db: &C, session_id: &str, mode: Option<&str>) -> DbResult<()> {
    super::super::update_col_by_id::<session::Entity, _, _>(db, session::Column::Id, session_id, session::Column::HelperMode, mode.map(str::to_owned)).await
}

impl SessionService {
    pub async fn all(&self) -> DbResult<Vec<Session>> {
        all_impl(self.db.read_conn()).await
    }

    pub(in crate::service) async fn all_in_tx(&self, tx: &Tx) -> DbResult<Vec<Session>> {
        all_impl(tx).await
    }

    pub async fn get(&self, id: &str) -> DbResult<Option<Session>> {
        find_by_departed_impl(self.db.read_conn(), id, false).await
    }

    pub async fn past(&self, id: &str) -> DbResult<Option<Session>> {
        find_by_departed_impl(self.db.read_conn(), id, true).await
    }

    #[cfg(any(test, feature = "fake"))]
    pub async fn put(&self, session: &Session, departed: bool) -> DbResult<()> {
        put_impl(self.db.write_conn(), session, departed).await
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

    pub async fn put_extra(&self, session_id: &str, extra: &SessionExtra) -> DbResult<()> {
        put_extra_impl(self.db.write_conn(), session_id, extra).await
    }

    pub async fn remove_extra(&self, session_id: &str) -> DbResult<()> {
        remove_extra_impl(self.db.write_conn(), session_id).await
    }

    pub async fn run(&self, id: &str) -> DbResult<Option<Run>> {
        run_impl(self.db.read_conn(), id).await
    }

    pub async fn runs_for_sessions(&self, session_ids: &[String]) -> DbResult<Vec<Run>> {
        runs_for_sessions_impl(self.db.read_conn(), session_ids).await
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
}
