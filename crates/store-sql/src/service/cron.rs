//! Dual-backend persistence for scheduled cron rows (`cron`).

use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;

use v_core::sync::KeyLock;
use v_db::{IntoExec, RowSetter, query_all, table};
use vibevalley_core::SliceMask;
use vibevalley_core::events::{OutboxCronDue, OutboxEvent};
use vibevalley_protocol::{ApiError, Cron, Millis, NoticeLevel};

use super::sql::ReborrowExec;
use super::{Service, internal_db, with_write_tx};
use crate::db::column::DbJson;
use crate::db::entity::cron::{self, cols};
use crate::db::enums::DbActorKind;
use crate::db::{Database, DbResult};

pub type CronBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

/// A cron job that became due and had its `last_run` durably advanced.
#[derive(Debug, Clone)]
pub struct DueCron {
    pub cron: Cron,
    pub words: String,
    pub prev_last_run: Option<Millis>,
    pub at: Millis,
}

/// Narrow persistence and live-state port decoupling the cron scheduler from `Context` and SQL.
pub trait CronHost: Send + Sync + 'static {
    fn now(&self) -> Millis;
    fn mark_dirty(&self, mask: SliceMask);
    fn publish_notice(&self, at: Millis, level: NoticeLevel, message: String);
    fn list_crons_async(&self) -> CronBoxFuture<'_, Result<Vec<Cron>, ApiError>>;
    fn get_cron_with_revision_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Result<Option<(Cron, i64)>, ApiError>>;
    fn issue_of_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Option<String>>;
    fn cron_of_issue_async<'a>(&'a self, issue_id: &'a str) -> CronBoxFuture<'a, Option<String>>;
    fn upsert_cron_checked_async<'a>(
        &'a self,
        cron: &'a Cron,
        issue_id: Option<&'a str>,
        expected_revision: Option<i64>,
    ) -> CronBoxFuture<'a, Result<i64, ApiError>>;
    /// Atomically persists the advanced cron `last_run` and enqueues its durable
    /// dispatch event in a single transaction.
    fn advance_and_enqueue_due_async<'a>(&'a self, cron: &'a Cron, issue_id: Option<&'a str>, due: &'a DueCron) -> CronBoxFuture<'a, Result<(), ApiError>> {
        let _ = due;
        Box::pin(async move {
            self.upsert_cron_checked_async(cron, issue_id, None).await?;
            Ok(())
        })
    }
    fn set_cron_issue_async<'a>(&'a self, cron_id: &'a str, issue_id: Option<&'a str>) -> CronBoxFuture<'a, Result<(), ApiError>>;
    fn remove_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Result<(), ApiError>>;
}

fn read(r: cron::Row) -> Cron {
    Cron {
        id: r.id,
        name: r.name,
        text: r.body,
        channel: r.channel_id,
        agent: r.agent,
        repo: r.repo,
        when: r.spec.into_inner(),
        tz: r.tz,
        enabled: r.enabled,
        created: r.created_at,
        last_run: r.last_run,
        by: r.set_by.into(),
        pending: r.pending,
    }
}

async fn list_impl<'a>(db: impl IntoExec<'a>) -> DbResult<Vec<Cron>> {
    Ok(table(cron::TABLE).order_asc(cols::id).get(db).await?.into_iter().map(read).collect())
}

fn set_cron_fields(s: RowSetter, c: &Cron, issue_id: Option<&str>) -> RowSetter {
    s.set(cols::name, c.name.as_str())
        .set(cols::body, c.text.as_str())
        .set(cols::channel_id, c.channel.as_str())
        .set(cols::agent, c.agent.as_deref())
        .set(cols::repo, c.repo.as_deref())
        .set(cols::issue_id, issue_id)
        .set(cols::spec, DbJson(c.when.clone()))
        .set(cols::tz, c.tz.as_str())
        .set(cols::enabled, c.enabled)
        .set(cols::created_at, c.created)
        .set(cols::last_run, c.last_run)
        .set(cols::set_by, DbActorKind::from(c.by))
        .set(cols::pending, c.pending)
}

fn set_cron_insert(s: RowSetter, c: &Cron, issue_id: Option<&str>, revision: i64) -> RowSetter {
    set_cron_fields(s.set(cols::id, c.id.as_str()), c, issue_id).set(cols::revision, revision)
}

