use std::future::Future;
use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::sync::Arc;
use std::time::Duration;

use vibevalley_core::SliceMask;
pub use vibevalley_kit::db::engine::{
    DEFAULT_POSTGRES_ACQUIRE_TIMEOUT, DEFAULT_POSTGRES_IDLE_TIMEOUT, DEFAULT_POSTGRES_MAX_CONNECTIONS, DEFAULT_POSTGRES_MAX_LIFETIME,
    DEFAULT_POSTGRES_MIN_CONNECTIONS, DatabaseConfig,
};
use vibevalley_kit::db::engine::{SqlPool, SqlitePoolConfig, connect_sqlite_pool, redact_db_url};
use vibevalley_kit::db::seq::{DEFAULT_SEQ_TABLE, SeqAllocator, next_seq_sql};
use vibevalley_kit::db::{SqlTx, SqlVal, exec_raw_sql, query_all, query_optional, query_scalar, query_scalar_params};
use vibevalley_kit::queue::outbox::{DEFAULT_OUTBOX_TABLE, OutboxLeaseMode, SqlOutbox};
use vibevalley_kit::sync::{CancellationToken, Mutex};

use super::migration::{BASELINE_MIGRATION_VERSION, SERVER_MIGRATIONS_TABLE};
use super::{DbBackend, DbError, DbResult, QueryMetrics, migration, verify};

/// Active database transaction passed to `*_in_tx` methods on `crate::service::Service` sub-services.
///
/// Wraps [`SqlTx`] behind a `tokio::sync::Mutex` so shared `&Tx` references can execute sequential
/// queries across service boundaries without changing public `*_in_tx(&self, tx: &Tx, ...)` signatures.
pub struct Tx {
    inner: tokio::sync::Mutex<SqlTx>,
    backend: DbBackend,
}

impl Tx {
    pub(crate) fn new(tx: SqlTx) -> Self {
        let backend = tx.backend();
        Self {
            inner: tokio::sync::Mutex::new(tx),
            backend,
        }
    }

    pub(crate) async fn lock(&self) -> tokio::sync::MutexGuard<'_, SqlTx> {
        self.inner.lock().await
    }

    pub(crate) fn backend(&self) -> DbBackend {
        self.backend
    }

    pub async fn commit(self) -> DbResult<()> {
        self.inner.into_inner().commit().await.map_err(DbError::from)
    }

    pub async fn rollback(self) -> DbResult<()> {
        self.inner.into_inner().rollback().await.map_err(DbError::from)
    }
}

/// Boxed `Send` future used by transaction callbacks.
pub type BoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

const READ_POOL_MAX_CONNECTIONS: u32 = 6;
const SQLITE_OPTIMIZE_INTERVAL: Duration = Duration::from_secs(4 * 60 * 60);
const MIGRATION_BACKUPS_KEEP: usize = 5;

/// Temporary bridge until `durable-sql` merges (`Store::from_sql_pools` + `durable::migration::{up, has_pending_migrations}`).
fn durable_sea_orm_bridge(pool: &SqlPool) -> sea_orm::DatabaseConnection {
    match pool {
        SqlPool::Sqlite(p) => sea_orm::SqlxSqliteConnector::from_sqlx_sqlite_pool(p.clone()),
        #[cfg(feature = "postgres")]
        SqlPool::Postgres(p) => sea_orm::SqlxPostgresConnector::from_sqlx_postgres_pool(p.clone()),
    }
}

async fn has_pre_squash_server_migrations(pool: &SqlPool) -> DbResult<bool> {
    let table_exists_sql = match pool.backend() {
        DbBackend::Postgres => {
            "SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'seaql_server_migrations' LIMIT 1"
        }
        DbBackend::Sqlite => "SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'seaql_server_migrations' LIMIT 1",
    };
    if query_optional(pool, table_exists_sql, &[]).await?.is_none() {
        return Ok(false);
    }
    let rows = query_all(pool, &format!("SELECT version FROM {SERVER_MIGRATIONS_TABLE}"), &[]).await?;
    if rows.is_empty() {
        return Ok(false);
    }
    for row in rows {
        let version: String = row.get_index(0)?;
        if version == BASELINE_MIGRATION_VERSION {
            return Ok(false);
        }
    }
    Ok(true)
}

async fn sqlite_has_user_tables(pool: &SqlPool) -> DbResult<bool> {
    let count: i64 = query_scalar(
        pool,
        "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%';",
    )
    .await?
    .unwrap_or(0);
    Ok(count > 0)
}

