//! Backend-agnostic durable store facade (`Store`, `Read`, `Tx`).

use std::ops::Deref;
use std::path::Path;
use std::sync::Arc;

use vibevalley_kit::sync::RwLock;

use serde_json::{Value, json};
use tokio::sync::{MutexGuard, mpsc};
use vibevalley_kit::db::engine::SqlPool;
use vibevalley_kit::db::qb::SqlTx;

use super::storage::{
    BoxFuture, CursorPage, DbTx, JsonlOptions, JsonlStorage, MemoryStorage, PruneReport, QuerySpec, ReadAsyncOp, SqlStorage, StorageBackend, StorageRead,
    StorageWrite, WriteAsyncOp, WriteOutcome,
};
use super::telemetry::{NoopTelemetrySink, TelemetryEvent, TelemetrySink};
use super::{CommitStats, Conversation, Document, DocumentEvent, Entry, Error, Result, Signal, Submission, Task};

pub struct Read<'a> {
    pub(crate) ops: &'a dyn StorageRead,
}

pub struct Tx<'a> {
    pub(crate) read: Read<'a>,
    pub(crate) write: &'a dyn StorageWrite,
    pub(crate) db_tx: Option<&'a DbTx<'a>>,
    pub now_ms: i64,
    pub(crate) events: Vec<DocumentEvent>,
    pub(crate) tasks_changed: bool,
    pub(crate) telemetry_events: Vec<TelemetryEvent>,
}

impl<'a> Deref for Tx<'a> {
    type Target = Read<'a>;
    fn deref(&self) -> &Self::Target {
        &self.read
    }
}

#[derive(Clone)]
pub struct Store {
    backend: Arc<dyn StorageBackend>,
    telemetry: Arc<RwLock<Arc<dyn TelemetrySink>>>,
}

impl Store {
    pub fn from_backend(backend: Arc<dyn StorageBackend>) -> Self {
        Self {
            backend,
            telemetry: Arc::new(RwLock::new(Arc::new(NoopTelemetrySink))),
        }
    }

