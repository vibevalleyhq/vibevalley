use vibevalley_protocol::{ActorRef, Attachment};

use crate::db::column::DbJson;

vibevalley_kit::sql_table! {
    pub cols ("issue_comment") -> Row {
        pub id: String,
        pub issue_id: String,
        pub author: DbJson<ActorRef>,
        pub body: String,
        pub attachments: DbJson<Vec<Attachment>>,
        pub send_key: Option<String>,
        pub created_at: i64,
        pub updated_at: Option<i64>,
    }
}

pub use cols::TABLE;
