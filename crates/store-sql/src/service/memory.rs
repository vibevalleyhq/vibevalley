//! Dual-backend persistence for agent memory rows (`memory`).

use std::sync::Arc;

use vibevalley_kit::db::{IntoExec, RowSetter, table};
use vibevalley_protocol::{Memory, MemoryKind};

pub use vibevalley_execution::store_types::NewMemory;

use super::sql::ReborrowExec;
use super::{MAX_SQL_BIND_PARAMS, with_write_tx};
use crate::db::entity::memory;
use crate::db::enums::{DbActorKind, DbMemoryKind};
use crate::db::{Database, DbResult, Tx};

fn read_memory(row: memory::Row) -> Memory {
    Memory {
        id: row.id,
        agent: row.agent,
        kind: row.kind.into(),
        text: row.body,
        author: row.author.into(),
        repo: row.repo,
        session: row.session,
        at: row.created_at,
        recalled: row.recalled,
        recalled_at: row.recalled_at,
        fading: false,
        source: None,
        scope: (!row.scope.is_empty()).then_some(row.scope),
        title: row.title,
        importance: Some(row.importance),
        replaced_by: row.replaced_by,
    }
}

async fn get_impl<'a>(db: impl IntoExec<'a>, id: &str) -> DbResult<Option<Memory>> {
    Ok(table(memory::TABLE).where_eq(memory::cols::id, id).first(db).await?.map(read_memory))
}

async fn list_impl<'a>(db: impl IntoExec<'a>, agent: &str, active_only: bool) -> DbResult<Vec<Memory>> {
    let rows = table(memory::TABLE)
        .where_eq(memory::cols::agent, agent)
        .when(active_only, |q| q.where_null(memory::cols::replaced_by))
        .order_desc(memory::cols::created_at)
        .order_desc(memory::cols::id)
        .get(db)
        .await?;
    Ok(rows.into_iter().map(read_memory).collect())
}

async fn list_all_active_impl<'a>(db: impl IntoExec<'a>) -> DbResult<Vec<Memory>> {
    let rows = table(memory::TABLE)
        .where_null(memory::cols::replaced_by)
        .order_desc(memory::cols::created_at)
        .order_desc(memory::cols::id)
        .get(db)
        .await?;
    Ok(rows.into_iter().map(read_memory).collect())
}

async fn list_farm_profiles_impl<'a>(db: impl IntoExec<'a>) -> DbResult<Vec<Memory>> {
    let rows = table(memory::TABLE)
        .where_eq(memory::cols::kind, DbMemoryKind::Profile)
        .where_eq(memory::cols::scope, "farm")
        .where_null(memory::cols::replaced_by)
        .order_desc(memory::cols::importance)
        .order_desc(memory::cols::updated_at)
        .order_desc(memory::cols::id)
        .get(db)
        .await?;
    Ok(rows.into_iter().map(read_memory).collect())
}

async fn list_active_scope_impl<'a>(db: impl IntoExec<'a>, agent: &str, kind: MemoryKind, scope: &str, repo: Option<&str>) -> DbResult<Vec<Memory>> {
    let query = table(memory::TABLE)
        .where_eq(memory::cols::kind, DbMemoryKind::from(kind))
        .where_eq(memory::cols::scope, scope)
        .where_null(memory::cols::replaced_by)
        .when(scope != "farm", |q| q.where_eq(memory::cols::agent, agent));
    let query = match repo {
        Some(r) => query.where_eq(memory::cols::repo, Some(r)),
        None => query.where_null(memory::cols::repo),
    };
    let rows = query.order_desc(memory::cols::created_at).order_desc(memory::cols::id).get(db).await?;
    Ok(rows.into_iter().map(read_memory).collect())
}

const MEMORY_IN_CHUNK_SIZE: usize = MAX_SQL_BIND_PARAMS - 4;

fn set_memory_row(s: RowSetter, entry: &NewMemory, kind: DbMemoryKind) -> RowSetter {
    s.set(memory::cols::id, entry.id.as_str())
        .set(memory::cols::agent, entry.agent.as_str())
        .set(memory::cols::kind, kind)
        .set(memory::cols::scope, entry.scope.as_str())
        .set(memory::cols::title, entry.title.as_deref())
        .set(memory::cols::body, entry.body.as_str())
        .set(memory::cols::repo, entry.repo.as_deref())
        .set(memory::cols::session, entry.session.as_deref())
        .set(memory::cols::author, DbActorKind::from(entry.author))
        .set(memory::cols::importance, entry.importance)
        .set(memory::cols::replaced_by, Option::<String>::None)
        .set(memory::cols::created_at, entry.created_at)
        .set(memory::cols::updated_at, entry.created_at)
        .set(memory::cols::recalled, 0i64)
        .set(memory::cols::recalled_at, Option::<i64>::None)
}

