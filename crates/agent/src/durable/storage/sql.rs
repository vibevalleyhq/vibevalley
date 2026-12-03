//! Dual-backend SQL `StorageBackend` supporting SQLite and PostgreSQL via `vibevalley_kit::db`.

use std::path::Path;
use std::sync::Arc;

use futures_util::FutureExt as _;
use serde_json::Value;
use tokio::sync::{Mutex as AsyncMutex, MutexGuard, mpsc};
use vibevalley_kit::db::engine::{DbBackendKind, PostgresPoolConfig, SqlPool, SqlitePoolConfig, connect_sqlite_pool, connect_sqlite_url};
use vibevalley_kit::db::qb::SqlTx;
use vibevalley_kit::sync::Mutex;

use super::live::LiveHub;
use super::ops;
use super::{BoxFuture, CursorPage, PruneReport, QuerySpec, ReadAsyncOp, StorageBackend, StorageRead, StorageWrite, WriteAsyncOp};
use crate::durable::migration;
use crate::durable::{
    CommitStats, Conversation, Document, DocumentEvent, Entry, Error, Result, Signal, Submission, SubmissionStatus, Task, TaskStatus, now_ms,
};

/// Active SQL transaction exposed via `Tx::db_tx()` / `Tx::sql_tx()` for same-transaction domain writes.
pub struct DbTx<'a> {
    tx: &'a AsyncMutex<SqlTx>,
    backend: DbBackendKind,
}

impl<'a> DbTx<'a> {
    pub fn new(tx: &'a AsyncMutex<SqlTx>, backend: DbBackendKind) -> Self {
        Self { tx, backend }
    }

    pub fn backend(&self) -> DbBackendKind {
        self.backend
    }

    /// Acquires mutable access to the active [`SqlTx`].
    ///
    /// Drop the returned guard before calling durable `Tx` methods on the same transaction
    /// to avoid re-locking.
    pub async fn lock(&self) -> MutexGuard<'a, SqlTx> {
        self.tx.lock().await
    }
}

struct SqlInner {
    write_pool: Mutex<Option<SqlPool>>,
    read_pool: Mutex<Option<SqlPool>>,
    write_lock: AsyncMutex<()>,
    backend: DbBackendKind,
    owns_pools: bool,
    read_only: bool,
    hub: LiveHub,
}

impl Drop for SqlInner {
    fn drop(&mut self) {
        self.hub.mark_closed();
        let _guard = vibevalley_kit::rt::handle().enter();
        self.read_pool.get_mut().take();
        self.write_pool.get_mut().take();
    }
}

fn durable_postgres_pool_config(url: &str) -> Result<PostgresPoolConfig> {
    let mut cfg = PostgresPoolConfig::new(url)?;
    cfg.slow_query_threshold = None;
    Ok(cfg)
}

/// `SqlPool`-backed `StorageBackend` supporting both SQLite and PostgreSQL.
#[derive(Clone)]
pub struct SqlStorage(Arc<SqlInner>);

impl SqlStorage {
    /// Connects to a SQLite or PostgreSQL database URL, runs durable migrations, and opens storage.
    pub async fn connect(url: &str) -> Result<Self> {
        Self::connect_with_clock(url, now_ms).await
    }

    /// Connects to a SQLite or PostgreSQL database URL with a custom clock.
    pub async fn connect_with_clock(url: &str, clock: impl Fn() -> i64 + Send + Sync + 'static) -> Result<Self> {
        if url.starts_with("sqlite:") {
            let cfg = SqlitePoolConfig::writer("").with_foreign_keys(false).with_slow_query_threshold(None);
            let pool = SqlPool::Sqlite(connect_sqlite_url(url, &cfg).await?);
            return Self::init(pool, None, true, false, clock).await;
        }
        #[cfg(feature = "postgres")]
        {
            let pg_cfg = durable_postgres_pool_config(url)?;
            let pool = SqlPool::Postgres(vibevalley_kit::db::engine::connect_postgres_pool(&pg_cfg).await?);
            Self::init(pool, None, true, false, clock).await
        }
        #[cfg(not(feature = "postgres"))]
        {
            let _ = durable_postgres_pool_config(url)?;
            Err(Error::Invalid("postgres feature is not enabled for durable SqlStorage".into()))
        }
    }

    /// Opens a file-backed SQLite database (with WAL and split read pool).
    pub async fn open_sqlite(path: &Path) -> Result<Self> {
        Self::open_sqlite_with_clock(Some(path), now_ms).await
    }

