//! Top-level business-perspective data service layer (`Service`).

use std::path::Path;
use std::sync::Arc;

use crate::db::DbBackend;
pub use crate::db::entity::SchemaTable;
pub use crate::db::error::internal_db;
use crate::db::{BoxFuture, Database, commit_tx, rollback_tx};
pub use crate::db::{DatabaseConfig, DbError, DbResult, EventTxBuilder, PostCommitHooks, Tx, TxBuilder, TxContext};
#[cfg(any(test, feature = "fake"))]
use vibevalley_core::SliceMask;

pub mod channel;
pub mod connector;
pub mod cron;
pub mod issue;
pub mod link;
pub mod memory;
pub mod note;
pub mod outbox;
#[cfg(test)]
mod query_perf_tests;
pub mod remote;
pub mod session;
mod sql;
pub mod storage;

pub use channel::ChannelService;
pub use connector::ConnectorService;
pub use cron::CronService;
pub use issue::IssueService;
pub use link::EntityLinkService;
pub use memory::MemoryService;
pub use note::NoteService;
pub use outbox::OutboxService;
pub use remote::RemoteService;
pub use session::SessionService;
use sql::{
    DEFAULT_CAS_ATTEMPTS, MAX_SQL_BIND_PARAMS, batch_chunk_rows, delegate_async_port, delete_by_id, delete_by_ids_chunked, delete_by_parent_and_ids_chunked,
    escape_like, exec_cas_update, fts5_trigram_phrase, prune_by_cutoff_batch, prune_excess_per_parent_batch, query_chunked, query_chunked_with,
    update_col_by_id, with_write_tx,
};
pub use storage::StorageService;

/// Unified entry point for all server data services across SQLite and PostgreSQL.
#[derive(Clone)]
pub struct Service {
    database: Arc<Database>,
    pub outbox: OutboxService,
    pub storage: StorageService,
    pub channel: ChannelService,
    pub connector: ConnectorService,
    pub note: NoteService,
    pub session: SessionService,
    pub issue: IssueService,
    pub link: EntityLinkService,
    pub memory: MemoryService,
    pub cron: CronService,
    pub remote: RemoteService,
}

macro_rules! impl_domain_service_di {
    ($(($field:ident, $ty:ty)),* $(,)?) => {
        $(
            impl AsRef<$ty> for Service {
                fn as_ref(&self) -> &$ty { &self.$field }
            }
            impl From<&Service> for $ty {
                fn from(service: &Service) -> Self { service.$field.clone() }
            }
            impl From<&Arc<Service>> for $ty {
                fn from(service: &Arc<Service>) -> Self { service.$field.clone() }
            }
        )*
    };
}

impl_domain_service_di!(
    (outbox, OutboxService),
    (storage, StorageService),
    (channel, ChannelService),
    (connector, ConnectorService),
    (note, NoteService),
    (session, SessionService),
    (issue, IssueService),
    (link, EntityLinkService),
    (memory, MemoryService),
    (cron, CronService),
    (remote, RemoteService),
);

impl Service {
    fn new(database: Arc<Database>) -> Arc<Self> {
        Arc::new(Self {
            outbox: OutboxService::new(database.clone()),
            storage: StorageService::new(database.clone()),
            channel: ChannelService::new(database.clone()),
            connector: ConnectorService::new(database.clone()),
            note: NoteService::new(database.clone()),
            session: SessionService::new(database.clone()),
            issue: IssueService::new(database.clone()),
            link: EntityLinkService::new(database.clone()),
            memory: MemoryService::new(database.clone()),
            cron: CronService::new(database.clone()),
            remote: RemoteService::new(database.clone()),
            database,
        })
    }

    pub async fn open(home: &Path) -> DbResult<Arc<Self>> {
        Ok(Self::new(Database::open(home).await?))
    }

    pub async fn open_url(url: &str) -> DbResult<Arc<Self>> {
        Ok(Self::new(Database::open_url(url).await?))
    }

