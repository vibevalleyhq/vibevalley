//! Dual-backend persistence for scheduled cron rows (`cron`).

use std::sync::Arc;

use sea_orm::sea_query::{Expr, OnConflict};
use sea_orm::{ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, ExprTrait, QueryFilter, QueryOrder, QuerySelect, Update};
use vibevalley_protocol::Cron;

use super::with_write_tx;
use crate::db::column::DbJson;
use crate::db::entity::cron;
use crate::db::{Database, DbError, DbResult};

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

async fn upsert_impl<C: ConnectionTrait>(db: &C, c: &Cron, issue_id: Option<&str>) -> DbResult<()> {
    let model = cron::ActiveModel {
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
        revision: Set(1),
    };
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
            let model = cron::ActiveModel {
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
                revision: Set(1),
            };
            cron::Entity::insert(model).exec(db).await?;
            Ok(1)
        }
        Some(expected) => {
            let next_rev = expected.saturating_add(1);
            let model = cron::ActiveModel {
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
                revision: Set(next_rev),
            };
            let res = cron::Entity::update_many()
                .set(model)
                .filter(cron::Column::Id.eq(&c.id))
                .filter(cron::Column::Revision.eq(expected))
                .exec(db)
                .await?;
            if res.rows_affected == 0 {
                let actual: Option<i64> = cron::Entity::find_by_id(c.id.clone())
                    .select_only()
                    .column(cron::Column::Revision)
                    .into_tuple()
                    .one(db)
                    .await?;
                return Err(DbError::RevisionConflict {
                    entity: "cron",
                    id: c.id.clone(),
                    expected,
                    actual,
                });
            }
            Ok(next_rev)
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
}

impl CronService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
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

    pub async fn upsert_in_tx(&self, tx: &crate::db::Tx, cron: &Cron, issue_id: Option<&str>) -> DbResult<()> {
        upsert_impl(tx, cron, issue_id).await
    }

    /// Inserts (`expected_revision = None`) or updates (`expected_revision = Some(rev)`) a cron row
    /// with optimistic-locking verification, returning the new revision or [`DbError::RevisionConflict`].
    pub async fn upsert_checked(&self, cron: &Cron, issue_id: Option<&str>, expected_revision: Option<i64>) -> DbResult<i64> {
        with_write_tx(&self.db, async |tx| upsert_checked_impl(tx, cron, issue_id, expected_revision).await).await
    }

    pub async fn set_issue(&self, id: &str, issue_id: Option<&str>) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| set_issue_impl(tx, id, issue_id).await).await
    }

    pub async fn remove(&self, id: &str) -> DbResult<()> {
        super::delete_by_id::<cron::Entity, _>(self.db.write_conn(), id).await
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

        svc.close().await;
    }
}
