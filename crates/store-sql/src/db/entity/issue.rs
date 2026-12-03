use serde::{Deserialize, Serialize};
use vibevalley_protocol::{
    AcceptanceProgress, ActorRef, Assignment, Attachment, CodeReview, Conflict, DeliveryReceipt, Finding, IssueAnswer, IssueConstraints, IssueId, IssueLastRun,
    IssueMandate, IssueRefining, ProjectCheckReceipt, Question,
};

use crate::db::column::DbJson;
use crate::db::enums::{DbDeliverable, DbIssueCanceled, DbIssueStatus, DbLanding, DbPriority};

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

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct StoredAutoReview {
    #[serde(flatten)]
    pub(crate) rest: serde_json::Map<String, serde_json::Value>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub(crate) refining: Option<IssueRefining>,
}

vibevalley_kit::sql_table! {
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
        pub mandate: DbJson<IssueMandate>,
        pub constraints: Option<DbJson<IssueConstraints>>,
        pub conflict: Option<DbJson<Conflict>>,
        pub last_run: Option<DbJson<IssueLastRun>>,
        pub answer: Option<DbJson<IssueAnswer>>,
        pub delivery_evidence: Option<DbJson<StoredDeliveryEvidence>>,
        pub blocked_by: DbJson<Vec<IssueId>>,
        pub findings: DbJson<Vec<Finding>>,
        pub questions: DbJson<Vec<Question>>,
        pub assignments: DbJson<Vec<Assignment>>,
        pub attachments: DbJson<Vec<Attachment>>,
        pub tags_json: DbJson<Vec<String>>,
        pub start_at: Option<i64>,
        pub due_at: Option<i64>,
        pub owner: Option<DbJson<ActorRef>>,
        pub body_note_id: String,
        pub auto_review: Option<DbJson<StoredAutoReview>>,
        pub acceptance_note_id: Option<String>,
        pub acceptance: Option<DbJson<AcceptanceProgress>>,
        pub revision: i64,
    }
}

pub use cols::TABLE;