async fn upsert_impl<'a>(db: impl IntoExec<'a>, c: &Cron, issue_id: Option<&str>) -> DbResult<()> {
    table(cron::TABLE)
        .upsert(
            &[cols::id.name()],
            |s| set_cron_insert(s, c, issue_id, 1),
            |spec| {
                spec.update_cols(&[
                    cols::name.name(),
                    cols::body.name(),
                    cols::channel_id.name(),
                    cols::agent.name(),
                    cols::repo.name(),
                    cols::issue_id.name(),
                    cols::spec.name(),
                    cols::tz.name(),
                    cols::enabled.name(),
                    cols::last_run.name(),
                    cols::set_by.name(),
                    cols::pending.name(),
                ])
                .increment(cols::revision, 1)
            },
        )
        .exec(db)
        .await?;
    Ok(())
}

async fn upsert_checked_impl<'a>(db: impl IntoExec<'a>, c: &Cron, issue_id: Option<&str>, expected_revision: Option<i64>) -> DbResult<i64> {
    match expected_revision {
        None => {
            table(cron::TABLE).insert(|s| set_cron_insert(s, c, issue_id, 1)).exec(db).await?;
            Ok(1)
        }
        Some(expected) => {
            super::exec_cas_update(db, "cron", cron::TABLE, cols::id, cols::revision, &c.id, expected, |s| {
                set_cron_fields(s, c, issue_id)
            })
            .await
        }
    }
}

async fn set_issue_impl(mut db: impl ReborrowExec, id: &str, issue_id: Option<&str>) -> DbResult<()> {
    if let Some(iid) = issue_id {
        table(cron::TABLE)
            .where_eq(cols::issue_id, Some(iid))
            .where_ne(cols::id, id)
            .update(|s| s.set(cols::issue_id, Option::<String>::None))
            .exec(db.as_exec())
            .await?;
    }
    super::update_col_by_id(db.as_exec(), cron::TABLE, cols::id, id, cols::issue_id, issue_id).await
}

#[derive(Clone)]
pub struct CronService {
    db: Arc<Database>,
    locks: Arc<KeyLock<String>>,
}

impl CronService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self {
            db,
            locks: Arc::new(KeyLock::new()),
        }
    }

    pub async fn list(&self) -> DbResult<Vec<Cron>> {
        list_impl(self.db.read_pool()).await
    }

    /// Reads a cron job alongside its optimistic-locking `revision`.
    pub async fn get_with_revision(&self, id: &str) -> DbResult<Option<(Cron, i64)>> {
        let Some(row) = table(cron::TABLE).where_eq(cols::id, id).first(self.db.read_pool()).await? else {
            return Ok(None);
        };
        let rev = row.revision;
        Ok(Some((read(row), rev)))
    }

    pub async fn issue_of_cron(&self, cron_id: &str) -> DbResult<Option<String>> {
        let row = table(cron::TABLE)
            .where_eq(cols::id, cron_id)
            .value(cols::issue_id, self.db.read_pool())
            .await?;
        Ok(row.flatten())
    }

    pub async fn cron_of_issue(&self, issue_id: &str) -> DbResult<Option<String>> {
        Ok(table(cron::TABLE)
            .where_eq(cols::issue_id, Some(issue_id))
            .value(cols::id, self.db.read_pool())
            .await?)
    }

    pub async fn cron_by_issue_map(&self) -> DbResult<std::collections::HashMap<String, String>> {
        let rows = query_all(
            self.db.read_pool(),
            "SELECT \"id\", \"issue_id\" FROM \"cron\" WHERE \"issue_id\" IS NOT NULL",
            &[],
        )
        .await?;
        let mut out = std::collections::HashMap::with_capacity(rows.len());
        for row in rows {
            let cron_id: String = row.get_index(0)?;
            if let Some(issue_id) = row.get_index::<Option<String>>(1)? {
                out.insert(issue_id, cron_id);
            }
        }
        Ok(out)
    }

    pub async fn upsert(&self, cron: &Cron, issue_id: Option<&str>) -> DbResult<()> {
        upsert_impl(self.db.write_pool(), cron, issue_id).await
    }

    /// Inserts (`expected_revision = None`) or updates (`expected_revision = Some(rev)`) a cron row
    /// with optimistic-locking verification, returning the new revision or [`crate::db::DbError::RevisionConflict`].
    pub async fn upsert_checked(&self, cron: &Cron, issue_id: Option<&str>, expected_revision: Option<i64>) -> DbResult<i64> {
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
            upsert_checked_impl(&mut *guard, cron, issue_id, expected_revision).await
        })
        .await
    }

    /// Mutates a stored cron under sharded per-cron lock with automatic CAS conflict retry.
    pub async fn mutate_cas(&self, id: &str, f: impl FnMut(&mut Cron)) -> DbResult<Option<Cron>> {
        let f = v_core::sync::Mutex::new(f);
        v_db::tx(self.db.as_ref())
            .locked(&self.locks, id.to_owned())
            .attempts(super::DEFAULT_CAS_ATTEMPTS)
            .retry_if(crate::db::DbError::is_revision_conflict)
            .execute(|tx| {
                let f = &f;
                async move {
                    let mut guard = tx.conn().lock().await;
                    let Some(row) = table(cron::TABLE).where_eq(cols::id, id).first(&mut *guard).await? else {
                        return Ok(None);
                    };
                    let rev = row.revision;
                    let issue_id = row.issue_id.clone();
                    let mut cron = read(row);
                    (f.lock())(&mut cron);
                    upsert_checked_impl(&mut *guard, &cron, issue_id.as_deref(), Some(rev)).await?;
                    Ok(Some(cron))
                }
            })
            .await
    }

    pub async fn set_issue(&self, id: &str, issue_id: Option<&str>) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
            set_issue_impl(&mut *guard, id, issue_id).await
        })
        .await
    }

    pub async fn remove(&self, id: &str) -> DbResult<()> {
        super::delete_by_id(self.db.write_pool(), cron::TABLE, cols::id, id).await
    }
}

