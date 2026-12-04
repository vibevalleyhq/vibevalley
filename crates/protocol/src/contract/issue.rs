#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;
use crate::JsNumber;

/// Non-blocking relation kind between issues (maintained bidirectionally).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
pub enum IssueRelationKind {
    #[serde(rename = "duplicate")]
    Duplicate,
    #[serde(rename = "related")]
    Related,
}

/// Non-blocking link from one issue to another (`duplicate` or `related`).
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueRelation {
    pub kind: IssueRelationKind,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue: IssueId,
}

/// Lightweight typed owner/actor reference on issues (`user` or `agent`).
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize, Deserialize)]
#[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum ActorRef {
    #[serde(rename = "user", rename_all = "camelCase")]
    User { id: String },
    #[serde(rename = "agent", rename_all = "camelCase")]
    Agent { id: String },
}

crate::wire_enum! {
    pub enum Landing {
        Merged => "merged",
        PullRequest => "pull_request",
        Submitted => "submitted",
        Kept => "kept",
        None => "none",
    }
}

/// Polymorphic delivery proof recorded by an autonomous agent or user.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum DeliveryReceipt {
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
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
        note_id: NoteId,
        title: Option<String>,
        summary: Option<String>,
    },
    #[serde(rename_all = "camelCase")]
    Answer { summary: String },
}

crate::wire_enum! {
    pub enum IssueCanceled {
        Dismissed => "dismissed",
        Lost => "lost",
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum Priority {
        Urgent => "urgent",
        High => "high",
        Medium => "medium",
        Low => "low",
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    #[cfg_attr(feature = "clap", value(rename_all = "snake_case"))]
    pub enum IssueStatus (i18n_prefix = "shared.status.") {
        Backlog => "backlog",
        Todo => "todo",
        InProgress => "in_progress",
        InReview => "in_review",
        Done => "done",
        Canceled => "canceled",
    }
}

impl IssueStatus {
    /// Canonical display/behavior metadata for this status.
    pub const fn spec(self) -> &'static IssueStatusSpec {
        match self {
            IssueStatus::Backlog => &ISSUE_STATUS_SPECS[0],
            IssueStatus::Todo => &ISSUE_STATUS_SPECS[1],
            IssueStatus::InProgress => &ISSUE_STATUS_SPECS[2],
            IssueStatus::InReview => &ISSUE_STATUS_SPECS[3],
            IssueStatus::Done => &ISSUE_STATUS_SPECS[4],
            IssueStatus::Canceled => &ISSUE_STATUS_SPECS[5],
        }
    }
}

/// What moving an issue to another status does. The server decides it (`vibevalley_core::status_move`); the UI only
/// asks for words where the move needs them and sends the status. For sent issues, `in_progress` and `in_review`
/// belong to the session; unsent issues can also be tracked across them with `Track`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "snake_case")]
pub enum IssueMove {
    /// backlog → todo: sent now, or waits in todo for room.
    Start,
    /// todo → backlog.
    Unqueue,
    /// in_progress, in_review → todo: another round, with the user's words or the server's own.
    Round,
    /// done, canceled → todo: taken up again, with the user's words.
    Reopen,
    /// done, canceled → backlog, before it was ever sent.
    Revive,
    /// Moved across backlog, todo, in_progress and in_review without sending anything.
    Track,
    /// → done: accepted and delivered as the issue says.
    Complete,
    /// in_progress, in_review → canceled: its session goes home.
    Cancel,
    /// → canceled before it was ever sent.
    Drop,
}

/// A status the issue may move to, and what that move does.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct IssueMoveOption {
    pub to: IssueStatus,
    pub does: IssueMove,
}

crate::wire_enum! {
    /// Semantic surface tone token for an [`IssueStatus`], shared across desktop and mobile UI.
    pub enum IssueStatusTone {
        Faint => "faint",
        Muted => "muted",
        Water => "water",
        Wheat => "wheat",
        Leaf => "leaf",
    }
}

/// Canonical metadata for one [`IssueStatus`]: closed state, triage rank, and semantic tone.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct IssueStatusSpec {
    pub status: IssueStatus,
    pub closed: bool,
    /// Display priority rank (0 = active work first, 5 = canceled last).
    pub order: u32,
    pub tone: IssueStatusTone,
}

const ISSUE_STATUS_SPECS: [IssueStatusSpec; 6] = [
    IssueStatusSpec {
        status: IssueStatus::Backlog,
        closed: false,
        order: 3,
        tone: IssueStatusTone::Faint,
    },
    IssueStatusSpec {
        status: IssueStatus::Todo,
        closed: false,
        order: 2,
        tone: IssueStatusTone::Muted,
    },
    IssueStatusSpec {
        status: IssueStatus::InProgress,
        closed: false,
        order: 0,
        tone: IssueStatusTone::Water,
    },
    IssueStatusSpec {
        status: IssueStatus::InReview,
        closed: false,
        order: 1,
        tone: IssueStatusTone::Wheat,
    },
    IssueStatusSpec {
        status: IssueStatus::Done,
        closed: true,
        order: 4,
        tone: IssueStatusTone::Leaf,
    },
    IssueStatusSpec {
        status: IssueStatus::Canceled,
        closed: true,
        order: 5,
        tone: IssueStatusTone::Faint,
    },
];

/// Closed issue statuses in canonical order.
pub const ISSUE_CLOSED_STATUSES: [IssueStatus; 2] = [IssueStatus::Done, IssueStatus::Canceled];

/// Issue statuses in canonical triage display order (active work first, closed last).
pub const ISSUE_STATUS_ORDER: [IssueStatus; 6] = [
    IssueStatus::InProgress,
    IssueStatus::InReview,
    IssueStatus::Todo,
    IssueStatus::Backlog,
    IssueStatus::Done,
    IssueStatus::Canceled,
];

/// Canonical metadata table for all [`IssueStatus`] values (exported to TypeScript).
pub const fn all_issue_status_specs() -> &'static [IssueStatusSpec] {
    &ISSUE_STATUS_SPECS
}

