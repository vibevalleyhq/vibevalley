vibevalley_kit::sql_table! {
    pub cols ("durable_signal") -> Row {
        pub id: String,
        pub insert_seq: i64,
        pub task_id: String,
        pub signal_name: String,
        pub signal_key: String,
        pub payload_json: String,
        pub consumed: bool,
        pub consumed_at_ms: i64,
        pub created_at_ms: i64,
    }
}

pub use cols::*;
