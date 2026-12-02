//! Pluggable storage backend contract (`StorageBackend`) for durable state.

pub mod jsonl;
pub mod live;
mod memory;
mod ops;
mod query;
pub mod sea_orm;

pub use jsonl::{JsonlOptions, JsonlStorage};
pub use memory::MemoryStorage;
pub use sea_orm::{DbTx, SeaOrmStorage};
pub use vibevalley_kit::db::query::QueryValue as FilterValue;
pub use vibevalley_kit::db::query::{Col, CursorPage, FilterExpr, FilterOp, OrderSpec, Predicate, QuerySpec, QueryValue, SortDir};

use serde_json::Value;
use tokio::sync::mpsc;

use super::{CommitStats, Conversation, Document, DocumentEvent, Entry, Result, Signal, Submission, SubmissionStatus, Task, TaskStatus};
pub use vibevalley_oar::BoxFuture;

#[derive(Debug, Default, Clone)]
pub struct WriteOutcome {
    pub events: Vec<DocumentEvent>,
    pub tasks_changed: bool,
}

/// Counts of expired rows removed by a single durable retention batch.
#[derive(Debug, Default, Clone, Copy, PartialEq, Eq)]
pub struct PruneReport {
    pub tasks: u64,
    pub submissions: u64,
    pub signals: u64,
    pub entries: u64,
    pub conversations: u64,
}

impl PruneReport {
    pub fn total(&self) -> u64 {
        self.tasks + self.submissions + self.signals + self.entries + self.conversations
    }

    pub fn add_assign(&mut self, other: Self) {
        self.tasks = self.tasks.saturating_add(other.tasks);
        self.submissions = self.submissions.saturating_add(other.submissions);
        self.signals = self.signals.saturating_add(other.signals);
        self.entries = self.entries.saturating_add(other.entries);
        self.conversations = self.conversations.saturating_add(other.conversations);
    }
}

/// Read-only storage operations executed inside an async read or write transaction.
pub trait StorageRead: Sync {
    fn document_async<'a>(&'a self, scope: &'a str, id: &'a str, kind: &'a str) -> BoxFuture<'a, Result<Option<Document>>>;
    fn documents_by_kind_async<'a>(&'a self, scope: &'a str, kind: &'a str) -> BoxFuture<'a, Result<Vec<Document>>>;
    fn documents_by_scope_async<'a>(&'a self, scope: &'a str, id: &'a str) -> BoxFuture<'a, Result<Vec<Document>>>;

    fn conversation_async<'a>(&'a self, id: &'a str) -> BoxFuture<'a, Result<Option<Conversation>>>;
    fn conversations_async(&self) -> BoxFuture<'_, Result<Vec<Conversation>>>;
    fn conversations_by_owner_task_async<'a>(&'a self, owner_task_id: &'a str) -> BoxFuture<'a, Result<Vec<Conversation>>>;
    fn entries_from_async<'a>(&'a self, conv: &'a str, from_seq: i64) -> BoxFuture<'a, Result<Vec<Entry>>>;
    fn entries_within_async<'a>(&'a self, conv: &'a str, first_seq: i64, last_seq: i64) -> BoxFuture<'a, Result<Vec<Entry>>>;

    fn submission_async<'a>(&'a self, id: &'a str) -> BoxFuture<'a, Result<Option<Submission>>>;
    fn submission_by_request_async<'a>(&'a self, conv: &'a str, request_id: &'a str) -> BoxFuture<'a, Result<Option<Submission>>>;
    fn submissions_async<'a>(&'a self, conv: &'a str) -> BoxFuture<'a, Result<Vec<Submission>>>;

    fn task_async<'a>(&'a self, id: &'a str) -> BoxFuture<'a, Result<Option<Task>>>;
    fn task_by_dedup_async<'a>(&'a self, owner: &'a str, key: &'a str) -> BoxFuture<'a, Result<Option<Task>>>;
    fn tasks_by_conversation_async<'a>(&'a self, conv: &'a str) -> BoxFuture<'a, Result<Vec<Task>>>;
    fn children_async<'a>(&'a self, owner: &'a str) -> BoxFuture<'a, Result<Vec<Task>>>;
    fn tasks_by_status_async(&self, status: TaskStatus) -> BoxFuture<'_, Result<Vec<Task>>>;
    fn active_tasks_async(&self) -> BoxFuture<'_, Result<Vec<Task>>>;

    fn signals_async<'a>(&'a self, task_id: &'a str, include_consumed: bool) -> BoxFuture<'a, Result<Vec<Signal>>>;
    fn signal_by_key_async<'a>(&'a self, task_id: &'a str, name: &'a str, key: &'a str) -> BoxFuture<'a, Result<Option<Signal>>>;

    fn query_documents<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Document>>>;
    fn query_conversations<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Conversation>>>;
    fn query_entries<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Entry>>>;
    fn query_submissions<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Submission>>>;
    fn query_tasks<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Task>>>;
    fn query_signals<'a>(&'a self, spec: &'a QuerySpec) -> BoxFuture<'a, Result<CursorPage<Signal>>>;
}

