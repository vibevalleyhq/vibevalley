use std::collections::HashSet;
use std::path::PathBuf;

use serde::{Deserialize, Serialize};
use vibevalley_protocol::{
    AcceptancePreset, ActorRef, BacklogTriageSuggestion, Deliverable, IssueConstraints, IssueMandate, IssueRelation, JsNumber, Priority,
};

/// What the user writes down.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct NewIssue {
    pub title: String,
    pub description: String,
    /// The acceptance table's first 标准 rows.
    pub acceptance: Vec<String>,
    #[serde(default)]
    pub acceptance_preset: AcceptancePreset,
    /// A path inside the repository it changes; none for an answer only.
    pub repo: Option<PathBuf>,
    /// The runtime or profile id that does it (`claude`, `codex`, `acp:…`, `scripted`).
    pub agent: String,
    /// Optional execution host id (`"local"` or remote/sandbox machine id).
    #[serde(default)]
    pub machine_id: Option<String>,
    pub deliver: Deliverable,
    #[serde(default)]
    pub priority: Priority,
    /// Its parent issue (id or number); the child works on a branch cut
    /// from the parent's and merges into it.
    #[serde(default)]
    pub parent: Option<String>,
    /// Issues (ids or numbers) it waits for.
    #[serde(default)]
    pub blocked_by: Vec<String>,
    #[serde(default)]
    pub constraints: Option<IssueConstraints>,
    /// The cron that keeps it (`Issue.cron`).
    #[serde(default)]
    pub cron: Option<String>,
    /// Explicit user mandate allowing the helper to open a PR itself.
    #[serde(default)]
    pub auto_submit_pr: bool,
    /// Optional explicit/inferred mandate supplied by internal callers (e.g. tools).
    #[serde(default)]
    pub mandate: Option<IssueMandate>,
    /// Uploaded attachment ids bound to this issue.
    #[serde(default)]
    pub attachments: Vec<String>,
    #[serde(default)]
    pub tags: Vec<String>,
    #[serde(default)]
    pub start_at: Option<JsNumber>,
    #[serde(default)]
    pub due_at: Option<JsNumber>,
    #[serde(default)]
    pub owner: Option<ActorRef>,
    /// Non-blocking links (`duplicate` / `related`), maintained bidirectionally.
    #[serde(default)]
    pub relations: Vec<IssueRelation>,
    /// Optional existing NoteId to bind zero-copy as this issue's body note.
    #[serde(default)]
    pub body_note_id: Option<String>,
}

/// What became of a request to send an issue.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "sent", rename_all = "snake_case")]
pub enum Sent {
    /// A session works on it.
    Working { session: String },
    /// It waits in todo: for room, or for the issues it is blocked by.
    Queued { blocked_by: Vec<String> },
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub(in crate::issue) struct TriageStore {
    #[serde(default)]
    pub custom: Vec<BacklogTriageSuggestion>,
    #[serde(default)]
    pub dismissed: HashSet<String>,
}

/// Optional orchestration hook allowing [`super::Board`] to record pre-hire words and
/// advance worker cursors through live `Chat` without importing `crate::channel`.
pub trait IssueThreadPort: Send + Sync {
    fn record_pre_hire_words<'a>(
        &'a self,
        issue_id: &'a str,
        issue_title: &'a str,
        words: &'a str,
        send_key: Option<&'a str>,
    ) -> vibevalley_agent::durable::BoxFuture<'a, std::result::Result<(), String>>;

    fn seat_worker_caught_up<'a>(&'a self, issue_id: &'a str, session_id: &'a str, upto: i64) -> vibevalley_agent::durable::BoxFuture<'a, ()>;
}
