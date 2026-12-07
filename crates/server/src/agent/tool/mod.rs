//! The farm's tools, one set for the orchestrator, helpers, and external MCP:
//! each tool takes its arguments as a typed struct, derives its JSON Schema via
//! `schemars::JsonSchema`, and dispatches through a shared `ToolCaller`.

mod catalog;
mod chat;
mod content;
mod dispatch;
pub(crate) mod external;
mod issue;
mod memory;
mod plan;
mod registry;
mod replies;
pub mod resource;
mod schema;
mod search_canvas;
mod shared;
#[cfg(test)]
mod tests;
pub mod toolset;

pub use chat::message_line;
pub use dispatch::{
    Held, ResolvedCaller, Tool, held, held_for, helper, is_readonly_tool, is_readonly_workspace_session, orchestrator, run_mode_label_zh,
    tool_allowed_for_session, tool_allowed_in_mode, unrun,
};
pub use registry::{Route, RouteSource, ToolRegistry, Who, Words};
pub use resource::{McpResourceContentWire, McpResourceTemplateWire, McpResourceWire, Resource, ResourceReadArgs, ResourceReader};
pub(crate) use shared::execute_base_agent_column;
pub use shared::{ToolCallError, ToolOutcome, ToolTextResult};
pub use toolset::{Role, ToolAccess, access_of, allows, can_role, denied_message, toolset_of};
