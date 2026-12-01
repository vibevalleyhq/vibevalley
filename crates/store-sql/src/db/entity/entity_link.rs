use sea_orm::entity::prelude::*;

use crate::db::enums::{DbEntityKind, DbLinkOrigin, DbRelationKind};

#[derive(Clone, Debug, PartialEq, Eq, DeriveEntityModel)]
#[sea_orm(table_name = "entity_link")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub source_kind: DbEntityKind,
    #[sea_orm(primary_key, auto_increment = false)]
    pub source_id: String,
    #[sea_orm(primary_key, auto_increment = false)]
    pub kind: DbRelationKind,
    #[sea_orm(primary_key, auto_increment = false)]
    pub target_kind: DbEntityKind,
    #[sea_orm(primary_key, auto_increment = false)]
    pub target_id: String,
    pub origin: DbLinkOrigin,
    #[sea_orm(column_type = "Text", nullable)]
    pub reason: Option<String>,
    pub created_by: String,
    pub created_at: i64,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