crate::wire_enum! {
    /// A named set of issue statuses that issue lists filter by, the same on desktop, phone, CLI and agents; both clients
    /// offer every scope, in this order. `Active` is what an unfiltered `issue.list` returns: every status that is not closed.
    pub enum IssueScope {
        All => "all",
        Active => "active",
        Backlog => "backlog",
        Review => "review",
        Closed => "closed",
    }
}

impl IssueScope {
    pub const fn contains(self, status: IssueStatus) -> bool {
        match self {
            IssueScope::All => true,
            IssueScope::Active => !status.spec().closed,
            IssueScope::Backlog => matches!(status, IssueStatus::Backlog),
            IssueScope::Review => matches!(status, IssueStatus::InReview),
            IssueScope::Closed => status.spec().closed,
        }
    }
    /// The statuses in this scope, in [`IssueStatus::ALL`] order.
    pub fn statuses(self) -> Vec<IssueStatus> {
        IssueStatus::ALL.into_iter().filter(|s| self.contains(*s)).collect()
    }
}

/// How a person or agent names one issue: its id (`i12`), its number (`12`), or `#12`.
/// [`IssueRef::parse`] is the one reading of such a reference; an issue matches when its id or its number does.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueRef {
    /// The reference without surrounding space and leading `#`, compared with issue ids as is.
    pub id: String,
    /// Set when `id` is a plain decimal issue number (`12`, not `012`, `i12` or `issue-12`).
    pub number: Option<i64>,
}

impl IssueRef {
    /// `None` for a reference that is empty once trimmed of space and `#`.
    pub fn parse(raw: &str) -> Option<IssueRef> {
        let id = raw.trim().trim_start_matches('#');
        if id.is_empty() {
            return None;
        }
        let number = id.parse::<i64>().ok().filter(|n| n.to_string() == id);
        Some(IssueRef { id: id.to_owned(), number })
    }

    pub fn matches(&self, issue: &Issue) -> bool {
        issue.id == self.id || self.number == Some(issue.number)
    }
}

