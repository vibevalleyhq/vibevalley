//! Session, configuration, run, and helper-mode persistence (`session`, `session_run`).

use std::collections::HashMap;

use v_db::{IntoExec, Json, RawQuery, SqlVal, query_all, table};
use vibevalley_protocol::{Run, Session, SessionSubagents, SessionSubject};

use super::super::MAX_SQL_BIND_PARAMS;
use super::super::sql::ReborrowExec;
use super::{SessionConfig, SessionExtra, SessionService};
use crate::db::DbResult;
use crate::db::entity::{session, session_run};
use crate::db::enums::{DbAgentRole, DbMissing, DbOutcome, DbSessionController, DbSessionMode, DbSessionPermissionMode};

fn read_subject(owner_type: Option<String>, owner_id: Option<String>) -> Option<SessionSubject> {
    match (owner_type.as_deref(), owner_id) {
        (Some("issue"), Some(id)) => Some(SessionSubject::Issue { id }),
        (Some("channel"), Some(id)) => Some(SessionSubject::Channel { id }),
        (Some("workspace"), Some(repo)) => Some(SessionSubject::Workspace { repo }),
        (Some("orchestrator"), Some(agent_id)) => Some(SessionSubject::Orchestrator { agent_id }),
        _ => None,
    }
}

fn read_session(r: session::Row, subagents: Option<SessionSubagents>) -> Session {
    let subject = read_subject(r.owner_type, r.owner_id);
    Session {
        id: r.id,
        controller: r.controller.into(),
        role: r.role.map(Into::into),
        subject,
        mode: r.mode.map(Into::into),
        name: r.name,
        profile: r.profile,
        runtime: r.runtime,
        brief: r.brief,
        cwd: r.cwd,
        policy: r.policy.into_inner(),
        bindings: r.bindings.into_inner(),
        hired_at: r.hired_at,
        runs: r.runs,
        last_run: r.last_run.map(Json::into_inner),
        spent: r.spent.map(Json::into_inner),
        subagents,
        tool_connections: r.tool_connections.map(Json::into_inner),
        telemetry: None,
        machine: r.machine,
        phase: r.phase.into_inner(),
    }
}

fn read_run(r: session_run::Row) -> Run {
    Run {
        id: r.id,
        session: r.session,
        summary: r.summary,
        started_at: r.started_at,
        ended_at: r.ended_at,
        triggered_by: r.triggered_by.into_inner(),
        heard: r.heard.into_inner(),
        outcome: r.outcome.map(Into::into),
        spent: r.spent.map(Json::into_inner),
        subagents: r.subagent_summary.map(Json::into_inner),
        needs_reconciliation: r.needs_reconciliation,
        fix: r.fix.map(Into::into),
    }
}

async fn latest_subagents_for_sessions_impl(mut db: impl ReborrowExec, ids: &[String]) -> DbResult<HashMap<String, SessionSubagents>> {
    if ids.is_empty() {
        return Ok(HashMap::new());
    }
    if ids.len() == 1 {
        let exec = db.as_exec();
        let mut q = RawQuery::new(exec.backend());
        q.sql("SELECT \"subagent_summary\" FROM \"session_run\" WHERE \"session\" = ")
            .bind(SqlVal::Text(ids[0].clone()))
            .sql(" ORDER BY \"started_at\" DESC, LENGTH(\"id\") DESC, \"id\" DESC LIMIT 1");
        let mut out = HashMap::new();
        if let Some(row) = q.query_optional(exec).await?
            && let Some(summary) = row.get_index::<Option<Json<SessionSubagents>>>(0)?
        {
            out.insert(ids[0].clone(), summary.into_inner());
        }
        return Ok(out);
    }

    let mut out = HashMap::new();
    for chunk in ids.chunks(MAX_SQL_BIND_PARAMS) {
        let exec = db.as_exec();
        let chunk_vals: Vec<SqlVal> = chunk.iter().map(|s| SqlVal::Text(s.clone())).collect();
        let mut q = RawQuery::new(exec.backend());
        q.sql(
            "SELECT ranked.\"session\", ranked.\"subagent_summary\" FROM (SELECT \"session\", \"subagent_summary\", ROW_NUMBER() OVER (PARTITION BY \"session\" ORDER BY \"started_at\" DESC, LENGTH(\"id\") DESC, \"id\" DESC) AS rn FROM \"session_run\" WHERE \"session\" IN (",
        )
        .bind_in(&chunk_vals)
        .sql(")) AS ranked WHERE ranked.rn = 1 AND ranked.\"subagent_summary\" IS NOT NULL");
        for row in q.query_all(exec).await? {
            let session_id: String = row.get_index(0)?;
            let summary: Json<SessionSubagents> = row.get_index(1)?;
            out.insert(session_id, summary.into_inner());
        }
    }
    Ok(out)
}

