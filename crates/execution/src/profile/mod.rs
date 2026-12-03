//! `agent.*`, `skill.*`, and `runtime.*`: agent profiles, skills, templates,
//! and the runtime fleet they execute on.

pub mod preset;
#[allow(clippy::module_inception)]
pub mod profile;
pub mod runtime;
pub mod text;

use std::path::Path;
use std::sync::Arc;

use vibevalley_core::error::{LookIn, missing};
use vibevalley_machine::MachineRegistry;
use vibevalley_oar::Registry;
use vibevalley_protocol::{
    Agent, AgentRegisterInput, AgentRole, AgentTemplate, AgentValidation, ApiError, Installation, PersonaMode, Preview, RuntimeInfo, RuntimeSettings, Skill,
};

pub use profile::ProfileStore;
pub use runtime::{ProfileHost, RuntimeFleet};

/// Agent profiles (`config.json`), skills, templates, and the runtime fleet.
pub struct Profile {
    pub store: Arc<ProfileStore>,
    pub fleet: Arc<RuntimeFleet>,
}

impl Profile {
    /// An issue's agent as the user wrote it: a profile's name becomes its
    /// id; anything else is kept as written.
    pub fn agent_key(&self, written: &str) -> String {
        let key = written.trim();
        if key.is_empty() {
            return String::new();
        }
        self.store.named(key).map(|a| a.id).unwrap_or_else(|| key.to_string())
    }
    /// Opens agent profiles under `home` and probes runtimes in `registry` when `background` is set.
    pub async fn open(
        host: Arc<dyn ProfileHost>,
        home: &Path,
        starters: &[String],
        registry: Arc<Registry>,
        background: bool,
    ) -> std::io::Result<Arc<Profile>> {
        let machines = Arc::new(MachineRegistry::with_local(registry.clone()));
        Self::open_with_machines(host, home, starters, registry, machines, background).await
    }

    /// Same as [`Self::open`], routing execution targets through a shared [`MachineRegistry`].
    pub async fn open_with_machines(
        host: Arc<dyn ProfileHost>,
        home: &Path,
        starters: &[String],
        registry: Arc<Registry>,
        machines: Arc<MachineRegistry>,
        background: bool,
    ) -> std::io::Result<Arc<Profile>> {
        let store = ProfileStore::open(home, starters).await?;
        let fleet = RuntimeFleet::new_with_machines(registry, machines, store.clone(), host, background);
        Ok(Arc::new(Profile { store, fleet }))
    }

    pub fn close(&self) {
        self.fleet.close();
    }

    pub fn all(&self) -> Vec<Agent> {
        self.store.all()
    }

    pub fn agents(&self) -> Vec<Agent> {
        self.store.agents()
    }

    pub fn managed_workers(&self) -> Vec<Agent> {
        self.store.managed_workers()
    }

    pub fn orchestrators(&self) -> Vec<Agent> {
        self.store.orchestrators()
    }

    pub fn is_orchestrator(&self, id: &str) -> bool {
        self.store.is_orchestrator(id)
    }

    pub fn agent(&self, id: &str) -> Option<Agent> {
        self.store.agent(id)
    }

    pub fn named(&self, key: &str) -> Option<Agent> {
        self.store.named(key)
    }

    pub fn skills(&self) -> Vec<Skill> {
        self.store.skills()
    }

    pub async fn templates(&self) -> Vec<AgentTemplate> {
        self.store.templates().await
    }

    pub fn runtimes(&self) -> Vec<RuntimeInfo> {
        self.fleet.runtimes()
    }

    pub async fn runtime_refresh(&self, id: &str) -> Result<RuntimeInfo, ApiError> {
        self.fleet.refresh(id).await.ok_or_else(|| no_runtime(id))
    }

    pub async fn runtime_setting_update(&self, id: &str, settings: RuntimeSettings) -> Result<RuntimeInfo, ApiError> {
        let fleet = self.fleet.clone();
        let id_owned = id.to_string();
        fleet.update(&id_owned, settings).await?.ok_or_else(|| no_runtime(id))
    }

    pub async fn runtime_setting_update_input(&self, r: vibevalley_protocol::RuntimeSettingUpdateInput) -> Result<RuntimeInfo, ApiError> {
        self.runtime_setting_update(
            &r.id,
            RuntimeSettings {
                enabled: r.enabled,
                bin_path: r.bin_path,
                default_model: r.default_model,
                default_effort: r.default_effort,
                env: r.env,
                daily_budget: r.daily_budget,
                max_working: r.max_working,
            },
        )
        .await
    }

    pub async fn agent_create(&self, a: Agent) -> Result<Agent, ApiError> {
        self.store.create(a).await
    }

    pub async fn agent_update(&self, a: Agent) -> Result<Agent, ApiError> {
        self.store.save(a).await
    }

    pub async fn agent_register(&self, input: AgentRegisterInput) -> Result<Agent, ApiError> {
        self.store.register_external(input).await
    }

    pub async fn agent_delete(&self, id: &str) -> Result<(), ApiError> {
        self.store.remove(id).await
    }