async fn prune_old_migration_backups(backup_dir: &Path, keep: usize) {
    let Ok(mut rd) = tokio::fs::read_dir(backup_dir).await else {
        return;
    };
    let mut files: Vec<(String, PathBuf)> = Vec::new();
    while let Ok(Some(entry)) = rd.next_entry().await {
        let name = entry.file_name().to_string_lossy().into_owned();
        if name.ends_with(".db") && entry.file_type().await.is_ok_and(|ft| ft.is_file()) {
            files.push((name, entry.path()));
        }
    }
    if files.len() <= keep {
        return;
    }
    files.sort_by(|a, b| b.0.cmp(&a.0));
    for (_, path) in files.into_iter().skip(keep) {
        let _ = tokio::fs::remove_file(path).await;
    }
}

fn next_migration_backup_path(backup_dir: &Path, ts_ms: u128) -> PathBuf {
    let first = backup_dir.join(format!("{ts_ms}.db"));
    if !first.exists() {
        return first;
    }
    for n in 2..=999 {
        let candidate = backup_dir.join(format!("{ts_ms}-{n}.db"));
        if !candidate.exists() {
            return candidate;
        }
    }
    backup_dir.join(format!("{ts_ms}-{}.db", std::process::id()))
}

async fn backup_sqlite_before_migration(pool: &SqlPool, db_path: &Path, force_backup: bool) -> DbResult<Option<PathBuf>> {
    if !sqlite_has_user_tables(pool).await? {
        return Ok(None);
    }
    if !force_backup {
        let server_pending = migration::has_pending_migrations(pool).await?;
        // TODO(integrator): replace with `vibevalley_agent::durable::migration::has_pending_migrations(pool).await` once durable-sql merges.
        let durable_pending = {
            use sea_orm_migration::MigratorTrait as _;
            let conn = durable_sea_orm_bridge(pool);
            !vibevalley_agent::durable::migration::Migrator::get_pending_migrations(&conn)
                .await
                .map_err(|e| DbError::custom(e.to_string()))?
                .is_empty()
        };
        if !server_pending && !durable_pending {
            return Ok(None);
        }
    }

    let Some(home) = db_path.parent() else {
        return Ok(None);
    };
    let backup_dir = vibevalley_protocol::home::backup_dir(home);
    tokio::fs::create_dir_all(&backup_dir)
        .await
        .map_err(|e| DbError::custom(format!("create backup dir {}: {e}", backup_dir.display())))?;

    let ts_ms = u128::try_from(vibevalley_kit::time::now_ms()).unwrap_or(0);
    let backup_path = next_migration_backup_path(&backup_dir, ts_ms);
    let escaped = backup_path.to_string_lossy().replace('\'', "''");
    let sql = format!("VACUUM INTO '{escaped}';");
    exec_raw_sql(pool, &sql).await?;
    tracing::info!(backup = %backup_path.display(), "created pre-migration sqlite backup");

    prune_old_migration_backups(&backup_dir, MIGRATION_BACKUPS_KEEP).await;
    Ok(Some(backup_path))
}

enum DbBackendState {
    Sqlite {
        path: PathBuf,
    },
    #[cfg(feature = "postgres")]
    Postgres,
}

/// Single shared dual-backend database handle:
/// - On SQLite: split WAL-mode pools built by `vibevalley_kit::db::engine` (`write_pool` max=1,
///   `read_pool` max=6 read-only).
/// - On PostgreSQL: shared pooled `SqlPool` built by `vibevalley_kit::db::engine`.
/// - Mechanism tables (`seq_counter`, `outbox_item`) run directly on `kit::db::seq::SeqAllocator`
///   and `kit::queue::outbox::SqlOutbox`.
pub struct Database {
    config: DatabaseConfig,
    backend_state: DbBackendState,
    read_pool: SqlPool,
    write_pool: SqlPool,
    seq: SeqAllocator,
    sql_outbox: SqlOutbox,
    durable: Mutex<Option<vibevalley_agent::durable::Store>>,
    metrics: Arc<QueryMetrics>,
    optimize_cancel: CancellationToken,
    optimize_task: Mutex<Option<tokio::task::JoinHandle<()>>>,
}