    pub async fn open_config(config: &DatabaseConfig) -> DbResult<Arc<Self>> {
        Ok(Self::new(Database::open_config(config).await?))
    }

    pub async fn close(&self) {
        self.database.close().await;
    }

    pub fn backend(&self) -> DbBackend {
        self.database.backend()
    }

    pub fn is_postgres(&self) -> bool {
        self.database.is_postgres()
    }

    pub fn path(&self) -> Option<&Path> {
        self.database.path()
    }

    #[cfg(test)]
    pub fn database(&self) -> &Arc<Database> {
        &self.database
    }

    pub fn query_metrics(&self) -> &Arc<crate::db::QueryMetrics> {
        self.database.query_metrics()
    }

    pub async fn durable(&self) -> vibevalley_agent::durable::Result<vibevalley_agent::durable::Store> {
        self.database.durable().await
    }

    pub async fn next_seq(&self, name: &str, at_least: i64) -> DbResult<i64> {
        self.database.next_seq(name, at_least).await
    }

    pub async fn begin_tx(&self) -> DbResult<Tx> {
        self.database.begin_tx().await
    }

    pub async fn commit_tx(&self, tx: Tx) -> DbResult<()> {
        commit_tx(tx).await
    }

    pub async fn rollback_tx(&self, tx: Tx) -> DbResult<()> {
        rollback_tx(tx).await
    }

    pub async fn transaction<T, E: From<DbError>>(&self, f: impl for<'a> FnOnce(&'a Tx) -> BoxFuture<'a, Result<T, E>> + Send) -> Result<T, E> {
        self.database.transaction(f).await
    }

    #[cfg(any(test, feature = "fake"))]
    pub async fn write_dirty<T, E: From<DbError>>(
        &self,
        f: impl for<'a> FnOnce(&'a Tx) -> BoxFuture<'a, Result<(T, SliceMask), E>> + Send,
    ) -> Result<(T, SliceMask), E> {
        self.database.write_dirty(f).await
    }

    pub fn tx(&self) -> TxBuilder<'_, Self> {
        vibevalley_kit::db::tx(self)
    }

    pub fn tx_with_events<Ev: Send + 'static>(&self) -> EventTxBuilder<'_, Self, Ev> {
        vibevalley_kit::db::tx(self).with_events::<Ev>()
    }
}

#[cfg(test)]
mod batch_tests {
    use super::connector::ConnectorInboundRow;
    use super::memory::NewMemory;
    use super::*;
    use vibevalley_protocol::{ActorKind, ConnectorID, EntityKind, EntityRef, Issue, MemoryKind, NoteLinkRef, RelationKind, SessionEvent};

    fn make_event(seq: i64, run: Option<&str>, text: &str) -> SessionEvent {
        let mut ev = SessionEvent::new(
            seq,
            1,
            1_000 + seq,
            vibevalley_protocol::SessionEventKind::AssistantMessage { text: text.to_owned() },
        );
        ev.run = run.map(str::to_owned);
        ev
    }

