use crate::db::enums::DbActorKind;

v_db::sql_table! {
    pub cols ("channel_participant") -> Row {
        pub channel_id: String,
        pub participant_id: String,
        pub kind: DbActorKind,
        pub name: String,
        pub agent_id: Option<String>,
        pub is_home: bool,
        pub from_number: Option<i64>,
        pub read_number: i64,
        pub read_at: Option<i64>,
        pub joined_at: i64,
        pub left_at: Option<i64>,
    }
}

pub use cols::TABLE;
