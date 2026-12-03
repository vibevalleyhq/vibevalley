#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

crate::wire_enum! {
    pub enum CallState {
        Idle => "idle",
        Connecting => "connecting",
        Live => "live",
        Ending => "ending",
        Error => "error",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactCallChanged {
    pub at: i64,
    pub state: CallState,
    pub reason: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct VoiceCall {
    pub agent_id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct VoiceGrant {
    pub channel: String,
    pub uid: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct VoiceSettings {
    pub persona: String,
    pub greeting: String,
}

/// A change to the voice settings: the keys it names.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SettingsUpdateVoice {
    pub persona: Option<String>,
    pub greeting: Option<String>,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "voice";
    types: [CallState,
    FactCallChanged,
    VoiceCall,
    VoiceGrant,
    VoiceSettings,
    SettingsUpdateVoice];
    aliases: [];
}
