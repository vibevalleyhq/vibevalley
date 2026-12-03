use crate::db::column::DbJson;
use crate::db::enums::DbNoteChangeKind;

vibevalley_kit::sql_table! {
    pub cols ("note_change") -> Row {
        pub note_id: String,
        pub seq: i64,
        pub kind: DbNoteChangeKind,
        pub batch_id: Option<String>,
        pub actor: String,
        pub targets: DbJson<Vec<String>>,
        pub payload: String,
        pub created_at: i64,
    }
}

pub use cols::TABLE;
