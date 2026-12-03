//! Durable delivery mailbox persistence (`session_mailbox`).

use vibevalley_kit::db::{IntoExec, RawQuery, SqlPool, SqlVal, TableQuery, table};

use super::super::MAX_SQL_BIND_PARAMS;
use super::{MailboxEntry, MailboxSource, SessionService};
use crate::db::entity::session_mailbox;
use crate::db::enums::{DbMailboxSource, DbMailboxStatus};
use crate::db::{DbError, DbResult};

/// Default crash-recovery lease duration for claimed `session_mailbox` rows (5 minutes).
pub const DEFAULT_MAILBOX_LEASE_MS: i64 = 5 * 60 * 1000;

const MAILBOX_REQUEUE_CHUNK_SIZE: usize = MAX_SQL_BIND_PARAMS - 4;

fn read_mailbox_row(r: session_mailbox::Row) -> MailboxEntry {
    MailboxEntry {
        id: r.id,
        session_id: r.session_id,
        idempotency_key: r.idempotency_key,
        source: r.source.into(),
        source_message_id: r.source_message_id,
        payload: r.payload,
        status: r.status.into(),
        created_at: r.created_at,
        updated_at: r.updated_at,
        result: r.result,
    }
}

fn apply_claimable_filter(q: TableQuery<session_mailbox::Row>, at: i64) -> TableQuery<session_mailbox::Row> {
    q.where_any(|q| {
        q.where_eq(session_mailbox::cols::status, DbMailboxStatus::Pending).where_all(|q| {
            q.where_eq(session_mailbox::cols::status, DbMailboxStatus::Claimed).where_any(|q| {
                q.where_null(session_mailbox::cols::locked_until)
                    .where_lte(session_mailbox::cols::locked_until, Some(at))
            })
        })
    })
}

async fn enqueue_mailbox_impl(
    db: &SqlPool,
    session_id: &str,
    idempotency_key: &str,
    source: MailboxSource,
    source_message_id: Option<&str>,
    payload: &str,
    at: i64,
) -> DbResult<MailboxEntry> {
    table(session_mailbox::TABLE)
        .upsert(
            &[session_mailbox::cols::idempotency_key.name()],
            |s| {
                s.set(session_mailbox::cols::session_id, session_id)
                    .set(session_mailbox::cols::idempotency_key, idempotency_key)
                    .set(session_mailbox::cols::source, DbMailboxSource::from(source))
                    .set(session_mailbox::cols::source_message_id, source_message_id)
                    .set(session_mailbox::cols::payload, payload)
                    .set(session_mailbox::cols::status, DbMailboxStatus::Pending)
                    .set(session_mailbox::cols::created_at, at)
                    .set(session_mailbox::cols::updated_at, at)
                    .set(session_mailbox::cols::result, Option::<String>::None)
                    .set(session_mailbox::cols::locked_until, Option::<i64>::None)
            },
            |spec| spec,
        )
        .exec(db)
        .await?;
    let row = table(session_mailbox::TABLE)
        .where_eq(session_mailbox::cols::idempotency_key, idempotency_key)
        .first(db)
        .await?
        .ok_or_else(|| DbError::not_found(format!("mailbox entry {idempotency_key} missing")))?;
    Ok(read_mailbox_row(row))
}

async fn transition_mailbox_by_key_impl<'a>(db: impl IntoExec<'a>, idempotency_key: &str, to_status: DbMailboxStatus, at: i64) -> DbResult<bool> {
    let affected = table(session_mailbox::TABLE)
        .where_eq(session_mailbox::cols::idempotency_key, idempotency_key)
        .where_eq(session_mailbox::cols::status, DbMailboxStatus::Pending)
        .update(|s| {
            s.set(session_mailbox::cols::status, to_status)
                .set(session_mailbox::cols::updated_at, at)
                .set(session_mailbox::cols::locked_until, Option::<i64>::None)
        })
        .exec(db)
        .await?;
    Ok(affected > 0)
}

async fn claim_mailbox_by_key_impl<'a>(db: impl IntoExec<'a>, idempotency_key: &str, at: i64, lease_ms: i64) -> DbResult<bool> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let affected = apply_claimable_filter(
        table(session_mailbox::TABLE).where_eq(session_mailbox::cols::idempotency_key, idempotency_key),
        at,
    )
    .update(|s| {
        s.set(session_mailbox::cols::status, DbMailboxStatus::Claimed)
            .set(session_mailbox::cols::updated_at, at)
            .set(session_mailbox::cols::locked_until, Some(locked_until))
    })
    .exec(db)
    .await?;
    Ok(affected > 0)
}

