use vibevalley_protocol::SuggestionChange;

use crate::db::column::DbJson;
use crate::db::enums::DbSuggestionStatus;

vibevalley_kit::sql_table! {
    pub cols ("note_suggestion") -> Row {
        pub id: String,
        pub note_id: String,
        pub path: String,
        pub author: String,
        pub origin: Option<String>,
        pub at_rev: i64,
        pub base_hash: Option<String>,
        pub change: DbJson<SuggestionChange>,
        pub cursor_start: Option<String>,
        pub cursor_end: Option<String>,
        pub start_offset: Option<i64>,
        pub end_offset: Option<i64>,
        pub status: DbSuggestionStatus,
        pub created_at: i64,
        pub resolved_at: Option<i64>,
        pub resolved_by: Option<String>,
    }
}

pub use cols::TABLE;
