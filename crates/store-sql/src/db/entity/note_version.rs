vibevalley_kit::sql_table! {
    pub cols ("note_version") -> Row {
        pub note_id: String,
        pub version: i64,
        pub storage_id: String,
        pub size: i64,
        pub note: Option<String>,
        pub by_id: String,
        pub by_name: String,
        pub created_at: i64,
    }
}

pub use cols::TABLE;
