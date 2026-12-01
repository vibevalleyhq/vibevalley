//! Argument schemas and MCP tool definitions for `vv_note_*`, `vv_doc_*`, and `vv_base_*`.

use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::Value;
use vibevalley_protocol::{
    BaseColumnMutateRequest, BaseCreateRequest, BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    EntityKind, EntityLinkListRequest, NoteAssetImportRequest, NoteCoverSetRequest, NoteDocAppendBlockRequest, NoteDocViewRequest, NoteFileEncoding,
    NoteFileWriteItem, NoteGetInput, NoteType, RelationKind,
};

use super::{ExternalTool, ReadMode, note};

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteListArgs {
    /// Optional note type filter (`doc`, `base`, `canvas`, or `media`).
    #[serde(default, alias = "type")]
    pub(super) note_type: Option<NoteType>,
    /// Optional channel id filter.
    #[serde(default)]
    pub(super) channel: Option<String>,
    /// Optional linked issue id filter.
    #[serde(default)]
    pub(super) issue: Option<String>,
    /// Optional parent note id filter (pass '' for root notes).
    #[serde(default)]
    pub(super) parent_id: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteCreateArgs {
    /// Human-readable note title.
    pub(super) title: String,
    /// Note type (`doc`, `base`, `canvas`, or `media`; alias `type`).
    #[serde(alias = "type")]
    pub(super) note_type: NoteType,
    /// Optional parent note id in the workspace tree.
    #[serde(default)]
    pub(super) parent_id: Option<String>,
    /// Optional sibling sort order.
    #[serde(default)]
    pub(super) sort_order: Option<i64>,
    /// Optional entry file content (Markdown for doc, JSON for base/canvas/media).
    #[serde(default)]
    pub(super) content: Option<String>,
    /// Optional multi-file bundle (`manifest.json`, `structure/*`, `asset/*`).
    #[serde(default)]
    pub(super) files: Option<Vec<NoteFileWriteItem>>,
    /// Optional channel id to link and announce in.
    #[serde(default)]
    pub(super) channel: Option<String>,
    /// Optional issue number or id to link.
    #[serde(default)]
    pub(super) issue: Option<String>,
    /// Optional summary note shown on the chat card.
    #[serde(default)]
    pub(super) note: Option<String>,
    /// Whether to post a NoteCard announcement to the channel (defaults true when channel is set).
    #[serde(default)]
    pub(super) announce: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteReadArgs {
    /// Note id.
    pub(super) id: String,
    /// Optional single relative file path inside `<storage>/note/<id>/` to read.
    #[serde(default)]
    pub(super) path: Option<String>,
    /// Optional directory prefix (`structure/`, `asset/`) to filter listed files.
    #[serde(default)]
    pub(super) prefix: Option<String>,
    /// Optional immutable version number to read.
    #[serde(default)]
    pub(super) version: Option<i64>,
    /// When true without `path`, include file contents alongside file metadata.
    #[serde(default)]
    pub(super) include_files: Option<bool>,
    /// Read mode for binary/image files (`auto`, `text`, or `image`).
    #[serde(default)]
    pub(super) mode: Option<ReadMode>,
    /// Optional local path to atomically write raw file bytes without returning inline base64.
    #[serde(default)]
    pub(super) export_to_path: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteWriteArgs {
    /// Note id.
    pub(super) id: String,
    /// Multi-file batch write payload.
    #[serde(default)]
    pub(super) files: Option<Vec<NoteFileWriteItem>>,
    /// Single-file relative path inside `<storage>/note/<id>/`.
    #[serde(default)]
    pub(super) path: Option<String>,
    /// Single-file content (`utf8` text or `base64` bytes).
    #[serde(default)]
    pub(super) content: Option<String>,
    /// Single-file payload encoding (`utf8` or `base64`).
    #[serde(default)]
    pub(super) encoding: Option<NoteFileEncoding>,
    /// Optional MIME type override for single-file write.
    #[serde(default)]
    pub(super) mime: Option<String>,
    /// Optional optimistic SHA-256 hash guard (empty string requires absent).
    #[serde(default)]
    pub(super) expected_hash: Option<String>,
    /// Relative path inside `<storage>/note/<id>/` to delete.
    #[serde(default)]
    pub(super) delete_path: Option<String>,
    /// Attribution origin (`agent:<id>`, `user:<id>`, etc.; defaults to `agent:mcp`).
    #[serde(default)]
    pub(super) origin: Option<String>,
    /// Optional commit summary recorded in history.
    #[serde(default)]
    pub(super) summary: Option<String>,
    /// Optional flag to announce update in linked channel.
    #[serde(default)]
    pub(super) announce: Option<bool>,
    /// When true, snapshot a new immutable note version after writing.
    #[serde(default)]
    pub(super) create_version: Option<bool>,
    /// Optional note attached to the newly created immutable version.
    #[serde(default)]
    pub(super) version_note: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NotePatchArgs {
    /// Note id.
    pub(super) id: String,
    /// Relative path inside `<storage>/note/<id>/` (defaults to note type's entry path).
    #[serde(default)]
    pub(super) path: Option<String>,
    /// RFC 7396 JSON Merge Patch (object or JSON string) to apply to JSON files.
    #[serde(default)]
    pub(super) patch: Option<Value>,
    /// Exact substring to search for in text/Markdown files.
    #[serde(default)]
    pub(super) find: Option<String>,
    /// Replacement text when `find` is provided.
    #[serde(default)]
    pub(super) replace: Option<String>,
    /// Replace all occurrences of `find` (defaults to false; errors if ambiguous).
    #[serde(default)]
    pub(super) replace_all: Option<bool>,
    /// Text to append after find/replace.
    #[serde(default)]
    pub(super) append: Option<String>,
    /// Text to prepend after find/replace.
    #[serde(default)]
    pub(super) prepend: Option<String>,
    /// Optional optimistic SHA-256 hash guard.
    #[serde(default)]
    pub(super) expected_hash: Option<String>,
    /// Attribution origin (defaults to `agent:mcp`).
    #[serde(default)]
    pub(super) origin: Option<String>,
    /// Optional commit summary recorded in history.
    #[serde(default)]
    pub(super) summary: Option<String>,
    /// Optional flag to announce update in linked channel.
    #[serde(default)]
    pub(super) announce: Option<bool>,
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
    /// Suggestion action (`list`, `create`, `accept`, or `reject`).
    pub(super) action: SuggestAction,
    /// Note id.
    pub(super) id: String,
    /// Suggestion id (required for `accept` and `reject`; alias `suggestion`).
    #[serde(default, alias = "suggestion")]
    pub(super) suggestion_id: Option<String>,
    /// Target file path inside note directory (for `create`, defaults to entry path).
    #[serde(default)]
    pub(super) path: Option<String>,
    /// Optional base collaborative revision (for `create`, defaults to current note seq).
    #[serde(default)]
    pub(super) base_rev: Option<i64>,
    /// Optional base file SHA-256 hash (for `create`).
    #[serde(default)]
    pub(super) base_hash: Option<String>,
    /// Proposed full replacement content (for `create`).
    #[serde(default)]
    pub(super) content: Option<String>,
    /// Proposed RFC 7396 JSON Merge Patch (for `create`).
    #[serde(default)]
    pub(super) patch: Option<Value>,
    /// Optional structured target selector (e.g. block id or node id).
    #[serde(default)]
    pub(super) target: Option<String>,
    /// Propose deleting the target file (for `create`).
    #[serde(default)]
    pub(super) delete: Option<bool>,
    /// Optional human-readable summary of the proposed change.
    #[serde(default)]
    pub(super) summary: Option<String>,
    /// Optional character start offset for inline suggestions.
    #[serde(default)]
    pub(super) start_offset: Option<u32>,
    /// Optional character end offset for inline suggestions.
    #[serde(default)]
    pub(super) end_offset: Option<u32>,
    /// Optional Loro cursor start token.
    #[serde(default)]
    pub(super) cursor_start: Option<String>,
    /// Optional Loro cursor end token.
    #[serde(default)]
    pub(super) cursor_end: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteTreeMoveArgs {
    /// Note id to move.
    pub(super) id: String,
    /// Target parent note id, or empty string '' to move to root.
    #[serde(default)]
    pub(super) parent_id: Option<String>,
    /// Target sibling sort order (defaults to 0).
    #[serde(default)]
    pub(super) sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EntityLinkCreateArgs {
    /// Source entity kind.
    pub(super) source_kind: EntityKind,
    /// Source entity id (e.g. `note_...`, `iss_...`, `ch_...`).
    pub(super) source_id: String,
    /// Canonical relation kind (`references`, `supports`, `tracks`, `supersedes`, `duplicates`, `derivedFrom`, `contradicts`, `relatesTo`, etc.).
    pub(super) kind: String,
    /// Target entity kind.
    pub(super) target_kind: EntityKind,
    /// Target entity id.
    pub(super) target_id: String,
    /// Required non-empty justification explaining why this link exists.
    pub(super) reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EntityLinkDeleteArgs {
    /// Source entity kind.
    pub(super) source_kind: EntityKind,
    /// Source entity id.
    pub(super) source_id: String,
    /// Relation kind to remove.
    pub(super) kind: RelationKind,
    /// Target entity kind.
    pub(super) target_kind: EntityKind,
    /// Target entity id.
    pub(super) target_id: String,
}

pub(super) fn tool_definitions() -> Vec<ExternalTool> {
    vec![
        external_tool!(
            "vv_note_list",
            "note.list",
            "List notes in the VibeValley workspace with optional type, channel, issue, or parentId filters.",
            NoteListArgs,
            note::tool_note_list
        ),
        external_tool!(
            "vv_note_get",
            "note.get",
            "Fetch metadata, versions, and entry preview for a VibeValley note by id.",
            NoteGetInput,
            note::tool_note_get
        ),
        external_tool!(
            "vv_note_create",
            "note.create",
            "Create a new directory-backed collaborative note (`doc`, `base`, `canvas`, or `media`), optionally seeding files and linking to a channel or issue.",
            NoteCreateArgs,
            note::tool_note_create
        ),
        external_tool!(
            "vv_note_read",
            "note.file.get",
            "Read a note's file tree (`manifest.json`, `structure/*`, `asset/*`) or a specific file inside `<storage>/note/<id>/`. Image assets return multimodal `ContentBlock::Image` unless `mode='text'` or `exportToPath` is set.",
            NoteReadArgs,
            note::tool_note_read
        ),
        external_tool!(
            "vv_note_write",
            "note.file.write",
            "Write or delete one or more files inside a note directory (`manifest.json`, `structure/*`, `asset/*`) with optimistic hash guards and attribution.",
            NoteWriteArgs,
            note::tool_note_write
        ),
        external_tool!(
            "vv_note_patch",
            "note.file.write",
            "Patch a note file in place via RFC 7396 JSON Merge Patch or exact substring find/replace/prepend/append.",
            NotePatchArgs,
            note::tool_note_patch
        ),
        external_tool!(
            "vv_note_suggest",
            "note.suggestion.create",
            "List, create, accept, or reject reviewable change suggestions (`note_suggestion`) on a note without overwriting user edits.",
            NoteSuggestArgs,
            note::tool_note_suggest
        ),
        external_tool!(
            "vv_note_tree_move",
            "note.tree.move",
            "Move a note to a new parent (or root) and update its sortOrder in the workspace tree.",
            NoteTreeMoveArgs,
            note::tool_note_tree_move
        ),
        external_tool!(
            "vv_note_link_list",
            "entity.link.list",
            "List outgoing and incoming semantic links (`entity_link`) for an entity (alias of `vv_entity_link_list`).",
            EntityLinkListRequest,
            note::tool_entity_link_list
        ),
        external_tool!(
            "vv_entity_link_list",
            "entity.link.list",
            "List outgoing and incoming semantic links (`entity_link`) for any entity (`note`, `issue`, `channel`, `session`, `agent`, `repo`, `message`).",
            EntityLinkListRequest,
            note::tool_entity_link_list
        ),
        external_tool!(
            "vv_entity_link_create",
            "entity.link.upsert",
            "Create or update a typed semantic link (`entity_link`) between two entities with a required justification `reason`. Note: `blocked_by` is rejected here; use `vv_issue_create`/`vv_issue_update` for hard issue blockers.",
            EntityLinkCreateArgs,
            note::tool_entity_link_create
        ),
        external_tool!(
            "vv_entity_link_delete",
            "entity.link.delete",
            "Delete a typed semantic link (`entity_link`) between two entities.",
            EntityLinkDeleteArgs,
            note::tool_entity_link_delete
        ),
        external_tool!(
            "vv_note_asset_import",
            "note.asset.import",
            "Import a local file, attachment id, media job output, or URL into a note's `asset/` directory, optionally appending a `media` block or setting the note cover.",
            NoteAssetImportRequest,
            note::tool_note_asset_import
        ),
        external_tool!(
            "vv_note_cover_set",
            "note.cover.set",
            "Set or clear a note's cover image from base64 bytes, a note-relative `asset/...` path, or a Papertrails preset.",
            NoteCoverSetRequest,
            note::tool_note_cover_set
        ),
        external_tool!(
            "vv_doc_view",
            "note.doc.view",
            "Return the structured 24-block Doc projection (`DocView`: blocks, outline, stats) for a `doc` note.",
            NoteDocViewRequest,
            note::tool_doc_view
        ),
        external_tool!(
            "vv_doc_append_block",
            "note.doc.appendBlock",
            "Append a typed `DocBlock` (prose, heading, kpi, chart, compare, media, etc.) to a `doc` note, optionally after `afterBlockId`.",
            NoteDocAppendBlockRequest,
            note::tool_doc_append_block
        ),
        external_tool!(
            "vv_base_create",
            "note.base.create",
            "Create a new `base` structured table/board/gallery/timeline note from a template or custom sheets.",
            BaseCreateRequest,
            note::tool_base_create
        ),
        external_tool!(
            "vv_base_view",
            "note.base.view",
            "Project a `base` note's sheet, columns, rows, views, and summaries.",
            BaseViewRequest,
            note::tool_base_view
        ),
        external_tool!(
            "vv_base_schema_mutate",
            "note.base.column.mutate",
            "Insert, update, delete, or reorder columns on a `base` note sheet.",
            BaseColumnMutateRequest,
            note::tool_base_schema_mutate
        ),
        external_tool!(
            "vv_base_view_mutate",
            "note.base.view.mutate",
            "Insert, update, delete views or update sheet decoration on a `base` note.",
            BaseViewMutateRequest,
            note::tool_base_view_mutate
        ),
        external_tool!(
            "vv_base_row_mutate",
            "note.base.row.mutate",
            "Batch insert, update, or delete rows on a `base` note sheet.",
            BaseRowMutateRequest,
            note::tool_base_row_mutate
        ),
        external_tool!(
            "vv_base_upsert_row",
            "note.base.row.upsert",
            "Insert a new row or update an existing row's cells on a `base` note sheet.",
            BaseUpsertRowRequest,
            note::tool_base_upsert_row
        ),
        external_tool!(
            "vv_base_run_agent_column",
            "note.base.agentColumn.run",
            "Execute an `agentAction` column across specified rows (or all rows) of a `base` note sheet.",
            BaseRunAgentColumnRequest,
            note::tool_base_run_agent_column
        ),
    ]
}
