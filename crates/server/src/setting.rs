//! `setting.*`: the farm's settings file (`<home>/settings.json`), read once
//! into `Stored` and written whole on each change; keys are `Secret`s,
//! shown by hint only; the voice's settings over their defaults; and each
//! feature's readiness.

use std::collections::HashSet;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use parking_lot::Mutex;
use serde::{Deserialize, Serialize};
use vibevalley_agent::{OpenAiDialect, Price, ProviderEndpoint, ResolvedTarget, RoutedPlan, SearchProviderKind, SearchSettings, register_dynamic_price};
use vibevalley_i18n::t;
use vibevalley_protocol::{
    ApiError, BizCode, Feature, KeySource, KeyStatus, LitFalse, LitTrue, Locale, MemorySource, MemorySourceKind, Missing, ModelCapability, ProviderBinding,
    ProviderConnection, ProviderConnectionAdapter, ProviderModel, ProviderScene, ProviderScenePolicy, ProviderStatus, ProviderVerification, Readiness,
    SettingsStatus, SettingsUpdate, SettingsUpdateVoice, SpacePaths, UserProfile, Validation, VoiceSettings, WebSearchConfig, WebSearchEngine,
};

pub const MOSS: &str = "https://api.mosi.cn/v1";

pub fn default_base_url(adapter: ProviderConnectionAdapter) -> &'static str {
    match adapter {
        ProviderConnectionAdapter::DeepSeek => "https://api.deepseek.com",
        ProviderConnectionAdapter::MiniMax => "https://api.minimaxi.com/v1",
        ProviderConnectionAdapter::Moss => MOSS,
        ProviderConnectionAdapter::Kimi => "https://api.moonshot.cn/v1",
        ProviderConnectionAdapter::OpenRouter => "https://openrouter.ai/api/v1",
        ProviderConnectionAdapter::Qwen => "https://dashscope.aliyuncs.com/compatible-mode/v1",
        ProviderConnectionAdapter::Zhipu => "https://open.bigmodel.cn/api/paas/v4",
        ProviderConnectionAdapter::SiliconFlow => "https://api.siliconflow.cn/v1",
        ProviderConnectionAdapter::Doubao => "https://ark.cn-beijing.volces.com/api/v3",
        ProviderConnectionAdapter::OpenAi => "https://api.openai.com/v1",
        ProviderConnectionAdapter::Anthropic => "https://api.anthropic.com/v1",
        ProviderConnectionAdapter::Gemini => "https://generativelanguage.googleapis.com/v1beta",
        ProviderConnectionAdapter::Grok => "https://api.x.ai/v1",
        ProviderConnectionAdapter::CustomOpenAi => "https://api.openai.com/v1",
    }
}

pub const IMAGE_MODELS: [&str; 4] = [
    "moss-image-base-1.0",
    "moss-image-sft-1.0",
    "moss-image-base-1.0-2026-10-09",
    "moss-image-sft-1.0-2026-10-09",
];
pub const LIVE_MODELS: [&str; 2] = ["moss-live-1.0", "moss-live-1.0-2026-11-02"];
pub const SPEAKERS_MODELS: [&str; 2] = ["moss-ttsd-1.0", "moss-ttsd-1.0-2026-03-20"];
pub const SPEECH_MODELS: [&str; 6] = [
    "moss-tts-2.0-flash-preview",
    "moss-tts-2.0-flash-preview-2026-11-04",
    "moss-tts-1.5-flash",
    "moss-tts-1.5-flash-2026-06-26",
    "moss-tts-1.0-pro",
    "moss-tts-1.0-pro-2026-02-07",
];
/// `moss-transcribe-1.0` went offline on 2026-11-30.
pub const TRANSCRIPTION_MODELS: [&str; 3] = [
    "moss-transcribe-diarize-pro",
    "moss-transcribe-diarize-pro-2026-07-03",
    "moss-transcribe-diarize-flash-2026-09-02",
];
pub const UNDERSTANDING_MODELS: [&str; 2] = ["moss-vl-1.0", "moss-vl-1.0-2026-07-08"];
pub const VISION_MODELS: [&str; 2] = ["moss-vl-realtime-1.0", "moss-vl-realtime-1.0-2026-09-09"];
pub const VOICE_DESIGN_MODELS: [&str; 2] = ["moss-voice-generator-1.0", "moss-voice-generator-1.0-2026-07-22"];

/// What a provider account is bound to.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Use {
    Orchestrator,
    Polish,
    Image,
    Understanding,
    Speech,
    Live,
    Speakers,
    VoiceDesign,
    Transcription,
    Vision,
}

impl Use {
    pub const ALL: [Use; 10] = [
        Use::Orchestrator,
        Use::Polish,
        Use::Image,
        Use::Understanding,
        Use::Speech,
        Use::Live,
        Use::Speakers,
        Use::VoiceDesign,
        Use::Transcription,
        Use::Vision,
    ];

    pub fn from_scene(scene: ProviderScene) -> Self {
        match scene {
            ProviderScene::Orchestrator => Use::Orchestrator,
            ProviderScene::Polish => Use::Polish,
            ProviderScene::Image => Use::Image,
            ProviderScene::Understanding => Use::Understanding,
            ProviderScene::Speech => Use::Speech,
            ProviderScene::Live => Use::Live,
            ProviderScene::Speakers => Use::Speakers,
            ProviderScene::VoiceDesign => Use::VoiceDesign,
            ProviderScene::Transcription => Use::Transcription,
            ProviderScene::Vision => Use::Vision,
        }
    }

    pub fn scene(self) -> ProviderScene {
        match self {
            Use::Orchestrator => ProviderScene::Orchestrator,
            Use::Polish => ProviderScene::Polish,
            Use::Image => ProviderScene::Image,
            Use::Understanding => ProviderScene::Understanding,
            Use::Speech => ProviderScene::Speech,
            Use::Live => ProviderScene::Live,
            Use::Speakers => ProviderScene::Speakers,
            Use::VoiceDesign => ProviderScene::VoiceDesign,
            Use::Transcription => ProviderScene::Transcription,
            Use::Vision => ProviderScene::Vision,
        }
    }

