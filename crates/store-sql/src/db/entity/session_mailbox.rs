use crate::db::enums::{DbMailboxSource, DbMailboxStatus};

vibevalley_kit::sql_table! {
    pub cols ("session_mailbox") -> Row {
        pub id: i64,
        pub session_id: String,
        pub idempotency_key: String,
        pub source: DbMailboxSource,
        pub source_message_id: Option<String>,
        pub payload: String,
        pub status: DbMailboxStatus,
        pub created_at: i64,
        pub updated_at: i64,
        pub result: Option<String>,
        pub locked_until: Option<i64>,
    }
}

pub use cols::TABLE;
