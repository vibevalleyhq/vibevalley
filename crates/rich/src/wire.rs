//! Contract values across the `vibevalley/rich` native module: a [`Wire`] argument or return is the Rust contract type
//! itself, handed to JS as a plain object and read back through serde, so neither side round-trips a JSON string and
//! `scripts/gen/rich.ts` types it as the generated contract type.

use nsh_core::element::{JsHost, JsIn, JsOwned, JsValue, PropError, TsTypes};
use serde::Serialize;
use serde::de::DeserializeOwned;

/// A contract value (`vibevalley_protocol`) passed to or returned from a native module function.
#[derive(Debug, Clone, PartialEq)]
pub struct Wire<T>(pub T);

impl<T: Serialize + DeserializeOwned> JsValue for Wire<T> {
    fn ts_type(_types: &mut TsTypes) -> String {
        // rich.gen.ts names the contract type from the Rust source; nsh's own declarations are not read.
        "unknown".into()
    }

    fn from_js(value: JsIn<'_>) -> Result<Self, PropError> {
        let json = value.to_json()?;
        serde_json::from_value(json).map(Wire).map_err(|e| PropError(e.to_string()))
    }

    fn to_js<'a>(&self, host: &'a dyn JsHost) -> Result<JsOwned<'a>, PropError> {
        let json = serde_json::to_value(&self.0).map_err(|e| PropError(e.to_string()))?;
        Ok(JsOwned::new(host, host.json(&json)?))
    }
}