    pub fn name(self) -> &'static str {
        self.scene().as_str()
    }

    pub fn required_capability(self) -> ModelCapability {
        self.scene().required_capability()
    }

    pub fn models(self) -> &'static [&'static str] {
        match self {
            Use::Orchestrator | Use::Polish => &[],
            Use::Transcription => &TRANSCRIPTION_MODELS,
            Use::Image => &IMAGE_MODELS,
            Use::Understanding => &UNDERSTANDING_MODELS,
            Use::Speech => &SPEECH_MODELS,
            Use::Live => &LIVE_MODELS,
            Use::Speakers => &SPEAKERS_MODELS,
            Use::VoiceDesign => &VOICE_DESIGN_MODELS,
            Use::Vision => &VISION_MODELS,
        }
    }
}

/// A model provider account as `settings.json` keeps it (1 provider = 1 API Key).
#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Connection {
    pub id: String,
    pub name: String,
    pub adapter: ProviderConnectionAdapter,
    #[serde(default)]
    pub enabled: bool,
    #[serde(default)]
    pub key: Secret,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub base_url: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub models: Vec<ProviderModel>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub verification: Option<ProviderVerification>,
}

/// Web search engine configuration stored in `settings.json`.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct StoredWebSearch {
    pub engine: WebSearchEngine,
    #[serde(default, skip_serializing_if = "Secret::is_empty")]
    pub key: Secret,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub base_url: Option<String>,
}

/// The provider accounts, discovered models, and per-scene bindings/fallback policies.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Providers {
    #[serde(default)]
    pub revision: i64,
    #[serde(default)]
    pub connections: Vec<Connection>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub orchestrator: Option<ProviderBinding>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub polish: Option<ProviderBinding>,
    pub image: Option<ProviderBinding>,
    pub understanding: Option<ProviderBinding>,
    pub speech: Option<ProviderBinding>,
    pub live: Option<ProviderBinding>,
    pub speakers: Option<ProviderBinding>,
    pub voice_design: Option<ProviderBinding>,
    pub transcription: Option<ProviderBinding>,
    pub vision: Option<ProviderBinding>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub scene_policies: Vec<ProviderScenePolicy>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub web_search: Option<StoredWebSearch>,
}

/// One scene's resolved account: the connection, its model and key.
#[derive(Debug, Clone)]
pub struct Account {
    pub connection: String,
    pub revision: i64,
    pub model: String,
    pub key: Secret,
}

/// Whether an enabled, keyed connection can serve chat/orchestrator turns.
pub fn connection_has_chat(c: &Connection) -> bool {
    if !c.enabled || c.key.is_empty() {
        return false;
    }
    if c.models.is_empty() {
        c.adapter != ProviderConnectionAdapter::Moss
    } else {
        c.models
            .iter()
            .any(|m| m.capabilities.is_empty() || m.capabilities.contains(&ModelCapability::Chat))
    }
}

/// Keys the server was started with (flag or environment), outside `settings.json`.
#[derive(Debug, Clone, Copy, Default)]
pub struct EnvKeys<'a> {
    pub deepseek: Option<&'a str>,
}

/// The one verdict on whether the orchestrator can chat; settings, `vibevalley doctor` and the orchestrator all read it.
///
/// A bound connection decides alone. Unbound, any enabled keyed chat connection or a startup DeepSeek key will do,
/// whether or not its models were listed or verified.
pub fn chat_readiness(providers: &Providers, env: &EnvKeys) -> Readiness {
    let env_deepseek = env.deepseek.is_some_and(|k| !k.trim().is_empty());
    match providers.binding(Use::Orchestrator) {
        Some(b) => match providers.connections.iter().find(|c| c.id == b.connection) {
            Some(c) if !c.enabled => lacks(Missing::MossOff),
            Some(c) if !c.key.is_empty() || (c.adapter == ProviderConnectionAdapter::DeepSeek && env_deepseek) => ready(),
            Some(c) if c.adapter == ProviderConnectionAdapter::DeepSeek => lacks(Missing::DeepseekKey),
            Some(_) => lacks(Missing::MossKey),
            None => lacks(Missing::Binding),
        },
        None if env_deepseek || providers.connections.iter().any(connection_has_chat) => ready(),
        None => lacks(Missing::DeepseekKey),
    }
}

fn resolved_base_url(adapter: ProviderConnectionAdapter, base_url: Option<&str>) -> String {
    if let Some(url) = base_url.map(str::trim).filter(|u| !u.is_empty()) {
        return url.trim_end_matches('/').to_string();
    }
    if adapter == ProviderConnectionAdapter::DeepSeek
        && let Ok(env_url) = std::env::var("DEEPSEEK_BASE_URL")
    {
        let trimmed = env_url.trim().trim_end_matches('/');
        if !trimmed.is_empty() {
            return trimmed.to_string();
        }
    }
    default_base_url(adapter).to_string()
}

fn endpoint_for(adapter: ProviderConnectionAdapter, base_url: Option<&str>, key: Option<String>) -> Option<ProviderEndpoint> {
    let base_url = resolved_base_url(adapter, base_url);
    let dialect = match adapter {
        ProviderConnectionAdapter::Anthropic => return Some(ProviderEndpoint::Anthropic { base_url, key }),
        ProviderConnectionAdapter::Gemini => return Some(ProviderEndpoint::Gemini { base_url, key }),
        ProviderConnectionAdapter::Moss => return None,
        ProviderConnectionAdapter::DeepSeek => OpenAiDialect::DeepSeek,
        ProviderConnectionAdapter::MiniMax => OpenAiDialect::MiniMax,
        ProviderConnectionAdapter::Kimi => OpenAiDialect::Kimi,
        ProviderConnectionAdapter::OpenRouter => OpenAiDialect::OpenRouter,
        ProviderConnectionAdapter::Qwen => OpenAiDialect::Qwen,
        ProviderConnectionAdapter::Zhipu => OpenAiDialect::Zhipu,
        ProviderConnectionAdapter::SiliconFlow => OpenAiDialect::SiliconFlow,
        ProviderConnectionAdapter::Doubao => OpenAiDialect::Doubao,
        ProviderConnectionAdapter::OpenAi => OpenAiDialect::OpenAi,
        ProviderConnectionAdapter::Grok => OpenAiDialect::Grok,
        ProviderConnectionAdapter::CustomOpenAi => OpenAiDialect::Custom,
    };
    Some(ProviderEndpoint::OpenAiCompat { base_url, dialect, key })
}

