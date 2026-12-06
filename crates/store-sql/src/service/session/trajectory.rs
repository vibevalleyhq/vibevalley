//! Session event trajectory queries, folded telemetry cache, and retention pruning (`session_event`).

use std::collections::{HashMap, HashSet};
use std::num::NonZeroUsize;

use v_core::cache::LruCache;
use v_db::{IntoExec, Json, RawQuery, SqlVal, TableQuery, query_all, table};
use vibevalley_core::{apply_session_telemetry, fold_session_telemetry};
use vibevalley_protocol::{SessionEvent, SessionTelemetry};

use super::super::MAX_SQL_BIND_PARAMS;
use super::super::sql::ReborrowExec;
use super::SessionService;
use crate::db::DbResult;
use crate::db::entity::{session, session_event};

const TELEMETRY_CACHE_CAP: NonZeroUsize = NonZeroUsize::new(512).expect("non-zero capacity");
const TELEMETRY_SESSION_CHUNK: usize = MAX_SQL_BIND_PARAMS;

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

fn event_payload_query(session_id: &str, run_id: &str) -> TableQuery<session_event::Row> {
    table(session_event::TABLE)
        .where_eq(session_event::cols::session_id, session_id)
        .when(!run_id.is_empty(), |q| q.where_eq(session_event::cols::run_id, Some(run_id)))
}

async fn upsert_events_batch_impl<'a>(db: impl IntoExec<'a>, writes: &[(String, Vec<SessionEvent>)]) -> DbResult<()> {
    let total_events: usize = writes.iter().map(|(_, events)| events.len()).sum();
    if total_events == 0 {
        return Ok(());
    }

    type SessionEventWriteRow<'b> = (&'b str, i64, Option<String>, String, Json<SessionEvent>);
    let mut index_by_key: HashMap<(&str, i64), usize> = HashMap::with_capacity(total_events);
    let mut rows: Vec<SessionEventWriteRow<'_>> = Vec::with_capacity(total_events);
    for (session_id, events) in writes {
        for e in events {
            let event_type = e.event_type().as_str().to_owned();
            let payload = Json(e.clone());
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

    table(session_event::TABLE)
        .insert_all_on_conflict(
            &rows,
            &[session_event::cols::session_id.name(), session_event::cols::seq.name()],
            |s, (session_id, seq, run_id, event_type, payload)| {
                s.set(session_event::cols::session_id, *session_id)
                    .set(session_event::cols::seq, *seq)
                    .set(session_event::cols::run_id, run_id.as_deref())
                    .set(session_event::cols::event_type, Some(event_type.as_str()))
                    .set(session_event::cols::payload, payload)
            },
            |spec| {
                spec.set_raw(session_event::cols::run_id, "COALESCE(EXCLUDED.\"run_id\", \"session_event\".\"run_id\")")
                    .update_cols(&[session_event::cols::event_type.name(), session_event::cols::payload.name()])
            },
            db,
        )
        .await?;
    Ok(())
}

async fn delete_events_impl<'a>(db: impl IntoExec<'a>, session_id: &str) -> DbResult<()> {
    table(session_event::TABLE)
        .where_eq(session_event::cols::session_id, session_id)
        .delete(db)
        .await?;
    Ok(())
}

