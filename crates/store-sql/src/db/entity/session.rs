use sea_orm::entity::prelude::*;
use vibevalley_protocol::{ContextRef, ExecutionPolicy, LastRun, Phase, Spent, ToolConnection};

use crate::db::column::DbJson;
use crate::db::enums::{DbAgentRole, DbSessionController, DbSessionPermissionMode};

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "session")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub id: String,
    pub controller: DbSessionController,
    pub role: Option<DbAgentRole>,
    pub name: String,
    pub profile: Option<String>,
    pub runtime: String,
    #[sea_orm(column_type = "Text")]
    pub brief: String,
    pub cwd: Option<String>,
    #[sea_orm(column_type = "Text")]
    pub policy: DbJson<ExecutionPolicy>,
    #[sea_orm(column_type = "Text")]
    pub bindings: DbJson<Vec<ContextRef>>,
    pub hired_at: i64,
    pub runs: i64,
    #[sea_orm(column_type = "Text", nullable)]
    pub last_run: Option<DbJson<LastRun>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub spent: Option<DbJson<Spent>>,
    #[sea_orm(column_type = "Text", nullable)]
    pub tool_connections: Option<DbJson<Vec<ToolConnection>>>,
    pub machine: Option<String>,
    pub phase: DbJson<Phase>,
    pub departed: bool,
    pub title: Option<String>,
    pub model: Option<String>,
    pub effort: Option<String>,
    pub permission_mode: Option<DbSessionPermissionMode>,
    pub agent_session: Option<String>,
    pub base: Option<String>,
    pub run: Option<String>,
    pub helper_mode: Option<String>,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
