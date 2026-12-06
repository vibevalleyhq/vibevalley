//! Dual-backend persistence for external chat connectors:
//! accounts (`connector_account`), inbound messages (`connector_inbound`),
//! and outgoing delivery queue (`connector_outbox`).

use std::sync::Arc;

use v_db::{TableQuery, table};
use vibevalley_protocol::ConnectorID;

use super::sql::ReborrowExec;
use crate::db::entity::connector_account::{self, cols as acct_cols};
use crate::db::entity::connector_inbound::{self, cols as in_cols};
use crate::db::entity::connector_outbox::{self, cols as outbox_cols};
use crate::db::enums::DbConnectorOutboxState;
use crate::db::{Database, DbResult};
pub use crate::store_types::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};

/// Default crash-recovery lease duration for claimed `connector_outbox` rows (5 minutes).
pub const DEFAULT_CONNECTOR_OUTBOX_LEASE_MS: i64 = v_core::queue::outbox::DEFAULT_OUTBOX_LEASE_MS;

fn with_expired_lease(q: TableQuery<connector_outbox::Row>, at: i64) -> TableQuery<connector_outbox::Row> {
    q.where_any(|sub| sub.where_null(outbox_cols::locked_until).where_lte(outbox_cols::locked_until, Some(at)))
}

fn with_outbox_claimable(q: TableQuery<connector_outbox::Row>, at: i64) -> TableQuery<connector_outbox::Row> {
    q.where_any(|sub| {
        sub.where_eq(outbox_cols::state, DbConnectorOutboxState::Pending)
            .where_all(|inner| with_expired_lease(inner.where_eq(outbox_cols::state, DbConnectorOutboxState::Processing), at))
    })
}

fn nonempty(value: &str) -> Option<String> {
    (!value.is_empty()).then(|| value.to_owned())
}

async fn forget_impl(mut db: impl ReborrowExec, id: ConnectorID, retired: &str) -> DbResult<()> {
    table(connector_inbound::TABLE)
        .where_eq(in_cols::connector, id.as_str())
        .delete(db.as_exec())
        .await?;
    table(connector_outbox::TABLE)
        .where_eq(outbox_cols::connector, id.as_str())
        .where_in(outbox_cols::state, [DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing])
        .update(|s| {
            s.set(outbox_cols::state, DbConnectorOutboxState::Dropped)
                .set(outbox_cols::error, Some(retired))
                .set(outbox_cols::locked_until, Option::<i64>::None)
        })
        .exec(db.as_exec())
        .await?;
    Ok(())
}

struct OutgoingEnqueue<'a> {
    id: ConnectorID,
    message: &'a str,
    pieces: &'a [String],
    meta: Option<&'a str>,
    at: i64,
    available_at: i64,
    only_if_absent: bool,
}

#[derive(Clone)]
pub struct ConnectorService {
    db: Arc<Database>,
}

