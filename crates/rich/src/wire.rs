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

/// Converts a Rust `std::any::type_name::<T>()` path for a [`Wire`] type into its TypeScript name.
pub(crate) fn wire_ts_type(rust_name: &str) -> String {
    let trimmed = rust_name.trim();
    if let Some(inner) = strip_generic(trimmed, "Vec") {
        let item = wire_ts_type(inner);
        return if item.contains('|') || item.contains('&') {
            format!("({item})[]")
        } else {
            format!("{item}[]")
        };
    }
    if let Some(inner) = strip_generic(trimmed, "Option") {
        return format!("{} | null", wire_ts_type(inner));
    }
    let bare = last_path_segment(trimmed);
    match bare {
        "String" | "str" => "string".into(),
        "bool" => "boolean".into(),
        "u8" | "u16" | "u32" | "u64" | "usize" | "i8" | "i16" | "i32" | "i64" | "isize" | "f32" | "f64" => "number".into(),
        other => other.into(),
    }
}

fn strip_generic<'a>(ty: &'a str, wrapper: &str) -> Option<&'a str> {
    let open = ty.find('<')?;
    if !ty.ends_with('>') {
        return None;
    }
    let head = last_path_segment(&ty[..open]);
    (head == wrapper).then(|| &ty[open + 1..ty.len() - 1])
}

fn last_path_segment(ty: &str) -> &str {
    ty.rsplit("::").next().unwrap_or(ty).trim()
}

impl<T: Serialize + DeserializeOwned> JsValue for Wire<T> {
    fn ts_type(_types: &mut TsTypes) -> String {
        wire_ts_type(std::any::type_name::<T>())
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
