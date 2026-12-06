//! Durable unified inbox persistence (`session_inbox`) for session mailbox work
//! and unified retention pruning.

use v_db::{IntoExec, RawQuery, SqlPool, SqlVal, TableQuery, table};

use super::super::MAX_SQL_BIND_PARAMS;
use super::{MailboxEntry, MailboxSource, SessionService};
use crate::db::entity::session_inbox::{self, cols as inbox_cols};
use crate::db::enums::{DbDeliveryRecipientKind, DbInboxSource, DbInboxStatus};
use crate::db::{DbError, DbResult};

/// Default crash-recovery lease duration for claimed `session_inbox` rows (5 minutes).
pub const DEFAULT_MAILBOX_LEASE_MS: i64 = 5 * 60 * 1000;

const MAILBOX_REQUEUE_CHUNK_SIZE: usize = MAX_SQL_BIND_PARAMS - 4;

fn read_mailbox_row(r: session_inbox::Row) -> MailboxEntry {
    MailboxEntry {
        id: r.id,
        session_id: r.recipient_id,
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

fn apply_claimable_filter(q: TableQuery<session_inbox::Row>, at: i64) -> TableQuery<session_inbox::Row> {
    q.where_any(|q| {
        q.where_eq(inbox_cols::status, DbInboxStatus::Pending).where_all(|q| {
            q.where_eq(inbox_cols::status, DbInboxStatus::Claimed)
                .where_any(|q| q.where_null(inbox_cols::locked_until).where_lte(inbox_cols::locked_until, Some(at)))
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
    let db_source = DbInboxSource::from(source);
    let wakes = source != MailboxSource::PassiveContext;
    table(session_inbox::TABLE)
        .upsert(
            &[inbox_cols::idempotency_key.name()],
            |s| {
                s.set(inbox_cols::recipient_kind, DbDeliveryRecipientKind::Session)
                    .set(inbox_cols::recipient_id, session_id)
                    .set(inbox_cols::idempotency_key, idempotency_key)
                    .set(inbox_cols::source, db_source)
                    .set(inbox_cols::channel_id, Option::<String>::None)
                    .set(inbox_cols::source_message_id, source_message_id)
                    .set(inbox_cols::reason, Option::<String>::None)
                    .set(inbox_cols::wakes, wakes)
                    .set(inbox_cols::held_by, Option::<String>::None)
                    .set(inbox_cols::payload, payload)
                    .set(inbox_cols::status, DbInboxStatus::Pending)
                    .set(inbox_cols::result, Option::<String>::None)
                    .set(inbox_cols::created_at, at)
                    .set(inbox_cols::updated_at, at)
                    .set(inbox_cols::locked_until, Option::<i64>::None)
            },
            |spec| spec,
        )
        .exec(db)
        .await?;
    let row = table(session_inbox::TABLE)
        .where_eq(inbox_cols::idempotency_key, idempotency_key)
        .first(db)
        .await?
        .ok_or_else(|| DbError::not_found(format!("inbox entry {idempotency_key} missing")))?;
    Ok(read_mailbox_row(row))
}

async fn transition_mailbox_by_key_impl<'a>(db: impl IntoExec<'a>, idempotency_key: &str, to_status: DbInboxStatus, at: i64) -> DbResult<bool> {
    let affected = table(session_inbox::TABLE)
        .where_eq(inbox_cols::idempotency_key, idempotency_key)
        .where_eq(inbox_cols::status, DbInboxStatus::Pending)
        .update(|s| {
            s.set(inbox_cols::status, to_status)
                .set(inbox_cols::updated_at, at)
                .set(inbox_cols::locked_until, Option::<i64>::None)
        })
        .exec(db)
        .await?;
    Ok(affected > 0)
}

async fn claim_mailbox_by_key_impl<'a>(db: impl IntoExec<'a>, idempotency_key: &str, at: i64, lease_ms: i64) -> DbResult<bool> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let affected = apply_claimable_filter(table(session_inbox::TABLE).where_eq(inbox_cols::idempotency_key, idempotency_key), at)
        .update(|s| {
            s.set(inbox_cols::status, DbInboxStatus::Claimed)
                .set(inbox_cols::updated_at, at)
                .set(inbox_cols::locked_until, Some(locked_until))
        })
        .exec(db)
        .await?;
    Ok(affected > 0)
}

async fn withdraw_mailbox_by_message_impl<'a>(db: impl IntoExec<'a>, message_id: &str, at: i64) -> DbResult<u64> {
    let affected = table(session_inbox::TABLE)
        .where_eq(inbox_cols::source_message_id, Some(message_id))
        .where_ne(inbox_cols::source, DbInboxSource::Channel)
        .where_eq(inbox_cols::status, DbInboxStatus::Pending)
        .update(|s| {
            s.set(inbox_cols::status, DbInboxStatus::Withdrawn)
                .set(inbox_cols::updated_at, at)
                .set(inbox_cols::locked_until, Option::<i64>::None)
        })
        .exec(db)
        .await?;
    Ok(affected)
}

async fn claim_next_mailbox_impl<'a>(db: impl IntoExec<'a>, session_id: &str, at: i64, lease_ms: i64) -> DbResult<Option<MailboxEntry>> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let exec = db.into_exec();
    let mut q = RawQuery::new(exec.backend());
    q.sql("UPDATE \"session_inbox\" SET \"status\" = ")
        .bind(SqlVal::Text(DbInboxStatus::Claimed.as_str().to_owned()))
        .sql(", \"updated_at\" = ")
        .bind(SqlVal::Int(at))
        .sql(", \"locked_until\" = ")
        .bind(SqlVal::Int(locked_until))
        .sql(" WHERE \"id\" IN (SELECT \"id\" FROM \"session_inbox\" WHERE \"recipient_kind\" = ")
        .bind(SqlVal::Text(DbDeliveryRecipientKind::Session.as_str().to_owned()))
        .sql(" AND \"recipient_id\" = ")
        .bind(SqlVal::Text(session_id.to_owned()))
        .sql(" AND \"source\" <> ")
        .bind(SqlVal::Text(DbInboxSource::Channel.as_str().to_owned()))
        .sql(" AND (\"status\" = ")
        .bind(SqlVal::Text(DbInboxStatus::Pending.as_str().to_owned()))
        .sql(" OR (\"status\" = ")
        .bind(SqlVal::Text(DbInboxStatus::Claimed.as_str().to_owned()))
        .sql(" AND (\"locked_until\" IS NULL OR \"locked_until\" <= ")
        .bind(SqlVal::Int(at))
        .sql("))) ORDER BY \"id\" ASC LIMIT 1) AND (\"status\" = ")
        .bind(SqlVal::Text(DbInboxStatus::Pending.as_str().to_owned()))
        .sql(" OR (\"status\" = ")
        .bind(SqlVal::Text(DbInboxStatus::Claimed.as_str().to_owned()))
        .sql(" AND (\"locked_until\" IS NULL OR \"locked_until\" <= ")
        .bind(SqlVal::Int(at))
        .sql("))) RETURNING \"id\", \"recipient_kind\", \"recipient_id\", \"idempotency_key\", \"source\", \"channel_id\", \"source_message_id\", \"reason\", \"wakes\", \"held_by\", \"payload\", \"status\", \"result\", \"created_at\", \"updated_at\", \"locked_until\"");
    let row: Option<session_inbox::Row> = q.fetch_optional(exec).await?;
    Ok(row.map(read_mailbox_row))
}

