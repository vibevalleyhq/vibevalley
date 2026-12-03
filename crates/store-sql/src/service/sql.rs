//! Shared SQLite/PostgreSQL query and transaction helpers internal to `crate::service`.

use std::future::Future;

pub(super) use vibevalley_kit::db::query::escape_like;
pub(super) use vibevalley_kit::db::schema::{MAX_SQL_BIND_PARAMS, batch_chunk_rows};
use vibevalley_kit::db::{
    Col, ExecRef, FromSqlRow, IntoExec, IntoSqlVal, QbError, RawQuery, RowSetter, SqlPool, SqlRow, SqlTx, SqlVal, TableDef, TableQuery, table,
};

use crate::db::{Database, DbError, DbResult, Tx, begin_write_tx, commit_tx, rollback_tx};

pub(super) const DEFAULT_CAS_ATTEMPTS: usize = 5;

/// Execution target that can be reborrowed across multiple sequential statements (e.g. chunked deletes).
pub(super) trait ReborrowExec {
    fn as_exec(&mut self) -> ExecRef<'_>;
}

impl ReborrowExec for SqlPool {
    fn as_exec(&mut self) -> ExecRef<'_> {
        (&*self).into_exec()
    }
}

impl ReborrowExec for &SqlPool {
    fn as_exec(&mut self) -> ExecRef<'_> {
        (*self).into_exec()
    }
}

impl ReborrowExec for SqlTx {
    fn as_exec(&mut self) -> ExecRef<'_> {
        self.into_exec()
    }
}

impl<T: ReborrowExec + ?Sized> ReborrowExec for &mut T {
    fn as_exec(&mut self) -> ExecRef<'_> {
        (**self).as_exec()
    }
}

/// Formats a search string as a quoted SQLite FTS5 trigram phrase when it has at least
/// 3 Unicode scalar characters (the minimum length supported by FTS5's `trigram` tokenizer).
pub(super) fn fts5_trigram_phrase(raw: &str) -> Option<String> {
    let trimmed = raw.trim();
    if trimmed.chars().count() < 3 {
        return None;
    }
    Some(format!("\"{}\"", trimmed.replace('"', "\"\"")))
}

pub(super) async fn update_col_by_id<'a, R, T, V>(db: impl IntoExec<'a>, def: TableDef<R>, id_col: Col<String>, id: &str, col: Col<T>, val: V) -> DbResult<()>
where
    R: FromSqlRow,
    V: IntoSqlVal<T>,
{
    table(def).where_eq(id_col, id).update(|s| s.set(col, val)).exec(db).await?;
    Ok(())
}

pub(super) async fn delete_by_id<'a, R>(db: impl IntoExec<'a>, def: TableDef<R>, id_col: Col<String>, id: &str) -> DbResult<()>
where
    R: FromSqlRow,
{
    table(def).where_eq(id_col, id).delete(db).await?;
    Ok(())
}