async fn run_migrations_and_verify(pool: &SqlPool, backend: DbBackend, db_path: Option<&Path>) -> DbResult<()> {
    let pre_squash = has_pre_squash_server_migrations(pool).await?;
    if backend == DbBackend::Sqlite
        && let Some(path) = db_path
    {
        let _ = backup_sqlite_before_migration(pool, path, pre_squash).await?;
    }
    if pre_squash {
        tracing::info!(
            backend = ?backend,
            baseline = BASELINE_MIGRATION_VERSION,
            "clearing pre-squash server migration history before applying baseline"
        );
        exec_raw_sql(pool, &format!("DELETE FROM {SERVER_MIGRATIONS_TABLE};")).await?;
    }
    tracing::info!(backend = ?backend, path = ?db_path, "running database migrations");
    migration::up(pool).await?;
    // TODO(integrator): replace with `vibevalley_agent::durable::migration::up(pool).await` once durable-sql merges.
    {
        use sea_orm_migration::MigratorTrait as _;
        let conn = durable_sea_orm_bridge(pool);
        vibevalley_agent::durable::migration::Migrator::up(&conn, None)
            .await
            .map_err(|e| DbError::custom(e.to_string()))?;
    }

    if let Err(err) = verify::verify_schema(pool, backend, db_path).await {
        if let Some(report) = err.schema_mismatch() {
            tracing::error!(backend = ?backend, detail = %report.format_detail(), "post-migration database schema verification failed");
        }
        return Err(err);
    }
    Ok(())
}

impl Database {
    /// Opens `<home>/server.db` with split read/write connections and runs all migrations.
    pub async fn open(home: &Path) -> DbResult<Arc<Self>> {
        Self::open_at(&home.join("server.db")).await
    }

    /// Opens `path` with split read/write connections and runs all migrations.
    pub async fn open_at(path: &Path) -> DbResult<Arc<Self>> {
        Self::open_config(&DatabaseConfig::Sqlite { path: path.to_path_buf() }).await
    }

    /// Opens a SQLite or PostgreSQL database from a URL (`sqlite:...`, `postgres://...`, `postgresql://...`).
    pub async fn open_url(url: &str) -> DbResult<Arc<Self>> {
        let config = DatabaseConfig::from_url(url)?;
        Self::open_config(&config).await
    }

    /// Opens a SQLite or PostgreSQL database from [`DatabaseConfig`] and runs server and durable migrations.
    pub async fn open_config(config: &DatabaseConfig) -> DbResult<Arc<Self>> {
        let config_owned = config.clone();

        let (backend_state, read_pool, write_pool) = match &config_owned {
            DatabaseConfig::Sqlite { path } => {
                let write_cfg = SqlitePoolConfig::writer(path).with_server_pragmas();
                let write_pool = SqlPool::Sqlite(connect_sqlite_pool(&write_cfg).await?);
                run_migrations_and_verify(&write_pool, DbBackend::Sqlite, Some(path.as_path())).await?;
                let _ = exec_raw_sql(&write_pool, "PRAGMA optimize(0x10002);").await;

                let read_cfg = SqlitePoolConfig::reader(path, READ_POOL_MAX_CONNECTIONS).with_server_pragmas();
                let read_pool = SqlPool::Sqlite(connect_sqlite_pool(&read_cfg).await?);

                (DbBackendState::Sqlite { path: path.clone() }, read_pool, write_pool)
            }
            DatabaseConfig::Postgres {
                url,
                max_connections,
                min_connections,
                acquire_timeout,
                idle_timeout,
                max_lifetime,
            } => {
                #[cfg(feature = "postgres")]
                {
                    use vibevalley_kit::db::engine::{PostgresPoolConfig, connect_postgres_pool};
                    use vibevalley_kit::db::telemetry::DEFAULT_SLOW_QUERY_THRESHOLD;

                    let pg_cfg = PostgresPoolConfig {
                        url: url.clone(),
                        max_connections: *max_connections,
                        min_connections: *min_connections,
                        acquire_timeout: *acquire_timeout,
                        idle_timeout: *idle_timeout,
                        max_lifetime: *max_lifetime,
                        slow_query_threshold: Some(DEFAULT_SLOW_QUERY_THRESHOLD),
                    };
                    let pg_pool = connect_postgres_pool(&pg_cfg).await.inspect_err(|err| {
                        tracing::error!(url = %redact_db_url(url), error = %err, "failed to connect to postgres database");
                    })?;
                    let sql_pool = SqlPool::Postgres(pg_pool);
                    run_migrations_and_verify(&sql_pool, DbBackend::Postgres, None).await?;
                    (DbBackendState::Postgres, sql_pool.clone(), sql_pool)
                }
                #[cfg(not(feature = "postgres"))]
                {
                    let _ = (max_connections, min_connections, acquire_timeout, idle_timeout, max_lifetime);
                    return Err(DbError::custom(format!("postgres feature is not enabled for {}", redact_db_url(url))));
                }
            }
        };

        let seq = SeqAllocator::new(write_pool.clone());
        let sql_outbox = SqlOutbox::with_options(
            write_pool.clone(),
            read_pool.clone(),
            DEFAULT_OUTBOX_TABLE,
            OutboxLeaseMode::LockedUntilColumn,
        )?;

        let optimize_cancel = CancellationToken::new();
        let optimize_task = if matches!(backend_state, DbBackendState::Sqlite { .. }) {
            let pool = write_pool.clone();
            let cancel = optimize_cancel.clone();
            Some(vibevalley_kit::task::spawn(async move {
                let mut ticker = vibevalley_kit::task::Ticker::periodic_delayed(SQLITE_OPTIMIZE_INTERVAL).with_delay_behavior();
                loop {
                    tokio::select! {
                        () = cancel.cancelled() => break,
                        _ = ticker.tick() => {
                            if let Err(err) = exec_raw_sql(&pool, "PRAGMA optimize;").await {
                                tracing::debug!(error = %err, "periodic sqlite PRAGMA optimize failed");
                            }
                        }
                    }
                }
            }))
        } else {
            None
        };

        Ok(Arc::new(Self {
            config: config_owned,
            backend_state,
            read_pool,
            write_pool,
            seq,
            sql_outbox,
            durable: Mutex::new(None),
            metrics: Arc::new(QueryMetrics::default()),
            optimize_cancel,
            optimize_task: Mutex::new(optimize_task),
        }))
    }

