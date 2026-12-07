//! `vv_note_*`, `vv_doc_*`, `vv_canvas_*`, and `vv_base_*` external MCP tool specs & handlers.

use base64::Engine as _;
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Value, json};
use vibevalley_note::{apply_json_merge_patch, type_spec, validate_deletable_path, validate_note_path, validate_prefix};
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    EntityKind, EntityLinkListRequest, NoteAssetImportRequest, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest,
    NoteCanvasDrawFlowchartRequest, NoteCanvasMeetingWrapUpRequest, NoteCanvasPinImageRequest, NoteCoverSetRequest, NoteDocAppendBlockRequest,
    NoteDocViewRequest, NoteFileDeleteRequest, NoteFileEncoding, NoteFileGetRequest, NoteFileListRequest, NoteFileWriteItem, NoteFileWriteRequest,
    NoteGetInput, NotePresenceUpdateRequest, NoteRequest, NoteSuggestionAcceptInput, NoteSuggestionCreateInput, NoteTreeMoveRequest, NoteType,
    NoteVersionRequest, RelationKind, SuggestionChange, SuggestionStatus,
};

use super::util::{
    BinaryReadMeta, BinaryReadSpec, ExternalCtx, NoteImageExtraMeta, ReadMode, ToolResult, ToolSpec, api_json, export_or_image_result,
    is_multimodal_image_mime, ok_json,
};
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{
    DEFAULT_MCP_ORIGIN, EntityLinkCreateArgs, NoteListArgs, PageArgs, ToolApiExt, ToolCallError, ToolCaller, ToolDisplayExt, ToolOutcome, ToolTextResult,
    WorkspaceFetchArgs, WorkspaceSearchArgs, base_column_mutate, base_row_mutate, base_run_agent_column, base_upsert_row, base_view, base_view_mutate,
    canvas_add_sticky, canvas_allocate_frame, canvas_apply_template, canvas_draw_flowchart, canvas_meeting_wrap_up, canvas_pin_image, create_base_with_links,
    create_note_with_card, delete_entity_link, doc_append_block, doc_view, import_note_asset, issue_ref, lenient_id, list_entity_links, list_notes,
    non_empty_trimmed, opt_lenient_id, paginate_vec, require_non_empty, set_note_cover, upsert_entity_link, workspace_fetch, workspace_search,
    write_note_files,
};

/// Typed RFC 7396 JSON Merge Patch object (rejects stringified JSON / non-objects at the boundary).
#[derive(Debug, Clone, Deserialize, JsonSchema)]
#[serde(transparent)]
pub(super) struct JsonMergePatch(serde_json::Map<String, Value>);