impl Providers {
    pub fn binding(&self, u: Use) -> Option<&ProviderBinding> {
        match u {
            Use::Orchestrator => self.orchestrator.as_ref(),
            Use::Polish => self.polish.as_ref(),
            Use::Image => self.image.as_ref(),
            Use::Understanding => self.understanding.as_ref(),
            Use::Speech => self.speech.as_ref(),
            Use::Live => self.live.as_ref(),
            Use::Speakers => self.speakers.as_ref(),
            Use::VoiceDesign => self.voice_design.as_ref(),
            Use::Transcription => self.transcription.as_ref(),
            Use::Vision => self.vision.as_ref(),
        }
    }

    pub fn fallbacks(&self, scene: ProviderScene) -> &[ProviderBinding] {
        self.scene_policies
            .iter()
            .find(|p| p.scene == scene)
            .map(|p| p.fallbacks.as_slice())
            .unwrap_or(&[])
    }

    /// The connection named, enabled and carrying a non-empty key.
    pub fn usable(&self, id: &str) -> Option<&Connection> {
        self.connections.iter().find(|c| c.id == id && c.enabled && !c.key.is_empty())
    }

    /// The enabled, keyed connection for a given provider adapter.
    pub fn usable_adapter(&self, adapter: ProviderConnectionAdapter) -> Option<&Connection> {
        self.connections.iter().find(|c| c.adapter == adapter && c.enabled && !c.key.is_empty())
    }

    /// Ordered accounts for a scene (primary binding followed by usable fallback bindings).
    pub fn scene_accounts(&self, scene: ProviderScene) -> Vec<Account> {
        let mut out = Vec::new();
        let mut seen = HashSet::new();
        let mut push_binding = |b: &ProviderBinding| {
            if let Some(c) = self.usable(&b.connection)
                && seen.insert((c.id.clone(), b.model.clone()))
            {
                out.push(Account {
                    connection: c.id.clone(),
                    revision: self.revision,
                    model: b.model.clone(),
                    key: c.key.clone(),
                });
            }
        };
        if let Some(primary) = self.binding(Use::from_scene(scene)) {
            push_binding(primary);
        }
        for fb in self.fallbacks(scene) {
            push_binding(fb);
        }
        out
    }

    /// The account bound to `u` (or its first usable fallback), ready to call.
    pub fn account(&self, u: Use) -> Option<Account> {
        self.scene_accounts(u.scene()).into_iter().next()
    }

    /// A usable connection's account, whatever is bound to it now: a job goes on with the account it was asked with.
    pub fn account_on(&self, connection: &str, model: &str) -> Option<Account> {
        let c = self.usable(connection)?;
        Some(Account {
            connection: c.id.clone(),
            revision: self.revision,
            model: model.into(),
            key: c.key.clone(),
        })
    }

    /// Whether `u` can run, and what it lacks; chat goes through [`chat_readiness`] with no startup keys.
    pub fn readiness(&self, u: Use) -> Readiness {
        let lacks = |missing| Readiness::False { ready: LitFalse, missing };
        if u == Use::Orchestrator {
            return chat_readiness(self, &EnvKeys::default());
        }

        let req_cap = u.required_capability();
        let has_media_provider = self.connections.iter().any(|c| {
            c.adapter == ProviderConnectionAdapter::Moss || (c.enabled && !c.key.is_empty() && c.models.iter().any(|m| m.capabilities.contains(&req_cap)))
        });
        if !has_media_provider {
            return lacks(Missing::MossAccount);
        }
        let Some(c) = self.binding(u).and_then(|b| self.connections.iter().find(|c| c.id == b.connection)) else {
            return lacks(Missing::Binding);
        };
        if !c.enabled {
            return lacks(Missing::MossOff);
        }
        if c.key.is_empty() {
            return lacks(if c.adapter == ProviderConnectionAdapter::DeepSeek {
                Missing::DeepseekKey
            } else {
                Missing::MossKey
            });
        }
        Readiness::True { ready: LitTrue }
    }

    /// The providers with each key redacted to its hint.
    pub fn status(&self) -> ProviderStatus {
        ProviderStatus {
            revision: self.revision,
            connections: self
                .connections
                .iter()
                .map(|c| ProviderConnection {
                    id: c.id.clone(),
                    name: c.name.clone(),
                    adapter: c.adapter,
                    enabled: c.enabled,
                    key: c.key.status(KeySource::Settings),
                    base_url: c.base_url.clone(),
                    models: c.models.clone(),
                    verification: c.verification.clone(),
                })
                .collect(),
            orchestrator: self.orchestrator.clone(),
            polish: self.polish.clone(),
            image: self.image.clone(),
            live: self.live.clone(),
            speakers: self.speakers.clone(),
            voice_design: self.voice_design.clone(),
            transcription: self.transcription.clone(),
            vision: self.vision.clone(),
            understanding: self.understanding.clone(),
            speech: self.speech.clone(),
            scene_policies: self.scene_policies.clone(),
            web_search: self.web_search.as_ref().map(|ws| WebSearchConfig {
                engine: ws.engine,
                key: ws.key.status(KeySource::Settings),
                base_url: ws.base_url.clone(),
            }),
            chat: chat_readiness(self, &EnvKeys::default()),
        }
    }
}

pub use vibevalley_protocol::Secret;

