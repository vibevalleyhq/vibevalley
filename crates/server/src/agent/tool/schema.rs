//! Role-scoped `schemars::JsonSchema` parameter projections (orchestrator vs helper)
//! and `ReportQuestionSchema` (runtime-local untagged question union).
//! Canonical wire types derive `schemars::JsonSchema` directly in `vibevalley-protocol`.
#![allow(dead_code)]

use schemars::JsonSchema;
use vibevalley_protocol::{NoteFileWriteItem, NoteType};

#[derive(JsonSchema)]
#[serde(untagged)]
pub(super) enum ReportQuestionSchema {
    Text(String),
    Full { question: String, options: Option<Vec<String>> },
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct LibraryAddOrchSchema {
    pub url: String,
    pub name: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct LibraryAddHelperSchema {
    pub url: Option<String>,
    pub path: Option<String>,
    pub name: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MemorySearchHelperSchema {
    pub repo: Option<String>,
    pub text: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MemoryCreateOrchSchema {
    pub agent: String,
    pub repo: Option<String>,
    pub text: String,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MemoryCreateHelperSchema {
    pub repo: Option<String>,
    pub text: String,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteListHelperSchema {
    pub note_type: Option<NoteType>,
    pub channel: Option<String>,
    pub parent_id: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteCreateOrchSchema {
    pub title: String,
    pub note_type: NoteType,
    pub parent_id: Option<String>,
    pub sort_order: Option<i64>,
    pub markdown: Option<String>,
    pub content: Option<String>,
    pub files: Option<Vec<NoteFileWriteItem>>,
    pub announce: Option<bool>,
    pub note: Option<String>,
    pub channel: Option<String>,
    pub issue: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteCreateHelperSchema {
    pub title: String,
    pub note_type: NoteType,
    pub parent_id: Option<String>,
    pub sort_order: Option<i64>,
    pub markdown: Option<String>,
    pub content: Option<String>,
    pub file: Option<String>,
    pub files: Option<Vec<NoteFileWriteItem>>,
    pub announce: Option<bool>,
    pub note: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteVersionOrchSchema {
    pub id: String,
    pub content: Option<String>,
    pub note: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteVersionHelperSchema {
    pub id: String,
    pub content: Option<String>,
    pub file: Option<String>,
    pub note: Option<String>,
}
