//! Declarative MCP schemas and registrations for `vv_note_*`, `vv_doc_*`, and `vv_base_*`.

use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::Value;
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    EntityKind, EntityLinkListRequest, NoteAssetImportRequest, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest,
    NoteCanvasDrawFlowchartRequest,
    NoteCanvasPinImageRequest, NoteCoverSetRequest, NoteDocAppendBlockRequest, NoteDocViewRequest, NoteFileEncoding, NoteFileWriteItem, NoteGetInput,
    NotePresenceUpdateRequest, NoteType, RelationKind,
};

use super::note::{
    tool_base_create, tool_base_row_mutate, tool_base_run_agent_column, tool_base_schema_mutate, tool_base_upsert_row, tool_base_view, tool_base_view_mutate,
    tool_canvas_add_sticky, tool_canvas_allocate_frame, tool_canvas_apply_template, tool_canvas_draw_flowchart, tool_canvas_pin_image, tool_canvas_presence,
    tool_doc_append_block,
    tool_doc_view, tool_entity_link_create, tool_entity_link_delete, tool_entity_link_list, tool_note_asset_import, tool_note_cover_set, tool_note_create,
    tool_note_get, tool_note_list, tool_note_patch, tool_note_read, tool_note_suggest, tool_note_tree_move, tool_note_write,
};
use super::util::{ExternalTool, ReadMode};
use crate::agent::tool::shared::{EntityLinkCreateArgs, NoteListArgs, PageArgs, lenient_id, opt_lenient_id};

/// Typed RFC 7396 JSON Merge Patch object (rejects stringified JSON / non-objects at the boundary).
#[derive(Debug, Clone, Deserialize, JsonSchema)]
#[serde(transparent)]
pub(super) struct JsonMergePatch(pub serde_json::Map<String, Value>);

