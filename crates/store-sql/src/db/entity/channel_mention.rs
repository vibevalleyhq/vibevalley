vibevalley_kit::sql_table! {
    pub cols ("channel_mention") -> Row {
        pub message_id: String,
        pub target_id: String,
    }
}

pub use cols::TABLE;
