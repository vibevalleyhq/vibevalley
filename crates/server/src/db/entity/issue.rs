use sea_orm::entity::prelude::*;

#[derive(Clone, Debug, PartialEq, Eq, DeriveEntityModel)]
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
    pub priority: String,
    pub status: String,
    pub rank: Option<i64>,
    pub deliver: String,
    pub parent: Option<String>,
    pub created_at: i64,
    pub queued_at: Option<i64>,
    pub closed_at: Option<i64>,
    pub reviewed_at: Option<i64>,
    #[sea_orm(column_type = "Text", nullable)]
    pub canceled: Option<String>,
    #[sea_orm(column_type = "Text", nullable)]
    pub delivered: Option<String>,
    #[sea_orm(column_type = "Text")]
    pub mandate: String,
    #[sea_orm(column_type = "Text", nullable)]
    pub constraints: Option<String>,
    #[sea_orm(column_type = "Text", nullable)]
    pub conflict: Option<String>,
    #[sea_orm(column_type = "Text", nullable)]
    pub last_run: Option<String>,
    #[sea_orm(column_type = "Text", nullable)]
    pub answer: Option<String>,
    #[sea_orm(column_type = "Text", nullable)]
    pub delivery_evidence: Option<String>,
    #[sea_orm(column_type = "Text")]
    pub blocked_by: String,
    #[sea_orm(column_type = "Text")]
    pub criteria: String,
    #[sea_orm(column_type = "Text")]
    pub checks: String,
    #[sea_orm(column_type = "Text")]
    pub findings: String,
    #[sea_orm(column_type = "Text")]
    pub questions: String,
    #[sea_orm(column_type = "Text")]
    pub assignments: String,
    #[sea_orm(column_type = "Text")]
    pub attachments: String,
    #[sea_orm(column_type = "Text")]
    pub tags_json: String,
    pub start_at: Option<i64>,
    pub due_at: Option<i64>,
    #[sea_orm(column_type = "Text", nullable)]
    pub owner: Option<String>,
    #[sea_orm(column_type = "Text")]
    pub body_note_id: String,
    #[sea_orm(column_type = "Text", nullable)]
    pub auto_review: Option<String>,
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