    async fn assert_large_batch_writes(svc: &Service) {
        // 1. session.upsert_events_batch: >500 events across multiple sessions + duplicate `(session_id, seq)`
        //    updates verifying `COALESCE(excluded.run_id, existing.run_id)` and latest payload semantics.
        let mut s1_events: Vec<SessionEvent> = (0..350).map(|seq| make_event(seq, Some("run-1"), &format!("s1-initial-{seq}"))).collect();
        // Duplicate seq 42 in the same batch with run=None: must keep run="run-1" and update payload.
        s1_events.push(make_event(42, None, "s1-updated-in-batch-42"));
        let s2_events: Vec<SessionEvent> = (0..260).map(|seq| make_event(seq, Some("run-2"), &format!("s2-event-{seq}"))).collect();
        let s3_events: Vec<SessionEvent> = (0..40).map(|seq| make_event(seq, Some("run-3"), &format!("s3-event-{seq}"))).collect();

        svc.session
            .upsert_events_batch(&[
                ("sess-1".to_owned(), s1_events),
                ("sess-2".to_owned(), s2_events),
                ("sess-3".to_owned(), s3_events),
            ])
            .await
            .unwrap();

        // Cross-batch update on seq 42 with run=None must still preserve existing run="run-1".
        svc.session
            .upsert_events_batch(&[("sess-1".to_owned(), vec![make_event(42, None, "s1-updated-again-42")])])
            .await
            .unwrap();

        assert_eq!(svc.session.max_event_seq("sess-1").await.unwrap(), 349);
        assert_eq!(svc.session.max_event_seq("sess-2").await.unwrap(), 259);
        assert_eq!(svc.session.max_event_seq("sess-3").await.unwrap(), 39);

        let s1_loaded = svc.session.list_events_after("sess-1", "run-1", -1, 500).await.unwrap();
        assert_eq!(s1_loaded.len(), 350);
        assert_eq!(s1_loaded[42].text(), "s1-updated-again-42");
        assert_eq!(s1_loaded[42].run, None); // payload has None, while DB run_id column stayed "run-1" so run filter matched it!

        let s2_loaded = svc.session.list_events_after("sess-2", "run-2", -1, 500).await.unwrap();
        assert_eq!(s2_loaded.len(), 260);
        assert_eq!(s2_loaded[259].text(), "s2-event-259");

        // 2. issue.put_batch: >70 issues crossing multiple 24-row chunks + duplicate ID in same batch + subsequent update.
        let mut issues: Vec<Issue> = (1..=75).map(|n| Issue::new(format!("iss-{n}"), n, format!("Issue #{n}"), 10_000 + n)).collect();
        issues.push(Issue::new("iss-10".to_owned(), 10, "Issue #10 revised".to_owned(), 10_010));
        svc.issue.put_batch(&issues).await.unwrap();

        let loaded_issues = svc.issue.all().await.unwrap();
        assert_eq!(loaded_issues.len(), 75);
        assert_eq!(loaded_issues[9].title, "Issue #10 revised");

        // Update existing issues in a second batch across chunk boundaries.
        let updated: Vec<Issue> = (1..=30)
            .map(|n| Issue::new(format!("iss-{n}"), n, format!("Issue #{n} v2"), 10_000 + n))
            .collect();
        svc.issue.put_batch(&updated).await.unwrap();
        assert_eq!(svc.issue.get("iss-1").await.unwrap().unwrap().title, "Issue #1 v2");
        assert_eq!(svc.issue.get("iss-30").await.unwrap().unwrap().title, "Issue #30 v2");

        // 3. memory.rewrite_agent_notes: 140 notes crossing multiple 60-row chunks.
        let notes: Vec<NewMemory> = (0..140)
            .map(|i| NewMemory {
                id: format!("mem-{i}"),
                agent: "agent-a".to_owned(),
                kind: MemoryKind::Note,
                scope: "global".to_owned(),
                title: Some(format!("Title {i}")),
                body: format!("Body {i}"),
                repo: None,
                session: None,
                author: ActorKind::Agent,
                importance: 1,
                created_at: 20_000 + i,
            })
            .collect();
        assert_eq!(svc.memory.rewrite_agent_notes("agent-a", &notes).await.unwrap(), 140);
        assert_eq!(svc.memory.list("agent-a").await.unwrap().len(), 140);

        // 4. connector.accept (230 inbound messages with duplicates) & add_outgoing (250 pieces in order).
        svc.connector.connect(ConnectorID::Feishu, "{}", "u1", None, 30_000, "retired").await.unwrap();
        let mut inbound: Vec<ConnectorInboundRow> = (0..230)
            .map(|i| ConnectorInboundRow {
                id: format!("ext-{i}"),
                from: "u1".to_owned(),
                text: format!("msg-{i}"),
                reply: String::new(),
                quoted: String::new(),
            })
            .collect();
        inbound.push(inbound[0].clone()); // duplicate ext_id ignored by ON CONFLICT DO NOTHING
        assert!(svc.connector.accept(ConnectorID::Feishu, &inbound, "cur-230", 30_001).await.unwrap());
        let pending_in = svc.connector.pending_inbound(ConnectorID::Feishu).await.unwrap();
        assert_eq!(pending_in.len(), 230);
        assert_eq!(pending_in[0].id, "ext-0");
        assert_eq!(pending_in[229].id, "ext-229");

        let pieces: Vec<String> = (0..250).map(|i| format!("piece-{i}")).collect();
        assert!(svc.connector.add_outgoing_once(ConnectorID::Feishu, "m-1", &pieces, 30_002).await.unwrap());
        assert!(!svc.connector.add_outgoing_once(ConnectorID::Feishu, "m-1", &pieces, 30_003).await.unwrap());
        let pending_out = svc.connector.pending_outgoing(ConnectorID::Feishu).await.unwrap();
        assert_eq!(pending_out.len(), 250);
        assert_eq!(pending_out[0].body, "piece-0");
        assert_eq!(pending_out[249].body, "piece-249");

        // 5. link.replace_parsed_links: 240 links + 1 self-link filtered out across chunks.
        let mut links: Vec<NoteLinkRef> = (0..240)
            .map(|i| NoteLinkRef {
                kind: EntityKind::Note,
                id: format!("note-target-{i}"),
                relation: RelationKind::Link,
                title: Some(format!("Target {i}")),
            })
            .collect();
        links.push(NoteLinkRef {
            kind: EntityKind::Note,
            id: "note-src".to_owned(),
            relation: RelationKind::Link,
            title: Some("Self".to_owned()),
        });
        let src = EntityRef::Note { id: "note-src".to_owned() };
        svc.link.replace_parsed_links(&src, &links, "user:self", 40_000).await.unwrap();
        let link_list = svc
            .link
            .list_for_entity(&vibevalley_protocol::EntityLinkListRequest {
                entity_kind: EntityKind::Note,
                entity_id: "note-src".to_owned(),
                kind: None,
                origin: None,
            })
            .await
            .unwrap();
        assert_eq!(link_list.outgoing.len(), 240);
    }

