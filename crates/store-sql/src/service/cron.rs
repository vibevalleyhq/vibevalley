//! Dual-backend persistence for scheduled cron rows (`cron`).

use std::sync::Arc;

use sea_orm::sea_query::{Expr, OnConflict};
use sea_orm::{ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, QueryFilter, QueryOrder, QuerySelect, Update};
use vibevalley_core::SliceMask;
use vibevalley_core::events::{OutboxCronDue, OutboxEvent};
use vibevalley_kit::sync::KeyLock;
use vibevalley_protocol::{ApiError, Cron, Millis, NoticeLevel};
use vibevalley_work::cron::{CronBoxFuture, CronHost, DueCron};

use super::{Service, internal_db, with_write_tx};
use crate::db::column::DbJson;
use crate::db::entity::cron;
use crate::db::{Database, DbResult};

fn read(r: cron::Model) -> Cron {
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

async fn list_impl<C: ConnectionTrait>(db: &C) -> DbResult<Vec<Cron>> {
    Ok(cron::Entity::find()
        .order_by_asc(cron::Column::Id)
        .all(db)
        .await?
        .into_iter()
        .map(read)
        .collect())
}

fn cron_active_model(c: &Cron, issue_id: Option<&str>, revision: i64) -> cron::ActiveModel {
    cron::ActiveModel {
        id: Set(c.id.clone()),
        name: Set(c.name.clone()),
        body: Set(c.text.clone()),
        channel_id: Set(c.channel.clone()),
        agent: Set(c.agent.clone()),
        repo: Set(c.repo.clone()),
        issue_id: Set(issue_id.map(str::to_owned)),
        spec: Set(DbJson(c.when.clone())),
        tz: Set(c.tz.clone()),
        enabled: Set(c.enabled),
        created_at: Set(c.created),
        last_run: Set(c.last_run),
        set_by: Set(c.by.into()),
        pending: Set(c.pending),
        revision: Set(revision),
    }
}

async fn upsert_impl<C: ConnectionTrait>(db: &C, c: &Cron, issue_id: Option<&str>) -> DbResult<()> {
    let model = cron_active_model(c, issue_id, 1);
    let on_conflict = OnConflict::column(cron::Column::Id)
        .update_columns([
            cron::Column::Name,
            cron::Column::Body,
            cron::Column::ChannelId,
            cron::Column::Agent,
            cron::Column::Repo,
            cron::Column::IssueId,
            cron::Column::Spec,
            cron::Column::Tz,
            cron::Column::Enabled,
            cron::Column::LastRun,
            cron::Column::SetBy,
            cron::Column::Pending,
        ])
        .value(cron::Column::Revision, Expr::col((cron::Entity, cron::Column::Revision)).add(1))
        .to_owned();
    cron::Entity::insert(model).on_conflict(on_conflict).exec(db).await?;
    Ok(())
}

async fn upsert_checked_impl<C: ConnectionTrait>(db: &C, c: &Cron, issue_id: Option<&str>, expected_revision: Option<i64>) -> DbResult<i64> {
    match expected_revision {
        None => {
            cron::Entity::insert(cron_active_model(c, issue_id, 1)).exec(db).await?;
            Ok(1)
        }
        Some(expected) => {
            let model = cron_active_model(c, issue_id, expected.saturating_add(1));
            super::exec_cas_update::<cron::Entity, _>(db, "cron", cron::Column::Id, cron::Column::Revision, &c.id, expected, model).await
        }
    }
}

async fn set_issue_impl<C: ConnectionTrait>(db: &C, id: &str, issue_id: Option<&str>) -> DbResult<()> {
    if let Some(iid) = issue_id {
        Update::many(cron::Entity)
            .col_expr(cron::Column::IssueId, Expr::value(Option::<String>::None))
            .filter(cron::Column::IssueId.eq(iid))
            .filter(cron::Column::Id.ne(id))
            .exec(db)
            .await?;
    }
    super::update_col_by_id::<cron::Entity, _, _>(db, cron::Column::Id, id, cron::Column::IssueId, issue_id.map(str::to_owned)).await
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
        list_impl(self.db.read_conn()).await
    }

    /// Reads a cron job alongside its optimistic-locking `revision`.
    pub async fn get_with_revision(&self, id: &str) -> DbResult<Option<(Cron, i64)>> {
        let Some(row) = cron::Entity::find_by_id(id.to_owned()).one(self.db.read_conn()).await? else {
            return Ok(None);
        };
        let rev = row.revision;
        Ok(Some((read(row), rev)))
    }

    pub async fn issue_of_cron(&self, cron_id: &str) -> DbResult<Option<String>> {
        let row = cron::Entity::find_by_id(cron_id.to_owned())
            .select_only()
            .column(cron::Column::IssueId)
            .into_tuple::<Option<String>>()
            .one(self.db.read_conn())
            .await?;
        Ok(row.flatten())
    }

    pub async fn cron_of_issue(&self, issue_id: &str) -> DbResult<Option<String>> {
        Ok(cron::Entity::find()
            .select_only()
            .column(cron::Column::Id)
            .filter(cron::Column::IssueId.eq(issue_id))
            .into_tuple::<String>()
            .one(self.db.read_conn())
            .await?)
    }

    pub async fn cron_by_issue_map(&self) -> DbResult<std::collections::HashMap<String, String>> {
        let rows: Vec<(String, Option<String>)> = cron::Entity::find()
            .select_only()
            .columns([cron::Column::Id, cron::Column::IssueId])
            .filter(cron::Column::IssueId.is_not_null())
            .into_tuple()
            .all(self.db.read_conn())
            .await?;
        Ok(rows.into_iter().filter_map(|(cron_id, issue_id)| issue_id.map(|iid| (iid, cron_id))).collect())
    }

    pub async fn upsert(&self, cron: &Cron, issue_id: Option<&str>) -> DbResult<()> {
        upsert_impl(self.db.write_conn(), cron, issue_id).await
    }

    /// Inserts (`expected_revision = None`) or updates (`expected_revision = Some(rev)`) a cron row
    /// with optimistic-locking verification, returning the new revision or [`crate::db::DbError::RevisionConflict`].
    pub async fn upsert_checked(&self, cron: &Cron, issue_id: Option<&str>, expected_revision: Option<i64>) -> DbResult<i64> {
        with_write_tx(&self.db, async |tx| upsert_checked_impl(tx, cron, issue_id, expected_revision).await).await
    }

    /// Mutates a stored cron under sharded per-cron lock with automatic CAS conflict retry.
    pub async fn mutate_cas(&self, id: &str, f: impl FnMut(&mut Cron)) -> DbResult<Option<Cron>> {
        let f_slot = vibevalley_kit::sync::Mutex::new(f);
        super::retry_cas(&self.locks, id.to_owned(), crate::db::DbError::is_revision_conflict, |_| {
            let f_ref = &f_slot;
            async move {
                let Some((mut cron, rev)) = self.get_with_revision(id).await? else {
                    return Ok(None);
                };
                let issue_id = self.issue_of_cron(id).await?;
                (f_ref.lock())(&mut cron);
                self.upsert_checked(&cron, issue_id.as_deref(), Some(rev)).await?;
                Ok(Some(cron))
            }
        })
        .await
    }

    pub async fn set_issue(&self, id: &str, issue_id: Option<&str>) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| set_issue_impl(tx, id, issue_id).await).await
    }

    pub async fn remove(&self, id: &str) -> DbResult<()> {
        super::delete_by_id::<cron::Entity, _>(self.db.write_conn(), id).await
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

    fn list_crons_async(&self) -> CronBoxFuture<'_, Result<Vec<Cron>, ApiError>> {
        Box::pin(async { self.service.cron.list().await.map_err(internal_db) })
    }

    fn get_cron_with_revision_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Result<Option<(Cron, i64)>, ApiError>> {
        Box::pin(async move { self.service.cron.get_with_revision(cron_id).await.map_err(internal_db) })
    }

    fn issue_of_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Option<String>> {
        Box::pin(async move { self.service.cron.issue_of_cron(cron_id).await.ok().flatten() })
    }

    fn cron_of_issue_async<'a>(&'a self, issue_id: &'a str) -> CronBoxFuture<'a, Option<String>> {
        Box::pin(async move { self.service.cron.cron_of_issue(issue_id).await.ok().flatten() })
    }

    fn upsert_cron_checked_async<'a>(
        &'a self,
        cron: &'a Cron,
        issue_id: Option<&'a str>,
        expected_revision: Option<i64>,
    ) -> CronBoxFuture<'a, Result<i64, ApiError>> {
        Box::pin(async move {
            self.service
                .cron
                .upsert_checked(cron, issue_id, expected_revision)
                .await
                .map_err(ApiError::from)
        })
    }

    fn advance_and_enqueue_due_async<'a>(&'a self, cron: &'a Cron, issue_id: Option<&'a str>, due: &'a DueCron) -> CronBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            let service = self.service.clone();
            let env = self.env.clone();
            let now_ms = env.now();
            let cron_owned = cron.clone();
            let issue_owned = issue_id.map(str::to_owned);
            let event = OutboxEvent::CronDue(OutboxCronDue {
                cron: due.cron.clone(),
                words: due.words.clone(),
                prev_last_run: due.prev_last_run,
                at: due.at,
            });
            self.service
                .write_with_hooks(move |tx, hooks| {
                    let service = service.clone();
                    let env = env.clone();
                    let cron_owned = cron_owned.clone();
                    let issue_owned = issue_owned.clone();
                    let event = event.clone();
                    Box::pin(async move {
                        upsert_impl(tx, &cron_owned, issue_owned.as_deref()).await.map_err(internal_db)?;
                        service.outbox.enqueue_event_in_tx(tx, &event, now_ms).await?;
                        hooks.on_commit(move || env.wake_outbox());
                        Ok::<_, ApiError>(())
                    })
                })
                .await
                .map(|_| ())
        })
    }

    fn set_cron_issue_async<'a>(&'a self, cron_id: &'a str, issue_id: Option<&'a str>) -> CronBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.cron.set_issue(cron_id, issue_id).await.map_err(internal_db) })
    }

    fn remove_cron_async<'a>(&'a self, cron_id: &'a str) -> CronBoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.service.cron.remove(cron_id).await.map_err(internal_db) })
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
