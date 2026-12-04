#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;
use crate::wire::*;

crate::wire_enum! {
    /// Four consolidated note primitives (`doc`, `base`, `canvas`, `media`).
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum NoteType {
        Doc => "doc",
        Base => "base",
        Canvas => "canvas",
        Media => "media",
    }
}

impl NoteType {
    pub fn parse(raw: &str) -> Option<Self> {
        match raw {
            "doc" => Some(NoteType::Doc),
            "base" => Some(NoteType::Base),
            "canvas" => Some(NoteType::Canvas),
            "media" => Some(NoteType::Media),
            _ => None,
        }
    }
}

/// Static directory layout specification for one of the 4 `NoteType` primitives.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct NoteTypeSpec {
    pub note_type: NoteType,
    /// Kebab-case slug matching `crates/server/assets/note/types/<slug>/`.
    pub slug: &'static str,
    /// Primary entry file path inside `<storage>/note/<id>/`.
    pub entry_path: &'static str,
    /// MIME type of the primary entry file.
    pub entry_mime: &'static str,
    /// Relative directories created inside `<storage>/note/<id>/`.
    pub default_dirs: &'static [&'static str],
    /// Default suffix when exporting a single file for the user.
    pub export_suffix: &'static str,
}

const ALL_SPECS: [NoteTypeSpec; 4] = [
    NoteTypeSpec {
        note_type: NoteType::Doc,
        slug: "doc",
        entry_path: "structure/doc.json",
        entry_mime: "application/json",
        default_dirs: &["structure", "asset"],
        export_suffix: ".md",
    },
    NoteTypeSpec {
        note_type: NoteType::Base,
        slug: "base",
        entry_path: "structure/base.json",
        entry_mime: "application/json",
        default_dirs: &["structure", "asset"],
        export_suffix: ".base.json",
    },
    NoteTypeSpec {
        note_type: NoteType::Canvas,
        slug: "canvas",
        entry_path: "structure/board.json",
        entry_mime: "application/json",
        default_dirs: &["structure", "asset"],
        export_suffix: ".canvas.json",
    },
    NoteTypeSpec {
        note_type: NoteType::Media,
        slug: "media",
        entry_path: "structure/media.json",
        entry_mime: "application/json",
        default_dirs: &["structure", "asset", "asset/audio", "asset/video", "asset/image"],
        export_suffix: ".media.json",
    },
];

/// Returns all 4 canonical note type specifications in `NoteType::ALL` order.
pub fn all_type_specs() -> &'static [NoteTypeSpec] {
    &ALL_SPECS
}

