//! Dual-backend persistence for external chat connectors:
//! accounts (`connector_account`), inbound messages (`connector_inbound`),
//! and outgoing delivery queue (`connector_outbox`).

use std::sync::Arc;

use sea_orm::sea_query::{Expr, OnConflict};
use sea_orm::{ActiveValue::Set, ColumnTrait, Condition, ConnectionTrait, EntityTrait, PaginatorTrait, QueryFilter, QueryOrder, Update};
use vibevalley_core::SliceMask;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, ConnectorID, ConnectorStatus};
use vibevalley_work::connector::ConnectorStore;
use vibevalley_work::connector::adapter::BoxFuture;

use super::{batch_chunk_rows, internal_db, with_write_tx};
use crate::db::entity::{connector_account, connector_inbound, connector_outbox};
use crate::db::enums::DbConnectorOutboxState;
use crate::db::{Database, DbResult};
pub use vibevalley_work::store_types::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};

const CONNECTOR_INBOUND_BATCH_ROWS: usize = batch_chunk_rows(9);
const CONNECTOR_OUTBOX_BATCH_ROWS: usize = batch_chunk_rows(9);

/// Default crash-recovery lease duration for claimed `connector_outbox` rows (5 minutes).
pub const DEFAULT_CONNECTOR_OUTBOX_LEASE_MS: i64 = 5 * 60 * 1000;

fn outbox_claimable_condition(at: i64) -> Condition {
    Condition::any().add(connector_outbox::Column::State.eq(DbConnectorOutboxState::Pending)).add(
        Condition::all()
            .add(connector_outbox::Column::State.eq(DbConnectorOutboxState::Processing))
            .add(
                Condition::any()
                    .add(connector_outbox::Column::LockedUntil.is_null())
                    .add(connector_outbox::Column::LockedUntil.lte(at)),
            ),
    )
}

fn nonempty(value: &str) -> Option<String> {
    (!value.is_empty()).then(|| value.to_owned())
}

