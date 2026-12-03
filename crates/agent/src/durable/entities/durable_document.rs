vibevalley_kit::sql_table! {
    pub cols ("durable_document") -> Row {
        pub scope_kind: String,
        pub scope_id: String,
        pub doc_kind: String,
        pub rev: i64,
        pub state_json: String,
        pub updated_at_ms: i64,
    }
}

pub use cols::*;
