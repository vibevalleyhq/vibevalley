#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;

crate::wire_enum! {
    pub enum AgentProblemLevel {
        Error => "error",
        Warn => "warn",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentProblem {
    pub field: String,
    pub level: AgentProblemLevel,
    pub text: String,
    #[serde(default)]
    pub fix: Option<Missing>,
}

crate::wire_enum! {
    pub enum PersonaMode {
        Append => "append",
        Replace => "replace",
        Prompt => "prompt",
    }
}

crate::wire_enum! {
    /// Capability groups controlling which built-in farm tools an agent profile can call.
    pub enum Toolset {
        Issue => "issue",
        Session => "session",
        Channel => "channel",
        Repo => "repo",
        Cron => "cron",
        Resource => "resource",
        Memory => "memory",
        Media => "media",
        Library => "library",
        Note => "note",
    }
}

impl Toolset {
    /// Default enabled toolsets for an agent role.
    pub fn defaults_for(role: AgentRole) -> Vec<Toolset> {
        match role {
            AgentRole::Orchestrator => Self::ALL.to_vec(),
            AgentRole::Worker => vec![
                Toolset::Issue,
                Toolset::Session,
                Toolset::Channel,
                Toolset::Resource,
                Toolset::Memory,
                Toolset::Library,
                Toolset::Note,
            ],
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MCPServerStdio {
    pub name: String,
    pub command: String,
    pub args: Vec<String>,
    pub env: BTreeMap<String, String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MCPServerHTTP {
    pub name: String,
    pub url: String,
    pub headers: BTreeMap<String, String>,
}

/// Told apart by `type`.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "type")]
pub enum MCPServer {
    #[serde(rename = "stdio")]
    Stdio(MCPServerStdio),
    #[serde(rename = "http")]
    Http(MCPServerHTTP),
}

crate::wire_enum! {
    pub enum Species {
        Bear => "bear",
        Rabbit => "rabbit",
        Fox => "fox",
        Cat => "cat",
        Owl => "owl",
        Hedgehog => "hedgehog",
        Raccoon => "raccoon",
    }
}

crate::wire_enum! {
    pub enum Outfit {
        Farmer => "farmer",
        Gardener => "gardener",
        Rain => "rain",
        Winter => "winter",
    }
}

crate::wire_enum! {
    pub enum Build {
        Biped => "biped",
        Treads => "treads",
        Wheel => "wheel",
        Hopper => "hopper",
        Hover => "hover",
    }
}

crate::wire_enum! {
    pub enum Head {
        Rounded => "rounded",
        Terminal => "terminal",
        Dome => "dome",
        Orb => "orb",
        Saucer => "saucer",
    }
}

crate::wire_enum! {
    pub enum OrchestratorLook {
        Farmer => "farmer",
        Foreman => "foreman",
        Auntie => "auntie",
        Grandpa => "grandpa",
        Gardener => "gardener",
        Robot => "robot",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Look {
    /// null until the server fills it from the id.
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub species: Option<Species>,
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub outfit: Option<Outfit>,
    /// An orchestrator's look (default is farmer). A helper has null.
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub orchestrator: Option<OrchestratorLook>,
    pub build: Build,
    pub head: Head,
    pub body: String,
    pub trim: String,
    pub hat: String,
    pub eye: String,
    /// Optional portrait asset id (`avatar-*`), used instead of the default species portrait when set.
    #[serde(default)]
    pub avatar: Option<String>,
}

crate::wire_enum! {
    pub enum TemplateCategory {
        Engineering => "engineering",
        Product => "product",
        Research => "research",
        Orchestration => "orchestration",
    }
}

/// Where a profile came from: a template's id and the version it had then.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentFrom {
    pub template: String,
    pub version: i64,
}

crate::wire_enum! {
    /// How a teammate executes work: `managed` runs through VibeValley's OAR session queue; `external` represents an external coding agent on the roster.
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum AgentExecutionMode {
        #[default]
        Managed => "managed",
        External => "external",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Agent {
    pub id: String,
    /// Stable teammate code (`O-01`, `O-02` for orchestrators; `W-01`, `W-02`... for workers).
    #[serde(default)]
    pub code: String,
    pub name: String,
    pub role: AgentRole,
    #[serde(default)]
    pub mode: AgentExecutionMode,
    /// What it does, in a sentence (duty): orchestrators read it to pick who takes a job.
    pub duty: String,
    pub enabled: bool,
    pub runtime: String,
    /// Target execution host id when pinned to a specific machine; omitted lets the control plane route.
    #[serde(default)]
    pub machine_id: Option<String>,
    pub model: String,
    pub effort: String,
    pub persona: String,
    pub persona_mode: PersonaMode,
    pub skills: Vec<String>,
    #[serde(default)]
    pub toolsets: Vec<Toolset>,
    pub mcp_servers: Vec<MCPServer>,
    pub disallowed_tools: Vec<String>,
    pub env: BTreeMap<String, String>,
    pub workdir: String,
    pub tags: Vec<String>,
    pub look: Look,
    /// Optional MOSS voice ID paired with serialized channel report playback.
    #[serde(default)]
    pub voice: Option<String>,
    /// The template it was installed from, at that template's version; none for one made by hand.
    pub from: Option<AgentFrom>,
    /// When set, this is the built-in default profile for the named coding runtime (editable, cannot be deleted).
    #[serde(default)]
    pub default_runtime: Option<String>,
}

crate::wire_enum! {
    pub enum AgentTemplateSource {
        BuiltIn => "builtIn",
        Added => "added",
    }
}

/// A recipe for a profile (agent.json and persona.md in a folder), in the farm's language: installing it makes a profile.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentTemplate {
    pub id: String,
    /// Raised when the template changes: a profile installed at a lower one has an update.
    pub version: i64,
    pub role: AgentRole,
    pub name: String,
    pub duty: String,
    pub tags: Vec<String>,
    /// The runtime it is written for.
    pub runtime: String,
    pub model: String,
    pub effort: String,
    pub persona_mode: PersonaMode,
    pub look: Look,
    pub persona: String,
    pub source: AgentTemplateSource,
    /// Built-in role category (`engineering`, `product`, `research`, `orchestration`).
    pub category: Option<TemplateCategory>,
    /// Concise summary of this template's working style and strengths.
    pub style: Option<String>,
    /// The built-in skills a profile installed from it has ticked, by id.
    pub skills: Vec<String>,
    /// The profiles installed from it, by id.
    pub installed: Vec<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentValidateRequest {
    pub agents: Vec<Agent>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentValidation {
    pub id: String,
    pub problems: Vec<AgentProblem>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Skill {
    pub id: String,
    pub name: String,
    pub description: String,
    pub body: String,
    /// Shipped with VibeValley (apps/server/src/agent/skills): read-only, changed only by updating VibeValley.
    pub built_in: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentDeleteInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentTemplateInstallInput {
    pub id: String,
    pub runtime: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentTemplateUpdateInput {
    pub agent: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentTemplateAddInput {
    pub path: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SkillDeleteInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentRegisterInput {
    /// Optional stable teammate id. If omitted, derived deterministically from runtime/name.
    pub id: Option<String>,
    pub name: String,
    pub runtime: Option<String>,
    pub duty: Option<String>,
    /// Optional Papertrails portrait asset id (`avatar-*`).
    pub avatar: Option<String>,
    /// Optional explicit worker code (`W-XX`).
    pub code: Option<String>,
    pub tags: Option<Vec<String>>,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "agent";
    types: [AgentProblemLevel,
    AgentProblem,
    PersonaMode,
    Toolset,
    MCPServerStdio,
    MCPServerHTTP,
    MCPServer,
    Species,
    Outfit,
    Build,
    Head,
    OrchestratorLook,
    Look,
    AgentFrom,
    AgentExecutionMode,
    Agent,
    AgentTemplateSource,
    TemplateCategory,
    AgentTemplate,
    AgentValidateRequest,
    AgentValidation,
    Skill,
    AgentDeleteInput,
    AgentRegisterInput,
    AgentTemplateInstallInput,
    AgentTemplateUpdateInput,
    AgentTemplateAddInput,
    SkillDeleteInput];
    aliases: [];
}
