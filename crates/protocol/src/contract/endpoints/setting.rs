macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "setting",
            SettingGet "setting.get" () -> (SettingsStatus) { can: [User, Remote] },
            /// The first thing Save would refuse in these settings, without saving them.
            SettingValidate "setting.validate" (SettingsUpdate) -> (Validation) { can: [User, Remote] },
            SettingUpdate "setting.update" (SettingsUpdate) -> (SettingsStatus) { can: [User] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
