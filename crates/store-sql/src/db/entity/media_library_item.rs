use vibevalley_protocol::LibraryOrigin;

use crate::db::enums::DbLibraryOriginKind;
use v_db::Json;

v_db::sql_table! {
    pub cols ("media_library_item") -> Row {
        pub attachment_id: String,
        pub kind: DbLibraryOriginKind,
        pub origin: Json<LibraryOrigin>,
        pub added_at: i64,
        pub last_at: i64,
        pub source_job_id: Option<String>,
        pub removed_at: Option<i64>,
    }
}

pub use cols::TABLE;
