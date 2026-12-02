#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

crate::wire_enum! {
    pub enum ConnectorID {
        Weixin => "weixin",
        Feishu => "feishu",
        Qq => "qq",
    }
}

crate::wire_enum! {
    pub enum ConnectorState {
        Off => "off",
        Waiting => "waiting",
        Scanned => "scanned",
        Verify => "verify",
        Pairing => "pairing",
        Connected => "connected",
        Paused => "paused",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ConnectorStatus {
    pub id: ConnectorID,
    pub state: ConnectorState,
    pub qr: String,
    pub pair_code: String,
    pub channel: Option<String>,
    pub user: Option<String>,
    pub since: Option<i64>,
    pub last_inbound: Option<i64>,
    pub paused_until: Option<i64>,
    pub pending: i64,
    pub error: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ConnectorLogin {
    pub force: Option<bool>,
    pub app_id: Option<String>,
    pub secret: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct VerifyRequest {
    pub code: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ConnectorsChannelRequest {
    pub channel: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactConnectorChanged {
    pub at: i64,
    pub status: ConnectorStatus,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ConnectorLoginInput {
    pub id: String,
    pub force: Option<bool>,
    pub app_id: Option<String>,
    pub secret: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ConnectorVerifyInput {
    pub id: String,
    pub code: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ConnectorLogoutInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ConnectorChannelSetInput {
    pub id: String,
    pub channel: String,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "connector";
    types: [ConnectorID,
    ConnectorState,
    ConnectorStatus,
    ConnectorLogin,
    VerifyRequest,
    ConnectorsChannelRequest,
    FactConnectorChanged,
    ConnectorLoginInput,
    ConnectorVerifyInput,
    ConnectorLogoutInput,
    ConnectorChannelSetInput];
    aliases: [];
}
