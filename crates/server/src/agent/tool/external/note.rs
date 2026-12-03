//! `vv_note_*`, `vv_doc_*`, and `vv_base_*` external MCP tool handlers.

use std::path::Path;

use base64::Engine as _;
use serde_json::{Value, json};
use vibevalley_note::{apply_json_merge_patch, type_spec, validate_deletable_path, validate_note_path, validate_prefix};
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    NoteAssetImportRequest, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest, NoteCanvasDrawFlowchartRequest,
    NoteCanvasPinImageRequest, NoteCoverSetRequest, NoteDocAppendBlockRequest, NoteDocViewRequest, NoteFileDeleteRequest, NoteFileEncoding, NoteFileGetRequest,
    NoteFileListRequest, NoteFileWriteItem, NoteFileWriteRequest, NoteGetInput, NotePresenceUpdateRequest, NoteRequest, NoteSuggestionAcceptInput,
    NoteSuggestionCreateInput, NoteTreeMoveRequest, NoteVersionRequest, SuggestionChange, SuggestionStatus,
};

use super::note_defs::{
    EntityLinkDeleteArgs, EntityLinkListArgs, NoteCreateArgs, NotePatchArgs, NoteReadArgs, NoteSuggestArgs, NoteTreeMoveArgs, NoteWriteArgs, SuggestAction,
};
use super::util::{
    BinaryReadMeta, BinaryReadSpec, NoteImageExtraMeta, ReadMode, ToolResult, api_json, export_or_image_result, is_multimodal_image_mime, ok_json,
};
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{
    DEFAULT_MCP_ORIGIN, EntityLinkCreateArgs, NoteListArgs, ToolApiExt, ToolCaller, ToolDisplayExt, base_column_mutate, base_row_mutate, base_run_agent_column,
    base_upsert_row, base_view, base_view_mutate, canvas_add_sticky, canvas_allocate_frame, canvas_apply_template, canvas_draw_flowchart, canvas_pin_image,
    create_base_with_links, create_note_with_card, delete_entity_link, doc_append_block, doc_view, import_note_asset, issue_ref, list_entity_links, list_notes,
    non_empty_trimmed, paginate_vec, require_non_empty, set_note_cover, upsert_entity_link, write_note_files,
};

async fn resolve_entry_path(tools: &ToolRegistry, id: &str) -> Result<(vibevalley_protocol::Note, String), String> {
    let note = tools.note.get(id).await.tool_api()?;
    let entry = type_spec(note.note_type).entry_path.to_owned();
    Ok((note, entry))
}

