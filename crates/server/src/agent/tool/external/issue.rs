//! `vv_issue_*` and `vv_attachment_upload` external MCP tools.

use std::path::{Path, PathBuf};

use base64::Engine;
use serde::{Deserialize, Deserializer};
use serde_json::{Value, json};
use vibevalley_core::note::doc::{DocDocument, markdown_to_blocks, serialize_doc_document};
use vibevalley_core::note::is_text_mime;
use vibevalley_mcp::{ContentBlock, ToolCallResult, ToolDef};
use vibevalley_protocol::{
    ActorRef, AppliedIssue, AttachmentUpload, Issue, IssueFilter, IssueRequest, IssueStatus, IssueStatusUpdateInput, IssueUpdate, IssueUpdateInput, JsNumber,
    NoteSuggestionCreateInput, NoteUpdateRequest, Priority, SuggestionChange,
};

use super::{
    ReadMode, decode_args, format_api_error, image_dimensions, is_multimodal_image_mime, issue_ref, non_empty_trimmed, tool_def, write_exported_file_async,
};
use crate::agent::tool::ToolRegistry;
use crate::channel::Saying;

/// Accepts an issue reference as either a JSON string (`"12"`, `"#12"`, `"iss_..."`) or integer (`12`).
fn deserialize_issue_id<'de, D>(deserializer: D) -> Result<String, D::Error>
where
    D: Deserializer<'de>,
{
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum StringOrInt {
        Str(String),
        Int(i64),
        Uint(u64),
    }

    match StringOrInt::deserialize(deserializer)? {
        StringOrInt::Str(s) => Ok(s),
        StringOrInt::Int(n) => Ok(n.to_string()),
        StringOrInt::Uint(n) => Ok(n.to_string()),
    }
}

/// Accepts an optional issue reference as a JSON string (`"12"`, `"#12"`, `"iss_..."`, `""`), integer (`12`), or null.
fn deserialize_optional_issue_id<'de, D>(deserializer: D) -> Result<Option<String>, D::Error>
where
    D: Deserializer<'de>,
{
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum OptStringOrInt {
        Str(String),
        Int(i64),
        Uint(u64),
    }

    match Option::<OptStringOrInt>::deserialize(deserializer)? {
        None => Ok(None),
        Some(OptStringOrInt::Str(s)) => Ok(Some(s)),
        Some(OptStringOrInt::Int(n)) => Ok(Some(n.to_string())),
        Some(OptStringOrInt::Uint(n)) => Ok(Some(n.to_string())),
    }
}

fn deserialize_optional_issue_id_list<'de, D>(deserializer: D) -> Result<Option<Vec<String>>, D::Error>
where
    D: Deserializer<'de>,
{
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum StringOrInt {
        Str(String),
        Int(i64),
        Uint(u64),
    }

    match Option::<Vec<StringOrInt>>::deserialize(deserializer)? {
        None => Ok(None),
        Some(items) => Ok(Some(
            items
                .into_iter()
                .map(|item| match item {
                    StringOrInt::Str(s) => s,
                    StringOrInt::Int(n) => n.to_string(),
                    StringOrInt::Uint(n) => n.to_string(),
                })
                .collect(),
        )),
    }
}

