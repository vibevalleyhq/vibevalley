//! Domain persistence value types and atomic commit payloads for notes.

use vibevalley_protocol::{AcceptanceProgress, NoteLinkRef, NotePreview, NoteType, Suggestion};

#[derive(Clone, Debug, PartialEq)]
pub struct NoteRow {
    pub id: String,
    pub title: String,
    pub note_type: NoteType,
    pub parent_id: Option<String>,
    pub sort_order: i64,
    pub in_tree: bool,
    pub preview: Option<NotePreview>,
    pub by_id: String,
    pub by_name: String,
    pub version: i64,
    pub seq: i64,
    pub human_touched_paths: Vec<String>,
    pub created_at: i64,
    pub updated_at: i64,
}

#[derive(Clone, Debug)]
pub struct NewNote {
    pub id: String,
    pub title: String,
    pub note_type: NoteType,
    pub parent_id: Option<String>,
    pub sort_order: i64,
    pub in_tree: bool,
    pub preview: Option<NotePreview>,
    pub by_id: String,
    pub by_name: String,
    pub version: i64,
    pub created_at: i64,
}

#[derive(Clone, Debug)]
pub struct NewVersion {
    pub note_id: String,
    pub version: i64,
    pub storage_id: String,
    pub size: i64,
    pub note: Option<String>,
    pub by_id: String,
    pub by_name: String,
    pub created_at: i64,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct VersionRow {
    pub version: i64,
    pub storage_id: String,
    pub size: i64,
    pub note: Option<String>,
    pub by_id: String,
    pub by_name: String,
    pub created_at: i64,
}

#[derive(Clone, Debug)]
pub struct FileChangeRow {
    pub seq: i64,
    pub frontiers: Option<String>,
    pub actor: String,
    pub paths: Vec<String>,
    pub deleted: Vec<String>,
}

#[derive(Clone, Debug)]
pub struct StoredSuggestion {
    pub wire: Suggestion,
    pub origin: Option<String>,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CollabSnapshotRow {
    pub note_id: String,
    pub snapshot: Vec<u8>,
    pub updated_at: i64,
}

/// Filter selector for listing notes without leaking ORM query types.
#[derive(Clone, Debug)]
pub enum NoteListFilter {
    All { note_type: Option<NoteType>, limit: i64 },
    InChannel { channel: String, note_type: Option<NoteType> },
    ForIssue { issue_id: String, note_type: Option<NoteType> },
    Children { parent_id: Option<String>, note_type: Option<NoteType> },
}

/// Atomic creation payload for a new or forked note, its initial snapshot version,
/// collaborative CRDT state, explicit entity links, and parsed outgoing links.
#[derive(Clone, Debug)]
pub struct NoteCreateCommit {
    pub note: NewNote,
    pub version: NewVersion,
    pub doc_snapshot: Vec<u8>,
    pub issue_id: Option<String>,
    pub channel_id: Option<String>,
    pub actor: String,
    pub frontiers: Option<String>,
    pub paths: Vec<String>,
    pub parsed_links: Vec<NoteLinkRef>,
    pub sync_preview: Option<NotePreview>,
    pub at: i64,
}

/// Atomic edit commit payload across `note`, `note_collab`, `note_change`,
/// `note_suggestion`, `entity_link`, and linked issue acceptance progress.
#[derive(Clone, Debug)]
pub struct NoteCommitInput {
    pub note_id: String,
    pub note_type: NoteType,
    pub new_seq: i64,
    pub new_title: Option<String>,
    pub doc_snapshot: Vec<u8>,
    pub actor: String,
    pub record_human_touched: bool,
    pub frontiers: Option<String>,
    pub written_paths: Vec<String>,
    pub deleted_paths: Vec<String>,
    pub parsed_links: Option<Vec<NoteLinkRef>>,
    pub preview: Option<NotePreview>,
    pub acceptance: Option<AcceptanceProgress>,
    pub accepted_suggestion: Option<(String, String)>,
    pub at: i64,
}

/// Atomic metadata update payload for renaming, tree ordering, `in_tree`, and explicit issue link.
#[derive(Clone, Debug)]
pub struct NoteMetaUpdate {
    pub note_id: String,
    pub new_title: Option<String>,
    pub in_tree: Option<bool>,
    pub tree_order: Option<(Option<String>, i64)>,
    pub explicit_issue: Option<Option<String>>,
    pub at: i64,
}
