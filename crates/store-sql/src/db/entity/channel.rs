use crate::db::enums::{DbChannelNotify, DbChannelType};

v_db::sql_table! {
    pub cols ("channel") -> Row {
        pub id: String,
        pub channel_type as "type": DbChannelType,
        pub is_default: bool,
        pub root_id: Option<String>,
        pub root_number: Option<i64>,
        pub last_number: Option<i64>,
        pub reply_count: i64,
        pub created_at: i64,
        pub name: Option<String>,
        pub description: Option<String>,
        pub repo: Option<String>,
        pub parent_id: Option<String>,
        pub revision: i64,
        pub category: Option<String>,
        pub position: Option<i64>,
        pub archived_at: Option<i64>,
        pub notify: DbChannelNotify,
    }
}

pub use cols::TABLE;
