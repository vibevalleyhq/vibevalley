use vibevalley_protocol::SessionEvent;

use v_db::Json;

v_db::sql_table! {
    pub cols ("session_event") -> Row {
        pub session_id: String,
        pub seq: i64,
        pub run_id: Option<String>,
        pub event_type: Option<String>,
        pub payload: Json<SessionEvent>,
    }
}

pub use cols::TABLE;
