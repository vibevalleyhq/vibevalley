use crate::db::enums::{DbDeliveryRecipientKind, DbInboxSource, DbInboxStatus};

v_db::sql_table! {
    pub cols ("session_inbox") -> Row {
        pub id: i64,
        pub recipient_kind: DbDeliveryRecipientKind,
        pub recipient_id: String,
        pub idempotency_key: String,
        pub source: DbInboxSource,
        pub channel_id: Option<String>,
        pub source_message_id: Option<String>,
        pub reason: Option<String>,
        pub wakes: bool,
        pub held_by: Option<String>,
        pub payload: String,
        pub status: DbInboxStatus,
        pub result: Option<String>,
        pub created_at: i64,
        pub updated_at: i64,
        pub locked_until: Option<i64>,
    }
}

pub use cols::TABLE;