impl SessionService {
    /// Atomically persists batched dirty events across multiple sessions in one write transaction.
    pub async fn upsert_events_batch(&self, writes: &[(String, Vec<SessionEvent>)]) -> DbResult<()> {
        if writes.iter().all(|(_, events)| events.is_empty()) {
            return Ok(());
        }
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                upsert_events_batch_impl(&mut *guard, writes).await
            })
            .await?;
        self.telemetry_cache
            .lock()
            .invalidate_many(writes.iter().filter(|(_, events)| !events.is_empty()).map(|(id, _)| id.as_str()));
        Ok(())
    }

    pub async fn delete_events(&self, session_id: &str) -> DbResult<()> {
        delete_events_impl(self.db.write_pool(), session_id).await?;
        self.telemetry_cache.lock().invalidate(session_id);
        Ok(())
    }

    pub async fn max_event_seq(&self, session_id: &str) -> DbResult<i64> {
        let max_seq = table(session_event::TABLE)
            .where_eq(session_event::cols::session_id, session_id)
            .max(session_event::cols::seq, self.db.read_pool())
            .await?;
        Ok(max_seq.unwrap_or(-1))
    }

    async fn list_events_desc(&self, session_id: &str, run_id: &str, before_seq: Option<i64>, limit: i64) -> DbResult<Vec<SessionEvent>> {
        let mut rows: Vec<SessionEvent> = event_payload_query(session_id, run_id)
            .when_some(before_seq, |q, seq| q.where_lt(session_event::cols::seq, seq))
            .order_desc(session_event::cols::seq)
            .limit(usize::try_from(limit).unwrap_or(0))
            .pluck(session_event::cols::payload, self.db.read_pool())
            .await?
            .into_iter()
            .map(Json::into_inner)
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
            .where_gt(session_event::cols::seq, after_seq)
            .order_asc(session_event::cols::seq)
            .limit(usize::try_from(limit).unwrap_or(0))
            .pluck(session_event::cols::payload, self.db.read_pool())
            .await?
            .into_iter()
            .map(Json::into_inner)
            .collect())
    }

    /// Returns all events covering the most recent `recent_runs` distinct non-empty turns (optionally strictly before
    /// `before_seq`), bounded by `max_events`, together with whether earlier events still exist (`has_more`).
    /// Falls back to a standard tail/before query when the session has no grouped `run_id` rows.
    pub async fn list_events_recent_runs(
        &self,
        session_id: &str,
        before_seq: Option<i64>,
        recent_runs: i64,
        max_events: i64,
    ) -> DbResult<(Vec<SessionEvent>, bool)> {
        let pool = self.db.read_pool();
        let backend = pool.backend();
        let run_cap = recent_runs.clamp(1, 50);
        let event_cap = max_events.clamp(1, 2000);

        let mut runs_q = RawQuery::new(backend);
        runs_q
            .sql("SELECT \"run_id\", MIN(\"seq\"), MAX(\"seq\") FROM \"session_event\" WHERE \"session_id\" = ")
            .bind(SqlVal::Text(session_id.to_owned()));
        if let Some(seq) = before_seq {
            runs_q.sql(" AND \"seq\" < ").bind(SqlVal::Int(seq));
        }
        runs_q
            .sql(" AND \"run_id\" IS NOT NULL AND \"run_id\" != '' GROUP BY \"run_id\" ORDER BY MAX(\"seq\") DESC LIMIT ")
            .bind(SqlVal::Int(run_cap + 1));

        let run_rows = runs_q.query_all(pool).await?;
        if run_rows.is_empty() {
            let mut fallback = self.list_events_desc(session_id, "", before_seq, event_cap + 1).await?;
            let has_more = fallback.len() > event_cap as usize;
            if has_more {
                fallback.drain(0..fallback.len() - event_cap as usize);
            }
            return Ok((fallback, has_more));
        }

        let has_older_runs = run_rows.len() > run_cap as usize;
        let selected_count = run_rows.len().min(run_cap as usize);
        let mut min_seq = i64::MAX;
        for row in &run_rows[..selected_count] {
            let start_seq: i64 = row.get_index(1)?;
            if start_seq < min_seq {
                min_seq = start_seq;
            }
        }

        let mut events_q = RawQuery::new(backend);
        events_q
            .sql("SELECT \"payload\" FROM \"session_event\" WHERE \"session_id\" = ")
            .bind(SqlVal::Text(session_id.to_owned()))
            .sql(" AND \"seq\" >= ")
            .bind(SqlVal::Int(min_seq));
        if let Some(seq) = before_seq {
            events_q.sql(" AND \"seq\" < ").bind(SqlVal::Int(seq));
        }
        events_q.sql(" ORDER BY \"seq\" DESC LIMIT ").bind(SqlVal::Int(event_cap + 1));

        let rows = events_q.query_all(pool).await?;
        let mut events: Vec<SessionEvent> = Vec::with_capacity(rows.len());
        for row in rows {
            let payload: Json<SessionEvent> = row.get_index(0)?;
            events.push(payload.into_inner());
        }
        let hit_event_cap = events.len() > event_cap as usize;
        if hit_event_cap {
            events.truncate(event_cap as usize);
        }
        events.reverse();

        let has_more = if has_older_runs || hit_event_cap {
            true
        } else if let Some(first_seq) = events.first().map(|e| e.seq) {
            let mut older_q = RawQuery::new(backend);
            older_q
                .sql("SELECT 1 FROM \"session_event\" WHERE \"session_id\" = ")
                .bind(SqlVal::Text(session_id.to_owned()))
                .sql(" AND \"seq\" < ")
                .bind(SqlVal::Int(first_seq))
                .sql(" LIMIT 1");
            !older_q.query_all(pool).await?.is_empty()
        } else {
            false
        };

        Ok((events, has_more))
    }

    pub async fn telemetry_for_session(&self, session_id: &str) -> DbResult<Option<SessionTelemetry>> {
        let read_gen = {
            let mut cache = self.telemetry_cache.lock();
            if let Some(hit) = cache.entries.get(session_id) {
                return Ok(hit.clone());
            }
            cache.generation
        };
        let pool = self.db.read_pool();
        let mut q = RawQuery::new(pool.backend());
        // Literal `IN (...)` matches the partial index `session_event_telemetry` on SQLite.
        q.sql("SELECT \"payload\" FROM \"session_event\" WHERE \"session_id\" = ")
            .bind(SqlVal::Text(session_id.to_owned()))
            .sql(" AND \"event_type\" IN ('llm/usage', 'llm/retry', 'run/error') ORDER BY \"seq\" ASC");
        let rows = self
            .db
            .query_metrics()
            .observe(
                "session.telemetry_for_session",
                "SELECT payload FROM session_event WHERE session_id = ? AND event_type IN ('llm/usage', 'llm/retry', 'run/error')",
                q.query_all(pool),
            )
            .await?;
        let mut events: Vec<SessionEvent> = Vec::with_capacity(rows.len());
        for row in rows {
            let payload: Json<SessionEvent> = row.get_index(0)?;
            events.push(payload.into_inner());
        }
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

        let pool = self.db.read_pool();
        let backend = pool.backend();
        let mut fetched: HashMap<String, SessionTelemetry> = HashMap::new();
        for chunk in missing.chunks(TELEMETRY_SESSION_CHUNK) {
            let session_vals: Vec<SqlVal> = chunk.iter().map(|s| SqlVal::Text(s.clone())).collect();
            let mut q = RawQuery::new(backend);
            // Literal `IN (...)` matches the partial index `session_event_telemetry` on SQLite.
            q.sql("SELECT \"session_id\", \"payload\" FROM \"session_event\" WHERE \"session_id\" IN (")
                .bind_in(&session_vals)
                .sql(") AND \"event_type\" IN ('llm/usage', 'llm/retry', 'run/error') ORDER BY \"session_id\" ASC, \"seq\" ASC");
            let rows = q.query_all(pool).await?;
            for row in rows {
                let session_id: String = row.get_index(0)?;
                let payload: Json<SessionEvent> = row.get_index(1)?;
                let event = payload.into_inner();
                match fetched.entry(session_id) {
                    std::collections::hash_map::Entry::Occupied(mut entry) => {
                        apply_session_telemetry(entry.get_mut(), &event);
                    }
                    std::collections::hash_map::Entry::Vacant(entry) => {
                        let mut candidate = SessionTelemetry::default();
                        if apply_session_telemetry(&mut candidate, &event) {
                            entry.insert(candidate);
                        }
                    }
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
        let active_ids: Vec<String> = table(session::TABLE)
            .where_eq(session::cols::departed, false)
            .pluck(session::cols::id, self.db.read_pool())
            .await?;
        self.telemetry_by_session_for(&active_ids).await
    }

    pub async fn prune_departed_events_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        if limit == 0 {
            return Ok(0);
        }
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                let backend = guard.backend();
                let mut departed_q = RawQuery::new(backend);
                departed_q
                    .sql("SELECT \"id\", \"hired_at\" FROM \"session\" WHERE \"departed\" = ")
                    .bind(SqlVal::Bool(true));
                let departed_rows = departed_q.query_all(&mut *guard).await?;
                if departed_rows.is_empty() {
                    return Ok((0, Vec::new()));
                }
                let mut departed: Vec<(String, i64)> = Vec::with_capacity(departed_rows.len());
                for row in departed_rows {
                    departed.push((row.get_index(0)?, row.get_index(1)?));
                }
                let departed_ids: Vec<String> = departed.iter().map(|(id, _)| id.clone()).collect();
                let latest_ended = latest_run_ended_by_session(&mut *guard, &departed_ids).await?;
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
                for chunk in expired_ids.chunks(MAX_SQL_BIND_PARAMS.saturating_sub(1).max(1)) {
                    if remaining == 0 {
                        break;
                    }
                    let chunk_vals: Vec<SqlVal> = chunk.iter().map(|s| SqlVal::Text(s.clone())).collect();
                    let mut q = RawQuery::new(backend);
                    q.sql("SELECT \"session_id\", \"seq\" FROM \"session_event\" WHERE \"session_id\" IN (")
                        .bind_in(&chunk_vals)
                        .sql(") ORDER BY \"session_id\" ASC, \"seq\" ASC LIMIT ")
                        .bind(SqlVal::Int(i64::try_from(remaining).unwrap_or(i64::MAX)));
                    let batch_rows = q.query_all(&mut *guard).await?;
                    remaining = remaining.saturating_sub(batch_rows.len());
                    for row in batch_rows {
                        pairs.push((row.get_index(0)?, row.get_index(1)?));
                    }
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
                    let sid_deleted = super::super::delete_by_parent_and_ids_chunked(
                        &mut *guard,
                        session_event::TABLE,
                        session_event::cols::session_id,
                        sid.as_str(),
                        session_event::cols::seq,
                        &seqs,
                    )
                    .await?;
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
        let (deleted, pruned_sessions) = super::super::prune_excess_per_parent_batch(
            &self.db,
            session_event::TABLE,
            session_event::cols::session_id,
            session_event::cols::seq,
            keep_per_session,
            limit,
        )
        .await?;
        if !pruned_sessions.is_empty() {
            self.telemetry_cache.lock().invalidate_many(pruned_sessions.iter().map(String::as_str));
        }
        Ok(deleted)
    }

    pub async fn list_live_or_recent_session_ids(&self, cutoff_ms: i64) -> DbResult<HashSet<String>> {
        let rows = query_all(self.db.read_pool(), "SELECT \"id\", \"departed\", \"hired_at\" FROM \"session\"", &[]).await?;
        let mut protected = HashSet::new();
        let mut departed = Vec::new();
        for row in rows {
            let id: String = row.get_index(0)?;
            let is_departed: bool = row.get_index(1)?;
            let hired_at: i64 = row.get_index(2)?;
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
        let latest_ended = latest_run_ended_by_session(self.db.read_pool(), &departed_ids).await?;
        for (sid, hired_at) in departed {
            if latest_ended.get(&sid).copied().unwrap_or(hired_at) >= cutoff_ms {
                protected.insert(sid);
            }
        }
        Ok(protected)
    }
}

async fn latest_run_ended_by_session(mut db: impl ReborrowExec, session_ids: &[String]) -> DbResult<HashMap<String, i64>> {
    if session_ids.is_empty() {
        return Ok(HashMap::new());
    }
    let mut latest_ended: HashMap<String, i64> = HashMap::new();
    for chunk in session_ids.chunks(MAX_SQL_BIND_PARAMS) {
        let exec = db.as_exec();
        let chunk_vals: Vec<SqlVal> = chunk.iter().map(|s| SqlVal::Text(s.clone())).collect();
        let mut q = RawQuery::new(exec.backend());
        q.sql("SELECT \"session\", \"ended_at\", \"started_at\" FROM \"session_run\" WHERE \"session\" IN (")
            .bind_in(&chunk_vals)
            .sql(")");
        for row in q.query_all(exec).await? {
            let sid: String = row.get_index(0)?;
            let ended_at: Option<i64> = row.get_index(1)?;
            let started_at: i64 = row.get_index(2)?;
            let ts = ended_at.unwrap_or(started_at);
            latest_ended.entry(sid).and_modify(|prev| *prev = std::cmp::Ord::max(*prev, ts)).or_insert(ts);
        }
    }
    Ok(latest_ended)
}