    pub async fn connect(url: &str) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(SqlStorage::connect(url).await?)))
    }

    pub async fn connect_with_clock(url: &str, clock: impl Fn() -> i64 + Send + Sync + 'static) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(SqlStorage::connect_with_clock(url, clock).await?)))
    }

    pub async fn from_sql_pools(
        write: SqlPool,
        read: Option<SqlPool>,
        clock: impl Fn() -> i64 + Send + Sync + 'static,
    ) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(SqlStorage::from_sql_pools(write, read, clock).await?)))
    }

    pub async fn open(path: &Path) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(SqlStorage::open_sqlite(path).await?)))
    }

    pub async fn open_read_only(path: &Path) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(SqlStorage::open_sqlite_read_only(path).await?)))
    }

    pub async fn open_any_read_only(path: &Path) -> Result<Self> {
        if path.is_dir() {
            Self::jsonl_read_only(path)
        } else {
            Self::open_read_only(path).await
        }
    }

    pub async fn open_with_clock(path: Option<&Path>, clock: impl Fn() -> i64 + Send + Sync + 'static) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(SqlStorage::open_sqlite_with_clock(path, clock).await?)))
    }

    pub fn memory() -> Self {
        Self::from_backend(Arc::new(MemoryStorage::new()))
    }

    pub fn memory_with_clock(clock: impl Fn() -> i64 + Send + Sync + 'static) -> Self {
        Self::from_backend(Arc::new(MemoryStorage::with_clock(clock)))
    }

    pub async fn sqlite_memory() -> Result<Self> {
        Ok(Self::from_backend(Arc::new(SqlStorage::sqlite_memory().await?)))
    }

    pub fn jsonl(dir: &Path) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(JsonlStorage::open(dir)?)))
    }

    pub fn jsonl_with_options(dir: &Path, opts: JsonlOptions) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(JsonlStorage::open_with_options(dir, opts)?)))
    }

    pub fn jsonl_read_only(dir: &Path) -> Result<Self> {
        Ok(Self::from_backend(Arc::new(JsonlStorage::open_read_only(dir)?)))
    }

    pub fn set_telemetry(&self, sink: Arc<dyn TelemetrySink>) {
        *self.telemetry.write() = sink;
    }

    pub(crate) fn emit_telemetry(&self, event: TelemetryEvent) {
        let sink = self.telemetry.read().clone();
        sink.record(&event);
    }

    pub fn backend_kind(&self) -> &'static str {
        self.backend.kind()
    }

    pub fn is_read_only(&self) -> bool {
        self.backend.is_read_only()
    }

    /// Prunes up to `limit` expired rows per durable table (`durable_task`, `durable_submission`,
    /// `durable_signal`, `durable_entry`, and unreferenced stale `durable_conversation`).
    pub async fn prune_expired_batch(&self, before_ms: i64, limit: u64) -> Result<PruneReport> {
        self.backend.prune_expired_batch_async(before_ms, limit).await
    }

    pub fn now_ms(&self) -> i64 {
        self.backend.now_ms()
    }

    pub async fn read<T, F>(&self, f: F) -> Result<T>
    where
        F: for<'call, 'tx> FnOnce(&'call Read<'tx>) -> BoxFuture<'call, Result<T>> + Send,
        T: Send,
    {
        struct Op<'env, F, T> {
            f: Option<F>,
            out: &'env mut Option<T>,
        }
        impl<'env, T, F> ReadAsyncOp<'env> for Op<'env, F, T>
        where
            F: for<'call, 'tx> FnOnce(&'call Read<'tx>) -> BoxFuture<'call, Result<T>> + Send,
            T: Send,
        {
            fn call<'tx>(&'tx mut self, ops: &'tx dyn StorageRead) -> BoxFuture<'tx, Result<()>>
            where
                'env: 'tx,
            {
                let fun = self.f.take().expect("read_dyn_async calls closure once");
                let out = &mut *self.out;
                Box::pin(async move {
                    let read = Read { ops };
                    let val = fun(&read).await?;
                    *out = Some(val);
                    Ok(())
                })
            }
        }
        let mut out = None;
        let mut op = Op { f: Some(f), out: &mut out };
        self.backend.read_dyn_async(&mut op).await?;
        Ok(out.expect("read_dyn_async completed without value"))
    }

    pub async fn read_with<C, T, F>(&self, ctx: C, f: F) -> Result<T>
    where
        C: Send + Sync,
        F: for<'call, 'tx> FnOnce(&'call Read<'tx>, &'call C) -> BoxFuture<'call, Result<T>> + Send,
        T: Send,
    {
        struct Op<'env, C, F, T> {
            ctx: C,
            f: Option<F>,
            out: &'env mut Option<T>,
        }
        impl<'env, C, T, F> ReadAsyncOp<'env> for Op<'env, C, F, T>
        where
            C: Send + Sync,
            F: for<'call, 'tx> FnOnce(&'call Read<'tx>, &'call C) -> BoxFuture<'call, Result<T>> + Send,
            T: Send,
        {
            fn call<'tx>(&'tx mut self, ops: &'tx dyn StorageRead) -> BoxFuture<'tx, Result<()>>
            where
                'env: 'tx,
            {
                let fun = self.f.take().expect("read_dyn_async calls closure once");
                let ctx = &self.ctx;
                let out = &mut *self.out;
                Box::pin(async move {
                    let read = Read { ops };
                    let val = fun(&read, ctx).await?;
                    *out = Some(val);
                    Ok(())
                })
            }
        }
        let mut out = None;
        let mut op = Op {
            ctx,
            f: Some(f),
            out: &mut out,
        };
        self.backend.read_dyn_async(&mut op).await?;
        Ok(out.expect("read_dyn_async completed without value"))
    }

    pub async fn write<T, F>(&self, f: F) -> Result<T>
    where
        F: for<'call, 'tx> FnOnce(&'call mut Tx<'tx>) -> BoxFuture<'call, Result<T>> + Send,
        T: Send,
    {
        struct Op<'env, F, T> {
            f: Option<F>,
            out: &'env mut Option<T>,
            telemetry: &'env mut Vec<TelemetryEvent>,
        }
        impl<'env, T, F> WriteAsyncOp<'env> for Op<'env, F, T>
        where
            F: for<'call, 'tx> FnOnce(&'call mut Tx<'tx>) -> BoxFuture<'call, Result<T>> + Send,
            T: Send,
        {
            fn call<'tx>(
                &'tx mut self,
                ops: &'tx dyn StorageRead,
                write: &'tx dyn StorageWrite,
                db_tx: Option<&'tx DbTx<'tx>>,
                now_ms: i64,
            ) -> BoxFuture<'tx, Result<WriteOutcome>>
            where
                'env: 'tx,
            {
                let fun = self.f.take().expect("write_dyn_async calls closure once");
                self.telemetry.clear();
                let out = &mut *self.out;
                let telemetry = &mut *self.telemetry;
                Box::pin(async move {
                    let mut tx = Tx {
                        read: Read { ops },
                        write,
                        db_tx,
                        now_ms,
                        events: Vec::new(),
                        tasks_changed: false,
                        telemetry_events: Vec::new(),
                    };
                    let val = fun(&mut tx).await?;
                    *out = Some(val);
                    *telemetry = tx.telemetry_events;
                    Ok(WriteOutcome {
                        events: tx.events,
                        tasks_changed: tx.tasks_changed,
                    })
                })
            }
        }
        let mut out = None;
        let mut staged_telemetry = Vec::new();
        let mut op = Op {
            f: Some(f),
            out: &mut out,
            telemetry: &mut staged_telemetry,
        };
        self.backend.write_dyn_async(&mut op).await?;
        for event in staged_telemetry {
            self.emit_telemetry(event);
        }
        Ok(out.expect("write_dyn_async completed without value"))
    }

    pub async fn write_with<C, T, F>(&self, ctx: C, f: F) -> Result<T>
    where
        C: Send + Sync,
        F: for<'call, 'tx> FnOnce(&'call mut Tx<'tx>, &'call C) -> BoxFuture<'call, Result<T>> + Send,
        T: Send,
    {
        struct Op<'env, C, F, T> {
            ctx: C,
            f: Option<F>,
            out: &'env mut Option<T>,
            telemetry: &'env mut Vec<TelemetryEvent>,
        }
        impl<'env, C, T, F> WriteAsyncOp<'env> for Op<'env, C, F, T>
        where
            C: Send + Sync,
            F: for<'call, 'tx> FnOnce(&'call mut Tx<'tx>, &'call C) -> BoxFuture<'call, Result<T>> + Send,
            T: Send,
        {
            fn call<'tx>(
                &'tx mut self,
                ops: &'tx dyn StorageRead,
                write: &'tx dyn StorageWrite,
                db_tx: Option<&'tx DbTx<'tx>>,
                now_ms: i64,
            ) -> BoxFuture<'tx, Result<WriteOutcome>>
            where
                'env: 'tx,
            {
                let fun = self.f.take().expect("write_dyn_async calls closure once");
                self.telemetry.clear();
                let ctx = &self.ctx;
                let out = &mut *self.out;
                let telemetry = &mut *self.telemetry;
                Box::pin(async move {
                    let mut tx = Tx {
                        read: Read { ops },
                        write,
                        db_tx,
                        now_ms,
                        events: Vec::new(),
                        tasks_changed: false,
                        telemetry_events: Vec::new(),
                    };
                    let val = fun(&mut tx, ctx).await?;
                    *out = Some(val);
                    *telemetry = tx.telemetry_events;
                    Ok(WriteOutcome {
                        events: tx.events,
                        tasks_changed: tx.tasks_changed,
                    })
                })
            }
        }
        let mut out = None;
        let mut staged_telemetry = Vec::new();
        let mut op = Op {
            ctx,
            f: Some(f),
            out: &mut out,
            telemetry: &mut staged_telemetry,
        };
        self.backend.write_dyn_async(&mut op).await?;
        for event in staged_telemetry {
            self.emit_telemetry(event);
        }
        Ok(out.expect("write_dyn_async completed without value"))
    }

    pub fn stats(&self) -> CommitStats {
        self.backend.stats()
    }

    pub fn subscribe_documents(&self) -> Result<mpsc::UnboundedReceiver<DocumentEvent>> {
        self.backend.subscribe_documents()
    }

    /// A coalesced hint after committed task or signal writes; subscribe before reading state.
    pub fn subscribe_tasks(&self) -> Result<mpsc::Receiver<()>> {
        self.backend.subscribe_tasks()
    }

    pub async fn close(&self) -> Result<()> {
        self.backend.close().await
    }
}