impl JsonMergePatch {
    pub(super) fn to_json_string(&self) -> Result<String, String> {
        serde_json::to_string(&self.0).map_err(|e| format!("invalid JSON merge patch: {e}"))
    }
}

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteWriteMeta {
    #[serde(default)]
    pub expected_hash: Option<String>,
    #[serde(default)]
    pub origin: Option<String>,
    #[serde(default)]
    pub summary: Option<String>,
    #[serde(default)]
    pub announce: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteCreateArgs {
    pub title: String,
    #[serde(alias = "type")]
    pub note_type: NoteType,
    #[serde(default)]
    pub parent_id: Option<String>,
    #[serde(default)]
    pub sort_order: Option<i64>,
    #[serde(default)]
    pub content: Option<String>,
    #[serde(default)]
    pub files: Option<Vec<NoteFileWriteItem>>,
    #[serde(default)]
    pub channel: Option<String>,
    #[serde(default, deserialize_with = "opt_lenient_id")]
    pub issue: Option<String>,
    #[serde(default)]
    pub note: Option<String>,
    #[serde(default)]
    pub announce: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteReadArgs {
    pub id: String,
    #[serde(default)]
    pub path: Option<String>,
    #[serde(default)]
    pub prefix: Option<String>,
    #[serde(default)]
    pub version: Option<i64>,
    #[serde(default)]
    pub include_files: Option<bool>,
    #[serde(default)]
    pub mode: Option<ReadMode>,
    #[serde(default)]
    pub export_to_path: Option<String>,
    #[serde(flatten)]
    pub page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteWriteArgs {
    pub id: String,
    #[serde(default)]
    pub files: Option<Vec<NoteFileWriteItem>>,
    #[serde(default)]
    pub path: Option<String>,
    #[serde(default)]
    pub content: Option<String>,
    #[serde(default)]
    pub encoding: Option<NoteFileEncoding>,
    #[serde(default)]
    pub mime: Option<String>,
    #[serde(default)]
    pub delete_path: Option<String>,
    #[serde(default)]
    pub create_version: Option<bool>,
    #[serde(default)]
    pub version_note: Option<String>,
    #[serde(flatten)]
    pub meta: NoteWriteMeta,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NotePatchArgs {
    pub id: String,
    #[serde(default)]
    pub path: Option<String>,
    #[serde(default)]
    pub patch: Option<JsonMergePatch>,
    #[serde(default)]
    pub find: Option<String>,
    #[serde(default)]
    pub replace: Option<String>,
    #[serde(default)]
    pub replace_all: Option<bool>,
    #[serde(default)]
    pub append: Option<String>,
    #[serde(default)]
    pub prepend: Option<String>,
    #[serde(flatten)]
    pub meta: NoteWriteMeta,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, JsonSchema)]
#[serde(rename_all = "lowercase")]
pub(super) enum SuggestAction {
    List,
    Create,
    Accept,
    Reject,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteSuggestArgs {
    pub action: SuggestAction,
    pub id: String,
    #[serde(default, alias = "suggestion")]
    pub suggestion_id: Option<String>,
    #[serde(default)]
    pub path: Option<String>,
    #[serde(default)]
    pub base_rev: Option<i64>,
    #[serde(default)]
    pub base_hash: Option<String>,
    #[serde(default)]
    pub content: Option<String>,
    #[serde(default)]
    pub patch: Option<JsonMergePatch>,
    #[serde(default)]
    pub target: Option<String>,
    #[serde(default)]
    pub delete: Option<bool>,
    #[serde(default)]
    pub summary: Option<String>,
    #[serde(default)]
    pub start_offset: Option<u32>,
    #[serde(default)]
    pub end_offset: Option<u32>,
    #[serde(default)]
    pub cursor_start: Option<String>,
    #[serde(default)]
    pub cursor_end: Option<String>,
    #[serde(flatten)]
    pub page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteTreeMoveArgs {
    pub id: String,
    #[serde(default)]
    pub parent_id: Option<String>,
    #[serde(default)]
    pub sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EntityLinkListArgs {
    #[serde(flatten)]
    pub req: EntityLinkListRequest,
    #[serde(flatten)]
    pub page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EntityLinkDeleteArgs {
    pub source_kind: EntityKind,
    #[serde(deserialize_with = "lenient_id")]
    pub source_id: String,
    pub kind: RelationKind,
    pub target_kind: EntityKind,
    #[serde(deserialize_with = "lenient_id")]
    pub target_id: String,
}

pub(super) fn tool_definitions() -> Vec<ExternalTool> {
    external_tools! {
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
        "vv_note_asset_import", "note.asset.import", NoteAssetImportRequest => tool_note_asset_import: "Import a file, attachment, media job, or URL into `asset/`.";
        "vv_note_cover_set", "note.cover.set", NoteCoverSetRequest => tool_note_cover_set: "Set or clear a note's cover image from bytes, path, or preset.";
        "vv_doc_view", "note.doc.view", NoteDocViewRequest => tool_doc_view: "Return the structured Doc projection (`DocView`) for a `doc` note.";
        "vv_doc_append_block", "note.doc.appendBlock", NoteDocAppendBlockRequest => tool_doc_append_block: "Append a typed `DocBlock` to a `doc` note.";
        "vv_canvas_allocate_frame", "note.canvas.allocateFrame", NoteCanvasAllocateFrameRequest => tool_canvas_allocate_frame: "Allocate a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcast live agent presence.";
        "vv_canvas_draw_flowchart", "note.canvas.drawFlowchart", NoteCanvasDrawFlowchartRequest => tool_canvas_draw_flowchart: "Draw an auto-laid-out flowchart (nodes + labeled arrows) inside a Frame in one atomic CRDT commit.";
        "vv_canvas_add_sticky", "note.canvas.addSticky", NoteCanvasAddStickyRequest => tool_canvas_add_sticky: "Post a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to an element.";
        "vv_canvas_pin_image", "note.canvas.pinImage", NoteCanvasPinImageRequest => tool_canvas_pin_image: "Pin a generated or local image card into a Frame or next to an element on a `canvas` whiteboard.";
        "vv_canvas_apply_template", "note.canvas.applyTemplate", NoteCanvasApplyTemplateRequest => tool_canvas_apply_template: "Apply a curated 4-zone meeting template (`apply`) or organize existing board elements into it (`organize`).";
        "vv_canvas_presence", "note.presence.update", NotePresenceUpdateRequest => tool_canvas_presence: "Broadcast or clear live agent presence (cursor, active region highlight, status) on a whiteboard.";
        "vv_base_create", "note.base.create", BaseCreateRequest => tool_base_create: "Create a `base` structured note from a template or custom sheets.";
        "vv_base_view", "note.base.view", BaseViewRequest => tool_base_view: "Project a `base` note's sheet, columns, rows, views, and summaries.";
        "vv_base_schema_mutate", "note.base.column.mutate", BaseColumnMutateRequest => tool_base_schema_mutate: "Insert, update, delete, or reorder columns on a `base` sheet.";
        "vv_base_view_mutate", "note.base.view.mutate", BaseViewMutateRequest => tool_base_view_mutate: "Insert, update, or delete views or decoration on a `base` note.";
        "vv_base_row_mutate", "note.base.row.mutate", BaseRowMutateRequest => tool_base_row_mutate: "Batch insert, update, or delete rows on a `base` note sheet.";
        "vv_base_upsert_row", "note.base.row.upsert", BaseUpsertRowRequest => tool_base_upsert_row: "Insert or update a row's cells on a `base` note sheet.";
        "vv_base_run_agent_column", "note.base.agentColumn.run", BaseRunAgentColumnRequest => tool_base_run_agent_column: "Execute an `agentAction` column across rows of a `base` sheet.";
    }
}
