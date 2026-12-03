vibevalley_kit::sql_table! {
    pub cols ("connector_inbound") -> Row {
        pub seq: i64,
        pub connector: String,
        pub ext_id: String,
        pub from_id: String,
        pub body: String,
        pub reply: String,
        pub quoted: String,
        pub message_id: Option<String>,
        pub created_at: i64,
        pub delivered: bool,
    }
}

pub use cols::TABLE;
