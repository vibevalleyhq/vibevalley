//! `vv_note_*`, `vv_doc_*`, and `vv_base_*` external MCP tool handlers.

use std::path::Path;

use base64::Engine as _;
use serde_json::{Value, json};
use vibevalley_note::collab::CommitMeta;
use vibevalley_note::{apply_json_merge_patch, type_spec, validate_deletable_path, validate_note_path, validate_prefix};
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    EntityLinkListRequest, NoteAssetImportRequest, NoteCoverSetRequest, NoteDocAppendBlockRequest, NoteDocViewRequest, NoteFileDeleteRequest, NoteFileEncoding,
    NoteFileGetRequest, NoteFileListRequest, NoteFileWriteItem, NoteFileWriteRequest, NoteGetInput, NoteRequest, NoteSuggestionAcceptInput,
    NoteSuggestionCreateInput, NoteTreeMoveRequest, NoteVersionRequest, SuggestionChange, SuggestionStatus,
};

use super::note_defs::{EntityLinkDeleteArgs, NoteCreateArgs, NotePatchArgs, NoteReadArgs, NoteSuggestArgs, NoteTreeMoveArgs, NoteWriteArgs, SuggestAction};
use super::util::{BinaryReadSpec, ReadMode, ToolResult, api_err, api_json, export_or_image_result, is_multimodal_image_mime, ok_json};
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{
    EntityLinkCreateArgs, NoteListArgs, create_base_with_links, create_note_with_card, delete_entity_link, import_note_asset, issue_ref, list_entity_links,
    list_notes, non_empty_trimmed, require_non_empty, run_base_agent_column, set_note_cover, upsert_entity_link, write_note_files,
};
use crate::note::Maker;

const DEFAULT_MCP_ORIGIN: &str = "agent:mcp";

fn encode_patch_value(raw: Value) -> Result<String, String> {
    match raw {
        Value::String(s) => Ok(s),
        other => serde_json::to_string(&other).map_err(|err| format!("invalid JSON merge patch: {err}")),
    }
}

fn external_maker(origin: &str) -> Maker {
    Maker {
        from: crate::channel::local_user_id(),
        by: origin.to_owned(),
        run: None,
    }
}