async fn insert_impl<'a>(db: impl IntoExec<'a>, entry: &NewMemory) -> DbResult<()> {
    table(memory::TABLE).insert(|s| set_memory_row(s, entry, entry.kind.into())).exec(db).await?;
    Ok(())
}

async fn insert_many_impl<'a>(db: impl IntoExec<'a>, entries: &[NewMemory]) -> DbResult<()> {
    if entries.is_empty() {
        return Ok(());
    }
    table(memory::TABLE)
        .insert_all(entries, |s, entry| set_memory_row(s, entry, entry.kind.into()), db)
        .await?;
    Ok(())
}

async fn mark_replaced_by_impl(mut db: impl ReborrowExec, ids: &[String], replaced_by: &str, at: i64) -> DbResult<u64> {
    if ids.is_empty() {
        return Ok(0);
    }
    let mut affected = 0u64;
    for chunk in ids.chunks(MEMORY_IN_CHUNK_SIZE) {
        affected += table(memory::TABLE)
            .where_in(memory::cols::id, chunk.iter().map(String::as_str))
            .update(|s| s.set(memory::cols::replaced_by, Some(replaced_by)).set(memory::cols::updated_at, at))
            .exec(db.as_exec())
            .await?;
    }
    Ok(affected)
}

async fn delete_agent_notes_impl<'a>(db: impl IntoExec<'a>, agent: &str) -> DbResult<u64> {
    let affected = table(memory::TABLE)
        .where_eq(memory::cols::agent, agent)
        .where_eq(memory::cols::kind, DbMemoryKind::Note)
        .where_ne(memory::cols::author, DbActorKind::User)
        .delete(db)
        .await?;
    Ok(affected)
}

async fn delete_impl<'a>(db: impl IntoExec<'a>, agent: &str, id: &str) -> DbResult<u64> {
    let affected = table(memory::TABLE)
        .where_eq(memory::cols::agent, agent)
        .where_eq(memory::cols::id, id)
        .delete(db)
        .await?;
    Ok(affected)
}

async fn delete_many_impl(mut db: impl ReborrowExec, agent: &str, ids: &[String]) -> DbResult<u64> {
    if ids.is_empty() {
        return Ok(0);
    }
    let mut affected = 0u64;
    for chunk in ids.chunks(MEMORY_IN_CHUNK_SIZE) {
        affected += table(memory::TABLE)
            .where_eq(memory::cols::agent, agent)
            .where_in(memory::cols::id, chunk.iter().map(String::as_str))
            .delete(db.as_exec())
            .await?;
    }
    Ok(affected)
}

async fn upsert_issue_memory_impl<'a>(db: impl IntoExec<'a>, entry: &NewMemory) -> DbResult<()> {
    table(memory::TABLE)
        .upsert(
            &[memory::cols::agent.name(), memory::cols::session.name()],
            |s| set_memory_row(s, entry, DbMemoryKind::Issue),
            |spec| {
                spec.target_where("kind = 'issue'").update_cols(&[
                    memory::cols::scope.name(),
                    memory::cols::title.name(),
                    memory::cols::body.name(),
                    memory::cols::repo.name(),
                    memory::cols::importance.name(),
                    memory::cols::replaced_by.name(),
                    memory::cols::created_at.name(),
                    memory::cols::updated_at.name(),
                ])
            },
        )
        .exec(db)
        .await?;
    Ok(())
}

#[derive(Clone)]
pub struct MemoryService {
    db: Arc<Database>,
}

