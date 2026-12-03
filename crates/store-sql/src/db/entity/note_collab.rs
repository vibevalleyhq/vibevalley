vibevalley_kit::sql_table! {
    pub cols ("note_collab") -> Row {
        pub note_id: String,
        pub snapshot: Vec<u8>,
        pub updated_at: i64,
    }
}

pub use cols::TABLE;
