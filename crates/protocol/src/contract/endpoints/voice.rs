macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "voice",
            /// Whether MOSS Live takes the key: a session is attached and closed again, nothing is said.
            VoiceMossVerify "voice.moss.verify" () -> (Validation) { can: [User] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