    /// Opens an in-memory SQLite database.
    pub async fn sqlite_memory() -> Result<Self> {
        Self::open_sqlite_with_clock(None, now_ms).await
    }

    /// Opens a file-backed or in-memory SQLite database with a custom clock.
    pub async fn open_sqlite_with_clock(path: Option<&Path>, clock: impl Fn() -> i64 + Send + Sync + 'static) -> Result<Self> {
        let (write_pool, read_pool) = match path {
            Some(file) => {
                let write_cfg = SqlitePoolConfig::writer(file).with_foreign_keys(false).with_slow_query_threshold(None);
                let write_pool = SqlPool::Sqlite(connect_sqlite_pool(&write_cfg).await?);
                migration::up(&write_pool).await?;

                let read_cfg = SqlitePoolConfig::reader(file, 4).with_slow_query_threshold(None);
                let read_pool = SqlPool::Sqlite(connect_sqlite_pool(&read_cfg).await?);
                (write_pool, Some(read_pool))
            }
            None => {
                let write_cfg = SqlitePoolConfig::in_memory().with_foreign_keys(false);
                let write_pool = SqlPool::Sqlite(connect_sqlite_pool(&write_cfg).await?);
                migration::up(&write_pool).await?;
                (write_pool, None)
            }
        };
        let backend = write_pool.backend();
        Ok(Self(Arc::new(SqlInner {
            write_pool: Mutex::new(Some(write_pool)),
            read_pool: Mutex::new(read_pool),
            write_lock: AsyncMutex::new(()),
            backend,
            owns_pools: true,
            read_only: false,
            hub: LiveHub::new(Arc::new(clock)),
        })))
    }

    /// Opens a file-backed SQLite database in read-only mode.
    pub async fn open_sqlite_read_only(path: &Path) -> Result<Self> {
        if !path.is_file() {
            return Err(Error::Invalid(format!("sqlite database does not exist: {}", path.display())));
        }
        let read_cfg = SqlitePoolConfig::reader(path, 4).with_slow_query_threshold(None);
        let read_pool = SqlPool::Sqlite(connect_sqlite_pool(&read_cfg).await?);
        let backend = read_pool.backend();
        Ok(Self(Arc::new(SqlInner {
            write_pool: Mutex::new(None),
            read_pool: Mutex::new(Some(read_pool)),
            write_lock: AsyncMutex::new(()),
            backend,
            owns_pools: true,
            read_only: true,
            hub: LiveHub::new(Arc::new(now_ms)),
        })))
    }

    /// Wraps externally managed [`SqlPool`] handles (e.g., server's shared pools) and runs durable migrations.
    pub async fn from_sql_pools(
        write: SqlPool,
        read: Option<SqlPool>,
        clock: impl Fn() -> i64 + Send + Sync + 'static,
    ) -> Result<Self> {
        Self::init(write, read, false, false, clock).await
    }

    async fn init(
        write: SqlPool,
        read: Option<SqlPool>,
        owns_pools: bool,
        read_only: bool,
        clock: impl Fn() -> i64 + Send + Sync + 'static,
    ) -> Result<Self> {
        if !read_only {
            migration::up(&write).await?;
        }
        let backend = write.backend();
        Ok(Self(Arc::new(SqlInner {
            write_pool: Mutex::new(Some(write)),
            read_pool: Mutex::new(read),
            write_lock: AsyncMutex::new(()),
            backend,
            owns_pools,
            read_only,
            hub: LiveHub::new(Arc::new(clock)),
        })))
    }

    fn clone_read_pool(&self) -> Result<SqlPool> {
        if self.0.hub.is_closed() {
            return Err(Error::Closed);
        }
        if let Some(pool) = self.0.read_pool.lock().as_ref() {
            return Ok(pool.clone());
        }
        self.0
            .write_pool
            .lock()
            .as_ref()
            .cloned()
            .ok_or_else(|| Error::Invalid("sql storage has no pool".into()))
    }

    fn clone_write_pool(&self) -> Result<SqlPool> {
        if self.0.hub.is_closed() {
            return Err(Error::Closed);
        }
        self.0
            .write_pool
            .lock()
            .as_ref()
            .cloned()
            .ok_or_else(|| Error::Invalid("sql storage has no writer pool".into()))
    }
}

