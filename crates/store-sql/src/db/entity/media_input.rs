use vibevalley_protocol::MediaInputRequest;

use crate::db::enums::DbMediaInputPhase;
use v_db::Json;

v_db::sql_table! {
    pub cols ("media_input") -> Row {
        pub id: String,
        pub metadata: Json<MediaInputRequest>,
        pub size: i64,
        pub phase: DbMediaInputPhase,
        pub hash: Option<String>,
        pub created_at: i64,
        pub expires_at: i64,
    }
}

pub use cols::TABLE;