/// Non-persistence host callbacks required by [`SqlCronHost`].
pub trait CronEnv: Send + Sync + 'static {
    fn now(&self) -> Millis;
    fn mark_dirty(&self, mask: SliceMask);
    fn publish_notice(&self, at: Millis, level: NoticeLevel, message: String);
    fn wake_outbox(&self);
}

/// Direct [`CronHost`] implementation backed by [`Service`] and [`CronEnv`].
pub struct SqlCronHost<E> {
    service: Arc<Service>,
    env: Arc<E>,
}

impl<E> SqlCronHost<E> {
    pub fn new(service: Arc<Service>, env: E) -> Self {
        Self { service, env: Arc::new(env) }
    }
}

impl<E: CronEnv> CronHost for SqlCronHost<E> {
    fn now(&self) -> Millis {
        self.env.now()
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.env.mark_dirty(mask);
    }

    fn publish_notice(&self, at: Millis, level: NoticeLevel, message: String) {
        self.env.publish_notice(at, level, message);
    }

    super::delegate_async_port! {
        target = self.service.cron,
        future = CronBoxFuture,
        err = ApiError,
        map_err = internal_db;

        fn list_crons_async(&self) -> Vec<Cron> => list;
        fn get_cron_with_revision_async<'a>(&'a self, cron_id: &'a str) -> Option<(Cron, i64)> => get_with_revision;
        fn set_cron_issue_async<'a>(&'a self, cron_id: &'a str, issue_id: Option<&'a str>) -> () => set_issue;
        fn remove_cron_async<'a>(&'a self, cron_id: &'a str) -> () => remove;
    }

    super::delegate_async_port! {
        target = self.service.cron,
        future = CronBoxFuture,
        err = ApiError,
        map_err = ApiError::from;

        fn upsert_cron_checked_async<'a>(&'a self, cron: &'a Cron, issue_id: Option<&'a str>, expected_revision: Option<i64>) -> i64 => upsert_checked;
    }

    fn issue_of_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Option<String>> {
        Box::pin(async move { self.service.cron.issue_of_cron(cron_id).await.ok().flatten() })
    }

    fn cron_of_issue_async<'a>(&'a self, issue_id: &'a str) -> CronBoxFuture<'a, Option<String>> {
        Box::pin(async move { self.service.cron.cron_of_issue(issue_id).await.ok().flatten() })
    }

    fn advance_and_enqueue_due_async<'a>(&'a self, cron: &'a Cron, issue_id: Option<&'a str>, due: &'a DueCron) -> CronBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            let now_ms = self.env.now();
            let payload = Arc::new((
                cron.clone(),
                issue_id.map(str::to_owned),
                OutboxEvent::CronDue(OutboxCronDue {
                    cron: due.cron.clone(),
                    words: due.words.clone(),
                    prev_last_run: due.prev_last_run,
                    at: due.at,
                }),
            ));
            v_db::tx(self.service.as_ref())
                .run(move |tx| {
                    let service = self.service.clone();
                    let env = self.env.clone();
                    let payload = Arc::clone(&payload);
                    async move {
                        let (cron_owned, issue_owned, event) = payload.as_ref();
                        {
                            let mut guard = tx.conn().lock().await;
                            upsert_impl(&mut *guard, cron_owned, issue_owned.as_deref()).await.map_err(internal_db)?;
                        }
                        service.outbox.enqueue_event_in_tx(tx.conn(), event, now_ms).await?;
                        tx.on_commit(move || env.wake_outbox());
                        Ok::<_, ApiError>(())
                    }
                })
                .await
                .map(|_| ())
        })
    }
}

