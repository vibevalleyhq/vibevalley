vibevalley_kit::sql_table! {
    pub cols ("connector_account") -> Row {
        pub connector: String,
        pub secrets: String,
        pub user_id: Option<String>,
        pub pair_code: Option<String>,
        pub cursor: String,
        pub reply_context: Option<String>,
        pub last_inbound: Option<i64>,
        pub paused_until: Option<i64>,
        pub connected_at: i64,
        pub channel_id: Option<String>,
    }
}

pub use cols::TABLE;
