//! Shared SQLite/PostgreSQL query and transaction helpers internal to `crate::service`.

use std::future::Future;

use sea_orm::sea_query::Expr;
use sea_orm::{ColumnTrait, ConnectionTrait, EntityTrait, PrimaryKeyTrait, QueryFilter, QueryOrder, QuerySelect, Select, Update};
pub(super) use vibevalley_kit::db::schema::{MAX_SQL_BIND_PARAMS, batch_chunk_rows};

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

impl vibevalley_kit::db::TxBackend for super::Service {
    type Tx = Tx;
    type Error = DbError;

    async fn begin(&self) -> Result<Self::Tx, Self::Error> {
        self.begin_tx().await
    }

    async fn commit(&self, tx: Self::Tx) -> Result<(), Self::Error> {
        commit_tx(tx).await
    }

    async fn rollback(&self, tx: Self::Tx) -> Result<(), Self::Error> {
        rollback_tx(tx).await
    }

    fn is_conflict(&self, err: &Self::Error) -> bool {
        err.is_revision_conflict()
    }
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

/// Runs an async chunked query over `items` split into chunks of `chunk_size` (at least 1),
/// concatenating all returned rows.
pub(super) async fn query_chunked_with<T, R, F, Fut>(items: &[T], chunk_size: usize, mut fetch: F) -> DbResult<Vec<R>>
where
    T: Clone,
    F: FnMut(Vec<T>) -> Fut,
    Fut: Future<Output = DbResult<Vec<R>>>,
{
    if items.is_empty() {
        return Ok(Vec::new());
    }
    let mut out = Vec::new();
    for chunk in items.chunks(chunk_size.max(1)) {
        out.extend(fetch(chunk.to_vec()).await?);
    }
    Ok(out)
}

/// Runs an async chunked query over `items` split into `MAX_SQL_BIND_PARAMS` chunks.
pub(super) async fn query_chunked<T, R, F, Fut>(items: &[T], fetch: F) -> DbResult<Vec<R>>
where
    T: Clone,
    F: FnMut(Vec<T>) -> Fut,
    Fut: Future<Output = DbResult<Vec<R>>>,
{
    query_chunked_with(items, MAX_SQL_BIND_PARAMS, fetch).await
}

/// Deletes all rows in `E` matching `id_col IN ids`, chunked by `MAX_SQL_BIND_PARAMS`.
pub(super) async fn delete_by_ids_chunked<E, C, V>(db: &C, id_col: E::Column, ids: &[V]) -> DbResult<u64>
where
    E: EntityTrait,
    E::Column: ColumnTrait,
    C: ConnectionTrait,
    V: Clone + Into<sea_orm::Value>,
{
    if ids.is_empty() {
        return Ok(0);
    }
    let mut deleted = 0u64;
    for chunk in ids.chunks(MAX_SQL_BIND_PARAMS) {
        let res = E::delete_many().filter(id_col.is_in(chunk.iter().cloned())).exec(db).await?;
        deleted += res.rows_affected;
    }
    Ok(deleted)
}

/// Deletes all rows in `E` matching `parent_col == parent_id AND child_col IN child_ids`,
/// chunked by `MAX_SQL_BIND_PARAMS - 1`.
pub(super) async fn delete_by_parent_and_ids_chunked<E, C, P, V>(
    db: &C,
    parent_col: E::Column,
    parent_id: P,
    child_col: E::Column,
    child_ids: &[V],
) -> DbResult<u64>
where
    E: EntityTrait,
    E::Column: ColumnTrait,
    C: ConnectionTrait,
    P: Clone + Into<sea_orm::Value>,
    V: Clone + Into<sea_orm::Value>,
{
    if child_ids.is_empty() {
        return Ok(0);
    }
    let mut deleted = 0u64;
    for chunk in child_ids.chunks(MAX_SQL_BIND_PARAMS.saturating_sub(1).max(1)) {
        let res = E::delete_many()
            .filter(parent_col.eq(parent_id.clone()))
            .filter(child_col.is_in(chunk.iter().cloned()))
            .exec(db)
            .await?;
        deleted += res.rows_affected;
    }
    Ok(deleted)
}

/// Deletes up to `limit` rows from `E` matching `filter`, ordered ascending by `id_col`.
pub(super) async fn prune_by_cutoff_batch<E, F>(db: &Database, id_col: E::Column, limit: u64, filter: F) -> DbResult<u64>
where
    E: EntityTrait,
    E::Column: ColumnTrait,
    F: FnOnce(Select<E>) -> Select<E>,
{
    if limit == 0 {
        return Ok(0);
    }
    with_write_tx(db, async |tx| {
        let ids: Vec<i64> = filter(E::find().select_only().column(id_col))
            .order_by_asc(id_col)
            .limit(limit)
            .into_tuple()
            .all(tx)
            .await?;
        delete_by_ids_chunked::<E, _, _>(tx, id_col, &ids).await
    })
    .await
}

/// Deletes up to `limit` oldest rows exceeding `keep_per_parent` per distinct `parent_col`,
/// returning `(total_deleted, pruned_parent_ids)`.
pub(super) async fn prune_excess_per_parent_batch<E>(
    db: &Database,
    parent_col: E::Column,
    seq_col: E::Column,
    keep_per_parent: u64,
    limit: u64,
) -> DbResult<(u64, Vec<String>)>
where
    E: EntityTrait,
    E::Column: ColumnTrait,
{
    if keep_per_parent == 0 || limit == 0 {
        return Ok((0, Vec::new()));
    }
    with_write_tx(db, async |tx| {
        let parent_ids: Vec<String> = E::find().select_only().column(parent_col).distinct().into_tuple().all(tx).await?;
        if parent_ids.is_empty() {
            return Ok((0, Vec::new()));
        }
        let mut remaining = usize::try_from(limit).unwrap_or(usize::MAX);
        let mut deleted = 0u64;
        let mut pruned_parents = Vec::new();
        for parent_id in parent_ids {
            if remaining == 0 {
                break;
            }
            let excess_seqs: Vec<i64> = E::find()
                .select_only()
                .column(seq_col)
                .filter(parent_col.eq(&parent_id))
                .order_by_desc(seq_col)
                .offset(keep_per_parent)
                .limit(remaining as u64)
                .into_tuple()
                .all(tx)
                .await?;
            if excess_seqs.is_empty() {
                continue;
            }
            remaining = remaining.saturating_sub(excess_seqs.len());
            let parent_deleted = delete_by_parent_and_ids_chunked::<E, _, _, _>(tx, parent_col, parent_id.clone(), seq_col, &excess_seqs).await?;
            if parent_deleted > 0 {
                deleted += parent_deleted;
                pruned_parents.push(parent_id);
            }
        }
        Ok((deleted, pruned_parents))
    })
    .await
}

/// Generates `Box::pin(async move { ... })` async port trait methods delegating to a
/// service field or free transaction helper, eliminating per-domain `delegate_*!` macros.
macro_rules! delegate_async_port {
    (
        target = $self_ident:ident . $($field:ident).+,
        future = $fut:ident,
        err = $err_ty:ty,
        map_err = $map_err:expr;
        $($body:tt)*
    ) => {
        crate::service::sql::delegate_async_port!(@method ($self_ident.$($field).+), $fut, $err_ty, $map_err; $($body)*);
    };
    (@method ($self_ident:ident.$($field:ident).+), $fut:ident, $err_ty:ty, $map_err:expr;) => {};
    (@method ($self_ident:ident.$($field:ident).+), $fut:ident, $err_ty:ty, $map_err:expr;
        fn $hfn:ident<$lt:lifetime>(&$slf_lt:lifetime self $(, $arg:ident : $ty:ty)*) -> $ret:ty => $sfn:ident;
        $($rest:tt)*
    ) => {
        fn $hfn<$lt>(&$slf_lt $self_ident $(, $arg : $ty)*) -> $fut<$lt, Result<$ret, $err_ty>> {
            Box::pin(async move { $self_ident.$($field).+.$sfn($($arg),*).await.map_err($map_err) })
        }
        crate::service::sql::delegate_async_port!(@method ($self_ident.$($field).+), $fut, $err_ty, $map_err; $($rest)*);
    };
    (@method ($self_ident:ident.$($field:ident).+), $fut:ident, $err_ty:ty, $map_err:expr;
        fn $hfn:ident(&self $(, $arg:ident : $ty:ty)*) -> $ret:ty => $sfn:ident;
        $($rest:tt)*
    ) => {
        fn $hfn(&$self_ident $(, $arg : $ty)*) -> $fut<'_, Result<$ret, $err_ty>> {
            Box::pin(async move { $self_ident.$($field).+.$sfn($($arg),*).await.map_err($map_err) })
        }
        crate::service::sql::delegate_async_port!(@method ($self_ident.$($field).+), $fut, $err_ty, $map_err; $($rest)*);
    };
    (
        tx = $tx_method:ident,
        future = $fut:ident,
        err = $err_ty:ty,
        map_err = $map_err:expr;
        $($body:tt)*
    ) => {
        crate::service::sql::delegate_async_port!(@tx $tx_method, $fut, $err_ty, $map_err; $($body)*);
    };
    (@tx $tx_method:ident, $fut:ident, $err_ty:ty, $map_err:expr;) => {};
    (@tx $tx_method:ident, $fut:ident, $err_ty:ty, $map_err:expr;
        fn $hfn:ident<$lt:lifetime>(&$slf_lt:lifetime mut self $(, $arg:ident : $ty:ty)*) -> $ret:ty => $target:path;
        $($rest:tt)*
    ) => {
        fn $hfn<$lt>(&$slf_lt mut self $(, $arg : $ty)*) -> $fut<$lt, Result<$ret, $err_ty>> {
            Box::pin(async move { $target(self.$tx_method() $(, $arg)*).await.map_err($map_err) })
        }
        crate::service::sql::delegate_async_port!(@tx $tx_method, $fut, $err_ty, $map_err; $($rest)*);
    };
    (@tx $tx_method:ident, $fut:ident, $err_ty:ty, $map_err:expr;
        fn $hfn:ident(&mut self $(, $arg:ident : $ty:ty)*) -> $ret:ty => $target:path;
        $($rest:tt)*
    ) => {
        fn $hfn(&mut self $(, $arg : $ty)*) -> $fut<'_, Result<$ret, $err_ty>> {
            Box::pin(async move { $target(self.$tx_method() $(, $arg)*).await.map_err($map_err) })
        }
        crate::service::sql::delegate_async_port!(@tx $tx_method, $fut, $err_ty, $map_err; $($rest)*);
    };
}

pub(crate) use delegate_async_port;
