//! External IM protocol adapters (`connector/`): WeChat, Feishu, and QQ
//! login/pairing lifecycle, durable inbox/outbox delivery, and per-app text formatting.
//!
//! Zero direct dependency on `channel/`, `issue/`, or `runtime/`. Cross-domain
//! channel forwarding, personal notification routing (`NotifyRouter`), and
//! quote-reply action execution live in `orchestration/`.

pub mod adapter;
pub mod bridge;
mod bridge_worker;
mod feishu;
mod qq;
pub mod render;
mod service;
mod weixin;

use std::sync::Arc;

pub use adapter::{BoxFuture, ConnectorHost, InboundDispatch, InboundHandled};
pub use service::{Connector, Options, Vendors, app_of};
use vibevalley_protocol::ApiError;

use crate::context::Context;

/// Opens the [`Connector`] backed by `ctx.service.connector`.
pub async fn open_connector(ctx: Arc<Context>, options: Options, host: Arc<dyn ConnectorHost>) -> Result<Arc<Connector>, ApiError> {
    Connector::open(ctx, options, host).await
}