    pub(crate) fn write_pool(&self) -> &SqlPool {
        &self.write_pool
    }

    pub(crate) fn read_pool(&self) -> &SqlPool {
        &self.read_pool
    }

    pub(crate) fn sql_outbox(&self) -> &SqlOutbox {
        &self.sql_outbox
    }

    pub fn backend(&self) -> DbBackend {
        self.write_pool.backend()
    }

    pub fn is_postgres(&self) -> bool {
        matches!(self.config, DatabaseConfig::Postgres { .. })
    }

    pub fn database_config(&self) -> &DatabaseConfig {
        &self.config
    }

    pub fn query_metrics(&self) -> &Arc<QueryMetrics> {
        &self.metrics
    }

    /// Runs `PRAGMA optimize` on SQLite (no-op on PostgreSQL) to refresh query planner statistics.
    pub async fn run_pragma_optimize(&self) -> DbResult<()> {
        if matches!(self.backend_state, DbBackendState::Sqlite { .. }) {
            exec_raw_sql(&self.write_pool, "PRAGMA optimize;").await?;
        }
        Ok(())
    }

    pub fn path(&self) -> Option<&Path> {
        match &self.backend_state {
            DbBackendState::Sqlite { path } => Some(path.as_path()),
            #[cfg(feature = "postgres")]
            DbBackendState::Postgres => None,
        }
    }

    /// Returns the process-wide `durable::Store` handle backed by this [`Database`].
    pub async fn durable(&self) -> vibevalley_agent::durable::Result<vibevalley_agent::durable::Store> {
        if let Some(store) = self.durable.lock().clone() {
            return Ok(store);
        }
        // TODO(integrator): replace with `Store::from_sql_pools(self.write_pool.clone(), ..., now_ms)` once durable-sql merges.
        let store = match &self.backend_state {
            DbBackendState::Sqlite { .. } => {
                let write_conn = durable_sea_orm_bridge(&self.write_pool);
                let read_conn = durable_sea_orm_bridge(&self.read_pool);
                vibevalley_agent::durable::Store::from_sea_orm_conns(write_conn, Some(read_conn), vibevalley_agent::durable::now_ms).await?
            }
            #[cfg(feature = "postgres")]
            DbBackendState::Postgres => {
                let write_conn = durable_sea_orm_bridge(&self.write_pool);
                vibevalley_agent::durable::Store::from_sea_orm_conns(write_conn, None, vibevalley_agent::durable::now_ms).await?
            }
        };
        let mut slot = self.durable.lock();
        if let Some(existing) = slot.as_ref() {
            return Ok(existing.clone());
        }
        *slot = Some(store.clone());
        Ok(store)
    }

