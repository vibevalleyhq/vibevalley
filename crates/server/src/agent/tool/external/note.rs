//! `vv_note_*`, `vv_doc_*`, and `vv_base_*` external MCP tool handlers.

use std::path::Path;

use base64::Engine as _;
use serde_json::{Value, json};
use vibevalley_core::collab::CommitMeta;
use vibevalley_core::note::{apply_json_merge_patch, type_spec, validate_deletable_path, validate_note_path, validate_prefix};
use vibevalley_core::{CanonicalLink, SliceMask, reject_hard_blocker_relation_name};
use vibevalley_mcp::{ContentBlock, ToolCallResult};
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    EntityKind, EntityLinkListRequest, EntityRef, LinkOrigin, NoteAssetImportRequest, NoteCard, NoteCoverSetRequest, NoteDocAppendBlockRequest,
    NoteDocViewRequest, NoteFileDeleteRequest, NoteFileEncoding, NoteFileGetRequest, NoteFileListRequest, NoteFileWriteItem, NoteFileWriteRequest,
    NoteGetInput, NoteListRequest, NoteRequest, NoteSuggestionAcceptInput, NoteSuggestionCreateInput, NoteTreeMoveRequest, NoteVersionRequest, RelationKind,
    SuggestionChange, SuggestionStatus,
};

use super::note_defs::{
    EntityLinkCreateArgs, EntityLinkDeleteArgs, NoteCreateArgs, NoteListArgs, NotePatchArgs, NoteReadArgs, NoteSuggestArgs, NoteTreeMoveArgs, NoteWriteArgs,
    SuggestAction,
};
use super::{ReadMode, format_api_error, image_dimensions, is_multimodal_image_mime, issue_ref, non_empty_trimmed, write_exported_file_async};
use crate::agent::tool::ToolRegistry;
use crate::issue::NewIssue;
use crate::note::base::ExecutedAgentCellOutcome;
use crate::note::{Maker, Manager as NoteManager};

const DEFAULT_MCP_ORIGIN: &str = "agent:mcp";

fn encode_patch_value(raw: Value) -> Result<String, ToolCallResult> {
    match raw {
        Value::String(s) => Ok(s),
        other => serde_json::to_string(&other).map_err(|err| ToolCallResult::error(format!("invalid JSON merge patch: {err}"))),
    }
}

fn resolve_origin(raw: Option<String>) -> String {
    non_empty_trimmed(raw).unwrap_or_else(|| DEFAULT_MCP_ORIGIN.to_owned())
}

fn external_maker(origin: &str) -> Maker {
    Maker {
        from: crate::channel::local_user_id(),
        by: origin.to_owned(),
        run: None,
    }
}

fn external_commit_meta(tools: &ToolRegistry, origin: &str, summary: Option<String>) -> CommitMeta {
    CommitMeta {
        author: origin.to_owned(),
        agent: Some("mcp".to_owned()),
        session_id: None,
        turn: None,
        origin: origin.to_owned(),
        summary,
        at: tools.ctx.now(),
    }
}

async fn resolve_entry_path(tools: &ToolRegistry, id: &str) -> Result<(vibevalley_protocol::Note, String), ToolCallResult> {
    match tools.note.get_async(id).await {
        Ok(note) => {
            let entry = type_spec(note.note_type).entry_path.to_owned();
            Ok((note, entry))
        }
        Err(err) => Err(ToolCallResult::error(format_api_error(&err))),
    }
}

fn apply_patch_body(target_path: &str, current_content: &str, patch_str: Option<String>, args: &NotePatchArgs) -> Result<String, ToolCallResult> {
    if let Some(patch_raw) = patch_str {
        return apply_json_merge_patch(Some(current_content), &patch_raw)
            .map_err(|err| ToolCallResult::error(format!("vv_note_patch JSON merge patch failed: {err}")));
    }
    let mut body = current_content.to_owned();
    if let (Some(find), Some(replace)) = (args.find.as_deref(), args.replace.as_deref()) {
        let matches = body.matches(find).count();
        if matches == 0 {
            return Err(ToolCallResult::error(format!("vv_note_patch: 'find' text not found in '{target_path}'")));
        }
        if matches > 1 && !args.replace_all.unwrap_or(false) {
            return Err(ToolCallResult::error(format!(
                "vv_note_patch: 'find' matched {matches} times in '{target_path}'; pass replaceAll=true or a more specific snippet"
            )));
        }
        body = if args.replace_all.unwrap_or(false) {
            body.replace(find, replace)
        } else {
            body.replacen(find, replace, 1)
        };
    }
    if let Some(pre) = args.prepend.as_deref() {
        body = format!("{pre}{body}");
    }
    if let Some(app) = args.append.as_deref() {
        body.push_str(app);
    }
    Ok(body)
}

