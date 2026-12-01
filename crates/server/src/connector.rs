//! Server adapter for [`vibevalley_work::connector`], bridging [`Connector`] to
//! `Context` and `ctx.service.connector`.

use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, ConnectorID, ConnectorStatus};
use vibevalley_work::connector::adapter::BoxFuture;
pub use vibevalley_work::connector::*;
use vibevalley_work::store_types::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};

use crate::context::Context;
use crate::service::internal_db;

struct ServerConnectorStore {
    ctx: Arc<Context>,
}

impl ConnectorStore for ServerConnectorStore {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn upsert_live_connector(&self, status: ConnectorStatus) -> bool {
        self.ctx.live.upsert_connector(status)
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn account_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Option<ConnectorAccountRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.account(id).await.map_err(internal_db) })
    }

    fn connect_async<'a>(
        &'a self,
        id: ConnectorID,
        secrets: &'a str,
        user: &'a str,
        pair_code: Option<&'a str>,
        at: i64,
        retired: &'a str,
    ) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            self.ctx
                .service
                .connector
                .connect(id, secrets, user, pair_code, at, retired)
                .await
                .map_err(internal_db)
        })
    }

    fn disconnect_async<'a>(&'a self, id: ConnectorID, retired: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.disconnect(id, retired).await.map_err(internal_db) })
    }

    fn pause_async(&self, id: ConnectorID, until: Option<i64>) -> BoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.pause(id, until).await.map_err(internal_db) })
    }

    fn paired_async<'a>(&'a self, id: ConnectorID, from: &'a str, ext_id: &'a str, reply: &'a str, at: i64) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.paired(id, from, ext_id, reply, at).await.map_err(internal_db) })
    }

    fn replied_async<'a>(&'a self, id: ConnectorID, reply: &'a str, at: i64) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.replied(id, reply, at).await.map_err(internal_db) })
    }

    fn set_channel_async<'a>(&'a self, id: ConnectorID, channel: Option<&'a str>) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.set_channel(id, channel).await.map_err(internal_db) })
    }

    fn accept_async<'a>(&'a self, id: ConnectorID, messages: &'a [ConnectorInboundRow], cursor: &'a str, at: i64) -> BoxFuture<'a, Result<bool, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.accept(id, messages, cursor, at).await.map_err(internal_db) })
    }

    fn pending_inbound_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Vec<ConnectorInboundRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.pending_inbound(id).await.map_err(internal_db) })
    }

    fn delivered_async<'a>(&'a self, id: ConnectorID, ext: &'a str, message: Option<&'a str>) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.delivered(id, ext, message).await.map_err(internal_db) })
    }

    fn add_outgoing_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], at: i64) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.add_outgoing(id, message, pieces, at).await.map_err(internal_db) })
    }

    fn add_outgoing_once_async<'a>(&'a self, id: ConnectorID, message: &'a str, pieces: &'a [String], at: i64) -> BoxFuture<'a, Result<bool, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.add_outgoing_once(id, message, pieces, at).await.map_err(internal_db) })
    }

    fn pending_outgoing_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<Vec<ConnectorOutgoingRow>, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.pending_outgoing(id).await.map_err(internal_db) })
    }

    fn count_pending_async(&self, id: ConnectorID) -> BoxFuture<'_, Result<i64, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.count_pending(id).await.map_err(internal_db) })
    }

    fn claim_outgoing_async<'a>(&'a self, rows: &'a [i64], at: i64, lease_ms: i64) -> BoxFuture<'a, Result<bool, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.claim_outgoing(rows, at, lease_ms).await.map_err(internal_db) })
    }

    fn reclaim_expired_outbox_async(&self, at: i64) -> BoxFuture<'_, Result<u64, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.reclaim_expired_outbox(at).await.map_err(internal_db) })
    }

    fn withdraw_async<'a>(&'a self, message: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.withdraw(message).await.map_err(internal_db) })
    }

    fn sent_async<'a>(&'a self, rows: &'a [i64], at: i64, ext: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.sent(rows, at, ext).await.map_err(internal_db) })
    }

    fn not_sent_async<'a>(&'a self, rows: &'a [i64], error: &'a str) -> BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.not_sent(rows, error).await.map_err(internal_db) })
    }

    fn message_of_ext_async<'a>(&'a self, id: ConnectorID, ext: &'a str) -> BoxFuture<'a, Result<Option<String>, ApiError>> {
        Box::pin(async move { self.ctx.service.connector.message_of_ext(id, ext).await.map_err(internal_db) })
    }

    fn prune_async(&self, before: i64) -> BoxFuture<'_, Result<(), ApiError>> {
        Box::pin(async move { self.ctx.service.connector.prune(before).await.map_err(internal_db) })
    }
}

/// Opens the [`Connector`] backed by `ctx.service.connector`.
pub async fn open_connector_async(ctx: Arc<Context>, options: Options, host: Arc<dyn ConnectorHost>) -> Result<Arc<Connector>, ApiError> {
    Connector::open_async(Arc::new(ServerConnectorStore { ctx }), options, host).await
}
