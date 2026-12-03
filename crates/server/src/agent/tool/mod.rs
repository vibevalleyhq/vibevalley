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
mod schema;
mod shared;
#[cfg(test)]
mod tests;
pub mod toolset;

pub use chat::message_line;
pub use dispatch::{Held, Tool, held, held_for, helper, orchestrator, unrun};
pub use registry::{Route, RouteSource, ToolRegistry, Who, Words};
pub(crate) use shared::execute_base_agent_column;
pub use toolset::{Role, ToolAccess, access_of, allows, can_role, denied_message, toolset_of};
