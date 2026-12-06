use vibevalley_protocol::{ContextRef, ExecutionPolicy, LastRun, Phase, Spent, ToolConnection};

use crate::db::enums::{DbAgentRole, DbSessionController, DbSessionPermissionMode};
use v_db::Json;

v_db::sql_table! {
    pub cols ("session") -> Row {
        pub id: String,
        pub controller: DbSessionController,
        pub role: Option<DbAgentRole>,
        pub name: String,
        pub profile: Option<String>,
        pub runtime: String,
        pub brief: String,
        pub cwd: Option<String>,
        pub policy: Json<ExecutionPolicy>,
        pub bindings: Json<Vec<ContextRef>>,
        pub hired_at: i64,
        pub runs: i64,
        pub last_run: Option<Json<LastRun>>,
        pub spent: Option<Json<Spent>>,
        pub tool_connections: Option<Json<Vec<ToolConnection>>>,
        pub machine: Option<String>,
        pub phase: Json<Phase>,
        pub departed: bool,
        pub title: Option<String>,
        pub model: Option<String>,
        pub effort: Option<String>,
        pub permission_mode: Option<DbSessionPermissionMode>,
        pub agent_session: Option<String>,
        pub base: Option<String>,
        pub run: Option<String>,
        pub helper_mode: Option<String>,
        pub owner_type: Option<String>,
        pub owner_id: Option<String>,
    }
}

pub use cols::TABLE;
