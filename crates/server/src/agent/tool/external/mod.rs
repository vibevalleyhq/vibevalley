//! External MCP tool definitions and dispatch (`vv_*` tools on `POST /mcp`).
//!
//! Replaces the retired `vibevalley mcp` stdio proxy by serving all 45 `vv_*` tools
//! directly from `vibevalley-server`'s Streamable HTTP endpoint over typed domain services.
//! Each tool is declared once via `external_tool!` with its canonical op, description,
//! `schemars`-derived input schema, and typed handler.

macro_rules! external_tool {
    ($name:expr, $op:expr, $desc:expr, $args:ty, $handler:path) => {{
        fn call<'a>(
            tools: &'a crate::agent::tool::ToolRegistry,
            server_home: Option<&'a std::path::Path>,
            name: &'static str,
            raw_args: serde_json::Value,
        ) -> crate::BoxFuture<'a, vibevalley_mcp::ToolCallResult> {
            Box::pin(async move {
                let args: $args = match $crate::agent::tool::external::decode_args(name, raw_args) {
                    Ok(a) => a,
                    Err(res) => return res,
                };
                $handler(tools, server_home, name, args).await
            })
        }
        $crate::agent::tool::external::ExternalTool {
            name: $name,
            op: $op,
            description: $desc,
            schema: vibevalley_protocol::mcp_input_schema::<$args>,
            call,
        }
    }};
}

mod agent;
mod issue;
mod media;
mod note;
mod note_defs;
mod util;
mod vdp;

use std::path::Path;
use std::sync::LazyLock;

use schemars::JsonSchema;
use serde::Deserialize;
use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use vibevalley_mcp::{ToolCallResult, ToolDef};
use vibevalley_protocol::ApiError;

use crate::BoxFuture;
use crate::agent::tool::ToolRegistry;
pub(super) use util::{ReadMode, image_dimensions, is_multimodal_image_mime, write_exported_file_async};

pub(super) struct ExternalTool {
    pub name: &'static str,
    #[cfg_attr(not(test), allow(dead_code))]
    pub op: &'static str,
    pub description: &'static str,
    pub schema: fn() -> Value,
    pub call: for<'a> fn(&'a ToolRegistry, Option<&'a Path>, &'static str, Value) -> BoxFuture<'a, ToolCallResult>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct IdArgs {
    /// Target resource id.
    pub id: String,
}

static EXTERNAL_TOOLS: LazyLock<Vec<ExternalTool>> = LazyLock::new(|| {
    let mut defs = agent::tool_definitions();
    defs.extend(issue::tool_definitions());
    defs.extend(media::tool_definitions());
    defs.extend(note_defs::tool_definitions());
    defs.extend(vdp::tool_definitions());
    defs
});

pub(super) fn non_empty_trimmed(raw: Option<String>) -> Option<String> {
    raw.map(|s| s.trim().to_string()).filter(|s| !s.is_empty())
}

pub(super) fn decode_args<T: DeserializeOwned>(tool_name: &str, args: Value) -> Result<T, ToolCallResult> {
    serde_json::from_value(args).map_err(|err| ToolCallResult::error(format!("invalid arguments for {tool_name}: {err}")))
}

pub(super) fn format_api_error(err: &ApiError) -> String {
    format!("{}: {} (bizCode {})", err.biz_code.name(), err.message, err.biz_code.code())
}

pub(super) fn issue_ref(raw: &str) -> String {
    let trimmed = raw.trim();
    if let Some(rest) = trimmed.strip_prefix('#')
        && !rest.is_empty()
        && rest.bytes().all(|b| b.is_ascii_digit())
    {
        return rest.to_owned();
    }
    trimmed.to_owned()
}

/// Returns all 45 external `vv_*` MCP tool definitions.
pub fn external_tool_definitions() -> Vec<ToolDef> {
    EXTERNAL_TOOLS
        .iter()
        .map(|t| ToolDef {
            name: t.name.to_owned(),
            description: t.description.to_owned(),
            input_schema: (t.schema)(),
        })
        .collect()
}

/// Returns whether `name` is one of the 45 external `vv_*` tools served on `POST /mcp`.
pub fn is_external_tool(name: &str) -> bool {
    EXTERNAL_TOOLS.iter().any(|t| t.name == name)
}

