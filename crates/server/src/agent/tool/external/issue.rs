//! `vv_issue_*` and `vv_attachment_*` external MCP tools.

use std::path::{Path, PathBuf};

use base64::Engine;
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::json;
use vibevalley_note::is_text_mime;
use vibevalley_protocol::{
    AcceptancePreset, AppliedIssue, AttachmentUpload, EvidenceSide, Issue, IssueEvidenceInput, IssueFilter, IssueStatus, IssueStatusUpdateInput, IssueUpdate,
    IssueUpdateInput, NoteUpdateRequest, Priority,
};

use super::util::{
    BinaryReadMeta, BinaryReadSpec, ExternalTool, ReadMode, ToolResult, api_err, api_json, export_or_image_result, is_multimodal_image_mime, ok_json,
};
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{
    IssueFields, PageArgs, RequiredIdArgs, ToolApiExt, ToolDisplayExt, divert_issue_body_suggestion, issue_ref, issue_update_input, lenient_id,
    non_empty_trimmed, paginate_vec, require_non_empty,
};
use crate::channel::Saying;

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct IssueListArgs {
    #[serde(default)]
    status: Option<IssueStatus>,
    #[serde(default)]
    repo: Option<String>,
    #[serde(default)]
    agent: Option<String>,
    #[serde(default)]
    text: Option<String>,
    #[serde(default)]
    closed: Option<bool>,
    #[serde(flatten)]
    page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct IssueCreateArgs {
    title: String,
    #[serde(default)]
    body_note_id: Option<String>,
    #[serde(default)]
    priority: Option<Priority>,
    #[serde(default)]
    status: Option<IssueStatus>,
    #[serde(default)]
    acceptance_preset: Option<AcceptancePreset>,
    #[serde(flatten)]
    fields: IssueFields,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct IssueUpdateArgs {
    #[serde(deserialize_with = "lenient_id")]
    id: String,
    #[serde(default)]
    title: Option<String>,
    #[serde(default)]
    status: Option<IssueStatus>,
    #[serde(default)]
    priority: Option<Priority>,
    #[serde(default)]
    comment: Option<String>,
    #[serde(flatten)]
    fields: IssueFields,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct IssueCommentArgs {
    #[serde(alias = "id", deserialize_with = "lenient_id")]
    issue_id: String,
    text: String,
    #[serde(default)]
    attachments: Vec<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct AttachmentUploadArgs {
    path: String,
    #[serde(default)]
    name: Option<String>,
    #[serde(default)]
    mime: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct AttachmentReadArgs {
    id: String,
    #[serde(default)]
    export_to_path: Option<String>,
    #[serde(default)]
    mode: Option<ReadMode>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct IssueEvidenceArgs {
    #[serde(deserialize_with = "lenient_id")]
    id: String,
    row: String,
    side: EvidenceSide,
    #[serde(default)]
    label: Option<String>,
    #[serde(default)]
    source_path: Option<String>,
    #[serde(default)]
    attachment_id: Option<String>,
}

pub(super) fn tool_definitions() -> Vec<ExternalTool> {
    external_tools! {
        "vv_issue_list", "issue.list", IssueListArgs => tool_issue_list: "List issues on the VibeValley board with status, repo, or agent filters.";
        "vv_issue_get", "issue.get", RequiredIdArgs => tool_issue_get: "Read full details of a VibeValley issue (bodyNoteId, acceptanceNoteId, stage, findings).";
        "vv_issue_create", "issue.create", IssueCreateArgs => tool_issue_create: "Create a new issue on the VibeValley board with a collaborative Doc body note.";
        "vv_issue_update", "issue.update", IssueUpdateArgs => tool_issue_update: "Update issue metadata, divert description edits to a suggestion, or move status.";
        "vv_issue_evidence", "issue.evidence.attach", IssueEvidenceArgs => tool_issue_evidence: "Attach a `before` or `after` screenshot to an acceptance table row.";
        "vv_issue_comment", "channel.message.send", IssueCommentArgs => tool_issue_comment: "Post a Markdown comment (and optional attachment ids) to an issue thread.";
        "vv_attachment_upload", "attachment.create", AttachmentUploadArgs => tool_attachment_upload: "Upload a local file via attachment.create, returning { id, name, type, size }.";
        "vv_attachment_read", "attachment.read", AttachmentReadArgs => tool_attachment_read: "Read a stored attachment by id (multimodal image, UTF-8 text, base64, or export).";
    }
}

fn matches_agent(issue: &Issue, agent_filter: &str) -> bool {
    issue
        .assignments
        .iter()
        .rev()
        .find(|a| a.ended_at.is_none())
        .or_else(|| issue.assignments.last())
        .is_some_and(|a| a.agent.eq_ignore_ascii_case(agent_filter))
}

fn guess_mime(path: &Path) -> &'static str {
    match path.extension().and_then(|e| e.to_str()).unwrap_or("").to_ascii_lowercase().as_str() {
        "png" => "image/png",
        "jpg" | "jpeg" => "image/jpeg",
        "webp" => "image/webp",
        "gif" => "image/gif",
        "svg" => "image/svg+xml",
        "json" => "application/json",
        "md" => "text/markdown",
        "txt" | "log" => "text/plain",
        "pdf" => "application/pdf",
        _ => "application/octet-stream",
    }
}

async fn tool_issue_evidence(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: IssueEvidenceArgs) -> ToolResult {
    let id = issue_ref(&args.id);
    if id.is_empty() || args.row.trim().is_empty() {
        return Err(format!("{tool_name} requires an issue id and a row id"));
    }
    let maker = crate::note::Maker {
        from: tool_name.to_owned(),
        by: "agent:mcp".to_owned(),
        run: None,
    };
    let input = IssueEvidenceInput {
        id,
        row: args.row.trim().to_owned(),
        side: args.side,
        label: non_empty_trimmed(args.label),
        source_path: non_empty_trimmed(args.source_path),
        attachment_id: non_empty_trimmed(args.attachment_id),
    };
    api_json(tools.note.issue_evidence_attach(&maker, &input).await)
}

async fn tool_issue_list(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: IssueListArgs) -> ToolResult {
    let agent_filter = non_empty_trimmed(args.agent);
    let filter = IssueFilter {
        tag: None,
        status: args.status,
        repo: non_empty_trimmed(args.repo),
        text: non_empty_trimmed(args.text),
        closed: args.closed,
        limit: Some(500),
        wants_user: None,
    };
    let mut issues = tools.issue.list(&filter).await.tool_api()?;
    if let Some(agent) = agent_filter.as_deref() {
        issues.retain(|issue| matches_agent(issue, agent));
    }
    let (page_items, meta) = paginate_vec(issues, args.page, 50, 200);
    ok_json(&json!({
        "total": meta.total,
        "count": meta.count,
        "offset": meta.offset,
        "limit": meta.limit,
        "hasMore": meta.has_more,
        "nextOffset": meta.next_offset,
        "issues": page_items,
    }))
}

async fn tool_issue_get(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: RequiredIdArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &issue_ref(&args.id))?;
    api_json(tools.issue.get(&id).await)
}

async fn tool_issue_create(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: IssueCreateArgs) -> ToolResult {
    let title = require_non_empty(tool_name, "title", &args.title)?;
    let request = args.fields.into_create_request(title, args.body_note_id, args.priority, args.acceptance_preset);
    let created: AppliedIssue = tools.issue.issue_create_endpoint(&request).await.tool_api()?;
    if let Some(target_status) = args.status
        && target_status != created.status
    {
        let status_req = IssueStatusUpdateInput {
            revision: None,
            id: created.id.clone(),
            status: target_status,
            text: None,
            agent: None,
            edit: None,
            delivery_receipt: None,
            request_key: None,
        };
        let updated = tools.issue.issue_status_update_endpoint(&status_req).await.map_err(|err| {
            format!(
                "created issue #{} ({}), but failed to set status to {}: {}",
                created.number,
                created.id,
                target_status.as_str(),
                api_err(err)
            )
        })?;
        ok_json(&updated)
    } else {
        ok_json(&created)
    }
}

async fn tool_issue_update(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: IssueUpdateArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &issue_ref(&args.id))?;
    let comment = non_empty_trimmed(args.comment);
    let mut edit = args.fields.into_update(args.title, args.priority, true);
    if args.status.is_none() && edit == IssueUpdate::default() {
        return Err(
            "vv_issue_update requires at least one field to update (title, description, status, priority, repo, agent, owner, parent, blockedBy, tags, startAt, dueAt, acceptance, or attachments)"
                .into(),
        );
    }
    if let Some(ref desc) = edit.description
        && divert_issue_body_suggestion(tools, &id, "agent:mcp", desc).await?
    {
        edit.description = None;
    }
    let next_title = edit.title.clone();
    let applied = if let Some(target_status) = args.status {
        let req = IssueStatusUpdateInput {
            revision: None,
            id,
            status: target_status,
            text: comment,
            agent: None,
            edit: (edit != IssueUpdate::default()).then_some(edit),
            delivery_receipt: None,
            request_key: None,
        };
        tools.issue.issue_status_update_endpoint(&req).await.tool_api()?
    } else {
        tools.issue.issue_update_endpoint(issue_update_input(id, edit)).await.tool_api()?
    };
    if let Some(new_title) = next_title
        && !new_title.trim().is_empty()
    {
        let _ = tools
            .note
            .update(&NoteUpdateRequest {
                id: applied.body_note_id.clone(),
                title: Some(new_title),
                parent_id: None,
                sort_order: None,
                in_tree: None,
                issue: None,
            })
            .await;
    }
    ok_json(&applied)
}

async fn tool_issue_comment(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: IssueCommentArgs) -> ToolResult {
    let id = issue_ref(&args.issue_id);
    let text = args.text.trim().to_string();
    if id.is_empty() || text.is_empty() {
        return Err(format!("{tool_name} requires non-empty issueId and text"));
    }
    let attachments: Vec<String> = args.attachments.into_iter().map(|a| a.trim().to_string()).filter(|a| !a.is_empty()).collect();
    let item = tools.issue.get(&id).await.tool_api()?;
    if item.status.is_closed() {
        return Err("issue is closed; reopen before commenting".into());
    }
    let existing_channel = tools.chat.issue_thread_id(&item.id);
    let session_channel = match item.latest_session_id() {
        Some(sid) => tools.issue.session(sid).await.and_then(|s| s.channel_id().map(str::to_string)),
        None => None,
    };
    let thread = tools.chat.issue_thread(&item.id, &item.title, session_channel.as_deref()).await.tool_api()?;
    let caller = tools.profile.resolve_external_caller(super::util::current_caller_hint().as_deref());
    let (from, from_name) = match caller {
        Some(agent) => (Some(vibevalley_protocol::ParticipantId::agent(&agent.id)), Some(agent.name)),
        None => (None, None),
    };
    tools
        .chat
        .say(Saying {
            text,
            from,
            from_name,
            channel: Some(thread.clone()),
            attachments: attachments.clone(),
            ..Saying::default()
        })
        .await
        .tool_api()?;

    if !attachments.is_empty() {
        if existing_channel.is_none() {
            let mut merged: Vec<String> = item.attachments.into_iter().map(|a| a.id).collect();
            for att_id in &attachments {
                if !merged.contains(att_id) {
                    merged.push(att_id.clone());
                }
            }
            let _ = tools
                .issue
                .issue_update_endpoint(IssueUpdateInput {
                    id: item.id,
                    attachments: Some(merged),
                    ..Default::default()
                })
                .await;
        }
        ok_json(&json!({ "ok": true, "issueId": id, "channelId": thread, "attachments": attachments }))
    } else {
        ok_json(&json!({ "ok": true, "issueId": id, "seq": tools.issue.seq() }))
    }
}

async fn tool_attachment_upload(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: AttachmentUploadArgs) -> ToolResult {
    let file = PathBuf::from(require_non_empty(tool_name, "path", &args.path)?);
    let bytes = tokio::fs::read(&file).await.tool_ctx(format_args!("File: failed to read {}", file.display()))?;
    let name = non_empty_trimmed(args.name)
        .or_else(|| file.file_name().and_then(|n| n.to_str()).map(ToString::to_string))
        .unwrap_or_else(|| "attachment".into());
    let mime = non_empty_trimmed(args.mime).unwrap_or_else(|| guess_mime(&file).to_string());
    api_json(
        tools
            .storage
            .attach(AttachmentUpload {
                name,
                r#type: mime,
                data: base64::engine::general_purpose::STANDARD.encode(&bytes),
            })
            .await,
    )
}

async fn tool_attachment_read(tools: &ToolRegistry, home: Option<&Path>, tool_name: &'static str, args: AttachmentReadArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let att = tools
        .storage
        .by_id(&id)
        .await
        .tool_api()?
        .ok_or_else(|| format!("attachment not found: {id}"))?;
    let (mime, bytes) = tools.storage.read_attachment_bytes(&id).await.tool_api()?;
    let is_image = is_multimodal_image_mime(&mime);
    let b64 =
        (is_image && args.mode != Some(ReadMode::Text) && args.export_to_path.is_none()).then(|| base64::engine::general_purpose::STANDARD.encode(&bytes));
    if let Some(res) = export_or_image_result(BinaryReadSpec {
        tool_name,
        label: &att.id,
        mime: &mime,
        is_image,
        raw_bytes: Some(&bytes),
        image_b64: b64,
        mode: args.mode,
        export_root: home,
        export_to_path: args.export_to_path,
        base_meta: BinaryReadMeta {
            id: att.id.clone(),
            mime: mime.clone(),
            size: bytes.len() as u64,
            name: Some(att.name.clone()),
            path: None,
            hash: None,
            exported_path: None,
            width: None,
            height: None,
            note_type: None,
            seq: None,
            version: None,
        },
        image_extra_meta: None,
    })
    .await?
    {
        return Ok(res);
    }

    if is_text_mime(&mime)
        && let Ok(text) = String::from_utf8(bytes.clone())
    {
        return ok_json(&json!({
            "id": att.id,
            "name": att.name,
            "mime": mime,
            "size": att.size,
            "encoding": "utf8",
            "content": text,
        }));
    }

    ok_json(&json!({
        "id": att.id,
        "name": att.name,
        "mime": mime,
        "size": att.size,
        "encoding": "base64",
        "content": base64::engine::general_purpose::STANDARD.encode(&bytes),
    }))
}
