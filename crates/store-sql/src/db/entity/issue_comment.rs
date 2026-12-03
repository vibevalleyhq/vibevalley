use sea_orm::entity::prelude::*;
use vibevalley_protocol::{ActorRef, Attachment};

use crate::db::column::DbJson;

#[derive(Clone, Debug, PartialEq, DeriveEntityModel)]
#[sea_orm(table_name = "issue_comment")]
pub struct Model {
    #[sea_orm(primary_key, auto_increment = false)]
    pub id: String,
    pub issue_id: String,
    pub author: DbJson<ActorRef>,
    #[sea_orm(column_type = "Text")]
    pub body: String,
    pub attachments: DbJson<Vec<Attachment>>,
    pub send_key: Option<String>,
    pub created_at: i64,
    pub updated_at: Option<i64>,
}

#[derive(Copy, Clone, Debug, EnumIter, DeriveRelation)]
pub enum Relation {}

impl ActiveModelBehavior for ActiveModel {}
