vibevalley_kit::sql_table! {
    pub cols ("attachment") -> Row {
        pub id: String,
        pub name: String,
        pub content_type as "type": String,
        pub size: i64,
        pub created_at: i64,
    }
}

pub use cols::TABLE;
