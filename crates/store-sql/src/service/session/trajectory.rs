//! Session event trajectory queries, folded telemetry cache, and retention pruning (`session_event`).

use std::collections::{HashMap, HashSet};
use std::num::NonZeroUsize;

use sea_orm::sea_query::{Alias, Expr, Func, OnConflict};
use sea_orm::{ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, QueryFilter, QueryOrder, QuerySelect};
use vibevalley_core::{apply_session_telemetry, fold_session_telemetry};
use vibevalley_kit::cache::LruCache;
use vibevalley_protocol::{SessionEvent, SessionTelemetry};

use super::super::{MAX_SQL_BIND_PARAMS, batch_chunk_rows, with_write_tx};
use super::SessionService;
use crate::db::DbResult;
use crate::db::column::DbJson;
use crate::db::entity::{session, session_event, session_run};

const SESSION_EVENT_BATCH_ROWS: usize = batch_chunk_rows(5);
const TELEMETRY_EVENT_TYPES: [&str; 3] = ["llm/usage", "llm/retry", "run/error"];
const TELEMETRY_CACHE_CAP: NonZeroUsize = NonZeroUsize::new(512).expect("non-zero capacity");
const TELEMETRY_SESSION_CHUNK: usize = MAX_SQL_BIND_PARAMS - TELEMETRY_EVENT_TYPES.len();

pub(super) struct TelemetryCache {
    generation: u64,
    entries: LruCache<String, Option<SessionTelemetry>>,
}

impl TelemetryCache {
    pub(super) fn new() -> Self {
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

async fn upsert_events_batch_impl<C: ConnectionTrait>(db: &C, writes: &[(String, Vec<SessionEvent>)]) -> DbResult<()> {
    let total_events: usize = writes.iter().map(|(_, events)| events.len()).sum();
    if total_events == 0 {
        return Ok(());
    }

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

impl SessionService {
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
            for chunk in departed_ids.chunks(MAX_SQL_BIND_PARAMS) {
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
            for chunk in expired_ids.chunks(MAX_SQL_BIND_PARAMS) {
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
                for seq_chunk in seqs.chunks(MAX_SQL_BIND_PARAMS - 1) {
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
                for chunk in excess_seqs.chunks(MAX_SQL_BIND_PARAMS - 1) {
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
        for chunk in departed_ids.chunks(MAX_SQL_BIND_PARAMS) {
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