async fn withdraw_mailbox_by_message_impl<'a>(db: impl IntoExec<'a>, message_id: &str, at: i64) -> DbResult<u64> {
    let affected = table(session_mailbox::TABLE)
        .where_eq(session_mailbox::cols::source_message_id, Some(message_id))
        .where_eq(session_mailbox::cols::status, DbMailboxStatus::Pending)
        .update(|s| {
            s.set(session_mailbox::cols::status, DbMailboxStatus::Withdrawn)
                .set(session_mailbox::cols::updated_at, at)
                .set(session_mailbox::cols::locked_until, Option::<i64>::None)
        })
        .exec(db)
        .await?;
    Ok(affected)
}

async fn claim_next_mailbox_impl<'a>(db: impl IntoExec<'a>, session_id: &str, at: i64, lease_ms: i64) -> DbResult<Option<MailboxEntry>> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let exec = db.into_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql("UPDATE \"session_mailbox\" SET \"status\" = ")
        .bind(SqlVal::Text(DbMailboxStatus::Claimed.as_str().to_owned()))
        .sql(", \"updated_at\" = ")
        .bind(SqlVal::Int(at))
        .sql(", \"locked_until\" = ")
        .bind(SqlVal::Int(locked_until))
        .sql(" WHERE \"id\" IN (SELECT \"id\" FROM \"session_mailbox\" WHERE \"session_id\" = ")
        .bind(SqlVal::Text(session_id.to_owned()))
        .sql(" AND (\"status\" = ")
        .bind(SqlVal::Text(DbMailboxStatus::Pending.as_str().to_owned()))
        .sql(" OR (\"status\" = ")
        .bind(SqlVal::Text(DbMailboxStatus::Claimed.as_str().to_owned()))
        .sql(" AND (\"locked_until\" IS NULL OR \"locked_until\" <= ")
        .bind(SqlVal::Int(at))
        .sql("))) ORDER BY \"id\" ASC LIMIT 1) AND (\"status\" = ")
        .bind(SqlVal::Text(DbMailboxStatus::Pending.as_str().to_owned()))
        .sql(" OR (\"status\" = ")
        .bind(SqlVal::Text(DbMailboxStatus::Claimed.as_str().to_owned()))
        .sql(" AND (\"locked_until\" IS NULL OR \"locked_until\" <= ")
        .bind(SqlVal::Int(at))
        .sql("))) RETURNING \"id\", \"session_id\", \"idempotency_key\", \"source\", \"source_message_id\", \"payload\", \"status\", \"created_at\", \"updated_at\", \"result\", \"locked_until\"");
    let row: Option<session_mailbox::Row> = q.fetch_optional(exec).await?;
    Ok(row.map(read_mailbox_row))
}

async fn settle_mailbox_impl<'a>(db: impl IntoExec<'a>, id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> {
    let status = if ok { DbMailboxStatus::Done } else { DbMailboxStatus::Failed };
    table(session_mailbox::TABLE)
        .where_eq(session_mailbox::cols::id, id)
        .update(|s| {
            s.set(session_mailbox::cols::status, status)
                .set(session_mailbox::cols::result, result)
                .set(session_mailbox::cols::updated_at, at)
                .set(session_mailbox::cols::locked_until, Option::<i64>::None)
        })
        .exec(db)
        .await?;
    Ok(())
}

async fn list_mailbox_impl<'a>(db: impl IntoExec<'a>, session_id: &str) -> DbResult<Vec<MailboxEntry>> {
    let rows = table(session_mailbox::TABLE)
        .where_eq(session_mailbox::cols::session_id, session_id)
        .order_asc(session_mailbox::cols::id)
        .get(db)
        .await?;
    Ok(rows.into_iter().map(read_mailbox_row).collect())
}

async fn drain_passive_context_impl<'a>(db: impl IntoExec<'a>, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
    let mut rows = table(session_mailbox::TABLE)
        .where_eq(session_mailbox::cols::session_id, session_id)
        .where_eq(session_mailbox::cols::source, DbMailboxSource::PassiveContext)
        .where_eq(session_mailbox::cols::status, DbMailboxStatus::Pending)
        .update(|s| {
            s.set(session_mailbox::cols::status, DbMailboxStatus::Done)
                .set(session_mailbox::cols::updated_at, at)
        })
        .returning_all(db)
        .await?;
    rows.sort_by_key(|r| r.id);
    Ok(rows.into_iter().map(read_mailbox_row).collect())
}

impl SessionService {
    #[allow(clippy::too_many_arguments)]
    pub async fn enqueue_mailbox(
        &self,
        session_id: &str,
        idempotency_key: &str,
        source: MailboxSource,
        source_message_id: Option<&str>,
        payload: &str,
        at: i64,
    ) -> DbResult<MailboxEntry> {
        enqueue_mailbox_impl(self.db.write_pool(), session_id, idempotency_key, source, source_message_id, payload, at).await
    }

    pub async fn withdraw_mailbox(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        transition_mailbox_by_key_impl(self.db.write_pool(), idempotency_key, DbMailboxStatus::Withdrawn, at).await
    }