fn apply_patch_body(target_path: &str, current_content: &str, patch_str: Option<String>, args: &NotePatchArgs) -> Result<String, String> {
    if let Some(patch_raw) = patch_str {
        return apply_json_merge_patch(Some(current_content), &patch_raw).tool_ctx("vv_note_patch JSON merge patch failed");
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
    let all_notes = list_notes(tools, args.channel, issue, args.note_type, args.parent_id).await.tool_api()?;
    let (notes, meta) = paginate_vec(all_notes, args.page, 50, 200);
    ok_json(&json!({
        "total": meta.total,
        "count": meta.count,
        "offset": meta.offset,
        "limit": meta.limit,
        "hasMore": meta.has_more,
        "nextOffset": meta.next_offset,
        "notes": notes,
    }))
}

pub(super) async fn tool_note_get(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteGetInput) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let files_in = NoteFileListRequest { id: id.clone(), prefix: None };
    let (note_res, files_res, sug_res) = tokio::join!(tools.note.get(&id), tools.note.list_files(&files_in), tools.note.suggestions(&id),);
    let note = note_res.tool_api()?;
    let files = files_res.tool_api()?.files;
    let suggestions = sug_res.tool_api()?;
    let manifest: Option<Value> = if files.iter().any(|f| f.path == "manifest.json") {
        tools
            .note
            .get_file(&NoteFileGetRequest {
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
            validate_note_path(item.path.trim()).tool_ctx(format_args!("vv_note_create invalid path '{}'", item.path))?;
        }
    }
    let maker = ToolCaller::external(None).maker();
    let channel = match non_empty_trimmed(args.channel) {
        Some(ch) => Some(tools.chat.place_of(&maker.from, &ch).await.tool_api()?),
        None => None,
    };
    let issue = match non_empty_trimmed(args.issue) {
        Some(i) => Some(tools.issue.get(&issue_ref(&i)).await.tool_api()?.id),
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

pub(super) async fn tool_note_read(tools: &ToolRegistry, home: Option<&Path>, tool_name: &'static str, args: NoteReadArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let path = non_empty_trimmed(args.path);
    let prefix = non_empty_trimmed(args.prefix);
    if path.is_some() && prefix.is_some() {
        return Err("vv_note_read: pass either 'path' or 'prefix', not both".into());
    }
    if let Some(ref p) = path {
        validate_note_path(p).tool_ctx(format_args!("vv_note_read invalid path '{p}'"))?;
    }
    if let Some(ref pfx) = prefix {
        validate_prefix(pfx).tool_ctx(format_args!("vv_note_read invalid prefix '{pfx}'"))?;
    }
    if let Some(pfx) = prefix {
        let listed = tools.note.list_files(&NoteFileListRequest { id, prefix: Some(pfx) }).await.tool_api()?;
        let (files, meta) = paginate_vec(listed.files, args.page, 100, 500);
        return ok_json(&json!({
            "noteId": listed.note_id,
            "seq": listed.seq,
            "total": meta.total,
            "count": meta.count,
            "offset": meta.offset,
            "limit": meta.limit,
            "hasMore": meta.has_more,
            "nextOffset": meta.next_offset,
            "files": files,
        }));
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
        .get_file(&NoteFileGetRequest {
            id: id.clone(),
            path: target_path,
            version: args.version,
        })
        .await
        .tool_api()?;

    let is_image = is_multimodal_image_mime(&file.mime) && file.encoding == NoteFileEncoding::Base64;
    let decoded_bytes = if is_image || args.export_to_path.is_some() {
        Some(match file.encoding {
            NoteFileEncoding::Base64 => base64::engine::general_purpose::STANDARD
                .decode(file.content.trim())
                .tool_ctx(format_args!("vv_note_read failed to decode base64 '{}'", file.path))?,
            NoteFileEncoding::Utf8 => file.content.as_bytes().to_vec(),
        })
    } else {
        None
    };

    let extra_meta = note_meta.as_ref().map(|note| NoteImageExtraMeta {
        note_type: note.note_type,
        seq: note.seq,
        version: args.version.unwrap_or(note.version),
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
        export_root: home,
        export_to_path: args.export_to_path,
        base_meta: BinaryReadMeta {
            id: file.note_id.clone(),
            mime: file.mime.clone(),
            size: file.size as u64,
            name: None,
            path: Some(file.path.clone()),
            hash: Some(file.hash.clone()),
            exported_path: None,
            width: None,
            height: None,
            note_type: None,
            seq: None,
            version: None,
        },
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
        && let Ok(listing) = tools.note.list_files(&NoteFileListRequest { id, prefix: None }).await
    {
        out["files"] = json!(listing.files);
        out["seq"] = json!(listing.seq);
    }
    ok_json(&out)
}

pub(super) async fn tool_note_write(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteWriteArgs) -> ToolResult {
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let caller = ToolCaller::external(args.meta.origin.as_deref());
    let origin = caller.resolved_origin();
    let maker = caller.maker();
    let summary = non_empty_trimmed(args.meta.summary);
    let meta = caller.commit_meta(tools, summary.clone());

    let single_path = non_empty_trimmed(args.path);
    if let Some(delete_path) = non_empty_trimmed(args.delete_path) {
        if args.files.is_some() || args.content.is_some() || single_path.is_some() {
            return Err("vv_note_write: 'deletePath' cannot be combined with 'files', 'path', or 'content'".into());
        }
        validate_deletable_path(&delete_path).tool_ctx(format_args!("vv_note_write invalid deletePath '{delete_path}'"))?;
        let req = NoteFileDeleteRequest {
            id,
            path: delete_path,
            origin: Some(origin),
            summary,
        };
        return api_json(tools.note.delete_file_with_meta(&maker, &req, &meta).await);
    }

    if args.files.is_some() && (args.content.is_some() || single_path.is_some()) {
        return Err("vv_note_write: pass either 'files' or single-file 'content'/'path', not both".into());
    }

    let files = if let Some(items) = args.files {
        if items.is_empty() {
            return Err("vv_note_write requires at least one file in 'files'".into());
        }
        for item in &items {
            validate_note_path(item.path.trim()).tool_ctx(format_args!("vv_note_write invalid path '{}'", item.path))?;
        }
        items
    } else if let Some(content) = args.content {
        let target_path = match single_path {
            Some(p) => {
                validate_note_path(&p).tool_ctx(format_args!("vv_note_write invalid path '{p}'"))?;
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
    let written = write_note_files(tools, &maker, &meta, &req).await.tool_api()?;
    if args.create_version == Some(true) {
        let ver_note = non_empty_trimmed(args.version_note).or(summary);
        let ver_req = NoteVersionRequest {
            id,
            content: None,
            note: ver_note.clone(),
        };
        let ver_meta = caller.commit_meta(tools, ver_note);
        let note = tools.note.version_with_meta(&maker, &ver_req, &ver_meta).await.tool_api()?;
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
    let patch_str = args.patch.as_ref().map(|p| p.to_json_string()).transpose()?;
    let explicit_path = non_empty_trimmed(args.path.clone());
    if let Some(ref p) = explicit_path {
        validate_note_path(p).tool_ctx(format_args!("vv_note_patch invalid path '{p}'"))?;
    }
    let target_path = match explicit_path {
        Some(p) => p,
        None => resolve_entry_path(tools, &id).await?.1,
    };
    let current = tools
        .note
        .get_file(&NoteFileGetRequest {
            id: id.clone(),
            path: target_path.clone(),
            version: None,
        })
        .await
        .tool_api()?;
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
    let caller = ToolCaller::external(args.meta.origin.as_deref());
    let origin = caller.resolved_origin();
    let maker = caller.maker();
    let summary = non_empty_trimmed(args.meta.summary);
    let meta = caller.commit_meta(tools, summary.clone());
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
            let list = tools.note.suggestions(&id).await.tool_api()?;
            let open_count = list.iter().filter(|s| s.status == SuggestionStatus::Open).count();
            let (suggestions, meta) = paginate_vec(list, args.page, 50, 200);
            ok_json(&json!({
                "total": meta.total,
                "count": meta.count,
                "offset": meta.offset,
                "limit": meta.limit,
                "hasMore": meta.has_more,
                "nextOffset": meta.next_offset,
                "openCount": open_count,
                "suggestions": suggestions,
            }))
        }
        SuggestAction::Accept | SuggestAction::Reject => {
            let suggestion = non_empty_trimmed(args.suggestion_id).ok_or("vv_note_suggest accept/reject requires a non-empty suggestionId")?;
            let res = if args.action == SuggestAction::Accept {
                tools
                    .note
                    .accept_suggestion(DEFAULT_MCP_ORIGIN, &NoteSuggestionAcceptInput { id, suggestion })
                    .await
            } else {
                tools.note.reject_suggestion(DEFAULT_MCP_ORIGIN, &id, &suggestion).await
            };
            api_json(res)
        }
        SuggestAction::Create => {
            let patch = args.patch.as_ref().map(|p| p.to_json_string()).transpose()?;
            let is_delete = args.delete == Some(true);
            if args.content.is_none() && patch.is_none() && !is_delete {
                return Err("vv_note_suggest create requires 'content', 'patch', or 'delete: true'".into());
            }
            let explicit_path = non_empty_trimmed(args.path);
            if let Some(ref p) = explicit_path {
                validate_note_path(p).tool_ctx(format_args!("vv_note_suggest invalid path '{p}'"))?;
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
            api_json(tools.note.create_suggestion(DEFAULT_MCP_ORIGIN, &req).await)
        }
    }
}

pub(super) async fn tool_note_tree_move(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteTreeMoveArgs) -> ToolResult {
    let req = NoteTreeMoveRequest {
        id: require_non_empty(tool_name, "id", &args.id)?,
        parent_id: non_empty_trimmed(args.parent_id),
        sort_order: args.sort_order.unwrap_or(0),
    };
    api_json(tools.note.move_tree(&req).await)
}

pub(super) async fn tool_entity_link_list(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: EntityLinkListArgs) -> ToolResult {
    let res = list_entity_links(tools, args.req).await?;
    let (outgoing, out_meta) = paginate_vec(res.outgoing, args.page, 50, 200);
    let (backlinks, back_meta) = paginate_vec(res.backlinks, args.page, 50, 200);
    ok_json(&json!({
        "outgoing": outgoing,
        "backlinks": backlinks,
        "outgoingPage": out_meta,
        "backlinksPage": back_meta,
    }))
}

pub(super) async fn tool_entity_link_create(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: EntityLinkCreateArgs) -> ToolResult {
    ok_json(&upsert_entity_link(tools, args, DEFAULT_MCP_ORIGIN).await?)
}

pub(super) async fn tool_entity_link_delete(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: EntityLinkDeleteArgs) -> ToolResult {
    delete_entity_link(tools, args.source_kind, &args.source_id, args.kind, args.target_kind, &args.target_id).await?;
    ok_json(&json!({ "ok": true }))
}

pub(super) async fn tool_doc_view(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, args: NoteDocViewRequest) -> ToolResult {
    ok_json(&doc_view(tools, &ToolCaller::external(None), tool_name, &args.id).await?)
}

pub(super) async fn tool_doc_append_block(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: NoteDocAppendBlockRequest) -> ToolResult {
    ok_json(&doc_append_block(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_canvas_allocate_frame(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    req: NoteCanvasAllocateFrameRequest,
) -> ToolResult {
    ok_json(&canvas_allocate_frame(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_canvas_draw_flowchart(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    req: NoteCanvasDrawFlowchartRequest,
) -> ToolResult {
    ok_json(&canvas_draw_flowchart(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_canvas_add_sticky(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: NoteCanvasAddStickyRequest) -> ToolResult {
    ok_json(&canvas_add_sticky(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_canvas_pin_image(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: NoteCanvasPinImageRequest) -> ToolResult {
    ok_json(&canvas_pin_image(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_canvas_apply_template(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    req: NoteCanvasApplyTemplateRequest,
) -> ToolResult {
    ok_json(&canvas_apply_template(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_canvas_presence(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    mut req: NotePresenceUpdateRequest,
) -> ToolResult {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    let peers = tools.note.update_presence(&req).await.tool_api()?;
    ok_json(&json!({ "ok": true, "peers": peers }))
}

pub(super) async fn tool_base_create(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: BaseCreateRequest) -> ToolResult {
    req.title = require_non_empty(tool_name, "title", &req.title)?;
    let issue = match non_empty_trimmed(req.issue.take()) {
        Some(i) => Some(tools.issue.get(&issue_ref(&i)).await.tool_api()?.id),
        None => None,
    };
    api_json(create_base_with_links(tools, &ToolCaller::external(None).maker(), req, issue).await)
}

pub(super) async fn tool_base_schema_mutate(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: BaseColumnMutateRequest) -> ToolResult {
    ok_json(&base_column_mutate(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_base_view_mutate(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: BaseViewMutateRequest) -> ToolResult {
    ok_json(&base_view_mutate(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_base_row_mutate(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: BaseRowMutateRequest) -> ToolResult {
    ok_json(&base_row_mutate(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_base_view(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: BaseViewRequest) -> ToolResult {
    ok_json(&base_view(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_base_upsert_row(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: BaseUpsertRowRequest) -> ToolResult {
    ok_json(&base_upsert_row(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_base_run_agent_column(
    tools: &ToolRegistry,
    _home: Option<&Path>,
    tool_name: &'static str,
    req: BaseRunAgentColumnRequest,
) -> ToolResult {
    ok_json(&base_run_agent_column(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_note_asset_import(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: NoteAssetImportRequest) -> ToolResult {
    ok_json(&import_note_asset(tools, &ToolCaller::external(None), tool_name, req).await?)
}

pub(super) async fn tool_note_cover_set(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, req: NoteCoverSetRequest) -> ToolResult {
    match set_note_cover(tools, &ToolCaller::external(None), tool_name, req).await? {
        Some(cover) => ok_json(&cover),
        None => ok_json(&json!({ "cleared": true, "cover": null })),
    }
}