crate::wire_enum! {
    pub enum PullRequestState {
        Open => "open",
        Merged => "merged",
        Closed => "closed",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PullRequest {
    pub url: String,
    pub number: i64,
    pub state: PullRequestState,
}

/// What a GitHub link on an issue points at.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "snake_case")]
pub enum GitHubRefKind {
    PullRequest,
    Issue,
}

/// Where a GitHub card shows: one GitHub reports, so a pull request is a draft before it is open.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "snake_case")]
pub enum GitHubRefState {
    Draft,
    Open,
    Merged,
    /// An issue closed as done.
    Completed,
    /// A pull request closed unmerged, or an issue closed as not planned.
    Closed,
}

/// Why the issue carries the link: its own delivery, or a mention in its body.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "snake_case")]
pub enum GitHubRefOrigin {
    Delivery,
    Mention,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct GitHubChecks {
    pub passed: u32,
    pub failed: u32,
    pub pending: u32,
}

/// A GitHub pull request or issue as a card. `repo` and `number` always come from the link; the rest is
/// what GitHub answered and stays absent when `gh` is missing, signed out or offline.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct GitHubRef {
    pub kind: GitHubRefKind,
    pub origin: GitHubRefOrigin,
    pub url: String,
    /// `owner/name`.
    pub repo: String,
    pub number: i64,
    pub title: Option<String>,
    pub state: Option<GitHubRefState>,
    pub author: Option<String>,
    /// Pull requests only: the branch it brings in, and the one it goes into.
    pub head: Option<String>,
    pub base: Option<String>,
    pub additions: Option<i64>,
    pub deletions: Option<i64>,
    pub checks: Option<GitHubChecks>,
    pub labels: Option<Vec<String>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Finding {
    pub id: String,
    pub text: String,
    pub at: i64,
    pub resolved: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueRefining {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
    pub name: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Question {
    pub question: String,
    pub options: Vec<String>,
}

crate::wire_enum! {
    /// The verdict in an acceptance table row's 结果 column.
    #[derive(Default)]
    pub enum AcceptanceResult {
        #[default]
        Pending => "pending",
        Pass => "pass",
        Fail => "fail",
        NotApplicable => "na",
    }
}

impl AcceptanceResult {
    pub fn parse(raw: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|r| r.as_str() == raw.trim())
    }
}

/// A worker's verdict on one acceptance table row, keyed by the row id from the dispatch brief.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AcceptanceCheck {
    pub row: String,
    pub result: AcceptanceResult,
    pub proof: String,
    /// Before/after shots for the row's 对比 column; each replaces the pair with the same label.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<ComparePair>>", optional))]
    pub compare: Vec<ComparePair>,
}

/// How far an issue's acceptance table is: counts of rows by 结果, over the rows that are standards or findings.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct AcceptanceProgress {
    pub passed: i64,
    pub failed: i64,
    pub pending: i64,
    pub not_applicable: i64,
    pub total: i64,
}

crate::wire_enum! {
    /// Which columns an acceptance table starts with.
    #[derive(Default)]
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum AcceptancePreset {
        #[default]
        General => "general",
        UiReview => "ui_review",
    }
}

crate::wire_enum! {
    /// Which side of a before/after pair a piece of evidence fills.
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum EvidenceSide {
        Before => "before",
        After => "after",
    }
}

/// Puts an image on one side of a compare pair in an acceptance table row. Exactly one source is given.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueEvidenceInput {
    /// Issue id, number or `#n`.
    pub id: String,
    pub row: String,
    pub side: EvidenceSide,
    /// The pair's group, such as 浅色 or 深色; omitted means the row's first pair, or 默认 when it has none.
    pub label: Option<String>,
    /// A local image file, such as a VDP screenshot.
    pub source_path: Option<String>,
    /// An uploaded attachment, such as a screenshot pasted into the issue thread.
    pub attachment_id: Option<String>,
}

crate::wire_enum! {
    pub enum IssueStageKind {
        Draft => "draft",
        Queued => "queued",
        Working => "working",
        Asking => "asking",
        Reviewing => "reviewing",
        Stuck => "stuck",
        Done => "done",
        Canceled => "canceled",
    }
}

crate::wire_enum! {
    pub enum StuckReason {
        Failed => "failed",
        Conflict => "conflict",
        Interrupted => "interrupted",
        Quiet => "quiet",
    }
}

crate::wire_enum! {
    pub enum IssueAct {
        Start => "start",
        Answer => "answer",
        Reject => "reject",
        Complete => "complete",
        Acknowledge => "acknowledge",
        Resolve => "resolve",
        Resume => "resume",
        Cure => "cure",
        Tell => "tell",
        Stop => "stop",
        Close => "close",
        Reopen => "reopen",
    }
}

crate::wire_enum! {
    pub enum ActWords {
        None => "none",
        Optional => "optional",
        Required => "required",
    }
}

/// `move` dispatches `issue.status.update`, `say` dispatches `issue.comment.create`, `stop` dispatches `session.stop`.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "does")]
pub enum IssueAction {
    #[serde(rename = "move", rename_all = "camelCase")]
    Move { act: IssueAct, status: IssueStatus, words: ActWords },
    #[serde(rename = "say", rename_all = "camelCase")]
    Say { act: IssueAct },
    #[serde(rename = "stop", rename_all = "camelCase")]
    Stop { act: IssueAct },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueStage {
    pub state: IssueStageKind,
    pub since: Option<i64>,
    pub stuck: Option<StuckReason>,
    /// Primary action highlighted for the user, if any.
    pub lead: Option<IssueAct>,
    pub acts: Vec<IssueAction>,
    /// What the user is asked for at this stage, if anything.
    pub prompt: Option<IssuePromptKind>,
}

crate::wire_enum! {
    pub enum MilestoneKind {
        Opened => "opened",
        Refined => "refined",
        Started => "started",
        Reported => "reported",
        Asked => "asked",
        Failed => "failed",
        Stopped => "stopped",
        Rejected => "rejected",
        Accepted => "accepted",
        Closed => "closed",
        StatusChanged => "status_changed",
        DatesChanged => "dates_changed",
        AssigneeChanged => "assignee_changed",
        OwnerChanged => "owner_changed",
        PriorityChanged => "priority_changed",
        TagsChanged => "tags_changed",
        ParentChanged => "parent_changed",
        DependenciesChanged => "dependencies_changed",
        RelationsChanged => "relations_changed",
        TitleChanged => "title_changed",
        RepoChanged => "repo_changed",
    }
}

/// Structured durable record of a property or status mutation on an issue.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum IssueActivityPayload {
    #[serde(rename_all = "camelCase")]
    StatusChanged { from: IssueStatus, to: IssueStatus },
    #[serde(rename_all = "camelCase")]
    StartAtChanged { from: Option<i64>, to: Option<i64> },
    #[serde(rename_all = "camelCase")]
    DueAtChanged { from: Option<i64>, to: Option<i64> },
    #[serde(rename_all = "camelCase")]
    AssigneeChanged { from: Option<String>, to: Option<String> },
    #[serde(rename_all = "camelCase")]
    OwnerChanged { from: Option<ActorRef>, to: Option<ActorRef> },
    #[serde(rename_all = "camelCase")]
    PriorityChanged { from: Priority, to: Priority },
    #[serde(rename_all = "camelCase")]
    TagsChanged { added: Vec<String>, removed: Vec<String> },
    #[serde(rename_all = "camelCase")]
    ParentChanged { from: Option<String>, to: Option<String> },
    #[serde(rename_all = "camelCase")]
    DependenciesChanged { added: Vec<String>, removed: Vec<String> },
    #[serde(rename_all = "camelCase")]
    RelationsChanged { added: Vec<IssueRelation>, removed: Vec<IssueRelation> },
    #[serde(rename_all = "camelCase")]
    TitleChanged { from: String, to: String },
    #[serde(rename_all = "camelCase")]
    RepoChanged { from: Option<String>, to: Option<String> },
}

impl IssueActivityPayload {
    pub fn milestone_kind(&self) -> MilestoneKind {
        match self {
            Self::StatusChanged { .. } => MilestoneKind::StatusChanged,
            Self::StartAtChanged { .. } | Self::DueAtChanged { .. } => MilestoneKind::DatesChanged,
            Self::AssigneeChanged { .. } => MilestoneKind::AssigneeChanged,
            Self::OwnerChanged { .. } => MilestoneKind::OwnerChanged,
            Self::PriorityChanged { .. } => MilestoneKind::PriorityChanged,
            Self::TagsChanged { .. } => MilestoneKind::TagsChanged,
            Self::ParentChanged { .. } => MilestoneKind::ParentChanged,
            Self::DependenciesChanged { .. } => MilestoneKind::DependenciesChanged,
            Self::RelationsChanged { .. } => MilestoneKind::RelationsChanged,
            Self::TitleChanged { .. } => MilestoneKind::TitleChanged,
            Self::RepoChanged { .. } => MilestoneKind::RepoChanged,
        }
    }
}

/// Durable persisted row in `issue_activity`, projected into [`IssueTimeline`] milestones.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueActivityRecord {
    pub id: String,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue_id: IssueId,
    pub actor: ActorRef,
    pub payload: IssueActivityPayload,
    pub created_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Milestone {
    pub at: i64,
    pub kind: MilestoneKind,
    /// Session name; absent for user or system milestones.
    pub who: Option<String>,
    pub text: String,
    /// Plain-text summary from the run that produced this milestone, if any.
    pub said: Option<String>,
    /// Run id that produced this milestone, if any.
    pub run: Option<String>,
    /// Settings fix target propagated from a failed run, when actionable.
    #[serde(default)]
    pub fix: Option<Missing>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueTimeline {
    pub milestones: Vec<Milestone>,
    pub spent: Option<Spent>,
}

/// Lightweight descriptor of one entry in a merged issue activity stream, passed to Rust's milestone folder
/// (`vibevalley_core::brief::fold_activity`) so heavy message/run payloads never cross the native bridge.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ActivityFoldEntry {
    pub key: String,
    pub at: i64,
    /// Calendar day bucket (e.g. local `YYYY-M-D`) used to insert day headers and break folds across days.
    pub day_key: String,
    pub is_message: bool,
    pub milestone_kind: Option<MilestoneKind>,
    pub has_said: bool,
    pub attach_run_steps: bool,
}

/// One display row emitted by Rust's issue activity folder (`vibevalley_core::brief::fold_activity`).
/// Indices refer back to the input `ActivityFoldEntry` slice.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum ActivityFoldRow {
    #[serde(rename_all = "camelCase")]
    Day { key: String, at: i64 },
    #[serde(rename_all = "camelCase")]
    Item { key: String, index: u32, quiet: bool },
    #[serde(rename_all = "camelCase")]
    Fold { key: String, indices: Vec<u32> },
}

