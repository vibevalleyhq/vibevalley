//! Dual-backend persistence for tracked pull requests (`pull`).

use std::collections::HashMap;
use std::sync::Arc;

use v_db::{IntoExec, Json, table};
use vibevalley_protocol::{PublishPlatform, PullRequest, PullRequestState};

use crate::db::entity::pull;
pub use crate::db::entity::pull::KnownPullEvent;
use crate::db::enums::{DbPublishPlatform, DbPullRequestState};
use crate::db::{Database, DbError, DbResult};

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PullRecord {
    pub id: String,
    pub platform: PublishPlatform,
    pub repo: String,
    pub number: i64,
    pub url: String,
    pub branch: String,
    pub base: String,
    pub state: PullRequestState,
    pub issue_id: Option<String>,
    pub check_fingerprint: String,
    pub check_revision: i64,
    pub created_at: i64,
    pub updated_at: i64,
}

#[derive(Debug, Clone)]
pub struct UpsertPullInput {
    pub platform: PublishPlatform,
    pub repo: String,
    pub number: i64,
    pub url: String,
    pub branch: String,
    pub base: String,
    pub state: PullRequestState,
    pub issue_id: Option<String>,
    pub at: i64,
}

fn read_pull(r: pull::Row) -> PullRecord {
    PullRecord {
        id: r.id,
        platform: r.platform.into(),
        repo: r.repo,
        number: r.number,
        url: r.url,
        branch: r.branch,
        base: r.base,
        state: r.state.into(),
        issue_id: r.issue_id,
        check_fingerprint: r.check_fingerprint,
        check_revision: r.check_revision,
        created_at: r.created_at,
        updated_at: r.updated_at,
    }
}

/// Ranking rule choosing the primary pull request for an issue (Open > newest > highest number).
pub fn prefers_pull_for_issue(candidate: &PullRecord, current: &PullRecord) -> bool {
    let cand_open = candidate.state == PullRequestState::Open;
    let curr_open = current.state == PullRequestState::Open;
    if cand_open != curr_open {
        return cand_open;
    }
    if candidate.updated_at != current.updated_at {
        return candidate.updated_at > current.updated_at;
    }
    candidate.number >= current.number
}

pub fn pull_record_to_summary(row: &PullRecord) -> PullRequest {
    PullRequest {
        url: row.url.clone(),
        number: row.number,
        state: row.state,
    }
}

async fn upsert_impl<'a>(db: impl IntoExec<'a>, input: UpsertPullInput) -> DbResult<PullRecord> {
    use pull::cols as c;
    let clear_events = input.state != PullRequestState::Open;
    let saved = table(pull::TABLE)
        .upsert(
            &[c::repo.name(), c::number.name()],
            |s| {
                s.set(c::id, uuid::Uuid::now_v7().to_string())
                    .set(c::platform, DbPublishPlatform::from(input.platform))
                    .set(c::repo, input.repo)
                    .set(c::number, input.number)
                    .set(c::url, input.url)
                    .set(c::branch, input.branch)
                    .set(c::base, input.base)
                    .set(c::state, DbPullRequestState::from(input.state))
                    .set(c::issue_id, input.issue_id)
                    .set(c::check_fingerprint, "")
                    .set(c::check_revision, 0i64)
                    .set(c::known_events, Json(Vec::<KnownPullEvent>::new()))
                    .set(c::created_at, input.at)
                    .set(c::updated_at, input.at)
            },
            |u| {
                let u = u
                    .update_cols(&[
                        c::platform.name(),
                        c::url.name(),
                        c::branch.name(),
                        c::base.name(),
                        c::state.name(),
                        c::updated_at.name(),
                    ])
                    .set_raw(c::issue_id, "COALESCE(EXCLUDED.\"issue_id\", \"pull\".\"issue_id\")");
                if clear_events {
                    u.set_val(c::known_events, Json(Vec::<KnownPullEvent>::new()))
                } else {
                    u
                }
            },
        )
        .returning_one(db)
        .await?;
    Ok(read_pull(saved))
}

async fn set_state_impl<'a>(db: impl IntoExec<'a>, id: &str, state: PullRequestState, at: i64) -> DbResult<PullRecord> {
    use pull::cols as c;
    let saved = table(pull::TABLE)
        .where_eq(c::id, id)
        .update(|s| {
            s.set(c::state, DbPullRequestState::from(state))
                .set(c::updated_at, at)
                .when(state != PullRequestState::Open, |s| s.set(c::known_events, Json(Vec::<KnownPullEvent>::new())))
        })
        .returning_one(db)
        .await?
        .ok_or_else(|| DbError::not_found(format!("pull {id} not found")))?;
    Ok(read_pull(saved))
}

