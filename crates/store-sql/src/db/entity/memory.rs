use crate::db::enums::{DbActorKind, DbMemoryKind};

vibevalley_kit::sql_table! {
    pub cols ("memory") -> Row {
        pub id: String,
        pub agent: String,
        pub kind: DbMemoryKind,
        pub scope: String,
        pub title: Option<String>,
        pub body: String,
        pub repo: Option<String>,
        pub session: Option<String>,
        pub author: DbActorKind,
        pub importance: i64,
        pub replaced_by: Option<String>,
        pub created_at: i64,
        pub updated_at: i64,
        pub recalled: i64,
        pub recalled_at: Option<i64>,
    }
}

pub use cols::TABLE;