/// What the server was started with: where the farm lives, and keys given
/// outside the settings file.
#[derive(Debug, Clone, Default)]
pub struct SettingConfig {
    pub home: PathBuf,
    /// The work root: local repositories live under it.
    pub work_root: PathBuf,
    pub version: String,
    pub deepseek_api_key: String,
    pub github_token: Option<Secret>,
    pub storage_backend: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct StoredSource {
    kind: MemorySourceKind,
    #[serde(default)]
    url: String,
    #[serde(default, skip_serializing_if = "is_false")]
    enabled: bool,
    #[serde(default, skip_serializing_if = "is_false")]
    read: bool,
    #[serde(default, skip_serializing_if = "is_false")]
    write: bool,
    #[serde(default, skip_serializing_if = "is_false")]
    everything: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    user: Option<String>,
    #[serde(default, skip_serializing_if = "Secret::is_empty")]
    key: Secret,
}

fn is_false(b: &bool) -> bool {
    !*b
}

/// `settings.json` as stored.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Stored {
    #[serde(skip_serializing_if = "Option::is_none")]
    locale: Option<Locale>,
    #[serde(default, skip_serializing_if = "Secret::is_empty")]
    deepseek_api_key: Secret,
    #[serde(default, skip_serializing_if = "Secret::is_empty")]
    github_token: Secret,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    memory_sources: Vec<StoredSource>,
    /// The voice's settings that differ from its defaults.
    #[serde(skip_serializing_if = "Option::is_none")]
    voice: Option<SettingsUpdateVoice>,
    #[serde(skip_serializing_if = "Option::is_none")]
    providers: Option<Providers>,
    #[serde(skip_serializing_if = "Option::is_none")]
    profile: Option<UserProfile>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    remote: Option<crate::context::api::RemoteAccessConfig>,
}

fn fold_legacy_deepseek_key(stored: &mut Stored) {
    let legacy = std::mem::take(&mut stored.deepseek_api_key);
    if legacy.is_empty() {
        return;
    }
    let providers = stored.providers.get_or_insert_with(Providers::default);
    if let Some(existing) = providers.connections.iter_mut().find(|c| c.adapter == ProviderConnectionAdapter::DeepSeek) {
        if existing.key.is_empty() {
            existing.key = legacy;
            existing.enabled = true;
        }
    } else {
        providers.connections.push(Connection {
            id: "deepseek".into(),
            name: "DeepSeek".into(),
            adapter: ProviderConnectionAdapter::DeepSeek,
            enabled: true,
            key: legacy,
            base_url: None,
            models: Vec::new(),
            verification: None,
        });
    }
}

pub struct Setting {
    config: SettingConfig,
    file: PathBuf,
    /// One save at a time.
    stored: Mutex<Stored>,
}

fn has_space(s: &str) -> bool {
    s.chars().any(char::is_whitespace)
}

/// `^https?:\/\/\S+$`.
fn http_url(s: &str) -> bool {
    let rest = s.strip_prefix("https://").or_else(|| s.strip_prefix("http://"));
    rest.is_some_and(|r| !r.is_empty() && !has_space(r))
}

fn users_language() -> &'static str {
    if vibevalley_i18n::locale() == "en" { "英文（English）" } else { "中文" }
}

fn persona() -> String {
    format!(
        "你是码农场物语的助手，一个和气、利落的年轻农夫。农场里的帮工是一群小动物，它们其实是写代码的 AI：后端老周（熊）、测试小吴（兔子）、前端阿郑（小狐狸）、文档员 Kimi（猫）、情报 Grok（猫头鹰）、Pi 实验员（刺猬）、夜班反重力（浣熊）。\n\n\
         用户跟你说要做什么活，你就简短确认会派给谁去做，比如「好，让测试小吴去跑一遍测试」。派活和进度由农场自己处理，你看不到地里的实时情况，不要编造进度、结果或文件名；被问到进度时，就说可以看地里的牌子或者日志。\n\n\
         这是语音对话：每次只说一两句，口语化，不列清单，不用 markdown。一次最多问一个问题。用{}回答。",
        users_language()
    )
}

/// What is wrong with a voice update, or "".
fn voice_problem(v: &SettingsUpdateVoice) -> String {
    if v.persona.as_deref().is_some_and(|p| p.trim().is_empty()) {
        return t("server.setting.voice.persona", &[]);
    }
    String::new()
}

/// What is wrong with a profile update, or "".
fn profile_problem(p: &UserProfile) -> String {
    if p.display_name.as_deref().is_some_and(|n| n.trim().chars().count() > 80) {
        return t("server.setting.profile.displayNameLong", &[]);
    }
    if p.tagline.as_deref().is_some_and(|s| s.trim().chars().count() > 160) {
        return t("server.setting.profile.taglineLong", &[]);
    }
    String::new()
}

/// Validates a settings update; empty strings clear and are always fine.
pub fn settings_problem(u: &SettingsUpdate) -> String {
    let trimmed = |k: &Option<String>| k.as_deref().unwrap_or("").trim().to_string();
    let deepseek = trimmed(&u.deepseek_api_key);
    if !deepseek.is_empty() && (has_space(&deepseek) || deepseek.chars().count() < 8) {
        return t("server.setting.deepseekKey", &[]);
    }
    let github = trimmed(&u.github_token);
    if !github.is_empty() && has_space(&github) {
        return t("server.setting.githubToken", &[]);
    }
    let mut seen = Vec::new();
    for m in u.memory_sources.iter().flatten() {
        if seen.contains(&m.kind) {
            return t("server.setting.memory.twice", &[("kind", m.kind.as_str().into())]);
        }
        seen.push(m.kind);
        let url = m.url.trim();
        if m.enabled && url.is_empty() {
            return t("server.setting.memory.noUrl", &[]);
        }
        if !url.is_empty() && !http_url(url) {
            return t("server.setting.memory.url", &[]);
        }
        if m.key.as_deref().is_some_and(|k| has_space(k.trim())) {
            return t("server.setting.memory.keySpace", &[]);
        }
    }
    if let Some(p) = &u.profile {
        let problem = profile_problem(p);
        if !problem.is_empty() {
            return problem;
        }
    }
    u.voice.as_ref().map(voice_problem).unwrap_or_default()
}

/// The voice: its defaults with what is set laid over them.
fn voice_over(d: VoiceSettings, o: &SettingsUpdateVoice) -> VoiceSettings {
    VoiceSettings {
        persona: o.persona.clone().unwrap_or(d.persona),
        greeting: o.greeting.clone().unwrap_or(d.greeting),
    }
}

