use vibevalley_protocol::{ActorRef, Attachment};

use v_db::Json;

v_db::sql_table! {
    pub cols ("issue_comment") -> Row {
        pub id: String,
        pub issue_id: String,
        pub author: Json<ActorRef>,
        pub body: String,
        pub mentions: Json<Vec<ActorRef>>,
        pub attachments: Json<Vec<Attachment>>,
        pub send_key: Option<String>,
        pub created_at: i64,
        pub updated_at: Option<i64>,
    }
}

pub use cols::TABLE;