async fn settle_mailbox_impl<'a>(db: impl IntoExec<'a>, id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> {
    let status = if ok { DbInboxStatus::Done } else { DbInboxStatus::Failed };
    table(session_inbox::TABLE)
        .where_eq(inbox_cols::id, id)
        .update(|s| {
            s.set(inbox_cols::status, status)
                .set(inbox_cols::result, result)
                .set(inbox_cols::updated_at, at)
                .set(inbox_cols::locked_until, Option::<i64>::None)
        })
        .exec(db)
        .await?;
    Ok(())
}

async fn list_mailbox_impl<'a>(db: impl IntoExec<'a>, session_id: &str) -> DbResult<Vec<MailboxEntry>> {
    let rows = table(session_inbox::TABLE)
        .where_eq(inbox_cols::recipient_kind, DbDeliveryRecipientKind::Session)
        .where_eq(inbox_cols::recipient_id, session_id)
        .where_ne(inbox_cols::source, DbInboxSource::Channel)
        .order_asc(inbox_cols::id)
        .get(db)
        .await?;
    Ok(rows.into_iter().map(read_mailbox_row).collect())
}

async fn drain_passive_context_impl<'a>(db: impl IntoExec<'a>, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
    let mut rows = table(session_inbox::TABLE)
        .where_eq(inbox_cols::recipient_kind, DbDeliveryRecipientKind::Session)
        .where_eq(inbox_cols::recipient_id, session_id)
        .where_eq(inbox_cols::source, DbInboxSource::PassiveContext)
        .where_eq(inbox_cols::status, DbInboxStatus::Pending)
        .update(|s| s.set(inbox_cols::status, DbInboxStatus::Done).set(inbox_cols::updated_at, at))
        .returning_all(db)
        .await?;
    rows.sort_by_key(|r| r.id);
    Ok(rows.into_iter().map(read_mailbox_row).collect())
}

