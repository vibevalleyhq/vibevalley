//! `vv_media_*` external MCP tool definitions and handlers.

use std::path::Path;

use schemars::JsonSchema;
use serde::Deserialize;
use vibevalley_protocol::{Caller, JsNumber, MediaImageFormat, MediaImageRequest};

use super::util::{ExternalTool, ToolResult, api_json};
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{RequiredIdArgs, non_empty_trimmed, require_non_empty};

#[derive(Debug, Deserialize, JsonSchema)]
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

pub(super) fn tool_definitions() -> Vec<ExternalTool> {
    external_tools! {
        "vv_media_image_create", "media.image.create", MediaImageCreateArgs => tool_media_image_create: "Submit a non-blocking async AI image generation job (`MediaImageJob`).";
        "vv_media_job_get", "media.job.get", RequiredIdArgs => tool_media_job_get: "Fetch phase, progress, problem, and output attachment metadata for a media job.";
    }
}

async fn tool_media_image_create(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: MediaImageCreateArgs) -> ToolResult {
    let req = MediaImageRequest {
        id: non_empty_trimmed(args.id).unwrap_or_else(|| format!("img_{}", uuid::Uuid::now_v7().simple())),
        prompt: require_non_empty(tool_name, "prompt", &args.prompt)?,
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
    api_json(tools.note.media.create_image_for_caller_async(Caller::User, req).await)
}

async fn tool_media_job_get(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: RequiredIdArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    api_json(tools.note.media.get_async(&id).await)
}