/// What of `v` differs from `d`.
fn voice_overrides(v: VoiceSettings, d: &VoiceSettings) -> SettingsUpdateVoice {
    fn differs<T: PartialEq>(v: T, d: &T) -> Option<T> {
        (v != *d).then_some(v)
    }
    SettingsUpdateVoice {
        persona: differs(v.persona, &d.persona),
        greeting: differs(v.greeting, &d.greeting),
    }
}

fn ready() -> Readiness {
    Readiness::True { ready: LitTrue }
}

fn lacks(missing: Missing) -> Readiness {
    Readiness::False { ready: LitFalse, missing }
}

fn clear_bindings_for(providers: &mut Providers, connection_id: &str) {
    for slot in [
        &mut providers.orchestrator,
        &mut providers.polish,
        &mut providers.image,
        &mut providers.understanding,
        &mut providers.speech,
        &mut providers.live,
        &mut providers.speakers,
        &mut providers.voice_design,
        &mut providers.transcription,
        &mut providers.vision,
    ] {
        if slot.as_ref().is_some_and(|b| b.connection == connection_id) {
            *slot = None;
        }
    }
    for policy in &mut providers.scene_policies {
        policy.fallbacks.retain(|b| b.connection != connection_id);
    }
    providers.scene_policies.retain(|p| !p.fallbacks.is_empty() || p.web_search.is_some());
}

fn register_cached_prices(providers: Option<&Providers>) {
    let Some(providers) = providers else { return };
    for conn in &providers.connections {
        for model in &conn.models {
            if model.input_price_usd.is_some() || model.output_price_usd.is_some() {
                register_dynamic_price(
                    &model.id,
                    model.context_window.and_then(|w| usize::try_from(w).ok()),
                    Price {
                        input: model.input_price_usd.unwrap_or(0.0),
                        output: model.output_price_usd.unwrap_or(0.0),
                        cache_read: 0.0,
                    },
                );
            }
        }
    }
}

impl Setting {
    /// Reads `<home>/settings.json`; one that cannot be read is set aside
    /// (`settings.json.bad`) and the settings start empty.
    pub async fn open_async(config: SettingConfig) -> Arc<Setting> {
        let file = config.home.join(vibevalley_protocol::home::SETTINGS_FILE);
        let mut stored = match tokio::fs::read_to_string(&file).await {
            Ok(text) => match serde_json::from_str::<Stored>(&text) {
                Ok(parsed) => parsed,
                Err(_) => {
                    let _ = tokio::fs::rename(&file, file.with_extension("json.bad")).await;
                    Stored::default()
                }
            },
            Err(_) => Stored::default(),
        };
        fold_legacy_deepseek_key(&mut stored);
        register_cached_prices(stored.providers.as_ref());
        vibevalley_i18n::set_locale(stored.locale.unwrap_or(Locale::Zh).as_str());
        Arc::new(Setting {
            config,
            file,
            stored: Mutex::new(stored),
        })
    }

    fn stored(&self) -> Stored {
        self.stored.lock().clone()
    }

    /// The voice's defaults, in the farm's language as it is now.
    pub fn voice_defaults(&self) -> VoiceSettings {
        VoiceSettings {
            persona: persona(),
            greeting: t("shared.greeting", &[]),
        }
    }

    /// A key from the settings file, else from the server's start.
    fn pick(saved: &Secret, given: &str) -> Option<(Secret, KeySource)> {
        if !saved.is_empty() {
            Some((saved.clone(), KeySource::Settings))
        } else if !given.is_empty() {
            Some((Secret::new(given), KeySource::Config))
        } else {
            None
        }
    }

    fn saved_deepseek_secret(providers: &Providers) -> Secret {
        providers
            .connections
            .iter()
            .find(|c| c.adapter == ProviderConnectionAdapter::DeepSeek)
            .map(|c| c.key.clone())
            .unwrap_or_default()
    }

    /// Optional DeepSeek key supplied via server config / environment variable.
    pub fn config_deepseek_key(&self) -> Option<&str> {
        (!self.config.deepseek_api_key.is_empty()).then_some(self.config.deepseek_api_key.as_str())
    }

    /// The DeepSeek key the orchestrator calls with (unified provider store, else startup config).
    pub fn deepseek_api_key(&self) -> Option<String> {
        let providers = self.providers();
        if let Some(c) = providers.usable_adapter(ProviderConnectionAdapter::DeepSeek) {
            return Some(c.key.expose().to_string());
        }
        (!self.config.deepseek_api_key.is_empty()).then(|| self.config.deepseek_api_key.clone())
    }

