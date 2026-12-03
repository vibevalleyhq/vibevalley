use vibevalley_protocol::SessionEvent;

use crate::db::column::DbJson;

vibevalley_kit::sql_table! {
    pub cols ("session_event") -> Row {
        pub session_id: String,
        pub seq: i64,
        pub run_id: Option<String>,
        pub event_type: Option<String>,
        pub payload: DbJson<SessionEvent>,
    }
}

pub use cols::TABLE;
