//! Typed Rust domain codec for `NoteType::Media` (`structure/media.json`),
//! bringing Media notes to Rust-SSOT parity with Doc, Base, and Canvas.

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::Value;
use v_core::core::fault::{ErrorClass, Reportable};
use vibevalley_protocol::{MediaAnnotation, NoteLinkRef};

use crate::links::{dedup_links, extract_markdown_links};

pub const MEDIA_SCHEMA_VERSION: u32 = 1;
pub const MEDIA_FILE_PATH: &str = "structure/media.json";

fn default_version() -> u32 {
    MEDIA_SCHEMA_VERSION
}

fn default_media_kind() -> String {
    "audio".to_owned()
}

/// One media storyboard/gallery/transcript item inside `structure/media.json`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct MediaDocumentItem {
    #[serde(default)]
    pub id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub kind: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub src: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub title: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub caption: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub duration_sec: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub poster_asset: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub annotations: Vec<MediaAnnotation>,
    #[serde(flatten)]
    pub extra: BTreeMap<String, Value>,
}

/// Canonical `structure/media.json` document schema for `NoteType::Media`.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct MediaDocument {
    #[serde(default = "default_version")]
    pub version: u32,
    #[serde(default)]
    pub title: String,
    #[serde(default = "default_media_kind")]
    pub media_kind: String,
    #[serde(default)]
    pub caption: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub duration_sec: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub poster_asset: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub items: Vec<MediaDocumentItem>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub annotations: Vec<MediaAnnotation>,
    #[serde(flatten)]
    pub extra: BTreeMap<String, Value>,
}

impl Default for MediaDocument {
    fn default() -> Self {
        Self {
            version: MEDIA_SCHEMA_VERSION,
            title: String::new(),
            media_kind: default_media_kind(),
            caption: String::new(),
            duration_sec: None,
            poster_asset: None,
            items: Vec::new(),
            annotations: Vec::new(),
            extra: BTreeMap::new(),
        }
    }
}

/// Codec error for `structure/media.json`.
#[derive(Debug, thiserror::Error)]
pub enum MediaDocError {
    #[error("invalid media.json: {0}")]
    InvalidJson(#[source] serde_json::Error),
    #[error("serialize media.json failed: {0}")]
    Serialize(#[source] serde_json::Error),
}

impl Reportable for MediaDocError {
    fn error_class(&self) -> ErrorClass {
        match self {
            Self::InvalidJson(_) => ErrorClass::InvalidInput,
            Self::Serialize(_) => ErrorClass::Internal,
        }
    }
}

/// Parses `structure/media.json` into a strongly-typed [`MediaDocument`].
pub fn parse_media_document(raw: &str) -> Result<MediaDocument, MediaDocError> {
    let mut doc: MediaDocument = serde_json::from_str(raw).map_err(MediaDocError::InvalidJson)?;
    if doc.media_kind.trim().is_empty() {
        doc.media_kind = default_media_kind();
    }
    Ok(doc)
}

/// Serializes a [`MediaDocument`] to canonical pretty-printed JSON with trailing newline.
pub fn serialize_media_document(doc: &MediaDocument) -> Result<String, MediaDocError> {
    let mut encoded = serde_json::to_string_pretty(doc).map_err(MediaDocError::Serialize)?;
    encoded.push('\n');
    Ok(encoded)
}

/// Collects all root and per-item [`MediaAnnotation`] entries from a parsed [`MediaDocument`].
pub fn collect_media_annotations(doc: &MediaDocument) -> Vec<MediaAnnotation> {
    let mut out = doc.annotations.clone();
    for item in &doc.items {
        out.extend(item.annotations.iter().cloned());
    }
    out
}

/// Extracts typed wikilinks and `#NN` issue references from a [`MediaDocument`]'s text fields
/// (avoiding false positives from raw JSON keys/syntax).
pub fn extract_media_links(doc: &MediaDocument) -> Vec<NoteLinkRef> {
    let mut out = Vec::new();
    out.extend(extract_markdown_links(&doc.title));
    out.extend(extract_markdown_links(&doc.caption));
    for item in &doc.items {
        if let Some(title) = &item.title {
            out.extend(extract_markdown_links(title));
        }
        if let Some(caption) = &item.caption {
            out.extend(extract_markdown_links(caption));
        }
    }
    let anns = collect_media_annotations(doc);
    out.extend(crate::annotation::extract_annotation_links(&anns));
    dedup_links(out)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrips_media_document_and_extracts_typed_links() {
        let raw = r#"{
  "version": 1,
  "title": "Demo Reel #42",
  "mediaKind": "video",
  "caption": "Linked to [[note:note-abc]]",
  "durationSec": 12.5,
  "posterAsset": "asset/poster.png",
  "items": [
    {
      "id": "item-1",
      "kind": "image",
      "src": "asset/frame1.png",
      "caption": "Follow-up on #99"
    }
  ],
  "customField": true
}"#;
        let doc = parse_media_document(raw).unwrap();
        assert_eq!(doc.media_kind, "video");
        assert_eq!(doc.duration_sec, Some(12.5));
        assert_eq!(doc.poster_asset.as_deref(), Some("asset/poster.png"));
        assert_eq!(doc.items.len(), 1);
        assert_eq!(doc.extra.get("customField"), Some(&Value::Bool(true)));

        let links = extract_media_links(&doc);
        assert!(links.iter().any(|l| l.id == "42"));
        assert!(links.iter().any(|l| l.id == "99"));
        assert!(links.iter().any(|l| l.id == "note-abc"));

        let encoded = serialize_media_document(&doc).unwrap();
        let reparsed = parse_media_document(&encoded).unwrap();
        assert_eq!(reparsed, doc);
    }
}
