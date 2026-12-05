//! Dual-backend persistence for external chat connectors:
//! accounts (`connector_account`), inbound messages (`connector_inbound`),
//! and outgoing delivery queue (`connector_outbox`).

use std::future::Future;
use std::pin::Pin;
use std::sync::Arc;

use v_core::task::TaskGroup;
use v_db::{TableQuery, table};
use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, ConnectorID, ConnectorStatus};

use super::sql::ReborrowExec;
use super::{internal_db, with_write_tx};
use crate::db::entity::connector_account::{self, cols as acct_cols};
use crate::db::entity::connector_inbound::{self, cols as in_cols};
use crate::db::entity::connector_outbox::{self, cols as outbox_cols};
use crate::db::enums::DbConnectorOutboxState;
use crate::db::{Database, DbResult};
pub use crate::store_types::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};

pub type ConnectorBoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;
type BoxFuture<'a, T> = ConnectorBoxFuture<'a, T>;

/// Narrow persistence and live-state port decoupling `Connector` from SQL and `Context`.
pub trait ConnectorStore: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn upsert_live_connector(&self, status: ConnectorStatus) -> bool;
    fn mark_dirty(&self, mask: SliceMask);

    fn account_async(&self, id: ConnectorID) -> ConnectorBoxFuture<'_, Result<Option<ConnectorAccountRow>, ApiError>>;
    fn connect_async<'a>(
        &'a self,
        id: ConnectorID,
        secrets: &'a str,
        user: &'a str,
        pair_code: Option<&'a str>,
        at: i64,
        retired: &'a str,
    ) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn disconnect_async<'a>(&'a self, id: ConnectorID, retired: &'a str) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn pause_async(&self, id: ConnectorID, until: Option<i64>) -> ConnectorBoxFuture<'_, Result<(), ApiError>>;
    fn paired_async<'a>(&'a self, id: ConnectorID, from: &'a str, ext_id: &'a str, reply: &'a str, at: i64) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn replied_async<'a>(&'a self, id: ConnectorID, reply: &'a str, at: i64) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn set_channel_async<'a>(&'a self, id: ConnectorID, channel: Option<&'a str>) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn accept_async<'a>(
        &'a self,
        id: ConnectorID,
        messages: &'a [ConnectorInboundRow],
        cursor: &'a str,
        at: i64,
    ) -> ConnectorBoxFuture<'a, Result<bool, ApiError>>;
    fn pending_inbound_async(&self, id: ConnectorID) -> ConnectorBoxFuture<'_, Result<Vec<ConnectorInboundRow>, ApiError>>;
    fn delivered_async<'a>(&'a self, id: ConnectorID, ext: &'a str, message: Option<&'a str>) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn add_outgoing_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], at: i64) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn add_outgoing_once_async<'a>(
        &'a self,
        id: ConnectorID,
        message: &'a str,
        pieces: &'a [String],
        at: i64,
    ) -> ConnectorBoxFuture<'a, Result<bool, ApiError>>;
    fn pending_outgoing_async(&self, id: ConnectorID) -> ConnectorBoxFuture<'_, Result<Vec<ConnectorOutgoingRow>, ApiError>>;
    fn count_pending_async(&self, id: ConnectorID) -> ConnectorBoxFuture<'_, Result<i64, ApiError>>;
    fn claim_outgoing_async<'a>(&'a self, rows: &'a [i64], at: i64, lease_ms: i64) -> ConnectorBoxFuture<'a, Result<bool, ApiError>>;
    fn reclaim_expired_outbox_async(&self, at: i64) -> ConnectorBoxFuture<'_, Result<u64, ApiError>>;
    fn withdraw_async<'a>(&'a self, message: &'a str) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn sent_async<'a>(&'a self, rows: &'a [i64], at: i64, ext: &'a str) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn not_sent_async<'a>(&'a self, rows: &'a [i64], error: &'a str) -> ConnectorBoxFuture<'a, Result<(), ApiError>>;
    fn message_of_ext_async<'a>(&'a self, id: ConnectorID, ext: &'a str) -> ConnectorBoxFuture<'a, Result<Option<String>, ApiError>>;
    fn prune_async(&self, before: i64) -> ConnectorBoxFuture<'_, Result<(), ApiError>>;
}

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
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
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
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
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
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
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
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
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

    async fn enqueue_outgoing(&self, id: ConnectorID, message: &str, pieces: &[String], at: i64, only_if_absent: bool) -> DbResult<bool> {
        if pieces.is_empty() {
            return Ok(false);
        }
        with_write_tx(&self.db, async |tx| {
            let mut guard = tx.lock().await;
            if only_if_absent {
                let exists = table(connector_outbox::TABLE)
                    .where_eq(outbox_cols::connector, id.as_str())
                    .where_eq(outbox_cols::message_id, message)
                    .where_ne(outbox_cols::state, DbConnectorOutboxState::Dropped)
                    .exists(&mut *guard)
                    .await?;
                if exists {
                    return Ok(false);
                }
            }
            table(connector_outbox::TABLE)
                .insert_all(
                    pieces,
                    |s, piece| {
                        s.set(outbox_cols::connector, id.as_str())
                            .set(outbox_cols::message_id, message)
                            .set(outbox_cols::body, piece.as_str())
                            .set(outbox_cols::state, DbConnectorOutboxState::Pending)
                            .set(outbox_cols::ext_id, Option::<String>::None)
                            .set(outbox_cols::error, Option::<String>::None)
                            .set(outbox_cols::created_at, at)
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
        self.enqueue_outgoing(id, message, pieces, at, false).await?;
        Ok(())
    }

    /// Enqueues outgoing pieces only if `(connector, message_id)` has no non-dropped row yet.
    pub async fn add_outgoing_once(&self, id: ConnectorID, message: &str, pieces: &[String], at: i64) -> DbResult<bool> {
        self.enqueue_outgoing(id, message, pieces, at, true).await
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
            })
            .collect())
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

/// Non-persistence host callbacks required by [`SqlConnectorStore`].
pub trait ConnectorEnv: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn task(&self) -> &TaskGroup;
    fn upsert_live_connector(&self, status: ConnectorStatus) -> bool;
    fn mark_dirty(&self, mask: SliceMask);
}

/// Direct [`ConnectorStore`] implementation backed by [`ConnectorService`] and [`ConnectorEnv`].
pub struct SqlConnectorStore<E> {
    connector: ConnectorService,
    env: E,
}

impl<E> SqlConnectorStore<E> {
    pub fn new(connector: ConnectorService, env: E) -> Self {
        Self { connector, env }
    }
}

impl<E: ConnectorEnv> ConnectorStore for SqlConnectorStore<E> {
    fn now(&self) -> i64 {
        self.env.now()
    }

    fn task(&self) -> &TaskGroup {
        self.env.task()
    }

    fn upsert_live_connector(&self, status: ConnectorStatus) -> bool {
        self.env.upsert_live_connector(status)
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.env.mark_dirty(mask);
    }

    super::delegate_async_port! {
        target = self.connector,
        future = BoxFuture,
        err = ApiError,
        map_err = internal_db;

        fn account_async(&self, id: ConnectorID) -> Option<ConnectorAccountRow> => account;
        fn pause_async(&self, id: ConnectorID, until: Option<i64>) -> () => pause;
        fn pending_inbound_async(&self, id: ConnectorID) -> Vec<ConnectorInboundRow> => pending_inbound;
        fn pending_outgoing_async(&self, id: ConnectorID) -> Vec<ConnectorOutgoingRow> => pending_outgoing;
        fn count_pending_async(&self, id: ConnectorID) -> i64 => count_pending;
        fn reclaim_expired_outbox_async(&self, at: i64) -> u64 => reclaim_expired_outbox;
        fn prune_async(&self, before: i64) -> () => prune;
        fn connect_async<'a>(&'a self, id: ConnectorID, secrets: &'a str, user: &'a str, pair_code: Option<&'a str>, at: i64, retired: &'a str) -> () => connect;
        fn disconnect_async<'a>(&'a self, id: ConnectorID, retired: &'a str) -> () => disconnect;
        fn paired_async<'a>(&'a self, id: ConnectorID, from: &'a str, ext_id: &'a str, reply: &'a str, at: i64) -> () => paired;
        fn replied_async<'a>(&'a self, id: ConnectorID, reply: &'a str, at: i64) -> () => replied;
        fn set_channel_async<'a>(&'a self, id: ConnectorID, channel: Option<&'a str>) -> () => set_channel;
        fn accept_async<'a>(&'a self, id: ConnectorID, messages: &'a [ConnectorInboundRow], cursor: &'a str, at: i64) -> bool => accept;
        fn delivered_async<'a>(&'a self, id: ConnectorID, ext: &'a str, message: Option<&'a str>) -> () => delivered;
        fn add_outgoing_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], at: i64) -> () => add_outgoing;
        fn add_outgoing_once_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], at: i64) -> bool => add_outgoing_once;
        fn claim_outgoing_async<'a>(&'a self, rows: &'a [i64], at: i64, lease_ms: i64) -> bool => claim_outgoing;
        fn withdraw_async<'a>(&'a self, message: &'a str) -> () => withdraw;
        fn sent_async<'a>(&'a self, rows: &'a [i64], at: i64, ext: &'a str) -> () => sent;
        fn not_sent_async<'a>(&'a self, rows: &'a [i64], error: &'a str) -> () => not_sent;
        fn message_of_ext_async<'a>(&'a self, id: ConnectorID, ext: &'a str) -> Option<String> => message_of_ext;
    }
}
