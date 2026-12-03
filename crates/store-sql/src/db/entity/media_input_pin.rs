vibevalley_kit::sql_table! {
    pub cols ("media_input_pin") -> Row {
        pub input_id: String,
        pub holder: String,
    }
}

pub use cols::TABLE;
