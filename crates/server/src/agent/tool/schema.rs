//! `schemars::JsonSchema` mirrors for protocol request types that do not derive
//! `JsonSchema` directly, plus role-scoped parameter projections (orchestrator vs helper).
#![allow(dead_code)]

use schemars::JsonSchema;
use vibevalley_protocol::{EntityKind, JsNumber, MediaAnnotation, MediaImageFormat, NoteFileWriteItem, NoteType, RelationKind};

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum DeliverableSchema {
    Change,
    Branch,
    Answer,
    PullRequest,
}

#[derive(JsonSchema)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub(super) enum DeliveryReceiptSchema {
    #[serde(rename_all = "camelCase")]
    PullRequest {
        url: String,
        number: Option<i64>,
        branch: Option<String>,
        summary: Option<String>,
    },
    #[serde(rename_all = "camelCase")]
    Commit {
        sha: String,
        branch: Option<String>,
        summary: Option<String>,
    },
    #[serde(rename_all = "camelCase")]
    Note {
        note_id: String,
        title: Option<String>,
        summary: Option<String>,
    },
    #[serde(rename_all = "camelCase")]
    Answer { summary: String },
}

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum IssueRelationKindSchema {
    Duplicate,
    Related,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct IssueRelationSchema {
    pub kind: IssueRelationKindSchema,
    pub issue: String,
}

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum AcceptanceResultSchema {
    Pending,
    Pass,
    Fail,
    #[serde(rename = "na")]
    NotApplicable,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct ComparePairSchema {
    pub label: String,
    pub before: Option<String>,
    pub after: String,
    pub annotations: Option<Vec<MediaAnnotation>>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct AcceptanceCheckSchema {
    pub row: String,
    pub result: AcceptanceResultSchema,
    pub proof: String,
    pub compare: Option<Vec<ComparePairSchema>>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum IssueReportMemoryScopeSchema {
    Repo,
    All,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct IssueReportMemorySchema {
    pub text: String,
    pub scope: IssueReportMemoryScopeSchema,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct IssueAnswerSchema {
    pub conclusion: String,
    pub evidence: Vec<String>,
    pub unsure: Vec<String>,
    pub next: Vec<String>,
}

#[derive(JsonSchema)]
#[serde(untagged)]
pub(super) enum ReportQuestionSchema {
    Text(String),
    Full { question: String, options: Option<Vec<String>> },
}

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum MediaAudioFormatSchema {
    Wav,
    Mp3,
    Flac,
    Aac,
    Opus,
    Pcm,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MediaImageSchema {
    pub id: String,
    pub prompt: String,
    pub format: MediaImageFormat,
    pub width: i64,
    pub height: i64,
    pub seed: Option<i64>,
    pub steps: Option<i64>,
    pub guidance: Option<JsNumber>,
    pub negative_prompt: Option<String>,
    pub enhance: bool,
    pub watermark: bool,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MediaSpeechSchema {
    pub id: String,
    pub text: String,
    pub voice: String,
    pub format: MediaAudioFormatSchema,
    pub asynchronous: Option<bool>,
    pub streaming: Option<bool>,
    pub connection: String,
    pub revision: i64,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MediaSpeakerSchema {
    pub id: String,
    pub voice: String,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MediaSegmentSchema {
    pub speaker: String,
    pub text: String,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MediaSpeakersSchema {
    pub id: String,
    pub connection: String,
    pub revision: i64,
    pub speakers: Vec<MediaSpeakerSchema>,
    pub segments: Vec<MediaSegmentSchema>,
    pub format: MediaAudioFormatSchema,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct MediaVoiceDesignSchema {
    pub id: String,
    pub connection: String,
    pub revision: i64,
    pub text: String,
    pub instruction: String,
    pub format: MediaAudioFormatSchema,
}

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum LibraryOriginKindSchema {
    Generated,
    Uploaded,
    Fetched,
}

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum LibraryFileKindSchema {
    Image,
    Audio,
    Video,
    Other,
}

#[derive(JsonSchema)]
#[serde(rename_all = "snake_case")]
pub(super) enum LibrarySortSchema {
    Recent,
    Name,
    Size,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct LibraryListSchema {
    pub origin: Option<LibraryOriginKindSchema>,
    pub r#type: Option<LibraryFileKindSchema>,
    pub text: Option<String>,
    pub sort: Option<LibrarySortSchema>,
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

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EntityRefSchema {
    pub kind: EntityKind,
    pub id: String,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EntityLinkDeleteSchema {
    pub source: EntityRefSchema,
    pub kind: RelationKind,
    pub target: EntityRefSchema,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteFileListSchema {
    pub id: String,
    pub prefix: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteFileGetSchema {
    pub id: String,
    pub path: String,
    pub version: Option<i64>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteFileWriteSchema {
    pub id: String,
    pub files: Vec<NoteFileWriteItem>,
    pub summary: Option<String>,
    pub announce: Option<bool>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteFileDeleteSchema {
    pub id: String,
    pub path: String,
    pub summary: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct SuggestionChangeSchema {
    pub content: Option<String>,
    pub patch: Option<String>,
    pub target: Option<String>,
    pub delete: Option<bool>,
    pub summary: Option<String>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteSuggestionCreateSchema {
    pub id: String,
    pub path: String,
    pub base_rev: i64,
    pub base_hash: Option<String>,
    pub change: SuggestionChangeSchema,
    pub start_offset: Option<u32>,
    pub end_offset: Option<u32>,
}

#[derive(JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteTypeReadSchema {
    pub r#type: NoteType,
    pub reference: Option<String>,
}
