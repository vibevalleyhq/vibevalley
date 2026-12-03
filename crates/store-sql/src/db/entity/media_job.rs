vibevalley_kit::sql_table! {
    pub cols ("media_job") -> Row {
        pub id: String,
        pub kind: String,
        pub phase: String,
        pub data: String,
        pub created_at: i64,
        pub updated_at: i64,
    }
}

pub use cols::TABLE;
