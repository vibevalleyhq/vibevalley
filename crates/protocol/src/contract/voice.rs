#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

crate::wire_enum! {
    pub enum CallState {
        Idle => "idle",
        Connecting => "connecting",
        Live => "live",
        Ending => "ending",
        Error => "error",
    }
}

crate::wire_types! {
    pub struct FactCallChanged {
        pub at: i64,
        pub state: CallState,
        pub reason: String,
    }

    #[derive(Default)]
    pub struct VoiceCall {
        pub agent_id: String,
    }

    #[derive(Default)]
    pub struct VoiceGrant {
        pub channel: String,
        pub uid: String,
    }

    #[derive(Default)]
    pub struct VoiceSettings {
        pub persona: String,
        pub greeting: String,
    }

    /// A change to the voice settings: the keys it names.
    #[derive(Default)]
    pub struct SettingsUpdateVoice {
        pub persona: Option<String>,
        pub greeting: Option<String>,
    }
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
