#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

/// A file kept by the farm: id is the sha256 of its bytes, served at attachmentPath. A message says it as an attachment,
/// a media job's result is one, a library item is one with where it came from.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Attachment {
    pub id: String,
    pub name: String,
    /// A media type: image/png, application/pdf…
    pub r#type: String,
    pub size: i64,
    /// Pixel width when the attachment is a decoded image.
    pub width: Option<u32>,
    /// Pixel height when the attachment is a decoded image.
    pub height: Option<u32>,
}

/// At most attachmentMax bytes, as base64.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AttachmentUpload {
    pub name: String,
    pub r#type: String,
    pub data: String,
}

/// Local regular file imported directly into CAS without base64 framing (`Caller::User` only).
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AttachmentImportPathInput {
    pub path: String,
    pub name: Option<String>,
    pub mime: Option<String>,
}

/// The attachment's id (the sha256 of its bytes).
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct AttachmentFileInput {
    pub id: String,
}

/// Where a kept attachment's bytes are on this machine, and its media type:
/// the views show it from the path; the HTTP adapter serves it.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct AttachmentFile {
    /// Absolute.
    pub path: String,
    pub r#type: String,
    pub name: String,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "attachment";
    types: [Attachment,
    AttachmentUpload,
    AttachmentImportPathInput,
    AttachmentFileInput,
    AttachmentFile];
    aliases: [];
}