crate::wire_enum! {
    pub enum Deliverable {
        Change => "change",
        Branch => "branch",
        Answer => "answer",
        PullRequest => "pull_request",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum Execution {
    #[serde(rename = "worker", rename_all = "camelCase")]
    Worker {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        session: SessionId,
        started_at: i64,
    },
    #[serde(rename = "orchestrator", rename_all = "camelCase")]
    Orchestrator { session: String, started_at: i64 },
}

/// Retained across execution contexts and ended only by reassignment or unassignment.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Assignment {
    pub id: String,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue: IssueId,
    pub agent: String,
    pub assigned_at: i64,
    pub ended_at: Option<i64>,
    pub executions: Vec<Execution>,
}

crate::wire_enum! {
    pub enum MandateStrength {
        Explicit => "explicit",
        Inferred => "inferred",
    }
}

crate::wire_enum! {
    pub enum HumanPauseSource {
        UserStop => "user_stop",
        UserChat => "user_chat",
    }
}

crate::wire_enum! {
    pub enum ResumeCondition {
        ExplicitUserResume => "explicit_user_resume",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct HumanPause {
    pub source: HumanPauseSource,
    pub clear_condition: ResumeCondition,
    pub paused_at: i64,
    pub session_id: Option<String>,
    pub note: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueMandate {
    pub origin_trigger_id: Option<String>,
    pub strength: MandateStrength,
    pub max_bot_review_rounds: i64,
    pub auto_submit_pr: bool,
    #[serde(default)]
    pub pause: Option<HumanPause>,
}

crate::wire_enum! {
    pub enum IssueReportMemoryScope {
        Repo => "repo",
        All => "all",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueReportMemory {
    pub text: String,
    pub scope: IssueReportMemoryScope,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueReport {
    pub summary: String,
    pub questions: Vec<Question>,
    pub checks: Vec<AcceptanceCheck>,
    pub remember: Vec<IssueReportMemory>,
    pub pr_submit: bool,
    pub answer: Option<IssueAnswer>,
    #[serde(default)]
    pub delivery_receipt: Option<DeliveryReceipt>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueConstraints {
    pub check: Option<String>,
    pub scope: Vec<String>,
    pub acceptance: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueLastRun {
    pub started_at: i64,
    pub ended_at: Option<i64>,
    pub outcome: Option<Outcome>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct CodeReview {
    pub at: i64,
    pub revision: ReviewRevision,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "snake_case")]
pub enum ProjectCheckStatus {
    Passed,
    Failed,
    NotConfigured,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ProjectCheckReceipt {
    pub target_branch: String,
    pub target_commit: String,
    pub source_tree: String,
    pub candidate_commit: String,
    pub candidate_tree: String,
    pub status: ProjectCheckStatus,
    pub command: Option<String>,
    pub output: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DeliveryEvidence {
    pub reviews: Vec<CodeReview>,
    pub check: Option<ProjectCheckReceipt>,
    pub merged_commit: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Issue {
    pub constraints: Option<IssueConstraints>,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub id: IssueId,
    pub number: i64,
    pub title: String,
    pub description: String,
    pub mandate: IssueMandate,
    pub conflict: Option<Conflict>,
    pub repo: Option<String>,
    /// Target execution host id when pinned to a specific machine; omitted lets the control plane route.
    #[serde(default)]
    pub machine_id: Option<String>,
    pub assignments: Vec<Assignment>,
    /// The open assignment's agent: `assignments` read for clients.
    #[serde(default)]
    pub assigned_agent: Option<String>,
    /// The worker sessions that executed it, oldest first: `assignments` read for clients.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<crate::typescript::SessionId>>", optional))]
    pub sessions: Vec<SessionId>,
    pub priority: Priority,
    pub rank: Option<i64>,
    pub created_at: i64,
    pub queued_at: Option<i64>,
    pub closed_at: Option<i64>,
    pub delivered: Option<Landing>,
    pub canceled: Option<IssueCanceled>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::IssueId>"))]
    pub parent: Option<IssueId>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Vec<crate::typescript::IssueId>"))]
    pub blocked_by: Vec<IssueId>,
    pub cron: Option<String>,
    pub status: IssueStatus,
    pub moves: Vec<IssueMoveOption>,
    pub pull_request: Option<PullRequest>,
    pub deliver: Deliverable,
    pub reviewed_at: Option<i64>,
    pub delivery_evidence: Option<DeliveryEvidence>,
    #[serde(default)]
    pub delivery_receipt: Option<DeliveryReceipt>,
    pub findings: Vec<Finding>,
    pub questions: Vec<Question>,
    pub refining: Option<IssueRefining>,
    /// Tracks runs executed without a worker session (e.g. in-process orchestrator); active while `endedAt` is absent.
    pub last_run: Option<IssueLastRun>,
    pub answer: Option<IssueAnswer>,
    pub stage: IssueStage,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<Attachment>>", optional))]
    pub attachments: Vec<Attachment>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<String>>", optional))]
    pub tags: Vec<String>,
    #[serde(default)]
    pub start_at: Option<JsNumber>,
    #[serde(default)]
    pub due_at: Option<JsNumber>,
    #[serde(default)]
    pub owner: Option<ActorRef>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<IssueRelation>>", optional))]
    pub relations: Vec<IssueRelation>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<String>>", optional))]
    pub projects: Vec<String>,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub body_note_id: NoteId,
    /// The issue's acceptance table (`NoteType::Base`, a child of the body note) that its body embeds.
    #[serde(default)]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub acceptance_note_id: Option<NoteId>,
    /// The acceptance table's tally, kept in step with every write to the table.
    #[serde(default)]
    pub acceptance: Option<AcceptanceProgress>,
}

/// Includes the Core fold `seq` that applied the mutation so clients can await state convergence.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AppliedIssue {
    pub constraints: Option<IssueConstraints>,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub id: IssueId,
    pub number: i64,
    pub title: String,
    pub description: String,
    pub mandate: IssueMandate,
    pub conflict: Option<Conflict>,
    pub repo: Option<String>,
    /// Target execution host id when pinned to a specific machine; omitted lets the control plane route.
    #[serde(default)]
    pub machine_id: Option<String>,
    pub assignments: Vec<Assignment>,
    /// The open assignment's agent: `assignments` read for clients.
    #[serde(default)]
    pub assigned_agent: Option<String>,
    /// The worker sessions that executed it, oldest first: `assignments` read for clients.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<crate::typescript::SessionId>>", optional))]
    pub sessions: Vec<SessionId>,
    pub priority: Priority,
    pub rank: Option<i64>,
    pub created_at: i64,
    pub queued_at: Option<i64>,
    pub closed_at: Option<i64>,
    pub delivered: Option<Landing>,
    pub canceled: Option<IssueCanceled>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::IssueId>"))]
    pub parent: Option<IssueId>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Vec<crate::typescript::IssueId>"))]
    pub blocked_by: Vec<IssueId>,
    pub cron: Option<String>,
    pub status: IssueStatus,
    pub moves: Vec<IssueMoveOption>,
    pub pull_request: Option<PullRequest>,
    pub deliver: Deliverable,
    pub reviewed_at: Option<i64>,
    pub delivery_evidence: Option<DeliveryEvidence>,
    #[serde(default)]
    pub delivery_receipt: Option<DeliveryReceipt>,
    pub findings: Vec<Finding>,
    pub questions: Vec<Question>,
    pub refining: Option<IssueRefining>,
    pub last_run: Option<IssueLastRun>,
    pub answer: Option<IssueAnswer>,
    pub stage: IssueStage,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<Attachment>>", optional))]
    pub attachments: Vec<Attachment>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<String>>", optional))]
    pub tags: Vec<String>,
    #[serde(default)]
    pub start_at: Option<JsNumber>,
    #[serde(default)]
    pub due_at: Option<JsNumber>,
    #[serde(default)]
    pub owner: Option<ActorRef>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<IssueRelation>>", optional))]
    pub relations: Vec<IssueRelation>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<String>>", optional))]
    pub projects: Vec<String>,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::NoteId"))]
    pub body_note_id: NoteId,
    #[serde(default)]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub acceptance_note_id: Option<NoteId>,
    #[serde(default)]
    pub acceptance: Option<AcceptanceProgress>,
    pub seq: i64,
}

impl AppliedIssue {
    pub fn from_issue(mut issue: Issue, seq: i64) -> Self {
        issue.fill_assignment_fields();
        Self {
            constraints: issue.constraints,
            id: issue.id,
            number: issue.number,
            title: issue.title,
            description: issue.description,
            mandate: issue.mandate,
            conflict: issue.conflict,
            repo: issue.repo,
            machine_id: issue.machine_id,
            assignments: issue.assignments,
            assigned_agent: issue.assigned_agent,
            sessions: issue.sessions,
            priority: issue.priority,
            rank: issue.rank,
            created_at: issue.created_at,
            queued_at: issue.queued_at,
            closed_at: issue.closed_at,
            delivered: issue.delivered,
            canceled: issue.canceled,
            parent: issue.parent,
            blocked_by: issue.blocked_by,
            cron: issue.cron,
            status: issue.status,
            moves: issue.moves,
            pull_request: issue.pull_request,
            deliver: issue.deliver,
            reviewed_at: issue.reviewed_at,
            delivery_evidence: issue.delivery_evidence,
            delivery_receipt: issue.delivery_receipt,
            findings: issue.findings,
            questions: issue.questions,
            refining: issue.refining,
            last_run: issue.last_run,
            answer: issue.answer,
            stage: issue.stage,
            attachments: issue.attachments,
            tags: issue.tags,
            start_at: issue.start_at,
            due_at: issue.due_at,
            owner: issue.owner,
            relations: issue.relations,
            projects: issue.projects,
            body_note_id: issue.body_note_id,
            acceptance_note_id: issue.acceptance_note_id,
            acceptance: issue.acceptance,
            seq,
        }
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueUpdate {
    pub title: Option<String>,
    pub description: Option<String>,
    pub repo: Option<String>,
    pub agent: Option<String>,
    #[serde(default)]
    pub machine_id: Option<String>,
    pub priority: Option<Priority>,
    /// Replaces the acceptance table's 标准 rows; valid only before dispatch.
    #[serde(default)]
    pub acceptance: Option<Vec<String>>,
    pub deliver: Option<Deliverable>,
    /// Board placement before this issue id; "" places it last. Valid only before dispatch.
    pub before: Option<String>,
    #[serde(default)]
    pub attachments: Option<Vec<String>>,
    /// Parent issue id or number; "" clears the parent.
    #[serde(default)]
    pub parent: Option<String>,
    /// Blocker issue ids or numbers; `[]` clears all blockers.
    #[serde(default)]
    pub blocked_by: Option<Vec<String>>,
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// Start date timestamp (ms); 0 or negative clears it.
    #[serde(default)]
    pub start_at: Option<JsNumber>,
    /// Target due timestamp (ms); 0 or negative clears it.
    #[serde(default)]
    pub due_at: Option<JsNumber>,
    /// Final owner (`user` or `agent`); empty `id` clears it.
    #[serde(default)]
    pub owner: Option<ActorRef>,
    /// Non-blocking links (`duplicate` / `related`) maintained bidirectionally; `[]` clears all relations.
    #[serde(default)]
    pub relations: Option<Vec<IssueRelation>>,
    /// Polymorphic delivery receipt recorded by an agent or user.
    #[serde(default)]
    pub delivery_receipt: Option<DeliveryReceipt>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueHistory {
    pub issue: Issue,
    /// The board's per-issue projection, also for closed issues the board slice no longer keeps.
    pub summary: BoardIssueSummary,
    pub sessions: Vec<Session>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Vec<crate::typescript::SessionId>"))]
    pub missing_sessions: Vec<SessionId>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueRefineRequest {
    pub text: Option<String>,
    /// Unsaved field edits applied atomically before refining starts.
    pub edit: Option<IssueUpdate>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueRequest {
    pub constraints: Option<IssueConstraints>,
    pub title: String,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::IssueId>"))]
    pub parent: Option<IssueId>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<crate::typescript::IssueId>>"))]
    pub blocked_by: Option<Vec<IssueId>>,
    pub description: Option<String>,
    pub repo: Option<String>,
    pub agent: Option<String>,
    #[serde(default)]
    pub machine_id: Option<String>,
    pub priority: Option<Priority>,
    pub deliver: Option<Deliverable>,
    pub auto_submit_pr: Option<bool>,
    /// The acceptance table's first 标准 rows, one per standard.
    #[serde(default)]
    pub acceptance: Option<Vec<String>>,
    #[serde(default)]
    pub acceptance_preset: Option<AcceptancePreset>,
    #[serde(default)]
    pub attachments: Option<Vec<String>>,
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    #[serde(default)]
    pub start_at: Option<JsNumber>,
    #[serde(default)]
    pub due_at: Option<JsNumber>,
    #[serde(default)]
    pub owner: Option<ActorRef>,
    #[serde(default)]
    pub relations: Option<Vec<IssueRelation>>,
    #[serde(default)]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::NoteId>"))]
    pub body_note_id: Option<NoteId>,
    /// Idempotency key deduplicating retries after a lost response.
    pub request_key: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct CommentRequest {
    pub text: String,
    pub send_key: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueReviewRequest {
    pub revision: Option<ReviewRevision>,
    pub pass: bool,
    pub findings: Option<Vec<String>>,
    pub text: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueFilter {
    /// Includes closed issues when set to `done` or `canceled`.
    pub status: Option<IssueStatus>,
    pub text: Option<String>,
    pub repo: Option<String>,
    /// Keeps issues carrying this tag.
    pub tag: Option<String>,
    pub limit: Option<i64>,
    pub closed: Option<bool>,
    /// Filters to issues waiting on the user, ordered longest-waiting first.
    pub wants_user: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueChildDraft {
    pub id: String,
    pub title: Option<String>,
    pub brief: String,
    pub needs: Option<Vec<String>>,
    /// Profile id or name; "" lets the server assign one.
    pub agent: Option<String>,
    pub check: Option<String>,
    pub scope: Option<Vec<String>>,
    pub acceptance: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueSplitRequest {
    pub title: Option<String>,
    pub tasks: Vec<IssueChildDraft>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueStatusRequest {
    pub revision: Option<ReviewRevision>,
    pub status: IssueStatus,
    /// Follow-up instructions or review findings when moving back to `todo`.
    pub text: Option<String>,
    pub agent: Option<String>,
    /// Unsaved field edits applied atomically before the status transition.
    pub edit: Option<IssueUpdate>,
    /// Optional polymorphic delivery proof recorded when moving an issue to `done`.
    #[serde(default)]
    pub delivery_receipt: Option<DeliveryReceipt>,
    /// Idempotency key deduplicating retries after a lost response.
    pub request_key: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactSessionReported {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub run: Option<String>,
    pub outcome: Outcome,
    /// Set when a turn rests waiting on external feedback without handing off to the user.
    pub phase: Option<PhaseRestingOnly>,
    pub summary: String,
    pub runs: i64,
    pub spent: Option<Spent>,
    pub questions: Vec<Question>,
    pub answer: Option<IssueAnswer>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactIssueChanged {
    pub at: i64,
    pub issue: Issue,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactIssueRemoved {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub id: IssueId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum IssueWatch {
    #[serde(rename = "history", rename_all = "camelCase")]
    History {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        session: SessionId,
        events: Vec<SessionEvent>,
    },
    #[serde(rename = "state", rename_all = "camelCase")]
    State {
        issue: Issue,
        sessions: Vec<Session>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Vec<crate::typescript::SessionId>"))]
        session_ids: Vec<SessionId>,
        settled: bool,
        omitted_sessions: i64,
    },
    #[serde(rename = "event", rename_all = "camelCase")]
    Event {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        session: SessionId,
        event: SessionEvent,
    },
    #[serde(rename = "gap", rename_all = "camelCase")]
    Gap {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
        session: SessionId,
        before: Option<i64>,
    },
    #[serde(rename = "missing", rename_all = "camelCase")]
    Missing {
        #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
        issue: IssueId,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueConversationGetInput {
    pub id: String,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(rename_all = "camelCase")]
pub struct IssueGithubListInput {
    pub id: String,
}

/// A standalone comment owned directly by an [`Issue`] (independent of `channel`).
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueComment {
    pub id: String,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue_id: IssueId,
    pub author: ActorRef,
    pub body: String,
    #[serde(default)]
    pub attachments: Vec<Attachment>,
    pub send_key: Option<String>,
    pub created_at: i64,
    pub updated_at: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueCommentListInput {
    pub id: String,
    pub limit: Option<JsNumber>,
    pub before: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueCommentCreateInput {
    pub id: String,
    pub text: String,
    pub send_key: Option<String>,
    pub attachments: Option<Vec<String>>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueCommentDeleteInput {
    pub id: String,
    pub comment_id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueDiffGetInput {
    pub id: String,
    pub since_tree: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueReviewInput {
    pub revision: Option<ReviewRevision>,
    pub id: String,
    pub pass: bool,
    pub findings: Option<Vec<String>>,
    pub text: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueSplitInput {
    pub id: String,
    pub title: Option<String>,
    pub tasks: Vec<IssueChildDraft>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueGetInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueRunListInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueTimelineGetInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueUpdateInput {
    pub id: String,
    pub title: Option<String>,
    pub description: Option<String>,
    pub repo: Option<String>,
    pub agent: Option<String>,
    #[serde(default)]
    pub machine_id: Option<String>,
    pub priority: Option<Priority>,
    /// Replaces the acceptance table's 标准 rows; valid only before dispatch.
    #[serde(default)]
    pub acceptance: Option<Vec<String>>,
    pub deliver: Option<Deliverable>,
    pub before: Option<String>,
    #[serde(default)]
    pub attachments: Option<Vec<String>>,
    /// Parent issue id or number; "" clears the parent.
    #[serde(default)]
    pub parent: Option<String>,
    /// Blocker issue ids or numbers; `[]` clears all blockers.
    #[serde(default)]
    pub blocked_by: Option<Vec<String>>,
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// Start date timestamp (ms); 0 or negative clears it.
    #[serde(default)]
    pub start_at: Option<JsNumber>,
    /// Target due timestamp (ms); 0 or negative clears it.
    #[serde(default)]
    pub due_at: Option<JsNumber>,
    /// Final owner (`user` or `agent`); empty `id` clears it.
    #[serde(default)]
    pub owner: Option<ActorRef>,
    /// Non-blocking links (`duplicate` / `related`) maintained bidirectionally; `[]` clears all relations.
    #[serde(default)]
    pub relations: Option<Vec<IssueRelation>>,
    /// Polymorphic delivery receipt recorded by an agent or user.
    #[serde(default)]
    pub delivery_receipt: Option<DeliveryReceipt>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueDeleteInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueStatusUpdateInput {
    pub revision: Option<ReviewRevision>,
    pub id: String,
    pub status: IssueStatus,
    pub text: Option<String>,
    pub agent: Option<String>,
    pub edit: Option<IssueUpdate>,
    #[serde(default)]
    pub delivery_receipt: Option<DeliveryReceipt>,
    pub request_key: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueRefineInput {
    pub id: String,
    pub text: Option<String>,
    pub edit: Option<IssueUpdate>,
}

crate::wire_enum! {
    pub enum IssueLane {
        Backlog => "backlog",
        Todo => "todo",
        InProgress => "in_progress",
        InReview => "in_review",
        Done => "done",
        Canceled => "canceled",
    }
}

crate::wire_enum! {
    pub enum IssueCardKind {
        Todo => "todo",
        Issue => "issue",
        Family => "family",
        Orchestrator => "orchestrator",
    }
}

crate::wire_enum! {
    pub enum IssuePromptKind {
        Asking => "asking",
        ReviewAfterFailedCheck => "review_after_failed_check",
        Reviewed => "reviewed",
        HandedBack => "handed_back",
        StuckConflict => "stuck_conflict",
        StuckFailed => "stuck_failed",
        StuckInterrupted => "stuck_interrupted",
        StuckQuiet => "stuck_quiet",
        StuckUnknown => "stuck_unknown",
        CanceledReopenable => "canceled_reopenable",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BoardLaneCounts {
    pub backlog: i64,
    pub todo: i64,
    pub in_progress: i64,
    pub in_review: i64,
    pub done: i64,
    pub canceled: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BoardCardPreview {
    pub attachment_id: Option<String>,
    pub url: Option<String>,
    pub is_compare: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueScheduleSpan {
    pub start_ms: i64,
    pub end_ms: i64,
    pub duration_days: i64,
    pub has_explicit_start: bool,
    pub has_explicit_due: bool,
    pub rolled_up: bool,
    pub overdue: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BoardScheduleEntry {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue_id: IssueId,
    pub span: IssueScheduleSpan,
    pub depth: i64,
    pub is_parent: bool,
    pub child_count: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BoardSchedule {
    pub today_day_ms: i64,
    pub scheduled: Vec<BoardScheduleEntry>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Vec<crate::typescript::IssueId>"))]
    pub unscheduled_ids: Vec<IssueId>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BoardIssueSummary {
    pub lane: IssueLane,
    pub card_kind: IssueCardKind,
    pub family_done: i64,
    pub family_total: i64,
    pub preview: Option<BoardCardPreview>,
    pub schedule: Option<IssueScheduleSpan>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BoardSummary {
    pub lane_counts: BoardLaneCounts,
    pub running_slots: i64,
    pub max_running: i64,
    pub by_issue: BTreeMap<String, BoardIssueSummary>,
    pub schedule: BoardSchedule,
    /// Every tag the issues use, most used first, then most recently used: what tag pickers suggest.
    pub tags: Vec<String>,
}

/// Partial field updates proposed for a backlog issue, applied only after explicit user confirmation.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct TriagePatch {
    pub priority: Option<Priority>,
    pub repo: Option<String>,
    pub agent: Option<String>,
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    pub status: Option<IssueStatus>,
    #[serde(default)]
    pub relations: Option<Vec<IssueRelation>>,
    #[serde(default)]
    pub due_at: Option<JsNumber>,
}

/// Confirmable triage recommendation for a backlog issue (never auto-overwrites issue fields).
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BacklogTriageSuggestion {
    pub id: String,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue_id: IssueId,
    pub issue_number: i64,
    pub issue_title: String,
    pub reason: String,
    pub summary: String,
    pub source: ActorKind,
    pub patch: TriagePatch,
    pub created_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DigestIssueRef {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub id: IssueId,
    pub number: i64,
    pub title: String,
    pub detail: String,
    pub stuck: Option<StuckReason>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DigestProgressSummary {
    pub asking: Vec<DigestIssueRef>,
    pub reviewing: Vec<DigestIssueRef>,
    pub stuck: Vec<DigestIssueRef>,
    pub working: Vec<DigestIssueRef>,
    pub completed_recent: Vec<DigestIssueRef>,
    pub runs_total: i64,
    pub runs_completed: i64,
    pub runs_failed: i64,
    pub runs_interrupted: i64,
    pub tokens_spent: i64,
}

/// Three-part morning digest: (1) overnight progress, (2) repo health, (3) confirmable backlog triage.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MorningDigest {
    pub generated_at: i64,
    pub window_start: i64,
    pub window_end: i64,
    pub progress: DigestProgressSummary,
    pub repo_health: Vec<RepoHealth>,
    pub triage: Vec<BacklogTriageSuggestion>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct IssueDigestGetInput {
    pub window_hours: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BacklogTriageSuggestInput {
    pub issue_id: String,
    pub reason: String,
    pub summary: Option<String>,
    pub patch: TriagePatch,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BacklogTriageConfirmInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct BacklogTriageDismissInput {
    pub id: String,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "issue";
    types: [ActorRef,
    IssueRelationKind,
    IssueRelation,
    Landing,
    DeliveryReceipt,
    IssueCanceled,
    Priority,
    IssueStatus,
    IssueStatusTone,
    IssueStatusSpec,
    IssueScope,
    IssueRef,
    IssueMove,
    IssueMoveOption,
    IssueLane,
    IssueCardKind,
    IssuePromptKind,
    BoardLaneCounts,
    BoardCardPreview,
    IssueScheduleSpan,
    BoardScheduleEntry,
    BoardSchedule,
    BoardIssueSummary,
    BoardSummary,
    PullRequestState,
    PullRequest,
    GitHubRefKind,
    GitHubRefState,
    GitHubRefOrigin,
    GitHubChecks,
    GitHubRef,
    Finding,
    IssueRefining,
    Question,
    AcceptanceResult,
    AcceptanceCheck,
    AcceptanceProgress,
    AcceptancePreset,
    EvidenceSide,
    IssueEvidenceInput,
    IssueStageKind,
    StuckReason,
    IssueAct,
    ActWords,
    IssueAction,
    IssueStage,
    MilestoneKind,
    Milestone,
    IssueTimeline,
    ActivityFoldEntry,
    ActivityFoldRow,
    Deliverable,
    Execution,
    Assignment,
    MandateStrength,
    CodeReview,
    ProjectCheckStatus,
    ProjectCheckReceipt,
    DeliveryEvidence,
    HumanPauseSource,
    ResumeCondition,
    HumanPause,
    IssueMandate,
    IssueReportMemoryScope,
    IssueReportMemory,
    IssueReport,
    IssueConstraints,
    IssueLastRun,
    Issue,
    AppliedIssue,
    IssueUpdate,
    IssueHistory,
    IssueRefineRequest,
    IssueRequest,
    CommentRequest,
    IssueReviewRequest,
    IssueFilter,
    IssueChildDraft,
    IssueSplitRequest,
    IssueStatusRequest,
    FactSessionReported,
    FactIssueChanged,
    FactIssueRemoved,
    IssueWatch,
    IssueConversationGetInput,
    IssueGithubListInput,
    IssueComment,
    IssueCommentListInput,
    IssueCommentCreateInput,
    IssueCommentDeleteInput,
    IssueDiffGetInput,
    IssueReviewInput,
    IssueSplitInput,
    IssueGetInput,
    IssueRunListInput,
    IssueTimelineGetInput,
    IssueUpdateInput,
    IssueDeleteInput,
    IssueStatusUpdateInput,
    IssueRefineInput,
    TriagePatch,
    BacklogTriageSuggestion,
    DigestIssueRef,
    DigestProgressSummary,
    MorningDigest,
    IssueDigestGetInput,
    BacklogTriageSuggestInput,
    BacklogTriageConfirmInput,
    BacklogTriageDismissInput];
    aliases: [];
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn issue_status_specs_agree_with_closed_and_order() {
        let specs = all_issue_status_specs();
        assert_eq!(specs.len(), IssueStatus::ALL.len());
        for status in IssueStatus::ALL {
            let spec = status.spec();
            assert_eq!(spec.status, status);
            assert_eq!(spec.closed, status.is_closed());
            assert_eq!(spec.closed, ISSUE_CLOSED_STATUSES.contains(&status));
        }
        let mut ordered = IssueStatus::ALL;
        ordered.sort_by_key(|s| s.spec().order);
        assert_eq!(ordered, ISSUE_STATUS_ORDER);
    }

    #[test]
    fn active_scope_is_every_open_status_including_backlog_and_review() {
        use IssueStatus as S;
        assert_eq!(IssueScope::Active.statuses(), vec![S::Backlog, S::Todo, S::InProgress, S::InReview]);
        assert_eq!(IssueScope::Closed.statuses(), ISSUE_CLOSED_STATUSES.to_vec());
        assert_eq!(IssueScope::Review.statuses(), vec![S::InReview]);
        assert_eq!(IssueScope::Backlog.statuses(), vec![S::Backlog]);
        assert_eq!(IssueScope::All.statuses(), S::ALL.to_vec());
        for status in S::ALL {
            assert_ne!(IssueScope::Active.contains(status), IssueScope::Closed.contains(status), "{status:?}");
        }
        for scope in IssueScope::ALL {
            let wire: IssueScope = serde_json::from_value(serde_json::Value::String(scope.as_str().to_owned())).unwrap();
            assert_eq!(wire, scope);
        }
    }

    #[test]
    fn regression_issue_ref_reads_ids_numbers_and_hash_numbers_only() {
        let parsed = |raw: &str| IssueRef::parse(raw).map(|r| (r.id, r.number));
        assert_eq!(parsed(" #12 "), Some(("12".to_owned(), Some(12))));
        assert_eq!(parsed("12"), Some(("12".to_owned(), Some(12))));
        assert_eq!(parsed("i12"), Some(("i12".to_owned(), None)));
        assert_eq!(parsed("issue-12"), Some(("issue-12".to_owned(), None)));
        assert_eq!(parsed("012"), Some(("012".to_owned(), None)));
        assert_eq!(parsed(" # "), None);

        let twelve = Issue::new("i12", 12, "t", 1);
        let other = Issue::new("x7", 7, "t", 1);
        let issues = [other.clone(), twelve.clone()];
        assert_eq!(crate::find_issue_by_ref(&issues, "#12").map(|i| &i.id), Some(&twelve.id));
        assert_eq!(crate::find_issue_by_ref(&issues, "i12").map(|i| &i.id), Some(&twelve.id));
        assert_eq!(crate::find_issue_by_ref(&issues, "x7").map(|i| &i.id), Some(&other.id));
        // Not an id here, and not a plain number: a prefix is not stripped to reach a number.
        assert!(crate::find_issue_by_ref(&issues, "i7").is_none());
        assert!(crate::find_issue_by_ref(&issues, "issue-7").is_none());
        assert!(crate::find_issue_by_ref(&issues, "07").is_none());
    }
}