impl Read<'_> {
    pub async fn document(&self, scope: &str, id: &str, kind: &str) -> Result<Option<Document>> {
        self.ops.document_async(scope, id, kind).await
    }

    pub async fn documents_by_kind(&self, scope: &str, kind: &str) -> Result<Vec<Document>> {
        self.ops.documents_by_kind_async(scope, kind).await
    }

    pub async fn documents_by_scope(&self, scope: &str, id: &str) -> Result<Vec<Document>> {
        self.ops.documents_by_scope(scope, id).await
    }

    pub async fn query_documents(&self, spec: &QuerySpec) -> Result<CursorPage<Document>> {
        self.ops.query_documents(spec).await
    }

    pub async fn query_conversations(&self, spec: &QuerySpec) -> Result<CursorPage<Conversation>> {
        self.ops.query_conversations(spec).await
    }

    pub async fn query_entries(&self, spec: &QuerySpec) -> Result<CursorPage<Entry>> {
        self.ops.query_entries(spec).await
    }

    pub async fn query_submissions(&self, spec: &QuerySpec) -> Result<CursorPage<Submission>> {
        self.ops.query_submissions(spec).await
    }

    pub async fn query_tasks(&self, spec: &QuerySpec) -> Result<CursorPage<Task>> {
        self.ops.query_tasks(spec).await
    }

    pub async fn query_signals(&self, spec: &QuerySpec) -> Result<CursorPage<Signal>> {
        self.ops.query_signals(spec).await
    }
}