    #[tokio::test]
    async fn sqlite_large_batch_writes_succeed_across_chunk_boundaries() {
        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();
        assert_large_batch_writes(&svc).await;
        svc.close().await;
    }

    #[tokio::test]
    async fn domain_scoped_di_handles_share_underlying_persistence() {
        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();

        let issues_from_arc = IssueService::from(&svc);
        let issues_from_ref = IssueService::from(svc.as_ref());
        let sessions_ref: &SessionService = svc.as_ref().as_ref();
        let _outbox = OutboxService::from(&svc);
        let _storage = StorageService::from(&svc);
        let _channel = ChannelService::from(&svc);
        let _connector = ConnectorService::from(&svc);
        let _note = NoteService::from(&svc);
        let _memory = MemoryService::from(&svc);
        let _cron = CronService::from(&svc);
        let _remote = RemoteService::from(&svc);

        let issue = Issue::new("di-1", 1, "Domain DI Issue", 100);
        svc.seed_for_test(std::slice::from_ref(&issue), &[]).await.unwrap();
        assert_eq!(
            issues_from_arc.get("di-1").await.unwrap().as_ref().map(|i| i.title.as_str()),
            Some("Domain DI Issue")
        );
        assert_eq!(issues_from_ref.all().await.unwrap().len(), 1);
        assert!(sessions_ref.all().await.unwrap().is_empty());

        svc.close().await;
    }