async fn observe_checks_impl<'a>(db: impl IntoExec<'a>, id: &str, fingerprint: &str, revision: i64, at: i64) -> DbResult<PullRecord> {
    use pull::cols as c;
    let saved = table(pull::TABLE)
        .where_eq(c::id, id)
        .update(|s| s.set(c::check_fingerprint, fingerprint).set(c::check_revision, revision).set(c::updated_at, at))
        .returning_one(db)
        .await?
        .ok_or_else(|| DbError::not_found(format!("pull {id} not found")))?;
    Ok(read_pull(saved))
}

#[derive(Clone)]
pub struct PullService {
    db: Arc<Database>,
}

impl PullService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    crate::service::db_delegate! {
        pub write fn upsert(input: UpsertPullInput) -> DbResult<PullRecord> => upsert_impl;
        pub write fn set_state(id: &str, state: PullRequestState, at: i64) -> DbResult<PullRecord> => set_state_impl;
        pub write fn observe_checks(id: &str, fingerprint: &str, revision: i64, at: i64) -> DbResult<PullRecord> => observe_checks_impl;
    }

    pub async fn find(&self, repo: &str, number: i64) -> DbResult<Option<PullRecord>> {
        use pull::cols as c;
        Ok(table(pull::TABLE)
            .where_eq(c::repo, repo)
            .where_eq(c::number, number)
            .first(self.db.read_pool())
            .await?
            .map(read_pull))
    }

    pub async fn open(&self) -> DbResult<Vec<PullRecord>> {
        use pull::cols as c;
        Ok(table(pull::TABLE)
            .where_eq(c::state, DbPullRequestState::Open)
            .order_asc(c::created_at)
            .order_asc(c::id)
            .get(self.db.read_pool())
            .await?
            .into_iter()
            .map(read_pull)
            .collect())
    }

    pub async fn for_issue(&self, issue_id: &str) -> DbResult<Option<PullRequest>> {
        let rows: Vec<PullRecord> = table(pull::TABLE)
            .where_eq(pull::cols::issue_id, Some(issue_id))
            .get(self.db.read_pool())
            .await?
            .into_iter()
            .map(read_pull)
            .collect();
        let mut best: Option<&PullRecord> = None;
        for row in &rows {
            if best.is_none_or(|curr| prefers_pull_for_issue(row, curr)) {
                best = Some(row);
            }
        }
        Ok(best.map(pull_record_to_summary))
    }

    pub async fn by_issue_map(&self, issue_ids: &[String]) -> DbResult<HashMap<String, PullRequest>> {
        let mut best: HashMap<String, PullRecord> = HashMap::new();
        let rows = super::query_chunked(issue_ids, |chunk| async move {
            Ok(table(pull::TABLE)
                .where_in(pull::cols::issue_id, chunk.into_iter().map(Some))
                .get(self.db.read_pool())
                .await?)
        })
        .await?;
        for model in rows {
            let row = read_pull(model);
            let Some(issue_id) = row.issue_id.as_deref() else {
                continue;
            };
            match best.get(issue_id) {
                Some(curr) if !prefers_pull_for_issue(&row, curr) => {}
                _ => {
                    best.insert(issue_id.to_owned(), row);
                }
            }
        }
        Ok(best.into_iter().map(|(id, row)| (id, pull_record_to_summary(&row))).collect())
    }

    pub async fn list(&self) -> DbResult<Vec<PullRecord>> {
        use pull::cols as c;
        Ok(table(pull::TABLE)
            .order_asc(c::created_at)
            .order_asc(c::id)
            .get(self.db.read_pool())
            .await?
            .into_iter()
            .map(read_pull)
            .collect())
    }

    pub async fn known_events(&self, pull_id: &str) -> DbResult<Vec<KnownPullEvent>> {
        use pull::cols as c;
        let Some(events) = table(pull::TABLE).where_eq(c::id, pull_id).value(c::known_events, self.db.read_pool()).await? else {
            return Ok(Vec::new());
        };
        Ok(events.into_inner())
    }

    pub async fn keep_event(&self, pull_id: &str, key: &str, bot_round_key: Option<&str>, bot_round: Option<i64>) -> DbResult<()> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                use pull::cols as c;
                let mut guard = tx.conn().lock().await;
                let Some(events_col) = table(pull::TABLE).where_eq(c::id, pull_id).value(c::known_events, &mut *guard).await? else {
                    return Ok(());
                };
                let mut events = events_col.into_inner();
                if events.iter().any(|e| e.key == key) {
                    return Ok(());
                }
                events.push(KnownPullEvent {
                    key: key.to_owned(),
                    bot_round_key: bot_round_key.map(str::to_owned),
                    bot_round,
                });
                table(pull::TABLE)
                    .where_eq(c::id, pull_id)
                    .update(|s| s.set(c::known_events, Json(events)))
                    .exec(&mut *guard)
                    .await?;
                Ok(())
            })
            .await
    }
}
