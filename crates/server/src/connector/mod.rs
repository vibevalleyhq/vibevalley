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

pub use adapter::{ConnectorHost, ConnectorStore, InboundDispatch, InboundHandled};
pub use service::{Connector, Options, Vendors, app_of};
use v_core::task::TaskGroup;
use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, ConnectorStatus};

use crate::context::Context;
use crate::service::connector::{ConnectorEnv, SqlConnectorStore};

struct ServerConnectorEnv {
    ctx: Arc<Context>,
}

impl ConnectorEnv for ServerConnectorEnv {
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
}

/// Opens the [`Connector`] backed by `ctx.service.connector`.
pub async fn open_connector(ctx: Arc<Context>, options: Options, host: Arc<dyn ConnectorHost>) -> Result<Arc<Connector>, ApiError> {
    let store = SqlConnectorStore::new(ctx.service.connector.clone(), ServerConnectorEnv { ctx });
    Connector::open(Arc::new(store), options, host).await
}