async fn forget_impl<C: ConnectionTrait>(db: &C, id: ConnectorID, retired: &str) -> DbResult<()> {
    connector_inbound::Entity::delete_many()
        .filter(connector_inbound::Column::Connector.eq(id.as_str()))
        .exec(db)
        .await?;
    Update::many(connector_outbox::Entity)
        .col_expr(connector_outbox::Column::State, Expr::value(DbConnectorOutboxState::Dropped))
        .col_expr(connector_outbox::Column::Error, Expr::value(Some(retired.to_owned())))
        .col_expr(connector_outbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
        .filter(connector_outbox::Column::Connector.eq(id.as_str()))
        .filter(connector_outbox::Column::State.is_in([DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing]))
        .exec(db)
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
        let row = connector_account::Entity::find_by_id(id.as_str().to_owned()).one(self.db.read_conn()).await?;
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
            let model = connector_account::ActiveModel {
                connector: Set(id.as_str().to_owned()),
                secrets: Set(secrets.to_owned()),
                user_id: Set(nonempty(user)),
                pair_code: Set(pair_code.map(str::to_owned)),
                cursor: Set(String::new()),
                reply_context: Set(None),
                last_inbound: Set(None),
                paused_until: Set(None),
                connected_at: Set(at),
                channel_id: Set(None),
            };
            let on_conflict = OnConflict::column(connector_account::Column::Connector)
                .update_columns([
                    connector_account::Column::Secrets,
                    connector_account::Column::UserId,
                    connector_account::Column::PairCode,
                ])
                .value(connector_account::Column::Cursor, Expr::val(""))
                .value(connector_account::Column::ReplyContext, Expr::val(Option::<String>::None))
                .value(connector_account::Column::LastInbound, Expr::val(Option::<i64>::None))
                .value(connector_account::Column::PausedUntil, Expr::val(Option::<i64>::None))
                .update_column(connector_account::Column::ConnectedAt)
                .to_owned();
            connector_account::Entity::insert(model)
                .on_conflict(on_conflict)
                .exec_without_returning(tx)
                .await?;
            forget_impl(tx, id, retired).await?;
            Ok(())
        })
        .await
    }

    pub async fn disconnect(&self, id: ConnectorID, retired: &str) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            connector_account::Entity::delete_by_id(id.as_str().to_owned()).exec(tx).await?;
            forget_impl(tx, id, retired).await?;
            Ok(())
        })
        .await
    }

    pub async fn pause(&self, id: ConnectorID, until: Option<i64>) -> DbResult<()> {
        Update::many(connector_account::Entity)
            .col_expr(connector_account::Column::PausedUntil, Expr::value(until))
            .filter(connector_account::Column::Connector.eq(id.as_str()))
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    pub async fn paired(&self, id: ConnectorID, from: &str, ext_id: &str, reply: &str, at: i64) -> DbResult<()> {
        with_write_tx(&self.db, async |tx| {
            Update::many(connector_account::Entity)
                .col_expr(connector_account::Column::UserId, Expr::value(Some(from.to_owned())))
                .col_expr(connector_account::Column::PairCode, Expr::value(Option::<String>::None))
                .col_expr(connector_account::Column::ReplyContext, Expr::value(nonempty(reply)))
                .col_expr(connector_account::Column::LastInbound, Expr::value(Some(at)))
                .filter(connector_account::Column::Connector.eq(id.as_str()))
                .exec(tx)
                .await?;
            Update::many(connector_inbound::Entity)
                .col_expr(connector_inbound::Column::Delivered, Expr::value(true))
                .col_expr(connector_inbound::Column::Body, Expr::value(String::new()))
                .filter(connector_inbound::Column::Connector.eq(id.as_str()))
                .filter(connector_inbound::Column::ExtId.eq(ext_id))
                .exec(tx)
                .await?;
            Ok(())
        })
        .await
    }

    pub async fn replied(&self, id: ConnectorID, reply: &str, at: i64) -> DbResult<()> {
        Update::many(connector_account::Entity)
            .col_expr(connector_account::Column::ReplyContext, Expr::value(nonempty(reply)))
            .col_expr(connector_account::Column::LastInbound, Expr::value(Some(at)))
            .filter(connector_account::Column::Connector.eq(id.as_str()))
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    pub async fn set_channel(&self, id: ConnectorID, channel: Option<&str>) -> DbResult<()> {
        Update::many(connector_account::Entity)
            .col_expr(connector_account::Column::ChannelId, Expr::value(channel.map(str::to_owned)))
            .filter(connector_account::Column::Connector.eq(id.as_str()))
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    pub async fn accounts_in(&self, channel: &str) -> DbResult<i64> {
        let count = connector_account::Entity::find()
            .filter(connector_account::Column::ChannelId.eq(channel))
            .count(self.db.read_conn())
            .await?;
        Ok(count as i64)
    }

    /// Only advances the cursor after the whole batch of inbound messages is durable.
    pub async fn accept(&self, id: ConnectorID, messages: &[ConnectorInboundRow], cursor: &str, at: i64) -> DbResult<bool> {
        with_write_tx(&self.db, async |tx| {
            let count = connector_account::Entity::find()
                .filter(connector_account::Column::Connector.eq(id.as_str()))
                .count(tx)
                .await?;
            if count == 0 {
                return Ok(false);
            }
            if !messages.is_empty() {
                let on_conflict = OnConflict::columns([connector_inbound::Column::Connector, connector_inbound::Column::ExtId])
                    .do_nothing()
                    .to_owned();
                for chunk in messages.chunks(CONNECTOR_INBOUND_BATCH_ROWS) {
                    let models = chunk.iter().map(|m| connector_inbound::ActiveModel {
                        connector: Set(id.as_str().to_owned()),
                        ext_id: Set(m.id.clone()),
                        from_id: Set(m.from.clone()),
                        body: Set(m.text.clone()),
                        reply: Set(m.reply.clone()),
                        quoted: Set(m.quoted.clone()),
                        message_id: Set(None),
                        created_at: Set(at),
                        delivered: Set(false),
                        ..Default::default()
                    });
                    connector_inbound::Entity::insert_many(models)
                        .on_conflict(on_conflict.clone())
                        .exec_without_returning(tx)
                        .await?;
                }
            }
            if !cursor.is_empty() {
                Update::many(connector_account::Entity)
                    .col_expr(connector_account::Column::Cursor, Expr::value(cursor.to_owned()))
                    .filter(connector_account::Column::Connector.eq(id.as_str()))
                    .exec(tx)
                    .await?;
            }
            Ok(true)
        })
        .await
    }

    pub async fn pending_inbound(&self, id: ConnectorID) -> DbResult<Vec<ConnectorInboundRow>> {
        let rows = connector_inbound::Entity::find()
            .filter(connector_inbound::Column::Connector.eq(id.as_str()))
            .filter(connector_inbound::Column::Delivered.eq(false))
            .order_by_asc(connector_inbound::Column::Seq)
            .all(self.db.read_conn())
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
        Update::many(connector_inbound::Entity)
            .col_expr(connector_inbound::Column::Delivered, Expr::value(true))
            .col_expr(connector_inbound::Column::Body, Expr::value(String::new()))
            .col_expr(connector_inbound::Column::MessageId, Expr::value(message.map(str::to_owned)))
            .filter(connector_inbound::Column::Connector.eq(id.as_str()))
            .filter(connector_inbound::Column::ExtId.eq(ext))
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    async fn enqueue_outgoing(&self, id: ConnectorID, message: &str, pieces: &[String], at: i64, only_if_absent: bool) -> DbResult<bool> {
        if pieces.is_empty() {
            return Ok(false);
        }
        with_write_tx(&self.db, async |tx| {
            if only_if_absent {
                let existing = connector_outbox::Entity::find()
                    .filter(connector_outbox::Column::Connector.eq(id.as_str()))
                    .filter(connector_outbox::Column::MessageId.eq(message))
                    .filter(connector_outbox::Column::State.ne(DbConnectorOutboxState::Dropped))
                    .count(tx)
                    .await?;
                if existing > 0 {
                    return Ok(false);
                }
            }
            for chunk in pieces.chunks(CONNECTOR_OUTBOX_BATCH_ROWS) {
                let models = chunk.iter().map(|piece| connector_outbox::ActiveModel {
                    connector: Set(id.as_str().to_owned()),
                    message_id: Set(message.to_owned()),
                    body: Set(piece.clone()),
                    state: Set(DbConnectorOutboxState::Pending),
                    ext_id: Set(None),
                    error: Set(None),
                    created_at: Set(at),
                    sent_at: Set(None),
                    locked_until: Set(None),
                    ..Default::default()
                });
                connector_outbox::Entity::insert_many(models).exec_without_returning(tx).await?;
            }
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
        let rows = connector_outbox::Entity::find()
            .filter(connector_outbox::Column::Connector.eq(id.as_str()))
            .filter(connector_outbox::Column::State.eq(DbConnectorOutboxState::Pending))
            .order_by_asc(connector_outbox::Column::Seq)
            .all(self.db.read_conn())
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
        let count = connector_outbox::Entity::find()
            .filter(connector_outbox::Column::Connector.eq(id.as_str()))
            .filter(connector_outbox::Column::State.is_in([DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing]))
            .count(self.db.read_conn())
            .await?;
        Ok(count as i64)
    }

    pub async fn claim_outgoing(&self, rows: &[i64], at: i64, lease_ms: i64) -> DbResult<bool> {
        if rows.is_empty() {
            return Ok(false);
        }
        let locked_until = at.saturating_add(lease_ms.max(0));
        let res = Update::many(connector_outbox::Entity)
            .col_expr(connector_outbox::Column::State, Expr::value(DbConnectorOutboxState::Processing))
            .col_expr(connector_outbox::Column::LockedUntil, Expr::value(Some(locked_until)))
            .filter(connector_outbox::Column::Seq.is_in(rows.iter().copied()))
            .filter(outbox_claimable_condition(at))
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected > 0)
    }

    /// Requeues `processing` connector outbox rows whose `locked_until` lease has expired (`<= at`) back to `pending`.
    pub async fn reclaim_expired_outbox(&self, at: i64) -> DbResult<u64> {
        let res = Update::many(connector_outbox::Entity)
            .col_expr(connector_outbox::Column::State, Expr::value(DbConnectorOutboxState::Pending))
            .col_expr(connector_outbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .filter(connector_outbox::Column::State.eq(DbConnectorOutboxState::Processing))
            .filter(
                Condition::any()
                    .add(connector_outbox::Column::LockedUntil.is_null())
                    .add(connector_outbox::Column::LockedUntil.lte(at)),
            )
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected)
    }

    /// Requeues every `processing` connector outbox row left over from an unclean shutdown back to `pending`.
    pub async fn recover_processing_outbox(&self) -> DbResult<u64> {
        let res = Update::many(connector_outbox::Entity)
            .col_expr(connector_outbox::Column::State, Expr::value(DbConnectorOutboxState::Pending))
            .col_expr(connector_outbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .filter(connector_outbox::Column::State.eq(DbConnectorOutboxState::Processing))
            .exec(self.db.write_conn())
            .await?;
        Ok(res.rows_affected)
    }

    pub async fn withdraw(&self, message: &str) -> DbResult<()> {
        Update::many(connector_outbox::Entity)
            .col_expr(connector_outbox::Column::State, Expr::value(DbConnectorOutboxState::Dropped))
            .col_expr(connector_outbox::Column::Error, Expr::value("withdrawn"))
            .col_expr(connector_outbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .filter(connector_outbox::Column::MessageId.eq(message))
            .filter(connector_outbox::Column::State.eq(DbConnectorOutboxState::Pending))
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    pub async fn sent(&self, rows: &[i64], at: i64, ext: &str) -> DbResult<()> {
        if rows.is_empty() {
            return Ok(());
        }
        with_write_tx(&self.db, async |tx| {
            Update::many(connector_outbox::Entity)
                .col_expr(connector_outbox::Column::State, Expr::value(DbConnectorOutboxState::Sent))
                .col_expr(connector_outbox::Column::SentAt, Expr::value(Some(at)))
                .col_expr(connector_outbox::Column::ExtId, Expr::value(nonempty(ext)))
                .col_expr(connector_outbox::Column::Error, Expr::value(Option::<String>::None))
                .col_expr(connector_outbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
                .filter(connector_outbox::Column::Seq.is_in(rows.iter().copied()))
                .exec(tx)
                .await?;
            Ok(())
        })
        .await
    }

    pub async fn not_sent(&self, rows: &[i64], error: &str) -> DbResult<()> {
        if rows.is_empty() {
            return Ok(());
        }
        Update::many(connector_outbox::Entity)
            .col_expr(connector_outbox::Column::State, Expr::value(DbConnectorOutboxState::Pending))
            .col_expr(connector_outbox::Column::LockedUntil, Expr::value(Option::<i64>::None))
            .col_expr(connector_outbox::Column::Error, Expr::value(nonempty(error)))
            .filter(connector_outbox::Column::Seq.is_in(rows.iter().copied()))
            .filter(connector_outbox::Column::State.is_in([DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing]))
            .exec(self.db.write_conn())
            .await?;
        Ok(())
    }

    pub async fn message_of_ext(&self, id: ConnectorID, ext: &str) -> DbResult<Option<String>> {
        if let Some(row) = connector_outbox::Entity::find()
            .filter(connector_outbox::Column::Connector.eq(id.as_str()))
            .filter(connector_outbox::Column::ExtId.eq(ext))
            .one(self.db.read_conn())
            .await?
        {
            return Ok(Some(row.message_id));
        }
        let row = connector_inbound::Entity::find()
            .filter(connector_inbound::Column::Connector.eq(id.as_str()))
            .filter(connector_inbound::Column::ExtId.eq(ext))
            .filter(connector_inbound::Column::MessageId.is_not_null())
            .one(self.db.read_conn())
            .await?;
        Ok(row.and_then(|r| r.message_id))
    }

    pub async fn prune(&self, before: i64) -> DbResult<()> {
        connector_inbound::Entity::delete_many()
            .filter(connector_inbound::Column::Delivered.eq(true))
            .filter(connector_inbound::Column::CreatedAt.lt(before))
            .exec(self.db.write_conn())
            .await?;
        connector_outbox::Entity::delete_many()
            .filter(connector_outbox::Column::State.is_not_in([DbConnectorOutboxState::Pending, DbConnectorOutboxState::Processing]))
            .filter(connector_outbox::Column::CreatedAt.lt(before))
            .exec(self.db.write_conn())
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

macro_rules! delegate_connector {
    (
        owned {
            $(fn $ofn:ident(&self $(, $oarg:ident : $oty:ty)*) -> $oret:ty => $osvc:ident;)*
        }
        borrowed {
            $(fn $bfn:ident<'a>(&'a self $(, $barg:ident : $bty:ty)*) -> $bret:ty => $bsvc:ident;)*
        }
    ) => {
        $(
            fn $ofn(&self $(, $oarg : $oty)*) -> BoxFuture<'_, Result<$oret, ApiError>> {
                Box::pin(async move { self.connector.$osvc($($oarg),*).await.map_err(internal_db) })
            }
        )*
        $(
            fn $bfn<'a>(&'a self $(, $barg : $bty)*) -> BoxFuture<'a, Result<$bret, ApiError>> {
                Box::pin(async move { self.connector.$bsvc($($barg),*).await.map_err(internal_db) })
            }
        )*
    };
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

    delegate_connector! {
        owned {
            fn account_async(&self, id: ConnectorID) -> Option<ConnectorAccountRow> => account;
            fn pause_async(&self, id: ConnectorID, until: Option<i64>) -> () => pause;
            fn pending_inbound_async(&self, id: ConnectorID) -> Vec<ConnectorInboundRow> => pending_inbound;
            fn pending_outgoing_async(&self, id: ConnectorID) -> Vec<ConnectorOutgoingRow> => pending_outgoing;
            fn count_pending_async(&self, id: ConnectorID) -> i64 => count_pending;
            fn reclaim_expired_outbox_async(&self, at: i64) -> u64 => reclaim_expired_outbox;
            fn prune_async(&self, before: i64) -> () => prune;
        }
        borrowed {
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
}
