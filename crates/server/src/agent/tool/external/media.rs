//! `vv_media_*` external MCP tool definitions and handlers.

use serde::Deserialize;
use serde_json::{Value, json};
use vibevalley_mcp::{ToolCallResult, ToolDef};
use vibevalley_protocol::{Caller, JsNumber, MediaImageFormat, MediaImageRequest};

use super::{decode_args, format_api_error, non_empty_trimmed, tool_def};
use crate::agent::tool::ToolRegistry;

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct MediaImageCreateArgs {
    #[serde(default)]
    id: Option<String>,
    prompt: String,
    #[serde(default)]
    format: Option<MediaImageFormat>,
    #[serde(default)]
    width: Option<i64>,
    #[serde(default)]
    height: Option<i64>,
    #[serde(default)]
    seed: Option<i64>,
    #[serde(default)]
    steps: Option<i64>,
    #[serde(default)]
    guidance: Option<JsNumber>,
    #[serde(default)]
    negative_prompt: Option<String>,
    #[serde(default)]
    enhance: Option<bool>,
    #[serde(default)]
    watermark: Option<bool>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct MediaJobGetArgs {
    id: String,
}

pub(super) fn tool_definitions() -> Vec<ToolDef> {
    vec![
        tool_def(
            "vv_media_image_create",
            "Submit a non-blocking async AI image generation job (`MediaImageJob`). Dimensions must be multiples of 16 between 256 and 2048 (max 2,097,152 pixels). Poll with `vv_media_job_get` until phase=`ready`, then import into a note via `vv_note_asset_import`.",
            json!({
                "type": "object",
                "properties": {
                    "id": { "type": "string", "description": "Optional idempotency job id (1..80 `[a-zA-Z0-9_-]`; auto-generated if omitted)." },
                    "prompt": { "type": "string", "minLength": 1, "maxLength": 4000, "description": "Text prompt (or layout JSON when `format='layout'`)." },
                    "format": { "type": "string", "enum": ["text", "layout"], "description": "Prompt format (defaults to `text`)." },
                    "width": { "type": "integer", "minimum": 256, "maximum": 2048, "description": "Image width (multiple of 16, default 1024)." },
                    "height": { "type": "integer", "minimum": 256, "maximum": 2048, "description": "Image height (multiple of 16, default 1024)." },
                    "seed": { "type": "integer", "description": "Optional deterministic seed." },
                    "steps": { "type": "integer", "description": "Optional inference steps." },
                    "guidance": { "type": "number", "description": "Optional guidance scale." },
                    "negativePrompt": { "type": "string", "description": "Optional negative prompt." },
                    "enhance": { "type": "boolean", "description": "Enable prompt enhancement (default false)." },
                    "watermark": { "type": "boolean", "description": "Include vendor watermark (default true)." }
                },
                "required": ["prompt"]
            }),
        ),
        tool_def(
            "vv_media_job_get",
            "Fetch current phase, progress, problem, and output attachment metadata for a media job id.",
            json!({
                "type": "object",
                "properties": {
                    "id": { "type": "string", "description": "Media job id." }
                },
                "required": ["id"]
            }),
        ),
    ]
}

pub(super) async fn tool_media_image_create(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: MediaImageCreateArgs = match decode_args("vv_media_image_create", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let prompt = args.prompt.trim().to_string();
    if prompt.is_empty() {
        return ToolCallResult::error("vv_media_image_create requires a non-empty prompt");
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

pub(super) async fn tool_media_job_get(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: MediaJobGetArgs = match decode_args("vv_media_job_get", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error("vv_media_job_get requires a non-empty id");
    }
    match tools.note.media.get_async(&id).await {
        Ok(job) => ToolCallResult::json(&job),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}