    /// Coordinated async database shutdown: closes the durable store handle, then closes
    /// SQLite pools (with WAL `TRUNCATE` + `PRAGMA optimize`) or the PostgreSQL pool.
    pub async fn close(&self) {
        self.optimize_cancel.cancel();
        let handle = self.optimize_task.lock().take();
        if let Some(handle) = handle {
            let _ = handle.await;
        }
        let store = self.durable.lock().take();
        if let Some(store) = store {
            let _ = store.close().await;
        }
        match &self.backend_state {
            DbBackendState::Sqlite { .. } => {
                self.read_pool.close().await;
                let _ = exec_raw_sql(&self.write_pool, "PRAGMA wal_checkpoint(TRUNCATE); PRAGMA optimize;").await;
                self.write_pool.close().await;
            }
            #[cfg(feature = "postgres")]
            DbBackendState::Postgres => {
                self.write_pool.close().await;
            }
        }
    }

    /// Opens an explicit write transaction (`BEGIN IMMEDIATE` on SQLite).
    pub async fn begin_tx(&self) -> DbResult<Tx> {
        begin_write_tx(&self.write_pool).await
    }

    /// Runs an async write transaction, committing on `Ok` and rolling back on `Err`.
    pub async fn transaction<T, E>(&self, f: impl for<'a> FnOnce(&'a Tx) -> BoxFuture<'a, Result<T, E>> + Send) -> Result<T, E>
    where
        E: From<DbError>,
    {
        self.transaction_with(E::from, f).await
    }

    /// Runs an async write transaction like [`Self::transaction`] with an explicit [`DbError`] mapper.
    pub async fn transaction_with<T, E>(
        &self,
        mut map_err: impl FnMut(DbError) -> E,
        f: impl for<'a> FnOnce(&'a Tx) -> BoxFuture<'a, Result<T, E>> + Send,
    ) -> Result<T, E> {
        let tx = begin_write_tx(&self.write_pool).await.map_err(&mut map_err)?;
        match f(&tx).await {
            Ok(val) => {
                commit_tx(tx).await.map_err(map_err)?;
                Ok(val)
            }
            Err(err) => {
                let _ = rollback_tx(tx).await;
                Err(err)
            }
        }
    }

    /// Runs an async write transaction whose closure returns `(T, SliceMask)`.
    /// Commits only on `Ok` and rolls back on `Err`, guaranteeing dirty slice masks are
    /// never surfaced from a failed or rolled-back transaction.
    pub async fn write_dirty<T, E>(&self, f: impl for<'a> FnOnce(&'a Tx) -> BoxFuture<'a, Result<(T, SliceMask), E>> + Send) -> Result<(T, SliceMask), E>
    where
        E: From<DbError>,
    {
        let tx = begin_write_tx(&self.write_pool).await.map_err(E::from)?;
        match f(&tx).await {
            Ok((val, dirty)) => {
                commit_tx(tx).await.map_err(E::from)?;
                Ok((val, dirty))
            }
            Err(err) => {
                let _ = rollback_tx(tx).await;
                Err(err)
            }
        }
    }

    /// Atomically allocates the next monotonic counter value strictly above `at_least`
    /// via `vibevalley_kit::db::seq::SeqAllocator`.
    pub async fn next_seq(&self, name: &str, at_least: i64) -> DbResult<i64> {
        Ok(self.seq.next_seq(name, at_least).await?)
    }

    /// Atomically allocates the next monotonic counter value strictly above `at_least` inside `tx`.
    pub async fn next_seq_in_tx(&self, tx: &Tx, name: &str, at_least: i64) -> DbResult<i64> {
        let sql = next_seq_sql(tx.backend(), DEFAULT_SEQ_TABLE)?;
        let initial = at_least.saturating_add(1);
        let mut guard = tx.lock().await;
        let next: i64 = query_scalar_params(
            &mut *guard,
            &sql,
            &[SqlVal::Text(name.to_owned()), SqlVal::Int(initial), SqlVal::Int(at_least)],
        )
        .await?
        .ok_or_else(|| DbError::custom("seq_counter upsert returned no row"))?;
        Ok(next)
    }
}

