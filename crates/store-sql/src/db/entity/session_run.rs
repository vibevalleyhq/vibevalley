use vibevalley_protocol::{RunTrigger, SessionSubagents, Spent};

use crate::db::enums::{DbMissing, DbOutcome};
use v_db::Json;

v_db::sql_table! {
    pub cols ("session_run") -> Row {
        pub id: String,
        pub session: String,
        pub triggered_by: Json<RunTrigger>,
        pub heard: Json<Vec<String>>,
        pub started_at: i64,
        pub ended_at: Option<i64>,
        pub outcome: Option<DbOutcome>,
        pub summary: String,
        pub spent: Option<Json<Spent>>,
        pub subagent_summary: Option<Json<SessionSubagents>>,
        pub needs_reconciliation: bool,
        pub fix: Option<DbMissing>,
        pub pgid: Option<i64>,
    }
}

pub use cols::TABLE;
