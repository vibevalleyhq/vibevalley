use sea_orm::entity::prelude::*;
use vibevalley_protocol::MediaInputRequest;

use crate::db::column::DbJson;
use crate::db::enums::DbMediaInputPhase;

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "media_input")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub id: String,
    #[sea_orm(column_type = "Text")]
    pub metadata: DbJson<MediaInputRequest>,
    pub size: i64,
    pub phase: DbMediaInputPhase,
    pub hash: Option<String>,
    pub created_at: i64,
    pub expires_at: i64,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
