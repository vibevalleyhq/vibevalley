//! Unified directory-backed note domain helpers (`<storage>/note/<id>/`):
//! canonical 4-type layouts, safe relative paths, manifest validation,
//! wikilink extraction, starter directories, lightweight content previews,
//! and strict-CSP presence highlight helpers.

pub mod acceptance;
pub mod annotation;
pub mod base;
pub mod canvas;
pub mod collab;
pub mod doc;
pub mod doc_ops;
pub mod edit_rules;
pub mod embed;
#[cfg(feature = "manager")]
pub mod host;
pub mod manifest;
pub mod media;
pub use vibevalley_core::links;
pub mod path;
pub mod preview;
pub mod review;
#[cfg(feature = "manager")]
pub mod service;
pub mod starter;
#[cfg(feature = "manager")]
pub mod storage;
pub mod store_types;
#[cfg(feature = "manager")]
pub mod unfurl;

pub use annotation::{
    AnnotationError, DocAnnotationEntry, collect_doc_annotations, delete_annotation_in_list, delete_doc_block_annotation, delete_media_doc_annotation,
    doc_annotation_summary, extract_annotation_links, extract_media_doc_annotations, find_first_base_embed, mutate_doc_annotation_by_id, normalize_annotation,
    normalize_point, normalize_rect, summarize_annotations, upsert_annotation_in_list, upsert_doc_block_annotation, upsert_media_doc_annotation,
};
pub use links::{dedup_links, extract_markdown_links, wikilink_segments};
pub use manifest::{
    MANIFEST_SCHEMA_VERSION, ManifestError, NoteManifest, NoteTypeSpec, TITLE_MAX_LEN, all_type_specs, default_manifest, format_directory_summary,
    parse_manifest, serialize_manifest, title_problem, type_spec, validate_manifest,
};
pub use media::{
    MEDIA_FILE_PATH, MEDIA_SCHEMA_VERSION, MediaDocError, MediaDocument, MediaDocumentItem, collect_media_annotations, extract_media_links,
    parse_media_document, serialize_media_document,
};
pub use path::{
    ASSET_DIR, ASSET_FILE_MAX_BYTES, FILE_MAX_COUNT, MANIFEST_FILE, NoteJsonError, NotePathError, NotePathZone, PATH_MAX_LEN, STRUCTURE_DIR,
    STRUCTURE_FILE_MAX_BYTES, apply_json_merge_patch, canonical_json, infer_encoding, infer_mime, is_text_mime, validate_deletable_path, validate_note_path,
    validate_prefix,
};
pub use preview::{extract_note_preview, preview_frame_asset, set_preview_frame_path, summary_from_note_preview};
pub use starter::{StarterDirectory, StarterFile, starter_directory, starter_files_for_type};
