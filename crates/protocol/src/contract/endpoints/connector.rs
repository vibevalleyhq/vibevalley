macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "connector",
            ConnectorLogin "connector.login" (ConnectorLoginInput) -> (ConnectorStatus) { about: ["id"], can: [User] },
            ConnectorVerify "connector.verify" (ConnectorVerifyInput) -> (ConnectorStatus) { about: ["id"], can: [User] },
            ConnectorLogout "connector.logout" (ConnectorLogoutInput) -> (ConnectorStatus) { about: ["id"], can: [User] },
            ConnectorChannelSet "connector.channel.set" (ConnectorChannelSetInput) -> (ConnectorStatus) { about: ["id"], can: [User] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