fn reset_to_pending(s: v_db::RowSetter, at: i64) -> v_db::RowSetter {
    s.set(inbox_cols::status, DbInboxStatus::Pending)
        .set(inbox_cols::updated_at, at)
        .set(inbox_cols::locked_until, Option::<i64>::None)
}

impl SessionService {
    crate::service::db_delegate! {
        pub write fn enqueue_mailbox(session_id: &str, idempotency_key: &str, source: MailboxSource, source_message_id: Option<&str>, payload: &str, at: i64) -> DbResult<MailboxEntry> => enqueue_mailbox_impl;
        pub write fn withdraw_mailbox_by_message(message_id: &str, at: i64) -> DbResult<u64> => withdraw_mailbox_by_message_impl;
        pub write fn settle_mailbox(id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> => settle_mailbox_impl;
        pub read fn list_mailbox(session_id: &str) -> DbResult<Vec<MailboxEntry>> => list_mailbox_impl;
        pub write fn drain_passive_context(session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> => drain_passive_context_impl;
    }

    pub async fn withdraw_mailbox(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        transition_mailbox_by_key_impl(self.db.write_pool(), idempotency_key, DbInboxStatus::Withdrawn, at).await
    }

    pub async fn claim_next_mailbox(&self, session_id: &str, at: i64) -> DbResult<Option<MailboxEntry>> {
        claim_next_mailbox_impl(self.db.write_pool(), session_id, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn claim_mailbox_by_key(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        claim_mailbox_by_key_impl(self.db.write_pool(), idempotency_key, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn has_pending_issue_comments(&self, session_id: &str) -> DbResult<bool> {
        let exists = table(session_inbox::TABLE)
            .where_eq(inbox_cols::recipient_kind, DbDeliveryRecipientKind::Session)
            .where_eq(inbox_cols::recipient_id, session_id)
            .where_eq(inbox_cols::source, DbInboxSource::IssueComment)
            .where_eq(inbox_cols::status, DbInboxStatus::Pending)
            .exists(self.db.read_pool())
            .await?;
        Ok(exists)
    }

    pub async fn claim_pending_issue_comments(&self, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
        let locked_until = at.saturating_add(DEFAULT_MAILBOX_LEASE_MS);
        let rows = apply_claimable_filter(
            table(session_inbox::TABLE)
                .where_eq(inbox_cols::recipient_kind, DbDeliveryRecipientKind::Session)
                .where_eq(inbox_cols::recipient_id, session_id)
                .where_eq(inbox_cols::source, DbInboxSource::IssueComment),
            at,
        )
        .update(|s| {
            s.set(inbox_cols::status, DbInboxStatus::Claimed)
                .set(inbox_cols::updated_at, at)
                .set(inbox_cols::locked_until, Some(locked_until))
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
            table(session_inbox::TABLE)
                .where_in(inbox_cols::id, chunk.iter().copied())
                .where_eq(inbox_cols::status, DbInboxStatus::Claimed)
                .update(|s| reset_to_pending(s, at))
                .exec(self.db.write_pool())
                .await?;
        }
        Ok(())
    }

    pub async fn recover_claimed_mailboxes(&self, at: i64) -> DbResult<u64> {
        Ok(table(session_inbox::TABLE)
            .where_eq(inbox_cols::status, DbInboxStatus::Claimed)
            .update(|s| reset_to_pending(s, at))
            .exec(self.db.write_pool())
            .await?)
    }

    /// Deletes up to `limit` settled (`status NOT IN ('pending', 'claimed')`) `session_inbox`
    /// rows (covering both channel deliveries and session mailbox entries) with `updated_at < before_ms`.
    pub async fn prune_settled_inbox_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        if limit == 0 {
            return Ok(0);
        }
        let limit_i64 = i64::try_from(limit).unwrap_or(i64::MAX);
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                let mut q = RawQuery::new(tx.conn().backend());
                // Literal `NOT IN ('pending', 'claimed')` + `ORDER BY updated_at ASC, id ASC` matches `session_inbox_settled_prune`.
                q.sql(
                    "SELECT \"id\" FROM \"session_inbox\" \
                     WHERE \"status\" NOT IN ('pending', 'claimed') AND \"updated_at\" < ",
                )
                .bind(SqlVal::Int(before_ms))
                .sql(" ORDER BY \"updated_at\" ASC, \"id\" ASC LIMIT ")
                .bind(SqlVal::Int(limit_i64));
                let rows = q.query_all(&mut *guard).await?;
                let mut ids = Vec::with_capacity(rows.len());
                for row in rows {
                    ids.push(row.get_index::<i64>(0)?);
                }
                super::super::delete_by_ids_chunked(&mut *guard, session_inbox::TABLE, inbox_cols::id, &ids).await
            })
            .await
    }
}