    pub fn agent_preview_delete(&self, id: &str) -> Result<Preview, ApiError> {
        self.store.preview_remove(id)
    }

    /// Returns the built-in default profile for `runtime` (e.g. `"antigravity"`).
    pub fn default_profile_for_runtime(&self, runtime: &str) -> Option<Agent> {
        self.store.default_profile_for_runtime(runtime)
    }

    /// Maps a local terminal/MCP caller hint (profile id, runtime id, CLI alias like `agy`, or User-Agent)
    /// to the corresponding [`Agent`] profile.
    pub fn resolve_external_caller(&self, hint: Option<&str>) -> Option<Agent> {
        let raw = hint?.trim();
        if raw.is_empty() {
            return None;
        }
        if let Some(exact) = self.store.agent(raw) {
            return Some(exact);
        }
        let lower = raw.to_ascii_lowercase();
        let runtime = if lower == "agy" || lower.contains("antigravity") {
            Some("antigravity")
        } else if lower.contains("claude") {
            Some("claude")
        } else if lower.contains("codex") {
            Some("codex")
        } else if lower.contains("opencode") {
            Some("opencode")
        } else if lower.contains("qwen") {
            Some("qwen")
        } else if lower.contains("qoder") {
            Some("qoder")
        } else if lower.contains("codebuddy") {
            Some("codebuddy")
        } else if lower.contains("grok") {
            Some("grok")
        } else if lower.contains("kimi") {
            Some("kimi")
        } else {
            None
        };
        runtime.and_then(|rt| self.store.default_profile_for_runtime(rt))
    }

    pub async fn agent_template_install(&self, id: &str, runtime: Option<&str>) -> Result<Agent, ApiError> {
        let override_cfg = self
            .store
            .template_of(id)
            .await
            .and_then(|item| resolve_install_runtime(&self.fleet, &item, runtime));
        self.store.install_template_with_runtime(id, override_cfg).await
    }

    pub async fn agent_template_update(&self, agent: &str) -> Result<Agent, ApiError> {
        self.store.update_from_template(agent).await
    }

    pub async fn agent_template_add(&self, path: &str) -> Result<AgentTemplate, ApiError> {
        self.store.add_template(path).await
    }

    pub async fn agent_template_delete(&self, id: &str) -> Result<(), ApiError> {
        self.store.remove_template(id).await
    }

    pub async fn agent_template_preview_delete(&self, id: &str) -> Result<Preview, ApiError> {
        self.store.preview_remove_template(id).await
    }

    pub async fn skill_create(&self, skill: Skill) -> Result<Skill, ApiError> {
        self.store.create_skill(skill).await
    }

    pub async fn skill_update(&self, skill: Skill) -> Result<Skill, ApiError> {
        self.store.save_skill(skill).await
    }

    pub async fn skill_delete(&self, id: &str) -> Result<(), ApiError> {
        self.store.remove_skill(id).await
    }

    pub fn skill_preview_delete(&self, id: &str) -> Result<Preview, ApiError> {
        self.store.preview_remove_skill(id)
    }

    pub async fn validate(&self, agents: &[Agent]) -> Vec<AgentValidation> {
        let mut out = Vec::with_capacity(agents.len());
        for a in agents {
            out.push(AgentValidation {
                id: a.id.clone(),
                problems: self.fleet.problems_of(a).await,
            });
        }
        out
    }
}

fn no_runtime(id: &str) -> ApiError {
    missing(format!("runtime {id}"), LookIn::Runtime)
}

/// Resolves which runtime and persona mode a template install should use:
/// honors an explicit runtime override when given, otherwise keeps the
/// template's runtime when available & enabled, else picks the first
/// available & enabled runtime in the fleet and adjusts `persona_mode` if that
/// runtime refuses system prompts.
fn resolve_install_runtime(fleet: &Arc<RuntimeFleet>, template: &AgentTemplate, requested: Option<&str>) -> Option<(String, PersonaMode)> {
    if template.role == AgentRole::Orchestrator {
        return None;
    }
    let runtimes = fleet.runtimes();
    let is_usable = |r: &RuntimeInfo| r.settings.enabled && matches!(r.installation, Installation::Available(_));
    let runtime = requested.map(str::trim).filter(|s| !s.is_empty()).map(str::to_string).unwrap_or_else(|| {
        if runtimes.iter().any(|r| r.id == template.runtime && is_usable(r)) {
            template.runtime.clone()
        } else {
            runtimes
                .iter()
                .find(|r| is_usable(r))
                .map(|r| r.id.clone())
                .unwrap_or_else(|| template.runtime.clone())
        }
    });
    let refused = runtimes
        .iter()
        .find(|r| r.id == runtime)
        .map(|r| r.support.refused.clone())
        .unwrap_or_else(|| preset::support_of(&runtime).refused);
    let persona_mode = if template.persona_mode != PersonaMode::Prompt
        && (refused.contains_key(&vibevalley_protocol::SessionOption::AppendSystemPrompt)
            || refused.contains_key(&vibevalley_protocol::SessionOption::SystemPrompt))
    {
        PersonaMode::Prompt
    } else {
        template.persona_mode
    };
    Some((runtime, persona_mode))
}