async fn announce_note_card(
    tools: &ToolRegistry,
    maker: &Maker,
    channel: &str,
    event_key: &str,
    note: &vibevalley_protocol::Note,
    body_note: &str,
    send_key: String,
) -> Option<String> {
    let say = NoteManager::say_for_note_event(event_key, &note.title, body_note);
    let card = NoteCard {
        id: note.id.clone(),
        title: note.title.clone(),
        note_type: note.note_type,
        version: note.version,
        note: body_note.to_owned(),
    };
    let msg = tools
        .chat
        .post_card_async(&maker.from, channel, &say, card, maker.run.clone(), send_key)
        .await
        .ok()?;
    Some(msg.number.to_string())
}

pub(super) async fn tool_note_list(tools: &ToolRegistry, _server_home: Option<&Path>, _tool_name: &'static str, args: NoteListArgs) -> ToolCallResult {
    let channel = match non_empty_trimmed(args.channel) {
        Some(ch) => match tools.chat.place_of_async(&crate::channel::local_user_id(), &ch).await {
            Ok(resolved) => Some(resolved),
            Err(err) => return ToolCallResult::error(format_api_error(&err)),
        },
        None => None,
    };
    let req = NoteListRequest {
        channel,
        issue: non_empty_trimmed(args.issue).map(|i| issue_ref(&i)),
        note_type: args.note_type,
        parent_id: non_empty_trimmed(args.parent_id),
    };
    match tools.note.list_async(&req).await {
        Ok(notes) => ToolCallResult::json(&json!({
            "count": notes.len(),
            "notes": notes,
        })),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_note_get(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NoteGetInput) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let files_in = NoteFileListRequest { id: id.clone(), prefix: None };
    let (note_res, files_res, sug_res) = tokio::join!(
        tools.note.get_async(&id),
        tools.note.list_files_async(&files_in),
        tools.note.suggestions_async(&id),
    );
    let note = match note_res {
        Ok(n) => n,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    let files = match files_res {
        Ok(list) => list.files,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    let suggestions = match sug_res {
        Ok(list) => list,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    let manifest: Option<Value> = if files.iter().any(|f| f.path == "manifest.json") {
        tools
            .note
            .get_file_async(&NoteFileGetRequest {
                id: id.clone(),
                path: "manifest.json".to_owned(),
                version: None,
            })
            .await
            .ok()
            .and_then(|f| serde_json::from_str::<Value>(&f.content).ok())
    } else {
        None
    };
    let open_suggestions: Vec<_> = suggestions.iter().filter(|s| s.status == SuggestionStatus::Open).cloned().collect();
    let mut payload = json!({
        "note": note,
        "skillUri": format!("skill://note/{}", note.note_type.as_str()),
        "files": files,
        "versions": note.versions,
        "openSuggestions": open_suggestions,
        "suggestions": suggestions,
    });
    if let Some(m) = manifest {
        payload["manifest"] = m;
    }
    ToolCallResult::json(&payload)
}

pub(super) async fn tool_note_create(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NoteCreateArgs) -> ToolCallResult {
    let title = args.title.trim().to_string();
    if title.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty title"));
    }
    if let Some(files) = &args.files {
        if files.is_empty() {
            return ToolCallResult::error("vv_note_create: files array must not be empty when provided");
        }
        for item in files {
            if let Err(err) = validate_note_path(item.path.trim()) {
                return ToolCallResult::error(format!("vv_note_create invalid path '{}': {err}", item.path));
            }
        }
    }
    let maker = external_maker(DEFAULT_MCP_ORIGIN);
    let channel = match non_empty_trimmed(args.channel) {
        Some(ch) => match tools.chat.place_of_async(&maker.from, &ch).await {
            Ok(resolved) => Some(resolved),
            Err(err) => return ToolCallResult::error(format_api_error(&err)),
        },
        None => None,
    };
    let issue = match non_empty_trimmed(args.issue) {
        Some(i) => match tools.issue.get_async(&issue_ref(&i)).await {
            Ok(found) => Some(found.id),
            Err(err) => return ToolCallResult::error(format_api_error(&err)),
        },
        None => None,
    };
    let note_text = non_empty_trimmed(args.note);
    let req = NoteRequest {
        markdown: None,
        title,
        note_type: args.note_type,
        parent_id: non_empty_trimmed(args.parent_id),
        sort_order: args.sort_order,
        in_tree: None,
        content: args.content,
        files: args.files,
        announce: args.announce,
        note: note_text.clone(),
        channel,
        issue,
    };
    let created = match tools.note.create_async(&maker, &req).await {
        Ok(n) => n,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    if args.announce != Some(false)
        && let Some(ch) = req.channel.as_deref()
    {
        let _ = announce_note_card(
            tools,
            &maker,
            ch,
            "server.note.created",
            &created,
            note_text.as_deref().unwrap_or(""),
            format!("note:{}:v1", created.id),
        )
        .await;
    }
    ToolCallResult::json(&created)
}

pub(super) async fn tool_note_read(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NoteReadArgs) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let path = non_empty_trimmed(args.path);
    let prefix = non_empty_trimmed(args.prefix);
    if path.is_some() && prefix.is_some() {
        return ToolCallResult::error("vv_note_read: pass either 'path' or 'prefix', not both");
    }
    if let Some(ref p) = path
        && let Err(err) = validate_note_path(p)
    {
        return ToolCallResult::error(format!("vv_note_read invalid path '{p}': {err}"));
    }
    if let Some(ref pfx) = prefix
        && let Err(err) = validate_prefix(pfx)
    {
        return ToolCallResult::error(format!("vv_note_read invalid prefix '{pfx}': {err}"));
    }

    if let Some(pfx) = prefix {
        return match tools.note.list_files_async(&NoteFileListRequest { id, prefix: Some(pfx) }).await {
            Ok(listing) => ToolCallResult::json(&listing),
            Err(err) => ToolCallResult::error(format_api_error(&err)),
        };
    }

    let (target_path, note_meta) = match path {
        Some(p) => (p, None),
        None => match resolve_entry_path(tools, &id).await {
            Ok((note, entry)) => (entry, Some(note)),
            Err(err_res) => return err_res,
        },
    };
    match tools
        .note
        .get_file_async(&NoteFileGetRequest {
            id: id.clone(),
            path: target_path,
            version: args.version,
        })
        .await
    {
        Ok(file) => {
            let is_image = is_multimodal_image_mime(&file.mime) && file.encoding == NoteFileEncoding::Base64;
            let decoded_bytes = if is_image || args.export_to_path.is_some() {
                match file.encoding {
                    NoteFileEncoding::Base64 => match base64::engine::general_purpose::STANDARD.decode(file.content.trim()) {
                        Ok(b) => Some(b),
                        Err(err) => return ToolCallResult::error(format!("vv_note_read failed to decode base64 '{}': {err}", file.path)),
                    },
                    NoteFileEncoding::Utf8 => Some(file.content.as_bytes().to_vec()),
                }
            } else {
                None
            };

            if let Some(export_dest) = non_empty_trimmed(args.export_to_path) {
                let raw_bytes = decoded_bytes.as_deref().unwrap_or_default();
                let written = match write_exported_file_async(&export_dest, raw_bytes).await {
                    Ok(p) => p,
                    Err(err_res) => return err_res,
                };
                let (width, height) = if is_image { image_dimensions(raw_bytes) } else { (None, None) };
                let mut out = json!({
                    "id": file.note_id,
                    "path": file.path,
                    "mime": file.mime,
                    "size": file.size,
                    "hash": file.hash,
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
                let raw_bytes = decoded_bytes.as_deref().unwrap_or_default();
                let (width, height) = image_dimensions(raw_bytes);
                let mut meta = json!({
                    "id": file.note_id,
                    "path": file.path,
                    "mime": file.mime,
                    "size": file.size,
                    "hash": file.hash,
                });
                if let Some(w) = width {
                    meta["width"] = json!(w);
                }
                if let Some(h) = height {
                    meta["height"] = json!(h);
                }
                if let Some(note) = note_meta {
                    meta["noteType"] = json!(note.note_type);
                    meta["seq"] = json!(note.seq);
                    meta["version"] = json!(args.version.unwrap_or(note.version));
                }
                return ToolCallResult {
                    content: vec![
                        ContentBlock::Image {
                            data: file.content,
                            mime_type: file.mime,
                        },
                        ContentBlock::Text { text: meta.to_string() },
                    ],
                    is_error: false,
                };
            }

            if args.mode == Some(ReadMode::Image) {
                return ToolCallResult::error(format!("vv_note_read: '{}' has mime '{}' which is not an image", file.path, file.mime));
            }

            let mut out = serde_json::to_value(&file).unwrap_or_else(|_| json!({}));
            if let Some(note) = note_meta {
                out["noteType"] = json!(note.note_type);
                out["seq"] = json!(note.seq);
                out["version"] = json!(args.version.unwrap_or(note.version));
            }
            if args.include_files == Some(true)
                && let Ok(listing) = tools.note.list_files_async(&NoteFileListRequest { id, prefix: None }).await
            {
                out["files"] = json!(listing.files);
                out["seq"] = json!(listing.seq);
            }
            ToolCallResult::json(&out)
        }
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_note_write(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NoteWriteArgs) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let origin = resolve_origin(args.origin);
    let summary = non_empty_trimmed(args.summary);
    let maker = external_maker(&origin);
    let meta = external_commit_meta(tools, &origin, summary.clone());

    let single_path = non_empty_trimmed(args.path);
    if let Some(delete_path) = non_empty_trimmed(args.delete_path) {
        if args.files.is_some() || args.content.is_some() || single_path.is_some() {
            return ToolCallResult::error("vv_note_write: 'deletePath' cannot be combined with 'files', 'path', or 'content'");
        }
        if let Err(err) = validate_deletable_path(&delete_path) {
            return ToolCallResult::error(format!("vv_note_write invalid deletePath '{delete_path}': {err}"));
        }
        let req = NoteFileDeleteRequest {
            id,
            path: delete_path,
            origin: Some(origin),
            summary,
        };
        return match tools.note.delete_file_with_meta_async(&maker, &req, &meta).await {
            Ok(deleted) => ToolCallResult::json(&deleted),
            Err(err) => ToolCallResult::error(format_api_error(&err)),
        };
    }

    if args.files.is_some() && (args.content.is_some() || single_path.is_some()) {
        return ToolCallResult::error("vv_note_write: pass either 'files' or single-file 'content'/'path', not both");
    }

    let files = if let Some(items) = args.files {
        if items.is_empty() {
            return ToolCallResult::error("vv_note_write requires at least one file in 'files'");
        }
        for item in &items {
            if let Err(err) = validate_note_path(item.path.trim()) {
                return ToolCallResult::error(format!("vv_note_write invalid path '{}': {err}", item.path));
            }
        }
        items
    } else if let Some(content) = args.content {
        let target_path = match single_path {
            Some(p) => {
                if let Err(err) = validate_note_path(&p) {
                    return ToolCallResult::error(format!("vv_note_write invalid path '{p}': {err}"));
                }
                p
            }
            None => match resolve_entry_path(tools, &id).await {
                Ok((_, entry)) => entry,
                Err(err_res) => return err_res,
            },
        };
        vec![NoteFileWriteItem {
            path: target_path,
            content,
            encoding: args.encoding,
            mime: non_empty_trimmed(args.mime),
            expected_hash: args.expected_hash,
        }]
    } else {
        return ToolCallResult::error("vv_note_write requires 'files', 'content', or 'deletePath'");
    };

    let req = NoteFileWriteRequest {
        id: id.clone(),
        files,
        origin: Some(origin.clone()),
        summary: summary.clone(),
        announce: args.announce,
    };
    let written = match tools.note.write_files_with_meta_async(&maker, &req, &meta).await {
        Ok(w) => w,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    if args.announce == Some(true)
        && let Ok(note) = tools.note.get_async(&id).await
        && let Ok(channels) = tools.ctx.service.link.linked_channel_ids_for_note(&note.id).await
        && let Some(ch) = channels.first().map(String::as_str)
    {
        let _ = announce_note_card(
            tools,
            &maker,
            ch,
            "server.note.revised",
            &note,
            summary.as_deref().unwrap_or(""),
            format!("note:{}:seq{}", note.id, written.seq),
        )
        .await;
    }
    if args.create_version == Some(true) {
        let ver_note = non_empty_trimmed(args.version_note).or(summary);
        let ver_req = NoteVersionRequest {
            id,
            content: None,
            note: ver_note.clone(),
        };
        let ver_meta = external_commit_meta(tools, &origin, ver_note.clone());
        match tools.note.version_with_meta_async(&maker, &ver_req, &ver_meta).await {
            Ok(note) => ToolCallResult::json(&json!({
                "write": written,
                "note": note,
            })),
            Err(err) => ToolCallResult::error(format_api_error(&err)),
        }
    } else {
        ToolCallResult::json(&written)
    }
}

pub(super) async fn tool_note_patch(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NotePatchArgs) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let has_patch = args.patch.is_some();
    let has_text_edit = args.find.is_some() || args.append.is_some() || args.prepend.is_some();
    if !has_patch && !has_text_edit {
        return ToolCallResult::error("vv_note_patch requires 'patch' or at least one of 'find'/'replace', 'append', 'prepend'");
    }
    if has_patch && has_text_edit {
        return ToolCallResult::error("vv_note_patch: 'patch' cannot be combined with 'find', 'append', or 'prepend'");
    }
    if let Some(ref find) = args.find {
        if find.is_empty() {
            return ToolCallResult::error("vv_note_patch: 'find' must not be empty");
        }
        if args.replace.is_none() {
            return ToolCallResult::error("vv_note_patch: 'find' requires 'replace'");
        }
    }
    let patch_str = match args.patch.clone() {
        Some(v) => match encode_patch_value(v) {
            Ok(s) => Some(s),
            Err(err_res) => return err_res,
        },
        None => None,
    };
    let explicit_path = non_empty_trimmed(args.path.clone());
    if let Some(ref p) = explicit_path
        && let Err(err) = validate_note_path(p)
    {
        return ToolCallResult::error(format!("vv_note_patch invalid path '{p}': {err}"));
    }

    let target_path = match explicit_path {
        Some(p) => p,
        None => match resolve_entry_path(tools, &id).await {
            Ok((_, entry)) => entry,
            Err(err_res) => return err_res,
        },
    };

    let current = match tools
        .note
        .get_file_async(&NoteFileGetRequest {
            id: id.clone(),
            path: target_path.clone(),
            version: None,
        })
        .await
    {
        Ok(file) => file,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };

    if current.encoding != NoteFileEncoding::Utf8 {
        return ToolCallResult::error(format!("vv_note_patch only supports UTF-8 text files ('{target_path}' is base64)"));
    }
    if let Some(ref expected) = args.expected_hash
        && *expected != current.hash
    {
        return ToolCallResult::error(format!(
            "vv_note_patch: '{target_path}' changed concurrently (expected hash {expected}, current {})",
            current.hash
        ));
    }

    let updated_content = match apply_patch_body(&target_path, &current.content, patch_str, &args) {
        Ok(body) => body,
        Err(err_res) => return err_res,
    };

    let origin = resolve_origin(args.origin);
    let summary = non_empty_trimmed(args.summary);
    let maker = external_maker(&origin);
    let meta = external_commit_meta(tools, &origin, summary.clone());

    let write_req = NoteFileWriteRequest {
        id: id.clone(),
        files: vec![NoteFileWriteItem {
            path: target_path,
            content: updated_content,
            encoding: Some(NoteFileEncoding::Utf8),
            mime: Some(current.mime),
            expected_hash: Some(args.expected_hash.unwrap_or(current.hash)),
        }],
        origin: Some(origin),
        summary: summary.clone(),
        announce: args.announce,
    };
    match tools.note.write_files_with_meta_async(&maker, &write_req, &meta).await {
        Ok(written) => {
            if args.announce == Some(true)
                && let Ok(note) = tools.note.get_async(&id).await
                && let Ok(channels) = tools.ctx.service.link.linked_channel_ids_for_note(&note.id).await
                && let Some(ch) = channels.first().map(String::as_str)
            {
                let _ = announce_note_card(
                    tools,
                    &maker,
                    ch,
                    "server.note.revised",
                    &note,
                    summary.as_deref().unwrap_or(""),
                    format!("note:{}:seq{}", note.id, written.seq),
                )
                .await;
            }
            ToolCallResult::json(&written)
        }
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_note_suggest(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NoteSuggestArgs) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }

    match args.action {
        SuggestAction::List => match tools.note.suggestions_async(&id).await {
            Ok(list) => {
                let open_count = list.iter().filter(|s| s.status == SuggestionStatus::Open).count();
                ToolCallResult::json(&json!({
                    "count": list.len(),
                    "openCount": open_count,
                    "suggestions": list,
                }))
            }
            Err(err) => ToolCallResult::error(format_api_error(&err)),
        },
        SuggestAction::Accept => {
            let Some(suggestion) = non_empty_trimmed(args.suggestion_id) else {
                return ToolCallResult::error("vv_note_suggest accept/reject requires a non-empty suggestionId");
            };
            match tools
                .note
                .accept_suggestion_async(DEFAULT_MCP_ORIGIN, &NoteSuggestionAcceptInput { id, suggestion })
                .await
            {
                Ok(updated) => ToolCallResult::json(&updated),
                Err(err) => ToolCallResult::error(format_api_error(&err)),
            }
        }
        SuggestAction::Reject => {
            let Some(suggestion) = non_empty_trimmed(args.suggestion_id) else {
                return ToolCallResult::error("vv_note_suggest accept/reject requires a non-empty suggestionId");
            };
            match tools.note.reject_suggestion_async(DEFAULT_MCP_ORIGIN, &id, &suggestion).await {
                Ok(updated) => ToolCallResult::json(&updated),
                Err(err) => ToolCallResult::error(format_api_error(&err)),
            }
        }
        SuggestAction::Create => {
            let patch = match args.patch {
                Some(v) => match encode_patch_value(v) {
                    Ok(s) => Some(s),
                    Err(err_res) => return err_res,
                },
                None => None,
            };
            let is_delete = args.delete == Some(true);
            if args.content.is_none() && patch.is_none() && !is_delete {
                return ToolCallResult::error("vv_note_suggest create requires 'content', 'patch', or 'delete: true'");
            }
            let explicit_path = non_empty_trimmed(args.path);
            if let Some(ref p) = explicit_path
                && let Err(err) = validate_note_path(p)
            {
                return ToolCallResult::error(format!("vv_note_suggest invalid path '{p}': {err}"));
            }
            let (target_path, resolved_rev) = match (explicit_path, args.base_rev) {
                (Some(p), Some(rev)) => (p, rev),
                (opt_p, opt_rev) => match resolve_entry_path(tools, &id).await {
                    Ok((note, entry)) => (opt_p.unwrap_or(entry), opt_rev.unwrap_or(note.seq)),
                    Err(err_res) => return err_res,
                },
            };
            let req = NoteSuggestionCreateInput {
                id,
                path: target_path,
                base_rev: resolved_rev,
                base_hash: non_empty_trimmed(args.base_hash),
                change: SuggestionChange {
                    content: args.content,
                    patch,
                    target: non_empty_trimmed(args.target),
                    delete: is_delete.then_some(true),
                    summary: non_empty_trimmed(args.summary),
                },
                cursor_start: non_empty_trimmed(args.cursor_start),
                cursor_end: non_empty_trimmed(args.cursor_end),
                start_offset: args.start_offset,
                end_offset: args.end_offset,
            };
            match tools.note.create_suggestion_async(DEFAULT_MCP_ORIGIN, &req).await {
                Ok(created) => ToolCallResult::json(&created),
                Err(err) => ToolCallResult::error(format_api_error(&err)),
            }
        }
    }
}

pub(super) async fn tool_note_tree_move(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NoteTreeMoveArgs) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let req = NoteTreeMoveRequest {
        id,
        parent_id: non_empty_trimmed(args.parent_id),
        sort_order: args.sort_order.unwrap_or(0),
    };
    match tools.note.move_tree_async(&req).await {
        Ok(moved) => ToolCallResult::json(&moved),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

async fn resolve_external_entity_ref(tools: &ToolRegistry, kind: EntityKind, raw: &str) -> Result<EntityRef, String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Err("entityId must not be empty".to_owned());
    }
    let resolved = if kind == EntityKind::Issue {
        let key = issue_ref(trimmed);
        let issues = tools.ctx.service.issue.all().await.map_err(|e| e.to_string())?;
        let num_key = key.trim_start_matches('#');
        issues
            .into_iter()
            .find(|i| i.id == key || i.number.to_string() == num_key)
            .map(|i| i.id)
            .unwrap_or(key)
    } else {
        trimmed.to_owned()
    };
    Ok(EntityRef::from_parts(kind, resolved))
}

pub(super) async fn tool_entity_link_list(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    _tool_name: &'static str,
    mut req: EntityLinkListRequest,
) -> ToolCallResult {
    let resolved = match resolve_external_entity_ref(tools, req.entity_kind, &req.entity_id).await {
        Ok(r) => r,
        Err(msg) => return ToolCallResult::error(msg),
    };
    req.entity_id = resolved.id().to_owned();
    match tools.ctx.service.link.list_for_entity(&req).await {
        Ok(links) => ToolCallResult::json(&links),
        Err(err) => ToolCallResult::error(err.to_string()),
    }
}

pub(super) async fn tool_entity_link_create(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    _tool_name: &'static str,
    args: EntityLinkCreateArgs,
) -> ToolCallResult {
    let clean_kind = args.kind.trim().to_ascii_lowercase().replace('-', "_");
    if let Err(err) = reject_hard_blocker_relation_name(&clean_kind) {
        return ToolCallResult::error(err.to_string());
    }
    let rel = match serde_json::from_value::<RelationKind>(Value::String(clean_kind)) {
        Ok(k) => k,
        Err(_) => return ToolCallResult::error(format!("unsupported relation kind `{}`", args.kind.trim())),
    };
    let source = match resolve_external_entity_ref(tools, args.source_kind, &args.source_id).await {
        Ok(s) => s,
        Err(msg) => return ToolCallResult::error(msg),
    };
    let target = match resolve_external_entity_ref(tools, args.target_kind, &args.target_id).await {
        Ok(t) => t,
        Err(msg) => return ToolCallResult::error(msg),
    };
    let canon = match CanonicalLink::from_wire(source, rel, target, LinkOrigin::Agent, Some(args.reason), DEFAULT_MCP_ORIGIN, tools.ctx.now()) {
        Ok(c) => c,
        Err(err) => return ToolCallResult::error(err.to_string()),
    };
    match tools.ctx.service.link.upsert(&canon).await {
        Ok(link) => {
            tools.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB);
            ToolCallResult::json(&link)
        }
        Err(err) => ToolCallResult::error(err.to_string()),
    }
}

pub(super) async fn tool_entity_link_delete(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    _tool_name: &'static str,
    args: EntityLinkDeleteArgs,
) -> ToolCallResult {
    let source = match resolve_external_entity_ref(tools, args.source_kind, &args.source_id).await {
        Ok(s) => s,
        Err(msg) => return ToolCallResult::error(msg),
    };
    let target = match resolve_external_entity_ref(tools, args.target_kind, &args.target_id).await {
        Ok(t) => t,
        Err(msg) => return ToolCallResult::error(msg),
    };
    match tools.ctx.service.link.delete(&source, args.kind, &target).await {
        Ok(()) => {
            tools.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB);
            ToolCallResult::json(&serde_json::json!({ "ok": true }))
        }
        Err(err) => ToolCallResult::error(err.to_string()),
    }
}

pub(super) async fn tool_doc_view(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, args: NoteDocViewRequest) -> ToolCallResult {
    let id = args.id.trim().to_string();
    if id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    match tools.note.doc_view_async(&id).await {
        Ok(view) => ToolCallResult::json(&view),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_doc_append_block(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: NoteDocAppendBlockRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let origin = resolve_origin(req.origin.take());
    let maker = external_maker(&origin);
    req.after_block_id = non_empty_trimmed(req.after_block_id);
    req.origin = Some(origin);
    match tools.note.doc_append_block_async(&maker, &req).await {
        Ok(view) => ToolCallResult::json(&view),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_base_create(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, mut req: BaseCreateRequest) -> ToolCallResult {
    req.title = req.title.trim().to_string();
    if req.title.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty title"));
    }
    let maker = external_maker(DEFAULT_MCP_ORIGIN);
    req.channel = match non_empty_trimmed(req.channel.take()) {
        Some(ch) => match tools.chat.place_of_async(&maker.from, &ch).await {
            Ok(resolved) => Some(resolved),
            Err(err) => return ToolCallResult::error(format_api_error(&err)),
        },
        None => None,
    };
    req.issue = match non_empty_trimmed(req.issue.take()) {
        Some(i) => match tools.issue.get_async(&issue_ref(&i)).await {
            Ok(found) => Some(found.id),
            Err(err) => return ToolCallResult::error(format_api_error(&err)),
        },
        None => None,
    };
    req.parent_id = non_empty_trimmed(req.parent_id);
    match tools.note.base_create_async(&maker, &req).await {
        Ok(res) => ToolCallResult::json(&res),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_base_schema_mutate(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: BaseColumnMutateRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let origin = resolve_origin(req.origin.take());
    let maker = external_maker(&origin);
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.column_id = non_empty_trimmed(req.column_id);
    req.origin = Some(origin);
    match tools.note.base_column_mutate_async(&maker, &req).await {
        Ok(snap) => ToolCallResult::json(&snap),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_base_view_mutate(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: BaseViewMutateRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let origin = resolve_origin(req.origin.take());
    let maker = external_maker(&origin);
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.view_id = non_empty_trimmed(req.view_id);
    req.origin = Some(origin);
    match tools.note.base_view_mutate_async(&maker, &req).await {
        Ok(snap) => ToolCallResult::json(&snap),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_base_row_mutate(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: BaseRowMutateRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let origin = resolve_origin(req.origin.take());
    let maker = external_maker(&origin);
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.origin = Some(origin);
    match tools.note.base_row_mutate_async(&maker, &req).await {
        Ok(snap) => ToolCallResult::json(&snap),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_base_view(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, mut req: BaseViewRequest) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.view_id = non_empty_trimmed(req.view_id);
    match tools.note.base_view_async(&req).await {
        Ok(snap) => ToolCallResult::json(&snap),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_base_upsert_row(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: BaseUpsertRowRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    let origin = resolve_origin(req.origin.take());
    let maker = external_maker(&origin);
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.row_id = non_empty_trimmed(req.row_id);
    req.origin = Some(origin);
    match tools.note.base_upsert_row_async(&maker, &req).await {
        Ok(snap) => ToolCallResult::json(&snap),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_base_run_agent_column(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: BaseRunAgentColumnRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    req.column_id = req.column_id.trim().to_string();
    if req.column_id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty columnId"));
    }
    let origin = resolve_origin(req.origin.take());
    let maker = external_maker(&origin);
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.origin = Some(origin);
    let plan = match tools.note.prepare_base_agent_column_async(&req).await {
        Ok(p) => p,
        Err(err) => return ToolCallResult::error(format_api_error(&err)),
    };
    let mut outcomes = Vec::with_capacity(plan.tasks.len());
    for task in &plan.tasks {
        let mut outcome = ExecutedAgentCellOutcome {
            row_id: task.row_id.clone(),
            column_id: plan.column_id.clone(),
            target_column_id: task.target_column_id.clone(),
            status: "done".to_owned(),
            summary: format!("Prepared task: {}", task.row_title),
            session_id: None,
            spawned_issue_id: None,
        };
        if let Some(repo) = &task.spawn_issue_repo {
            match tools
                .issue
                .create_async(NewIssue {
                    title: task.row_title.clone(),
                    description: task.rendered_prompt.clone(),
                    repo: Some(std::path::PathBuf::from(repo)),
                    agent: task.agent_id.clone().unwrap_or_default(),
                    ..Default::default()
                })
                .await
            {
                Ok(issue) => {
                    outcome.status = "spawned".to_owned();
                    outcome.summary = format!("Spawned issue #{}", issue.number);
                    outcome.spawned_issue_id = Some(issue.id);
                }
                Err(err) => {
                    outcome.status = "error".to_owned();
                    outcome.summary = err.to_string();
                }
            }
        }
        outcomes.push(outcome);
    }
    match tools.note.apply_base_agent_column_outcomes_async(&maker, &plan, &outcomes).await {
        Ok(res) => ToolCallResult::json(&res),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_note_asset_import(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: NoteAssetImportRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    req.origin = Some(resolve_origin(req.origin.take()));
    match tools.note.import_asset_async(&req).await {
        Ok(res) => ToolCallResult::json(&res),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}

pub(super) async fn tool_note_cover_set(
    tools: &ToolRegistry,
    _server_home: Option<&Path>,
    tool_name: &'static str,
    mut req: NoteCoverSetRequest,
) -> ToolCallResult {
    req.id = req.id.trim().to_string();
    if req.id.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty id"));
    }
    match tools.note.set_cover_async(&req).await {
        Ok(Some(cover)) => ToolCallResult::json(&cover),
        Ok(None) => ToolCallResult::json(&json!({ "cleared": true, "cover": null })),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}
