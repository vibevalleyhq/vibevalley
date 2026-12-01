//! Thin server adapter for [`vibevalley_execution::profile`].

use std::path::Path;
use std::sync::Arc;

use vibevalley_kit::task::TaskGroup;
use vibevalley_oar::Registry;
use vibevalley_protocol::NoticeLevel;

pub use vibevalley_execution::profile::*;

use crate::context::Context;

pub struct ServerProfileHost(pub Arc<Context>);

impl ProfileHost for ServerProfileHost {
    fn now(&self) -> i64 {
        self.0.now()
    }

    fn task(&self) -> &TaskGroup {
        &self.0.task
    }

    fn publish_runtime(&self, at: i64, runtime: vibevalley_protocol::RuntimeInfo) {
        self.0.live.publish_runtime(at, runtime);
    }

    fn publish_notice(&self, at: i64, level: NoticeLevel, message: String) {
        self.0.live.publish_notice(at, level, message);
    }
}

pub fn profile_host(ctx: Arc<Context>) -> Arc<dyn ProfileHost> {
    Arc::new(ServerProfileHost(ctx))
}

pub async fn open_profile_async(ctx: Arc<Context>, home: &Path, starters: &[String], registry: Arc<Registry>, probe: bool) -> std::io::Result<Arc<Profile>> {
    Profile::open_async(profile_host(ctx), home, starters, registry, probe).await
}

pub async fn open_profile_with_machines_async(
    ctx: Arc<Context>,
    home: &Path,
    starters: &[String],
    registry: Arc<Registry>,
    machines: Arc<vibevalley_machine::MachineRegistry>,
    probe: bool,
) -> std::io::Result<Arc<Profile>> {
    Profile::open_with_machines_async(profile_host(ctx), home, starters, registry, machines, probe).await
}
