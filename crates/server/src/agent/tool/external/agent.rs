//! `vv_agent_list` and `vv_agent_register` external MCP tools.

use std::path::Path;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use serde_json::json;
use vibevalley_protocol::{Agent, AgentExecutionMode, AgentRegisterInput, AgentRole};

use super::util::{ExternalTool, ToolResult, api_json, ok_json};
use crate::agent::tool::ToolRegistry;
use crate::agent::tool::shared::{PageArgs, non_empty_trimmed, paginate_vec, require_non_empty};

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
struct AgentListArgs {
    #[serde(default)]
    role: Option<AgentRole>,
    #[serde(default)]
    mode: Option<AgentExecutionMode>,
    #[serde(flatten)]
    page: PageArgs,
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
    external_tools! {
        "vv_agent_list", "agent.list", AgentListArgs => tool_agent_list: "List teammates on the VibeValley roster with code, role, mode, runtime, and avatar.";
        "vv_agent_register", "agent.register", AgentRegisterInput => tool_agent_register: "Idempotently register or update an external worker teammate (`W-XX`).";
    }
}

async fn tool_agent_list(tools: &ToolRegistry, _home: Option<&Path>, _name: &'static str, args: AgentListArgs) -> ToolResult {
    let items: Vec<AgentRosterItem> = tools
        .profile
        .all()
        .into_iter()
        .filter(|a| args.role.is_none_or(|r| a.role == r))
        .filter(|a| args.mode.is_none_or(|m| a.mode == m))
        .map(AgentRosterItem::from)
        .collect();
    let (agents, meta) = paginate_vec(items, args.page, 50, 200);
    ok_json(&json!({
        "total": meta.total,
        "count": meta.count,
        "offset": meta.offset,
        "limit": meta.limit,
        "hasMore": meta.has_more,
        "nextOffset": meta.next_offset,
        "agents": agents,
    }))
}

async fn tool_agent_register(tools: &ToolRegistry, _home: Option<&Path>, tool_name: &'static str, mut req: AgentRegisterInput) -> ToolResult {
    req.name = require_non_empty(tool_name, "name", &req.name)?;
    req.id = non_empty_trimmed(req.id);
    req.runtime = non_empty_trimmed(req.runtime);
    req.duty = req.duty.map(|d| d.trim().to_string());
    req.avatar = non_empty_trimmed(req.avatar);
    req.code = non_empty_trimmed(req.code);
    api_json(tools.profile.agent_register_async(req).await.map(AgentRosterItem::from))
}
