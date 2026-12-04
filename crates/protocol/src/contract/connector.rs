#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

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

crate::wire_types! {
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

    #[derive(Default)]
    pub struct ConnectorLogin {
        pub force: Option<bool>,
        pub app_id: Option<String>,
        pub secret: Option<String>,
    }

    #[derive(Default)]
    pub struct VerifyRequest {
        pub code: String,
    }

    #[derive(Default)]
    pub struct ConnectorsChannelRequest {
        pub channel: String,
    }

    pub struct FactConnectorChanged {
        pub at: i64,
        pub status: ConnectorStatus,
    }

    #[derive(Default)]
    pub struct ConnectorLoginInput {
        pub id: String,
        pub force: Option<bool>,
        pub app_id: Option<String>,
        pub secret: Option<String>,
    }

    #[derive(Default)]
    pub struct ConnectorVerifyInput {
        pub id: String,
        pub code: String,
    }

    #[derive(Default)]
    pub struct ConnectorLogoutInput {
        pub id: String,
    }

    #[derive(Default)]
    pub struct ConnectorChannelSetInput {
        pub id: String,
        pub channel: String,
    }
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
