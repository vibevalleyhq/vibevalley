//! Durable delivery mailbox persistence (`session_mailbox`).

use sea_orm::sea_query::{Condition, Expr, Order, Query};
use sea_orm::{ActiveValue::Set, ColumnTrait, ConnectionTrait, EntityTrait, PaginatorTrait, QueryFilter, QueryOrder, QuerySelect, Update};

use super::super::{MAX_SQL_BIND_PARAMS, with_write_tx};
use super::{MailboxEntry, MailboxSource, SessionService};
use crate::db::entity::session_mailbox;
use crate::db::enums::{DbMailboxSource, DbMailboxStatus};
use crate::db::{DbError, DbResult};

/// Default crash-recovery lease duration for claimed `session_mailbox` rows (5 minutes).
pub const DEFAULT_MAILBOX_LEASE_MS: i64 = 5 * 60 * 1000;

fn read_mailbox_row(r: session_mailbox::Model) -> MailboxEntry {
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

fn mailbox_claimable_condition(at: i64) -> Condition {
    Condition::any().add(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending)).add(
        Condition::all().add(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed)).add(
            Condition::any()
                .add(session_mailbox::Column::LockedUntil.is_null())
                .add(session_mailbox::Column::LockedUntil.lte(at)),
        ),
    )
}

async fn enqueue_mailbox_impl<C: ConnectionTrait>(
    db: &C,
    session_id: &str,
    idempotency_key: &str,
    source: MailboxSource,
    source_message_id: Option<&str>,
    payload: &str,
    at: i64,
) -> DbResult<MailboxEntry> {
    let model = session_mailbox::ActiveModel {
        session_id: Set(session_id.to_owned()),
        idempotency_key: Set(idempotency_key.to_owned()),
        source: Set(source.into()),
        source_message_id: Set(source_message_id.map(str::to_owned)),
        payload: Set(payload.to_owned()),
        status: Set(DbMailboxStatus::Pending),
        created_at: Set(at),
        updated_at: Set(at),
        result: Set(None),
        locked_until: Set(None),
        ..Default::default()
    };
    session_mailbox::Entity::insert(model)
        .on_conflict_do_nothing_on([session_mailbox::Column::IdempotencyKey])
        .exec(db)
        .await?;
    let row = session_mailbox::Entity::find()
        .filter(session_mailbox::Column::IdempotencyKey.eq(idempotency_key))
        .one(db)
        .await?
        .ok_or_else(|| DbError::not_found(format!("mailbox entry {idempotency_key} missing")))?;
    Ok(read_mailbox_row(row))
}

async fn transition_mailbox_by_key_impl<C: ConnectionTrait>(db: &C, idempotency_key: &str, to_status: DbMailboxStatus, at: i64) -> DbResult<bool> {
    let res = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(to_status))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
        .filter(session_mailbox::Column::IdempotencyKey.eq(idempotency_key))
        .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
        .exec(db)
        .await?;
    Ok(res.rows_affected > 0)
}

async fn claim_mailbox_by_key_impl<C: ConnectionTrait>(db: &C, idempotency_key: &str, at: i64, lease_ms: i64) -> DbResult<bool> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let res = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Claimed))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Some(locked_until)))
        .filter(session_mailbox::Column::IdempotencyKey.eq(idempotency_key))
        .filter(mailbox_claimable_condition(at))
        .exec(db)
        .await?;
    Ok(res.rows_affected > 0)
}

async fn withdraw_mailbox_by_message_impl<C: ConnectionTrait>(db: &C, message_id: &str, at: i64) -> DbResult<u64> {
    let res = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Withdrawn))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
        .filter(session_mailbox::Column::SourceMessageId.eq(message_id))
        .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
        .exec(db)
        .await?;
    Ok(res.rows_affected)
}

async fn claim_next_mailbox_impl<C: ConnectionTrait>(db: &C, session_id: &str, at: i64, lease_ms: i64) -> DbResult<Option<MailboxEntry>> {
    let locked_until = at.saturating_add(Ord::max(lease_ms, 0));
    let next_id_subquery = Query::select()
        .column(session_mailbox::Column::Id)
        .from(session_mailbox::Entity)
        .and_where(session_mailbox::Column::SessionId.eq(session_id))
        .cond_where(mailbox_claimable_condition(at))
        .order_by(session_mailbox::Column::Id, Order::Asc)
        .limit(1)
        .to_owned();
    let rows = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Claimed))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Some(locked_until)))
        .filter(session_mailbox::Column::Id.in_subquery(next_id_subquery))
        .filter(mailbox_claimable_condition(at))
        .exec_with_returning(db)
        .await?;
    Ok(rows.into_iter().next().map(read_mailbox_row))
}

async fn settle_mailbox_impl<C: ConnectionTrait>(db: &C, id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> {
    let status = if ok { DbMailboxStatus::Done } else { DbMailboxStatus::Failed };
    Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(status))
        .col_expr(session_mailbox::Column::Result, Expr::value(result.map(str::to_owned)))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
        .filter(session_mailbox::Column::Id.eq(id))
        .exec(db)
        .await?;
    Ok(())
}

async fn list_mailbox_impl<C: ConnectionTrait>(db: &C, session_id: &str) -> DbResult<Vec<MailboxEntry>> {
    Ok(session_mailbox::Entity::find()
        .filter(session_mailbox::Column::SessionId.eq(session_id))
        .order_by_asc(session_mailbox::Column::Id)
        .all(db)
        .await?
        .into_iter()
        .map(read_mailbox_row)
        .collect())
}