impl vibevalley_kit::db::TxBackend for Database {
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

/// Commits an explicit [`Tx`] opened via [`Database::begin_tx`].
pub async fn commit_tx(tx: Tx) -> DbResult<()> {
    tx.commit().await
}

/// Rolls back an explicit [`Tx`] opened via [`Database::begin_tx`].
pub async fn rollback_tx(tx: Tx) -> DbResult<()> {
    tx.rollback().await
}

/// Opens a read transaction pinning a single consistent snapshot across multiple queries
/// (`BEGIN` deferred on SQLite WAL, `BEGIN TRANSACTION READ ONLY` on PostgreSQL).
pub(crate) async fn begin_read_tx(pool: &SqlPool) -> DbResult<Tx> {
    SqlTx::begin_read(pool).await.map(Tx::new).map_err(DbError::from)
}

/// Opens a write transaction, using `BEGIN IMMEDIATE` on SQLite so writers serialize at begin.
pub(crate) async fn begin_write_tx(pool: &SqlPool) -> DbResult<Tx> {
    SqlTx::begin_write(pool).await.map(Tx::new).map_err(DbError::from)
}

#[cfg(feature = "postgres")]
#[doc(hidden)]
pub mod test_pg {
    use std::io::Write;
    use std::path::PathBuf;
    use std::time::Duration;

    use vibevalley_kit::db::engine::{PostgresPoolConfig, SqlPool, connect_postgres_pool};
    use vibevalley_kit::db::exec_raw_sql;

    pub struct EphemeralPostgres {
        data_dir: PathBuf,
        pg_ctl: PathBuf,
        port: u16,
        temp_dir: PathBuf,
    }

    impl EphemeralPostgres {
        pub fn start() -> Option<Self> {
            let initdb = ["/opt/homebrew/bin/initdb", "/usr/local/bin/initdb"]
                .into_iter()
                .map(PathBuf::from)
                .find(|p| p.is_file())?;
            let pg_ctl = ["/opt/homebrew/bin/pg_ctl", "/usr/local/bin/pg_ctl"]
                .into_iter()
                .map(PathBuf::from)
                .find(|p| p.is_file())?;

            let temp_dir = std::env::temp_dir().join(format!("vv-pg-{}", uuid::Uuid::new_v4()));
            std::fs::create_dir_all(&temp_dir).ok()?;
            let data_dir = temp_dir.join("pgdata");
            let sock_dir = temp_dir.join("sock");
            std::fs::create_dir_all(&sock_dir).ok()?;

            let listener = std::net::TcpListener::bind("127.0.0.1:0").ok()?;
            let port = listener.local_addr().ok()?.port();
            drop(listener);

            let init = std::process::Command::new(&initdb)
                .arg("-D")
                .arg(&data_dir)
                .args(["--username=postgres", "--auth=trust", "--encoding=UTF8", "--no-sync"])
                .output()
                .ok()?;
            assert!(init.status.success(), "initdb failed: {}", String::from_utf8_lossy(&init.stderr));

            let conf = format!(
                "\nlisten_addresses = '127.0.0.1'\nport = {port}\nunix_socket_directories = '{}'\nfsync = off\nsynchronous_commit = off\nfull_page_writes = off\n",
                sock_dir.display()
            );
            std::fs::OpenOptions::new()
                .append(true)
                .open(data_dir.join("postgresql.conf"))
                .unwrap()
                .write_all(conf.as_bytes())
                .unwrap();

            let log = temp_dir.join("postgres.log");
            let start = std::process::Command::new(&pg_ctl)
                .arg("-D")
                .arg(&data_dir)
                .arg("-l")
                .arg(&log)
                .args(["-w", "start"])
                .output()
                .ok()?;
            assert!(
                start.status.success(),
                "pg_ctl start failed: {}\nlog:\n{}",
                String::from_utf8_lossy(&start.stderr),
                std::fs::read_to_string(&log).unwrap_or_default()
            );

            Some(Self {
                data_dir,
                pg_ctl,
                port,
                temp_dir,
            })
        }

        pub async fn create_database(&self, db_name: &str) {
            let admin_url = format!("postgres://postgres@127.0.0.1:{}/postgres", self.port);
            let cfg = PostgresPoolConfig {
                url: admin_url,
                max_connections: 2,
                min_connections: 1,
                acquire_timeout: Duration::from_secs(5),
                idle_timeout: Duration::from_secs(30),
                max_lifetime: Duration::from_secs(60),
                slow_query_threshold: None,
            };
            let pg_pool = connect_postgres_pool(&cfg).await.expect("connect postgres admin db");
            let pool = SqlPool::Postgres(pg_pool);
            exec_raw_sql(&pool, &format!("CREATE DATABASE \"{db_name}\""))
                .await
                .expect("create test database");
            pool.close().await;
        }

