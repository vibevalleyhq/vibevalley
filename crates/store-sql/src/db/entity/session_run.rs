use vibevalley_protocol::{RunTrigger, SessionSubagents, Spent};

use crate::db::column::DbJson;
use crate::db::enums::{DbMissing, DbOutcome};

vibevalley_kit::sql_table! {
    pub cols ("session_run") -> Row {
        pub id: String,
        pub session: String,
        pub triggered_by: DbJson<RunTrigger>,
        pub heard: DbJson<Vec<String>>,
        pub started_at: i64,
        pub ended_at: Option<i64>,
        pub outcome: Option<DbOutcome>,
        pub summary: String,
        pub spent: Option<DbJson<Spent>>,
        pub subagent_summary: Option<DbJson<SessionSubagents>>,
        pub needs_reconciliation: bool,
        pub fix: Option<DbMissing>,
        pub pgid: Option<i64>,
    }
}

pub use cols::TABLE;