impl MemoryService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    pub async fn get(&self, id: &str) -> DbResult<Option<Memory>> {
        get_impl(self.db.read_pool(), id).await
    }

    pub async fn list(&self, agent: &str) -> DbResult<Vec<Memory>> {
        list_impl(self.db.read_pool(), agent, true).await
    }

    pub async fn list_all(&self, agent: &str) -> DbResult<Vec<Memory>> {
        list_impl(self.db.read_pool(), agent, false).await
    }

    pub async fn list_all_active(&self) -> DbResult<Vec<Memory>> {
        list_all_active_impl(self.db.read_pool()).await
    }

    pub async fn list_farm_profiles(&self) -> DbResult<Vec<Memory>> {
        list_farm_profiles_impl(self.db.read_pool()).await
    }

    pub async fn list_in_tx(&self, tx: &Tx, agent: &str) -> DbResult<Vec<Memory>> {
        let mut guard = tx.lock().await;
        list_impl(&mut *guard, agent, true).await
    }

    /// Atomically inserts `entry` and marks any overlapping active memory in the same scope
    /// with `replaced_by = Some(entry.id)` inside a single write transaction.
    pub async fn insert_superseding(&self, entry: &NewMemory, overlaps: impl Fn(&Memory) -> bool + Send) -> DbResult<Vec<String>> {
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
            let candidates = list_active_scope_impl(&mut *guard, &entry.agent, entry.kind, &entry.scope, entry.repo.as_deref()).await?;
            let superseded_ids: Vec<String> = candidates.iter().filter(|m| overlaps(m)).map(|m| m.id.clone()).collect();
            insert_impl(&mut *guard, entry).await?;
            if !superseded_ids.is_empty() {
                mark_replaced_by_impl(&mut *guard, &superseded_ids, &entry.id, entry.created_at).await?;
            }
            Ok(superseded_ids)
        })
        .await
    }

    /// Atomically replaces all non-user notes for `agent` with `notes`.
    pub async fn rewrite_agent_notes(&self, agent: &str, notes: &[NewMemory]) -> DbResult<usize> {
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
            delete_agent_notes_impl(&mut *guard, agent).await?;
            insert_many_impl(&mut *guard, notes).await?;
            Ok(notes.len())
        })
        .await
    }

    pub async fn delete(&self, agent: &str, id: &str) -> DbResult<u64> {
        delete_impl(self.db.write_pool(), agent, id).await
    }

    pub async fn delete_many_in_tx(&self, tx: &Tx, agent: &str, ids: &[String]) -> DbResult<u64> {
        let mut guard = tx.lock().await;
        delete_many_impl(&mut *guard, agent, ids).await
    }

    pub async fn record_recalled(&self, ids: &[String], at: i64) -> DbResult<u64> {
        if ids.is_empty() {
            return Ok(0);
        }
        let mut affected = 0u64;
        for chunk in ids.chunks(MEMORY_IN_CHUNK_SIZE) {
            affected += table(memory::TABLE)
                .where_in(memory::cols::id, chunk.iter().map(String::as_str))
                .update(|s| s.increment(memory::cols::recalled, 1).set(memory::cols::recalled_at, Some(at)))
                .exec(self.db.write_pool())
                .await?;
        }
        Ok(affected)
    }

    pub async fn upsert_issue_memory_in_tx(&self, tx: &Tx, entry: &NewMemory) -> DbResult<()> {
        let mut guard = tx.lock().await;
        upsert_issue_memory_impl(&mut *guard, entry).await
    }

    /// Searches active memories for `agent` using SQLite FTS5 (`memory_fts`) or PostgreSQL
    /// trigram GIN (`memory_text_trgm_idx`) with exact case-insensitive substring fallback.
    #[cfg(test)]
    pub(super) async fn search(&self, agent: &str, text: &str, limit: u64) -> DbResult<Vec<Memory>> {
        use vibevalley_kit::db::{RawQuery, SqlVal};

        use super::fts5_trigram_phrase;
        use crate::db::DbBackend;

        let trimmed = text.trim();
        if trimmed.is_empty() || limit == 0 {
            return Ok(Vec::new());
        }
        let pool = self.db.read_pool();
        let backend = pool.backend();
        let mut q = RawQuery::new(backend);
        q.sql(
            "SELECT memory.id, memory.agent, memory.kind, memory.scope, memory.title, memory.body, memory.repo, memory.session, memory.author, memory.importance, memory.replaced_by, memory.created_at, memory.updated_at, memory.recalled, memory.recalled_at FROM memory",
        );

        if backend == DbBackend::Sqlite
            && let Some(phrase) = fts5_trigram_phrase(trimmed)
        {
            q.sql(" INNER JOIN memory_fts ON memory_fts.rowid = memory.rowid WHERE memory.agent = ")
                .bind(SqlVal::Text(agent.to_owned()))
                .sql(" AND memory.replaced_by IS NULL AND memory_fts MATCH ")
                .bind(SqlVal::Text(phrase));
        } else {
            let pattern = format!("%{}%", super::escape_like(&trimmed.to_lowercase()));
            q.sql(" WHERE memory.agent = ")
                .bind(SqlVal::Text(agent.to_owned()))
                .sql(" AND memory.replaced_by IS NULL AND LOWER(COALESCE(memory.title, '') || ' ' || memory.body) LIKE ")
                .bind(SqlVal::Text(pattern))
                .sql(" ESCAPE '\\'");
        }

        q.sql(" ORDER BY memory.created_at DESC, memory.id DESC LIMIT ")
            .bind(SqlVal::Int(i64::try_from(limit).unwrap_or(i64::MAX)));

        let rows: Vec<memory::Row> = self
            .db
            .query_metrics()
            .observe("memory.search", "SELECT memory (search)", q.fetch_all(pool))
            .await?;
        Ok(rows.into_iter().map(read_memory).collect())
    }
}