/// Write operations executed atomically inside an async durable transaction.
pub trait StorageWrite: StorageRead + Sync {
    fn put_document_async<'a>(&'a self, scope: &'a str, id: &'a str, kind: &'a str, state: &'a Value, now_ms: i64) -> BoxFuture<'a, Result<i64>>;
    fn delete_document_async<'a>(&'a self, scope: &'a str, id: &'a str, kind: &'a str) -> BoxFuture<'a, Result<()>>;

    fn insert_conversation_async<'a>(&'a self, conv: &'a Conversation) -> BoxFuture<'a, Result<()>>;
    fn advance_sequence_async<'a>(&'a self, conv: &'a str, now_ms: i64) -> BoxFuture<'a, Result<Option<i64>>>;
    fn insert_entry_async<'a>(&'a self, entry: &'a Entry) -> BoxFuture<'a, Result<()>>;
    fn set_head_async<'a>(&'a self, conv: &'a str, head_seq: i64) -> BoxFuture<'a, Result<()>>;
    fn reset_head_async<'a>(&'a self, conv: &'a str) -> BoxFuture<'a, Result<()>>;

    fn insert_submission_async<'a>(&'a self, sub: &'a Submission) -> BoxFuture<'a, Result<()>>;
    fn set_submission_status_async<'a>(&'a self, id: &'a str, status: SubmissionStatus, now_ms: i64) -> BoxFuture<'a, Result<()>>;
    fn settle_submission_async<'a>(&'a self, id: &'a str, status: SubmissionStatus, result: &'a Value, now_ms: i64) -> BoxFuture<'a, Result<()>>;

    fn insert_task_async<'a>(&'a self, task: &'a Task) -> BoxFuture<'a, Result<()>>;
    fn update_task_async<'a>(&'a self, task: &'a Task, now_ms: i64) -> BoxFuture<'a, Result<bool>>;

    fn insert_signal_async<'a>(&'a self, signal: &'a Signal) -> BoxFuture<'a, Result<Signal>>;
    fn consume_first_signal_async<'a>(&'a self, task_id: &'a str, name: &'a str, now_ms: i64) -> BoxFuture<'a, Result<Option<Signal>>>;
}

pub trait ReadAsyncOp<'env>: Send {
    fn call<'tx>(&'tx mut self, ops: &'tx dyn StorageRead) -> BoxFuture<'tx, Result<()>>
    where
        'env: 'tx;
}

pub trait WriteAsyncOp<'env>: Send {
    fn call<'tx>(
        &'tx mut self,
        ops: &'tx dyn StorageRead,
        write: &'tx dyn StorageWrite,
        db_tx: Option<&'tx DbTx<'tx>>,
        now_ms: i64,
    ) -> BoxFuture<'tx, Result<WriteOutcome>>
    where
        'env: 'tx;
}

/// Pluggable backend implementing async ACID transactions and pub/sub hints.
pub trait StorageBackend: Send + Sync {
    fn kind(&self) -> &'static str;
    fn is_read_only(&self) -> bool {
        false
    }
    fn now_ms(&self) -> i64;
    fn read_dyn_async<'a>(&'a self, op: &'a mut dyn ReadAsyncOp<'a>) -> BoxFuture<'a, Result<()>>;
    fn write_dyn_async<'a>(&'a self, op: &'a mut dyn WriteAsyncOp<'a>) -> BoxFuture<'a, Result<()>>;
    fn stats(&self) -> CommitStats;
    fn subscribe_documents(&self) -> Result<mpsc::UnboundedReceiver<DocumentEvent>>;
    fn subscribe_tasks(&self) -> Result<mpsc::Receiver<()>>;
    fn prune_expired_batch_async(&self, _before_ms: i64, _limit: u64) -> BoxFuture<'_, Result<PruneReport>> {
        Box::pin(async { Ok(PruneReport::default()) })
    }
    fn close(&self) -> BoxFuture<'_, Result<()>>;
}
