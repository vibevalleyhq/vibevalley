vibevalley_kit::sql_table! {
    pub cols ("durable_submission") -> Row {
        pub id: String,
        pub conversation_id: String,
        pub request_id: String,
        pub kind: String,
        pub status: String,
        pub payload_json: String,
        pub notify_task_id: String,
        pub result_json: String,
        pub created_at_ms: i64,
        pub updated_at_ms: i64,
    }
}

pub use cols::*;
