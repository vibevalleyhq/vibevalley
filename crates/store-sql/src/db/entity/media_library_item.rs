use sea_orm::entity::prelude::*;
use vibevalley_protocol::LibraryOrigin;

use crate::db::column::DbJson;
use crate::db::enums::DbLibraryOriginKind;

#[derive(Clone, Debug, PartialEq, Eq, DeriveEntityModel)]
#[sea_orm(table_name = "media_library_item")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub attachment_id: String,
    pub kind: DbLibraryOriginKind,
    #[sea_orm(column_type = "Text")]
    pub origin: DbJson<LibraryOrigin>,
    pub added_at: i64,
    pub last_at: i64,
    pub source_job_id: Option<String>,
    pub removed_at: Option<i64>,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
