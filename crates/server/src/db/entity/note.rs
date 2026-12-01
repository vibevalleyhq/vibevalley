use sea_orm::entity::prelude::*;
use vibevalley_protocol::NotePreview;

use crate::db::column::DbJson;
use crate::db::enums::DbNoteType;

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "note")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub id: String,
    #[sea_orm(column_type = "Text")]
    pub title: String,
    pub note_type: DbNoteType,
    pub parent_id: Option<String>,
    pub sort_order: i64,
    pub in_tree: bool,
    #[sea_orm(column_type = "Text", nullable)]
    pub preview_json: Option<DbJson<NotePreview>>,
    pub by_id: String,
    pub by_name: String,
    pub version: i64,
    pub seq: i64,
    #[sea_orm(column_type = "Text")]
    pub human_touched_paths: DbJson<Vec<String>>,
    pub created_at: i64,
    pub updated_at: i64,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