pub(super) async fn all_impl(mut db: impl ReborrowExec) -> DbResult<Vec<Session>> {
    let parsed = table(session::TABLE)
        .where_eq(session::cols::departed, false)
        .order_asc(session::cols::hired_at)
        .order_asc(session::cols::id)
        .get(db.as_exec())
        .await?;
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

pub(super) async fn find_by_departed_impl(mut db: impl ReborrowExec, id: &str, departed: bool) -> DbResult<Option<Session>> {
    let Some(parsed) = table(session::TABLE)
        .where_eq(session::cols::departed, departed)
        .where_eq(session::cols::id, id)
        .first(db.as_exec())
        .await?
    else {
        return Ok(None);
    };
    let mut subagents = latest_subagents_for_sessions_impl(db, std::slice::from_ref(&parsed.id)).await?;
    let sub = subagents.remove(&parsed.id);
    Ok(Some(read_session(parsed, sub)))
}

fn session_owner_parts(s: &Session) -> (Option<&'static str>, Option<&str>) {
    if let Some(subject) = &s.subject {
        return match subject {
            SessionSubject::Issue { id } => (Some("issue"), Some(id.as_str())),
            SessionSubject::Channel { id } => (Some("channel"), Some(id.as_str())),
            SessionSubject::Workspace { repo } => (Some("workspace"), Some(repo.as_str())),
            SessionSubject::Orchestrator { agent_id } => (Some("orchestrator"), Some(agent_id.as_str())),
        };
    }
    if s.is_orchestrator() {
        return (Some("orchestrator"), Some(s.profile.as_deref().unwrap_or(s.id.as_str())));
    }
    if let Some(vibevalley_protocol::ContextRef::Channel { id }) = s.bindings.first() {
        return (Some("channel"), Some(id.as_str()));
    }
    if matches!(s.controller, vibevalley_protocol::SessionController::User) {
        return (Some("workspace"), Some(s.cwd.as_deref().unwrap_or(s.id.as_str())));
    }
    (None, None)
}

pub(super) async fn put_impl<'a>(db: impl IntoExec<'a>, s: &Session, departed: bool) -> DbResult<()> {
    let (owner_type, owner_id) = session_owner_parts(s);
    let has_explicit_subject = s.subject.is_some();
    let has_mode = s.mode.is_some();
    table(session::TABLE)
        .upsert(
            &[session::cols::id.name()],
            |setter| {
                setter
                    .set(session::cols::id, s.id.as_str())
                    .set(session::cols::controller, DbSessionController::from(s.controller))
                    .set(session::cols::role, s.role.map(DbAgentRole::from))
                    .set(session::cols::name, s.name.as_str())
                    .set(session::cols::profile, s.profile.as_deref())
                    .set(session::cols::runtime, s.runtime.as_str())
                    .set(session::cols::brief, s.brief.as_str())
                    .set(session::cols::cwd, s.cwd.as_deref())
                    .set(session::cols::policy, Json(s.policy.clone()))
                    .set(session::cols::bindings, Json(s.bindings.clone()))
                    .set(session::cols::hired_at, s.hired_at)
                    .set(session::cols::runs, s.runs)
                    .set(session::cols::last_run, s.last_run.clone().map(Json))
                    .set(session::cols::spent, s.spent.clone().map(Json))
                    .set(session::cols::tool_connections, s.tool_connections.clone().map(Json))
                    .set(session::cols::machine, s.machine.as_deref())
                    .set(session::cols::phase, Json(s.phase.clone()))
                    .set(session::cols::departed, departed)
                    .set(session::cols::mode, s.mode.map(DbSessionMode::from))
                    .set(session::cols::owner_type, owner_type)
                    .set(session::cols::owner_id, owner_id)
            },
            |spec| {
                let mut cols: Vec<&'static str> = vec![
                    session::cols::controller.name(),
                    session::cols::role.name(),
                    session::cols::name.name(),
                    session::cols::profile.name(),
                    session::cols::runtime.name(),
                    session::cols::brief.name(),
                    session::cols::cwd.name(),
                    session::cols::policy.name(),
                    session::cols::bindings.name(),
                    session::cols::hired_at.name(),
                    session::cols::runs.name(),
                    session::cols::last_run.name(),
                    session::cols::spent.name(),
                    session::cols::tool_connections.name(),
                    session::cols::machine.name(),
                    session::cols::phase.name(),
                    session::cols::departed.name(),
                ];
                if has_mode {
                    cols.push(session::cols::mode.name());
                }
                if has_explicit_subject {
                    cols.push(session::cols::owner_type.name());
                    cols.push(session::cols::owner_id.name());
                }
                spec.update_cols(&cols)
            },
        )
        .exec(db)
        .await?;
    Ok(())
}

