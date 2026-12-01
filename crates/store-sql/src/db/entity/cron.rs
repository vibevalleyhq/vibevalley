use sea_orm::entity::prelude::*;
use vibevalley_protocol::CronWhen;

use crate::db::column::DbJson;
use crate::db::enums::DbActorKind;

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "cron")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub id: String,
    pub name: String,
    #[sea_orm(column_type = "Text")]
    pub body: String,
    pub channel_id: String,
    pub agent: Option<String>,
    pub repo: Option<String>,
    pub issue_id: Option<String>,
    pub spec: DbJson<CronWhen>,
    pub tz: String,
    pub enabled: bool,
    pub created_at: i64,
    pub last_run: Option<i64>,
    pub set_by: DbActorKind,
    pub pending: bool,
    pub revision: i64,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
