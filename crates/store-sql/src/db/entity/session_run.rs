use sea_orm::entity::prelude::*;
use vibevalley_protocol::{RunTrigger, SessionSubagents, Spent};

use crate::db::column::DbJson;
use crate::db::enums::{DbMissing, DbOutcome};

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "session_run")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub id: String,
    pub session: String,
    pub triggered_by: DbJson<RunTrigger>,
    #[sea_orm(column_type = "Text")]
    pub heard: DbJson<Vec<String>>,
    pub started_at: i64,
    pub ended_at: Option<i64>,
    pub outcome: Option<DbOutcome>,
    #[sea_orm(column_type = "Text")]
    pub summary: String,
    #[sea_orm(column_type = "Text", nullable)]
    pub spent: Option<DbJson<Spent>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub subagent_summary: Option<DbJson<SessionSubagents>>,
    pub needs_reconciliation: bool,
    pub fix: Option<DbMissing>,
    pub pgid: Option<i64>,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