pub(in crate::service) async fn set_owner_impl<'a>(db: impl IntoExec<'a>, session_id: &str, owner_type: &str, owner_id: &str) -> DbResult<()> {
    table(session::TABLE)
        .where_eq(session::cols::id, session_id)
        .update(|s| s.set(session::cols::owner_type, Some(owner_type)).set(session::cols::owner_id, Some(owner_id)))
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn get_many_impl(mut db: impl ReborrowExec, ids: &[String], departed: bool) -> DbResult<Vec<Session>> {
    if ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut parsed = Vec::with_capacity(ids.len());
    for chunk in ids.chunks(MAX_SQL_BIND_PARAMS) {
        let rows = table(session::TABLE)
            .where_eq(session::cols::departed, departed)
            .where_in(session::cols::id, chunk.iter().map(String::as_str))
            .get(db.as_exec())
            .await?;
        parsed.extend(rows);
    }
    let found_ids: Vec<String> = parsed.iter().map(|r| r.id.clone()).collect();
    let mut subagents = latest_subagents_for_sessions_impl(db, &found_ids).await?;
    Ok(parsed
        .into_iter()
        .map(|row| {
            let sub = subagents.remove(&row.id);
            read_session(row, sub)
        })
        .collect())
}

pub(super) async fn put_subagents_impl<'a>(db: impl IntoExec<'a>, summary: &SessionSubagents) -> DbResult<()> {
    table(session_run::TABLE)
        .where_eq(session_run::cols::id, summary.run.as_str())
        .update(|s| s.set(session_run::cols::subagent_summary, Some(Json(summary.clone()))))
        .exec(db)
        .await?;
    Ok(())
}

async fn config_impl<'a>(db: impl IntoExec<'a>, id: &str) -> DbResult<Option<SessionConfig>> {
    let exec = db.into_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql("SELECT \"title\", \"model\", \"effort\", \"permission_mode\" FROM \"session\" WHERE \"id\" = ")
        .bind(SqlVal::Text(id.to_owned()))
        .sql(" LIMIT 1");
    let Some(row) = q.query_optional(exec).await? else {
        return Ok(None);
    };
    let title: Option<String> = row.get_index(0)?;
    let model: Option<String> = row.get_index(1)?;
    let effort: Option<String> = row.get_index(2)?;
    let permission_mode: Option<DbSessionPermissionMode> = row.get_index(3)?;
    Ok(Some(SessionConfig {
        title,
        model,
        effort,
        permission_mode: permission_mode.map(Into::into),
    }))
}

