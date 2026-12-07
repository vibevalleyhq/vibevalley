use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::sync::LazyLock;

use schemars::JsonSchema;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use v_oar::mcp::{ContentBlock, ToolCallResult, ToolDef};
use vibevalley_protocol::ApiError;

use super::{agent, issue, media, note, vdp};
use crate::BoxFuture;
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{ToolApiExt, ToolCallError, ToolDisplayExt, ToolOutcome, mcp_input_schema, minimal_example_from_schema, non_empty_trimmed};

pub(super) type ToolResult = ToolOutcome<ToolCallResult>;

/// Explicit typed invocation context passed to every external MCP tool handler
/// (replaces implicit `tokio::task_local!` caller-hint smuggling and 4-arg boilerplate).
#[derive(Clone, Copy)]
pub(super) struct ExternalCtx<'a> {
    pub tools: &'a ToolRegistry,
    pub home: Option<&'a Path>,
    pub name: &'static str,
    pub caller_hint: Option<&'a str>,
}

macro_rules! external_tool_entry {
    ($name:literal, $op:literal, $args:ty => shared $shared:path : $desc:literal) => {{
        fn call<'a>(
            ctx: $crate::agent::tool::external::util::ExternalCtx<'a>,
            raw_args: serde_json::Value,
        ) -> crate::BoxFuture<'a, v_oar::mcp::ToolCallResult> {
            Box::pin(async move {
                let res: $crate::agent::tool::external::util::ToolResult = async {
                    let req: $args = $crate::agent::tool::external::util::decode_args(ctx.name, raw_args)?;
                    let caller = crate::agent::tool::shared::ToolCaller::external(None);
                    let out = $shared(ctx.tools, &caller, ctx.name, req).await?;
                    $crate::agent::tool::external::util::ok_json(&out)
                }
                .await;
                match res {
                    Ok(ok) => ok,
                    Err(err) => v_oar::mcp::ToolCallResult::error(err.to_string()),
                }
            })
        }
        $crate::agent::tool::external::util::ToolSpec {
            name: $name,
            op: $op,
            description: $desc,
            schema: crate::agent::tool::shared::mcp_input_schema::<$args>,
            call,
        }
    }};
    ($name:literal, $op:literal, $args:ty => $handler:path : $desc:literal) => {{
        fn call<'a>(
            ctx: $crate::agent::tool::external::util::ExternalCtx<'a>,
            raw_args: serde_json::Value,
        ) -> crate::BoxFuture<'a, v_oar::mcp::ToolCallResult> {
            Box::pin(async move {
                let res: $crate::agent::tool::external::util::ToolResult = async {
                    let args: $args = $crate::agent::tool::external::util::decode_args(ctx.name, raw_args)?;
                    $handler(ctx, args).await
                }
                .await;
                match res {
                    Ok(ok) => ok,
                    Err(err) => v_oar::mcp::ToolCallResult::error(err.to_string()),
                }
            })
        }
        $crate::agent::tool::external::util::ToolSpec {
            name: $name,
            op: $op,
            description: $desc,
            schema: crate::agent::tool::shared::mcp_input_schema::<$args>,
            call,
        }
    }};
}

macro_rules! external_tools {
    (@acc [$($out:expr,)*]) => { vec![$($out),*] };
    (@acc [$($out:expr,)*] $name:literal, $op:literal, $args:ty => shared $shared:path : $desc:literal; $($rest:tt)*) => {
        external_tools!(@acc [$($out,)* external_tool_entry!($name, $op, $args => shared $shared : $desc),] $($rest)*)
    };
    (@acc [$($out:expr,)*] $name:literal, $op:literal, $args:ty => $handler:path : $desc:literal; $($rest:tt)*) => {
        external_tools!(@acc [$($out,)* external_tool_entry!($name, $op, $args => $handler : $desc),] $($rest)*)
    };
    ($($tt:tt)*) => {
        external_tools!(@acc [] $($tt)*)
    };
}

/// Unified declarative specification for one external `vv_*` MCP tool.
pub(super) struct ToolSpec {
    pub name: &'static str,
    #[cfg_attr(not(test), allow(dead_code))]
    pub op: &'static str,
    pub description: &'static str,
    pub schema: fn() -> Value,
    pub call: for<'a> fn(ExternalCtx<'a>, Value) -> BoxFuture<'a, ToolCallResult>,
}

