use vibevalley_protocol::NotePreview;

use crate::db::column::DbJson;
use crate::db::enums::DbNoteType;

vibevalley_kit::sql_table! {
    pub cols ("note") -> Row {
        pub id: String,
        pub title: String,
        pub note_type: DbNoteType,
        pub parent_id: Option<String>,
        pub sort_order: i64,
        pub in_tree: bool,
        pub preview_json: Option<DbJson<NotePreview>>,
        pub by_id: String,
        pub by_name: String,
        pub version: i64,
        pub seq: i64,
        pub human_touched_paths: DbJson<Vec<String>>,
        pub created_at: i64,
        pub updated_at: i64,
    }
}

pub use cols::TABLE;
