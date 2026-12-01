macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "provider",
            ProviderGet "provider.get" () -> (ProviderStatus) { can: [User] },
            ProviderUpdate "provider.update" (ProviderUpdate) -> (ProviderStatus) { can: [User] },
            ProviderVerify "provider.verify" (ProviderVerifyRequest) -> (ProviderStatus) { can: [User] },
            ProviderVoiceList "provider.voice.list" (ProviderVoiceRequest) -> (ProviderVoiceListing) { about: ["connection"], can: [User] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