impl StorageBackend for SqlStorage {
    fn kind(&self) -> &'static str {
        match self.0.backend {
            DbBackendKind::Sqlite => "sqlite",
            DbBackendKind::Postgres => "postgres",
        }
    }

    fn is_read_only(&self) -> bool {
        self.0.read_only
    }

    fn now_ms(&self) -> i64 {
        self.0.hub.now_ms()
    }

    fn read_dyn_async<'a>(&'a self, op: &'a mut dyn ReadAsyncOp<'a>) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            let pool = self.clone_read_pool()?;
            let txn = AsyncMutex::new(SqlTx::begin_read(&pool).await?);
            let outcome = {
                let reader = SqlTxView(&txn);
                std::panic::AssertUnwindSafe(op.call(&reader)).catch_unwind().await
            };
            let txn = txn.into_inner();
            match outcome {
                Ok(Ok(())) => {
                    txn.commit().await?;
                    Ok(())
                }
                Ok(Err(err)) => {
                    let _ = txn.rollback().await;
                    Err(err)
                }
                Err(panic) => {
                    let _ = txn.rollback().await;
                    std::panic::resume_unwind(panic);
                }
            }
        })
    }

    fn write_dyn_async<'a>(&'a self, op: &'a mut dyn WriteAsyncOp<'a>) -> BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            if self.0.read_only {
                return Err(Error::Invalid("sql storage is open read-only".into()));
            }
            let _write_guard = self.0.write_lock.lock().await;
            let pool = self.clone_write_pool()?;
            self.0.hub.record_request();

            let txn = AsyncMutex::new(SqlTx::begin_write(&pool).await?);
            let now = self.now_ms();
            let outcome = {
                let view = SqlTxView(&txn);
                let db_tx = DbTx::new(&txn, self.0.backend);
                std::panic::AssertUnwindSafe(op.call(&view, &view, Some(&db_tx), now)).catch_unwind().await
            };
            let txn = txn.into_inner();

            match outcome {
                Ok(Ok(write_outcome)) => {
                    if let Err(err) = txn.commit().await {
                        self.0.hub.record_failure();
                        return Err(Error::Commit(err.to_string()));
                    }
                    self.0.hub.record_commit_and_publish(write_outcome.events, write_outcome.tasks_changed);
                    Ok(())
                }
                Ok(Err(err)) => {
                    let _ = txn.rollback().await;
                    self.0.hub.record_failure();
                    Err(err)
                }
                Err(panic) => {
                    let _ = txn.rollback().await;
                    self.0.hub.record_failure();
                    std::panic::resume_unwind(panic);
                }
            }
        })
    }

    fn stats(&self) -> CommitStats {
        self.0.hub.stats()
    }

    fn subscribe_documents(&self) -> Result<mpsc::UnboundedReceiver<DocumentEvent>> {
        self.0.hub.subscribe_documents()
    }

    fn subscribe_tasks(&self) -> Result<mpsc::Receiver<()>> {
        self.0.hub.subscribe_tasks()
    }

    fn prune_expired_batch_async(&self, before_ms: i64, limit: u64) -> BoxFuture<'_, Result<PruneReport>> {
        Box::pin(async move {
            if self.0.read_only {
                return Err(Error::Invalid("durable store is read-only".into()));
            }
            let _write_guard = self.0.write_lock.lock().await;
            let pool = self.0.write_pool.lock().clone().ok_or(Error::Closed)?;
            let mut tx = SqlTx::begin_write(&pool).await?;
            let report = ops::prune_expired_batch(&mut tx, before_ms, limit).await?;
            tx.commit().await?;
            Ok(report)
        })
    }

    fn close(&self) -> BoxFuture<'_, Result<()>> {
        Box::pin(async move {
            if self.0.hub.is_closed() {
                return Ok(());
            }
            let _write_guard = self.0.write_lock.lock().await;
            if self.0.hub.is_closed() {
                return Ok(());
            }
            self.0.hub.mark_closed();
            let read_pool = self.0.read_pool.lock().take();
            let write_pool = self.0.write_pool.lock().take();
            if self.0.owns_pools {
                if let Some(pool) = read_pool {
                    pool.close().await;
                }
                if let Some(pool) = write_pool {
                    pool.close().await;
                }
            }
            Ok(())
        })
    }
}

struct SqlTxView<'a>(&'a AsyncMutex<SqlTx>);

