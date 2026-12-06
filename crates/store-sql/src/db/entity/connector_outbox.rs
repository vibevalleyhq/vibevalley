use crate::db::enums::DbConnectorOutboxState;

v_db::sql_table! {
    pub cols ("connector_outbox") -> Row {
        pub seq: i64,
        pub connector: String,
        pub message_id: String,
        pub body: String,
        pub meta: Option<String>,
        pub state: DbConnectorOutboxState,
        pub ext_id: Option<String>,
        pub error: Option<String>,
        pub created_at: i64,
        pub available_at: i64,
        pub sent_at: Option<i64>,
        pub locked_until: Option<i64>,
    }
}

pub use cols::TABLE;
