//! `vv_agent_list` and `vv_agent_register` external MCP tools.

use std::path::Path;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use vibevalley_mcp::ToolCallResult;
use vibevalley_protocol::{Agent, AgentExecutionMode, AgentRegisterInput, AgentRole};

use super::{ExternalTool, format_api_error, non_empty_trimmed};
use crate::agent::tool::ToolRegistry;

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct AgentListArgs {
    /// Optional role filter (`orchestrator` or `worker`).
    #[serde(default)]
    role: Option<AgentRole>,
    /// Optional execution mode filter (`managed` for local OAR dispatch, `external` for registered IDE/coding agents).
    #[serde(default)]
    mode: Option<AgentExecutionMode>,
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

pub(super) fn tool_definitions() -> Vec<ExternalTool> {
    vec![
        external_tool!(
            "vv_agent_list",
            "agent.list",
            "List teammates on the VibeValley roster with their permanent O-XX / W-XX code, role, execution mode (`managed` or `external`), runtime, and Papertrails avatar.",
            AgentListArgs,
            tool_agent_list
        ),
        external_tool!(
            "vv_agent_register",
            "agent.register",
            "Idempotently register or update an `external` worker teammate with a permanent `W-XX` code, deterministic Papertrails avatar, and runtime badge. External teammates are not auto-dispatched to VibeValley's OAR queue and can be used directly as `owner` (`{ kind: 'agent', id }`) in `vv_issue_create`/`vv_issue_update` and `origin` (`agent:<id>`) in `vv_note_write`.",
            AgentRegisterInput,
            tool_agent_register
        ),
    ]
}

async fn tool_agent_list(tools: &ToolRegistry, _server_home: Option<&Path>, _tool_name: &'static str, args: AgentListArgs) -> ToolCallResult {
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

async fn tool_agent_register(tools: &ToolRegistry, _server_home: Option<&Path>, tool_name: &'static str, mut req: AgentRegisterInput) -> ToolCallResult {
    req.name = req.name.trim().to_string();
    if req.name.is_empty() {
        return ToolCallResult::error(format!("{tool_name} requires a non-empty name"));
    }
    req.id = non_empty_trimmed(req.id);
    req.runtime = non_empty_trimmed(req.runtime);
    req.duty = req.duty.map(|d| d.trim().to_string());
    req.avatar = non_empty_trimmed(req.avatar);
    req.code = non_empty_trimmed(req.code);
    match tools.profile.agent_register_async(req).await {
        Ok(registered) => ToolCallResult::json(&AgentRosterItem::from(registered)),
        Err(err) => ToolCallResult::error(format_api_error(&err)),
    }
}
