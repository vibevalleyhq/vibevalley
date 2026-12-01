use sea_orm::entity::prelude::*;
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

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "issue")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub id: String,
    #[sea_orm(unique)]
    pub number: i64,
    #[sea_orm(column_type = "Text")]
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
    #[sea_orm(column_type = "Text", nullable)]
    pub canceled: Option<DbIssueCanceled>,
    #[sea_orm(column_type = "Text", nullable)]
    pub delivered: Option<DbLanding>,
    #[sea_orm(column_type = "Text")]
    pub mandate: DbJson<IssueMandate>,
    #[sea_orm(column_type = "Text", nullable)]
    pub constraints: Option<DbJson<IssueConstraints>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub conflict: Option<DbJson<Conflict>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub last_run: Option<DbJson<IssueLastRun>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub answer: Option<DbJson<IssueAnswer>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub delivery_evidence: Option<DbJson<StoredDeliveryEvidence>>,
    #[sea_orm(column_type = "Text")]
    pub blocked_by: DbJson<Vec<IssueId>>,
    #[sea_orm(column_type = "Text")]
    pub findings: DbJson<Vec<Finding>>,
    #[sea_orm(column_type = "Text")]
    pub questions: DbJson<Vec<Question>>,
    #[sea_orm(column_type = "Text")]
    pub assignments: DbJson<Vec<Assignment>>,
    #[sea_orm(column_type = "Text")]
    pub attachments: DbJson<Vec<Attachment>>,
    #[sea_orm(column_type = "Text")]
    pub tags_json: DbJson<Vec<String>>,
    pub start_at: Option<i64>,
    pub due_at: Option<i64>,
    #[sea_orm(column_type = "Text", nullable)]
    pub owner: Option<DbJson<ActorRef>>,
    #[sea_orm(column_type = "Text")]
    pub body_note_id: String,
    #[sea_orm(column_type = "Text", nullable)]
    pub auto_review: Option<DbJson<StoredAutoReview>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub acceptance_note_id: Option<String>,
    #[sea_orm(column_type = "Text", nullable)]
    pub acceptance: Option<DbJson<AcceptanceProgress>>,
    pub revision: i64,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {
    #[sea_orm(
        belongs_to = "super::note::Entity",
        from = "Column::BodyNoteId",
        to = "super::note::Column::Id",
        on_delete = "Restrict"
    )]
    BodyNote,
}

impl Related<super::note::Entity> for Entity {
    fn to() -> RelationDef {
        Relation::BodyNote.def()
    }
}

impl ActiveModelBehavior for ActiveModel {}
