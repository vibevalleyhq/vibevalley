//! Contract values across the `vibevalley/rich` native module: a [`Wire`] argument or return is the Rust contract type
//! itself, handed to JS as a plain object and read back through serde, so neither side round-trips a JSON string and
//! `scripts/gen/rich.ts` types it as the generated contract type.

use std::collections::BTreeMap;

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

/// A plain JS object (`Readonly<Record<string, unknown>>`) handed across `"vibevalley/rich"` directly as a JS object
/// without stringifying it to JSON and parsing it back.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct JsonObject(pub BTreeMap<String, serde_json::Value>);

impl JsonObject {
    pub fn as_map(&self) -> &BTreeMap<String, serde_json::Value> {
        &self.0
    }

    pub fn is_empty(&self) -> bool {
        self.0.is_empty()
    }
}

impl From<BTreeMap<String, serde_json::Value>> for JsonObject {
    fn from(map: BTreeMap<String, serde_json::Value>) -> Self {
        Self(map)
    }
}

impl JsValue for JsonObject {
    fn ts_type(_types: &mut TsTypes) -> String {
        "Readonly<Record<string, unknown>>".into()
    }

    fn from_js(value: JsIn<'_>) -> Result<Self, PropError> {
        match value.to_json()? {
            serde_json::Value::Object(map) => Ok(Self(map.into_iter().collect())),
            serde_json::Value::Null => Ok(Self::default()),
            other => Err(PropError(format!("expected JSON object, got {other}"))),
        }
    }

    fn to_js<'a>(&self, host: &'a dyn JsHost) -> Result<JsOwned<'a>, PropError> {
        let map: serde_json::Map<String, serde_json::Value> = self.0.iter().map(|(k, v)| (k.clone(), v.clone())).collect();
        Ok(JsOwned::new(host, host.json(&serde_json::Value::Object(map))?))
    }
}