#[derive(Debug, Default, Deserialize)]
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
    #[serde(default)]
    limit: Option<i64>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct IssueGetArgs {
    #[serde(deserialize_with = "deserialize_issue_id")]
    id: String,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct IssueCreateArgs {
    title: String,
    #[serde(default)]
    description: Option<String>,
    #[serde(default)]
    body_note_id: Option<String>,
    #[serde(default)]
    priority: Option<Priority>,
    #[serde(default)]
    status: Option<IssueStatus>,
    #[serde(default)]
    repo: Option<String>,
    #[serde(default)]
    agent: Option<String>,
    #[serde(default, deserialize_with = "deserialize_optional_issue_id")]
    parent: Option<String>,
    #[serde(default, deserialize_with = "deserialize_optional_issue_id_list")]
    blocked_by: Option<Vec<String>>,
    #[serde(default)]
    tags: Option<Vec<String>>,
    #[serde(default)]
    start_at: Option<JsNumber>,
    #[serde(default)]
    due_at: Option<JsNumber>,
    #[serde(default)]
    criteria: Option<Vec<String>>,
    #[serde(default)]
    attachments: Option<Vec<String>>,
    #[serde(default)]
    owner: Option<ActorRef>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct IssueUpdateArgs {
    #[serde(deserialize_with = "deserialize_issue_id")]
    id: String,
    #[serde(default)]
    title: Option<String>,
    #[serde(default)]
    description: Option<String>,
    #[serde(default)]
    status: Option<IssueStatus>,
    #[serde(default)]
    priority: Option<Priority>,
    #[serde(default)]
    repo: Option<String>,
    #[serde(default)]
    agent: Option<String>,
    #[serde(default, deserialize_with = "deserialize_optional_issue_id")]
    parent: Option<String>,
    #[serde(default, deserialize_with = "deserialize_optional_issue_id_list")]
    blocked_by: Option<Vec<String>>,
    #[serde(default)]
    tags: Option<Vec<String>>,
    #[serde(default)]
    start_at: Option<JsNumber>,
    #[serde(default)]
    due_at: Option<JsNumber>,
    #[serde(default)]
    criteria: Option<Vec<String>>,
    #[serde(default)]
    attachments: Option<Vec<String>>,
    #[serde(default)]
    owner: Option<ActorRef>,
    #[serde(default)]
    comment: Option<String>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct IssueCommentArgs {
    #[serde(alias = "id", deserialize_with = "deserialize_issue_id")]
    issue_id: String,
    text: String,
    #[serde(default)]
    attachments: Vec<String>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct AttachmentUploadArgs {
    path: String,
    #[serde(default)]
    name: Option<String>,
    #[serde(default)]
    mime: Option<String>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct AttachmentReadArgs {
    id: String,
    #[serde(default)]
    export_to_path: Option<String>,
    #[serde(default)]
    mode: Option<ReadMode>,
}

pub(super) fn tool_definitions() -> Vec<ToolDef> {
    vec![
        tool_def(
            "vv_issue_list",
            "List issues on the target VibeValley board with optional status, repo, or assigned agent filters.",
            json!({
                "type": "object",
                "properties": {
                    "status": { "type": "string", "enum": ["backlog", "todo", "in_progress", "in_review", "done", "canceled"], "description": "Filter by issue status." },
                    "repo": { "type": "string", "description": "Filter by repository name." },
                    "agent": { "type": "string", "description": "Filter by assigned agent profile id or name." },
                    "text": { "type": "string", "description": "Optional title/description substring filter." },
                    "closed": { "type": "boolean", "description": "Include closed (done/canceled) issues." },
                    "limit": { "type": "integer", "minimum": 1, "maximum": 200, "description": "Maximum number of issues to return (default 50)." }
                }
            }),
        ),
        tool_def(
            "vv_issue_get",
            "Read full details of a VibeValley issue, including description summary, required bodyNoteId (collaborative Doc note), acceptance criteria, questions, findings, and stage. Use vv_doc_view / vv_note_read / vv_note_suggest against bodyNoteId for rich block-level reading and reviewable edits.",
            json!({
                "type": "object",
                "properties": {
                    "id": { "type": "string", "description": "Issue number (e.g. '12' or '#12') or issue id." }
                },
                "required": ["id"]
            }),
        ),
        tool_def(
            "vv_issue_create",
            "Create a new issue directly on the VibeValley board. Every issue owns a collaborative 24-block Doc body note (`bodyNoteId`); pass an existing Doc NoteId via `bodyNoteId` to promote a spec note zero-copy, or omit it to create an embedded Doc seeded from `description` Markdown.",
            json!({
                "type": "object",
                "properties": {
                    "title": { "type": "string", "description": "Concise issue title." },
                    "description": { "type": "string", "description": "Detailed Markdown description (supports [[note:...]] wikilinks, lists, code, tables), repro steps, or visual findings." },
                    "bodyNoteId": { "type": "string", "description": "Optional existing NoteId to bind zero-copy as this issue's collaborative body note." },
                    "priority": { "type": "string", "enum": ["urgent", "high", "medium", "low"], "description": "Issue priority level." },
                    "status": { "type": "string", "enum": ["backlog", "todo", "in_progress", "in_review", "done", "canceled"], "description": "Optional target status after creation (server defaults to backlog)." },
                    "repo": { "type": "string", "description": "Optional repository name." },
                    "agent": { "type": "string", "description": "Optional assigned agent profile id." },
                    "parent": { "type": "string", "description": "Optional parent issue number (e.g. '10' or '#10') or issue id." },
                    "blockedBy": { "type": "array", "items": { "type": "string" }, "description": "Optional blocker issue numbers or ids." },
                    "tags": { "type": "array", "items": { "type": "string" }, "description": "Optional issue tags (e.g. ['UX', 'MCP'])." },
                    "startAt": { "type": "number", "description": "Optional planned start timestamp in Unix milliseconds." },
                    "dueAt": { "type": "number", "description": "Optional target due timestamp in Unix milliseconds." },
                    "criteria": { "type": "array", "items": { "type": "string" }, "description": "Optional acceptance criteria list." },
                    "attachments": { "type": "array", "items": { "type": "string" }, "description": "Optional uploaded attachment ids." },
                    "owner": {
                        "type": "object",
                        "properties": {
                            "kind": { "type": "string", "enum": ["user", "agent"] },
                            "id": { "type": "string" }
                        },
                        "required": ["kind", "id"],
                        "additionalProperties": false,
                        "description": "Optional final owner reference ({ kind: 'user' | 'agent', id }); use `vv_agent_list` or `vv_agent_register` for teammate ids. Defaults to local user 'self'."
                    }
                },
                "required": ["title"]
            }),
        ),
        tool_def(
            "vv_issue_update",
            "Update an existing VibeValley issue's title, description, priority, repo, agent, owner, parent, tags, startAt, dueAt, criteria, attachments, or transition its status. Agent description updates are diverted into a reviewable note_suggestion on its bodyNoteId Doc instead of overwriting user blocks; for structured block edits, prefer vv_doc_append_block / vv_note_suggest on bodyNoteId.",
            json!({
                "type": "object",
                "properties": {
                    "id": { "type": "string", "description": "Issue number (e.g. '12' or '#12') or issue id." },
                    "title": { "type": "string", "description": "Updated title." },
                    "description": { "type": "string", "description": "Updated Markdown description (supports [[note:...]] wikilinks). For existing collaborative body docs, agent updates create a reviewable note_suggestion." },
                    "status": { "type": "string", "enum": ["backlog", "todo", "in_progress", "in_review", "done", "canceled"], "description": "Optional target status transition." },
                    "priority": { "type": "string", "enum": ["urgent", "high", "medium", "low"], "description": "Updated priority." },
                    "repo": { "type": "string", "description": "Updated repository name." },
                    "agent": { "type": "string", "description": "Updated assigned agent profile id." },
                    "owner": {
                        "type": "object",
                        "properties": {
                            "kind": { "type": "string", "enum": ["user", "agent"] },
                            "id": { "type": "string" }
                        },
                        "required": ["kind", "id"],
                        "additionalProperties": false,
                        "description": "Updated final owner reference ({ kind: 'user' | 'agent', id }) (see `vv_agent_list`/`vv_agent_register`), or empty id '' to clear owner."
                    },
                    "parent": { "type": "string", "description": "Updated parent issue number/id, or empty string '' to clear parent." },
                    "blockedBy": { "type": "array", "items": { "type": "string" }, "description": "Replacement blocker issue numbers or ids, or empty array [] to clear blockers." },
                    "tags": { "type": "array", "items": { "type": "string" }, "description": "Replacement issue tags list." },
                    "startAt": { "type": "number", "description": "Updated planned start timestamp in Unix milliseconds (0 clears it)." },
                    "dueAt": { "type": "number", "description": "Updated target due timestamp in Unix milliseconds (0 clears it)." },
                    "criteria": { "type": "array", "items": { "type": "string" }, "description": "Replacement acceptance criteria list." },
                    "attachments": { "type": "array", "items": { "type": "string" }, "description": "Replacement uploaded attachment ids." },
                    "comment": { "type": "string", "description": "Optional comment attached to a status transition." }
                },
                "required": ["id"]
            }),
        ),
        tool_def(
            "vv_issue_comment",
            "Post a comment (supports rich Markdown, [[note:...]] note wikilinks, ```compare blocks, and uploaded attachment ids) to a VibeValley issue thread.",
            json!({
                "type": "object",
                "properties": {
                    "issueId": { "type": "string", "description": "Issue number (e.g. '12' or '#12') or issue id (alias: 'id')." },
                    "text": { "type": "string", "description": "Comment body text (Markdown, including [[note:...]] wikilinks and ```compare blocks)." },
                    "attachments": { "type": "array", "items": { "type": "string" }, "description": "Optional uploaded attachment ids to attach to the comment." }
                },
                "required": ["issueId", "text"]
            }),
        ),
        tool_def(
            "vv_attachment_upload",
            "Read a local file (e.g. before/after PNG screenshot) from disk and upload it via attachment.create, returning { id, name, type, size }.",
            json!({
                "type": "object",
                "properties": {
                    "path": { "type": "string", "description": "Local file path to read and upload." },
                    "name": { "type": "string", "description": "Optional display filename override." },
                    "mime": { "type": "string", "description": "Optional MIME type override (inferred from extension when omitted)." }
                },
                "required": ["path"]
            }),
        ),
        tool_def(
            "vv_attachment_read",
            "Read a stored attachment by id. Image attachments return multimodal `ContentBlock::Image` + metadata unless `mode='text'` or `exportToPath` is set.",
            json!({
                "type": "object",
                "properties": {
                    "id": { "type": "string", "description": "Attachment id (SHA-256 hex)." },
                    "exportToPath": { "type": "string", "description": "Optional local path to atomically write raw attachment bytes without returning inline base64." },
                    "mode": { "type": "string", "enum": ["auto", "text", "image"], "description": "Read mode (`auto`, `text`, or `image`)." }
                },
                "required": ["id"]
            }),
        ),
    ]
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

fn serialize_markdown_doc(markdown: &str) -> Result<String, ToolCallResult> {
    let doc = DocDocument {
        version: 1,
        blocks: markdown_to_blocks(markdown),
    };
    serialize_doc_document(&doc).map_err(ToolCallResult::error)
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

pub(super) async fn tool_issue_list(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: IssueListArgs = match decode_args("vv_issue_list", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let limit = args.limit.unwrap_or(50).clamp(1, 200);
    let agent_filter = non_empty_trimmed(args.agent);
    let filter = IssueFilter {
        tag: None,
        status: args.status,
        repo: non_empty_trimmed(args.repo),
        text: non_empty_trimmed(args.text),
        closed: args.closed,
        limit: Some(if agent_filter.is_some() { 200 } else { limit }),
        wants_user: None,
    };
    match tools.issue.issue_list_endpoint_async(&filter, &*tools.ctx.clock).await {
        Ok(mut issues) => {
            if let Some(agent) = agent_filter.as_deref() {
                issues.retain(|issue| matches_agent(issue, agent));
            }
            issues.truncate(limit as usize);
            ToolCallResult::json(&json!({
                "count": issues.len(),
                "issues": issues,
            }))
        }
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_issue_get(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: IssueGetArgs = match decode_args("vv_issue_get", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let id = issue_ref(&args.id);
    if id.is_empty() {
        return ToolCallResult::error("vv_issue_get requires a non-empty id");
    }
    match tools.issue.get_async(&id).await {
        Ok(issue) => ToolCallResult::json(&issue),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_issue_create(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: IssueCreateArgs = match decode_args("vv_issue_create", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let title = args.title.trim().to_string();
    if title.is_empty() {
        return ToolCallResult::error("vv_issue_create requires a non-empty title");
    }
    let request = IssueRequest {
        title,
        description: non_empty_trimmed(args.description),
        body_note_id: non_empty_trimmed(args.body_note_id),
        repo: non_empty_trimmed(args.repo),
        agent: non_empty_trimmed(args.agent),
        parent: non_empty_trimmed(args.parent).map(|p| issue_ref(&p)),
        blocked_by: args
            .blocked_by
            .map(|items| items.into_iter().map(|item| issue_ref(&item)).filter(|item| !item.is_empty()).collect()),
        tags: args.tags.filter(|t| !t.is_empty()),
        start_at: args.start_at,
        due_at: args.due_at,
        priority: args.priority,
        criteria: args.criteria.filter(|c| !c.is_empty()),
        attachments: args.attachments.filter(|a| !a.is_empty()),
        owner: args.owner,
        ..Default::default()
    };

    let created: AppliedIssue = match tools.issue.issue_create_endpoint_async(&request).await {
        Ok(issue) => issue,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };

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
        match tools.issue.issue_status_update_endpoint_async(&status_req).await {
            Ok(updated) => ToolCallResult::json(&updated),
            Err(err) => ToolCallResult::error(format!(
                "created issue #{} ({}), but failed to set status to {}: {}",
                created.number,
                created.id,
                target_status.as_str(),
                format_api_error(&err)
            )),
        }
    } else {
        ToolCallResult::json(&created)
    }
}

pub(super) async fn tool_issue_update(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: IssueUpdateArgs = match decode_args("vv_issue_update", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let id = issue_ref(&args.id);
    if id.is_empty() {
        return ToolCallResult::error("vv_issue_update requires a non-empty id");
    }
    let title = non_empty_trimmed(args.title);
    let mut description = args.description;
    let repo = non_empty_trimmed(args.repo);
    let agent = non_empty_trimmed(args.agent);
    let parent = args.parent.map(|p| {
        let trimmed = p.trim();
        if trimmed.is_empty() { String::new() } else { issue_ref(trimmed) }
    });
    let blocked_by = args.blocked_by.map(|items| {
        items
            .into_iter()
            .map(|item| issue_ref(&item))
            .filter(|item| !item.is_empty())
            .collect::<Vec<_>>()
    });
    let tags = args.tags;
    let start_at = args.start_at;
    let due_at = args.due_at;
    let priority = args.priority;
    let criteria = args.criteria;
    let attachments = args.attachments;
    let owner = args.owner;
    let comment = non_empty_trimmed(args.comment);

    let has_field_edits = title.is_some()
        || description.is_some()
        || repo.is_some()
        || agent.is_some()
        || owner.is_some()
        || parent.is_some()
        || blocked_by.is_some()
        || tags.is_some()
        || start_at.is_some()
        || due_at.is_some()
        || priority.is_some()
        || criteria.is_some()
        || attachments.is_some();

    if args.status.is_none() && !has_field_edits {
        return ToolCallResult::error(
            "vv_issue_update requires at least one field to update (title, description, status, priority, repo, agent, owner, parent, blockedBy, tags, startAt, dueAt, criteria, or attachments)",
        );
    }

    // Divert collaborative body updates into a reviewable suggestion so agent edits never overwrite human blocks.
    if let Some(ref desc) = description
        && let Ok(current) = tools.issue.get_async(&id).await
    {
        let existing_note = match tools.note.get_async(&current.body_note_id).await {
            Ok(n) => n,
            Err(err) => return ToolCallResult::error(format_api_error(&err)),
        };
        let proposed_json = match serialize_markdown_doc(desc) {
            Ok(j) => j,
            Err(res) => return res,
        };
        if let Err(err) = tools
            .note
            .create_suggestion_async(
                "agent:mcp",
                &NoteSuggestionCreateInput {
                    id: current.body_note_id.clone(),
                    path: "structure/doc.json".to_owned(),
                    base_rev: existing_note.seq,
                    base_hash: None,
                    change: SuggestionChange {
                        content: Some(proposed_json),
                        patch: None,
                        target: None,
                        delete: None,
                        summary: Some("Proposed update to issue body".to_owned()),
                    },
                    cursor_start: None,
                    cursor_end: None,
                    start_offset: None,
                    end_offset: None,
                },
            )
            .await
        {
            return ToolCallResult::error(format_api_error(&err));
        }
        description = None;
    }

    let next_title = title.clone();
    let updated = if let Some(target_status) = args.status {
        let edit_needed = title.is_some()
            || description.is_some()
            || repo.is_some()
            || agent.is_some()
            || owner.is_some()
            || parent.is_some()
            || blocked_by.is_some()
            || tags.is_some()
            || start_at.is_some()
            || due_at.is_some()
            || priority.is_some()
            || criteria.is_some()
            || attachments.is_some();
        let edit = edit_needed.then(|| IssueUpdate {
            title,
            description,
            repo,
            agent,
            owner,
            parent,
            blocked_by,
            tags,
            start_at,
            due_at,
            priority,
            criteria,
            attachments,
            ..Default::default()
        });
        let req = IssueStatusUpdateInput {
            revision: None,
            id,
            status: target_status,
            text: comment,
            agent: None,
            edit,
            delivery_receipt: None,
            request_key: None,
        };
        tools.issue.issue_status_update_endpoint_async(&req).await
    } else {
        let req = IssueUpdateInput {
            id,
            title,
            description,
            repo,
            agent,
            owner,
            parent,
            blocked_by,
            tags,
            start_at,
            due_at,
            priority,
            criteria,
            attachments,
            ..Default::default()
        };
        tools.issue.issue_update_endpoint_async(req).await
    };

    match updated {
        Ok(applied) => {
            if let Some(new_title) = next_title
                && !new_title.trim().is_empty()
            {
                let _ = tools
                    .note
                    .update_async(&NoteUpdateRequest {
                        id: applied.body_note_id.clone(),
                        title: Some(new_title),
                        parent_id: None,
                        sort_order: None,
                        in_tree: None,
                        issue: None,
                    })
                    .await;
            }
            ToolCallResult::json(&applied)
        }
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_issue_comment(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: IssueCommentArgs = match decode_args("vv_issue_comment", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let id = issue_ref(&args.issue_id);
    let text = args.text.trim().to_string();
    if id.is_empty() || text.is_empty() {
        return ToolCallResult::error("vv_issue_comment requires non-empty issueId and text");
    }
    let attachments: Vec<String> = args.attachments.into_iter().map(|a| a.trim().to_string()).filter(|a| !a.is_empty()).collect();

    let item = match tools.issue.get_async(&id).await {
        Ok(i) => i,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    if item.status.is_closed() {
        return ToolCallResult::error("issue is closed; reopen before commenting");
    }
    let existing_channel = tools.chat.issue_thread_id(&item.id);
    let session_channel = match item.latest_session_id() {
        Some(sid) => tools.issue.session_async(sid).await.and_then(|s| s.channel_id().map(str::to_string)),
        None => None,
    };
    let thread = match tools.chat.issue_thread_async(&item.id, &item.title, session_channel.as_deref()).await {
        Ok(ch) => ch,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    if let Err(err) = tools
        .chat
        .say_async(Saying {
            text,
            channel: Some(thread.clone()),
            attachments: attachments.clone(),
            ..Saying::default()
        })
        .await
    {
        return ToolCallResult::error(format_api_error(&err));
    }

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
                .issue_update_endpoint_async(IssueUpdateInput {
                    id: item.id,
                    attachments: Some(merged),
                    ..Default::default()
                })
                .await;
        }
        ToolCallResult::json(&json!({
            "ok": true,
            "issueId": id,
            "channelId": thread,
            "attachments": attachments,
        }))
    } else {
        ToolCallResult::json(&json!({
            "ok": true,
            "issueId": id,
            "seq": tools.issue.seq(),
        }))
    }
}

pub(super) async fn tool_attachment_upload(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: AttachmentUploadArgs = match decode_args("vv_attachment_upload", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let path_str = args.path.trim();
    if path_str.is_empty() {
        return ToolCallResult::error("vv_attachment_upload requires a non-empty path");
    }
    let file = PathBuf::from(path_str);
    let bytes = match tokio::fs::read(&file).await {
        Ok(b) => b,
        Err(err) => return ToolCallResult::error(format!("File: failed to read {}: {err}", file.display())),
    };
    let name = non_empty_trimmed(args.name)
        .or_else(|| file.file_name().and_then(|n| n.to_str()).map(ToString::to_string))
        .unwrap_or_else(|| "attachment".into());
    let mime = non_empty_trimmed(args.mime).unwrap_or_else(|| guess_mime(&file).to_string());
    let request = AttachmentUpload {
        name,
        r#type: mime,
        data: base64::engine::general_purpose::STANDARD.encode(&bytes),
    };
    match tools.storage.attach_async(request).await {
        Ok(att) => ToolCallResult::json(&att),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_attachment_read(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: AttachmentReadArgs = match decode_args("vv_attachment_read", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error("vv_attachment_read requires a non-empty id");
    }
    let att = match tools.storage.by_id_async(&id).await {
        Ok(Some(found)) => found,
        Ok(None) => return ToolCallResult::error(format!("attachment not found: {id}")),
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    let (mime, bytes) = match tools.storage.read_attachment_bytes(&id).await {
        Ok(res) => res,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    let is_image = is_multimodal_image_mime(&mime);

    if let Some(export_dest) = non_empty_trimmed(args.export_to_path) {
        let written = match write_exported_file_async(&export_dest, &bytes).await {
            Ok(p) => p,
            Err(err_res) => return err_res,
        };
        let (width, height) = if is_image { image_dimensions(&bytes) } else { (None, None) };
        let mut out = json!({
            "id": att.id,
            "name": att.name,
            "mime": mime,
            "size": bytes.len(),
            "exportedPath": written.to_string_lossy(),
        });
        if let Some(w) = width {
            out["width"] = json!(w);
        }
        if let Some(h) = height {
            out["height"] = json!(h);
        }
        return ToolCallResult::json(&out);
    }

    if is_image && args.mode != Some(ReadMode::Text) {
        let (width, height) = image_dimensions(&bytes);
        let mut meta = json!({
            "id": att.id,
            "name": att.name,
            "mime": mime,
            "size": bytes.len(),
        });
        if let Some(w) = width {
            meta["width"] = json!(w);
        }
        if let Some(h) = height {
            meta["height"] = json!(h);
        }
        return ToolCallResult {
            content: vec![
                ContentBlock::Image {
                    data: base64::engine::general_purpose::STANDARD.encode(&bytes),
                    mime_type: mime,
                },
                ContentBlock::Text { text: meta.to_string() },
            ],
            is_error: false,
        };
    }

    if args.mode == Some(ReadMode::Image) {
        return ToolCallResult::error(format!("vv_attachment_read: '{}' has mime '{}' which is not an image", att.id, mime));
    }

    if is_text_mime(&mime)
        && let Ok(text) = String::from_utf8(bytes.clone())
    {
        return ToolCallResult::json(&json!({
            "id": att.id,
            "name": att.name,
            "mime": mime,
            "size": att.size,
            "encoding": "utf8",
            "content": text,
        }));
    }

    ToolCallResult::json(&json!({
        "id": att.id,
        "name": att.name,
        "mime": mime,
        "size": att.size,
        "encoding": "base64",
        "content": base64::engine::general_purpose::STANDARD.encode(&bytes),
    }))
}