    #[tokio::test]
    async fn corrupt_enum_and_json_rows_return_error_not_default() {
        use sea_orm::{ConnectionTrait, Statement};

        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();
        let conn = svc.database.write_conn();
        let backend = conn.get_database_backend();

        // 1. Corrupt enum column on remote_device (`platform`).
        conn.execute_raw(Statement::from_string(
            backend,
            "INSERT INTO remote_device (id, name, platform, token_hash, scope, created_at) VALUES ('rd-bad', 'Bad', 'bogus_platform', 'hash-bad', 'all', 1)",
        ))
        .await
        .unwrap();
        assert!(svc.remote.list_devices().await.is_err(), "corrupt remote_device.platform must fail loudly");

        // 2. Corrupt enum column on memory (`kind`).
        conn.execute_raw(Statement::from_string(
            backend,
            "INSERT INTO memory (id, agent, kind, scope, body, author, importance, created_at, updated_at, recalled) VALUES ('mem-bad', 'a1', 'bogus_kind', 'agent', 'hi', 'user', 1, 1, 1, 0)",
        ))
        .await
        .unwrap();
        assert!(svc.memory.get("mem-bad").await.is_err(), "corrupt memory.kind must fail loudly");

        // 3. Corrupt JSON column on note (`human_touched_paths`).
        conn.execute_raw(Statement::from_string(
            backend,
            "INSERT INTO note (id, title, note_type, sort_order, in_tree, by_id, by_name, version, seq, human_touched_paths, created_at, updated_at) VALUES ('note-bad', 'Bad', 'doc', 0, 1, 'user:self', 'User', 1, 1, '{not-json', 1, 1)",
        ))
        .await
        .unwrap();
        assert!(svc.note.get("note-bad").await.is_err(), "corrupt note.human_touched_paths must fail loudly");

        // 4. Corrupt JSON column on issue (`auto_review`).
        conn.execute_raw(Statement::from_string(
            backend,
            "INSERT INTO note (id, title, note_type, sort_order, in_tree, by_id, by_name, version, seq, human_touched_paths, created_at, updated_at) VALUES ('note-for-bad-issue', 'Body', 'doc', 0, 0, 'user:self', 'User', 1, 1, '[]', 1, 1)",
        ))
        .await
        .unwrap();
        conn.execute_raw(Statement::from_string(
            backend,
            "INSERT INTO issue (id, number, title, priority, status, deliver, created_at, mandate, blocked_by, findings, questions, assignments, attachments, tags_json, body_note_id, auto_review) VALUES ('iss-bad', 999, 'Bad', 'medium', 'todo', 'change', 1, '{\"strength\":\"explicit\",\"maxBotReviewRounds\":3,\"autoSubmitPr\":false}', '[]', '[]', '[]', '[]', '[]', '[]', 'note-for-bad-issue', '{not-json')",
        ))
        .await
        .unwrap();
        assert!(svc.issue.get("iss-bad").await.is_err(), "corrupt issue.auto_review must fail loudly");

        // 5. Corrupt JSON column on session_event (`payload`).
        conn.execute_raw(Statement::from_string(
            backend,
            "INSERT INTO session_event (session_id, seq, run_id, event_type, payload) VALUES ('sess-bad', 1, 'run-1', 'run/start', '{not-json')",
        ))
        .await
        .unwrap();
        assert!(
            svc.session.list_events_after("sess-bad", "run-1", 0, 10).await.is_err(),
            "corrupt session_event.payload must fail loudly"
        );

        svc.close().await;
    }

