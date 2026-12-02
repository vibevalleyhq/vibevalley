use sea_orm::entity::prelude::*;
use vibevalley_protocol::SessionEvent;

use crate::db::column::DbJson;

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "session_event")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub session_id: String,
    #[sea_orm(primary_key, auto_increment = false)]
    pub seq: i64,
    pub run_id: Option<String>,
    pub event_type: Option<String>,
    #[sea_orm(column_type = "Text")]
    pub payload: DbJson<SessionEvent>,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