/// Executes an external `vv_*` MCP tool directly against server domain services.
pub async fn call_external_tool_async(tools: &ToolRegistry, server_home: Option<&Path>, name: &str, args_json: &str) -> ToolCallResult {
    let args: Value = match serde_json::from_str(args_json) {
        Ok(Value::Null) => json!({}),
        Ok(v) => v,
        Err(err) => return ToolCallResult::error(format!("invalid JSON arguments for {name}: {err}")),
    };
    match EXTERNAL_TOOLS.iter().find(|t| t.name == name) {
        Some(tool) => (tool.call)(tools, server_home, tool.name, args).await,
        None => ToolCallResult::error(format!("unknown tool: {name}")),
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashSet;

    use serde_json::Value;
    use vibevalley_protocol::{AgentExecutionMode, AgentRole, BaseMutateOp, EntityKind, IssueStatus, MediaImageFormat, NoteType, Priority};

    use super::{EXTERNAL_TOOLS, external_tool_definitions, is_external_tool};

    fn collect_enum_values<'a>(schema: &'a Value, root: &'a Value, prop: &str) -> Vec<&'a str> {
        let Some(prop_val) = schema.get("properties").and_then(|p| p.get(prop)) else {
            return Vec::new();
        };
        if let Some(arr) = prop_val.get("enum").and_then(Value::as_array) {
            return arr.iter().filter_map(Value::as_str).collect();
        }
        if let Some(ref_path) = prop_val.get("$ref").and_then(Value::as_str)
            && let Some(def_name) = ref_path.strip_prefix("#/$defs/")
            && let Some(arr) = root
                .get("$defs")
                .and_then(|d| d.get(def_name))
                .and_then(|s| s.get("enum"))
                .and_then(Value::as_array)
        {
            return arr.iter().filter_map(Value::as_str).collect();
        }
        for key in ["anyOf", "oneOf"] {
            if let Some(variants) = prop_val.get(key).and_then(Value::as_array) {
                for v in variants {
                    if let Some(arr) = v.get("enum").and_then(Value::as_array) {
                        return arr.iter().filter_map(Value::as_str).collect();
                    }
                    if let Some(ref_path) = v.get("$ref").and_then(Value::as_str)
                        && let Some(def_name) = ref_path.strip_prefix("#/$defs/")
                        && let Some(arr) = root
                            .get("$defs")
                            .and_then(|d| d.get(def_name))
                            .and_then(|s| s.get("enum"))
                            .and_then(Value::as_array)
                    {
                        return arr.iter().filter_map(Value::as_str).collect();
                    }
                }
            }
        }
        Vec::new()
    }

    #[test]
    fn all_tools_declare_unique_name_op_and_object_schema() {
        assert_eq!(EXTERNAL_TOOLS.len(), 46);
        let mut names = HashSet::new();
        for tool in EXTERNAL_TOOLS.iter() {
            assert!(tool.name.starts_with("vv_"), "unexpected tool name: {}", tool.name);
            assert!(names.insert(tool.name), "duplicate tool name: {}", tool.name);
            assert!(!tool.op.is_empty(), "tool {} must declare an op", tool.name);
            assert!(!tool.description.is_empty(), "tool {} must have a description", tool.name);
            assert!(is_external_tool(tool.name));
            let schema = (tool.schema)();
            assert_eq!(
                schema.get("type").and_then(Value::as_str),
                Some("object"),
                "tool {} schema must be object",
                tool.name
            );
            assert!(schema.get("properties").is_some(), "tool {} schema must have properties", tool.name);
        }
        assert_eq!(external_tool_definitions().len(), 46);
    }

    #[test]
    fn derived_enum_values_match_protocol_all_variants() {
        let defs = external_tool_definitions();
        let find = |name: &str| defs.iter().find(|d| d.name == name).unwrap();

        let issue_list = &find("vv_issue_list").input_schema;
        let expected_statuses: Vec<&str> = IssueStatus::ALL.into_iter().map(IssueStatus::as_str).collect();
        assert_eq!(collect_enum_values(issue_list, issue_list, "status"), expected_statuses);

        let issue_create = &find("vv_issue_create").input_schema;
        let expected_priorities: Vec<&str> = Priority::ALL.into_iter().map(Priority::as_str).collect();
        assert_eq!(collect_enum_values(issue_create, issue_create, "priority"), expected_priorities);

        let agent_list = &find("vv_agent_list").input_schema;
        let expected_roles: Vec<&str> = AgentRole::ALL.into_iter().map(AgentRole::as_str).collect();
        let expected_modes: Vec<&str> = AgentExecutionMode::ALL.into_iter().map(AgentExecutionMode::as_str).collect();
        assert_eq!(collect_enum_values(agent_list, agent_list, "role"), expected_roles);
        assert_eq!(collect_enum_values(agent_list, agent_list, "mode"), expected_modes);

        let media_create = &find("vv_media_image_create").input_schema;
        assert_eq!(
            collect_enum_values(media_create, media_create, "format"),
            vec![MediaImageFormat::Text.as_str(), MediaImageFormat::Layout.as_str()]
        );

        let note_create = &find("vv_note_create").input_schema;
        let expected_note_types: Vec<&str> = NoteType::ALL.into_iter().map(NoteType::as_str).collect();
        assert_eq!(collect_enum_values(note_create, note_create, "noteType"), expected_note_types);

        let link_list = &find("vv_entity_link_list").input_schema;
        let expected_entities: Vec<&str> = EntityKind::ALL.into_iter().map(EntityKind::as_str).collect();
        assert_eq!(collect_enum_values(link_list, link_list, "entityKind"), expected_entities);

        let base_row_mutate = &find("vv_base_row_mutate").input_schema;
        let expected_ops: Vec<&str> = BaseMutateOp::ALL
            .into_iter()
            .map(|o| match o {
                BaseMutateOp::Add => "add",
                BaseMutateOp::Update => "update",
                BaseMutateOp::Delete => "delete",
                BaseMutateOp::Reorder => "reorder",
                BaseMutateOp::Upsert => "upsert",
            })
            .collect();
        assert_eq!(collect_enum_values(base_row_mutate, base_row_mutate, "op"), expected_ops);
    }
}