    #[tokio::test]
    async fn after_commit_events_discarded_on_rollback_and_cas_retry() {
        use std::sync::atomic::{AtomicUsize, Ordering};
        use vibevalley_kit::sync::KeyLock;

        #[derive(Debug, Clone, PartialEq, Eq)]
        enum TestTxEvent {
            Attempt(usize),
            Committed(&'static str),
        }

        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();
        let seed = Issue::new("iss-ev-1", 1, "Initial", 1_000);
        svc.issue.put(&seed).await.unwrap();

        // 1. Rolled-back transaction discards staged events and does not fire on_commit hooks.
        let rollback_commits = Arc::new(AtomicUsize::new(0));
        let rollback_err: DbResult<((), vibevalley_kit::core::DirtyMask, Vec<TestTxEvent>)> = vibevalley_kit::db::tx(svc.as_ref())
            .with_events::<TestTxEvent>()
            .run({
                let svc = svc.clone();
                let rollback_commits = rollback_commits.clone();
                move |tx| {
                    let svc = svc.clone();
                    let rollback_commits = rollback_commits.clone();
                    async move {
                        let (mut issue, rev) = svc.issue.get_with_revision_in_tx(tx.conn(), "iss-ev-1").await?.unwrap();
                        issue.title = "Should rollback".into();
                        svc.issue.put_checked_in_tx(tx.conn(), &issue, rev).await?;
                        tx.emit(TestTxEvent::Attempt(99));
                        tx.on_commit(move || {
                            rollback_commits.fetch_add(1, Ordering::SeqCst);
                        });
                        Err(DbError::custom("force rollback"))
                    }
                }
            })
            .await;
        assert!(rollback_err.is_err());
        assert_eq!(rollback_commits.load(Ordering::SeqCst), 0);
        let (after_rb, rb_rev) = svc.issue.get_with_revision("iss-ev-1").await.unwrap().unwrap();
        assert_eq!(after_rb.title, "Initial");
        assert_eq!(rb_rev, 1);

        // 2. Retried CAS transaction discards events from the conflicted attempt and returns ONLY the committed attempt's events.
        let locks: KeyLock<String> = KeyLock::new();
        let attempts = Arc::new(AtomicUsize::new(0));
        let hook_fires = Arc::new(AtomicUsize::new(0));
        let (new_rev, _dirty, events) = svc
            .tx_with_events::<TestTxEvent>()
            .locked(&locks, "iss-ev-1".to_owned())
            .attempts(3)
            .retry_if(DbError::is_revision_conflict)
            .run({
                let svc = svc.clone();
                let attempts = attempts.clone();
                let hook_fires = hook_fires.clone();
                move |tx| {
                    let svc = svc.clone();
                    let attempts = attempts.clone();
                    let hook_fires = hook_fires.clone();
                    async move {
                        let attempt = attempts.fetch_add(1, Ordering::SeqCst);
                        tx.emit(TestTxEvent::Attempt(attempt));
                        tx.on_commit(move || {
                            hook_fires.fetch_add(1, Ordering::SeqCst);
                        });
                        let (mut issue, rev) = svc.issue.get_with_revision_in_tx(tx.conn(), "iss-ev-1").await?.unwrap();
                        issue.title = format!("Updated on attempt {attempt}");
                        let expected = if attempt == 0 { rev - 1 } else { rev };
                        let next_rev = svc.issue.put_checked_in_tx(tx.conn(), &issue, expected).await?;
                        tx.emit(TestTxEvent::Committed("ok"));
                        Ok::<_, DbError>(next_rev)
                    }
                }
            })
            .await
            .unwrap();

        assert_eq!(attempts.load(Ordering::SeqCst), 2);
        assert_eq!(hook_fires.load(Ordering::SeqCst), 1);
        assert_eq!(new_rev, 2);
        assert_eq!(events, vec![TestTxEvent::Attempt(1), TestTxEvent::Committed("ok")]);

        let (final_issue, final_rev) = svc.issue.get_with_revision("iss-ev-1").await.unwrap().unwrap();
        assert_eq!(final_issue.title, "Updated on attempt 1");
        assert_eq!(final_rev, 2);

        svc.close().await;
    }

    #[cfg(feature = "postgres")]
    #[tokio::test]
    async fn postgres_large_batch_writes_and_pool_config_succeed() {
        use std::time::Duration;

        let Some(pg) = crate::db::test_pg::EphemeralPostgres::start() else {
            eprintln!("skipping postgres_large_batch_writes_and_pool_config_succeed: local PostgreSQL binaries unavailable");
            return;
        };
        pg.create_database("vv_batch_test").await;
        let url = pg.db_url("vv_batch_test");
        let cfg = DatabaseConfig::Postgres {
            url,
            max_connections: 8,
            min_connections: 2,
            acquire_timeout: Duration::from_secs(5),
            idle_timeout: Duration::from_secs(120),
            max_lifetime: Duration::from_secs(600),
        };
        let svc = Service::open_config(&cfg).await.unwrap();
        assert!(svc.is_postgres());
        assert_large_batch_writes(&svc).await;
        svc.close().await;
    }
}
