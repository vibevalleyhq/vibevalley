use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Weak};

use tokio::sync::{Notify, mpsc};
use v_agent::extensions::governance::Permissions;
use v_agent::{ModelClient, RoutedModelClient};
use v_core::sync::Mutex;
use v_core::sync::Snapshot;
use vibevalley_core::SliceMask;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ExecutionPolicy, NoticeLevel, ORCHESTRATOR_RUNTIME, ProviderConnectionAdapter, ProviderScene, Session, SessionController};

use super::execution::{Execution, PendingExecution};
use super::inbox::RuntimeInboxObserver;
use super::mcp;
use super::types::Instance;
use crate::agent::memory::Memory;
use crate::agent::profile::Profile;
use crate::agent::runtime::Runtime;
use crate::agent::tool::{Route, ToolRegistry};
use crate::channel::Chat;
use crate::context::Context;
use crate::issue::Board;
use crate::note::Manager as NoteManager;
use crate::repo::Repo;
use crate::setting::{Setting, Use};

const DEFAULT_MODEL: &str = "deepseek-flash";
const SKILLS: include_dir::Dir = include_dir::include_dir!("$CARGO_MANIFEST_DIR/assets/orchestrator/skills");

const REPLY_PORT_CAPACITY: usize = 64;

/// A live answer: the turn's words as they are said, ending with the turn.
/// Dropped, it stops waiting.
pub struct Reply {
    pub(super) id: String,
    pub(super) words: mpsc::Receiver<String>,
    pub(super) orchestrator: Weak<Orchestrator>,
}

impl Reply {
    /// The next words, none once the turn is over or nothing came in `wait`.
    pub async fn next(&mut self, wait: std::time::Duration) -> Option<String> {
        v_core::task::timeout(wait, self.words.recv()).await.ok().flatten()
    }

    /// Everything said until the turn ends, or what came within `wait` of each other.
    pub async fn whole(&mut self, wait: std::time::Duration) -> String {
        let mut said = vec![];
        while let Some(words) = self.next(wait).await {
            said.push(words);
        }
        said.join("\n").trim().to_string()
    }
}

impl Drop for Reply {
    fn drop(&mut self) {
        if let Some(o) = self.orchestrator.upgrade() {
            o.state.lock().ports.remove(&self.id);
        }
    }
}

#[derive(Default)]
pub(super) struct OrchestratorState {
    pub(super) instances: HashMap<String, Arc<Instance>>,
    /// The live answers not yet taken by a turn.
    pub(super) ports: HashMap<String, mpsc::Sender<String>>,
}

pub struct Orchestrator {
    pub(super) me: Weak<Orchestrator>,
    pub(super) ctx: Arc<Context>,
    pub(super) tool: Arc<ToolRegistry>,
    pub(super) profile: Arc<Profile>,
    pub(super) chat: Arc<Chat>,
    pub(super) issue: Arc<Board>,
    pub(super) runtime: Arc<Runtime>,
    pub(super) repo: Arc<Repo>,
    pub(super) memory: Arc<Memory>,
    pub(super) note: Arc<NoteManager>,
    pub(super) home: PathBuf,
    pub(super) setting: Arc<Setting>,
    pub(super) client: Option<Arc<dyn ModelClient>>,
    pub(super) state: Mutex<OrchestratorState>,
    pub execution: Execution,
    pub(super) mcp: mcp::ProfileServers,
    pub(super) closed: AtomicBool,
}

/// Dependencies required to open [`Orchestrator`].
pub struct Parts {
    pub ctx: Arc<Context>,
    pub pending_execution: Option<PendingExecution>,
    pub permissions: Permissions,
    pub tool: Arc<ToolRegistry>,
    pub profile: Arc<Profile>,
    pub chat: Arc<Chat>,
    pub issue: Arc<Board>,
    pub runtime: Arc<Runtime>,
    pub repo: Arc<Repo>,
    pub memory: Arc<Memory>,
    pub note: Arc<NoteManager>,
    pub home: PathBuf,
    /// Settings & provider routing store, read at each turn.
    pub setting: Arc<Setting>,
    /// Talks to this model instead of routed providers (tests).
    pub client: Option<Arc<dyn ModelClient>>,
}

impl Orchestrator {
    /// Starts projecting durable `pi.inbox` alerts into `ctx.live` and `SliceMask::INBOX`.
    pub async fn start_inbox_observer(&self) -> v_agent::durable::Result<()> {
        RuntimeInboxObserver::start(self.execution.store(), &self.ctx).await
    }

    pub async fn ensure_open(&self) {
        for a in self.profile.orchestrators() {
            self.keep_on_duty(&a).await;
        }
    }

    async fn ensure_skills_dir(&self, id: &str) {
        let skills_dir = self.home.join("agent").join(id).join("skills");
        if tokio::fs::try_exists(&skills_dir).await.unwrap_or(false) {
            return;
        }
        let _ = tokio::fs::create_dir_all(&skills_dir).await;
        let _ = v_core::task::blocking(move || SKILLS.extract(&skills_dir)).await;
    }