pub(super) static EXTERNAL_TOOLS: LazyLock<Vec<ToolSpec>> = LazyLock::new(|| {
    let mut defs = agent::tool_definitions();
    defs.extend(issue::tool_definitions());
    defs.extend(media::tool_definitions());
    defs.extend(note::tool_definitions());
    defs.extend(vdp::tool_definitions());
    defs
});

static EXTERNAL_TOOL_INDEX: LazyLock<HashMap<&'static str, usize>> =
    LazyLock::new(|| EXTERNAL_TOOLS.iter().enumerate().map(|(idx, spec)| (spec.name, idx)).collect());

static EXTERNAL_TOOL_DEFS: LazyLock<Vec<ToolDef>> = LazyLock::new(|| {
    EXTERNAL_TOOLS
        .iter()
        .map(|t| ToolDef {
            name: t.name.to_owned(),
            description: t.description.to_owned(),
            input_schema: (t.schema)(),
        })
        .collect()
});

pub(super) fn decode_args<T: DeserializeOwned + JsonSchema>(tool_name: &str, args: Value) -> ToolOutcome<T> {
    serde_json::from_value(args).map_err(|err| {
        let example = minimal_example_from_schema(&mcp_input_schema::<T>());
        ToolCallError::invalid_input(format!("invalid arguments for {tool_name}: {err} (example: {example})"))
    })
}

pub(super) fn ok_json<T: Serialize>(val: &T) -> ToolResult {
    Ok(ToolCallResult::json(val))
}

pub(super) fn api_json<T: Serialize>(res: Result<T, ApiError>) -> ToolResult {
    res.tool_api().map(|v| ToolCallResult::json(&v))
}

pub(in crate::agent::tool) fn external_tool_definitions() -> Vec<ToolDef> {
    EXTERNAL_TOOL_DEFS.clone()
}

pub(in crate::agent::tool) fn is_external_tool(name: &str) -> bool {
    EXTERNAL_TOOL_INDEX.contains_key(name)
}

pub(in crate::agent::tool) async fn call_external_tool(
    tools: &ToolRegistry,
    server_home: Option<&Path>,
    name: &str,
    args: Value,
    caller_hint: Option<&str>,
) -> ToolCallResult {
    let args = if args.is_null() { json!({}) } else { args };
    let hint = caller_hint.map(str::trim).filter(|s| !s.is_empty());
    match EXTERNAL_TOOL_INDEX.get(name).and_then(|&idx| EXTERNAL_TOOLS.get(idx)) {
        Some(tool) => {
            let ctx = ExternalCtx {
                tools,
                home: server_home,
                name: tool.name,
                caller_hint: hint,
            };
            (tool.call)(ctx, args).await
        }
        None => ToolCallResult::error(format!("unknown tool: {name}")),
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, schemars::JsonSchema)]
#[serde(rename_all = "lowercase")]
pub(super) enum ReadMode {
    Auto,
    Text,
    Image,
}

pub(super) fn is_multimodal_image_mime(mime: &str) -> bool {
    matches!(
        mime.trim().to_ascii_lowercase().as_str(),
        "image/png" | "image/jpeg" | "image/jpg" | "image/webp" | "image/gif"
    )
}

pub(super) fn image_dimensions(bytes: &[u8]) -> (Option<u32>, Option<u32>) {
    imagesize::blob_size(bytes).map_or((None, None), |s| {
        (u32::try_from(s.width).ok().filter(|&v| v > 0), u32::try_from(s.height).ok().filter(|&v| v > 0))
    })
}

pub(super) async fn write_exported_file(export_root: Option<&Path>, dest: &str, bytes: &[u8]) -> ToolOutcome<PathBuf> {
    let trimmed = dest.trim();
    if trimmed.is_empty() || trimmed.contains('\0') {
        return Err(ToolCallError::invalid_input("exportToPath must be a non-empty valid file path"));
    }
    let root_dir = export_root
        .map(|h| h.join("exports"))
        .ok_or_else(|| ToolCallError::failed("exportToPath requires an active server export root"))?;
    v_core::fs::create_dir_all(&root_dir)
        .await
        .tool_ctx(format_args!("failed to prepare export root '{}'", root_dir.display()))?;
    let rooted = v_core::fs::RootedPath::new(&root_dir).tool_ctx(format_args!("failed to resolve export root '{}'", root_dir.display()))?;

    let candidate = Path::new(trimmed);
    let confined = if candidate.is_absolute() {
        let rel = candidate
            .strip_prefix(rooted.root())
            .or_else(|_| candidate.strip_prefix(&root_dir))
            .map_err(|_| {
                ToolCallError::invalid_input(format!(
                    "invalid exportToPath '{trimmed}': path escapes allowed export root '{}'",
                    rooted.root().display()
                ))
            })?;
        let rel_str = rel
            .to_str()
            .ok_or_else(|| ToolCallError::invalid_input(format!("invalid exportToPath '{trimmed}': non-UTF-8 path")))?;
        rooted
            .join_str(rel_str)
            .map_err(|e| ToolCallError::invalid_input(format!("invalid exportToPath '{trimmed}': {e}")))?
    } else {
        rooted
            .join_str(trimmed)
            .map_err(|e| ToolCallError::invalid_input(format!("invalid exportToPath '{trimmed}': {e}")))?
    };

    let target = confined.into_path_buf();
    v_core::fs::write(&target, bytes)
        .await
        .tool_ctx(format_args!("failed to write exportToPath '{}'", target.display()))?;
    Ok(target)
}