#[cfg(test)]
mod tests {
    use vibevalley_protocol::{ActorKind, Cron, CronWhen, CronWhenExpr, Issue};

    use crate::Service;

    #[tokio::test]
    async fn issue_and_cron_optimistic_locking_detects_revision_conflicts() {
        let dir = tempfile::tempdir().unwrap();
        let svc = Service::open(dir.path()).await.unwrap();

        // 1. Issue revision starts at 1, increments on checked write, rejects stale revision.
        let mut issue = Issue::new("iss-rev-1", 1, "Initial title", 1_000);
        svc.issue.put(&issue).await.unwrap();
        let (_, rev1) = svc.issue.get_with_revision("iss-rev-1").await.unwrap().unwrap();
        assert_eq!(rev1, 1);

        issue.title = "Updated title".into();
        let rev2 = svc.issue.put_checked(&issue, rev1).await.unwrap();
        assert_eq!(rev2, 2);

        issue.title = "Stale write".into();
        let err = svc.issue.put_checked(&issue, rev1).await.unwrap_err();
        assert!(err.is_revision_conflict(), "expected revision conflict, got {err}");
        let (stored_issue, current_rev) = svc.issue.get_with_revision("iss-rev-1").await.unwrap().unwrap();
        assert_eq!(current_rev, 2);
        assert_eq!(stored_issue.title, "Updated title");

        // 2. Cron revision starts at 1, increments on checked upsert, rejects stale revision.
        let mut cron = Cron {
            id: "cron-rev-1".into(),
            name: "Daily check".into(),
            text: "ping".into(),
            channel: "general".into(),
            agent: None,
            repo: None,
            when: CronWhen::Cron(CronWhenExpr { expr: "0 * * * *".into() }),
            tz: "UTC".into(),
            enabled: true,
            created: 1_000,
            last_run: None,
            by: ActorKind::User,
            pending: false,
        };
        let crev1 = svc.cron.upsert_checked(&cron, None, None).await.unwrap();
        assert_eq!(crev1, 1);
        let (_, fetched_rev) = svc.cron.get_with_revision("cron-rev-1").await.unwrap().unwrap();
        assert_eq!(fetched_rev, 1);

        cron.enabled = false;
        let crev2 = svc.cron.upsert_checked(&cron, None, Some(crev1)).await.unwrap();
        assert_eq!(crev2, 2);

        cron.enabled = true;
        let cerr = svc.cron.upsert_checked(&cron, None, Some(crev1)).await.unwrap_err();
        assert!(cerr.is_revision_conflict(), "expected cron revision conflict, got {cerr}");
        let (stored_cron, current_crev) = svc.cron.get_with_revision("cron-rev-1").await.unwrap().unwrap();
        assert_eq!(current_crev, 2);
        assert!(!stored_cron.enabled);

        let updated = svc.cron.mutate_cas("cron-rev-1", |c| c.pending = true).await.unwrap().unwrap();
        assert!(updated.pending);
        let (_, crev3) = svc.cron.get_with_revision("cron-rev-1").await.unwrap().unwrap();
        assert_eq!(crev3, 3);

        svc.close().await;
    }
}
