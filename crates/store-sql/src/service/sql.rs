//! Shared SQLite/PostgreSQL query and transaction helpers internal to `crate::service`.

use std::future::Future;

use sea_orm::sea_query::Expr;
use sea_orm::{ColumnTrait, ConnectionTrait, EntityTrait, PrimaryKeyTrait, QueryFilter, QuerySelect, Update};
use vibevalley_kit::db::retry_cas_locked;
pub(super) use vibevalley_kit::db::schema::{MAX_SQL_BIND_PARAMS, batch_chunk_rows};
use vibevalley_kit::sync::KeyLock;

use crate::db::{Database, DbError, DbResult, Tx, begin_write_tx, commit_tx, rollback_tx};

pub(super) const DEFAULT_CAS_ATTEMPTS: usize = 5;

/// Formats a search string as a quoted SQLite FTS5 trigram phrase when it has at least
/// 3 Unicode scalar characters (the minimum length supported by FTS5's `trigram` tokenizer).
pub(super) fn fts5_trigram_phrase(raw: &str) -> Option<String> {
    let trimmed = raw.trim();
    if trimmed.chars().count() < 3 {
        return None;
    }
    Some(format!("\"{}\"", trimmed.replace('"', "\"\"")))
}

pub(super) fn escape_like(value: &str) -> String {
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

pub(super) async fn update_col_by_id<E, C, V>(db: &C, id_col: E::Column, id: &str, col: E::Column, val: V) -> DbResult<()>
where
    E: EntityTrait + Default,
    E::Column: ColumnTrait,
    V: Into<sea_orm::Value>,
    C: ConnectionTrait,
{
    Update::many(E::default())
        .col_expr(col, Expr::value(val))
        .filter(id_col.eq(id))
        .exec(db)
        .await?;
    Ok(())
}

pub(super) async fn delete_by_id<E, C>(db: &C, id: &str) -> DbResult<()>
where
    E: EntityTrait,
    C: ConnectionTrait,
    <E::PrimaryKey as PrimaryKeyTrait>::ValueType: From<String>,
{
    E::delete_by_id(id.to_owned()).exec(db).await?;
    Ok(())
}

/// Executes an optimistic-locking row update guarded by `rev_col == expected_revision`,
/// returning `expected_revision + 1` or [`DbError::RevisionConflict`] with the stored revision.
pub(super) async fn exec_cas_update<E, C>(
    db: &C,
    entity_name: &'static str,
    id_col: E::Column,
    rev_col: E::Column,
    id: &str,
    expected_revision: i64,
    model: E::ActiveModel,
) -> DbResult<i64>
where
    E: EntityTrait,
    E::Column: ColumnTrait,
    <E::PrimaryKey as PrimaryKeyTrait>::ValueType: From<String>,
    C: ConnectionTrait,
{
    let res = E::update_many()
        .set(model)
        .filter(id_col.eq(id))
        .filter(rev_col.eq(expected_revision))
        .exec(db)
        .await?;
    if res.rows_affected == 0 {
        let actual: Option<i64> = E::find_by_id(id.to_owned()).select_only().column(rev_col).into_tuple().one(db).await?;
        return Err(DbError::RevisionConflict {
            entity: entity_name,
            id: id.to_owned(),
            expected: expected_revision,
            actual,
        });
    }
    Ok(expected_revision.saturating_add(1))
}

/// Runs `attempt_fn` under per-entity `locks` with bounded CAS conflict retries via [`retry_cas_locked`].
pub(super) async fn retry_cas<T, E, F, Fut>(locks: &KeyLock<String>, key: String, is_conflict: impl Fn(&E) -> bool, attempt_fn: F) -> Result<T, E>
where
    F: FnMut(usize) -> Fut,
    Fut: Future<Output = Result<T, E>>,
{
    retry_cas_locked(locks, key, DEFAULT_CAS_ATTEMPTS, is_conflict, attempt_fn).await
}

/// Runs a write transaction, committing on `Ok` and rolling back on `Err`.
pub(super) async fn with_write_tx<T, E>(db: &Database, f: impl AsyncFnOnce(&Tx) -> Result<T, E>) -> Result<T, E>
where
    E: From<DbError>,
{
    let tx = begin_write_tx(db.write_conn()).await.map_err(E::from)?;
    match f(&tx).await {
        Ok(val) => {
            commit_tx(tx).await.map_err(E::from)?;
            Ok(val)
        }
        Err(err) => {
            let _ = rollback_tx(tx).await;
            Err(err)
        }
    }
}