fn external_actor(raw_origin: Option<String>) -> (String, Maker) {
    let origin = non_empty_trimmed(raw_origin).unwrap_or_else(|| DEFAULT_MCP_ORIGIN.to_owned());
    let maker = external_maker(&origin);
    (origin, maker)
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

async fn resolve_entry_path(tools: &ToolRegistry, id: &str) -> Result<(vibevalley_protocol::Note, String), String> {
    let note = tools.note.get_async(id).await.map_err(api_err)?;
    let entry = type_spec(note.note_type).entry_path.to_owned();
    Ok((note, entry))
}

fn apply_patch_body(target_path: &str, current_content: &str, patch_str: Option<String>, args: &NotePatchArgs) -> Result<String, String> {
    if let Some(patch_raw) = patch_str {
        return apply_json_merge_patch(Some(current_content), &patch_raw).map_err(|err| format!("vv_note_patch JSON merge patch failed: {err}"));
    }
    let mut body = current_content.to_owned();
    if let (Some(find), Some(replace)) = (args.find.as_deref(), args.replace.as_deref()) {
        let matches = body.matches(find).count();
        if matches == 0 {
            return Err(format!("vv_note_patch: 'find' text not found in '{target_path}'"));
        }
        if matches > 1 && !args.replace_all.unwrap_or(false) {
            return Err(format!(
                "vv_note_patch: 'find' matched {matches} times in '{target_path}'; pass replaceAll=true or a more specific snippet"
            ));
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

pub(super) async fn tool_note_list(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: NoteListArgs) -> ToolResult {
    let issue = non_empty_trimmed(args.issue).map(|i| issue_ref(&i));
    let notes = list_notes(tools, args.channel, issue, args.note_type, args.parent_id).await.map_err(api_err)?;
    ok_json(&json!({ "count": notes.len(), "notes": notes }))
}

pub(super) async fn tool_note_get(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteGetInput) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let files_in = NoteFileListRequest { id: id.clone(), prefix: None };
    let (note_res, files_res, sug_res) = tokio::join!(
        tools.note.get_async(&id),
        tools.note.list_files_async(&files_in),
        tools.note.suggestions_async(&id),
    );
    let note = note_res.map_err(api_err)?;
    let files = files_res.map_err(api_err)?.files;
    let suggestions = sug_res.map_err(api_err)?;
    let manifest: Option<Value> = if files.iter().any(|f| f.path == "manifest.json") {
        tools
            .note
            .get_file_async(&NoteFileGetRequest {
                id,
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
    ok_json(&payload)
}

pub(super) async fn tool_note_create(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteCreateArgs) -> ToolResult {
    let title = require_non_empty(tool_name, "title", &args.title)?;
    if let Some(files) = &args.files {
        if files.is_empty() {
            return Err("vv_note_create: files array must not be empty when provided".into());
        }
        for item in files {
            validate_note_path(item.path.trim()).map_err(|e| format!("vv_note_create invalid path '{}': {e}", item.path))?;
        }
    }
    let maker = external_maker(DEFAULT_MCP_ORIGIN);
    let channel = match non_empty_trimmed(args.channel) {
        Some(ch) => Some(tools.chat.place_of_async(&maker.from, &ch).await.map_err(api_err)?),
        None => None,
    };
    let issue = match non_empty_trimmed(args.issue) {
        Some(i) => Some(tools.issue.get_async(&issue_ref(&i)).await.map_err(api_err)?.id),
        None => None,
    };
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
        note: non_empty_trimmed(args.note),
        channel,
        issue,
    };
    api_json(create_note_with_card(tools, &maker, &req).await)
}

pub(super) async fn tool_note_read(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteReadArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let path = non_empty_trimmed(args.path);
    let prefix = non_empty_trimmed(args.prefix);
    if path.is_some() && prefix.is_some() {
        return Err("vv_note_read: pass either 'path' or 'prefix', not both".into());
    }
    if let Some(ref p) = path {
        validate_note_path(p).map_err(|e| format!("vv_note_read invalid path '{p}': {e}"))?;
    }
    if let Some(ref pfx) = prefix {
        validate_prefix(pfx).map_err(|e| format!("vv_note_read invalid prefix '{pfx}': {e}"))?;
    }
    if let Some(pfx) = prefix {
        return api_json(tools.note.list_files_async(&NoteFileListRequest { id, prefix: Some(pfx) }).await);
    }

    let (target_path, note_meta) = match path {
        Some(p) => (p, None),
        None => {
            let (note, entry) = resolve_entry_path(tools, &id).await?;
            (entry, Some(note))
        }
    };
    let file = tools
        .note
        .get_file_async(&NoteFileGetRequest {
            id: id.clone(),
            path: target_path,
            version: args.version,
        })
        .await
        .map_err(api_err)?;

    let is_image = is_multimodal_image_mime(&file.mime) && file.encoding == NoteFileEncoding::Base64;
    let decoded_bytes = if is_image || args.export_to_path.is_some() {
        Some(match file.encoding {
            NoteFileEncoding::Base64 => base64::engine::general_purpose::STANDARD
                .decode(file.content.trim())
                .map_err(|e| format!("vv_note_read failed to decode base64 '{}': {e}", file.path))?,
            NoteFileEncoding::Utf8 => file.content.as_bytes().to_vec(),
        })
    } else {
        None
    };

    let extra_meta = note_meta.as_ref().map(|note| {
        json!({
            "noteType": note.note_type,
            "seq": note.seq,
            "version": args.version.unwrap_or(note.version),
        })
    });
    let image_b64 = (is_image && args.mode != Some(ReadMode::Text) && args.export_to_path.is_none()).then(|| file.content.clone());
    if let Some(res) = export_or_image_result(BinaryReadSpec {
        tool_name,
        label: &file.path,
        mime: &file.mime,
        is_image,
        raw_bytes: decoded_bytes.as_deref(),
        image_b64,
        mode: args.mode,
        export_to_path: args.export_to_path,
        base_meta: json!({
            "id": file.note_id,
            "path": file.path,
            "mime": file.mime,
            "size": file.size,
            "hash": file.hash,
        }),
        image_extra_meta: extra_meta,
    })
    .await?
    {
        return Ok(res);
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
    ok_json(&out)
}

pub(super) async fn tool_note_write(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteWriteArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let (origin, maker) = external_actor(args.meta.origin);
    let summary = non_empty_trimmed(args.meta.summary);
    let meta = external_commit_meta(tools, &origin, summary.clone());

    let single_path = non_empty_trimmed(args.path);
    if let Some(delete_path) = non_empty_trimmed(args.delete_path) {
        if args.files.is_some() || args.content.is_some() || single_path.is_some() {
            return Err("vv_note_write: 'deletePath' cannot be combined with 'files', 'path', or 'content'".into());
        }
        validate_deletable_path(&delete_path).map_err(|e| format!("vv_note_write invalid deletePath '{delete_path}': {e}"))?;
        let req = NoteFileDeleteRequest {
            id,
            path: delete_path,
            origin: Some(origin),
            summary,
        };
        return api_json(tools.note.delete_file_with_meta_async(&maker, &req, &meta).await);
    }

    if args.files.is_some() && (args.content.is_some() || single_path.is_some()) {
        return Err("vv_note_write: pass either 'files' or single-file 'content'/'path', not both".into());
    }

    let files = if let Some(items) = args.files {
        if items.is_empty() {
            return Err("vv_note_write requires at least one file in 'files'".into());
        }
        for item in &items {
            validate_note_path(item.path.trim()).map_err(|e| format!("vv_note_write invalid path '{}': {e}", item.path))?;
        }
        items
    } else if let Some(content) = args.content {
        let target_path = match single_path {
            Some(p) => {
                validate_note_path(&p).map_err(|e| format!("vv_note_write invalid path '{p}': {e}"))?;
                p
            }
            None => resolve_entry_path(tools, &id).await?.1,
        };
        vec![NoteFileWriteItem {
            path: target_path,
            content,
            encoding: args.encoding,
            mime: non_empty_trimmed(args.mime),
            expected_hash: args.meta.expected_hash,
        }]
    } else {
        return Err("vv_note_write requires 'files', 'content', or 'deletePath'".into());
    };

    let req = NoteFileWriteRequest {
        id: id.clone(),
        files,
        origin: Some(origin.clone()),
        summary: summary.clone(),
        announce: args.meta.announce,
    };
    let written = write_note_files(tools, &maker, &meta, &req).await.map_err(api_err)?;
    if args.create_version == Some(true) {
        let ver_note = non_empty_trimmed(args.version_note).or(summary);
        let ver_req = NoteVersionRequest {
            id,
            content: None,
            note: ver_note.clone(),
        };
        let ver_meta = external_commit_meta(tools, &origin, ver_note);
        let note = tools.note.version_with_meta_async(&maker, &ver_req, &ver_meta).await.map_err(api_err)?;
        ok_json(&json!({ "write": written, "note": note }))
    } else {
        ok_json(&written)
    }
}

pub(super) async fn tool_note_patch(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NotePatchArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let has_patch = args.patch.is_some();
    let has_text_edit = args.find.is_some() || args.append.is_some() || args.prepend.is_some();
    if !has_patch && !has_text_edit {
        return Err("vv_note_patch requires 'patch' or at least one of 'find'/'replace', 'append', 'prepend'".into());
    }
    if has_patch && has_text_edit {
        return Err("vv_note_patch: 'patch' cannot be combined with 'find', 'append', or 'prepend'".into());
    }
    if let Some(ref find) = args.find {
        if find.is_empty() {
            return Err("vv_note_patch: 'find' must not be empty".into());
        }
        if args.replace.is_none() {
            return Err("vv_note_patch: 'find' requires 'replace'".into());
        }
    }
    let patch_str = args.patch.clone().map(encode_patch_value).transpose()?;
    let explicit_path = non_empty_trimmed(args.path.clone());
    if let Some(ref p) = explicit_path {
        validate_note_path(p).map_err(|e| format!("vv_note_patch invalid path '{p}': {e}"))?;
    }
    let target_path = match explicit_path {
        Some(p) => p,
        None => resolve_entry_path(tools, &id).await?.1,
    };
    let current = tools
        .note
        .get_file_async(&NoteFileGetRequest {
            id: id.clone(),
            path: target_path.clone(),
            version: None,
        })
        .await
        .map_err(api_err)?;
    if current.encoding != NoteFileEncoding::Utf8 {
        return Err(format!("vv_note_patch only supports UTF-8 text files ('{target_path}' is base64)"));
    }
    if let Some(ref expected) = args.meta.expected_hash
        && *expected != current.hash
    {
        return Err(format!(
            "vv_note_patch: '{target_path}' changed concurrently (expected hash {expected}, current {})",
            current.hash
        ));
    }
    let updated_content = apply_patch_body(&target_path, &current.content, patch_str, &args)?;
    let (origin, maker) = external_actor(args.meta.origin);
    let summary = non_empty_trimmed(args.meta.summary);
    let meta = external_commit_meta(tools, &origin, summary.clone());
    let write_req = NoteFileWriteRequest {
        id,
        files: vec![NoteFileWriteItem {
            path: target_path,
            content: updated_content,
            encoding: Some(NoteFileEncoding::Utf8),
            mime: Some(current.mime),
            expected_hash: Some(args.meta.expected_hash.unwrap_or(current.hash)),
        }],
        origin: Some(origin),
        summary,
        announce: args.meta.announce,
    };
    api_json(write_note_files(tools, &maker, &meta, &write_req).await)
}

pub(super) async fn tool_note_suggest(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteSuggestArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    match args.action {
        SuggestAction::List => {
            let list = tools.note.suggestions_async(&id).await.map_err(api_err)?;
            let open_count = list.iter().filter(|s| s.status == SuggestionStatus::Open).count();
            ok_json(&json!({ "count": list.len(), "openCount": open_count, "suggestions": list }))
        }
        SuggestAction::Accept | SuggestAction::Reject => {
            let suggestion = non_empty_trimmed(args.suggestion_id).ok_or("vv_note_suggest accept/reject requires a non-empty suggestionId")?;
            let res = if args.action == SuggestAction::Accept {
                tools
                    .note
                    .accept_suggestion_async(DEFAULT_MCP_ORIGIN, &NoteSuggestionAcceptInput { id, suggestion })
                    .await
            } else {
                tools.note.reject_suggestion_async(DEFAULT_MCP_ORIGIN, &id, &suggestion).await
            };
            api_json(res)
        }
        SuggestAction::Create => {
            let patch = args.patch.map(encode_patch_value).transpose()?;
            let is_delete = args.delete == Some(true);
            if args.content.is_none() && patch.is_none() && !is_delete {
                return Err("vv_note_suggest create requires 'content', 'patch', or 'delete: true'".into());
            }
            let explicit_path = non_empty_trimmed(args.path);
            if let Some(ref p) = explicit_path {
                validate_note_path(p).map_err(|e| format!("vv_note_suggest invalid path '{p}': {e}"))?;
            }
            let (target_path, resolved_rev) = match (explicit_path, args.base_rev) {
                (Some(p), Some(rev)) => (p, rev),
                (opt_p, opt_rev) => {
                    let (note, entry) = resolve_entry_path(tools, &id).await?;
                    (opt_p.unwrap_or(entry), opt_rev.unwrap_or(note.seq))
                }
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
            api_json(tools.note.create_suggestion_async(DEFAULT_MCP_ORIGIN, &req).await)
        }
    }
}

pub(super) async fn tool_note_tree_move(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteTreeMoveArgs) -> ToolResult {
    let req = NoteTreeMoveRequest {
        id: require_non_empty(tool_name, "id", &args.id)?,
        parent_id: non_empty_trimmed(args.parent_id),
        sort_order: args.sort_order.unwrap_or(0),
    };
    api_json(tools.note.move_tree_async(&req).await)
}

pub(super) async fn tool_entity_link_list(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, req: EntityLinkListRequest) -> ToolResult {
    ok_json(&list_entity_links(tools, req).await?)
}

pub(super) async fn tool_entity_link_create(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: EntityLinkCreateArgs) -> ToolResult {
    ok_json(&upsert_entity_link(tools, args, DEFAULT_MCP_ORIGIN).await?)
}

pub(super) async fn tool_entity_link_delete(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: EntityLinkDeleteArgs) -> ToolResult {
    delete_entity_link(tools, args.source_kind, &args.source_id, args.kind, args.target_kind, &args.target_id).await?;
    ok_json(&json!({ "ok": true }))
}

fn prepare_note_actor(tool_name: &str, id: &mut String, origin: &mut Option<String>) -> Result<Maker, String> {
    *id = require_non_empty(tool_name, "id", id)?;
    let (resolved, maker) = external_actor(origin.take());
    *origin = Some(resolved);
    Ok(maker)
}

pub(super) async fn tool_doc_view(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteDocViewRequest) -> ToolResult {
    api_json(tools.note.doc_view_async(&require_non_empty(tool_name, "id", &args.id)?).await)
}

pub(super) async fn tool_doc_append_block(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    mut req: NoteDocAppendBlockRequest,
) -> ToolResult {
    let maker = prepare_note_actor(tool_name, &mut req.id, &mut req.origin)?;
    req.after_block_id = non_empty_trimmed(req.after_block_id);
    api_json(tools.note.doc_append_block_async(&maker, &req).await)
}

pub(super) async fn tool_base_create(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: BaseCreateRequest) -> ToolResult {
    req.title = require_non_empty(tool_name, "title", &req.title)?;
    let issue = match non_empty_trimmed(req.issue.take()) {
        Some(i) => Some(tools.issue.get_async(&issue_ref(&i)).await.map_err(api_err)?.id),
        None => None,
    };
    api_json(create_base_with_links(tools, &external_maker(DEFAULT_MCP_ORIGIN), req, issue).await)
}

pub(super) async fn tool_base_schema_mutate(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    mut req: BaseColumnMutateRequest,
) -> ToolResult {
    let maker = prepare_note_actor(tool_name, &mut req.id, &mut req.origin)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.column_id = non_empty_trimmed(req.column_id);
    api_json(tools.note.base_column_mutate_async(&maker, &req).await)
}

pub(super) async fn tool_base_view_mutate(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: BaseViewMutateRequest) -> ToolResult {
    let maker = prepare_note_actor(tool_name, &mut req.id, &mut req.origin)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.view_id = non_empty_trimmed(req.view_id);
    api_json(tools.note.base_view_mutate_async(&maker, &req).await)
}

pub(super) async fn tool_base_row_mutate(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: BaseRowMutateRequest) -> ToolResult {
    let maker = prepare_note_actor(tool_name, &mut req.id, &mut req.origin)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    api_json(tools.note.base_row_mutate_async(&maker, &req).await)
}

pub(super) async fn tool_base_view(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: BaseViewRequest) -> ToolResult {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.view_id = non_empty_trimmed(req.view_id);
    api_json(tools.note.base_view_async(&req).await)
}

pub(super) async fn tool_base_upsert_row(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: BaseUpsertRowRequest) -> ToolResult {
    let maker = prepare_note_actor(tool_name, &mut req.id, &mut req.origin)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.row_id = non_empty_trimmed(req.row_id);
    api_json(tools.note.base_upsert_row_async(&maker, &req).await)
}

pub(super) async fn tool_base_run_agent_column(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    mut req: BaseRunAgentColumnRequest,
) -> ToolResult {
    let maker = prepare_note_actor(tool_name, &mut req.id, &mut req.origin)?;
    req.column_id = require_non_empty(tool_name, "columnId", &req.column_id)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    api_json(run_base_agent_column(tools, &maker, &req).await)
}

pub(super) async fn tool_note_asset_import(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: NoteAssetImportRequest) -> ToolResult {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    api_json(import_note_asset(tools, req, || DEFAULT_MCP_ORIGIN.to_owned()).await)
}

pub(super) async fn tool_note_cover_set(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: NoteCoverSetRequest) -> ToolResult {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    match set_note_cover(tools, &req).await.map_err(api_err)? {
        Some(cover) => ok_json(&cover),
        None => ok_json(&json!({ "cleared": true, "cover": null })),
    }
}