#[derive(Debug, Clone, Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct BinaryReadMeta {
    pub id: String,
    pub mime: String,
    pub size: u64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub name: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub path: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub hash: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub exported_path: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub width: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub height: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub note_type: Option<vibevalley_protocol::NoteType>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub seq: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub version: Option<i64>,
}

impl BinaryReadMeta {
    pub(super) fn new(id: String, mime: String, size: u64) -> Self {
        Self {
            id,
            mime,
            size,
            ..Default::default()
        }
    }
}

#[derive(Debug, Clone, Copy)]
pub(super) struct NoteImageExtraMeta {
    pub note_type: vibevalley_protocol::NoteType,
    pub seq: i64,
    pub version: i64,
}

pub(super) struct BinaryReadSpec<'a> {
    pub tool_name: &'static str,
    pub label: &'a str,
    pub mime: &'a str,
    pub is_image: bool,
    pub raw_bytes: Option<&'a [u8]>,
    pub image_b64: Option<String>,
    pub mode: Option<ReadMode>,
    pub export_root: Option<&'a Path>,
    pub export_to_path: Option<String>,
    pub base_meta: BinaryReadMeta,
    pub image_extra_meta: Option<NoteImageExtraMeta>,
}

pub(super) async fn export_or_image_result(spec: BinaryReadSpec<'_>) -> ToolOutcome<Option<ToolCallResult>> {
    let bytes = spec.raw_bytes.unwrap_or_default();
    if let Some(export_dest) = non_empty_trimmed(spec.export_to_path) {
        let written = write_exported_file(spec.export_root, &export_dest, bytes).await?;
        let mut out = spec.base_meta;
        out.exported_path = Some(written.to_string_lossy().into_owned());
        if spec.is_image {
            let (width, height) = image_dimensions(bytes);
            out.width = width;
            out.height = height;
        }
        return Ok(Some(ToolCallResult::json(&out)));
    }

    if spec.is_image && spec.mode != Some(ReadMode::Text) {
        let (width, height) = image_dimensions(bytes);
        let mut meta = spec.base_meta;
        meta.width = width;
        meta.height = height;
        if let Some(extra) = spec.image_extra_meta {
            meta.note_type = Some(extra.note_type);
            meta.seq = Some(extra.seq);
            meta.version = Some(extra.version);
        }
        let text = serde_json::to_string(&meta).tool_ctx("failed to serialize image metadata")?;
        return Ok(Some(ToolCallResult {
            content: vec![
                ContentBlock::Image {
                    data: spec.image_b64.unwrap_or_default(),
                    mime_type: spec.mime.to_owned(),
                },
                ContentBlock::Text { text },
            ],
            is_error: false,
        }));
    }

    if spec.mode == Some(ReadMode::Image) {
        return Err(ToolCallError::invalid_input(format!(
            "{}: '{}' has mime '{}' which is not an image",
            spec.tool_name, spec.label, spec.mime
        )));
    }

    Ok(None)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn regression_export_to_path_rejects_escape_outside_root() {
        let tmp = tempfile::tempdir().unwrap();
        assert!(write_exported_file(Some(tmp.path()), "/tmp/outside-evil.bin", b"x").await.is_err());
        assert!(write_exported_file(Some(tmp.path()), "../escape.bin", b"x").await.is_err());
        assert!(write_exported_file(None, "inside.bin", b"x").await.is_err());
        let ok = write_exported_file(Some(tmp.path()), "nested/ok.bin", b"hello").await.unwrap();
        assert_eq!(std::fs::read(&ok).unwrap(), b"hello");
    }
}