impl ConnectorService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    pub async fn account(&self, id: ConnectorID) -> DbResult<Option<ConnectorAccountRow>> {
        let row = table(connector_account::TABLE)
            .where_eq(acct_cols::connector, id.as_str())
            .first(self.db.read_pool())
            .await?;
        Ok(row.map(|a| ConnectorAccountRow {
            secrets: a.secrets,
            user: a.user_id.unwrap_or_default(),
            pair_code: a.pair_code.unwrap_or_default(),
            cursor: a.cursor,
            reply_context: a.reply_context.unwrap_or_default(),
            last_inbound: a.last_inbound.unwrap_or(0),
            paused_until: a.paused_until.unwrap_or(0),
            connected_at: a.connected_at,
            channel: a.channel_id.filter(|c| !c.is_empty()),
        }))
    }

    /// Replacing an account retires its queued work before reopening the bridge.
    pub async fn connect(&self, id: ConnectorID, secrets: &str, user: &str, pair_code: Option<&str>, at: i64, retired: &str) -> DbResult<()> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                table(connector_account::TABLE)
                    .upsert(
                        &[acct_cols::connector.name()],
                        |s| {
                            s.set(acct_cols::connector, id.as_str())
                                .set(acct_cols::secrets, secrets)
                                .set(acct_cols::user_id, nonempty(user))
                                .set(acct_cols::pair_code, pair_code)
                                .set(acct_cols::cursor, "")
                                .set(acct_cols::reply_context, Option::<String>::None)
                                .set(acct_cols::last_inbound, Option::<i64>::None)
                                .set(acct_cols::paused_until, Option::<i64>::None)
                                .set(acct_cols::connected_at, at)
                                .set(acct_cols::channel_id, Option::<String>::None)
                        },
                        |spec| {
                            spec.update_cols(&[acct_cols::secrets.name(), acct_cols::user_id.name(), acct_cols::pair_code.name()])
                                .set_val(acct_cols::cursor, "")
                                .set_val(acct_cols::reply_context, Option::<String>::None)
                                .set_val(acct_cols::last_inbound, Option::<i64>::None)
                                .set_val(acct_cols::paused_until, Option::<i64>::None)
                                .update_col(acct_cols::connected_at)
                        },
                    )
                    .exec(&mut *guard)
                    .await?;
                forget_impl(&mut *guard, id, retired).await?;
                Ok(())
            })
            .await
    }

    pub async fn disconnect(&self, id: ConnectorID, retired: &str) -> DbResult<()> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                table(connector_account::TABLE)
                    .where_eq(acct_cols::connector, id.as_str())
                    .delete(&mut *guard)
                    .await?;
                forget_impl(&mut *guard, id, retired).await?;
                Ok(())
            })
            .await
    }

    pub async fn pause(&self, id: ConnectorID, until: Option<i64>) -> DbResult<()> {
        super::update_col_by_id(
            self.db.write_pool(),
            connector_account::TABLE,
            acct_cols::connector,
            id.as_str(),
            acct_cols::paused_until,
            until,
        )
        .await
    }

    pub async fn paired(&self, id: ConnectorID, from: &str, ext_id: &str, reply: &str, at: i64) -> DbResult<()> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                table(connector_account::TABLE)
                    .where_eq(acct_cols::connector, id.as_str())
                    .update(|s| {
                        s.set(acct_cols::user_id, Some(from))
                            .set(acct_cols::pair_code, Option::<String>::None)
                            .set(acct_cols::reply_context, nonempty(reply))
                            .set(acct_cols::last_inbound, Some(at))
                    })
                    .exec(&mut *guard)
                    .await?;
                table(connector_inbound::TABLE)
                    .where_eq(in_cols::connector, id.as_str())
                    .where_eq(in_cols::ext_id, ext_id)
                    .update(|s| s.set(in_cols::delivered, true).set(in_cols::body, ""))
                    .exec(&mut *guard)
                    .await?;
                Ok(())
            })
            .await
    }

    pub async fn replied(&self, id: ConnectorID, reply: &str, at: i64) -> DbResult<()> {
        table(connector_account::TABLE)
            .where_eq(acct_cols::connector, id.as_str())
            .update(|s| s.set(acct_cols::reply_context, nonempty(reply)).set(acct_cols::last_inbound, Some(at)))
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn set_channel(&self, id: ConnectorID, channel: Option<&str>) -> DbResult<()> {
        table(connector_account::TABLE)
            .where_eq(acct_cols::connector, id.as_str())
            .update(|s| s.set(acct_cols::channel_id, channel))
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn accounts_in(&self, channel: &str) -> DbResult<i64> {
        Ok(table(connector_account::TABLE)
            .where_eq(acct_cols::channel_id, Some(channel))
            .count(self.db.read_pool())
            .await?)
    }

    /// Only advances the cursor after the whole batch of inbound messages is durable.
    pub async fn accept(&self, id: ConnectorID, messages: &[ConnectorInboundRow], cursor: &str, at: i64) -> DbResult<bool> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                let exists = table(connector_account::TABLE)
                    .where_eq(acct_cols::connector, id.as_str())
                    .exists(&mut *guard)
                    .await?;
                if !exists {
                    return Ok(false);
                }
                if !messages.is_empty() {
                    table(connector_inbound::TABLE)
                        .insert_all_on_conflict(
                            messages,
                            &[in_cols::connector.name(), in_cols::ext_id.name()],
                            |s, m| {
                                s.set(in_cols::connector, id.as_str())
                                    .set(in_cols::ext_id, m.id.as_str())
                                    .set(in_cols::from_id, m.from.as_str())
                                    .set(in_cols::body, m.text.as_str())
                                    .set(in_cols::reply, m.reply.as_str())
                                    .set(in_cols::quoted, m.quoted.as_str())
                                    .set(in_cols::message_id, Option::<String>::None)
                                    .set(in_cols::created_at, at)
                                    .set(in_cols::delivered, false)
                            },
                            |spec| spec,
                            &mut *guard,
                        )
                        .await?;
                }
                if !cursor.is_empty() {
                    table(connector_account::TABLE)
                        .where_eq(acct_cols::connector, id.as_str())
                        .update(|s| s.set(acct_cols::cursor, cursor))
                        .exec(&mut *guard)
                        .await?;
                }
                Ok(true)
            })
            .await
    }

    pub async fn pending_inbound(&self, id: ConnectorID) -> DbResult<Vec<ConnectorInboundRow>> {
        let rows = table(connector_inbound::TABLE)
            .where_eq(in_cols::connector, id.as_str())
            .where_eq(in_cols::delivered, false)
            .order_asc(in_cols::seq)
            .get(self.db.read_pool())
            .await?;
        Ok(rows
            .into_iter()
            .map(|r| ConnectorInboundRow {
                id: r.ext_id,
                from: r.from_id,
                text: r.body,
                reply: r.reply,
                quoted: r.quoted,
            })
            .collect())
    }

    pub async fn delivered(&self, id: ConnectorID, ext: &str, message: Option<&str>) -> DbResult<()> {
        table(connector_inbound::TABLE)
            .where_eq(in_cols::connector, id.as_str())
            .where_eq(in_cols::ext_id, ext)
            .update(|s| s.set(in_cols::delivered, true).set(in_cols::body, "").set(in_cols::message_id, message))
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    async fn enqueue_outgoing(&self, req: OutgoingEnqueue<'_>) -> DbResult<bool> {
        if req.pieces.is_empty() {
            return Ok(false);
        }
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                if req.only_if_absent {
                    let exists = table(connector_outbox::TABLE)
                        .where_eq(outbox_cols::connector, req.id.as_str())
                        .where_eq(outbox_cols::message_id, req.message)
                        .where_ne(outbox_cols::state, DbConnectorOutboxState::Dropped)
                        .exists(&mut *guard)
                        .await?;
                    if exists {
                        return Ok(false);
                    }
                }
                table(connector_outbox::TABLE)
                    .insert_all(
                        req.pieces,
                        |s, piece| {
                            s.set(outbox_cols::connector, req.id.as_str())
                                .set(outbox_cols::message_id, req.message)
                                .set(outbox_cols::body, piece.as_str())
                                .set(outbox_cols::meta, req.meta)
                                .set(outbox_cols::state, DbConnectorOutboxState::Pending)
                                .set(outbox_cols::ext_id, Option::<String>::None)
                                .set(outbox_cols::error, Option::<String>::None)
                                .set(outbox_cols::created_at, req.at)
                                .set(outbox_cols::available_at, req.available_at)
                                .set(outbox_cols::sent_at, Option::<i64>::None)
                                .set(outbox_cols::locked_until, Option::<i64>::None)
                        },
                        &mut *guard,
                    )
                    .await?;
                Ok(true)
            })
            .await
    }

    pub async fn add_outgoing(&self, id: ConnectorID, message: &str, pieces: &[String], at: i64) -> DbResult<()> {
        self.enqueue_outgoing(OutgoingEnqueue {
            id,
            message,
            pieces,
            meta: None,
            at,
            available_at: at,
            only_if_absent: false,
        })
        .await?;
        Ok(())
    }

    /// Enqueues outgoing pieces only if `(connector, message_id)` has no non-dropped row yet.
    pub async fn add_outgoing_once(&self, id: ConnectorID, message: &str, pieces: &[String], at: i64) -> DbResult<bool> {
        self.enqueue_outgoing(OutgoingEnqueue {
            id,
            message,
            pieces,
            meta: None,
            at,
            available_at: at,
            only_if_absent: true,
        })
        .await
    }

    /// Enqueues outgoing pieces scheduled for delivery at `available_at` with optional structured
    /// digest metadata JSON only if `(connector, message_id)` has no non-dropped row yet.
    pub async fn add_outgoing_once_at(
        &self,
        id: ConnectorID,
        message: &str,
        pieces: &[String],
        meta: Option<&str>,
        at: i64,
        available_at: i64,
    ) -> DbResult<bool> {
        self.enqueue_outgoing(OutgoingEnqueue {
            id,
            message,
            pieces,
            meta,
            at,
            available_at,
            only_if_absent: true,
        })
        .await
    }

    pub async fn pending_outgoing(&self, id: ConnectorID) -> DbResult<Vec<ConnectorOutgoingRow>> {
        let rows = table(connector_outbox::TABLE)
            .where_eq(outbox_cols::connector, id.as_str())
            .where_eq(outbox_cols::state, DbConnectorOutboxState::Pending)
            .order_asc(outbox_cols::seq)
            .get(self.db.read_pool())
            .await?;
        Ok(rows
            .into_iter()
            .map(|r| ConnectorOutgoingRow {
                seq: r.seq,
                message: r.message_id,
                body: r.body,
                meta: r.meta,
            })
            .collect())
    }

    /// Returns pending outgoing rows whose `available_at <= now_ms`, ordered by `seq`.
    pub async fn pending_outgoing_due(&self, id: ConnectorID, now_ms: i64) -> DbResult<Vec<ConnectorOutgoingRow>> {
        let rows = table(connector_outbox::TABLE)
            .where_eq(outbox_cols::connector, id.as_str())
            .where_eq(outbox_cols::state, DbConnectorOutboxState::Pending)
            .where_lte(outbox_cols::available_at, now_ms)
            .order_asc(outbox_cols::seq)
            .get(self.db.read_pool())
            .await?;
        Ok(rows
            .into_iter()
            .map(|r| ConnectorOutgoingRow {
                seq: r.seq,
                message: r.message_id,
                body: r.body,
                meta: r.meta,
            })
            .collect())
    }

    /// Returns the earliest `available_at` among pending outgoing rows for `id`, if any.
    pub async fn next_pending_outgoing_at(&self, id: ConnectorID) -> DbResult<Option<i64>> {
        let row = table(connector_outbox::TABLE)
            .where_eq(outbox_cols::connector, id.as_str())
            .where_eq(outbox_cols::state, DbConnectorOutboxState::Pending)
            .order_asc(outbox_cols::available_at)
            .order_asc(outbox_cols::seq)
            .first(self.db.read_pool())
            .await?;
        Ok(row.map(|r| r.available_at))
    }

    pub async fn count_pending(&self, id: ConnectorID) -> DbResult<i64> {
        Ok(table(connector_outbox::TABLE)
            .where_eq(outbox_cols::connector, id.as_str())
            .where_in(outbox_cols::state, [DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing])
            .count(self.db.read_pool())
            .await?)
    }

    pub async fn claim_outgoing(&self, rows: &[i64], at: i64, lease_ms: i64) -> DbResult<bool> {
        if rows.is_empty() {
            return Ok(false);
        }
        let locked_until = at.saturating_add(lease_ms.max(0));
        let affected = with_outbox_claimable(table(connector_outbox::TABLE).where_in(outbox_cols::seq, rows.iter().copied()), at)
            .update(|s| {
                s.set(outbox_cols::state, DbConnectorOutboxState::Processing)
                    .set(outbox_cols::locked_until, Some(locked_until))
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(affected > 0)
    }

    /// Requeues `processing` connector outbox rows whose `locked_until` lease has expired (`<= at`) back to `pending`.
    pub async fn reclaim_expired_outbox(&self, at: i64) -> DbResult<u64> {
        Ok(with_expired_lease(
            table(connector_outbox::TABLE).where_eq(outbox_cols::state, DbConnectorOutboxState::Processing),
            at,
        )
        .update(|s| {
            s.set(outbox_cols::state, DbConnectorOutboxState::Pending)
                .set(outbox_cols::locked_until, Option::<i64>::None)
        })
        .exec(self.db.write_pool())
        .await?)
    }

    /// Requeues every `processing` connector outbox row left over from an unclean shutdown back to `pending`.
    pub async fn recover_processing_outbox(&self) -> DbResult<u64> {
        Ok(table(connector_outbox::TABLE)
            .where_eq(outbox_cols::state, DbConnectorOutboxState::Processing)
            .update(|s| {
                s.set(outbox_cols::state, DbConnectorOutboxState::Pending)
                    .set(outbox_cols::locked_until, Option::<i64>::None)
            })
            .exec(self.db.write_pool())
            .await?)
    }

    pub async fn withdraw(&self, message: &str) -> DbResult<()> {
        table(connector_outbox::TABLE)
            .where_eq(outbox_cols::message_id, message)
            .where_eq(outbox_cols::state, DbConnectorOutboxState::Pending)
            .update(|s| {
                s.set(outbox_cols::state, DbConnectorOutboxState::Dropped)
                    .set(outbox_cols::error, Some("withdrawn"))
                    .set(outbox_cols::locked_until, Option::<i64>::None)
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    /// Withdraws all pending outgoing rows for `id` whose `message_id` starts with `prefix` in a single SQL statement.
    pub async fn withdraw_by_prefix(&self, id: ConnectorID, prefix: &str) -> DbResult<u64> {
        use v_db::{RawQuery, SqlVal};
        if prefix.is_empty() {
            return Ok(0);
        }
        let pattern = format!("{}%", super::escape_like(prefix));
        let pool = self.db.write_pool();
        let mut q = RawQuery::new(pool.backend());
        q.sql(
            "UPDATE \"connector_outbox\" SET \"state\" = 'dropped', \"error\" = 'withdrawn', \"locked_until\" = NULL \
             WHERE \"connector\" = ",
        )
        .bind(SqlVal::Text(id.as_str().to_owned()))
        .sql(" AND \"state\" = 'pending' AND \"message_id\" LIKE ")
        .bind(SqlVal::Text(pattern))
        .sql(" ESCAPE '\\'");
        Ok(q.exec(pool).await?)
    }

    pub async fn sent(&self, rows: &[i64], at: i64, ext: &str) -> DbResult<()> {
        if rows.is_empty() {
            return Ok(());
        }
        table(connector_outbox::TABLE)
            .where_in(outbox_cols::seq, rows.iter().copied())
            .update(|s| {
                s.set(outbox_cols::state, DbConnectorOutboxState::Sent)
                    .set(outbox_cols::sent_at, Some(at))
                    .set(outbox_cols::ext_id, nonempty(ext))
                    .set(outbox_cols::error, Option::<String>::None)
                    .set(outbox_cols::locked_until, Option::<i64>::None)
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn not_sent(&self, rows: &[i64], error: &str) -> DbResult<()> {
        if rows.is_empty() {
            return Ok(());
        }
        table(connector_outbox::TABLE)
            .where_in(outbox_cols::seq, rows.iter().copied())
            .where_in(outbox_cols::state, [DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing])
            .update(|s| {
                s.set(outbox_cols::state, DbConnectorOutboxState::Pending)
                    .set(outbox_cols::locked_until, Option::<i64>::None)
                    .set(outbox_cols::error, nonempty(error))
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn message_of_ext(&self, id: ConnectorID, ext: &str) -> DbResult<Option<String>> {
        if let Some(message_id) = table(connector_outbox::TABLE)
            .where_eq(outbox_cols::connector, id.as_str())
            .where_eq(outbox_cols::ext_id, Some(ext))
            .value(outbox_cols::message_id, self.db.read_pool())
            .await?
        {
            return Ok(Some(message_id));
        }
        let message_id = table(connector_inbound::TABLE)
            .where_eq(in_cols::connector, id.as_str())
            .where_eq(in_cols::ext_id, ext)
            .where_not_null(in_cols::message_id)
            .value(in_cols::message_id, self.db.read_pool())
            .await?;
        Ok(message_id.flatten())
    }

    pub async fn prune(&self, before: i64) -> DbResult<()> {
        table(connector_inbound::TABLE)
            .where_eq(in_cols::delivered, true)
            .where_lt(in_cols::created_at, before)
            .delete(self.db.write_pool())
            .await?;
        table(connector_outbox::TABLE)
            .where_not(|sub| sub.where_in(outbox_cols::state, [DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing]))
            .where_lt(outbox_cols::created_at, before)
            .delete(self.db.write_pool())
            .await?;
        Ok(())
    }
}