    pub async fn withdraw_mailbox_by_message(&self, message_id: &str, at: i64) -> DbResult<u64> {
        withdraw_mailbox_by_message_impl(self.db.write_pool(), message_id, at).await
    }

    pub async fn claim_next_mailbox(&self, session_id: &str, at: i64) -> DbResult<Option<MailboxEntry>> {
        claim_next_mailbox_impl(self.db.write_pool(), session_id, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn claim_mailbox_by_key(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        claim_mailbox_by_key_impl(self.db.write_pool(), idempotency_key, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn settle_mailbox(&self, id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> {
        settle_mailbox_impl(self.db.write_pool(), id, ok, result, at).await
    }

    pub async fn list_mailbox(&self, session_id: &str) -> DbResult<Vec<MailboxEntry>> {
        list_mailbox_impl(self.db.read_pool(), session_id).await
    }

    pub async fn drain_passive_context(&self, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
        drain_passive_context_impl(self.db.write_pool(), session_id, at).await
    }

    pub async fn has_pending_issue_comments(&self, session_id: &str) -> DbResult<bool> {
        let exists = table(session_mailbox::TABLE)
            .where_eq(session_mailbox::cols::session_id, session_id)
            .where_eq(session_mailbox::cols::source, DbMailboxSource::IssueComment)
            .where_eq(session_mailbox::cols::status, DbMailboxStatus::Pending)
            .exists(self.db.read_pool())
            .await?;
        Ok(exists)
    }

    pub async fn claim_pending_issue_comments(&self, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
        let locked_until = at.saturating_add(DEFAULT_MAILBOX_LEASE_MS);
        let rows = apply_claimable_filter(
            table(session_mailbox::TABLE)
                .where_eq(session_mailbox::cols::session_id, session_id)
                .where_eq(session_mailbox::cols::source, DbMailboxSource::IssueComment),
            at,
        )
        .update(|s| {
            s.set(session_mailbox::cols::status, DbMailboxStatus::Claimed)
                .set(session_mailbox::cols::updated_at, at)
                .set(session_mailbox::cols::locked_until, Some(locked_until))
        })
        .returning_all(self.db.write_pool())
        .await?;
        let mut entries: Vec<MailboxEntry> = rows.into_iter().map(read_mailbox_row).collect();
        entries.sort_by_key(|e| e.id);
        Ok(entries)
    }

    pub async fn requeue_claimed_mailboxes(&self, ids: &[i64], at: i64) -> DbResult<()> {
        if ids.is_empty() {
            return Ok(());
        }
        for chunk in ids.chunks(MAILBOX_REQUEUE_CHUNK_SIZE) {
            table(session_mailbox::TABLE)
                .where_in(session_mailbox::cols::id, chunk.iter().copied())
                .where_eq(session_mailbox::cols::status, DbMailboxStatus::Claimed)
                .update(|s| {
                    s.set(session_mailbox::cols::status, DbMailboxStatus::Pending)
                        .set(session_mailbox::cols::updated_at, at)
                        .set(session_mailbox::cols::locked_until, Option::<i64>::None)
                })
                .exec(self.db.write_pool())
                .await?;
        }
        Ok(())
    }

    pub async fn recover_claimed_mailboxes(&self, at: i64) -> DbResult<u64> {
        let affected = table(session_mailbox::TABLE)
            .where_eq(session_mailbox::cols::status, DbMailboxStatus::Claimed)
            .update(|s| {
                s.set(session_mailbox::cols::status, DbMailboxStatus::Pending)
                    .set(session_mailbox::cols::updated_at, at)
                    .set(session_mailbox::cols::locked_until, Option::<i64>::None)
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(affected)
    }

    pub async fn reclaim_expired_mailboxes(&self, at: i64) -> DbResult<u64> {
        let affected = table(session_mailbox::TABLE)
            .where_eq(session_mailbox::cols::status, DbMailboxStatus::Claimed)
            .where_any(|q| {
                q.where_null(session_mailbox::cols::locked_until)
                    .where_lte(session_mailbox::cols::locked_until, Some(at))
            })
            .update(|s| {
                s.set(session_mailbox::cols::status, DbMailboxStatus::Pending)
                    .set(session_mailbox::cols::updated_at, at)
                    .set(session_mailbox::cols::locked_until, Option::<i64>::None)
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(affected)
    }

    pub async fn prune_settled_mailbox_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        super::super::prune_by_cutoff_batch(&self.db, session_mailbox::TABLE, session_mailbox::cols::id, limit, |q| {
            q.where_not(|q| q.where_in(session_mailbox::cols::status, [DbMailboxStatus::Pending, DbMailboxStatus::Claimed]))
                .where_lt(session_mailbox::cols::updated_at, before_ms)
        })
        .await
    }
}
