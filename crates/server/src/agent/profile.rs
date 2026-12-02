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

pub(crate) mod prompts {
    use std::sync::LazyLock;

    use serde::Deserialize;

    #[derive(Deserialize)]
    pub(crate) struct DrivePrompts {
        pub(crate) skills_section: String,
        pub(crate) house_head: String,
        pub(crate) zh_label: String,
        pub(crate) memory_recall: String,
        pub(crate) draft_prefix: String,
    }

    #[derive(Deserialize)]
    pub(crate) struct McpPrompts {
        pub(crate) mode_execution: String,
        pub(crate) mode_drafting: String,
        pub(crate) mode_read_only_answer: String,
        pub(crate) mode_read_only_review: String,
        pub(crate) mode_read_only_collaborator: String,
        pub(crate) mode_read_only_err: String,
        pub(crate) unknown_uri: String,
        pub(crate) forbidden_uri: String,
        pub(crate) missing_uri: String,
        pub(crate) snapshot_missing: String,
        pub(crate) snapshot_too_large: String,
        pub(crate) negative_offset: String,
        pub(crate) unknown_caller: String,
        pub(crate) failed_prefix: String,
        pub(crate) failed_wrap: String,
    }

    #[derive(Deserialize)]
    pub(crate) struct RuntimePrompts {
        pub(crate) drive: DrivePrompts,
        pub(crate) mcp: McpPrompts,
    }

    static RUNTIME_PROMPTS: LazyLock<RuntimePrompts> =
        LazyLock::new(|| serde_json::from_str(include_str!("../../assets/agent/runtime_prompts.json")).expect("valid agent/runtime_prompts.json"));

    pub(crate) fn runtime_prompts() -> &'static RuntimePrompts {
        &RUNTIME_PROMPTS
    }

    pub(crate) fn render(template: &str, vars: &[(&str, &str)]) -> String {
        let mut out = String::with_capacity(template.len());
        let mut rest = template;
        while let Some(start) = rest.find('{') {
            out.push_str(&rest[..start]);
            let after = &rest[start + 1..];
            if let Some(end) = after.find('}') {
                let key = &after[..end];
                if let Some((_, val)) = vars.iter().find(|(k, _)| *k == key) {
                    out.push_str(val);
                    rest = &after[end + 1..];
                    continue;
                }
            }
            out.push('{');
            rest = after;
        }
        out.push_str(rest);
        out
    }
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