impl JsonMergePatch {
    fn to_json_string(&self) -> ToolTextResult {
        serde_json::to_string(&self.0).map_err(|e| ToolCallError::invalid_input(format!("invalid JSON merge patch: {e}")))
    }
}

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct NoteWriteMeta {
    #[serde(default)]
    expected_hash: Option<String>,
    #[serde(default)]
    origin: Option<String>,
    #[serde(default)]
    summary: Option<String>,
    #[serde(default)]
    announce: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct NoteCreateArgs {
    title: String,
    #[serde(alias = "type")]
    note_type: NoteType,
    #[serde(default)]
    parent_id: Option<String>,
    #[serde(default)]
    sort_order: Option<i64>,
    #[serde(default)]
    markdown: Option<String>,
    #[serde(default)]
    content: Option<String>,
    #[serde(default)]
    files: Option<Vec<NoteFileWriteItem>>,
    #[serde(default)]
    channel: Option<String>,
    #[serde(default, deserialize_with = "opt_lenient_id")]
    issue: Option<String>,
    #[serde(default)]
    note: Option<String>,
    #[serde(default)]
    announce: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct NoteReadArgs {
    id: String,
    #[serde(default)]
    path: Option<String>,
    #[serde(default)]
    prefix: Option<String>,
    #[serde(default)]
    version: Option<i64>,
    #[serde(default)]
    include_files: Option<bool>,
    #[serde(default)]
    mode: Option<ReadMode>,
    #[serde(default)]
    export_to_path: Option<String>,
    #[serde(flatten)]
    page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct NoteWriteArgs {
    id: String,
    #[serde(default)]
    files: Option<Vec<NoteFileWriteItem>>,
    #[serde(default)]
    path: Option<String>,
    #[serde(default)]
    content: Option<String>,
    #[serde(default)]
    encoding: Option<NoteFileEncoding>,
    #[serde(default)]
    mime: Option<String>,
    #[serde(default)]
    delete_path: Option<String>,
    #[serde(default)]
    create_version: Option<bool>,
    #[serde(default)]
    version_note: Option<String>,
    #[serde(flatten)]
    meta: NoteWriteMeta,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct NotePatchArgs {
    id: String,
    #[serde(default)]
    path: Option<String>,
    #[serde(default)]
    patch: Option<JsonMergePatch>,
    #[serde(default)]
    find: Option<String>,
    #[serde(default)]
    replace: Option<String>,
    #[serde(default)]
    replace_all: Option<bool>,
    #[serde(default)]
    append: Option<String>,
    #[serde(default)]
    prepend: Option<String>,
    #[serde(flatten)]
    meta: NoteWriteMeta,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, JsonSchema)]
#[serde(rename_all = "lowercase")]
enum SuggestAction {
    List,
    Create,
    Accept,
    Reject,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct NoteSuggestArgs {
    action: SuggestAction,
    id: String,
    #[serde(default, alias = "suggestion")]
    suggestion_id: Option<String>,
    #[serde(default)]
    path: Option<String>,
    #[serde(default)]
    base_rev: Option<i64>,
    #[serde(default)]
    base_hash: Option<String>,
    #[serde(default)]
    content: Option<String>,
    #[serde(default)]
    patch: Option<JsonMergePatch>,
    #[serde(default)]
    target: Option<String>,
    #[serde(default)]
    delete: Option<bool>,
    #[serde(default)]
    summary: Option<String>,
    #[serde(default)]
    start_offset: Option<u32>,
    #[serde(default)]
    end_offset: Option<u32>,
    #[serde(default)]
    cursor_start: Option<String>,
    #[serde(default)]
    cursor_end: Option<String>,
    #[serde(flatten)]
    page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct NoteTreeMoveArgs {
    id: String,
    #[serde(default)]
    parent_id: Option<String>,
    #[serde(default)]
    sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct EntityLinkListArgs {
    #[serde(flatten)]
    req: EntityLinkListRequest,
    #[serde(flatten)]
    page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct EntityLinkDeleteArgs {
    source_kind: EntityKind,
    #[serde(deserialize_with = "lenient_id")]
    source_id: String,
    kind: RelationKind,
    target_kind: EntityKind,
    #[serde(deserialize_with = "lenient_id")]
    target_id: String,
}

pub(super) fn tool_definitions() -> Vec<ToolSpec> {
    external_tools! {
        "vv_search", "workspace.search", WorkspaceSearchArgs => shared workspace_search: "Search issues, notes, and memories in one call.";
        "vv_fetch", "workspace.fetch", WorkspaceFetchArgs => shared workspace_fetch: "Fetch an issue, note (rendered Markdown-first), or vv:// resource by id/number/URI.";
        "vv_note_list", "note.list", NoteListArgs => tool_note_list: "List notes with optional type, channel, issue, or parentId filters.";
        "vv_note_get", "note.get", NoteGetInput => tool_note_get: "Fetch metadata, versions, and entry preview for a note by id.";
        "vv_note_create", "note.create", NoteCreateArgs => tool_note_create: "Create a collaborative note (`doc`, `base`, `canvas`, or `media`).";
        "vv_note_read", "note.file.get", NoteReadArgs => tool_note_read: "Read a note's file tree or file (with multimodal image support).";
        "vv_note_write", "note.file.write", NoteWriteArgs => tool_note_write: "Write or delete files inside a note directory with hash guards.";
        "vv_note_patch", "note.file.write", NotePatchArgs => tool_note_patch: "Patch a note file via JSON Merge Patch or substring find/replace.";
        "vv_note_suggest", "note.suggestion.create", NoteSuggestArgs => tool_note_suggest: "List, create, accept, or reject reviewable `note_suggestion` items.";
        "vv_note_tree_move", "note.tree.move", NoteTreeMoveArgs => tool_note_tree_move: "Move a note to a new parent (or root) and update sortOrder.";
        "vv_note_link_list", "entity.link.list", EntityLinkListArgs => tool_entity_link_list: "List outgoing and incoming semantic links (`entity_link`).";
        "vv_entity_link_list", "entity.link.list", EntityLinkListArgs => tool_entity_link_list: "List outgoing and incoming semantic links for any entity.";
        "vv_entity_link_create", "entity.link.upsert", EntityLinkCreateArgs => tool_entity_link_create: "Create or update a semantic link (`entity_link`) with a `reason`.";
        "vv_entity_link_delete", "entity.link.delete", EntityLinkDeleteArgs => tool_entity_link_delete: "Delete a semantic link (`entity_link`) between two entities.";
        "vv_note_asset_import", "note.asset.import", NoteAssetImportRequest => shared import_note_asset: "Import a file, attachment, media job, or URL into `asset/`.";
        "vv_note_cover_set", "note.cover.set", NoteCoverSetRequest => shared set_note_cover: "Set or clear a note's cover image from bytes, path, or preset.";
        "vv_doc_view", "note.doc.view", NoteDocViewRequest => tool_doc_view: "Return the structured Doc projection (`DocView`) for a `doc` note.";
        "vv_doc_append_block", "note.doc.appendBlock", NoteDocAppendBlockRequest => shared doc_append_block: "Append a typed `DocBlock` to a `doc` note.";
        "vv_canvas_allocate_frame", "note.canvas.allocateFrame", NoteCanvasAllocateFrameRequest => shared canvas_allocate_frame: "Allocate a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcast live agent presence.";
        "vv_canvas_draw_flowchart", "note.canvas.drawFlowchart", NoteCanvasDrawFlowchartRequest => shared canvas_draw_flowchart: "Draw an auto-laid-out flowchart (nodes + labeled arrows) inside a Frame in one atomic CRDT commit.";
        "vv_canvas_add_sticky", "note.canvas.addSticky", NoteCanvasAddStickyRequest => shared canvas_add_sticky: "Post a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to an element.";
        "vv_canvas_pin_image", "note.canvas.pinImage", NoteCanvasPinImageRequest => shared canvas_pin_image: "Pin a generated or local image card into a Frame or next to an element on a `canvas` whiteboard.";
        "vv_canvas_apply_template", "note.canvas.applyTemplate", NoteCanvasApplyTemplateRequest => shared canvas_apply_template: "Apply a curated 4-zone meeting template (`apply`) or organize existing board elements into it (`organize`).";
        "vv_canvas_meeting_wrap_up", "note.canvas.meetingWrapUp", NoteCanvasMeetingWrapUpRequest => shared canvas_meeting_wrap_up: "Archive a collaborative whiteboard into a structured meeting minutes Doc and optionally create Issues from `todo` stickies.";
        "vv_canvas_presence", "note.presence.update", NotePresenceUpdateRequest => tool_canvas_presence: "Broadcast or clear live agent presence (cursor, active region highlight, status) on a whiteboard.";
        "vv_base_create", "note.base.create", BaseCreateRequest => tool_base_create: "Create a `base` structured note from a template or custom sheets.";
        "vv_base_view", "note.base.view", BaseViewRequest => shared base_view: "Project a `base` note's sheet, columns, rows, views, and summaries.";
        "vv_base_schema_mutate", "note.base.column.mutate", BaseColumnMutateRequest => shared base_column_mutate: "Insert, update, delete, or reorder columns on a `base` sheet.";
        "vv_base_view_mutate", "note.base.view.mutate", BaseViewMutateRequest => shared base_view_mutate: "Insert, update, or delete views or decoration on a `base` note.";
        "vv_base_row_mutate", "note.base.row.mutate", BaseRowMutateRequest => shared base_row_mutate: "Batch insert, update, or delete rows on a `base` note sheet.";
        "vv_base_upsert_row", "note.base.row.upsert", BaseUpsertRowRequest => shared base_upsert_row: "Insert or update a row's cells on a `base` note sheet.";
        "vv_base_run_agent_column", "note.base.agentColumn.run", BaseRunAgentColumnRequest => shared base_run_agent_column: "Execute an `agentAction` column across rows of a `base` sheet.";
    }
}

async fn resolve_entry_path(tools: &ToolRegistry, id: &str) -> ToolOutcome<(vibevalley_protocol::Note, String)> {
    let note = tools.note.get(id).await.tool_api()?;
    let entry = type_spec(note.note_type).entry_path.to_owned();
    Ok((note, entry))
}

fn apply_patch_body(target_path: &str, current_content: &str, patch_str: Option<String>, args: &NotePatchArgs) -> ToolTextResult {
    if let Some(patch_raw) = patch_str {
        return apply_json_merge_patch(Some(current_content), &patch_raw).tool_ctx("vv_note_patch JSON merge patch failed");
    }
    let mut body = current_content.to_owned();
    if let (Some(find), Some(replace)) = (args.find.as_deref(), args.replace.as_deref()) {
        let matches = body.matches(find).count();
        if matches == 0 {
            return Err(ToolCallError::invalid_input(format!("vv_note_patch: 'find' text not found in '{target_path}'")));
        }
        if matches > 1 && !args.replace_all.unwrap_or(false) {
            return Err(ToolCallError::invalid_input(format!(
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

async fn tool_note_list(ctx: ExternalCtx<'_>, args: NoteListArgs) -> ToolResult {
    let issue = non_empty_trimmed(args.issue).map(|i| issue_ref(&i));
    let all_notes = list_notes(ctx.tools, args.channel, issue, args.note_type, args.parent_id).await.tool_api()?;
    let (notes, meta) = paginate_vec(all_notes, args.page, 50, 200);
    ok_json(&meta.to_envelope("notes", notes))
}

async fn tool_note_get(ctx: ExternalCtx<'_>, args: NoteGetInput) -> ToolResult {
    let tools = ctx.tools;
    let id = require_non_empty(ctx.name, "id", &args.id)?;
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

async fn tool_note_create(ctx: ExternalCtx<'_>, args: NoteCreateArgs) -> ToolResult {
    let tools = ctx.tools;
    let title = require_non_empty(ctx.name, "title", &args.title)?;
    if let Some(files) = &args.files {
        if files.is_empty() {
            return Err(ToolCallError::invalid_input("vv_note_create: files array must not be empty when provided"));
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
        markdown: args.markdown,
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

async fn tool_note_read(ctx: ExternalCtx<'_>, args: NoteReadArgs) -> ToolResult {
    let tools = ctx.tools;
    let home = ctx.home;
    let tool_name = ctx.name;
    let id = require_non_empty(tool_name, "id", &args.id)?;
    let path = non_empty_trimmed(args.path);
    let prefix = non_empty_trimmed(args.prefix);
    if path.is_some() && prefix.is_some() {
        return Err(ToolCallError::invalid_input("vv_note_read: pass either 'path' or 'prefix', not both"));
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
        let mut body = meta.to_envelope("files", files);
        body["noteId"] = json!(listed.note_id);
        body["seq"] = json!(listed.seq);
        return ok_json(&body);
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
            path: Some(file.path.clone()),
            hash: Some(file.hash.clone()),
            ..BinaryReadMeta::new(file.note_id.clone(), file.mime.clone(), file.size as u64)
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

async fn tool_note_write(ctx: ExternalCtx<'_>, args: NoteWriteArgs) -> ToolResult {
    let tools = ctx.tools;
    let id = require_non_empty(ctx.name, "id", &args.id)?;
    let caller = ToolCaller::external(args.meta.origin.as_deref());
    let origin = caller.resolved_origin();
    let maker = caller.maker();
    let summary = non_empty_trimmed(args.meta.summary);
    let meta = caller.commit_meta(tools, summary.clone());

    let single_path = non_empty_trimmed(args.path);
    if let Some(delete_path) = non_empty_trimmed(args.delete_path) {
        if args.files.is_some() || args.content.is_some() || single_path.is_some() {
            return Err(ToolCallError::invalid_input(
                "vv_note_write: 'deletePath' cannot be combined with 'files', 'path', or 'content'",
            ));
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
        return Err(ToolCallError::invalid_input(
            "vv_note_write: pass either 'files' or single-file 'content'/'path', not both",
        ));
    }

    let files = if let Some(items) = args.files {
        if items.is_empty() {
            return Err(ToolCallError::invalid_input("vv_note_write requires at least one file in 'files'"));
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
        return Err(ToolCallError::invalid_input("vv_note_write requires 'files', 'content', or 'deletePath'"));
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

async fn tool_note_patch(ctx: ExternalCtx<'_>, args: NotePatchArgs) -> ToolResult {
    let tools = ctx.tools;
    let id = require_non_empty(ctx.name, "id", &args.id)?;
    let has_patch = args.patch.is_some();
    let has_text_edit = args.find.is_some() || args.append.is_some() || args.prepend.is_some();
    if !has_patch && !has_text_edit {
        return Err(ToolCallError::invalid_input(
            "vv_note_patch requires 'patch' or at least one of 'find'/'replace', 'append', 'prepend'",
        ));
    }
    if has_patch && has_text_edit {
        return Err(ToolCallError::invalid_input(
            "vv_note_patch: 'patch' cannot be combined with 'find', 'append', or 'prepend'",
        ));
    }
    if let Some(ref find) = args.find {
        if find.is_empty() {
            return Err(ToolCallError::invalid_input("vv_note_patch: 'find' must not be empty"));
        }
        if args.replace.is_none() {
            return Err(ToolCallError::invalid_input("vv_note_patch: 'find' requires 'replace'"));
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
        return Err(ToolCallError::invalid_input(format!(
            "vv_note_patch only supports UTF-8 text files ('{target_path}' is base64)"
        )));
    }
    if let Some(ref expected) = args.meta.expected_hash
        && *expected != current.hash
    {
        return Err(ToolCallError::failed(format!(
            "vv_note_patch: '{target_path}' changed concurrently (expected hash {expected}, current {})",
            current.hash
        )));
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

async fn tool_note_suggest(ctx: ExternalCtx<'_>, args: NoteSuggestArgs) -> ToolResult {
    let tools = ctx.tools;
    let id = require_non_empty(ctx.name, "id", &args.id)?;
    match args.action {
        SuggestAction::List => {
            let list = tools.note.suggestions(&id).await.tool_api()?;
            let open_count = list.iter().filter(|s| s.status == SuggestionStatus::Open).count();
            let (suggestions, meta) = paginate_vec(list, args.page, 50, 200);
            let mut body = meta.to_envelope("suggestions", suggestions);
            body["openCount"] = json!(open_count);
            ok_json(&body)
        }
        SuggestAction::Accept | SuggestAction::Reject => {
            let suggestion = non_empty_trimmed(args.suggestion_id)
                .ok_or_else(|| ToolCallError::invalid_input("vv_note_suggest accept/reject requires a non-empty suggestionId"))?;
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
                return Err(ToolCallError::invalid_input(
                    "vv_note_suggest create requires 'content', 'patch', or 'delete: true'",
                ));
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

async fn tool_note_tree_move(ctx: ExternalCtx<'_>, args: NoteTreeMoveArgs) -> ToolResult {
    let req = NoteTreeMoveRequest {
        id: require_non_empty(ctx.name, "id", &args.id)?,
        parent_id: non_empty_trimmed(args.parent_id),
        sort_order: args.sort_order.unwrap_or(0),
    };
    api_json(ctx.tools.note.move_tree(&req).await)
}

async fn tool_entity_link_list(ctx: ExternalCtx<'_>, args: EntityLinkListArgs) -> ToolResult {
    let res = list_entity_links(ctx.tools, args.req).await?;
    let (outgoing, out_meta) = paginate_vec(res.outgoing, args.page, 50, 200);
    let (backlinks, back_meta) = paginate_vec(res.backlinks, args.page, 50, 200);
    ok_json(&json!({
        "outgoing": outgoing,
        "backlinks": backlinks,
        "outgoingPage": out_meta,
        "backlinksPage": back_meta,
    }))
}

async fn tool_entity_link_create(ctx: ExternalCtx<'_>, args: EntityLinkCreateArgs) -> ToolResult {
    ok_json(&upsert_entity_link(ctx.tools, args, DEFAULT_MCP_ORIGIN).await?)
}

async fn tool_entity_link_delete(ctx: ExternalCtx<'_>, args: EntityLinkDeleteArgs) -> ToolResult {
    delete_entity_link(ctx.tools, args.source_kind, &args.source_id, args.kind, args.target_kind, &args.target_id).await?;
    ok_json(&json!({ "ok": true }))
}

async fn tool_doc_view(ctx: ExternalCtx<'_>, args: NoteDocViewRequest) -> ToolResult {
    ok_json(&doc_view(ctx.tools, &ToolCaller::external(None), ctx.name, &args.id).await?)
}

async fn tool_canvas_presence(ctx: ExternalCtx<'_>, mut req: NotePresenceUpdateRequest) -> ToolResult {
    req.id = require_non_empty(ctx.name, "id", &req.id)?;
    let peers = ctx.tools.note.update_presence(&req).await.tool_api()?;
    ok_json(&json!({ "ok": true, "peers": peers }))
}

async fn tool_base_create(ctx: ExternalCtx<'_>, mut req: BaseCreateRequest) -> ToolResult {
    req.title = require_non_empty(ctx.name, "title", &req.title)?;
    let issue = match non_empty_trimmed(req.issue.take()) {
        Some(i) => Some(ctx.tools.issue.get(&issue_ref(&i)).await.tool_api()?.id),
        None => None,
    };
    api_json(create_base_with_links(ctx.tools, &ToolCaller::external(None).maker(), req, issue).await)
}
