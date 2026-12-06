use serde::{Deserialize, Serialize};
use vibevalley_protocol::{
    AcceptanceProgress, ActorRef, Assignment, Attachment, CodeReview, Conflict, DeliveryReceipt, Finding, IssueAnswer, IssueConstraints, IssueId, IssueLastRun,
    IssueMandate, IssueRefining, ProjectCheckReceipt, Question,
};

use crate::db::enums::{DbDeliverable, DbIssueCanceled, DbIssueStatus, DbLanding, DbPriority};
use v_db::Json;

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct StoredDeliveryEvidence {
    #[serde(default)]
    pub(crate) reviews: Vec<CodeReview>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) check: Option<ProjectCheckReceipt>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) merged_commit: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) receipt: Option<DeliveryReceipt>,
}

/// Strongly-typed per-issue auto-reviewer bookkeeping persisted in `issue.auto_review`.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct IssueAutoReviewState {
    #[serde(default)]
    pub rounds: i64,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub last_session_id: Option<String>,
    #[serde(default)]
    pub last_session_runs: i64,
}

v_db::sql_table! {
    pub cols ("issue") -> Row {
        pub id: String,
        pub number: i64,
        pub title: String,
        pub repo: Option<String>,
        pub machine_id: Option<String>,
        pub priority: DbPriority,
        pub status: DbIssueStatus,
        pub rank: Option<i64>,
        pub deliver: DbDeliverable,
        pub parent: Option<String>,
        pub created_at: i64,
        pub queued_at: Option<i64>,
        pub closed_at: Option<i64>,
        pub reviewed_at: Option<i64>,
        pub canceled: Option<DbIssueCanceled>,
        pub delivered: Option<DbLanding>,
        pub mandate: Json<IssueMandate>,
        pub constraints: Option<Json<IssueConstraints>>,
        pub conflict: Option<Json<Conflict>>,
        pub last_run: Option<Json<IssueLastRun>>,
        pub answer: Option<Json<IssueAnswer>>,
        pub delivery_evidence: Option<Json<StoredDeliveryEvidence>>,
        pub blocked_by: Json<Vec<IssueId>>,
        pub findings: Json<Vec<Finding>>,
        pub questions: Json<Vec<Question>>,
        pub assignments: Json<Vec<Assignment>>,
        pub attachments: Json<Vec<Attachment>>,
        pub tags_json: Json<Vec<String>>,
        pub start_at: Option<i64>,
        pub due_at: Option<i64>,
        pub owner: Option<Json<ActorRef>>,
        pub body_note_id: String,
        pub auto_review: Option<Json<IssueAutoReviewState>>,
        pub refining: Option<Json<IssueRefining>>,
        pub acceptance_note_id: Option<String>,
        pub acceptance: Option<Json<AcceptanceProgress>>,
        pub revision: i64,
    }
}

pub use cols::TABLE;
