vibevalley_kit::sql_table! {
    pub cols ("durable_entry") -> Row {
        pub conversation_id: String,
        pub seq: i64,
        pub kind: String,
        pub payload_json: String,
        pub created_at_ms: i64,
    }
}

pub use cols::*;