impl SqlTxView<'_> {
    /// Wraps each write operation in a savepoint on PostgreSQL so a caught SQL
    /// constraint error (e.g. duplicate `create_conversation`) does not abort the outer tx (`25P02`).
    async fn write_op<T>(&self, f: impl AsyncFnOnce(&mut SqlTx) -> Result<T>) -> Result<T> {
        let mut guard = self.0.lock().await;
        guard.with_savepoint("durable_op", f).await
    }
}

impl StorageRead for SqlTxView<'_> {
    fn document_async<'a>(&'a self, scope: &'a str, id: &'a str, kind: &'a str) -> BoxFuture<'a, Result<Option<Document>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::document(&mut tx, scope, id, kind).await
        })
    }

    fn documents_by_kind_async<'a>(&'a self, scope: &'a str, kind: &'a str) -> BoxFuture<'a, Result<Vec<Document>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::documents_by_kind(&mut tx, scope, kind).await
        })
    }

    fn documents_by_scope<'a>(&'a self, scope: &'a str, id: &'a str) -> BoxFuture<'a, Result<Vec<Document>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::documents_by_scope(&mut tx, scope, id).await
        })
    }

    fn conversation_async<'a>(&'a self, id: &'a str) -> BoxFuture<'a, Result<Option<Conversation>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::conversation(&mut tx, id).await
        })
    }

    fn conversations(&self) -> BoxFuture<'_, Result<Vec<Conversation>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::conversations(&mut tx).await
        })
    }

    fn conversations_by_owner_task<'a>(&'a self, owner_task_id: &'a str) -> BoxFuture<'a, Result<Vec<Conversation>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::conversations_by_owner_task(&mut tx, owner_task_id).await
        })
    }

    fn entries_from_async<'a>(&'a self, conv: &'a str, from_seq: i64) -> BoxFuture<'a, Result<Vec<Entry>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::entries_from(&mut tx, conv, from_seq).await
        })
    }

    fn entries_within_async<'a>(&'a self, conv: &'a str, first_seq: i64, last_seq: i64) -> BoxFuture<'a, Result<Vec<Entry>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::entries_within(&mut tx, conv, first_seq, last_seq).await
        })
    }

    fn submission<'a>(&'a self, id: &'a str) -> BoxFuture<'a, Result<Option<Submission>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::submission(&mut tx, id).await
        })
    }

    fn submission_by_request_async<'a>(&'a self, conv: &'a str, request_id: &'a str) -> BoxFuture<'a, Result<Option<Submission>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::submission_by_request(&mut tx, conv, request_id).await
        })
    }

    fn submissions_async<'a>(&'a self, conv: &'a str) -> BoxFuture<'a, Result<Vec<Submission>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::submissions(&mut tx, conv).await
        })
    }

    fn task_async<'a>(&'a self, id: &'a str) -> BoxFuture<'a, Result<Option<Task>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::task(&mut tx, id).await
        })
    }

    fn task_by_dedup<'a>(&'a self, owner: &'a str, key: &'a str) -> BoxFuture<'a, Result<Option<Task>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::task_by_dedup(&mut tx, owner, key).await
        })
    }

    fn tasks_by_conversation_async<'a>(&'a self, conv: &'a str) -> BoxFuture<'a, Result<Vec<Task>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::tasks_by_conversation(&mut tx, conv).await
        })
    }

    fn children<'a>(&'a self, owner: &'a str) -> BoxFuture<'a, Result<Vec<Task>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::children(&mut tx, owner).await
        })
    }

    fn tasks_by_status(&self, status: TaskStatus) -> BoxFuture<'_, Result<Vec<Task>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::tasks_by_status(&mut tx, status).await
        })
    }

    fn active_tasks(&self) -> BoxFuture<'_, Result<Vec<Task>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::active_tasks(&mut tx).await
        })
    }

    fn signals<'a>(&'a self, task_id: &'a str, include_consumed: bool) -> BoxFuture<'a, Result<Vec<Signal>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::signals(&mut tx, task_id, include_consumed).await
        })
    }

    fn signal_by_key_async<'a>(&'a self, task_id: &'a str, name: &'a str, key: &'a str) -> BoxFuture<'a, Result<Option<Signal>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::signal_by_key(&mut tx, task_id, name, key).await
        })
    }

    fn query_documents<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Document>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::query_documents(&mut tx, spec).await
        })
    }

    fn query_conversations<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Conversation>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::query_conversations(&mut tx, spec).await
        })
    }

    fn query_entries<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Entry>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::query_entries(&mut tx, spec).await
        })
    }

    fn query_submissions<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Submission>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::query_submissions(&mut tx, spec).await
        })
    }

    fn query_tasks<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Task>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::query_tasks(&mut tx, spec).await
        })
    }

    fn query_signals<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Signal>>> {
        Box::pin(async move {
            let mut tx = self.0.lock().await;
            ops::query_signals(&mut tx, spec).await
        })
    }
}