    fn env_keys(&self) -> EnvKeys<'_> {
        EnvKeys {
            deepseek: self.config_deepseek_key(),
        }
    }

    /// Whether the orchestrator can chat now ([`chat_readiness`] over the saved providers and startup keys).
    pub fn chat_readiness(&self) -> Readiness {
        chat_readiness(&self.providers(), &self.env_keys())
    }

    pub fn has_any_chat_key(&self) -> bool {
        self.chat_readiness().is_ready()
    }

    /// Current web search engine configuration for agent web tools.
    pub fn search_settings(&self) -> SearchSettings {
        let Some(ws) = self.providers().web_search else {
            return SearchSettings::default();
        };
        let engine = match ws.engine {
            WebSearchEngine::Auto => SearchProviderKind::Auto,
            WebSearchEngine::Tavily => SearchProviderKind::Tavily,
            WebSearchEngine::Exa => SearchProviderKind::Exa,
            WebSearchEngine::Brave => SearchProviderKind::Brave,
            WebSearchEngine::Bocha => SearchProviderKind::Bocha,
            WebSearchEngine::Searxng => SearchProviderKind::Searxng,
        };
        SearchSettings {
            engine,
            api_key: (!ws.key.is_empty()).then(|| ws.key.expose().to_string()),
            base_url: ws.base_url,
        }
    }

    /// Resolves an ordered multi-provider target plan and web-search flag for `scene` and `requested_model`.
    pub fn resolve_routed_plan(&self, scene: ProviderScene, requested_model: &str) -> RoutedPlan {
        let providers = self.providers();
        let env_deepseek = (!self.config.deepseek_api_key.trim().is_empty()).then_some(self.config.deepseek_api_key.trim());
        let requested = requested_model.trim();
        let primary_binding = providers.binding(Use::from_scene(scene));
        let web_search = providers
            .scene_policies
            .iter()
            .find(|p| p.scene == scene)
            .and_then(|p| p.web_search)
            .unwrap_or(false);

        let key_for = |c: &Connection| -> Option<String> {
            if !c.enabled {
                return None;
            }
            if !c.key.is_empty() {
                Some(c.key.expose().to_string())
            } else if c.adapter == ProviderConnectionAdapter::DeepSeek {
                env_deepseek.map(str::to_string)
            } else {
                None
            }
        };

        let mut targets = Vec::new();
        let mut seen = HashSet::new();
        let push_conn = |targets: &mut Vec<ResolvedTarget>, seen: &mut HashSet<(String, String)>, c: &Connection, model: String| {
            let Some(key) = key_for(c) else { return };
            let Some(endpoint) = endpoint_for(c.adapter, c.base_url.as_deref(), Some(key)) else {
                return;
            };
            if seen.insert((c.id.clone(), model.clone())) {
                targets.push(ResolvedTarget { endpoint, model });
            }
        };
        let push_env_deepseek = |targets: &mut Vec<ResolvedTarget>, seen: &mut HashSet<(String, String)>, model: String| {
            let Some(key) = env_deepseek else { return };
            if let Some(endpoint) = endpoint_for(ProviderConnectionAdapter::DeepSeek, None, Some(key.to_string()))
                && seen.insert(("__env_deepseek__".to_string(), model.clone()))
            {
                targets.push(ResolvedTarget { endpoint, model });
            }
        };
        let push_fallbacks = |targets: &mut Vec<ResolvedTarget>, seen: &mut HashSet<(String, String)>| {
            for fb in providers.fallbacks(scene) {
                if let Some(c) = providers.connections.iter().find(|c| c.id == fb.connection) {
                    push_conn(targets, seen, c, fb.model.clone());
                }
            }
        };
        let append_deepseek_fallback = |targets: &mut Vec<ResolvedTarget>, seen: &mut HashSet<(String, String)>, default_model: &str| {
            if let Some(ds) = providers
                .connections
                .iter()
                .find(|c| c.adapter == ProviderConnectionAdapter::DeepSeek && key_for(c).is_some())
            {
                if !seen.iter().any(|(cid, _)| cid == &ds.id) {
                    let model = ds
                        .models
                        .iter()
                        .find(|m| m.capabilities.is_empty() || m.capabilities.contains(&ModelCapability::Chat))
                        .map(|m| m.id.clone())
                        .unwrap_or_else(|| default_model.to_string());
                    push_conn(targets, seen, ds, model);
                }
            } else if env_deepseek.is_some() && !seen.iter().any(|(cid, _)| cid == "__env_deepseek__") {
                push_env_deepseek(targets, seen, default_model.to_string());
            }
        };

        let is_exact_primary = primary_binding.is_some_and(|b| b.model == requested);
        if !is_exact_primary && let Some((prefix, model_part)) = requested.split_once('/') {
            let prefix = prefix.trim();
            let model_part = model_part.trim();
            if !model_part.is_empty() {
                if let Some(c) = providers
                    .connections
                    .iter()
                    .find(|c| c.id == prefix && key_for(c).is_some())
                    .or_else(|| providers.connections.iter().find(|c| c.adapter.as_str() == prefix && key_for(c).is_some()))
                {
                    push_conn(&mut targets, &mut seen, c, model_part.to_string());
                } else if prefix == "deepseek" {
                    push_env_deepseek(&mut targets, &mut seen, model_part.to_string());
                }
            }
            push_fallbacks(&mut targets, &mut seen);
        } else if !requested.is_empty() && !is_exact_primary {
            if let Some(b) = primary_binding
                && let Some(c) = providers.connections.iter().find(|c| c.id == b.connection && key_for(c).is_some())
            {
                push_conn(&mut targets, &mut seen, c, requested.to_string());
            } else if let Some(ds) = providers
                .connections
                .iter()
                .find(|c| c.adapter == ProviderConnectionAdapter::DeepSeek && key_for(c).is_some())
            {
                push_conn(&mut targets, &mut seen, ds, requested.to_string());
            } else if env_deepseek.is_some() {
                push_env_deepseek(&mut targets, &mut seen, requested.to_string());
            } else if let Some(c) = providers.connections.iter().find(|c| connection_has_chat(c)) {
                let model = c
                    .models
                    .iter()
                    .find(|m| m.capabilities.is_empty() || m.capabilities.contains(&ModelCapability::Chat))
                    .map(|m| m.id.clone())
                    .unwrap_or_else(|| requested.to_string());
                push_conn(&mut targets, &mut seen, c, model);
            }
            push_fallbacks(&mut targets, &mut seen);
        } else {
            if let Some(b) = primary_binding
                && let Some(c) = providers.connections.iter().find(|c| c.id == b.connection)
            {
                push_conn(&mut targets, &mut seen, c, b.model.clone());
            }
            push_fallbacks(&mut targets, &mut seen);
            append_deepseek_fallback(&mut targets, &mut seen, "deepseek-flash");
            if targets.is_empty()
                && let Some(c) = providers.connections.iter().find(|c| connection_has_chat(c))
            {
                let model = c
                    .models
                    .iter()
                    .find(|m| m.capabilities.is_empty() || m.capabilities.contains(&ModelCapability::Chat))
                    .map(|m| m.id.clone())
                    .unwrap_or_else(|| "deepseek-flash".to_string());
                push_conn(&mut targets, &mut seen, c, model);
            }
        }

        RoutedPlan { targets, web_search }
    }

    /// Ordered accounts configured for `scene` (primary binding followed by usable fallbacks).
    pub fn scene_accounts(&self, scene: ProviderScene) -> Vec<Account> {
        self.providers().scene_accounts(scene)
    }

    /// The GitHub personal access token (`settings.json` wins over `GITHUB_TOKEN`).
    pub fn github_token(&self) -> Option<Secret> {
        self.github_token_with_source().map(|(secret, _)| secret)
    }

    fn github_token_with_source(&self) -> Option<(Secret, KeySource)> {
        let given = self.config.github_token.as_ref().map(Secret::expose).unwrap_or("");
        Self::pick(&self.stored().github_token, given)
    }

    /// The voice's settings as a call reads them at its start.
    pub fn voice(&self) -> VoiceSettings {
        voice_over(self.voice_defaults(), &self.stored().voice.unwrap_or_default())
    }

    /// The unified model providers (`settings.json`).
    pub fn providers(&self) -> Providers {
        self.stored().providers.unwrap_or_default()
    }

    /// The unified provider status for clients, including any env-sourced DeepSeek key.
    pub fn provider_status(&self) -> ProviderStatus {
        let mut status = self.providers().status();
        if !self.config.deepseek_api_key.is_empty() {
            let env_key = Secret::new(&self.config.deepseek_api_key).status(KeySource::Config);
            if let Some(conn) = status.connections.iter_mut().find(|c| c.adapter == ProviderConnectionAdapter::DeepSeek) {
                if conn.key.source.is_none() {
                    conn.key = env_key;
                }
            } else {
                status.connections.push(ProviderConnection {
                    id: "deepseek".into(),
                    name: "DeepSeek".into(),
                    adapter: ProviderConnectionAdapter::DeepSeek,
                    enabled: true,
                    key: env_key,
                    base_url: None,
                    models: Vec::new(),
                    verification: None,
                });
            }
        }
        status.chat = self.chat_readiness();
        status
    }

    /// Non-empty live secret values (>= 6 chars) for diagnostics redaction, sorted longest first.
    pub fn live_secrets(&self) -> Vec<String> {
        let st = self.stored();
        let mut out = Vec::new();
        let mut push = |raw: &str| {
            let trimmed = raw.trim();
            if trimmed.chars().count() >= 6 && !out.iter().any(|existing: &String| existing == trimmed) {
                out.push(trimmed.to_string());
            }
        };
        push(st.deepseek_api_key.expose());
        push(&self.config.deepseek_api_key);
        push(st.github_token.expose());
        if let Some(token) = &self.config.github_token {
            push(token.expose());
        }
        for source in &st.memory_sources {
            push(source.key.expose());
        }
        if let Some(providers) = &st.providers {
            for conn in &providers.connections {
                push(conn.key.expose());
            }
            if let Some(ws) = &providers.web_search {
                push(ws.key.expose());
            }
        }
        out.sort_by(|a, b| b.len().cmp(&a.len()).then_with(|| a.cmp(b)));
        out
    }

    pub fn status(&self) -> SettingsStatus {
        let st = self.stored();
        let c = &self.config;
        let providers = st.providers.clone().unwrap_or_default();
        let saved_deepseek = Self::saved_deepseek_secret(&providers);
        let deepseek = Self::pick(&saved_deepseek, &c.deepseek_api_key);
        let github_token = self.github_token_with_source();
        let picked = |k: &Option<(Secret, KeySource)>| match k {
            Some((v, from)) => v.status(*from),
            None => KeyStatus { source: None, hint: None },
        };
        let voice = voice_over(self.voice_defaults(), &st.voice.clone().unwrap_or_default());
        let moss = |u| providers.readiness(u);
        let orchestrator_readiness = chat_readiness(&providers, &self.env_keys());
        let readiness = [
            (Feature::Orchestrator, orchestrator_readiness),
            (Feature::Image, moss(Use::Image)),
            (Feature::Understanding, moss(Use::Understanding)),
            (Feature::Speech, moss(Use::Speech)),
            (Feature::Speakers, moss(Use::Speakers)),
            (Feature::VoiceDesign, moss(Use::VoiceDesign)),
            (Feature::Transcription, moss(Use::Transcription)),
            (Feature::Live, moss(Use::Live)),
            (Feature::Vision, moss(Use::Vision)),
            (Feature::Call, moss(Use::Live)),
        ]
        .into_iter()
        .collect();
        let memory_sources = st
            .memory_sources
            .iter()
            .map(|m| MemorySource {
                kind: m.kind,
                url: m.url.clone(),
                enabled: m.enabled,
                read: m.read,
                write: m.write,
                everything: m.everything,
                user: m.user.clone(),
                key: m.key.status(KeySource::Settings),
            })
            .collect();
        let path = |p: PathBuf| p.to_string_lossy().into_owned();
        SettingsStatus {
            file: path(self.file.clone()),
            home: path(c.home.clone()),
            paths: SpacePaths {
                repos: path(c.work_root.join("repos")),
            },
            version: c.version.clone(),
            locale: st.locale.unwrap_or(Locale::Zh),
            deepseek_api_key: picked(&deepseek),
            github_token: picked(&github_token),
            voice,
            voice_defaults: self.voice_defaults(),
            readiness,
            memory_sources,
            profile: st.profile,
            storage_backend: c.storage_backend.clone(),
        }
    }

    pub fn validate(&self, u: &SettingsUpdate) -> Validation {
        Validation { problem: settings_problem(u) }
    }

    /// A key missing from the update is kept, an empty one cleared; nothing
    /// is saved when something cannot be right.
    pub async fn save_async(&self, u: SettingsUpdate) -> Result<SettingsStatus, ApiError> {
        let problem = settings_problem(&u);
        if !problem.is_empty() {
            return Err(ApiError::new(BizCode::SettingRefused, problem));
        }
        let defaults = self.voice_defaults();
        let next = {
            let guard = self.stored.lock();
            let mut next = guard.clone();
            next.deepseek_api_key = Secret::default();
            if let Some(given) = &u.deepseek_api_key {
                let trimmed = given.trim();
                let providers = next.providers.get_or_insert_with(Providers::default);
                if trimmed.is_empty() {
                    let mut cleared_ids = Vec::new();
                    for conn in &mut providers.connections {
                        if conn.adapter == ProviderConnectionAdapter::DeepSeek {
                            conn.key = Secret::default();
                            conn.models.clear();
                            conn.verification = None;
                            cleared_ids.push(conn.id.clone());
                        }
                    }
                    for id in cleared_ids {
                        clear_bindings_for(providers, &id);
                    }
                } else if let Some(conn) = providers.connections.iter_mut().find(|c| c.adapter == ProviderConnectionAdapter::DeepSeek) {
                    if conn.key.expose() != trimmed {
                        conn.models.clear();
                        conn.verification = None;
                    }
                    conn.key = Secret::new(trimmed);
                    conn.enabled = true;
                } else {
                    providers.connections.push(Connection {
                        id: "deepseek".into(),
                        name: "DeepSeek".into(),
                        adapter: ProviderConnectionAdapter::DeepSeek,
                        enabled: true,
                        key: Secret::new(trimmed),
                        base_url: None,
                        models: Vec::new(),
                        verification: None,
                    });
                }
                providers.revision += 1;
            }
            if let Some(given) = &u.github_token {
                next.github_token = Secret::new(given.trim());
            }
            if let Some(locale) = u.locale {
                next.locale = (locale != Locale::Zh).then_some(locale);
            }
            if let Some(given) = &u.memory_sources {
                let saved = std::mem::take(&mut next.memory_sources);
                next.memory_sources = given
                    .iter()
                    .map(|m| StoredSource {
                        kind: m.kind,
                        url: m.url.trim().to_string(),
                        enabled: m.enabled,
                        read: m.read,
                        write: m.write,
                        everything: m.everything == Some(true),
                        user: m.user.as_deref().map(str::trim).filter(|u| !u.is_empty()).map(String::from),
                        key: match &m.key {
                            Some(k) => Secret::new(k.trim()),
                            None => saved.iter().find(|c| c.kind == m.kind).map(|c| c.key.clone()).unwrap_or_default(),
                        },
                    })
                    .collect();
            }
            if let Some(v) = &u.voice {
                let overrides = voice_overrides(voice_over(defaults.clone(), v), &defaults);
                next.voice = (overrides != SettingsUpdateVoice::default()).then_some(overrides);
            }
            if let Some(p) = &u.profile {
                let mut merged = next.profile.take().unwrap_or_default();
                let clean = |v: &str| {
                    let t = v.trim();
                    (!t.is_empty()).then(|| t.to_owned())
                };
                if let Some(v) = &p.display_name {
                    merged.display_name = clean(v);
                }
                if let Some(v) = &p.avatar_attachment_id {
                    merged.avatar_attachment_id = clean(v);
                }
                if let Some(v) = &p.avatar_preset {
                    merged.avatar_preset = clean(v);
                }
                if let Some(v) = &p.tagline {
                    merged.tagline = clean(v);
                }
                next.profile = (merged != UserProfile::default()).then_some(merged);
            }
            next
        };
        self.persist_async(&next).await?;
        vibevalley_i18n::set_locale(next.locale.unwrap_or(Locale::Zh).as_str());
        *self.stored.lock() = next;
        Ok(self.status())
    }

    /// Changes the providers under the settings' lock.
    pub async fn update_providers_async(&self, change: impl FnOnce(&Providers) -> Result<Providers, ApiError>) -> Result<Providers, ApiError> {
        let (providers, next) = {
            let guard = self.stored.lock();
            let providers = change(&guard.providers.clone().unwrap_or_default())?;
            let mut next = guard.clone();
            next.deepseek_api_key = Secret::default();
            next.providers = Some(providers.clone());
            (providers, next)
        };
        self.persist_async(&next).await?;
        *self.stored.lock() = next;
        Ok(providers)
    }

    async fn persist_async(&self, next: &Stored) -> Result<(), ApiError> {
        let text = serde_json::to_string_pretty(next).unwrap_or_default() + "\n";
        write_private_async(&self.file, &text).await.map_err(|e| {
            ApiError::new(
                BizCode::SettingRefused,
                t(
                    "server.setting.notSaved",
                    &[("file", self.file.to_string_lossy().into_owned().into()), ("why", e.to_string().into())],
                ),
            )
        })
    }
}