async fn configs_impl<'a>(db: impl IntoExec<'a>) -> DbResult<HashMap<String, SessionConfig>> {
    let rows = query_all(db, "SELECT \"id\", \"title\", \"model\", \"effort\", \"permission_mode\" FROM \"session\"", &[]).await?;
    let mut out = HashMap::new();
    for row in rows {
        let id: String = row.get_index(0)?;
        let title: Option<String> = row.get_index(1)?;
        let model: Option<String> = row.get_index(2)?;
        let effort: Option<String> = row.get_index(3)?;
        let permission_mode: Option<DbSessionPermissionMode> = row.get_index(4)?;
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

async fn put_config_impl<'a>(db: impl IntoExec<'a>, id: &str, cfg: &SessionConfig) -> DbResult<()> {
    let permission_mode = cfg.permission_mode.map(DbSessionPermissionMode::from);
    table(session::TABLE)
        .where_eq(session::cols::id, id)
        .update(|s| {
            s.set(session::cols::title, cfg.title.as_deref())
                .set(session::cols::model, cfg.model.as_deref())
                .set(session::cols::effort, cfg.effort.as_deref())
                .set(session::cols::permission_mode, permission_mode)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn extras_impl<'a>(db: impl IntoExec<'a>) -> DbResult<HashMap<String, SessionExtra>> {
    let rows = query_all(
        db,
        "SELECT \"id\", \"agent_session\", \"run\" FROM \"session\" WHERE \"agent_session\" IS NOT NULL OR \"run\" IS NOT NULL",
        &[],
    )
    .await?;
    let mut out = HashMap::with_capacity(rows.len());
    for row in rows {
        let id: String = row.get_index(0)?;
        let agent_session: Option<String> = row.get_index(1)?;
        let run: Option<String> = row.get_index(2)?;
        out.insert(id, SessionExtra { agent_session, run });
    }
    Ok(out)
}

pub(super) async fn put_extra_impl<'a>(db: impl IntoExec<'a>, session_id: &str, extra: &SessionExtra) -> DbResult<()> {
    table(session::TABLE)
        .where_eq(session::cols::id, session_id)
        .update(|s| {
            s.set(session::cols::agent_session, extra.agent_session.as_deref())
                .set(session::cols::run, extra.run.as_deref())
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn remove_extra_impl<'a>(db: impl IntoExec<'a>, session_id: &str) -> DbResult<()> {
    table(session::TABLE)
        .where_eq(session::cols::id, session_id)
        .update(|s| {
            s.set(session::cols::agent_session, Option::<String>::None)
                .set(session::cols::run, Option::<String>::None)
        })
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn clear_run_impl<'a>(db: impl IntoExec<'a>, session_id: &str, run_id: &str) -> DbResult<()> {
    table(session::TABLE)
        .where_eq(session::cols::id, session_id)
        .where_eq(session::cols::run, Some(run_id))
        .update(|s| s.set(session::cols::run, Option::<String>::None))
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn active_run_impl<'a>(db: impl IntoExec<'a>, session_id: &str, run_id: &str, root: &str) -> DbResult<bool> {
    let exists = table(session::TABLE)
        .where_eq(session::cols::id, session_id)
        .where_eq(session::cols::run, Some(run_id))
        .where_eq(session::cols::agent_session, Some(root))
        .exists(db)
        .await?;
    Ok(exists)
}

pub(super) async fn run_impl<'a>(db: impl IntoExec<'a>, id: &str) -> DbResult<Option<Run>> {
    Ok(table(session_run::TABLE).where_eq(session_run::cols::id, id).first(db).await?.map(read_run))
}

async fn runs_for_sessions_impl(mut db: impl ReborrowExec, session_ids: &[String]) -> DbResult<Vec<Run>> {
    if session_ids.is_empty() {
        return Ok(Vec::new());
    }
    let mut all = Vec::new();
    for chunk in session_ids.chunks(MAX_SQL_BIND_PARAMS) {
        let rows = table(session_run::TABLE)
            .where_in(session_run::cols::session, chunk.iter().map(String::as_str))
            .get(db.as_exec())
            .await?;
        all.extend(rows.into_iter().map(read_run));
    }
    all.sort_by(|a, b| a.started_at.cmp(&b.started_at).then(a.id.len().cmp(&b.id.len())).then(a.id.cmp(&b.id)));
    Ok(all)
}

pub(super) async fn put_run_impl<'a>(db: impl IntoExec<'a>, r: &Run) -> DbResult<()> {
    table(session_run::TABLE)
        .upsert(
            &[session_run::cols::id.name()],
            |s| {
                s.set(session_run::cols::id, r.id.as_str())
                    .set(session_run::cols::session, r.session.as_str())
                    .set(session_run::cols::triggered_by, Json(r.triggered_by.clone()))
                    .set(session_run::cols::heard, Json(r.heard.clone()))
                    .set(session_run::cols::started_at, r.started_at)
                    .set(session_run::cols::ended_at, r.ended_at)
                    .set(session_run::cols::outcome, r.outcome.map(DbOutcome::from))
                    .set(session_run::cols::summary, r.summary.as_str())
                    .set(session_run::cols::spent, r.spent.clone().map(Json))
                    .set(session_run::cols::needs_reconciliation, r.needs_reconciliation)
                    .set(session_run::cols::fix, r.fix.map(DbMissing::from))
            },
            |spec| {
                let spec = spec.update_cols(&[
                    session_run::cols::session.name(),
                    session_run::cols::triggered_by.name(),
                    session_run::cols::heard.name(),
                    session_run::cols::started_at.name(),
                    session_run::cols::ended_at.name(),
                    session_run::cols::outcome.name(),
                    session_run::cols::summary.name(),
                    session_run::cols::spent.name(),
                    session_run::cols::needs_reconciliation.name(),
                    session_run::cols::fix.name(),
                ]);
                if r.ended_at.is_some() {
                    spec.set_val(session_run::cols::pgid, Option::<i64>::None)
                } else {
                    spec
                }
            },
        )
        .exec(db)
        .await?;
    Ok(())
}

impl SessionService {
    crate::service::db_delegate! {
        pub read fn all() -> DbResult<Vec<Session>> => all_impl;
        pub(in crate::service) tx fn all_in_tx() -> DbResult<Vec<Session>> => all_impl;
        pub tx fn put_in_tx(session: &Session, departed: bool) -> DbResult<()> => put_impl;
        pub tx fn put_subagents_in_tx(summary: &SessionSubagents) -> DbResult<()> => put_subagents_impl;
        pub read fn config(id: &str) -> DbResult<Option<SessionConfig>> => config_impl;
        pub read fn configs() -> DbResult<HashMap<String, SessionConfig>> => configs_impl;
        pub write fn put_config(id: &str, cfg: &SessionConfig) -> DbResult<()> => put_config_impl;
        pub read fn extras() -> DbResult<HashMap<String, SessionExtra>> => extras_impl;
        pub tx fn extras_in_tx() -> DbResult<HashMap<String, SessionExtra>> => extras_impl;
        pub write fn put_extra(session_id: &str, extra: &SessionExtra) -> DbResult<()> => put_extra_impl;
        pub tx fn put_extra_in_tx(session_id: &str, extra: &SessionExtra) -> DbResult<()> => put_extra_impl;
        pub write fn remove_extra(session_id: &str) -> DbResult<()> => remove_extra_impl;
        pub tx fn remove_extra_in_tx(session_id: &str) -> DbResult<()> => remove_extra_impl;
        pub write fn set_owner(session_id: &str, owner_type: &str, owner_id: &str) -> DbResult<()> => set_owner_impl;
        pub tx fn set_owner_in_tx(session_id: &str, owner_type: &str, owner_id: &str) -> DbResult<()> => set_owner_impl;
        pub tx fn clear_run_in_tx(session_id: &str, run_id: &str) -> DbResult<()> => clear_run_impl;
        pub tx fn active_run_in_tx(session_id: &str, run_id: &str, root: &str) -> DbResult<bool> => active_run_impl;
        pub read fn run(id: &str) -> DbResult<Option<Run>> => run_impl;
        pub tx fn run_in_tx(id: &str) -> DbResult<Option<Run>> => run_impl;
        pub tx fn put_run_in_tx(r: &Run) -> DbResult<()> => put_run_impl;
        pub read fn runs_for_sessions(session_ids: &[String]) -> DbResult<Vec<Run>> => runs_for_sessions_impl;
    }

    pub async fn get(&self, id: &str) -> DbResult<Option<Session>> {
        find_by_departed_impl(self.db.read_pool(), id, false).await
    }

    pub async fn get_many(&self, ids: &[String]) -> DbResult<Vec<Session>> {
        get_many_impl(self.db.read_pool(), ids, false).await
    }

    pub async fn past_many(&self, ids: &[String]) -> DbResult<Vec<Session>> {
        get_many_impl(self.db.read_pool(), ids, true).await
    }

    /// Reads the canonical `(owner_type, owner_id)` for `session_id` via PK lookup.
    pub async fn owner_of(&self, session_id: &str) -> DbResult<Option<(String, String)>> {
        let mut q = RawQuery::new(self.db.backend());
        q.sql("SELECT \"owner_type\", \"owner_id\" FROM \"session\" WHERE \"id\" = ")
            .bind(SqlVal::Text(session_id.to_owned()))
            .sql(" LIMIT 1");
        let Some(row) = q.query_optional(self.db.read_pool()).await? else {
            return Ok(None);
        };
        let owner_type: Option<String> = row.get_index(0)?;
        let owner_id: Option<String> = row.get_index(1)?;
        Ok(owner_type.zip(owner_id))
    }

    /// Lists `(session_id, issue_id)` for all sessions anchored to an issue via `session_owner_idx`.
    pub async fn list_issue_owned_session_ids(&self) -> DbResult<Vec<(String, String)>> {
        let mut q = RawQuery::new(self.db.backend());
        q.sql("SELECT \"id\", \"owner_id\" FROM \"session\" WHERE \"owner_type\" = 'issue' AND \"owner_id\" IS NOT NULL");
        let rows = q.query_all(self.db.read_pool()).await?;
        let mut out = Vec::with_capacity(rows.len());
        for row in rows {
            let sid: String = row.get_index(0)?;
            let issue_id: String = row.get_index(1)?;
            out.push((sid, issue_id));
        }
        Ok(out)
    }

    /// Lists session IDs owned by any of `issue_ids` via `session_owner_idx`.
    pub async fn ids_for_issue_owners(&self, issue_ids: &[String]) -> DbResult<Vec<String>> {
        if issue_ids.is_empty() {
            return Ok(Vec::new());
        }
        let mut out = Vec::new();
        for chunk in issue_ids.chunks(MAX_SQL_BIND_PARAMS) {
            let vals: Vec<SqlVal> = chunk.iter().map(|s| SqlVal::Text(s.clone())).collect();
            let mut q = RawQuery::new(self.db.backend());
            q.sql("SELECT \"id\" FROM \"session\" WHERE \"owner_type\" = 'issue' AND \"owner_id\" IN (")
                .bind_in(&vals)
                .sql(")");
            for row in q.query_all(self.db.read_pool()).await? {
                out.push(row.get_index::<String>(0)?);
            }
        }
        Ok(out)
    }

    /// Lists active sessions owned by `(owner_type, owner_id)` via the `session_owner` composite index.
    pub async fn list_by_owner(&self, owner_type: &str, owner_id: &str) -> DbResult<Vec<Session>> {
        let parsed = table(session::TABLE)
            .where_eq(session::cols::owner_type, Some(owner_type))
            .where_eq(session::cols::owner_id, Some(owner_id))
            .where_eq(session::cols::departed, false)
            .order_desc(session::cols::hired_at)
            .get(self.db.read_pool())
            .await?;
        let ids: Vec<String> = parsed.iter().map(|r| r.id.clone()).collect();
        let mut subagents = latest_subagents_for_sessions_impl(self.db.read_pool(), &ids).await?;
        Ok(parsed
            .into_iter()
            .map(|row| {
                let sub = subagents.remove(&row.id);
                read_session(row, sub)
            })
            .collect())
    }

    pub async fn get_in_tx(&self, tx: &crate::db::Tx, id: &str) -> DbResult<Option<Session>> {
        let mut guard = tx.lock().await;
        find_by_departed_impl(&mut *guard, id, false).await
    }

    pub async fn past(&self, id: &str) -> DbResult<Option<Session>> {
        find_by_departed_impl(self.db.read_pool(), id, true).await
    }

    #[cfg(any(test, feature = "fake"))]
    pub async fn put(&self, session: &Session, departed: bool) -> DbResult<()> {
        put_impl(self.db.write_pool(), session, departed).await
    }

    pub async fn set_run_pgid(&self, run_id: &str, pgid: Option<u32>) -> DbResult<()> {
        super::super::update_col_by_id(
            self.db.write_pool(),
            session_run::TABLE,
            session_run::cols::id,
            run_id,
            session_run::cols::pgid,
            pgid.map(i64::from),
        )
        .await
    }

    pub async fn active_run_pgids(&self) -> DbResult<Vec<(String, u32)>> {
        let rows = query_all(
            self.db.read_pool(),
            "SELECT \"id\", \"pgid\" FROM \"session_run\" WHERE \"pgid\" IS NOT NULL",
            &[],
        )
        .await?;
        let mut out = Vec::with_capacity(rows.len());
        for row in rows {
            let id: String = row.get_index(0)?;
            let pgid: Option<i64> = row.get_index(1)?;
            if let Some(p) = pgid.and_then(|p| u32::try_from(p).ok()) {
                out.push((id, p));
            }
        }
        Ok(out)
    }
}
