#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;
use crate::wire::*;

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MemorySourceInfo {
    pub name: String,
    pub label: String,
    pub on: bool,
    pub off: String,
    pub can_list: bool,
    pub can_forget: bool,
    pub transcripts: bool,
}

crate::wire_enum! {
    pub enum MemorySourceKind {
        Nowledge => "nowledge",
        Everos => "everos",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MemorySource {
    pub kind: MemorySourceKind,
    pub url: String,
    pub enabled: bool,
    pub read: bool,
    pub write: bool,
    pub everything: bool,
    pub user: Option<String>,
    pub key: KeyStatus,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SpacePaths {
    pub repos: String,
}

crate::wire_enum! {
    pub enum Missing {
        DeepseekKey => "deepseekKey",
        MossAccount => "mossAccount",
        MossKey => "mossKey",
        MossOff => "mossOff",
        Binding => "binding",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(untagged)]
pub enum Readiness {
    True { ready: LitTrue },
    False { ready: LitFalse, missing: Missing },
}

impl Readiness {
    pub fn is_ready(&self) -> bool {
        matches!(self, Readiness::True { .. })
    }
}

/// Not ready until a chat key is known: a status built without the settings must not claim chat works.
impl Default for Readiness {
    fn default() -> Self {
        Readiness::False {
            ready: LitFalse,
            missing: Missing::DeepseekKey,
        }
    }
}

crate::wire_enum! {
    pub enum Feature {
        Orchestrator => "orchestrator",
        Image => "image",
        Understanding => "understanding",
        Speech => "speech",
        Speakers => "speakers",
        VoiceDesign => "voiceDesign",
        Transcription => "transcription",
        Live => "live",
        Vision => "vision",
        Call => "call",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct UserProfile {
    pub display_name: Option<String>,
    pub avatar_attachment_id: Option<String>,
    pub avatar_preset: Option<String>,
    pub tagline: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SettingsStatus {
    pub file: String,
    pub home: String,
    pub paths: SpacePaths,
    pub version: String,
    pub locale: Locale,
    pub deepseek_api_key: KeyStatus,
    pub github_token: KeyStatus,
    pub voice: VoiceSettings,
    pub voice_defaults: VoiceSettings,
    /// Local configuration check only; does not probe remote endpoints.
    #[cfg_attr(feature = "ts-gen", ts(type = "Record<Feature, Readiness>"))]
    pub readiness: BTreeMap<Feature, Readiness>,
    pub memory_sources: Vec<MemorySource>,
    pub profile: Option<UserProfile>,
    pub storage_backend: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MemorySourceUpdate {
    pub kind: MemorySourceKind,
    pub url: String,
    pub enabled: bool,
    pub read: bool,
    pub write: bool,
    pub everything: Option<bool>,
    pub user: Option<String>,
    pub key: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SettingsUpdate {
    pub locale: Option<Locale>,
    pub deepseek_api_key: Option<String>,
    pub github_token: Option<String>,
    pub voice: Option<SettingsUpdateVoice>,
    pub memory_sources: Option<Vec<MemorySourceUpdate>>,
    pub profile: Option<UserProfile>,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "setting";
    types: [MemorySourceInfo,
    MemorySourceKind,
    MemorySource,
    SpacePaths,
    Missing,
    Readiness,
    Feature,
    UserProfile,
    SettingsStatus,
    MemorySourceUpdate,
    SettingsUpdate];
    aliases: [];
}