impl<'a> Tx<'a> {
    pub(crate) fn record_telemetry(&mut self, event: TelemetryEvent) {
        self.telemetry_events.push(event);
    }

    /// Returns the active SQL transaction handle when running on `SqlStorage`.
    pub fn db_tx(&self) -> Option<&DbTx<'a>> {
        self.db_tx
    }

    /// Acquires mutable access to the active [`SqlTx`] for same-transaction domain writes.
    ///
    /// Drop the returned guard before calling durable `Tx` methods (such as `put_document` or `settle`)
    /// to avoid re-locking the same transaction.
    ///
    /// Panics if the `Store` is not backed by `SqlStorage`.
    pub async fn sql_tx(&self) -> MutexGuard<'a, SqlTx> {
        self.db_tx.expect("Tx::sql_tx() requires a SqlStorage-backed Store").lock().await
    }

    pub async fn put_document(&mut self, scope: &str, id: &str, kind: &str, state: &Value) -> Result<Document> {
        if [scope, id, kind].contains(&"") {
            return Err(Error::Invalid("document key is empty".into()));
        }
        let rev = self.write.put_document_async(scope, id, kind, state, self.now_ms).await?;
        Ok(self.record_put_document(scope, id, kind, state, rev))
    }

    fn record_put_document(&mut self, scope: &str, id: &str, kind: &str, state: &Value, rev: i64) -> Document {
        let document = Document {
            scope_kind: scope.into(),
            scope_id: id.into(),
            doc_kind: kind.into(),
            rev,
            state: state.clone(),
            updated_at_ms: self.now_ms,
        };
        self.events.push(DocumentEvent {
            document: document.clone(),
            retired: false,
            durable: true,
        });
        document
    }

    pub async fn delete_document(&mut self, scope: &str, id: &str, kind: &str) -> Result<()> {
        if let Some(doc) = self.document(scope, id, kind).await? {
            self.write.delete_document(scope, id, kind).await?;
            self.record_delete_document(doc);
        }
        Ok(())
    }

    fn record_delete_document(&mut self, mut doc: Document) {
        doc.updated_at_ms = self.now_ms;
        self.events.push(DocumentEvent {
            document: doc,
            retired: true,
            durable: true,
        });
    }

    pub async fn alert(&mut self, conversation: Option<&str>, value: &Value) -> Result<Document> {
        let (scope, id) = conversation.filter(|s| !s.is_empty()).map_or(("global", "inbox"), |c| ("conversation", c));
        let mut data = self.document(scope, id, "pi.inbox").await?.map_or(json!({"items":[]}), |d| d.state);
        data["items"]
            .as_array_mut()
            .ok_or_else(|| Error::Invalid("inbox items must be an array".into()))?
            .push(value.clone());
        self.put_document(scope, id, "pi.inbox", &data).await
    }
}