impl StorageWrite for SqlTxView<'_> {
    fn put_document_async<'a>(&'a self, scope: &'a str, id: &'a str, kind: &'a str, state: &'a Value, now_ms: i64) -> BoxFuture<'a, Result<i64>> {
        Box::pin(self.write_op(async move |tx| ops::put_document(tx, scope, id, kind, state, now_ms).await))
    }

    fn delete_document<'a>(&'a self, scope: &'a str, id: &'a str, kind: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::delete_document(tx, scope, id, kind).await))
    }

    fn insert_conversation_async<'a>(&'a self, conv: &'a Conversation) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::insert_conversation(tx, conv).await))
    }

    fn advance_sequence_async<'a>(&'a self, conv: &'a str, now_ms: i64) -> BoxFuture<'a, Result<Option<i64>>> {
        Box::pin(self.write_op(async move |tx| ops::advance_sequence(tx, conv, now_ms).await))
    }

    fn insert_entry_async<'a>(&'a self, entry: &'a Entry) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::insert_entry(tx, entry).await))
    }

    fn set_head_async<'a>(&'a self, conv: &'a str, head_seq: i64) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::set_head(tx, conv, head_seq).await))
    }

    fn reset_head_async<'a>(&'a self, conv: &'a str) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::reset_head(tx, conv).await))
    }

    fn insert_submission_async<'a>(&'a self, sub: &'a Submission) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::insert_submission(tx, sub).await))
    }

    fn set_submission_status_async<'a>(&'a self, id: &'a str, status: SubmissionStatus, now_ms: i64) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::set_submission_status(tx, id, status, now_ms).await))
    }

    fn settle_submission_async<'a>(&'a self, id: &'a str, status: SubmissionStatus, result: &'a Value, now_ms: i64) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::settle_submission(tx, id, status, result, now_ms).await))
    }

    fn insert_task_async<'a>(&'a self, task: &'a Task) -> BoxFuture<'a, Result<()>> {
        Box::pin(self.write_op(async move |tx| ops::insert_task(tx, task).await))
    }

    fn update_task<'a>(&'a self, task: &'a Task, now_ms: i64) -> BoxFuture<'a, Result<bool>> {
        Box::pin(self.write_op(async move |tx| ops::update_task(tx, task, now_ms).await))
    }

    fn insert_signal_async<'a>(&'a self, signal: &'a Signal) -> BoxFuture<'a, Result<Signal>> {
        Box::pin(self.write_op(async move |tx| ops::insert_signal(tx, signal).await))
    }

    fn consume_first_signal_async<'a>(&'a self, task_id: &'a str, name: &'a str, now_ms: i64) -> BoxFuture<'a, Result<Option<Signal>>> {
        Box::pin(self.write_op(async move |tx| ops::consume_first_signal(tx, task_id, name, now_ms).await))
    }
}

#[cfg(test)]
mod tests {
    use vibevalley_kit::db::engine::{
        DEFAULT_POSTGRES_ACQUIRE_TIMEOUT, DEFAULT_POSTGRES_IDLE_TIMEOUT, DEFAULT_POSTGRES_MAX_CONNECTIONS, DEFAULT_POSTGRES_MAX_LIFETIME,
        DEFAULT_POSTGRES_MIN_CONNECTIONS,
    };

    use super::*;

    #[test]
    fn durable_postgres_connect_options_set_pool_limits_and_timeouts() {
        let cfg = durable_postgres_pool_config("postgres://postgres@127.0.0.1:5432/durable").unwrap();
        assert_eq!(cfg.max_connections, DEFAULT_POSTGRES_MAX_CONNECTIONS);
        assert_eq!(cfg.min_connections, DEFAULT_POSTGRES_MIN_CONNECTIONS);
        assert_eq!(cfg.acquire_timeout, DEFAULT_POSTGRES_ACQUIRE_TIMEOUT);
        assert_eq!(cfg.idle_timeout, DEFAULT_POSTGRES_IDLE_TIMEOUT);
        assert_eq!(cfg.max_lifetime, DEFAULT_POSTGRES_MAX_LIFETIME);
        assert_eq!(cfg.slow_query_threshold, None);
    }
}
