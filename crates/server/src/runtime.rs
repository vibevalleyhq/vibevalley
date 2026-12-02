//! Thin server adapter for [`vibevalley_execution::runtime`], bridging [`Runtime`]
//! to `Context`, `Storage`, and [`SqlRuntimeHost`].

use std::collections::{BTreeMap, HashSet};
use std::path::Path;
use std::sync::Arc;

use tokio::sync::broadcast;
use vibevalley_core::{LiveSessionOverlay, LiveSessionSnapshot, SliceMask};
pub use vibevalley_execution::runtime::*;
use vibevalley_kit::task::TaskGroup;
use vibevalley_oar::Registry;
use vibevalley_protocol::{ApiError, LiveEvent, Millis, Phase, SessionEvent, SliceKind};

use crate::context::{Context, SliceSubscription};
use crate::repo::Repo;
use crate::service::session::{RuntimeEnv, SqlRuntimeHost};
use crate::storage::Storage;

pub struct ServerRepoResolver(pub Arc<Repo>);

impl WorkspaceRepoResolver for ServerRepoResolver {
    fn root(&self) -> &Path {
        self.0.root()
    }

    fn origin_url_async<'a>(&'a self, name: &'a str) -> RuntimeBoxFuture<'a, Option<String>> {
        Box::pin(self.0.origin_url_async(name))
    }

    fn house_rules_async<'a>(&'a self) -> RuntimeBoxFuture<'a, String> {
        Box::pin(self.0.house_rules_async())
    }

    fn infer_name_for_dir_async<'a>(&'a self, dir: &'a Path) -> RuntimeBoxFuture<'a, Option<String>> {
        Box::pin(self.0.infer_name_for_dir_async(dir))
    }

    fn exists_async<'a>(&'a self, name: &'a str) -> RuntimeBoxFuture<'a, bool> {
        Box::pin(async move { self.0.find_async(name).await.is_some() })
    }
}

pub fn repo_resolver(repo: Arc<Repo>) -> Arc<dyn WorkspaceRepoResolver> {
    Arc::new(ServerRepoResolver(repo))
}

struct ServerSessionsSliceSubscription(SliceSubscription);

impl SessionsSliceSubscription for ServerSessionsSliceSubscription {
    fn changed<'a>(&'a mut self) -> RuntimeBoxFuture<'a, bool> {
        Box::pin(self.0.changed())
    }
}

struct ServerRuntimeEnv {
    ctx: Arc<Context>,
    storage: Option<Arc<Storage>>,
}

impl RuntimeEnv for ServerRuntimeEnv {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn spawn(&self, name: &'static str, fut: RuntimeBoxFuture<'static, ()>) -> tokio::task::JoinHandle<()> {
        self.ctx.spawn(name, fut)
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn live_session(&self, id: &str) -> Option<LiveSessionSnapshot> {
        self.ctx.live.session(id)
    }

    fn live_session_phase(&self, id: &str) -> Option<Phase> {
        self.ctx.live.session_phase(id)
    }

    fn live_session_overlay(&self, id: &str) -> Option<LiveSessionOverlay> {
        self.ctx.live.session_overlay(id)
    }

    fn live_core_session_overlays(&self) -> BTreeMap<String, LiveSessionOverlay> {
        self.ctx.live.core_session_overlays()
    }

    fn live_set_session(&self, id: String, snap: LiveSessionSnapshot) {
        self.ctx.live.set_session(id, snap);
    }

    fn live_remove_session(&self, id: &str) {
        self.ctx.live.remove_session(id);
    }

    fn live_update_session(&self, id: &str, f: Box<dyn FnOnce(&mut LiveSessionSnapshot) + Send>) {
        self.ctx.live.update_session(id, f);
    }

    fn live_publish_session_event(&self, at: Millis, id: String, event: SessionEvent) {
        self.ctx.live.publish_session_event(at, id, event);
    }

    fn live_subscribe(&self) -> broadcast::Receiver<LiveEvent> {
        self.ctx.live.subscribe_live()
    }

    fn subscribe_sessions_slice(&self) -> Box<dyn SessionsSliceSubscription> {
        Box::new(ServerSessionsSliceSubscription(self.ctx.feed.subscribe(SliceKind::Sessions)))
    }

    fn keep_tool_image_async<'a>(
        &'a self,
        bytes: Vec<u8>,
        filename: String,
        media_type: String,
    ) -> RuntimeBoxFuture<'a, Option<std::result::Result<String, String>>> {
        Box::pin(async move {
            let storage = self.storage.as_ref()?;
            Some(storage.keep_async(bytes, filename, media_type).await.map(|att| att.id).map_err(|e| e.message))
        })
    }

    fn attachment_file_async<'a>(&'a self, id: &'a str) -> RuntimeBoxFuture<'a, Option<std::result::Result<(String, String), ApiError>>> {
        Box::pin(async move {
            let storage = self.storage.as_ref()?;
            Some(storage.file_async(id).await.map(|f| (f.path, f.r#type)))
        })
    }

    fn outbox_wake(&self) {
        self.ctx.outbox.wake();
    }
}

pub fn runtime_host(ctx: Arc<Context>, storage: Option<Arc<Storage>>) -> Arc<dyn RuntimeHost> {
    let service = ctx.service.clone();
    Arc::new(SqlRuntimeHost::new(service, ServerRuntimeEnv { ctx, storage }))
}

pub async fn open_runtime_async(
    ctx: Arc<Context>,
    storage: Option<Arc<Storage>>,
    drivers: Arc<dyn SessionDriver>,
    config: RuntimeConfig,
) -> Result<(Arc<Runtime>, Opened)> {
    Runtime::open_async(runtime_host(ctx, storage), drivers, config).await
}

pub async fn open_runtime_with_paused_async(
    ctx: Arc<Context>,
    storage: Option<Arc<Storage>>,
    drivers: Arc<dyn SessionDriver>,
    config: RuntimeConfig,
    paused_issues: &HashSet<String>,
) -> Result<(Arc<Runtime>, Opened)> {
    Runtime::open_with_paused_async(runtime_host(ctx, storage), drivers, config, paused_issues).await
}

pub async fn open_runtime_with_registry_async(
    ctx: Arc<Context>,
    storage: Option<Arc<Storage>>,
    registry: Arc<Registry>,
    config: RuntimeConfig,
) -> Result<(Arc<Runtime>, Opened)> {
    Runtime::open_with_registry_async(runtime_host(ctx, storage), registry, config).await
}

#[cfg(test)]
#[path = "runtime_tests.rs"]
mod tests;