async fn drain_passive_context_impl<C: ConnectionTrait>(db: &C, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
    let mut rows = Update::many(session_mailbox::Entity)
        .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Done))
        .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
        .filter(session_mailbox::Column::SessionId.eq(session_id))
        .filter(session_mailbox::Column::Source.eq(DbMailboxSource::PassiveContext))
        .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
        .exec_with_returning(db)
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
        enqueue_mailbox_impl(self.db.write_conn(), session_id, idempotency_key, source, source_message_id, payload, at).await
    }

    pub async fn withdraw_mailbox(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        transition_mailbox_by_key_impl(self.db.write_conn(), idempotency_key, DbMailboxStatus::Withdrawn, at).await
    }

    pub async fn withdraw_mailbox_by_message(&self, message_id: &str, at: i64) -> DbResult<u64> {
        withdraw_mailbox_by_message_impl(self.db.write_conn(), message_id, at).await
    }

    pub async fn claim_next_mailbox(&self, session_id: &str, at: i64) -> DbResult<Option<MailboxEntry>> {
        claim_next_mailbox_impl(self.db.write_conn(), session_id, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn claim_mailbox_by_key(&self, idempotency_key: &str, at: i64) -> DbResult<bool> {
        claim_mailbox_by_key_impl(self.db.write_conn(), idempotency_key, at, DEFAULT_MAILBOX_LEASE_MS).await
    }

    pub async fn settle_mailbox(&self, id: i64, ok: bool, result: Option<&str>, at: i64) -> DbResult<()> {
        settle_mailbox_impl(self.db.write_conn(), id, ok, result, at).await
    }

    pub async fn list_mailbox(&self, session_id: &str) -> DbResult<Vec<MailboxEntry>> {
        list_mailbox_impl(self.db.read_conn(), session_id).await
    }

    pub async fn drain_passive_context(&self, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
        drain_passive_context_impl(self.db.write_conn(), session_id, at).await
    }

    pub async fn has_pending_issue_comments(&self, session_id: &str) -> DbResult<bool> {
        let count = session_mailbox::Entity::find()
            .filter(session_mailbox::Column::SessionId.eq(session_id))
            .filter(session_mailbox::Column::Source.eq(DbMailboxSource::IssueComment))
            .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Pending))
            .count(self.db.read_conn())
            .await?;
        Ok(count > 0)
    }

    pub async fn claim_pending_issue_comments(&self, session_id: &str, at: i64) -> DbResult<Vec<MailboxEntry>> {
        let locked_until = at.saturating_add(DEFAULT_MAILBOX_LEASE_MS);
        let rows = Update::many(session_mailbox::Entity)
            .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Claimed))
            .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
            .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Some(locked_until)))
            .filter(session_mailbox::Column::SessionId.eq(session_id))
            .filter(session_mailbox::Column::Source.eq(DbMailboxSource::IssueComment))
            .filter(mailbox_claimable_condition(at))
            .exec_with_returning(self.db.write_conn())
            .await?;
        let mut entries: Vec<MailboxEntry> = rows.into_iter().map(read_mailbox_row).collect();
        entries.sort_by_key(|e| e.id);
        Ok(entries)
    }

    pub async fn requeue_claimed_mailboxes(&self, ids: &[i64], at: i64) -> DbResult<()> {
        if ids.is_empty() {
            return Ok(());
        }
        for chunk in ids.chunks(MAX_SQL_BIND_PARAMS) {
            Update::many(session_mailbox::Entity)
                .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Pending))
                .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
                .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
                .filter(session_mailbox::Column::Id.is_in(chunk.iter().copied()))
                .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed))
                .exec(self.db.write_conn())
                .await?;
        }
        Ok(())
    }

    pub async fn recover_claimed_mailboxes(&self, at: i64) -> DbResult<u64> {
        let res = Update::many(session_mailbox::Entity)
            .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Pending))
            .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
            .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed))
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected)
    }

    pub async fn reclaim_expired_mailboxes(&self, at: i64) -> DbResult<u64> {
        let res = Update::many(session_mailbox::Entity)
            .col_expr(session_mailbox::Column::Status, Expr::value(DbMailboxStatus::Pending))
            .col_expr(session_mailbox::Column::UpdatedAt, Expr::value(at))
            .col_expr(session_mailbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .filter(session_mailbox::Column::Status.eq(DbMailboxStatus::Claimed))
            .filter(
                Condition::any()
                    .add(session_mailbox::Column::LockedUntil.is_null())
                    .add(session_mailbox::Column::LockedUntil.lte(at)),
            )
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected)
    }

    pub async fn prune_settled_mailbox_batch(&self, before_ms: i64, limit: u64) -> DbResult<u64> {
        if limit == 0 {
            return Ok(0);
        }
        with_write_tx(&self.db, async |tx| {
            let ids: Vec<i64> = session_mailbox::Entity::find()
                .select_only()
                .column(session_mailbox::Column::Id)
                .filter(session_mailbox::Column::Status.is_not_in([DbMailboxStatus::Pending, DbMailboxStatus::Claimed]))
                .filter(session_mailbox::Column::UpdatedAt.lt(before_ms))
                .order_by_asc(session_mailbox::Column::Id)
                .limit(limit)
                .into_tuple()
                .all(tx)
                .await?;
            if ids.is_empty() {
                return Ok(0);
            }
            let mut deleted = 0u64;
            for chunk in ids.chunks(MAX_SQL_BIND_PARAMS) {
                let res = session_mailbox::Entity::delete_many()
                    .filter(session_mailbox::Column::Id.is_in(chunk.iter().copied()))
                    .exec(tx)
                    .await?;
                deleted += res.rows_affected;
            }
            Ok(deleted)
        })
        .await
    }
}
