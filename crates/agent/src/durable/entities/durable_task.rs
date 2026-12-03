vibevalley_kit::sql_table! {
    pub cols ("durable_task") -> Row {
        pub id: String,
        pub conversation_id: String,
        pub owner_task_id: String,
        pub dedup_key: String,
        pub kind: String,
        pub is_model_task: bool,
        pub status: String,
        pub terminal_reason: String,
        pub restart_count: i32,
        pub restart_limit: i32,
        pub phase_name: String,
        pub checkpoint_json: String,
        pub wake_until_ms: i64,
        pub wait_mode: String,
        pub wait_task_ids_json: String,
        pub wait_signal_name: String,
        pub memo_json: String,
        pub result_json: String,
        pub error_text: String,
        pub created_at_ms: i64,
        pub updated_at_ms: i64,
    }
}

pub use cols::*;
