//! Helpers for deriving MCP tool JSON Schemas directly from protocol contract types.

use schemars::JsonSchema;
use serde_json::Value;

/// Derives a JSON Schema object for an MCP tool's input type `T`.
///
/// Strips the top-level `$schema` URI so the resulting object matches MCP `inputSchema`.
pub fn mcp_input_schema<T: JsonSchema>() -> Value {
    let mut value = schemars::schema_for!(T).to_value();
    if let Value::Object(ref mut map) = value {
        map.remove("$schema");
    }
    value
}
