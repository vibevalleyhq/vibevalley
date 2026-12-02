//! Server adapter for [`vibevalley_work::connector`], bridging [`Connector`] to
//! `Context` and [`SqlConnectorStore`].

use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::task::TaskGroup;
use vibevalley_protocol::{ApiError, ConnectorStatus};
pub use vibevalley_work::connector::*;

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
pub async fn open_connector_async(ctx: Arc<Context>, options: Options, host: Arc<dyn ConnectorHost>) -> Result<Arc<Connector>, ApiError> {
    let store = SqlConnectorStore::new(ctx.service.connector.clone(), ServerConnectorEnv { ctx });
    Connector::open_async(Arc::new(store), options, host).await
}
