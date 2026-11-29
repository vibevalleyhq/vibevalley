//! External MCP tool definitions and dispatch (`vv_*` tools on `POST /mcp`).
//!
//! Replaces the retired `vibevalley mcp` stdio proxy by serving all 43 `vv_*` tools
//! directly from `vibevalley-server`'s Streamable HTTP endpoint over typed domain services.

mod agent;
mod issue;
mod media;
mod note;
mod note_defs;
mod util;
mod vdp;

use std::path::Path;

use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use vibevalley_mcp::{ToolCallResult, ToolDef};
use vibevalley_protocol::ApiError;

use crate::agent::tool::ToolRegistry;
pub(super) use util::{ReadMode, image_dimensions, is_multimodal_image_mime, write_exported_file_async};

pub(super) fn tool_def(name: &str, description: &str, input_schema: Value) -> ToolDef {
    ToolDef {
        name: name.to_owned(),
        description: description.to_owned(),
        input_schema,
    }
}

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

/// Returns all 43 external `vv_*` MCP tool definitions.
pub fn external_tool_definitions() -> Vec<ToolDef> {
    let mut defs = agent::tool_definitions();
    defs.extend(issue::tool_definitions());
    defs.extend(media::tool_definitions());
    defs.extend(note_defs::tool_definitions());
    defs.extend(vdp::tool_definitions());
    defs
}

/// Returns whether `name` is one of the 42 external `vv_*` tools served on `POST /mcp`.
pub fn is_external_tool(name: &str) -> bool {
    matches!(
        name,
        "vv_agent_list"
            | "vv_agent_register"
            | "vv_issue_list"
            | "vv_issue_get"
            | "vv_issue_create"
            | "vv_issue_update"
            | "vv_issue_comment"
            | "vv_attachment_upload"
            | "vv_attachment_read"
            | "vv_media_image_create"
            | "vv_media_job_get"
            | "vv_note_list"
            | "vv_note_get"
            | "vv_note_create"
            | "vv_note_read"
            | "vv_note_write"
            | "vv_note_patch"
            | "vv_note_suggest"
            | "vv_note_tree_move"
            | "vv_note_link_list"
            | "vv_entity_link_list"
            | "vv_entity_link_create"
            | "vv_entity_link_delete"
            | "vv_note_asset_import"
            | "vv_note_cover_set"
            | "vv_doc_view"
            | "vv_doc_append_block"
            | "vv_base_create"
            | "vv_base_view"
            | "vv_base_schema_mutate"
            | "vv_base_view_mutate"
            | "vv_base_row_mutate"
            | "vv_base_upsert_row"
            | "vv_base_run_agent_column"
            | "vv_vdp_discover"
            | "vv_vdp_targets"
            | "vv_vdp_state"
            | "vv_vdp_navigate"
            | "vv_vdp_resize"
            | "vv_vdp_theme"
            | "vv_vdp_ui_query"
            | "vv_vdp_ui_press"
            | "vv_vdp_screenshot"
            | "vv_vdp_input"
            | "vv_vdp_call"
    )
}

/// Executes an external `vv_*` MCP tool directly against server domain services.
pub async fn call_external_tool_async(tools: &ToolRegistry, server_home: Option<&Path>, name: &str, args_json: &str) -> ToolCallResult {
    let args: Value = match serde_json::from_str(args_json) {
        Ok(Value::Null) => json!({}),
        Ok(v) => v,
        Err(err) => return ToolCallResult::error(format!("invalid JSON arguments for {name}: {err}")),
    };
    match name {
        "vv_agent_list" => agent::tool_agent_list(tools, args).await,
        "vv_agent_register" => agent::tool_agent_register(tools, args).await,
        "vv_issue_list" => issue::tool_issue_list(tools, args).await,
        "vv_issue_get" => issue::tool_issue_get(tools, args).await,
        "vv_issue_create" => issue::tool_issue_create(tools, args).await,
        "vv_issue_update" => issue::tool_issue_update(tools, args).await,
        "vv_issue_comment" => issue::tool_issue_comment(tools, args).await,
        "vv_attachment_upload" => issue::tool_attachment_upload(tools, args).await,
        "vv_attachment_read" => issue::tool_attachment_read(tools, args).await,
        "vv_media_image_create" => media::tool_media_image_create(tools, args).await,
        "vv_media_job_get" => media::tool_media_job_get(tools, args).await,
        "vv_note_list" => note::tool_note_list(tools, args).await,
        "vv_note_get" => note::tool_note_get(tools, args).await,
        "vv_note_create" => note::tool_note_create(tools, args).await,
        "vv_note_read" => note::tool_note_read(tools, args).await,
        "vv_note_write" => note::tool_note_write(tools, args).await,
        "vv_note_patch" => note::tool_note_patch(tools, args).await,
        "vv_note_suggest" => note::tool_note_suggest(tools, args).await,
        "vv_note_tree_move" => note::tool_note_tree_move(tools, args).await,
        "vv_note_link_list" => note::tool_note_link_list(tools, args).await,
        "vv_entity_link_list" => note::tool_entity_link_list(tools, args).await,
        "vv_entity_link_create" => note::tool_entity_link_create(tools, args).await,
        "vv_entity_link_delete" => note::tool_entity_link_delete(tools, args).await,
        "vv_note_asset_import" => note::tool_note_asset_import(tools, args).await,
        "vv_note_cover_set" => note::tool_note_cover_set(tools, args).await,
        "vv_doc_view" => note::tool_doc_view(tools, args).await,
        "vv_doc_append_block" => note::tool_doc_append_block(tools, args).await,
        "vv_base_create" => note::tool_base_create(tools, args).await,
        "vv_base_view" => note::tool_base_view(tools, args).await,
        "vv_base_schema_mutate" => note::tool_base_schema_mutate(tools, args).await,
        "vv_base_view_mutate" => note::tool_base_view_mutate(tools, args).await,
        "vv_base_row_mutate" => note::tool_base_row_mutate(tools, args).await,
        "vv_base_upsert_row" => note::tool_base_upsert_row(tools, args).await,
        "vv_base_run_agent_column" => note::tool_base_run_agent_column(tools, args).await,
        "vv_vdp_discover" => vdp::tool_vdp_discover(tools, server_home, args).await,
        "vv_vdp_targets" => vdp::tool_vdp_targets(tools, server_home, args).await,
        "vv_vdp_state" => vdp::tool_vdp_state(tools, server_home, args).await,
        "vv_vdp_navigate" => vdp::tool_vdp_navigate(tools, server_home, args).await,
        "vv_vdp_resize" => vdp::tool_vdp_resize(tools, server_home, args).await,
        "vv_vdp_theme" => vdp::tool_vdp_theme(tools, server_home, args).await,
        "vv_vdp_ui_query" => vdp::tool_vdp_ui_query(tools, server_home, args).await,
        "vv_vdp_ui_press" => vdp::tool_vdp_ui_press(tools, server_home, args).await,
        "vv_vdp_screenshot" => vdp::tool_vdp_screenshot(tools, server_home, args).await,
        "vv_vdp_input" => vdp::tool_vdp_input(tools, server_home, args).await,
        "vv_vdp_call" => vdp::tool_vdp_call(tools, server_home, args).await,
        _ => ToolCallResult::error(format!("unknown tool: {name}")),
    }
}