    /// `keepOnDuty`: ensures an orchestrator's standing session is persisted.
    pub(super) async fn keep_on_duty(&self, a: &vibevalley_protocol::Agent) {
        self.ensure_skills_dir(&a.id).await;
        let name = if a.name.trim().is_empty() {
            t("server.channel.name.orchestrator", &[])
        } else {
            a.name.trim().to_string()
        };
        let kept = self.ctx.service.session.get(&a.id).await.ok().flatten();
        if kept.as_ref().is_some_and(|k| k.name == name) {
            return;
        }
        let at = self.ctx.now();
        let session = match kept {
            Some(k) => Session { name, ..k },
            None => {
                let mut s = Session::new(&a.id, SessionController::Daemon, name, ORCHESTRATOR_RUNTIME, ExecutionPolicy::SandboxDir, at);
                s.profile = Some(a.id.clone());
                s.brief = a.duty.clone();
                s.cwd = None;
                s
            }
        };
        if let Err(e) = self.runtime.upsert_orchestrator(&session).await {
            self.ctx.live.publish_notice(at, NoticeLevel::Warn, e.to_string());
            return;
        }
        self.ctx.mark_dirty(SliceMask::SESSIONS | SliceMask::BOARD | SliceMask::FARM);
    }

    /// The orchestrator `agent` names, or the default one.
    pub(super) fn target(&self, agent: Option<&str>) -> String {
        match agent {
            Some(a) if self.profile.is_orchestrator(a) => a.to_string(),
            _ => vibevalley_protocol::DEFAULT_ORCHESTRATOR.to_string(),
        }
    }

    pub(super) fn route_of(&self, id: &str) -> Arc<Snapshot<Route>> {
        if let Some(i) = self.state.lock().instances.get(id) {
            return i.route.clone();
        }
        Arc::new(Snapshot::new(Route {
            channel: self.chat.default_channel(),
            ..Route::default()
        }))
    }

    pub(super) fn get_or_insert_instance(&self, id: &str) -> (Arc<Instance>, bool) {
        let mut state = self.state.lock();
        if let Some(i) = state.instances.get(id) {
            return (i.clone(), false);
        }
        let me = Arc::new(Instance {
            id: id.to_string(),
            pending: AtomicBool::new(false),
            more: Arc::new(Notify::new()),
            route: Arc::new(Snapshot::new(Route {
                channel: self.chat.default_channel(),
                ..Route::default()
            })),
            shown: Snapshot::new(String::new()),
            state: Mutex::default(),
        });
        state.instances.insert(id.to_string(), me.clone());
        (me, true)
    }

    pub(super) fn open_port(self: &Arc<Self>) -> Reply {
        let id = uuid::Uuid::new_v4().to_string();
        let (tx, words) = mpsc::channel(REPLY_PORT_CAPACITY);
        self.state.lock().ports.insert(id.clone(), tx);
        Reply {
            id,
            words,
            orchestrator: Arc::downgrade(self),
        }
    }

    /// `stop`: ends its turn under way and drops what waits for it.
    pub async fn stop(&self, agent: Option<&str>) {
        let id = self.target(agent);
        let Some(me) = self.state.lock().instances.get(&id).cloned() else { return };
        me.pending.store(false, Ordering::SeqCst);
        let _ = self.execution.stop(&id).await;
    }
}

/// Typed error returned when an agent's configured `provider/model` string cannot be resolved.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{}", t("server.orchestrator.unknownProvider", &[("configured", self.0.as_str().into())]))]
pub(super) struct UnknownProviderError(pub String);

impl Orchestrator {
    pub(super) fn model_of(&self, id: &str) -> Result<String, UnknownProviderError> {
        let configured = self.profile.agent(id).map(|a| a.model.trim().to_string()).unwrap_or_default();
        if configured.is_empty() {
            if let Some(binding) = self.setting.providers().binding(Use::Orchestrator) {
                return Ok(format!("{}/{}", binding.connection, binding.model));
            }
            return Ok(DEFAULT_MODEL.into());
        }
        match configured.split_once('/') {
            None => Ok(configured),
            Some((prefix, model)) => {
                let prefix = prefix.trim();
                let providers = self.setting.providers();
                let known = prefix == "deepseek"
                    || providers.connections.iter().any(|c| c.id == prefix || c.adapter.as_str() == prefix)
                    || ProviderConnectionAdapter::ALL.iter().any(|a| a.as_str() == prefix);
                if !known || model.trim().is_empty() {
                    return Err(UnknownProviderError(configured));
                }
                Ok(configured)
            }
        }
    }

    pub(super) fn client(&self) -> Arc<dyn ModelClient> {
        self.client.clone().unwrap_or_else(|| {
            let setting = self.setting.clone();
            Arc::new(RoutedModelClient::new(Arc::new(move |requested| {
                setting.resolve_routed_plan(ProviderScene::Orchestrator, requested)
            })))
        })
    }
}