/// Returns the canonical directory specification for `note_type`.
pub fn type_spec(note_type: NoteType) -> &'static NoteTypeSpec {
    match note_type {
        NoteType::Doc => &ALL_SPECS[0],
        NoteType::Base => &ALL_SPECS[1],
        NoteType::Canvas => &ALL_SPECS[2],
        NoteType::Media => &ALL_SPECS[3],
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum NoteFileEncoding {
        Utf8 => "utf8",
        Base64 => "base64",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCard {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub title: String,
    pub note_type: NoteType,
    pub version: i64,
    pub note: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteVersion {
    pub version: i64,
    pub size: i64,
    pub note: String,
    pub by: String,
    pub by_name: String,
    pub at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCover {
    /// Absolute local filesystem path on the desktop host (for `file://` rendering).
    pub path: String,
    /// Authenticated HTTP URL path for remote clients (e.g. `/api/v1/note/<id>/cover?v=<updatedAt>`).
    pub url: String,
    /// Stored cover MIME type (`image/png`, `image/jpeg`, or `image/webp`).
    pub mime: String,
    /// Collaborative `seq` the cover was captured or saved from.
    pub seq: i64,
    pub width: Option<u32>,
    pub height: Option<u32>,
    /// Note-relative asset path when persisted in `<note>/asset/cover.<hash>.<ext>` (the hash names each replacement apart).
    pub asset_path: Option<String>,
    /// Normalized vertical crop focal point (`0.0..=1.0`).
    pub focal_y: Option<JsNumber>,
    /// Origin kind (`"upload" | "preset" | "ai" | "library" | "capture" | "asset"`).
    pub source: Option<String>,
    /// AI generation prompt when created via AI image generation.
    pub prompt: Option<String>,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCoverSetRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Collaborative `seq` rendered when capturing this cover.
    pub seq: Option<i64>,
    /// Image MIME type (`image/png`, `image/jpeg`, or `image/webp`).
    pub mime: Option<String>,
    /// Base64-encoded image bytes (max 2 MiB decoded).
    pub data: Option<String>,
    pub width: Option<u32>,
    pub height: Option<u32>,
    /// Note-relative `asset/...` path or Papertrails preset (`preset:morning|day|evening|night|paper`).
    pub asset_path: Option<String>,
    /// Vertical crop focal point (`0.0..=1.0`).
    pub focal_y: Option<JsNumber>,
    pub source: Option<String>,
    pub prompt: Option<String>,
    /// When `true`, removes any cover image from the note.
    pub clear: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteAssetImportRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub source_path: Option<String>,
    pub attachment_id: Option<String>,
    pub media_job_id: Option<String>,
    pub url: Option<String>,
    pub target_path: Option<String>,
    pub append_media_block: Option<bool>,
    pub after_block_id: Option<String>,
    pub set_as_cover: Option<bool>,
    pub focal_y: Option<JsNumber>,
    pub source: Option<String>,
    pub prompt: Option<String>,
    pub caption: Option<String>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteAssetImportResult {
    pub note: Note,
    pub asset_path: String,
    pub file: NoteFileMeta,
    pub cover: Option<NoteCover>,
    pub appended_block_id: Option<String>,
}

crate::wire_enum! {
    /// The page layout of an export: A4 portrait pages, or 16:9 slides cut at each `pageBreak`.
    #[derive(Default)]
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum NoteExportPreset {
        #[default]
        Doc => "doc",
        Slides => "slides",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteExportHtmlRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub version: Option<i64>,
    pub preset: Option<NoteExportPreset>,
    pub include_speaker_notes: Option<bool>,
    /// The page opens the browser's print dialog once it loads, so the user saves it as PDF.
    pub print: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteExportHtmlResult {
    pub path: String,
    pub url: String,
    pub filename: String,
    pub bytes: u64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NotePreviewOutlineItem {
    pub depth: u32,
    pub text: String,
    pub kind: String,
    pub checked: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NotePreviewSwatch {
    pub name: String,
    pub light: String,
    pub dark: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NotePreviewKpi {
    pub label: String,
    pub value: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NotePreviewMinimapShape {
    pub x: JsNumber,
    pub y: JsNumber,
    pub w: JsNumber,
    pub h: JsNumber,
    pub kind: String,
    pub label: Option<String>,
}

/// Lightweight structured content preview extracted from a note's `structure/` and `asset/` files.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "_tag")]
pub enum NotePreview {
    #[serde(rename = "doc", rename_all = "camelCase")]
    Doc {
        heading: Option<String>,
        excerpt: String,
        block_count: u32,
        slide_count: u32,
        outline: Vec<NotePreviewOutlineItem>,
    },
    #[serde(rename = "base", rename_all = "camelCase")]
    Base {
        sheet_name: Option<String>,
        columns: Vec<String>,
        rows: Vec<Vec<String>>,
        total_rows: u32,
        total_cols: u32,
    },
    #[serde(rename = "canvas", rename_all = "camelCase")]
    Canvas {
        shapes: Vec<NotePreviewMinimapShape>,
        node_count: u32,
        theme: Option<String>,
    },
    #[serde(rename = "media", rename_all = "camelCase")]
    Media {
        media_kind: String,
        caption: Option<String>,
        duration_sec: Option<JsNumber>,
        frame_asset: Option<String>,
        frame_path: Option<String>,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Note {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub title: String,
    pub note_type: NoteType,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub parent_id: Option<NoteId>,
    pub sort_order: i64,
    /// When `Some(false)`, hides internal backing pages (e.g. embedded issue body notes or BaseRow pages) from the PageTree by default.
    pub in_tree: Option<bool>,
    pub by: String,
    pub by_name: String,
    /// Latest immutable snapshot version number; 0 before any snapshot is cut.
    pub version: i64,
    /// Monotonic collaborative revision sequence bumped on each committed file or collab write.
    pub seq: i64,
    /// Immutable version snapshots, oldest first.
    pub versions: Vec<NoteVersion>,
    pub at: i64,
    pub updated: i64,
    /// Derived lightweight content preview extracted from `structure/` and `asset/`.
    pub preview: Option<Box<NotePreview>>,
    /// Derived auto-captured cover image stored outside the note directory and CRDT.
    pub cover: Option<Box<NoteCover>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileMeta {
    /// Relative path inside `<storage>/note/<id>/` (e.g. `manifest.json`, `structure/doc.json`, `asset/hero.png`).
    pub path: String,
    pub mime: String,
    pub size: i64,
    /// Content SHA-256 hex digest.
    pub hash: String,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileListRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Optional relative prefix filter (e.g. `structure/` or `asset/`).
    pub prefix: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileListResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    pub files: Vec<NoteFileMeta>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileGetRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub path: String,
    /// Optional immutable version snapshot number to read from.
    pub version: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileContent {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub path: String,
    pub mime: String,
    pub encoding: NoteFileEncoding,
    pub content: String,
    pub size: i64,
    pub hash: String,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileWriteItem {
    /// Relative path inside `<storage>/note/<id>/` (`manifest.json`, `structure/*`, or `asset/*`).
    pub path: String,
    /// UTF-8 text (default) or base64-encoded bytes when `encoding` is `base64`.
    pub content: String,
    pub encoding: Option<NoteFileEncoding>,
    pub mime: Option<String>,
    /// Optional optimistic concurrency guard matching the file's current SHA-256 hash (`""` requires absent).
    pub expected_hash: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileWriteRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub files: Vec<NoteFileWriteItem>,
    /// Attribution origin (e.g. `user`, `session:<id>:turn:<n>`); defaults to caller identity.
    pub origin: Option<String>,
    pub summary: Option<String>,
    pub announce: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileWriteResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    pub files: Vec<NoteFileMeta>,
    pub frontiers: Option<String>,
    /// Populated when an agent write to a human-owned region was diverted into review suggestions.
    pub suggestions: Option<Vec<Suggestion>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileDeleteRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Relative path under `structure/` or `asset/` to delete.
    pub path: String,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFileDeleteResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    pub path: String,
    pub frontiers: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteTypeInfo {
    pub r#type: NoteType,
    pub title: String,
    pub summary: String,
    /// Canonical primary entry path inside `<storage>/note/<id>/`.
    pub entry: String,
    pub references: Vec<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteTypeReadRequest {
    pub r#type: NoteType,
    pub reference: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteTypeGuide {
    pub r#type: NoteType,
    pub title: String,
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub reference: Option<String>,
    pub content: String,
    pub references: Vec<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteViewContext {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub note_type: NoteType,
    pub title: String,
    pub seq: Option<i64>,
    pub version: Option<i64>,
    /// Active relative file path inside `structure/` (e.g. `structure/doc.json`).
    pub active_path: Option<String>,
    pub slide_id: Option<String>,
    pub slide_index: Option<i64>,
    pub time: Option<JsNumber>,
    pub active_artboard: Option<String>,
    pub active_dataset: Option<String>,
    pub active_tab: Option<String>,
    pub selected_ids: Option<Vec<String>>,
    pub summary: Option<String>,
}

/// Creates a new directory-backed note seeded with starter files for `note_type`
/// (and optional initial `content` for the entry file or additional `files`).
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteRequest {
    pub title: String,
    pub note_type: NoteType,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub parent_id: Option<NoteId>,
    pub sort_order: Option<i64>,
    pub in_tree: Option<bool>,
    pub content: Option<String>,
    /// Markdown the server writes into the type's entry (doc blocks, a base row, a canvas sticky, a media caption);
    /// ignored when `content` or `files` already hold the entry.
    pub markdown: Option<String>,
    pub files: Option<Vec<NoteFileWriteItem>>,
    pub announce: Option<bool>,
    pub note: Option<String>,
    pub channel: Option<String>,
    pub issue: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteVersionRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Optional updated primary entry content before snapshotting; omit to snapshot current directory state.
    pub content: Option<String>,
    pub note: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteUpdateRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub title: Option<String>,
    /// Parent note id; "" clears parent (moves to root).
    pub parent_id: Option<String>,
    pub sort_order: Option<i64>,
    pub in_tree: Option<bool>,
    /// Linked issue id or number; "" clears the linked issue.
    #[serde(default)]
    pub issue: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteListRequest {
    pub channel: Option<String>,
    pub issue: Option<String>,
    pub note_type: Option<NoteType>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub parent_id: Option<NoteId>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteReadRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub version: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteContent {
    pub version: i64,
    pub content: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteGetInput {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteDeleteInput {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteFollowPayload {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub after: i64,
}

/// Reset is sent when the subscriber falls too far behind the collaborative change log.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "_tag")]
pub enum NoteEvent {
    #[serde(rename = "Files", rename_all = "camelCase")]
    Files {
        seq: i64,
        files: Vec<NoteFileMeta>,
        deleted: Vec<String>,
        origin: Option<String>,
        frontiers: Option<String>,
    },
    #[serde(rename = "Reset")]
    Reset {},
}

crate::wire_enum! {
    pub enum SuggestionStatus {
        Open => "open",
        Accepted => "accepted",
        Rejected => "rejected",
    }
}

/// Proposed edit to a file or structured target inside a note directory.
/// At least one of `content`, `patch`, or `delete` must be set.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SuggestionChange {
    pub content: Option<String>,
    pub patch: Option<String>,
    pub target: Option<String>,
    pub delete: Option<bool>,
    pub summary: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Suggestion {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SuggestionId"))]
    pub id: SuggestionId,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    /// Relative path inside `<storage>/note/<id>/` (e.g. `structure/doc.json`).
    pub path: String,
    pub author: String,
    pub base_rev: i64,
    pub base_hash: Option<String>,
    pub change: SuggestionChange,
    pub status: SuggestionStatus,
    pub created_at: i64,
    pub resolved_at: Option<i64>,
    pub resolved_by: Option<String>,
    pub cursor_start: Option<String>,
    pub cursor_end: Option<String>,
    pub start_offset: Option<u32>,
    pub end_offset: Option<u32>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SuggestionCreate {
    pub path: String,
    pub base_rev: i64,
    pub base_hash: Option<String>,
    pub change: SuggestionChange,
    pub cursor_start: Option<String>,
    pub cursor_end: Option<String>,
    pub start_offset: Option<u32>,
    pub end_offset: Option<u32>,
}

crate::wire_enum! {
    pub enum SuggestionEventKind {
        Suggestions => "Suggestions",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SuggestionEvent {
    #[serde(rename = "_tag")]
    pub tag: SuggestionEventKind,
    pub suggestions: Vec<Suggestion>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteSuggestionListInput {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteSuggestionCreateInput {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub path: String,
    pub base_rev: i64,
    pub base_hash: Option<String>,
    pub change: SuggestionChange,
    pub cursor_start: Option<String>,
    pub cursor_end: Option<String>,
    pub start_offset: Option<u32>,
    pub end_offset: Option<u32>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteSuggestionAcceptInput {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SuggestionId"))]
    pub suggestion: SuggestionId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteSuggestionFollowPayload {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum NotePresenceKind {
        Cursor => "cursor",
        Selection => "selection",
        Highlight => "highlight",
        Viewport => "viewport",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ViewportRect {
    pub x: JsNumber,
    pub y: JsNumber,
    pub w: JsNumber,
    pub h: JsNumber,
    pub zoom: Option<JsNumber>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NotePresence {
    /// Stable actor/peer identifier (e.g. "user" or "session:<id>").
    pub id: String,
    pub name: String,
    pub color: Option<String>,
    pub avatar: Option<String>,
    pub kind: NotePresenceKind,
    pub x: Option<JsNumber>,
    pub y: Option<JsNumber>,
    pub w: Option<JsNumber>,
    pub h: Option<JsNumber>,
    pub status: Option<String>,
    /// Focused block, canvas node, or cell identifier inside `path`.
    pub node_id: Option<String>,
    pub offset: Option<u32>,
    pub end_offset: Option<u32>,
    pub selector: Option<String>,
    pub path: Option<String>,
    pub viewport: Option<ViewportRect>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
    pub session_id: Option<SessionId>,
    #[serde(default)]
    pub updated_at: i64,
}

/// Omit `presence` to remove the caller's live presence entry immediately.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NotePresenceUpdateRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub presence: Option<NotePresence>,
    pub peer_id: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NotePresenceFollowRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "_tag")]
pub enum NotePresenceEvent {
    #[serde(rename = "Snapshot", rename_all = "camelCase")]
    Snapshot { peers: Vec<NotePresence> },
    #[serde(rename = "Upsert", rename_all = "camelCase")]
    Upsert { peer: NotePresence },
    #[serde(rename = "Remove", rename_all = "camelCase")]
    Remove { peer_id: String },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryEntry {
    /// Encoded Loro frontiers identifying this commit snapshot.
    pub frontiers: String,
    pub author: String,
    pub agent: Option<String>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
    pub session_id: Option<SessionId>,
    pub turn: Option<i64>,
    pub origin: String,
    pub summary: Option<String>,
    pub at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryListRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub limit: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryPreviewRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub frontiers: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryPreviewResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub note_type: NoteType,
    pub frontiers: String,
    pub entry: Option<NoteHistoryEntry>,
    pub files: Vec<NoteFileContent>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryRestoreRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub frontiers: String,
    pub note: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryForkRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub frontiers: String,
    pub title: Option<String>,
    pub channel: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryUndoOriginRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub origin: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteHistoryCompactRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCollabExportRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Base64-encoded Loro `VersionVector` (`LoroDoc::version`); omit for full snapshot.
    pub version_vector: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCollabExportResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    /// Server's current Loro `VersionVector` encoded as base64.
    pub version_vector: String,
    /// Server's current Loro `Frontiers` encoded as base64.
    pub frontiers: String,
    /// True when `update` contains a full Loro snapshot rather than an incremental delta.
    pub snapshot: bool,
    /// Base64-encoded Loro update or snapshot bytes compatible with `loro-crdt` WASM/JS.
    pub update: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCollabImportRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Base64-encoded Loro update or snapshot bytes compatible with `loro-crdt` WASM/JS.
    pub update: String,
    /// Optional client Loro `VersionVector` (base64); when provided, returns missing `server_update`.
    pub client_version_vector: Option<String>,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCollabImportResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    pub version_vector: String,
    pub frontiers: String,
    pub files: Vec<NoteFileMeta>,
    pub deleted: Vec<String>,
    /// Base64-encoded server updates missing from `client_version_vector`, when requested.
    pub server_update: Option<String>,
    pub server_snapshot: Option<bool>,
}

// ============================================================================
// Page Tree & Unified Cross-System Entity Links (#131, #180)
// ============================================================================

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum EntityKind {
        Channel => "channel",
        Message => "message",
        Issue => "issue",
        Project => "project",
        Note => "note",
        Session => "session",
        Pull => "pull",
    }
}

impl EntityKind {
    pub fn parse(raw: &str) -> Option<Self> {
        match raw.trim() {
            "channel" | "talk" => Some(EntityKind::Channel),
            "message" => Some(EntityKind::Message),
            "issue" => Some(EntityKind::Issue),
            "project" | "repo" => Some(EntityKind::Project),
            "note" => Some(EntityKind::Note),
            "session" => Some(EntityKind::Session),
            "pull" => Some(EntityKind::Pull),
            _ => None,
        }
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum RelationKind {
        Link => "link",
        Embed => "embed",
        Mentions => "mentions",
        PrimaryThread => "primary_thread",
        Discusses => "discusses",
        PrimaryProject => "primary_project",
        InProject => "in_project",
        Related => "related",
        Duplicate => "duplicate",
        HelperSession => "helper_session",
    }
}

impl RelationKind {
    pub fn parse(raw: &str) -> Option<Self> {
        match raw.trim() {
            "link" => Some(RelationKind::Link),
            "embed" => Some(RelationKind::Embed),
            "mentions" => Some(RelationKind::Mentions),
            "primary_thread" => Some(RelationKind::PrimaryThread),
            "discusses" => Some(RelationKind::Discusses),
            "primary_project" => Some(RelationKind::PrimaryProject),
            "in_project" => Some(RelationKind::InProject),
            "related" => Some(RelationKind::Related),
            "duplicate" => Some(RelationKind::Duplicate),
            "helper_session" => Some(RelationKind::HelperSession),
            _ => None,
        }
    }
    pub fn is_system_slot(self) -> bool {
        matches!(self, RelationKind::PrimaryThread | RelationKind::PrimaryProject | RelationKind::HelperSession)
    }
    pub fn is_primary_slot(self) -> bool {
        matches!(self, RelationKind::PrimaryThread | RelationKind::PrimaryProject)
    }
    pub fn is_symmetric(self) -> bool {
        matches!(self, RelationKind::Related)
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum LinkOrigin {
        Parsed => "parsed",
        Explicit => "explicit",
        Agent => "agent",
    }
}

impl LinkOrigin {
    pub fn parse(raw: &str) -> Option<Self> {
        match raw.trim() {
            "parsed" => Some(LinkOrigin::Parsed),
            "explicit" => Some(LinkOrigin::Explicit),
            "agent" => Some(LinkOrigin::Agent),
            _ => None,
        }
    }
}

/// Strongly typed entity reference in the unified cross-system `entity_link` graph.
#[derive(Debug, Clone, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum EntityRef {
    Channel {
        id: String,
    },
    Message {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::MessageId"))]
        id: MessageId,
    },
    Issue {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
        id: IssueId,
    },
    Project {
        id: String,
    },
    Note {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
        id: NoteId,
    },
    Session {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        id: SessionId,
    },
    Pull {
        id: String,
    },
}

impl EntityRef {
    pub fn entity_kind(&self) -> EntityKind {
        match self {
            EntityRef::Channel { .. } => EntityKind::Channel,
            EntityRef::Message { .. } => EntityKind::Message,
            EntityRef::Issue { .. } => EntityKind::Issue,
            EntityRef::Project { .. } => EntityKind::Project,
            EntityRef::Note { .. } => EntityKind::Note,
            EntityRef::Session { .. } => EntityKind::Session,
            EntityRef::Pull { .. } => EntityKind::Pull,
        }
    }

    pub fn id(&self) -> &str {
        match self {
            EntityRef::Channel { id }
            | EntityRef::Message { id }
            | EntityRef::Issue { id }
            | EntityRef::Project { id }
            | EntityRef::Note { id }
            | EntityRef::Session { id }
            | EntityRef::Pull { id } => id.as_str(),
        }
    }

    pub fn from_parts(kind: EntityKind, id: impl Into<String>) -> Self {
        let id = id.into();
        match kind {
            EntityKind::Channel => EntityRef::Channel { id },
            EntityKind::Message => EntityRef::Message { id },
            EntityKind::Issue => EntityRef::Issue { id },
            EntityKind::Project => EntityRef::Project { id },
            EntityKind::Note => EntityRef::Note { id },
            EntityKind::Session => EntityRef::Session { id },
            EntityKind::Pull => EntityRef::Pull { id },
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteLinkRef {
    pub kind: EntityKind,
    pub id: String,
    pub relation: RelationKind,
    pub title: Option<String>,
}

/// A piece of Markdown text cut at its wikilinks (`[[…]]`, `![[…]]`) by the one Rust parser; fenced and inline code
/// stay text. Pages compose what they show from these instead of matching wikilinks themselves.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum WikiSegment {
    #[serde(rename_all = "camelCase")]
    Text { text: String },
    #[serde(rename_all = "camelCase")]
    Wiki {
        /// The link as written, `[[` to `]]`.
        raw: String,
        /// What is inside, before any `|`.
        target: String,
        alias: Option<String>,
        embed: bool,
        /// The entity a `note:` / `issue:` / `channel:` / `project:` target names; none for a bare target.
        link: Option<NoteLinkRef>,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteTreeMoveRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub parent_id: Option<NoteId>,
    pub sort_order: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct EntityLink {
    pub id: String,
    pub source_kind: EntityKind,
    pub source_id: String,
    pub kind: RelationKind,
    pub target_kind: EntityKind,
    pub target_id: String,
    pub origin: LinkOrigin,
    pub reason: Option<String>,
    pub created_by: String,
    pub title: Option<String>,
    pub note_type: Option<NoteType>,
    pub created_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct EntityLinkListRequest {
    pub entity_kind: EntityKind,
    pub entity_id: String,
    pub kind: Option<RelationKind>,
    pub origin: Option<LinkOrigin>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct EntityLinkListResult {
    pub outgoing: Vec<EntityLink>,
    pub backlinks: Vec<EntityLink>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct EntityLinkUpsertRequest {
    pub source: EntityRef,
    pub kind: RelationKind,
    pub target: EntityRef,
    pub origin: Option<LinkOrigin>,
    pub reason: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct EntityLinkDeleteRequest {
    pub source: EntityRef,
    pub kind: RelationKind,
    pub target: EntityRef,
}

// ============================================================================
// Non-Destructive Image Annotation Layer (#144) & Review Checklist Linkage (#145)
// ============================================================================

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum MediaAnnotationKind {
        Pin => "pin",
        Rect => "rect",
        Arrow => "arrow",
        Callout => "callout",
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum MediaAnnotationSeverity {
        P0 => "p0",
        P1 => "p1",
        P2 => "p2",
        Ux => "ux",
    }
}

impl MediaAnnotationSeverity {
    pub fn parse(raw: &str) -> Option<Self> {
        match raw.trim().to_ascii_lowercase().as_str() {
            "p0" => Some(MediaAnnotationSeverity::P0),
            "p1" => Some(MediaAnnotationSeverity::P1),
            "p2" => Some(MediaAnnotationSeverity::P2),
            "ux" => Some(MediaAnnotationSeverity::Ux),
            _ => None,
        }
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum MediaAnnotationStatus {
        Open => "open",
        Resolved => "resolved",
    }
}

impl MediaAnnotationStatus {
    pub fn parse(raw: &str) -> Option<Self> {
        match raw.trim().to_ascii_lowercase().as_str() {
            "open" | "todo" | "doing" | "in_progress" => Some(MediaAnnotationStatus::Open),
            "resolved" | "done" | "closed" | "fixed" => Some(MediaAnnotationStatus::Resolved),
            _ => None,
        }
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum MediaAnnotationSide {
        Before => "before",
        After => "after",
    }
}

/// Normalized `0..=1` bounding rectangle over an image, immune to Retina 2x and viewport scaling.
#[skip_serializing_none]
#[derive(Debug, Clone, Copy, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAnnotationRect {
    pub x: JsNumber,
    pub y: JsNumber,
    pub w: JsNumber,
    pub h: JsNumber,
}

/// Normalized `0..=1` coordinate point (used for arrow endpoints or pin anchors).
#[skip_serializing_none]
#[derive(Debug, Clone, Copy, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAnnotationPoint {
    pub x: JsNumber,
    pub y: JsNumber,
}

/// Non-destructive interactive image annotation stored cleanly in JSON/CRDT without touching image pixels.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAnnotation {
    pub id: String,
    pub number: u32,
    pub kind: Option<MediaAnnotationKind>,
    pub rect: MediaAnnotationRect,
    pub to: Option<MediaAnnotationPoint>,
    pub side: Option<MediaAnnotationSide>,
    pub severity: MediaAnnotationSeverity,
    pub title: String,
    pub body: Option<String>,
    pub status: MediaAnnotationStatus,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::IssueId>"))]
    pub issue_id: Option<IssueId>,
    pub base_row_id: Option<String>,
    pub author: Option<String>,
    pub created_at: Option<i64>,
    pub updated_at: Option<i64>,
}

/// Aggregate review rollup across all [`MediaAnnotation`]s in a block or note.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAnnotationSummary {
    pub total: u32,
    pub open: u32,
    pub resolved: u32,
    pub p0: u32,
    pub p1: u32,
    pub p2: u32,
    pub ux: u32,
    pub linked_rows: u32,
    pub linked_issues: u32,
}

/// Back-reference from a `BaseRow` to a specific `MediaAnnotation` in a `doc` or `media` note.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseAnnotationRef {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub block_id: String,
    pub annotation_id: String,
    pub number: Option<u32>,
}

crate::wire_enum! {
    pub enum ReviewSyncDirection {
        DocToBase => "docToBase",
        BaseToDoc => "baseToDoc",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteAnnotationUpsertRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Target `DocBlock.id` for `doc` notes (`media` or `compare` block),
    /// or optional `media.json` item id for `media` notes.
    pub block_id: Option<String>,
    pub annotation: MediaAnnotation,
    /// Optional linked `base` note id to keep `BaseRow.annotationRef` and review status in sync.
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub base_note_id: Option<NoteId>,
    pub base_sheet_id: Option<String>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteAnnotationDeleteRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub block_id: Option<String>,
    pub annotation_id: String,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub base_note_id: Option<NoteId>,
    pub base_sheet_id: Option<String>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteAnnotationMutationResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub block_id: Option<String>,
    pub annotations: Vec<MediaAnnotation>,
    pub summary: MediaAnnotationSummary,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub synced_base_note_id: Option<NoteId>,
    pub synced_base_row_id: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteReviewSyncRequest {
    /// The `doc` note whose `media`/`compare` annotations sync with an embedded `base` review checklist.
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    /// Optional target `base` note id; omit to reuse the first `baseEmbed` in `id` or create a UI review acceptance table.
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub base_note_id: Option<NoteId>,
    pub sheet_id: Option<String>,
    pub spawn_issue_repo: Option<String>,
    pub direction: Option<ReviewSyncDirection>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteReviewSyncResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub doc_note_id: NoteId,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub base_note_id: NoteId,
    pub sheet_id: String,
    pub created_base: bool,
    pub linked_count: u32,
    pub updated_annotations: u32,
    pub updated_rows: u32,
    pub summary: MediaAnnotationSummary,
    pub base_snapshot: BaseViewSnapshot,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SvgArtifactStep {
    pub step: u32,
    pub title: String,
    pub summary: Option<String>,
    pub focus_nodes: Option<Vec<String>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SvgNodeAnnotation {
    pub node_id: String,
    pub title: String,
    pub detail: String,
    pub badge: Option<String>,
    pub link: Option<String>,
    pub state_patch_json: Option<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum EmbedKind {
    Youtube,
    Bilibili,
    Twitter,
    Github,
    Figma,
    Web,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub enum EmbedDisplayMode {
    Card,
    Player,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct EmbedMeta {
    pub provider: EmbedKind,
    pub canonical_url: String,
    pub embed_url: Option<String>,
    pub title: Option<String>,
    pub description: Option<String>,
    pub author_name: Option<String>,
    pub author_handle: Option<String>,
    pub avatar_url: Option<String>,
    pub site_name: Option<String>,
    pub thumbnail_url: Option<String>,
    pub favicon_url: Option<String>,
    pub published_at: Option<String>,
    pub duration_secs: Option<u32>,
    pub start_secs: Option<u32>,
    pub page_num: Option<u32>,
    pub bvid: Option<String>,
    pub stats_label: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteEmbedUnfurlRequest {
    pub url: String,
}

// ============================================================================
// Block Doc Projection & Blocks (#31, #38, #39)
// ============================================================================

crate::wire_enum! {
    /// A callout's color and icon.
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum CalloutTone {
        Info => "info",
        Tip => "tip",
        Warn => "warn",
        Danger => "danger",
        Note => "note",
    }
}

crate::wire_enum! {
    /// How a KPI item's delta reads: good, bad, a warning, or plain information.
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum KpiTone {
        Info => "info",
        Ok => "ok",
        Warn => "warn",
        Bad => "bad",
    }
}

crate::wire_enum! {
    /// The chart families a `chart` block draws.
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum ChartKind {
        Bar => "bar",
        Line => "line",
        Area => "area",
    }
}

crate::wire_enum! {
    /// Horizontal alignment of one `table` column.
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum ColumnAlign {
        Left => "left",
        Center => "center",
        Right => "right",
    }
}

crate::wire_enum! {
    /// What a `media` block plays or shows.
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum MediaKind {
        Image => "image",
        Audio => "audio",
        Video => "video",
    }
}

/// The closed vocabularies of doc block fields, as the Markdown table `format.md` embeds between its
/// `<!-- vocabulary:begin -->` / `<!-- vocabulary:end -->` markers (`just gen-protocol` writes it).
pub fn doc_vocabulary_markdown() -> String {
    fn row(field: &str, wires: impl IntoIterator<Item = &'static str>) -> String {
        let values: Vec<String> = wires.into_iter().map(|w| format!("`{w}`")).collect();
        format!("| {field} | {} |\n", values.join(", "))
    }
    let mut out = String::from("| Field | Allowed values |\n|---|---|\n");
    out.push_str(&row("`callout.tone`", CalloutTone::ALL.iter().map(|v| v.as_str())));
    out.push_str(&row("`kpi.items[].tone`", KpiTone::ALL.iter().map(|v| v.as_str())));
    out.push_str(&row("`chart.kind`", ChartKind::ALL.iter().map(|v| v.as_str())));
    out.push_str(&row("`table.alignments[]`", ColumnAlign::ALL.iter().map(|v| v.as_str())));
    out.push_str(&row("`media.mediaKind`", MediaKind::ALL.iter().map(|v| v.as_str())));
    out.push_str(&row("`issueList.status`", IssueStatus::ALL.iter().map(|v| v.as_str())));
    out
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DocKpiItem {
    pub label: String,
    pub value: String,
    pub delta: Option<String>,
    pub tone: Option<KpiTone>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DocChartSeries {
    pub name: String,
    pub data: Vec<JsNumber>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "type")]
pub enum BlockKind {
    #[serde(rename = "prose", rename_all = "camelCase")]
    Prose { text: String },
    #[serde(rename = "heading", rename_all = "camelCase")]
    Heading { level: u8, text: String },
    /// One bulleted list item; nested items are its `children`.
    #[serde(rename = "bulleted", rename_all = "camelCase")]
    Bulleted { text: String },
    /// One numbered list item; its number counts the adjacent `numbered` siblings before it.
    #[serde(rename = "numbered", rename_all = "camelCase")]
    Numbered { text: String },
    #[serde(rename = "todo", rename_all = "camelCase")]
    Todo { checked: bool, text: String },
    #[serde(rename = "callout", rename_all = "camelCase")]
    Callout { tone: CalloutTone, title: Option<String>, text: String },
    #[serde(rename = "code", rename_all = "camelCase")]
    Code { language: Option<String>, code: String },
    #[serde(rename = "kpi", rename_all = "camelCase")]
    Kpi { items: Vec<DocKpiItem> },
    #[serde(rename = "chart", rename_all = "camelCase")]
    Chart {
        title: Option<String>,
        kind: ChartKind,
        labels: Vec<String>,
        series: Vec<DocChartSeries>,
    },
    #[serde(rename = "diagram", rename_all = "camelCase")]
    Diagram { title: Option<String>, source: String },
    #[serde(rename = "compare", rename_all = "camelCase")]
    Compare {
        title: Option<String>,
        before_label: String,
        after_label: String,
        before_asset: String,
        after_asset: String,
        annotations: Option<Vec<MediaAnnotation>>,
    },
    #[serde(rename = "media", rename_all = "camelCase")]
    Media {
        media_kind: MediaKind,
        src: String,
        caption: Option<String>,
        annotations: Option<Vec<MediaAnnotation>>,
    },
    #[serde(rename = "preview", rename_all = "camelCase")]
    Preview {
        entry: String,
        height: Option<u32>,
        title: Option<String>,
    },
    #[serde(rename = "baseEmbed", rename_all = "camelCase")]
    BaseEmbed {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
        note_id: NoteId,
        sheet_id: Option<String>,
        view_id: Option<String>,
    },
    #[serde(rename = "issueCard", rename_all = "camelCase")]
    IssueCard {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
        issue_id: IssueId,
    },
    #[serde(rename = "issueList", rename_all = "camelCase")]
    IssueList {
        repo: Option<String>,
        status: Option<IssueStatus>,
        tag: Option<String>,
        limit: Option<u32>,
    },
    /// A row of columns: its `children` are `column` blocks and nothing else.
    #[serde(rename = "columns")]
    Columns,
    /// One column inside `columns`; its `children` are the column's content.
    #[serde(rename = "column", rename_all = "camelCase")]
    Column {
        /// Flex ratio (e.g. `1`, `2`) normalized across sibling columns.
        width_ratio: Option<JsNumber>,
    },
    #[serde(rename = "pageBreak", rename_all = "camelCase")]
    PageBreak { title: Option<String>, speaker_notes: Option<String> },
    #[serde(rename = "divider")]
    Divider,
    #[serde(rename = "quote", rename_all = "camelCase")]
    Quote { text: String, attribution: Option<String> },
    /// A collapsible heading line; the body is its `children`, hidden while the block is `collapsed`.
    #[serde(rename = "toggle", rename_all = "camelCase")]
    Toggle { title: String },
    #[serde(rename = "table", rename_all = "camelCase")]
    Table {
        headers: Vec<String>,
        rows: Vec<Vec<String>>,
        alignments: Option<Vec<ColumnAlign>>,
        column_widths: Option<Vec<u32>>,
        row_heights: Option<Vec<u32>>,
    },
    #[serde(rename = "bookmark", rename_all = "camelCase")]
    Bookmark {
        url: String,
        title: Option<String>,
        description: Option<String>,
    },
    #[serde(rename = "toc", rename_all = "camelCase")]
    Toc { max_level: Option<u8> },
    #[serde(rename = "math", rename_all = "camelCase")]
    Math { expression: String, display: Option<bool> },
    #[serde(rename = "svgArtifact", rename_all = "camelCase")]
    SvgArtifact {
        title: Option<String>,
        svg_markup: String,
        steps: Option<Vec<SvgArtifactStep>>,
        annotations: Option<Vec<SvgNodeAnnotation>>,
        widget_spec: Option<String>,
    },
    #[serde(rename = "embed", rename_all = "camelCase")]
    Embed {
        url: String,
        mode: Option<EmbedDisplayMode>,
        meta: Option<EmbedMeta>,
        caption: Option<String>,
    },
    #[serde(rename = "motionScene", rename_all = "camelCase")]
    MotionScene {
        title: Option<String>,
        source: String,
        duration_secs: Option<JsNumber>,
        poster_time_secs: Option<JsNumber>,
        height: Option<u32>,
        autoplay: Option<bool>,
        loop_playback: Option<bool>,
    },
    #[serde(rename = "widget", rename_all = "camelCase")]
    Widget {
        widget_id: String,
        title: Option<String>,
        source: Option<String>,
        /// The object the widget script reads as its props.
        #[cfg_attr(feature = "ts-gen", ts(optional, type = "Record<string, unknown>"))]
        props: Option<serde_json::Map<String, serde_json::Value>>,
        state_key: Option<String>,
        height: Option<u32>,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "op", rename_all = "camelCase")]
pub enum DocMutationOp {
    #[serde(rename = "insertBlock", rename_all = "camelCase")]
    InsertBlock {
        block: DocBlock,
        parent_id: Option<String>,
        after_block_id: Option<String>,
    },
    #[serde(rename = "updateBlock", rename_all = "camelCase")]
    UpdateBlock { block: DocBlock },
    #[serde(rename = "moveBlock", rename_all = "camelCase")]
    MoveBlock {
        block_id: String,
        parent_id: Option<String>,
        after_block_id: Option<String>,
    },
    #[serde(rename = "deleteBlock", rename_all = "camelCase")]
    DeleteBlock { block_id: String },
    #[serde(rename = "textDiff", rename_all = "camelCase")]
    TextDiff {
        block_id: String,
        offset: u32,
        delete_count: u32,
        insert: String,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteDocApplyOpsRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub ops: Vec<DocMutationOp>,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

impl BlockKind {
    /// Returns the primary editable text field for single-text [`BlockKind`]s.
    pub fn primary_text(&self) -> Option<&str> {
        match self {
            Self::Prose { text }
            | Self::Heading { text, .. }
            | Self::Bulleted { text }
            | Self::Numbered { text }
            | Self::Todo { text, .. }
            | Self::Quote { text, .. }
            | Self::Callout { text, .. }
            | Self::Toggle { title: text } => Some(text.as_str()),
            Self::Code { code, .. } => Some(code.as_str()),
            Self::Math { expression, .. } => Some(expression.as_str()),
            Self::Diagram { source, .. } => Some(source.as_str()),
            Self::Kpi { .. }
            | Self::Chart { .. }
            | Self::Compare { .. }
            | Self::Media { .. }
            | Self::Preview { .. }
            | Self::BaseEmbed { .. }
            | Self::IssueCard { .. }
            | Self::IssueList { .. }
            | Self::Columns
            | Self::Column { .. }
            | Self::PageBreak { .. }
            | Self::Divider
            | Self::Table { .. }
            | Self::Bookmark { .. }
            | Self::Toc { .. }
            | Self::SvgArtifact { .. }
            | Self::Embed { .. }
            | Self::MotionScene { .. }
            | Self::Widget { .. } => None,
        }
    }

    /// The JSON field that holds a block's primary text (see [`BlockKind::primary_text`]), which collaborative storage keeps as
    /// a `LoroText` instead of a plain attribute.
    pub fn primary_text_key(&self) -> Option<&'static str> {
        self.primary_text()?;
        Some(match self {
            Self::Toggle { .. } => "title",
            Self::Code { .. } => "code",
            Self::Math { .. } => "expression",
            Self::Diagram { .. } => "source",
            _ => "text",
        })
    }

    /// [`BlockKind::primary_text_key`] for a block's wire `type` name, for rebuilding a block from stored attributes.
    pub fn primary_text_key_for_type(block_type: &str) -> Option<&'static str> {
        match block_type {
            "prose" | "heading" | "bulleted" | "numbered" | "todo" | "quote" | "callout" => Some("text"),
            "toggle" => Some("title"),
            "code" => Some("code"),
            "math" => Some("expression"),
            "diagram" => Some("source"),
            _ => None,
        }
    }

    /// Returns a mutable reference to the primary editable text field for single-text [`BlockKind`]s.
    pub fn primary_text_mut(&mut self) -> Option<&mut String> {
        match self {
            Self::Prose { text }
            | Self::Heading { text, .. }
            | Self::Bulleted { text }
            | Self::Numbered { text }
            | Self::Todo { text, .. }
            | Self::Quote { text, .. }
            | Self::Callout { text, .. }
            | Self::Toggle { title: text } => Some(text),
            Self::Code { code, .. } => Some(code),
            Self::Math { expression, .. } => Some(expression),
            Self::Diagram { source, .. } => Some(source),
            Self::Kpi { .. }
            | Self::Chart { .. }
            | Self::Compare { .. }
            | Self::Media { .. }
            | Self::Preview { .. }
            | Self::BaseEmbed { .. }
            | Self::IssueCard { .. }
            | Self::IssueList { .. }
            | Self::Columns
            | Self::Column { .. }
            | Self::PageBreak { .. }
            | Self::Divider
            | Self::Table { .. }
            | Self::Bookmark { .. }
            | Self::Toc { .. }
            | Self::SvgArtifact { .. }
            | Self::Embed { .. }
            | Self::MotionScene { .. }
            | Self::Widget { .. } => None,
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DocBlock {
    pub id: String,
    #[serde(flatten)]
    pub kind: BlockKind,
    /// Hides `children` in the editor; any block may carry it.
    pub collapsed: Option<bool>,
    /// The only nesting in a doc: list sub-items, toggle bodies, columns and column content all live here.
    pub children: Option<Vec<DocBlock>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DocView {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub title: String,
    pub blocks: Vec<DocBlock>,
    pub slide_count: u32,
    pub word_count: u32,
    pub extracted_links: Vec<NoteLinkRef>,
    pub annotation_summary: Option<MediaAnnotationSummary>,
    /// The opening H1 that repeats the note's title almost word for word; the page draws it as one quiet line.
    pub title_echo_block_id: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteDocViewRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteDocAppendBlockRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub block: DocBlock,
    pub after_block_id: Option<String>,
    pub origin: Option<String>,
}

// ============================================================================
// Multi-Agent Collaborative Whiteboard Canvas (#367)
// ============================================================================

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum CanvasFramePlacement {
        #[default]
        Auto => "auto",
        RightOf => "rightOf",
        Below => "below",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum CanvasFlowDirection {
        #[default]
        Lr => "lr",
        Tb => "tb",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum CanvasStickyCategory {
        #[default]
        Topic => "topic",
        Decision => "decision",
        Risk => "risk",
        Todo => "todo",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum WhiteboardMeetingTemplateId {
        #[default]
        Architecture => "architecture",
        Kickoff => "kickoff",
        Brainstorm => "brainstorm",
        Retro => "retro",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum WhiteboardTemplateMode {
        #[default]
        Apply => "apply",
        Organize => "organize",
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct CanvasRect {
    pub x: JsNumber,
    pub y: JsNumber,
    pub w: JsNumber,
    pub h: JsNumber,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct CanvasAgentPresence {
    pub id: Option<String>,
    pub name: Option<String>,
    pub avatar: Option<String>,
    pub color: Option<String>,
    pub status: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasAllocateFrameRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub title: String,
    pub frame_id: Option<String>,
    pub width: Option<JsNumber>,
    pub height: Option<JsNumber>,
    pub fill: Option<String>,
    pub placement: Option<CanvasFramePlacement>,
    pub near_element_id: Option<String>,
    pub agent: Option<CanvasAgentPresence>,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasFrameResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    pub frame_id: String,
    pub title: String,
    pub bounds: CanvasRect,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct CanvasFlowNodeInput {
    pub id: String,
    pub title: String,
    pub body: Option<String>,
    pub badge: Option<String>,
    pub shape: Option<String>,
    pub fill: Option<String>,
    pub w: Option<JsNumber>,
    pub h: Option<JsNumber>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct CanvasFlowEdgeInput {
    pub id: Option<String>,
    pub from: String,
    pub to: String,
    pub label: Option<String>,
    pub style: Option<String>,
    pub curve: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasDrawFlowchartRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub frame_id: Option<String>,
    pub frame_title: Option<String>,
    pub frame_fill: Option<String>,
    pub direction: Option<CanvasFlowDirection>,
    pub nodes: Vec<CanvasFlowNodeInput>,
    #[serde(default)]
    pub edges: Vec<CanvasFlowEdgeInput>,
    pub agent: Option<CanvasAgentPresence>,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasAddStickyRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub category: CanvasStickyCategory,
    pub title: String,
    pub body: Option<String>,
    pub sticky_id: Option<String>,
    pub frame_id: Option<String>,
    pub near_element_id: Option<String>,
    pub x: Option<JsNumber>,
    pub y: Option<JsNumber>,
    pub w: Option<JsNumber>,
    pub h: Option<JsNumber>,
    pub agent: Option<CanvasAgentPresence>,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasPinImageRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub uri: String,
    pub attachment_id: Option<String>,
    pub alt: Option<String>,
    pub element_id: Option<String>,
    pub frame_id: Option<String>,
    pub near_element_id: Option<String>,
    pub x: Option<JsNumber>,
    pub y: Option<JsNumber>,
    pub w: Option<JsNumber>,
    pub h: Option<JsNumber>,
    pub agent: Option<CanvasAgentPresence>,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasMutationResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    pub frame_id: Option<String>,
    pub created_ids: Vec<String>,
    pub bounds: CanvasRect,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasMeetingWrapUpRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub doc_title: Option<String>,
    pub create_issues: Option<bool>,
    pub repo: Option<String>,
    pub channel: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasWrapUpIssue {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub id: IssueId,
    pub number: i64,
    pub title: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasMeetingWrapUpResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub doc_id: NoteId,
    pub doc_title: String,
    pub created_issues: Vec<NoteCanvasWrapUpIssue>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasApplyTemplateRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub template: WhiteboardMeetingTemplateId,
    pub mode: Option<WhiteboardTemplateMode>,
    pub agent: Option<CanvasAgentPresence>,
    pub origin: Option<String>,
    pub summary: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct NoteCanvasApplyTemplateResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub seq: i64,
    pub template: WhiteboardMeetingTemplateId,
    pub mode: WhiteboardTemplateMode,
    pub frame_ids: Vec<String>,
    pub created_ids: Vec<String>,
    pub moved_ids: Vec<String>,
    pub bounds: CanvasRect,
}

// ============================================================================
// Multi-Dimensional Database Base (#32, #38, #40)
// ============================================================================

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseColumnKind {
        Text => "text",
        Number => "number",
        Select => "select",
        MultiSelect => "multiSelect",
        Date => "date",
        Checkbox => "checkbox",
        Media => "media",
        IssueRef => "issueRef",
        AgentRef => "agentRef",
        AgentAction => "agentAction",
        NoteRef => "noteRef",
        Formula => "formula",
        Rating => "rating",
        Progress => "progress",
        Url => "url",
        /// Before/after screenshot pairs, grouped by theme or viewport (`BaseCellValue::Compare`).
        Compare => "compare",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseViewKind {
        #[default]
        Table => "table",
        Board => "board",
        Gallery => "gallery",
        Timeline => "timeline",
    }
}

crate::wire_enum! {
    /// How tall a table view's rows are; every device showing the view uses the same.
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseRowDensity {
        Compact => "compact",
        #[default]
        Default => "default",
        Comfortable => "comfortable",
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseSummaryOp {
        Count => "count",
        CountEmpty => "countEmpty",
        CountFilled => "countFilled",
        PercentFilled => "percentFilled",
        Unique => "unique",
        Sum => "sum",
        Avg => "avg",
        Min => "min",
        Max => "max",
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseFilterOp {
        Eq => "eq",
        Neq => "neq",
        Contains => "contains",
        NotContains => "notContains",
        StartsWith => "startsWith",
        Gt => "gt",
        Gte => "gte",
        Lt => "lt",
        Lte => "lte",
        IsAnyOf => "isAnyOf",
        IsNoneOf => "isNoneOf",
        Before => "before",
        After => "after",
        IsBetween => "isBetween",
        NotEmpty => "notEmpty",
        Empty => "empty",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseFilterConjunction {
        #[default]
        And => "and",
        Or => "or",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseSelectOption {
    pub value: String,
    pub label: Option<String>,
    pub color: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseAgentColumnConfig {
    pub agent_id: Option<String>,
    pub prompt_template: String,
    pub target_column_id: Option<String>,
    pub spawn_issue_repo: Option<String>,
}

/// What joins the two days of a date range written as text (`2026-01-01 -> 2026-01-05`): the one list the server's
/// validation, its timeline and the page's date cells all split on.
pub const BASE_DATE_RANGE_SEPARATORS: [&str; 2] = ["->", ".."];

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseColumnConstraints {
    pub required: Option<bool>,
    pub unique: Option<bool>,
    pub strict_options: Option<bool>,
    pub allow_create_option: Option<bool>,
    pub max_selected: Option<u32>,
    pub min: Option<JsNumber>,
    pub max: Option<JsNumber>,
    pub precision: Option<u32>,
    pub min_len: Option<u32>,
    pub max_len: Option<u32>,
    pub pattern: Option<String>,
    pub include_time: Option<bool>,
    pub is_range: Option<bool>,
    pub min_date: Option<String>,
    pub max_date: Option<String>,
    pub allowed_repo: Option<String>,
    pub allowed_note_types: Option<Vec<NoteType>>,
    pub rating_max: Option<u8>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseColumn {
    pub id: String,
    pub name: String,
    pub kind: BaseColumnKind,
    pub options: Option<Vec<BaseSelectOption>>,
    pub agent_config: Option<BaseAgentColumnConfig>,
    pub formula: Option<String>,
    pub width: Option<u32>,
    pub is_primary: Option<bool>,
    pub description: Option<String>,
    pub default_value: Option<BaseCellValue>,
    pub constraints: Option<BaseColumnConstraints>,
    pub frozen: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "_tag")]
pub enum BaseCellValue {
    #[serde(rename = "text", rename_all = "camelCase")]
    Text { value: String },
    #[serde(rename = "number", rename_all = "camelCase")]
    Number { value: JsNumber },
    #[serde(rename = "bool", rename_all = "camelCase")]
    Bool { value: bool },
    #[serde(rename = "strings", rename_all = "camelCase")]
    Strings { items: Vec<String> },
    #[serde(rename = "progress", rename_all = "camelCase")]
    Progress { current: JsNumber, total: Option<JsNumber> },
    #[serde(rename = "dateRange", rename_all = "camelCase")]
    DateRange { start: String, end: Option<String> },
    #[serde(rename = "issueRef", rename_all = "camelCase")]
    IssueRef {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
        issue_id: IssueId,
    },
    #[serde(rename = "noteRef", rename_all = "camelCase")]
    NoteRef {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
        note_id: NoteId,
    },
    #[serde(rename = "agentRef", rename_all = "camelCase")]
    AgentRef { agent_id: String },
    #[serde(rename = "agentRun", rename_all = "camelCase")]
    AgentRun {
        status: String,
        summary: Option<String>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
        session_id: Option<SessionId>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::IssueId>"))]
        spawned_issue_id: Option<IssueId>,
        updated_at: i64,
    },
    #[serde(rename = "compare", rename_all = "camelCase")]
    Compare { shots: Vec<ComparePair> },
}

/// One before/after pair in a `compare` cell, with the same asset and annotation fields as the `compare` doc block:
/// an asset is a note-relative `asset/...` path or an `/api/v1/attachment/...` URL.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ComparePair {
    /// The group the pair belongs to, such as a theme or a viewport (浅色, 深色, 窄屏).
    pub label: String,
    pub before: Option<String>,
    pub after: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<MediaAnnotation>>", optional))]
    pub annotations: Vec<MediaAnnotation>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseRow {
    pub id: String,
    pub cells: BTreeMap<String, BaseCellValue>,
    #[serde(default, alias = "pageNoteId")]
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub annotation_ref: Option<BaseAnnotationRef>,
    pub created_at: i64,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseFilterRule {
    pub column_id: String,
    pub op: BaseFilterOp,
    pub value: Option<String>,
    pub values: Option<Vec<String>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseFilterGroup {
    pub conjunction: BaseFilterConjunction,
    pub rules: Vec<BaseFilterRule>,
    pub groups: Option<Vec<BaseFilterGroup>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseSortRule {
    pub column_id: String,
    pub desc: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseSummaryConfig {
    pub column_id: String,
    pub op: BaseSummaryOp,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseDecoration {
    pub cover_asset: Option<String>,
    pub cover_focal_y: Option<JsNumber>,
    pub icon: Option<String>,
    pub accent: Option<String>,
    pub subtitle: Option<String>,
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseGalleryAspectRatio {
        Portrait2x3 => "2:3",
        Landscape16x9 => "16:9",
        Square1x1 => "1:1",
        #[default]
        Auto => "auto",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseGalleryFit {
        #[default]
        Cover => "cover",
        Contain => "contain",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseGalleryCardSize {
        Sm => "sm",
        #[default]
        Md => "md",
        Lg => "lg",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseGalleryConfig {
    pub cover_column_id: Option<String>,
    pub aspect_ratio: Option<BaseGalleryAspectRatio>,
    pub fit: Option<BaseGalleryFit>,
    pub card_size: Option<BaseGalleryCardSize>,
    pub visible_columns: Option<Vec<String>>,
    pub show_subtitle: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseViewConfig {
    pub id: String,
    pub name: String,
    pub kind: BaseViewKind,
    pub group_by: Option<String>,
    pub hidden_columns: Option<Vec<String>>,
    pub column_order: Option<Vec<String>>,
    pub hide_empty_groups: Option<bool>,
    pub filters: Option<Vec<BaseFilterRule>>,
    pub filter_group: Option<BaseFilterGroup>,
    pub sorts: Option<Vec<BaseSortRule>>,
    pub summaries: Option<Vec<BaseSummaryConfig>>,
    pub gallery: Option<BaseGalleryConfig>,
    pub decoration: Option<BaseDecoration>,
    /// Table rows' height; absent is `default`.
    pub row_density: Option<BaseRowDensity>,
    /// Board and gallery cards draw fields with no value too; absent hides them.
    pub show_empty_fields: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseSheet {
    pub id: String,
    pub name: String,
    pub columns: Vec<BaseColumn>,
    pub rows: Vec<BaseRow>,
    pub views: Vec<BaseViewConfig>,
    pub decoration: Option<BaseDecoration>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseSheetMeta {
    pub id: String,
    pub name: String,
    pub row_count: u32,
}

/// A tick on a timeline's scale: a short UTC date at `leftPct` of its width.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct BaseTimelineTick {
    pub key: String,
    pub label: String,
    pub left_pct: f64,
}

/// A row's bar on a timeline: its days (a row without a date starts the day it was made) and where it sits.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct BaseTimelineBar {
    pub row_id: String,
    pub start_ms: i64,
    pub end_ms: i64,
    pub left_pct: f64,
    pub width_pct: f64,
}

/// A timeline at one scale: the date column it reads, its window, ticks and one bar per row in row order.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseTimelineSpan {
    pub date_column_id: Option<String>,
    pub min_ms: i64,
    pub max_ms: i64,
    pub ticks: Vec<BaseTimelineTick>,
    pub bars: Vec<BaseTimelineBar>,
}

/// A timeline view's projection at both scales, so switching between them asks nothing of the server.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct BaseTimeline {
    pub week: BaseTimelineSpan,
    pub month: BaseTimelineSpan,
}

/// A date cell's days as a date picker reads them: a text range splits at the first `BASE_DATE_RANGE_SEPARATORS` it
/// holds; a side that is not `YYYY-MM-DD` is left out.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseDateBounds {
    pub is_range: bool,
    pub start: Option<String>,
    pub end: Option<String>,
}

/// The stars a rating column accepts, `min..=max`.
#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct BaseRatingRange {
    pub min: JsNumber,
    pub max: JsNumber,
}

/// One lane of a grouped view. A row dropped on the lane takes `cell` in the group column; an `uncategorized` lane
/// (no value) clears that cell instead; a lane with neither (a group column of a kind that cannot be set by
/// dragging) is not a drop target.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseGroupSnapshot {
    pub key: String,
    /// The option's label; empty for the `uncategorized` lane, which the UI words in its own language.
    pub label: String,
    pub row_ids: Vec<String>,
    pub count: u32,
    pub cell: Option<BaseCellValue>,
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<bool>", optional))]
    pub uncategorized: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseSummaryResult {
    pub column_id: String,
    pub op: BaseSummaryOp,
    pub value: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseViewRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub sheet_id: Option<String>,
    pub view_id: Option<String>,
    /// Keeps the rows whose shown cells contain every word of it, ignoring case; groups and summaries count only them.
    pub query: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseViewSnapshot {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub sheets: Vec<BaseSheetMeta>,
    pub active_sheet_id: String,
    pub active_view_id: String,
    pub active_view_kind: BaseViewKind,
    pub active_view: BaseViewConfig,
    pub views: Vec<BaseViewConfig>,
    pub decoration: Option<BaseDecoration>,
    /// The view's shown columns, hidden ones left out and in the view's order: draw them as they come.
    pub columns: Vec<BaseColumn>,
    /// The sheet's title column (`primary_column`), which names a row even when the view hides it.
    pub primary_column_id: Option<String>,
    pub rows: Vec<BaseRow>,
    /// The column the lanes in `groups` are drawn from: the view's `groupBy`, or for a board without one, its first
    /// select column, else its first agent column. Absent when the view has no lanes.
    pub group_column_id: Option<String>,
    pub groups: Vec<BaseGroupSnapshot>,
    pub summaries: Vec<BaseSummaryResult>,
    pub total_rows: u32,
    /// Present for a timeline view: its rows laid out on the first date column it shows.
    pub timeline: Option<BaseTimeline>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseUpsertRowRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub sheet_id: Option<String>,
    pub row_id: Option<String>,
    /// Cells to set; the row's other cells stay as they are.
    pub cells: BTreeMap<String, BaseCellValue>,
    /// Columns whose cells to remove, leaving them empty; applied after `cells`.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<String>>", optional))]
    pub clear_cells: Vec<String>,
    pub origin: Option<String>,
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseTemplateKind {
        #[default]
        Blank => "blank",
        BookShelf => "book_shelf",
        GameLibrary => "game_library",
        /// The issue acceptance table: standards, how each is verified, results and evidence.
        Acceptance => "acceptance",
        /// The acceptance table plus before/after compare shots, module, severity and turning findings into issues.
        UiReview => "ui_review",
        Watchlist => "watchlist",
    }
}

crate::wire_enum! {
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum BaseMutateOp {
        #[default]
        Add => "add",
        Update => "update",
        Delete => "delete",
        Reorder => "reorder",
        Upsert => "upsert",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseCreateRequest {
    pub title: String,
    pub template: Option<BaseTemplateKind>,
    pub decoration: Option<BaseDecoration>,
    pub sheets: Option<Vec<BaseSheet>>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub parent_id: Option<NoteId>,
    pub in_tree: Option<bool>,
    pub channel: Option<String>,
    pub issue: Option<String>,
    pub announce: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseCreateResult {
    pub note: Note,
    pub snapshot: BaseViewSnapshot,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseColumnMutateRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub sheet_id: Option<String>,
    pub op: BaseMutateOp,
    pub column: Option<BaseColumn>,
    pub column_id: Option<String>,
    pub column_ids: Option<Vec<String>>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseViewMutateRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub sheet_id: Option<String>,
    pub op: BaseMutateOp,
    pub view: Option<BaseViewConfig>,
    pub view_id: Option<String>,
    pub sheet_decoration: Option<BaseDecoration>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseRowMutateItem {
    pub row_id: Option<String>,
    pub cells: BTreeMap<String, BaseCellValue>,
    pub doc_blocks: Option<Vec<DocBlock>>,
    pub cover_asset_path: Option<String>,
    pub cover_column_id: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseRowMutateRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub sheet_id: Option<String>,
    pub op: BaseMutateOp,
    pub rows: Option<Vec<BaseRowMutateItem>>,
    pub row_ids: Option<Vec<String>>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseRunAgentColumnRequest {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub id: NoteId,
    pub sheet_id: Option<String>,
    pub column_id: String,
    pub row_ids: Option<Vec<String>>,
    pub origin: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BaseRunAgentColumnResult {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub note_id: NoteId,
    pub sheet_id: String,
    pub column_id: String,
    pub executed: u32,
    pub updated_row_ids: Vec<String>,
    pub spawned_issue_ids: Vec<String>,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "note";
    types: [NoteType,
    NoteTypeSpec,
    NoteFileEncoding,
    NoteCard,
    NoteVersion,
    NoteCover,
    NoteCoverSetRequest,
    NoteAssetImportRequest,
    NoteAssetImportResult,
    NoteExportPreset,
    NoteExportHtmlRequest,
    NoteExportHtmlResult,
    NotePreviewOutlineItem,
    NotePreviewSwatch,
    NotePreviewKpi,
    NotePreviewMinimapShape,
    NotePreview,
    Note,
    NoteFileMeta,
    NoteFileListRequest,
    NoteFileListResult,
    NoteFileGetRequest,
    NoteFileContent,
    NoteFileWriteItem,
    NoteFileWriteRequest,
    NoteFileWriteResult,
    NoteFileDeleteRequest,
    NoteFileDeleteResult,
    NoteTypeInfo,
    NoteTypeReadRequest,
    NoteTypeGuide,
    NoteViewContext,
    NoteRequest,
    NoteVersionRequest,
    NoteUpdateRequest,
    NoteListRequest,
    NoteReadRequest,
    NoteContent,
    NoteGetInput,
    NoteDeleteInput,
    NoteFollowPayload,
    NoteEvent,
    SuggestionStatus,
    SuggestionChange,
    Suggestion,
    SuggestionCreate,
    SuggestionEventKind,
    SuggestionEvent,
    NoteSuggestionListInput,
    NoteSuggestionCreateInput,
    NoteSuggestionAcceptInput,
    NoteSuggestionFollowPayload,
    NotePresenceKind,
    ViewportRect,
    NotePresence,
    NotePresenceUpdateRequest,
    NotePresenceFollowRequest,
    NotePresenceEvent,
    NoteHistoryEntry,
    NoteHistoryListRequest,
    NoteHistoryPreviewRequest,
    NoteHistoryPreviewResult,
    NoteHistoryRestoreRequest,
    NoteHistoryForkRequest,
    NoteHistoryUndoOriginRequest,
    NoteHistoryCompactRequest,
    NoteCollabExportRequest,
    NoteCollabExportResult,
    NoteCollabImportRequest,
    NoteCollabImportResult,
    EntityKind,
    RelationKind,
    LinkOrigin,
    EntityRef,
    NoteLinkRef,
    WikiSegment,
    NoteTreeMoveRequest,
    EntityLink,
    EntityLinkListRequest,
    EntityLinkListResult,
    EntityLinkUpsertRequest,
    EntityLinkDeleteRequest,
    MediaAnnotationKind,
    MediaAnnotationSeverity,
    MediaAnnotationStatus,
    MediaAnnotationSide,
    MediaAnnotationRect,
    MediaAnnotationPoint,
    MediaAnnotation,
    MediaAnnotationSummary,
    BaseAnnotationRef,
    ReviewSyncDirection,
    NoteAnnotationUpsertRequest,
    NoteAnnotationDeleteRequest,
    NoteAnnotationMutationResult,
    NoteReviewSyncRequest,
    NoteReviewSyncResult,
    CalloutTone,
    KpiTone,
    ChartKind,
    ColumnAlign,
    MediaKind,
    DocKpiItem,
    DocChartSeries,
    SvgArtifactStep,
    SvgNodeAnnotation,
    EmbedKind,
    EmbedDisplayMode,
    EmbedMeta,
    NoteEmbedUnfurlRequest,
    BlockKind,
    DocBlock,
    DocView,
    DocMutationOp,
    NoteDocViewRequest,
    NoteDocAppendBlockRequest,
    NoteDocApplyOpsRequest,
    CanvasFramePlacement,
    CanvasFlowDirection,
    CanvasStickyCategory,
    WhiteboardMeetingTemplateId,
    WhiteboardTemplateMode,
    CanvasRect,
    CanvasAgentPresence,
    NoteCanvasAllocateFrameRequest,
    NoteCanvasFrameResult,
    CanvasFlowNodeInput,
    CanvasFlowEdgeInput,
    NoteCanvasDrawFlowchartRequest,
    NoteCanvasAddStickyRequest,
    NoteCanvasPinImageRequest,
    NoteCanvasMutationResult,
    NoteCanvasMeetingWrapUpRequest,
    NoteCanvasWrapUpIssue,
    NoteCanvasMeetingWrapUpResult,
    NoteCanvasApplyTemplateRequest,
    NoteCanvasApplyTemplateResult,
    BaseColumnKind,
    BaseViewKind,
    BaseRowDensity,
    BaseSummaryOp,
    BaseFilterOp,
    BaseFilterConjunction,
    BaseSelectOption,
    BaseAgentColumnConfig,
    BaseColumnConstraints,
    BaseColumn,
    BaseCellValue,
    ComparePair,
    BaseRow,
    BaseFilterRule,
    BaseFilterGroup,
    BaseSortRule,
    BaseSummaryConfig,
    BaseDecoration,
    BaseGalleryAspectRatio,
    BaseGalleryFit,
    BaseGalleryCardSize,
    BaseGalleryConfig,
    BaseViewConfig,
    BaseSheet,
    BaseSheetMeta,
    BaseTimelineTick,
    BaseTimelineBar,
    BaseTimelineSpan,
    BaseTimeline,
    BaseDateBounds,
    BaseRatingRange,
    BaseGroupSnapshot,
    BaseSummaryResult,
    BaseViewRequest,
    BaseViewSnapshot,
    BaseUpsertRowRequest,
    BaseTemplateKind,
    BaseMutateOp,
    BaseCreateRequest,
    BaseCreateResult,
    BaseColumnMutateRequest,
    BaseViewMutateRequest,
    BaseRowMutateItem,
    BaseRowMutateRequest,
    BaseRunAgentColumnRequest,
    BaseRunAgentColumnResult];
    aliases: [];
}