/// Executes an optimistic-locking row update guarded by `id_col == id AND rev_col == expected_revision`,
/// setting `rev_col = expected_revision + 1` along with `build`, returning `expected_revision + 1`
/// or [`DbError::RevisionConflict`] with the stored revision.
#[allow(clippy::too_many_arguments)]
pub(super) async fn exec_cas_update<'a, R>(
    db: impl IntoExec<'a>,
    entity_name: &'static str,
    def: TableDef<R>,
    id_col: Col<String>,
    rev_col: Col<i64>,
    id: &str,
    expected_revision: i64,
    build: impl FnOnce(RowSetter) -> RowSetter,
) -> DbResult<i64>
where
    R: FromSqlRow,
{
    table(def)
        .where_eq(id_col, id)
        .update_cas(rev_col, expected_revision, build)
        .exec(db)
        .await
        .map_err(|err| match err {
            QbError::RevisionConflict { expected, actual, .. } => DbError::RevisionConflict {
                entity: entity_name,
                id: id.to_owned(),
                expected,
                actual,
            },
            other => DbError::from(other),
        })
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
    let tx = begin_write_tx(db.write_pool()).await.map_err(E::from)?;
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

/// Deletes all rows in `def` matching `id_col IN ids`, chunked by `MAX_SQL_BIND_PARAMS`.
pub(super) async fn delete_by_ids_chunked<R, T, V>(mut db: impl ReborrowExec, def: TableDef<R>, id_col: Col<T>, ids: &[V]) -> DbResult<u64>
where
    R: FromSqlRow,
    V: Clone + IntoSqlVal<T>,
{
    if ids.is_empty() {
        return Ok(0);
    }
    let mut deleted = 0u64;
    for chunk in ids.chunks(MAX_SQL_BIND_PARAMS) {
        deleted += table(def).where_in(id_col, chunk.iter().cloned()).delete(db.as_exec()).await?;
    }
    Ok(deleted)
}

/// Deletes all rows in `def` matching `parent_col == parent_id AND child_col IN child_ids`,
/// chunked by `MAX_SQL_BIND_PARAMS - 1`.
pub(super) async fn delete_by_parent_and_ids_chunked<R, PT, P, CT, V>(
    mut db: impl ReborrowExec,
    def: TableDef<R>,
    parent_col: Col<PT>,
    parent_id: P,
    child_col: Col<CT>,
    child_ids: &[V],
) -> DbResult<u64>
where
    R: FromSqlRow,
    P: Clone + IntoSqlVal<PT>,
    V: Clone + IntoSqlVal<CT>,
{
    if child_ids.is_empty() {
        return Ok(0);
    }
    let mut deleted = 0u64;
    for chunk in child_ids.chunks(MAX_SQL_BIND_PARAMS.saturating_sub(1).max(1)) {
        deleted += table(def)
            .where_eq(parent_col, parent_id.clone())
            .where_in(child_col, chunk.iter().cloned())
            .delete(db.as_exec())
            .await?;
    }
    Ok(deleted)
}

/// Deletes up to `limit` rows from `def` matching `filter`, ordered ascending by `id_col`.
pub(super) async fn prune_by_cutoff_batch<R, F>(db: &Database, def: TableDef<R>, id_col: Col<i64>, limit: u64, filter: F) -> DbResult<u64>
where
    R: FromSqlRow,
    F: FnOnce(TableQuery<R>) -> TableQuery<R>,
{
    if limit == 0 {
        return Ok(0);
    }
    let limit = usize::try_from(limit).unwrap_or(usize::MAX);
    with_write_tx(db, async |tx| {
        let mut guard = tx.lock().await;
        let ids: Vec<i64> = filter(table(def)).order_asc(id_col).limit(limit).pluck(id_col, &mut *guard).await?;
        delete_by_ids_chunked(&mut *guard, def, id_col, &ids).await
    })
    .await
}

/// Deletes up to `limit` oldest rows exceeding `keep_per_parent` per distinct `parent_col`,
/// returning `(total_deleted, pruned_parent_ids)`.
pub(super) async fn prune_excess_per_parent_batch<R>(
    db: &Database,
    def: TableDef<R>,
    parent_col: Col<String>,
    seq_col: Col<i64>,
    keep_per_parent: u64,
    limit: u64,
) -> DbResult<(u64, Vec<String>)>
where
    R: FromSqlRow,
{
    if keep_per_parent == 0 || limit == 0 {
        return Ok((0, Vec::new()));
    }
    let keep_offset = usize::try_from(keep_per_parent).unwrap_or(usize::MAX);
    with_write_tx(db, async |tx| {
        let mut guard = tx.lock().await;
        let parent_ids: Vec<String> = table(def).distinct().pluck(parent_col, &mut *guard).await?;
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
            let excess_seqs: Vec<i64> = table(def)
                .where_eq(parent_col, &parent_id)
                .order_desc(seq_col)
                .offset(keep_offset)
                .limit(remaining)
                .pluck(seq_col, &mut *guard)
                .await?;
            if excess_seqs.is_empty() {
                continue;
            }
            remaining = remaining.saturating_sub(excess_seqs.len());
            let parent_deleted = delete_by_parent_and_ids_chunked(&mut *guard, def, parent_col, parent_id.as_str(), seq_col, &excess_seqs).await?;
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

/// Runs a chunked `SELECT ... WHERE col IN (...)` query over `items`, mapping each row with `map_row`.
pub(super) async fn query_chunked_in<T, R>(
    pool: &SqlPool,
    sql_prefix: &str,
    items: &[T],
    to_val: impl Fn(T) -> SqlVal + Copy,
    map_row: impl Fn(&SqlRow) -> DbResult<R> + Copy,
) -> DbResult<Vec<R>>
where
    T: Clone,
{
    let backend = pool.backend();
    query_chunked(items, |chunk| async move {
        let vals: Vec<SqlVal> = chunk.into_iter().map(to_val).collect();
        let mut q = RawQuery::new(backend);
        q.sql(sql_prefix).bind_in(&vals).sql(")");
        let rows = q.query_all(pool).await?;
        rows.iter().map(map_row).collect()
    })
    .await
}

/// Concisely generates `read_pool`, `write_pool`, and `tx.lock().await` forwarding methods on domain services.
macro_rules! db_delegate {
    () => {};
    ($vis:vis read fn $name:ident ($($arg:ident : $ty:ty),* $(,)?) -> $ret:ty => $imp:path; $($rest:tt)*) => {
        $vis async fn $name(&self, $($arg : $ty),*) -> $ret {
            $imp(self.db.read_pool() $(, $arg)*).await
        }
        crate::service::sql::db_delegate!($($rest)*);
    };
    ($vis:vis write fn $name:ident ($($arg:ident : $ty:ty),* $(,)?) -> $ret:ty => $imp:path; $($rest:tt)*) => {
        $vis async fn $name(&self, $($arg : $ty),*) -> $ret {
            $imp(self.db.write_pool() $(, $arg)*).await
        }
        crate::service::sql::db_delegate!($($rest)*);
    };
    ($vis:vis tx fn $name:ident ($($arg:ident : $ty:ty),* $(,)?) -> $ret:ty => $imp:path; $($rest:tt)*) => {
        #[allow(clippy::too_many_arguments)]
        $vis async fn $name(&self, tx: &crate::db::Tx $(, $arg : $ty)*) -> $ret {
            let mut guard = tx.lock().await;
            $imp(&mut *guard $(, $arg)*).await
        }
        crate::service::sql::db_delegate!($($rest)*);
    };
}

pub(crate) use db_delegate;
pub(crate) use delegate_async_port;
