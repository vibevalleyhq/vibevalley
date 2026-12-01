//! `vv_media_*` external MCP tool definitions and handlers.

use std::path::Path;

use schemars::JsonSchema;
use serde::Deserialize;
use vibevalley_mcp::ToolCallResult;
use vibevalley_protocol::{Caller, JsNumber, MediaImageFormat, MediaImageRequest};

use super::{ExternalTool, IdArgs, format_api_error, non_empty_trimmed};
use crate::agent::tool::ToolRegistry;

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct MediaImageCreateArgs {
    /// Optional idempotency job id (1..80 `[a-zA-Z0-9_-]`; auto-generated if omitted).
    #[serde(default)]
    id: Option<String>,
    /// Text prompt (or layout JSON when `format='layout'`).
    prompt: String,
    /// Prompt format (defaults to `text`).
    #[serde(default)]
    format: Option<MediaImageFormat>,
    /// Image width (multiple of 16 between 256 and 2048, default 1024).
    #[serde(default)]
    width: Option<i64>,
    /// Image height (multiple of 16 between 256 and 2048, default 1024).
    #[serde(default)]
    height: Option<i64>,
    /// Optional deterministic seed.
    #[serde(default)]
    seed: Option<i64>,
    /// Optional inference steps.
    #[serde(default)]
    steps: Option<i64>,
    /// Optional guidance scale.
    #[serde(default)]
    guidance: Option<JsNumber>,
    /// Optional negative prompt.
    #[serde(default)]
    negative_prompt: Option<String>,
    /// Enable prompt enhancement (default false).
    #[serde(default)]
    enhance: Option<bool>,
    /// Include vendor watermark (default true).
    #[serde(default)]
    watermark: Option<bool>,
}

pub(super) fn tool_definitions() -> Vec<ExternalTool> {
    vec![
        external_tool!(
            "vv_media_image_create",
            "media.image.create",
            "Submit a non-blocking async AI image generation job (`MediaImageJob`). Dimensions must be multiples of 16 between 256 and 2048 (max 2,097,152 pixels). Poll with `vv_media_job_get` until phase=`ready`, then import into a note via `vv_note_asset_import`.",
            MediaImageCreateArgs,
            tool_media_image_create
        ),
        external_tool!(
            "vv_media_job_get",
            "media.job.get",
            "Fetch current phase, progress, problem, and output attachment metadata for a media job id.",
            IdArgs,
            tool_media_job_get
        ),
    ]
}

async fn tool_media_image_create(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: MediaImageCreateArgs) -> ToolCallResult {
    let prompt = args.prompt.trim().to_string();
    if prompt.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty prompt"));
    }
    let id = non_empty_trimmed(args.id).unwrap_or_else(|| format!("img_{}", uuid::Uuid::now_v7().simple()));
    let req = MediaImageRequest {
        id,
        prompt,
        format: args.format.unwrap_or(MediaImageFormat::Text),
        width: args.width.unwrap_or(1024),
        height: args.height.unwrap_or(1024),
        seed: args.seed,
        steps: args.steps,
        guidance: args.guidance,
        negative_prompt: args.negative_prompt,
        enhance: args.enhance.unwrap_or(false),
        watermark: args.watermark.unwrap_or(true),
    };
    match tools.note.media.create_image_for_caller_async(Caller::User, req).await {
        Ok(job) => ToolCallResult::json(&job),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

async fn tool_media_job_get(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: IdArgs) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    match tools.note.media.get_async(&id).await {
        Ok(job) => ToolCallResult::json(&job),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}
