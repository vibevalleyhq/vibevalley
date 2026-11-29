//! `vv_agent_list` and `vv_agent_register` external MCP tools.

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use vibevalley_mcp::{ToolCallResult, ToolDef};
use vibevalley_protocol::{Agent, AgentExecutionMode, AgentRegisterInput, AgentRole};

use super::{decode_args, format_api_error, non_empty_trimmed, tool_def};
use crate::agent::tool::ToolRegistry;

#[derive(Debug, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
struct AgentListArgs {
    #[serde(default)]
    role: Option<AgentRole>,
    #[serde(default)]
    mode: Option<AgentExecutionMode>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct AgentRegisterArgs {
    #[serde(default)]
    id: Option<String>,
    name: String,
    #[serde(default)]
    runtime: Option<String>,
    #[serde(default)]
    duty: Option<String>,
    #[serde(default)]
    avatar: Option<String>,
    #[serde(default)]
    code: Option<String>,
    #[serde(default)]
    tags: Option<Vec<String>>,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct AgentRosterItem {
    id: String,
    code: String,
    name: String,
    role: AgentRole,
    mode: AgentExecutionMode,
    runtime: String,
    avatar: Option<String>,
}

impl From<Agent> for AgentRosterItem {
    fn from(agent: Agent) -> Self {
        Self {
            id: agent.id,
            code: agent.code,
            name: agent.name,
            role: agent.role,
            mode: agent.mode,
            runtime: agent.runtime,
            avatar: agent.look.avatar,
        }
    }
}

pub(super) fn tool_definitions() -> Vec<ToolDef> {
    vec![
        tool_def(
            "vv_agent_list",
            "List teammates on the VibeValley roster with their permanent O-XX / W-XX code, role, execution mode (`managed` or `external`), runtime, and Papertrails avatar.",
            json!({
                "type": "object",
                "properties": {
                    "role": { "type": "string", "enum": ["orchestrator", "worker"], "description": "Optional role filter (`orchestrator` or `worker`)." },
                    "mode": { "type": "string", "enum": ["managed", "external"], "description": "Optional execution mode filter (`managed` for local OAR dispatch, `external` for registered IDE/coding agents)." }
                }
            }),
        ),
        tool_def(
            "vv_agent_register",
            "Idempotently register or update an `external` worker teammate with a permanent `W-XX` code, deterministic Papertrails avatar, and runtime badge. External teammates are not auto-dispatched to VibeValley's OAR queue and can be used directly as `owner` (`{ kind: 'agent', id }`) in `vv_issue_create`/`vv_issue_update` and `origin` (`agent:<id>`) in `vv_note_write`.",
            json!({
                "type": "object",
                "properties": {
                    "id": { "type": "string", "description": "Optional stable teammate id (if omitted, derived deterministically from runtime and name)." },
                    "name": { "type": "string", "description": "Teammate display name (e.g. 'Antigravity', 'Cursor Composer')." },
                    "runtime": { "type": "string", "description": "Coding agent runtime badge id (e.g. 'antigravity', 'cursor', 'claude', 'codex')." },
                    "duty": { "type": "string", "description": "Optional one-sentence responsibility description." },
                    "avatar": { "type": "string", "description": "Optional Papertrails role portrait asset id (`avatar-*`); falls back deterministically by id when omitted." },
                    "code": { "type": "string", "description": "Optional explicit worker code (`W-XX`); auto-allocated permanently when omitted." },
                    "tags": { "type": "array", "items": { "type": "string" }, "description": "Optional specialty tags." }
                },
                "required": ["name"]
            }),
        ),
    ]
}

pub(super) async fn tool_agent_list(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: AgentListArgs = match decode_args("vv_agent_list", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let items: Vec<AgentRosterItem> = tools
        .profile
        .all()
        .into_iter()
        .filter(|a| args.role.is_none_or(|r| a.role == r))
        .filter(|a| args.mode.is_none_or(|m| a.mode == m))
        .map(AgentRosterItem::from)
        .collect();
    ToolCallResult::json(&items)
}

pub(super) async fn tool_agent_register(tools: &ToolRegistry, raw_args: Value) -> ToolCallResult {
    let args: AgentRegisterArgs = match decode_args("vv_agent_register", raw_args) {
        Ok(a) => a,
        Err(res) => return res,
    };
    let name = args.name.trim().to_string();
    if name.is_empty() {
        return ToolCallResult::error("vv_agent_register requires a non-empty name");
    }
    let req = AgentRegisterInput {
        id: non_empty_trimmed(args.id),
        name,
        runtime: non_empty_trimmed(args.runtime),
        duty: args.duty.map(|d| d.trim().to_string()),
        avatar: non_empty_trimmed(args.avatar),
        code: non_empty_trimmed(args.code),
        tags: args.tags,
    };
    match tools.profile.agent_register_async(req).await {
        Ok(registered) => ToolCallResult::json(&AgentRosterItem::from(registered)),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}
