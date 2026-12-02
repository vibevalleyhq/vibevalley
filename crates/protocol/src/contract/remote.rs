use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use crate::Millis;

/// Default bearer token scope for remote interactive clients (mobile, CLI, remote GUI).
pub const SCOPE_REMOTE_CLIENT: &str = "remote:default";
/// Bearer token scope for remote execution machines and ephemeral sandboxes.
pub const SCOPE_REMOTE_MACHINE: &str = "remote:runtime";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "snake_case")]
pub enum RemotePlatform {
    Ios,
    Android,
    Cli,
    Machine,
    Sandbox,
    Other,
}

impl RemotePlatform {
    pub const ALL: [RemotePlatform; 6] = [
        RemotePlatform::Ios,
        RemotePlatform::Android,
        RemotePlatform::Cli,
        RemotePlatform::Machine,
        RemotePlatform::Sandbox,
        RemotePlatform::Other,
    ];

    /// The string on the wire.
    pub fn as_str(self) -> &'static str {
        match self {
            RemotePlatform::Ios => "ios",
            RemotePlatform::Android => "android",
            RemotePlatform::Cli => "cli",
            RemotePlatform::Machine => "machine",
            RemotePlatform::Sandbox => "sandbox",
            RemotePlatform::Other => "other",
        }
    }

    #[allow(clippy::should_implement_trait)]
    pub fn from_str(s: &str) -> Option<RemotePlatform> {
        match s {
            "ios" => Some(RemotePlatform::Ios),
            "android" => Some(RemotePlatform::Android),
            "cli" => Some(RemotePlatform::Cli),
            "machine" => Some(RemotePlatform::Machine),
            "sandbox" => Some(RemotePlatform::Sandbox),
            "other" => Some(RemotePlatform::Other),
            _ => None,
        }
    }
}

impl std::str::FromStr for RemotePlatform {
    type Err = ();

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        RemotePlatform::from_str(s).ok_or(())
    }
}

/// Public metadata for a paired remote device; never exposes `token_hash`.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct RemoteDeviceSummary {
    pub id: String,
    pub name: String,
    pub platform: RemotePlatform,
    pub scope: String,
    pub created_at: Millis,
    pub last_seen_at: Option<Millis>,
    pub expires_at: Option<Millis>,
    pub revoked_at: Option<Millis>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct RemoteStatus {
    pub enabled: bool,
    pub listening: bool,
    pub bind_addr: Option<String>,
    pub port: u16,
    pub lan_ip: Option<String>,
    pub tailscale_ip: Option<String>,
    pub tailscale_host: Option<String>,
    pub tailscale_online: bool,
    pub url: Option<String>,
    pub devices: Vec<RemoteDeviceSummary>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct RemoteEnableRequest {
    pub bind_addr: Option<String>,
    pub port: Option<u16>,
    /// Explicitly opts into plaintext RFC1918 LAN / IPv6 ULA binding (disabled by default).
    pub allow_lan: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct RemotePairCode {
    pub code: String,
    pub pair_url: String,
    pub url: String,
    pub expires_at: Millis,
    pub scope: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct RemotePairExchangeRequest {
    pub code: String,
    pub device_name: String,
    pub platform: RemotePlatform,
    pub scope: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct RemotePairExchangeResult {
    pub device: RemoteDeviceSummary,
    pub token: String,
    pub server_name: String,
    pub version: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct RemoteDeviceRevokeRequest {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct RemoteWhoami {
    pub device: Option<RemoteDeviceSummary>,
    pub caller: String,
    pub server_name: String,
    pub version: String,
    pub channel: String,
    /// Deterministic 16-hex fingerprint of the protocol endpoint/subscription table for client-server handshake.
    pub contract_hash: Option<String>,
}

/// Computes a deterministic 64-bit FNV-1a hex fingerprint of the declared RPC endpoints and subscriptions.
pub fn contract_fingerprint() -> String {
    const FNV_OFFSET: u64 = 0xcbf29ce484222325;
    const FNV_PRIME: u64 = 0x100000001b3;
    let mut hash = FNV_OFFSET;
    let mut feed = |bytes: &[u8]| {
        for &b in bytes {
            hash ^= u64::from(b);
            hash = hash.wrapping_mul(FNV_PRIME);
        }
        hash ^= 0xff;
        hash = hash.wrapping_mul(FNV_PRIME);
    };
    for ep in crate::ENDPOINTS {
        feed(ep.op.as_bytes());
        feed(ep.module.as_bytes());
        for caller in ep.can {
            feed(caller.as_str().as_bytes());
        }
    }
    for sub in crate::SUBSCRIPTIONS {
        feed(sub.name.as_bytes());
    }
    format!("{hash:016x}")
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct RemoteDeviceRotateResult {
    pub device: RemoteDeviceSummary,
    pub token: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct RemoteMediaSignRequest {
    /// Resource path under `/api/v1/` (e.g. `/api/v1/attachment/<id>`).
    pub path: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct RemoteMediaSignResult {
    /// Short-lived, resource-scoped signed URL path (`<path>?did=...&exp=...&sig=...`), never containing a long-lived device token.
    pub url: String,
    pub expires_at: Millis,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "remote";
    types: [
        RemotePlatform,
        RemoteDeviceSummary,
        RemoteStatus,
        RemoteEnableRequest,
        RemotePairCode,
        RemotePairExchangeRequest,
        RemotePairExchangeResult,
        RemoteDeviceRevokeRequest,
        RemoteDeviceRotateResult,
        RemoteMediaSignRequest,
        RemoteMediaSignResult,
        RemoteWhoami,
    ];
    aliases: [];
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn contract_fingerprint_is_deterministic_16_hex_and_whoami_roundtrips() {
        let a = contract_fingerprint();
        let b = contract_fingerprint();
        assert_eq!(a, b);
        assert_eq!(a.len(), 16);
        assert!(a.bytes().all(|c| c.is_ascii_hexdigit()));

        let whoami = RemoteWhoami {
            device: None,
            caller: "remote".into(),
            server_name: "mac".into(),
            version: "0.4.0".into(),
            channel: "alpha".into(),
            contract_hash: Some(a.clone()),
        };
        let encoded = serde_json::to_value(&whoami).unwrap();
        assert_eq!(encoded["contractHash"], a);
        let decoded: RemoteWhoami = serde_json::from_value(encoded).unwrap();
        assert_eq!(decoded, whoami);
    }
}
