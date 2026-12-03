//! MOSS Live model ids and realtime WebSocket service address.

use std::fmt;
use std::str::FromStr;

use serde::{Deserialize, Deserializer, Serialize, Serializer};

pub(crate) const LIVE_URL: &str = "wss://api.mosi.cn/v1/realtime";

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("`{0}` is not a MOSS Live model this client knows")]
pub struct UnknownModel(pub String);

/// Realtime conversation and simultaneous interpretation.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum LiveModel {
    Live,
    Live20261102,
}

impl LiveModel {
    pub const ALL: &'static [LiveModel] = &[LiveModel::Live, LiveModel::Live20261102];

    pub fn as_str(self) -> &'static str {
        match self {
            LiveModel::Live => "moss-live-1.0",
            LiveModel::Live20261102 => "moss-live-1.0-2026-11-02",
        }
    }
}

impl FromStr for LiveModel {
    type Err = UnknownModel;

    fn from_str(s: &str) -> Result<Self, UnknownModel> {
        Self::ALL.iter().copied().find(|m| m.as_str() == s).ok_or_else(|| UnknownModel(s.to_owned()))
    }
}

impl fmt::Display for LiveModel {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl Serialize for LiveModel {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(self.as_str())
    }
}

impl<'de> Deserialize<'de> for LiveModel {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        String::deserialize(d)?.parse().map_err(serde::de::Error::custom)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn live_model_ids_round_trip_and_unknown_ids_are_refused() {
        for m in LiveModel::ALL {
            assert_eq!(m.as_str().parse::<LiveModel>(), Ok(*m));
        }
        assert_eq!(serde_json::to_string(&LiveModel::Live).unwrap(), "\"moss-live-1.0\"");
        assert!("moss-live-9.9".parse::<LiveModel>().is_err());
        assert!(serde_json::from_str::<LiveModel>("\"moss-live-9.9\"").is_err());
    }
}
