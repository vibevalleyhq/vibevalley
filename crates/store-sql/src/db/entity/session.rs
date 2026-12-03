use vibevalley_protocol::{ContextRef, ExecutionPolicy, LastRun, Phase, Spent, ToolConnection};

use crate::db::column::DbJson;
use crate::db::enums::{DbAgentRole, DbSessionController, DbSessionPermissionMode};

vibevalley_kit::sql_table! {
    pub cols ("session") -> Row {
        pub id: String,
        pub controller: DbSessionController,
        pub role: Option<DbAgentRole>,
        pub name: String,
        pub profile: Option<String>,
        pub runtime: String,
        pub brief: String,
        pub cwd: Option<String>,
        pub policy: DbJson<ExecutionPolicy>,
        pub bindings: DbJson<Vec<ContextRef>>,
        pub hired_at: i64,
        pub runs: i64,
        pub last_run: Option<DbJson<LastRun>>,
        pub spent: Option<DbJson<Spent>>,
        pub tool_connections: Option<DbJson<Vec<ToolConnection>>>,
        pub machine: Option<String>,
        pub phase: DbJson<Phase>,
        pub departed: bool,
        pub title: Option<String>,
        pub model: Option<String>,
        pub effort: Option<String>,
        pub permission_mode: Option<DbSessionPermissionMode>,
        pub agent_session: Option<String>,
        pub base: Option<String>,
        pub run: Option<String>,
        pub helper_mode: Option<String>,
    }
}

pub use cols::TABLE;
