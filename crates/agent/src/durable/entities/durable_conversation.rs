vibevalley_kit::sql_table! {
    pub cols ("durable_conversation") -> Row {
        pub id: String,
        pub owner_task_id: String,
        pub parent_id: String,
        pub fork_entry_seq: i64,
        pub head_seq: i64,
        pub next_seq: i64,
        pub provider_affinity: String,
        pub metadata_json: String,
        pub created_at_ms: i64,
        pub updated_at_ms: i64,
    }
}

pub use cols::*;