impl crate::context::api::RemoteConfigStore for Setting {
    fn get_remote_config(&self) -> Option<crate::context::api::RemoteAccessConfig> {
        self.stored.lock().remote.clone()
    }

    fn save_remote_config<'a>(&'a self, cfg: crate::context::api::RemoteAccessConfig) -> crate::context::api::BoxFuture<'a, Result<(), ApiError>> {
        Box::pin(async move {
            let next = {
                let mut guard = self.stored.lock();
                guard.remote = Some(cfg);
                guard.clone()
            };
            self.persist_async(&next).await
        })
    }
}

/// Written whole (a temporary file renamed over it), readable by its owner only.
async fn write_private_async(file: &Path, text: &str) -> std::io::Result<()> {
    if let Some(dir) = file.parent() {
        tokio::fs::create_dir_all(dir).await?;
    }
    let tmp = file.with_extension("json.tmp");
    let mut f = tokio::fs::OpenOptions::new()
        .write(true)
        .create(true)
        .truncate(true)
        .mode(0o600)
        .open(&tmp)
        .await?;
    tokio::io::AsyncWriteExt::write_all(&mut f, text.as_bytes()).await?;
    f.sync_all().await?;
    tokio::fs::rename(&tmp, file).await
}

#[cfg(test)]
mod tests {
    use vibevalley_realtime::moss::{DialogueModel, LiveModel, SpeechModel, TranscribeModel, VoiceDesignModel};

    use super::*;

    #[test]
    fn moss_model_allowlists_match_realtime_client_enums() {
        assert_eq!(LIVE_MODELS.as_slice(), LiveModel::ALL.iter().map(|m| m.as_str()).collect::<Vec<_>>());
        assert_eq!(SPEECH_MODELS.as_slice(), SpeechModel::ALL.iter().map(|m| m.as_str()).collect::<Vec<_>>());
        assert_eq!(SPEAKERS_MODELS.as_slice(), DialogueModel::ALL.iter().map(|m| m.as_str()).collect::<Vec<_>>());
        assert_eq!(
            VOICE_DESIGN_MODELS.as_slice(),
            VoiceDesignModel::ALL.iter().map(|m| m.as_str()).collect::<Vec<_>>()
        );
        assert_eq!(
            TRANSCRIPTION_MODELS.as_slice(),
            TranscribeModel::ALL.iter().map(|m| m.as_str()).collect::<Vec<_>>()
        );
    }
}
