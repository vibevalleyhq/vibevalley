use crate::db::enums::{DbDeliveryRecipientKind, DbDeliveryStatus};

v_db::sql_table! {
    pub cols ("channel_delivery") -> Row {
        pub id: i64,
        pub message_id: String,
        pub channel_id: String,
        pub recipient_kind: DbDeliveryRecipientKind,
        pub recipient_id: String,
        pub reason: String,
        pub wakes: bool,
        pub held_by: Option<String>,
        pub status: DbDeliveryStatus,
        pub created_at: i64,
        pub settled_at: Option<i64>,
    }
}

pub use cols::TABLE;
