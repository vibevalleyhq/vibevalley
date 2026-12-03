use vibevalley_protocol::MediaInputRequest;

use crate::db::column::DbJson;
use crate::db::enums::DbMediaInputPhase;

vibevalley_kit::sql_table! {
    pub cols ("media_input") -> Row {
        pub id: String,
        pub metadata: DbJson<MediaInputRequest>,
        pub size: i64,
        pub phase: DbMediaInputPhase,
        pub hash: Option<String>,
        pub created_at: i64,
        pub expires_at: i64,
    }
}

pub use cols::TABLE;