        pub fn db_url(&self, db_name: &str) -> String {
            format!("postgres://postgres@127.0.0.1:{}/{}", self.port, db_name)
        }
    }

    impl Drop for EphemeralPostgres {
        fn drop(&mut self) {
            let _ = std::process::Command::new(&self.pg_ctl)
                .arg("-D")
                .arg(&self.data_dir)
                .args(["-m", "immediate", "-w", "stop"])
                .output();
            let _ = std::fs::remove_dir_all(&self.temp_dir);
        }
    }
}

#[cfg(test)]
mod tests {
    use std::time::{Duration, Instant};

    use vibevalley_kit::db::{IntoExec, table};

    use super::*;
    use crate::db::entity::channel::{self, cols as ch};

    async fn insert_channel<'a>(db: impl IntoExec<'a>, id: &str, name: &str, default: bool, created_at: i64) -> DbResult<()> {
        table(channel::TABLE)
            .insert(|s| {
                s.set(ch::id, id)
                    .set(ch::channel_type, "channel")
                    .set(ch::is_default, default)
                    .set(ch::reply_count, 0_i64)
                    .set(ch::created_at, created_at)
                    .set(ch::name, Some(name))
                    .set(ch::revision, 1_i64)
                    .set(ch::notify, "all")
            })
            .exec(db)
            .await?;
        Ok(())
    }

    #[tokio::test]
    async fn concurrent_reads_succeed_immediately_while_write_tx_holds_begin_immediate() {
        let dir = tempfile::tempdir().unwrap();
        let db = Database::open(dir.path()).await.unwrap();

        insert_channel(db.write_pool(), "c1", "general", true, 100).await.unwrap();

        let write_tx = db.begin_tx().await.unwrap();
        {
            let mut guard = write_tx.lock().await;
            insert_channel(&mut *guard, "c2", "pending", false, 200).await.unwrap();
        }

        let started = Instant::now();
        let mut tasks = Vec::new();
        for _ in 0..6 {
            let db = db.clone();
            tasks.push(vibevalley_kit::task::spawn(async move {
                table(channel::TABLE).count(db.read_pool()).await.unwrap()
            }));
        }
        let mut counts = Vec::new();
        for task in tasks {
            counts.push(task.await.unwrap());
        }
        let elapsed = started.elapsed();
        assert_eq!(counts, vec![1; 6], "readers must see committed WAL snapshot while writer holds BEGIN IMMEDIATE");
        assert!(
            elapsed < Duration::from_secs(1),
            "concurrent reads took too long while write tx open: {elapsed:?}"
        );

        let write_on_read = insert_channel(db.read_pool(), "c3", "illegal", false, 300).await;
        assert!(write_on_read.is_err(), "read_pool must reject writes");

        commit_tx(write_tx).await.unwrap();
        assert_eq!(table(channel::TABLE).count(db.read_pool()).await.unwrap(), 2);

        db.close().await;
        drop(db);

        let reopened = Database::open(dir.path()).await.unwrap();
        assert_eq!(table(channel::TABLE).count(reopened.read_pool()).await.unwrap(), 2);
        reopened.close().await;
    }

    #[test]
    fn database_config_from_url_parses_and_redacts_passwords() {
        let pg = DatabaseConfig::from_url("postgres://admin:supersecret@127.0.0.1:5432/vibevalley").unwrap();
        let dbg = format!("{pg:?}");
        assert!(!dbg.contains("supersecret"), "Debug must redact password: {dbg}");
        assert!(dbg.contains("***"));

        let sqlite = DatabaseConfig::from_url("sqlite:///tmp/test-server.db").unwrap();
        assert_eq!(
            sqlite,
            DatabaseConfig::Sqlite {
                path: PathBuf::from("/tmp/test-server.db")
            }
        );

        assert!(DatabaseConfig::from_url("sqlite::memory:").is_err());
        assert!(DatabaseConfig::from_url("mysql://localhost/db").is_err());
    }

