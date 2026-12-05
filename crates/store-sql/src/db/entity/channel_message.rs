use crate::db::enums::{DbActorKind, DbMessageKind};

v_db::sql_table! {
    pub cols ("channel_message") -> Row {
        pub id: String,
        pub channel_id: String,
        pub number: i64,
        pub sender_id: String,
        pub sender_kind: DbActorKind,
        pub sender_name: String,
        pub sender_agent: Option<String>,
        pub kind: DbMessageKind,
        pub body: String,
        pub meta: Option<String>,
        pub system_code: Option<String>,
        pub send_key: Option<String>,
        pub created_at: i64,
        pub revision: i64,
        pub reply_number: Option<i64>,
        pub edited_at: Option<i64>,
        pub deleted_at: Option<i64>,
        pub pinned_at: Option<i64>,
        pub reactions: Option<String>,
        pub has_file: bool,
        pub has_image: bool,
        pub has_link: bool,
    }
}

pub use cols::TABLE;
