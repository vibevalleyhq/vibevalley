//! External IM protocol adapters (`connector/`): WeChat, Feishu, and QQ
//! login/pairing lifecycle, durable inbox/outbox delivery, and per-app text formatting.
//!
//! Zero direct dependency on `channel/`, `issue/`, or `runtime/`. Cross-domain
//! channel forwarding, personal notification routing (`NotifyRouter`), and
//! quote-reply action execution live in `orchestration/`.

pub mod adapter;
pub mod bridge;
mod feishu;
mod qq;
pub mod render;
mod service;
mod weixin;

use std::sync::Arc;

pub use adapter::{BoxFuture, ConnectorHost, ConnectorStore, InboundDispatch, InboundHandled};
pub use service::{Connector, Options, Vendors, app_of};
use v_core::task::TaskGroup;
use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, ConnectorID, ConnectorStatus};

use crate::context::Context;
use crate::service::connector::{ConnectorAccountRow, ConnectorInboundRow, ConnectorOutgoingRow};
use crate::service::internal_db;

struct ServerConnectorStore {
    ctx: Arc<Context>,
}

macro_rules! delegate_connector_store {
    () => {};
    (fn $method:ident <$lt:lifetime> (& $self_lt:lifetime self $(, $arg:ident : $arg_ty:ty)* ) -> $ret:ty => $svc_method:ident; $($rest:tt)*) => {
        fn $method <$lt> (& $self_lt self $(, $arg : $arg_ty)* ) -> BoxFuture<$lt, Result<$ret, ApiError>> {
            Box::pin(async move {
                self.ctx.service.connector.$svc_method($($arg),*).await.map_err(internal_db)
            })
        }
        delegate_connector_store!($($rest)*);
    };
    (fn $method:ident (& self $(, $arg:ident : $arg_ty:ty)* ) -> $ret:ty => $svc_method:ident; $($rest:tt)*) => {
        fn $method (& self $(, $arg : $arg_ty)* ) -> BoxFuture<'_, Result<$ret, ApiError>> {
            Box::pin(async move {
                self.ctx.service.connector.$svc_method($($arg),*).await.map_err(internal_db)
            })
        }
        delegate_connector_store!($($rest)*);
    };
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

    delegate_connector_store! {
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

/// Opens the [`Connector`] backed by `ctx.service.connector`.
pub async fn open_connector(ctx: Arc<Context>, options: Options, host: Arc<dyn ConnectorHost>) -> Result<Arc<Connector>, ApiError> {
    Connector::open(Arc::new(ServerConnectorStore { ctx }), options, host).await
}