    #[tokio::test]
    async fn sqlite_open_url_migrates_and_allocates_monotonic_sequences() {
        let dir = tempfile::tempdir().unwrap();
        let db_path = dir.path().join("core.db");
        let url = format!("sqlite://{}", db_path.display());

        let db = Database::open_url(&url).await.unwrap();
        assert_eq!(db.backend(), DbBackend::Sqlite);
        assert!(!db.is_postgres());
        assert_eq!(db.path(), Some(db_path.as_path()));

        assert_eq!(db.next_seq("issue", 0).await.unwrap(), 1);
        assert_eq!(db.next_seq("issue", 0).await.unwrap(), 2);
        assert_eq!(db.next_seq("issue", 10).await.unwrap(), 11);
        assert_eq!(db.next_seq("issue", 5).await.unwrap(), 12);

        let tx = db.begin_tx().await.unwrap();
        assert_eq!(db.next_seq_in_tx(&tx, "issue", 0).await.unwrap(), 13);
        rollback_tx(tx).await.unwrap();
        assert_eq!(db.next_seq("issue", 0).await.unwrap(), 13);

        db.close().await;
        drop(db);

        let reopened = Database::open_config(&DatabaseConfig::Sqlite { path: db_path }).await.unwrap();
        assert_eq!(reopened.next_seq("issue", 0).await.unwrap(), 14);
        reopened.close().await;
    }

    #[tokio::test]
    async fn sqlite_pools_apply_engine_pragmas_and_optimize() {
        let dir = tempfile::tempdir().unwrap();
        let db = Database::open(dir.path()).await.unwrap();

        for (pool, expected_cache) in [(db.write_pool(), -32000), (db.read_pool(), -4000)] {
            let cache_size: i64 = query_scalar(pool, "PRAGMA cache_size;").await.unwrap().unwrap();
            assert_eq!(cache_size, expected_cache, "cache_size must be tuned to {expected_cache} KiB");

            let temp_store: i64 = query_scalar(pool, "PRAGMA temp_store;").await.unwrap().unwrap();
            assert_eq!(temp_store, 2, "temp_store must be MEMORY (2)");

            let mmap_size: i64 = query_scalar(pool, "PRAGMA mmap_size;").await.unwrap().unwrap();
            assert!(mmap_size > 0, "mmap_size must be enabled (> 0), got {mmap_size}");
        }

        db.run_pragma_optimize().await.unwrap();
        db.close().await;
    }

    #[tokio::test]
    async fn sqlite_migration_creates_vacuum_into_backup_and_rotates_oldest() {
        let dir = tempfile::tempdir().unwrap();
        let db_path = dir.path().join("server.db");
        let backup_dir = vibevalley_protocol::home::backup_dir(dir.path());

        // Seed an existing SQLite DB with a user table before opening via `Database::open_at`
        // so pending migrations trigger a `VACUUM INTO` backup.
        {
            let write_cfg = SqlitePoolConfig::writer(&db_path).with_server_pragmas();
            let pool = SqlPool::Sqlite(connect_sqlite_pool(&write_cfg).await.unwrap());
            exec_raw_sql(&pool, "CREATE TABLE pre_migration_probe (id INTEGER PRIMARY KEY);")
                .await
                .unwrap();
            exec_raw_sql(&pool, "INSERT INTO pre_migration_probe (id) VALUES (42);").await.unwrap();
            pool.close().await;
        }

        // Pre-seed 5 older backup files to verify rotation keeps at most `MIGRATION_BACKUPS_KEEP`.
        tokio::fs::create_dir_all(&backup_dir).await.unwrap();
        for i in 1..=MIGRATION_BACKUPS_KEEP {
            tokio::fs::write(backup_dir.join(format!("000000000000{i}.db")), b"old").await.unwrap();
        }

        let db = Database::open_at(&db_path).await.unwrap();
        db.close().await;

        let mut backups: Vec<PathBuf> = std::fs::read_dir(&backup_dir)
            .unwrap()
            .filter_map(|e| e.ok().map(|e| e.path()))
            .filter(|p| p.extension().and_then(|s| s.to_str()) == Some("db"))
            .collect();
        backups.sort();
        assert_eq!(backups.len(), MIGRATION_BACKUPS_KEEP, "should rotate oldest backup");
        assert!(!backup_dir.join("0000000000001.db").exists(), "oldest backup should be evicted");

        // The newest backup must be a valid SQLite DB containing the pre-migration table/row.
        let newest = backups.last().unwrap();
        let read_cfg = SqlitePoolConfig::reader(newest, 1);
        let read_pool = SqlPool::Sqlite(connect_sqlite_pool(&read_cfg).await.unwrap());
        let probe: i64 = query_scalar(&read_pool, "SELECT id FROM pre_migration_probe;").await.unwrap().unwrap();
        assert_eq!(probe, 42);
        read_pool.close().await;
    }
}
