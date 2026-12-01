//! MOSS model ids, one closed enum per API family, and the service addresses.

use std::fmt;
use std::str::FromStr;

use serde::{Deserialize, Deserializer, Serialize, Serializer};

pub(crate) const API_BASE: &str = "https://api.mosi.cn/v1";
pub(crate) const LIVE_URL: &str = "wss://api.mosi.cn/v1/realtime";

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("`{0}` is not a MOSS model this client knows")]
pub struct UnknownModel(pub String);

macro_rules! models {
    ($($(#[$doc:meta])* $name:ident { $($variant:ident => $id:literal),+ $(,)? })+) => {$(
        $(#[$doc])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
        pub enum $name { $($variant),+ }

        impl $name {
            pub const ALL: &'static [$name] = &[$($name::$variant),+];

            pub fn as_str(self) -> &'static str {
                match self { $($name::$variant => $id),+ }
            }
        }

        impl FromStr for $name {
            type Err = UnknownModel;

            fn from_str(s: &str) -> Result<Self, UnknownModel> {
                Self::ALL.iter().copied().find(|m| m.as_str() == s).ok_or_else(|| UnknownModel(s.to_owned()))
            }
        }

        impl fmt::Display for $name {
            fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str(self.as_str())
            }
        }

        impl Serialize for $name {
            fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
                s.serialize_str(self.as_str())
            }
        }

        impl<'de> Deserialize<'de> for $name {
            fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
                String::deserialize(d)?.parse().map_err(serde::de::Error::custom)
            }
        }
    )+};
}

models! {
    /// Realtime conversation and simultaneous interpretation.
    LiveModel {
        Live => "moss-live-1.0",
        Live20261102 => "moss-live-1.0-2026-11-02",
    }
    /// Single-voice synthesis, `POST /audio/speech`.
    SpeechModel {
        Flash20Preview => "moss-tts-2.0-flash-preview",
        Flash20Preview20261104 => "moss-tts-2.0-flash-preview-2026-11-04",
        Flash15 => "moss-tts-1.5-flash",
        Flash1520260626 => "moss-tts-1.5-flash-2026-06-26",
        Pro10 => "moss-tts-1.0-pro",
        Pro1020260207 => "moss-tts-1.0-pro-2026-02-07",
    }
    /// Multi-speaker synthesis, `POST /audio/speech/speakers`.
    DialogueModel {
        Ttsd10 => "moss-ttsd-1.0",
        Ttsd1020260320 => "moss-ttsd-1.0-2026-03-20",
    }
    /// Voice design, `POST /audio/voice/generations`.
    VoiceDesignModel {
        Generator10 => "moss-voice-generator-1.0",
        Generator1020260722 => "moss-voice-generator-1.0-2026-07-22",
    }
    /// `POST /audio/transcriptions`. `moss-transcribe-1.0` went offline on 2026-11-30 and is left out on purpose.
    TranscribeModel {
        DiarizePro => "moss-transcribe-diarize-pro",
        DiarizePro20260703 => "moss-transcribe-diarize-pro-2026-07-03",
        DiarizeFlash20260902 => "moss-transcribe-diarize-flash-2026-09-02",
    }
}

impl SpeechModel {
    /// Only flash models stream and accept `[pause Ns]` markers.
    pub fn is_flash(self) -> bool {
        match self {
            Self::Flash20Preview | Self::Flash20Preview20261104 | Self::Flash15 | Self::Flash1520260626 => true,
            Self::Pro10 | Self::Pro1020260207 => false,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn model_ids_round_trip_and_unknown_ids_are_refused() {
        for m in SpeechModel::ALL {
            assert_eq!(m.as_str().parse::<SpeechModel>(), Ok(*m));
        }
        assert_eq!(serde_json::to_string(&LiveModel::Live).unwrap(), "\"moss-live-1.0\"");
        assert_eq!(
            "moss-transcribe-diarize-flash-2026-09-02".parse::<TranscribeModel>(),
            Ok(TranscribeModel::DiarizeFlash20260902)
        );
        assert!("moss-transcribe-1.0".parse::<TranscribeModel>().is_err());
        assert!(serde_json::from_str::<DialogueModel>("\"moss-ttsd-9\"").is_err());
    }
}
